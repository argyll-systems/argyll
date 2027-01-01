package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argyll-systems/timebox/raft"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/cmd/argyll/internal/server"
	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

const chargeAmount = 37

func TestCompensationCallbackPhase(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		fs, tkn := seedCompensatingWebhook(t, env, "comp-fail")
		router := env.Server.SetupRoutes()
		invoke := api.CallbackPath(fs, tkn, api.ActionInvoke, helpers.CallbackSecret)
		compensate := api.CallbackPath(fs, tkn, api.ActionCompensate, helpers.CallbackSecret)

		// A delayed invocation callback must not complete compensation
		req := httptest.NewRequest("POST", invoke, bytes.NewReader([]byte(`{}`)))
		req.Header.Set("Content-Type", api.JSONContentType)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		fl, err := env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		assert.Equal(t, api.WorkCompensating, fl.Executions[fs.StepID].WorkItems[tkn].Status)

		problem, err := json.Marshal(api.NewProblem(
			http.StatusUnprocessableEntity, "rollback failed",
		))
		assert.NoError(t, err)
		req = httptest.NewRequest("POST", compensate, bytes.NewReader(problem))
		req.Header.Set("Content-Type", api.ProblemJSONContentType)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		fl, err = env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		assert.Equal(t, api.WorkCompFailed, fl.Executions[fs.StepID].WorkItems[tkn].Status)
	})
}

func TestCompensationCallbackNoBody(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		fs, tkn := seedCompensatingWebhook(t, env, "comp-ok")
		path := api.CallbackPath(fs, tkn, api.ActionCompensate, helpers.CallbackSecret)
		req := httptest.NewRequest("POST", path, nil)
		w := httptest.NewRecorder()

		env.Server.SetupRoutes().ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		fl, err := env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		assert.Equal(t, api.WorkCompensated, fl.Executions[fs.StepID].WorkItems[tkn].Status)
	})
}

func TestCallbackRejectsMalformedProblem(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		fs, tkn := seedCompensatingWebhook(t, env, "comp-bad")
		path := api.CallbackPath(fs, tkn, api.ActionCompensate, helpers.CallbackSecret)
		req := httptest.NewRequest("POST", path, bytes.NewReader([]byte(`{`)))
		req.Header.Set("Content-Type", api.ProblemJSONContentType)
		w := httptest.NewRecorder()

		env.Server.SetupRoutes().ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		fl, err := env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		assert.Equal(t, api.WorkCompensating, fl.Executions[fs.StepID].WorkItems[tkn].Status)
	})
}

func TestCallbackRejectsLateSuccess(t *testing.T) {
	for _, tc := range []struct {
		stepType api.StepType
		action   api.CallbackAction
		body     string
	}{
		{stepType: api.StepTypeService, action: api.ActionInvoke, body: `{"result":"ok"}`},
		{stepType: api.StepTypeAgent, action: api.ActionAgent, body: `{"outputs":{},"usage":{}}`},
	} {
		t.Run(string(tc.action), func(t *testing.T) {
			withTestServerEnv(t, func(env *testServerEnv) {
				fs, tkn := seedActiveWebhook(t, env, tc.stepType)
				attempt := api.Attempt{Token: tkn}
				assert.NoError(t, env.Engine.FailWork(fs, attempt, assert.AnError, nil))
				path := api.CallbackPath(fs, tkn, tc.action, helpers.CallbackSecret)
				w := postCallback(env, path, bytes.NewBufferString(tc.body))

				assert.Equal(t, http.StatusConflict, w.Code)
				var problem api.ProblemDetails
				assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &problem))
				assert.Equal(t, api.ProblemRejected, problem.Type)
				fl, err := env.Engine.GetFlowState(fs.FlowID)
				assert.NoError(t, err)
				assert.Equal(t, api.WorkFailed, fl.Executions[fs.StepID].WorkItems[tkn].Status)
			})
		})
	}
}

func TestCallbackAfterFlowFails(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		fs, tkn := seedActiveWebhook(t, env, api.StepTypeService)
		assert.NoError(t, env.RaiseFlowEvents(fs.FlowID, helpers.FlowEvent{
			Type: api.EventTypeFlowFailed,
			Data: api.FlowFailedEvent{
				FlowID: fs.FlowID,
				Error:  "failed",
			},
		}))
		path := api.CallbackPath(fs, tkn, api.ActionInvoke, helpers.CallbackSecret)
		for range 2 {
			w := postCallback(env, path, bytes.NewBufferString(`{"result":"late"}`))
			assert.Equal(t, http.StatusConflict, w.Code)
			var problem api.ProblemDetails
			assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &problem))
			assert.Equal(t, api.ProblemRejected, problem.Type)
		}
		fl, err := env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		work := fl.Executions[fs.StepID].WorkItems[tkn]
		assert.Equal(t, api.WorkSucceeded, work.Status)
		assert.True(t, work.Discarded)
		assert.Equal(t, api.Args{"result": "late"}, work.Outputs)
	})
}

func TestCallbackOrder(t *testing.T) {
	for _, tt := range []struct {
		name   string
		before bool
		offset time.Duration
		want   int
		total  int
	}{
		{
			name: "same timestamp",
			want: http.StatusConflict,
		},
		{
			name:   "clock moves backward after acceptance",
			before: true,
			offset: -time.Second,
			want:   http.StatusOK,
			total:  chargeAmount,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base := time.Now().UTC()
			var offset atomic.Int64
			e := helpers.NewTestEngineWithDeps(t, engine.Dependencies{
				Clock: func() time.Time { return base.Add(time.Duration(offset.Load())) },
			})
			defer e.Cleanup()
			env := &testServerEnv{
				TestEngineEnv: e,
				Server:        server.NewServer(e.Engine, e.EventHub),
			}
			charge := helpers.NewStepWithOutputs("charge", "amount")
			charge.HTTP.Invoke.Mode = api.ActionModeAsync
			goal := helpers.NewStepWithOutputs("goal", "receipt")
			goal.HTTP.Invoke.Mode = api.ActionModeAsync
			goals := []api.StepID{goal.ID, charge.ID}
			if tt.before {
				goal.Attributes["amount"] = &api.AttributeSpec{Role: api.RoleRequired}
				goals = []api.StepID{goal.ID}
			}
			assert.NoError(t, e.Engine.RegisterSteps(charge, goal))
			assert.NoError(t, e.Engine.RegisterFeed(&api.Feed{
				ID:         "total",
				Name:       "Total",
				Seed:       "0",
				Fold:       helpers.ArgEx("feed + amount"),
				Attributes: api.Slice[api.Name]{"amount"},
			}))
			id := api.FlowID("order")
			assert.NoError(t, e.Engine.StartFlow(api.CreateFlowRequest{
				ID:    id,
				Goals: api.Goals{Steps: goals},
			}))
			chargePath := waitInvocationPath(t, env, charge.ID)
			body, err := json.Marshal(api.Args{"amount": chargeAmount})
			assert.NoError(t, err)
			post := func() int {
				return postCallback(env, chargePath, bytes.NewReader(body)).Code
			}
			if tt.before {
				assert.Equal(t, http.StatusOK, post())
			}
			fl, err := e.Engine.GetFlowState(id)
			assert.NoError(t, err)
			offset.Store(int64(tt.offset))
			fs := api.FlowStep{
				FlowID: id,
				StepID: goal.ID,
			}
			ex := fl.Executions[goal.ID]
			assert.Len(t, ex.WorkItems, 1)
			for token := range ex.WorkItems {
				attempt := api.Attempt{Token: token}
				if tt.before {
					assert.EqualValues(t, tt.total, ex.Inputs["amount"])
					assert.NoError(t, e.Engine.CompleteWork(fs, attempt, nil, nil))
				} else {
					assert.NoError(t, e.Engine.FailWork(fs, attempt, assert.AnError, nil))
				}
			}
			assert.Equal(t, tt.want, post())
			replay, err := e.NewEngineInstance()
			if !assert.NoError(t, err) {
				return
			}
			defer func() { assert.NoError(t, replay.Stop()) }()
			env.Server = server.NewServer(replay, e.EventHub)
			assert.Equal(t, tt.want, post())
			feed, err := e.Engine.GetFeed("total")
			assert.NoError(t, err)
			assert.EqualValues(t, tt.total, feed.State.Value)
		})
	}
}

func TestCallbackSiblingFailure(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		st := helpers.NewStepWithOutputs("charge", "receipt")
		st.HTTP.Invoke.Mode = api.ActionModeAsync
		st.WorkConfig = &api.WorkConfig{Parallelism: 2}
		st.Attributes["order"] = &api.AttributeSpec{
			Role: api.RoleRequired,
			Required: &api.RequiredConfig{
				ForEach: true,
				Collect: api.InputCollectAll,
			},
		}
		assert.NoError(t, env.Engine.RegisterStep(st))
		assert.NoError(t, env.Engine.StartFlow(api.CreateFlowRequest{
			ID:    "parallel",
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Init:  api.InitArgs{"order": {"one", "two"}},
		}))
		path := waitInvocationPath(t, env, st.ID)
		post := func() int {
			return postCallback(env, path, strings.NewReader(`{"receipt":"paid"}`)).Code
		}
		assert.Equal(t, http.StatusOK, post())
		fl, err := env.Engine.GetFlowState("parallel")
		assert.NoError(t, err)
		fs := api.FlowStep{
			FlowID: fl.ID,
			StepID: st.ID,
		}
		for token, work := range fl.Executions[st.ID].WorkItems {
			if work.Status == api.WorkActive {
				attempt := api.Attempt{Token: token}
				assert.NoError(t, env.Engine.FailWork(fs, attempt, assert.AnError, nil))
			}
		}
		fl, err = env.Engine.GetFlowState("parallel")
		assert.NoError(t, err)
		assert.Equal(t, api.StepFailed, fl.Executions[st.ID].Status)
		assert.Equal(t, http.StatusOK, post())
	})
}

func TestAgentCallbackUsage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		status api.WorkStatus
	}{
		{
			name:   "outputs with usage",
			body:   `{"outputs":{"result":"ok"},"usage":{"input_tokens":10}}`,
			status: api.WorkSucceeded,
		},
		{
			name:   "problem with usage",
			body:   `{"problem":{"status":422,"detail":"declined"},"usage":{"input_tokens":10}}`,
			status: api.WorkFailed,
		},
		{
			name:   "empty outputs with usage",
			body:   `{"outputs":{},"usage":{"input_tokens":10}}`,
			status: api.WorkSucceeded,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withTestServerEnv(t, func(env *testServerEnv) {
				fs, tkn := seedActiveWebhook(t, env, api.StepTypeAgent)
				path := api.CallbackPath(fs, tkn, api.ActionAgent, helpers.CallbackSecret)
				w := postCallback(env, path, bytes.NewBufferString(tc.body))

				assert.Equal(t, http.StatusOK, w.Code)
				fl, err := env.Engine.GetFlowState(fs.FlowID)
				assert.NoError(t, err)
				work := fl.Executions[fs.StepID].WorkItems[tkn]
				assert.Equal(t, tc.status, work.Status)
				assert.Equal(t, api.Usage{"input_tokens": 10}, work.Usage)
			})
		})
	}
}

func TestAgentCallbackRejects(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: `{`},
		{name: "malformed usage", body: `{"outputs":{},"usage":{"cost":"ten"}}`},
		{name: "non-finite usage", body: `{"outputs":{},"usage":{"cost":1e999}}`},
		{name: "missing outcome", body: `{"usage":{"cost":1}}`},
		{name: "ambiguous outcome", body: `{"outputs":{},"problem":{"status":422}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withTestServerEnv(t, func(env *testServerEnv) {
				fs, tkn := seedActiveWebhook(t, env, api.StepTypeAgent)
				path := api.CallbackPath(fs, tkn, api.ActionAgent, helpers.CallbackSecret)
				w := postCallback(env, path, bytes.NewBufferString(tc.body))

				assert.Equal(t, http.StatusBadRequest, w.Code)
				fl, err := env.Engine.GetFlowState(fs.FlowID)
				assert.NoError(t, err)
				assert.Equal(t, api.WorkActive, fl.Executions[fs.StepID].WorkItems[tkn].Status)
			})
		})
	}
}

func TestCallbackMissingExecution(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		fs, tkn := seedActiveWebhook(t, env, api.StepTypeService)
		fs.StepID = "missing"
		path := api.CallbackPath(fs, tkn, api.ActionInvoke, helpers.CallbackSecret)
		w := postCallback(env, path, bytes.NewBufferString(`{}`))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestCallbackBodyLimit(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		fs, tkn := seedActiveWebhook(t, env, api.StepTypeService)
		env.Server.WithCallbackLimit(16)
		path := api.CallbackPath(fs, tkn, api.ActionInvoke, helpers.CallbackSecret)
		body := `{"outputs":{"result":"far more than sixteen bytes"}}`
		w := postCallback(env, path, bytes.NewBufferString(body))
		assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)

		fl, err := env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		assert.Equal(t, api.WorkActive, fl.Executions[fs.StepID].WorkItems[tkn].Status)
	})
}

func TestCallbackRejectsWrongSecret(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		fs, tkn := seedActiveWebhook(t, env, api.StepTypeService)
		path := api.CallbackPath(fs, tkn, api.ActionInvoke, "guessed")
		w := postCallback(env, path, bytes.NewBufferString(`{"outputs":{}}`))
		assert.Equal(t, http.StatusForbidden, w.Code)

		fl, err := env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		assert.Equal(t, api.WorkActive, fl.Executions[fs.StepID].WorkItems[tkn].Status)
	})
}

func TestFollowerCallbackMiss(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		withState := func(state raft.State) *testServerEnv {
			return &testServerEnv{
				TestEngineEnv: env,
				Server: server.NewServer(env.Engine, env.EventHub, func() map[string]any {
					return map[string]any{"backend": map[string]any{"state": state}}
				}),
			}
		}
		follower := withState(raft.StateFollower)
		leader := withState(raft.StateLeader)
		fs, tkn := seedActiveWebhook(t, follower, api.StepTypeService)
		missing := api.FlowStep{
			FlowID: "missing-flow",
			StepID: fs.StepID,
		}

		for _, tc := range []struct {
			name     string
			path     string
			body     string
			follower int
			leader   int
		}{
			{
				name:     "unknown flow",
				path:     api.CallbackPath(missing, tkn, api.ActionInvoke, helpers.CallbackSecret),
				body:     `{"outputs":{}}`,
				follower: http.StatusServiceUnavailable,
				leader:   http.StatusBadRequest,
			},
			{
				name:     "unknown token",
				path:     api.CallbackPath(fs, "missing", api.ActionInvoke, helpers.CallbackSecret),
				body:     `{"outputs":{}}`,
				follower: http.StatusServiceUnavailable,
				leader:   http.StatusBadRequest,
			},
			{
				name:     "wrong secret",
				path:     api.CallbackPath(fs, tkn, api.ActionInvoke, "guessed"),
				body:     `{"outputs":{}}`,
				follower: http.StatusServiceUnavailable,
				leader:   http.StatusForbidden,
			},
			{
				name:     "malformed body",
				path:     api.CallbackPath(fs, tkn, api.ActionInvoke, helpers.CallbackSecret),
				body:     `{`,
				follower: http.StatusBadRequest,
				leader:   http.StatusBadRequest,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				w := postCallback(follower, tc.path, strings.NewReader(tc.body))
				assert.Equal(t, tc.follower, w.Code)
				w = postCallback(leader, tc.path, strings.NewReader(tc.body))
				assert.Equal(t, tc.leader, w.Code)
			})
		}

		// A follower holding the Work Item settles it and accepts the repeat as a duplicate
		path := api.CallbackPath(fs, tkn, api.ActionInvoke, helpers.CallbackSecret)
		w := postCallback(follower, path, strings.NewReader(`{"outputs":{}}`))
		assert.Equal(t, http.StatusOK, w.Code)
		w = postCallback(follower, path, strings.NewReader(`{"outputs":{}}`))
		assert.Equal(t, http.StatusOK, w.Code)
		fl, err := env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		assert.Equal(t, api.WorkSucceeded, fl.Executions[fs.StepID].WorkItems[tkn].Status)
	})
}

func TestServiceCallbackKeepsRawOutputs(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		fs, tkn := seedActiveWebhook(t, env, api.StepTypeService)
		body := `{"outputs":{"result":"ok"},"usage":{"cost":1}}`
		path := api.CallbackPath(fs, tkn, api.ActionInvoke, helpers.CallbackSecret)
		w := postCallback(env, path, bytes.NewBufferString(body))
		assert.Equal(t, http.StatusOK, w.Code)
		fl, err := env.Engine.GetFlowState(fs.FlowID)
		assert.NoError(t, err)
		work := fl.Executions[fs.StepID].WorkItems[tkn]
		assert.Equal(t, api.WorkSucceeded, work.Status)
		assert.Nil(t, work.Usage)
		assert.Contains(t, work.Outputs, api.Name("usage"))
	})
}

func TestHookInvalidWorkItem(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		assert.NoError(t, env.Engine.Start())
		defer func() { _ = env.Engine.Stop() }()

		st := &api.Step{
			ID:   "invalid-work-step",
			Name: "Invalid Work Step",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: "http://test:8080",
					Mode:     api.ActionModeAsync,
				},
			},
		}

		err := env.Engine.RegisterStep(st)
		assert.NoError(t, err)

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		err = env.Engine.StartPlan("invalid-work-flow", pl)
		assert.NoError(t, err)

		body, _ := json.Marshal(api.Args{})
		req := httptest.NewRequest(
			"POST", "/callbacks/invalid-work-flow/"+string(st.ID)+"/fake-token/invoke/secret",
			bytes.NewReader(body),
		)
		req.Header.Set("Content-Type", api.JSONContentType)
		w := httptest.NewRecorder()

		router := env.Server.SetupRoutes()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestHookFlowMissing(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		req := httptest.NewRequest(
			"POST", "/callbacks/missing-flow/step/token/invoke/secret",
			bytes.NewReader([]byte(`{"success":true}`)),
		)
		req.Header.Set("Content-Type", api.JSONContentType)
		w := httptest.NewRecorder()

		router := env.Server.SetupRoutes()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestHookExecutionMissing(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		st := &api.Step{
			ID:   "known-step",
			Name: "Known Step",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: "http://test:8080",
					Mode:     api.ActionModeAsync,
				},
			},
		}

		err := env.Engine.RegisterStep(st)
		assert.NoError(t, err)

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		err = env.Engine.StartPlan("missing-exec-flow", pl)
		assert.NoError(t, err)

		req := httptest.NewRequest(
			"POST", "/callbacks/missing-exec-flow/unknown-step/token/invoke/secret",
			bytes.NewReader([]byte(`{"success":true}`)),
		)
		req.Header.Set("Content-Type", api.JSONContentType)
		w := httptest.NewRecorder()

		router := env.Server.SetupRoutes()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestHookCompleteTwice(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		assert.NoError(t, env.Engine.Start())
		defer func() { _ = env.Engine.Stop() }()

		st := &api.Step{
			ID:   "double-complete",
			Name: "Double Complete",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: "http://test:8080",
					Mode:     api.ActionModeAsync,
				},
			},
			Attributes: api.AttributeSpecs{
				"output": {Role: api.RoleOutput},
			},
		}

		err := env.Engine.RegisterStep(st)
		assert.NoError(t, err)

		env.MockClient.SetResponse(st.ID, api.Args{})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		env.WaitForStepStarted(
			api.FlowStep{
				FlowID: "double-complete-flow",
				StepID: st.ID,
			},
			func() {
				err = env.Engine.StartPlan("double-complete-flow", pl)
				assert.NoError(t, err)
			},
		)

		fl, err := env.Engine.GetFlowState("double-complete-flow")
		assert.NoError(t, err)

		var tkn api.Token
		for t := range fl.Executions[st.ID].WorkItems {
			tkn = t
			break
		}

		body, _ := json.Marshal(api.Args{"output": "value1"})
		req := httptest.NewRequest(
			"POST", "/callbacks/double-complete-flow/"+string(st.ID)+"/"+
				string(tkn)+"/invoke/"+dispatchedSecret(t, env, st.ID),
			bytes.NewReader(body),
		)
		req.Header.Set("Content-Type", api.JSONContentType)

		router := env.Server.SetupRoutes()
		var w *httptest.ResponseRecorder
		ex := env.WaitForStepStatus("double-complete-flow", st.ID, func() {
			w = httptest.NewRecorder()
			router.ServeHTTP(w, req)
		})

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, api.StepCompleted, ex.Status)

		body, _ = json.Marshal(api.Args{"output": "value2"})
		req = httptest.NewRequest(
			"POST", "/callbacks/double-complete-flow/"+string(st.ID)+"/"+
				string(tkn)+"/invoke/"+dispatchedSecret(t, env, st.ID),
			bytes.NewReader(body),
		)
		req.Header.Set("Content-Type", api.JSONContentType)
		w = httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, w.Body.String())
	})
}

func TestHookFailTwice(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		assert.NoError(t, env.Engine.Start())
		defer func() { _ = env.Engine.Stop() }()

		st := &api.Step{
			ID:   "double-fail",
			Name: "Double Fail",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: "http://test:8080",
					Mode:     api.ActionModeAsync,
				},
			},
		}

		err := env.Engine.RegisterStep(st)
		assert.NoError(t, err)

		env.MockClient.SetResponse(st.ID, api.Args{})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		env.WaitForStepStarted(
			api.FlowStep{
				FlowID: "double-fail-flow",
				StepID: st.ID,
			},
			func() {
				err = env.Engine.StartPlan("double-fail-flow", pl)
				assert.NoError(t, err)
			},
		)

		fl, err := env.Engine.GetFlowState("double-fail-flow")
		assert.NoError(t, err)

		var tkn api.Token
		for t := range fl.Executions[st.ID].WorkItems {
			tkn = t
			break
		}

		body, _ := json.Marshal(api.NewProblem(http.StatusUnprocessableEntity, "error1"))
		req := httptest.NewRequest(
			"POST", "/callbacks/double-fail-flow/"+string(st.ID)+"/"+
				string(tkn)+"/invoke/"+dispatchedSecret(t, env, st.ID),
			bytes.NewReader(body),
		)
		req.Header.Set("Content-Type", api.ProblemJSONContentType)
		w := httptest.NewRecorder()

		router := env.Server.SetupRoutes()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		body, _ = json.Marshal(api.NewProblem(http.StatusUnprocessableEntity, "error2"))
		req = httptest.NewRequest(
			"POST", "/callbacks/double-fail-flow/"+string(st.ID)+"/"+
				string(tkn)+"/invoke/"+dispatchedSecret(t, env, st.ID),
			bytes.NewReader(body),
		)
		req.Header.Set("Content-Type", api.ProblemJSONContentType)
		w = httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, w.Body.String())
	})
}

func TestHookSuccess(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		assert.NoError(t, env.Engine.Start())
		defer func() { _ = env.Engine.Stop() }()

		st := &api.Step{
			ID:   "webhook-success",
			Name: "Webhook Success",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: "http://test:8080",
					Mode:     api.ActionModeAsync,
				},
			},
			Attributes: api.AttributeSpecs{
				"result": {Role: api.RoleOutput},
			},
		}

		err := env.Engine.RegisterStep(st)
		assert.NoError(t, err)

		env.MockClient.SetResponse(st.ID, api.Args{})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		env.WaitForStepStarted(
			api.FlowStep{
				FlowID: "webhook-success-flow",
				StepID: st.ID,
			},
			func() {
				err = env.Engine.StartPlan("webhook-success-flow", pl)
				assert.NoError(t, err)
			},
		)

		fl, err := env.Engine.GetFlowState("webhook-success-flow")
		assert.NoError(t, err)

		var tkn api.Token
		for t := range fl.Executions[st.ID].WorkItems {
			tkn = t
			break
		}
		path := "/callbacks/webhook-success-flow/" + string(st.ID) + "/" +
			string(tkn)
		secret := "/" + dispatchedSecret(t, env, st.ID)

		settled := helpers.WaitForFlowState(t,
			env.Engine, helpers.FlowStateQuery{
				FlowID:  "webhook-success-flow",
				Timeout: time.Second,
				Accept: func(fl api.FlowState) bool {
					return fl.Executions[st.ID].WorkItems[tkn].Status ==
						api.WorkActive
				},
			})
		before := settled.Executions[st.ID].WorkItems[tkn].Status

		wrong := httptest.NewRequest("POST", path+"/compensate"+secret, nil)
		w := httptest.NewRecorder()
		router := env.Server.SetupRoutes()
		router.ServeHTTP(w, wrong)
		assert.Equal(t, http.StatusForbidden, w.Code)

		after, err := env.Engine.GetFlowState("webhook-success-flow")
		assert.NoError(t, err)
		assert.Equal(t, before, after.Executions[st.ID].WorkItems[tkn].Status)

		body, _ := json.Marshal(api.Args{"result": "success"})
		req := httptest.NewRequest("POST", path+"/invoke"+secret, bytes.NewReader(body))
		req.Header.Set("Content-Type", api.JSONContentType)
		w = httptest.NewRecorder()

		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHookWorkFailure(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		assert.NoError(t, env.Engine.Start())
		defer func() { _ = env.Engine.Stop() }()

		st := &api.Step{
			ID:   "webhook-fail",
			Name: "Webhook Fail",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: "http://test:8080",
					Mode:     api.ActionModeAsync,
				},
			},
		}

		err := env.Engine.RegisterStep(st)
		assert.NoError(t, err)

		env.MockClient.SetResponse(st.ID, api.Args{})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		env.WaitForStepStarted(
			api.FlowStep{
				FlowID: "webhook-fail-flow",
				StepID: st.ID,
			},
			func() {
				err = env.Engine.StartPlan("webhook-fail-flow", pl)
				assert.NoError(t, err)
			},
		)

		fl, err := env.Engine.GetFlowState("webhook-fail-flow")
		assert.NoError(t, err)

		var tkn api.Token
		for t := range fl.Executions[st.ID].WorkItems {
			tkn = t
			break
		}

		body, _ := json.Marshal(api.NewProblem(http.StatusUnprocessableEntity, "step failed"))
		req := httptest.NewRequest(
			"POST", "/callbacks/webhook-fail-flow/"+string(st.ID)+"/"+
				string(tkn)+"/invoke/"+dispatchedSecret(t, env, st.ID),
			bytes.NewReader(body),
		)
		req.Header.Set("Content-Type", api.ProblemJSONContentType)
		w := httptest.NewRecorder()

		router := env.Server.SetupRoutes()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHookInvalidJSON(t *testing.T) {
	withTestServerEnv(t, func(env *testServerEnv) {
		assert.NoError(t, env.Engine.Start())
		defer func() { _ = env.Engine.Stop() }()

		st := &api.Step{
			ID:   "webhook-badjson",
			Name: "Webhook Bad JSON",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: "http://test:8080",
					Mode:     api.ActionModeAsync,
				},
			},
		}

		err := env.Engine.RegisterStep(st)
		assert.NoError(t, err)

		env.MockClient.SetResponse(st.ID, api.Args{})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		env.WaitForStepStarted(
			api.FlowStep{
				FlowID: "webhook-badjson-flow",
				StepID: st.ID,
			},
			func() {
				err = env.Engine.StartPlan("webhook-badjson-flow", pl)
				assert.NoError(t, err)
			},
		)

		fl, err := env.Engine.GetFlowState("webhook-badjson-flow")
		assert.NoError(t, err)

		var tkn api.Token
		for t := range fl.Executions[st.ID].WorkItems {
			tkn = t
			break
		}

		req := httptest.NewRequest(
			"POST", "/callbacks/webhook-badjson-flow/"+string(st.ID)+"/"+
				string(tkn)+"/invoke/"+dispatchedSecret(t, env, st.ID),
			bytes.NewReader([]byte("invalid json")),
		)
		req.Header.Set("Content-Type", api.JSONContentType)
		w := httptest.NewRecorder()

		router := env.Server.SetupRoutes()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func waitInvocationPath(t *testing.T, env *testServerEnv, sid api.StepID) string {
	t.Helper()
	assert.True(t, env.MockClient.WaitForInvocation(sid, time.Second))
	raw, _ := env.MockClient.LastMetadata(sid)[api.MetaWebhookURL].(string)
	u, err := url.Parse(raw)
	if !assert.NoError(t, err) {
		return ""
	}
	return u.Path
}

// dispatchedSecret returns the callback secret the engine handed the Step's last invocation
func dispatchedSecret(t *testing.T, env *testServerEnv, sid api.StepID) string {
	t.Helper()
	assert.True(t, env.MockClient.WaitForInvocation(sid, time.Second))
	url, _ := env.MockClient.LastMetadata(sid)[api.MetaWebhookURL].(string)
	return url[strings.LastIndexByte(url, '/')+1:]
}

func postCallback(env *testServerEnv, path string, body io.Reader) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", api.JSONContentType)
	w := httptest.NewRecorder()
	env.Server.SetupRoutes().ServeHTTP(w, req)
	return w
}

func seedActiveWebhook(
	t *testing.T, env *testServerEnv, stepType api.StepType,
) (api.FlowStep, api.Token) {
	t.Helper()
	st := &api.Step{
		ID:   "active-step",
		Type: stepType,
	}
	fs := api.FlowStep{
		FlowID: "active-flow",
		StepID: st.ID,
	}
	tkn := api.Token("work")
	assert.NoError(t, env.SeedStartedWork(fs, &api.ExecutionPlan{
		Goals: api.Goals{Steps: []api.StepID{st.ID}},
		Steps: api.Steps{st.ID: st},
	}, tkn))
	return fs, tkn
}

func seedCompensatingWebhook(
	t *testing.T, env *testServerEnv, name string,
) (api.FlowStep, api.Token) {
	t.Helper()
	id := api.FlowID(name + "-flow")
	tkn := api.Token("work")
	st := &api.Step{
		ID:   api.StepID(name + "-step"),
		Type: api.StepTypeService,
	}
	pl := &api.ExecutionPlan{
		Goals: api.Goals{Steps: []api.StepID{st.ID}},
		Steps: api.Steps{st.ID: st},
	}
	events := []helpers.FlowEvent{
		{
			Type: api.EventTypeFlowStarted,
			Data: api.FlowStartedEvent{
				FlowID: id,
				Plan:   pl,
			},
		},
		{
			Type: api.EventTypeStepStarted,
			Data: api.StepStartedEvent{
				FlowID:    id,
				StepID:    st.ID,
				Inputs:    api.Args{},
				WorkItems: map[api.Token]api.Args{tkn: {}},
			},
		},
		{
			Type: api.EventTypeWorkStarted,
			Data: api.WorkStartedEvent{
				FlowID:   id,
				StepID:   st.ID,
				Token:    tkn,
				Inputs:   api.Args{},
				Callback: api.CallbackHash(api.ActionInvoke, helpers.CallbackSecret),
			},
		},
		{
			Type: api.EventTypeWorkSucceeded,
			Data: api.WorkSucceededEvent{
				FlowID:  id,
				StepID:  st.ID,
				Token:   tkn,
				Outputs: api.Args{},
			},
		},
		{
			Type: api.EventTypeStepFailed,
			Data: api.StepFailedEvent{
				FlowID: id,
				StepID: st.ID,
				Error:  "forced failure",
			},
		},
		{
			Type: api.EventTypeFlowFailed,
			Data: api.FlowFailedEvent{
				FlowID: id,
				Error:  "forced failure",
			},
		},
		{
			Type: api.EventTypeCompStarted,
			Data: api.CompStartedEvent{
				FlowID:   id,
				StepID:   st.ID,
				Token:    tkn,
				Callback: api.CallbackHash(api.ActionCompensate, helpers.CallbackSecret),
			},
		},
	}
	assert.NoError(t, env.RaiseFlowEvents(id, events...))
	return api.FlowStep{
		FlowID: id,
		StepID: st.ID,
	}, tkn
}
