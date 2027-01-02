package argyll_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argyll-systems/timebox"
	"github.com/argyll-systems/timebox/memory"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/argyll"
	"github.com/argyll-systems/argyll/engine/pkg/config"
	"github.com/argyll-systems/argyll/engine/pkg/step"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

type compensateCall struct {
	flowStep api.FlowStep
	args     api.Args
	token    api.Token
}

const (
	localStepType api.StepType = "local"

	scriptRuns = 10

	compensationWait = 5 * time.Second
	compensationPoll = 10 * time.Millisecond
)

func TestEmbeddedFlow(t *testing.T) {
	eng := newTestEngine(t, argyll.Options{})
	assert.NoError(t, eng.Start())

	st := &api.Step{
		ID:   "embedded-step",
		Name: "Embedded Step",
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   `return { greeting = "hello" }`,
		},
		Attributes: api.AttributeSpecs{
			"greeting": {Role: api.RoleOutput},
		},
	}
	assert.NoError(t, eng.RegisterStep(st))

	steps, err := eng.ListSteps()
	assert.NoError(t, err)
	assert.Len(t, steps, 1)

	assert.NoError(t, eng.StartFlow(api.CreateFlowRequest{
		ID:    "embedded-flow",
		Goals: api.Goals{Steps: []api.StepID{st.ID}},
	}))

	fl, err := eng.GetFlowState("embedded-flow")
	assert.NoError(t, err)
	assert.Equal(t, api.FlowID("embedded-flow"), fl.ID)
}

func TestEmbeddedScriptHealth(t *testing.T) {
	eng := newTestEngine(t, argyll.Options{})
	assert.NoError(t, eng.Start())
	assert.NoError(t, eng.RegisterStep(&api.Step{
		ID:   "script-step",
		Name: "Script Step",
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   `error("declined")`,
		},
	}))

	for i := range scriptRuns {
		h, err := eng.GetStepHealth("script-step")
		assert.NoError(t, err)
		assert.Equal(t, api.HealthHealthy, h.Status)
		assert.NoError(t, eng.StartFlow(api.CreateFlowRequest{
			ID:    api.FlowID(fmt.Sprintf("flow-%d", i)),
			Goals: api.Goals{Steps: []api.StepID{"script-step"}},
		}))
	}

	h, err := eng.GetStepHealth("script-step")
	assert.NoError(t, err)
	assert.Equal(t, api.HealthUnhealthy, h.Status)
}

// TestEmbeddedHandlerHealth checks health reports from both handler execution modes
func TestEmbeddedHandlerHealth(t *testing.T) {
	invoke := func(rt step.Runtime, _ *api.Step, _ api.Args, tkn api.Token) error {
		if err := rt.UpdateHealth(api.HealthUnhealthy, assert.AnError); err != nil {
			return err
		}
		return rt.CompleteWork(tkn, nil)
	}
	for _, tt := range []struct {
		name   string
		inline bool
	}{
		{name: "after commit"},
		{name: "inline", inline: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			eng := newTestEngine(t, argyll.Options{
				Handlers: step.Handlers{
					localStepType: {Inline: tt.inline, Invoke: invoke},
				},
			})
			assert.NoError(t, eng.Start())
			assert.NoError(t, eng.RegisterStep(&api.Step{
				ID:   "local-step",
				Name: "Local Step",
				Type: localStepType,
			}))
			assert.NoError(t, eng.StartFlow(api.CreateFlowRequest{
				ID:    "local-flow",
				Goals: api.Goals{Steps: []api.StepID{"local-step"}},
			}))

			unhealthy := func() bool {
				h, err := eng.GetStepHealth("local-step")
				return err == nil && h.Status == api.HealthUnhealthy
			}
			assert.Eventually(t, unhealthy, compensationWait, compensationPoll)
			assert.NoError(t, eng.UpdateStepHealth("local-step", api.HealthHealthy, ""))
			h, err := eng.GetStepHealth("local-step")
			assert.NoError(t, err)
			assert.Equal(t, api.HealthHealthy, h.Status)
		})
	}
}

// TestEmbeddedResourceHealth tests that one check answers for every Step sharing a Resource
func TestEmbeddedResourceHealth(t *testing.T) {
	var checks atomic.Int32
	resource := step.Resource{
		ID: "urn:test:queue",
		Check: func(context.Context) api.HealthState {
			checks.Add(1)
			return api.HealthState{
				Status: api.HealthUnhealthy,
				Error:  "offline",
			}
		},
	}
	eng := newTestEngine(t, argyll.Options{
		Handlers: step.Handlers{
			localStepType: {
				Resource: func(*api.Step) (step.Resource, error) { return resource, nil },
			},
		},
	})
	assert.NoError(t, eng.Start())
	register := func(sid api.StepID) {
		assert.NoError(t, eng.RegisterStep(&api.Step{
			ID:   sid,
			Name: "Local Step",
			Type: localStepType,
		}))
	}
	register("first")
	register("second")
	assert.EqualValues(t, 0, checks.Load())

	assert.NoError(t, eng.CheckStepHealth(t.Context()))
	register("third")
	assert.EqualValues(t, 1, checks.Load())
	for _, sid := range []api.StepID{"first", "second", "third"} {
		h, err := eng.GetStepHealth(sid)
		assert.NoError(t, err)
		assert.Equal(t, api.HealthUnhealthy, h.Status)
	}
}

// TestDeferredInline tests that an Inline handler that leaves its work open runs once per attempt,
// each bounded by a deadline
func TestDeferredInline(t *testing.T) {
	cfg := config.NewDefaultConfig()
	cfg.StepTimeout = 50
	calls := make(chan api.Attempt, 8)
	eng := newTestEngine(t, argyll.Options{
		Config: cfg,
		Handlers: step.Handlers{
			localStepType: {
				Inline: true,
				Invoke: func(rt step.Runtime, _ *api.Step, _ api.Args, tkn api.Token) error {
					calls <- api.Attempt{
						Token:  tkn,
						Number: rt.Attempt(),
					}
					return nil
				},
			},
		},
	})
	assert.NoError(t, eng.Start())
	assert.NoError(t, eng.RegisterStep(&api.Step{
		ID:   "local-step",
		Name: "Local Step",
		Type: localStepType,
		WorkConfig: &api.WorkConfig{
			MaxRetries:  1,
			InitBackoff: 1,
			MaxBackoff:  1,
		},
	}))
	fs := api.FlowStep{
		FlowID: "deferred",
		StepID: "local-step",
	}
	assert.NoError(t, eng.StartFlow(api.CreateFlowRequest{
		ID:    fs.FlowID,
		Goals: api.Goals{Steps: []api.StepID{fs.StepID}},
	}))

	var last api.Attempt
	for number := range 2 {
		select {
		case last = <-calls:
			assert.Equal(t, number, last.Number)
		case <-time.After(compensationWait):
			t.Fatal("handler was never executed")
		}
	}
	// The inline handler can send its attempt before the transaction commits
	committed := func() bool {
		fl, err := eng.GetFlowState(fs.FlowID)
		if err != nil {
			return false
		}
		work := fl.Executions[fs.StepID].WorkItems[last.Token]
		return work.Status == api.WorkActive && work.RetryCount == last.Number
	}
	if !assert.Eventually(t, committed, compensationWait, time.Millisecond) {
		return
	}
	assert.NoError(t, eng.CompleteWork(fs, last, nil, nil))
	fl, err := eng.GetFlowState(fs.FlowID)
	assert.NoError(t, err)
	assert.Equal(t, api.FlowCompleted, fl.Status)
	assert.Empty(t, calls)
}

func TestEmbeddedFlowUnknownGoal(t *testing.T) {
	eng := newTestEngine(t, argyll.Options{})

	err := eng.StartFlow(api.CreateFlowRequest{
		ID:    "embedded-flow",
		Goals: api.Goals{Steps: []api.StepID{"nope"}},
	})
	assert.ErrorIs(t, err, api.ErrGoalNotFound)
}

func TestEmbeddedStepType(t *testing.T) {
	ran := make(chan api.StepID, 1)
	eng := newTestEngine(t, argyll.Options{
		Handlers: step.Handlers{
			api.StepTypeScript: builtins.Script(),
			localStepType: {
				Invoke: func(
					rt step.Runtime, st *api.Step,
					inputs api.Args, tkn api.Token,
				) error {
					ran <- st.ID
					return rt.CompleteWork(tkn, api.Args{
						"greeting": "hello",
					})
				},
			},
		},
	})
	assert.NoError(t, eng.Start())

	st := &api.Step{
		ID:   "local-step",
		Name: "Local Step",
		Type: localStepType,
		Attributes: api.AttributeSpecs{
			"greeting": {Role: api.RoleOutput},
		},
	}
	assert.NoError(t, eng.RegisterStep(st))
	assert.NoError(t, eng.RegisterStep(&api.Step{
		ID:   "script-step",
		Name: "Script Step",
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   "return {}",
		},
	}))
	assert.ErrorIs(t, eng.RegisterStep(&api.Step{
		ID:   "http-step",
		Name: "HTTP Step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://example.test"},
		},
	}), api.ErrInvalidStepType)
	assert.NoError(t, eng.StartFlow(api.CreateFlowRequest{
		ID:    "local-flow",
		Goals: api.Goals{Steps: []api.StepID{st.ID}},
	}))

	select {
	case sid := <-ran:
		assert.Equal(t, st.ID, sid)
	case <-time.After(5 * time.Second):
		t.Fatal("handler was never executed")
	}

	assert.Eventually(t, func() bool {
		fl, err := eng.GetFlowState("local-flow")
		return err == nil && fl.Status == api.FlowCompleted
	}, 5*time.Second, 50*time.Millisecond)
}

func TestConfiguredHandlersAreExact(t *testing.T) {
	eng := newTestEngine(t, argyll.Options{Handlers: step.Handlers{}})
	err := eng.RegisterStep(&api.Step{
		ID:   "script-step",
		Name: "Script Step",
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   "return {}",
		},
	})
	assert.ErrorIs(t, err, api.ErrInvalidStepType)
}

func TestLocalCompensation(t *testing.T) {
	tests := []struct {
		name  string
		async bool
		retry bool
	}{
		{name: "sync"},
		{name: "async", async: true},
		{name: "retry", retry: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := make(chan compensateCall, 1)
			var attempts atomic.Int32
			eng := newTestEngine(t, argyll.Options{
				Handlers: step.Handlers{
					localStepType: {
						Invoke: func(
							rt step.Runtime, st *api.Step,
							_ api.Args, token api.Token,
						) error {
							if st.ID == "fail" {
								return errors.New("downstream failed")
							}
							return rt.CompleteWork(token, api.Args{
								"value": "done",
								"extra": "withheld",
							})
						},
						Compensate: func(
							rt step.Runtime, st *api.Step,
							args api.Args, token api.Token,
						) error {
							if attempts.Add(1) == 1 && test.retry {
								return api.ErrWorkNotCompleted
							}
							assert.Nil(t, st.HTTP)
							calls <- compensateCall{
								flowStep: api.FlowStep{
									FlowID: rt.FlowID(),
									StepID: rt.StepID(),
								},
								args:  args,
								token: token,
							}
							if test.async {
								return nil
							}
							return rt.CompleteWork(token, nil)
						},
					},
				},
			})
			assert.NoError(t, eng.Start())
			assert.NoError(t, eng.RegisterStep(&api.Step{
				ID:       "local",
				Name:     "Local",
				Type:     localStepType,
				Handling: api.HandlingCompensated,
				Attributes: api.AttributeSpecs{
					"value": {
						Role:        api.RoleOutput,
						Compensated: true,
					},
					"extra": {Role: api.RoleOutput},
				},
			}))
			assert.NoError(t, eng.RegisterStep(&api.Step{
				ID:   "fail",
				Name: "Fail",
				Type: localStepType,
				Attributes: api.AttributeSpecs{
					"value": {Role: api.RoleRequired},
				},
			}))
			assert.NoError(t, eng.StartFlow(api.CreateFlowRequest{
				ID:    "rollback",
				Goals: api.Goals{Steps: []api.StepID{"fail"}},
			}))
			var call compensateCall
			select {
			case call = <-calls:
			case <-time.After(compensationWait):
				t.Fatal("compensation was never executed")
			}
			fs := call.flowStep
			assert.Equal(t, api.FlowStep{
				FlowID: "rollback",
				StepID: "local",
			}, fs)
			assert.Equal(t, api.Args{"value": "done"}, call.args)
			if test.async {
				fl, err := eng.GetFlowState(fs.FlowID)
				assert.NoError(t, err)
				assert.Equal(t,
					api.WorkCompensating, fl.Executions[fs.StepID].WorkItems[call.token].Status)
				assert.NoError(t, eng.CompleteCompensation(fs, call.token))
			}
			assert.Eventually(t, func() bool {
				fl, err := eng.GetFlowState(fs.FlowID)
				return err == nil &&
					fl.Executions[fs.StepID].WorkItems[call.token].Status ==
						api.WorkCompensated
			}, compensationWait, compensationPoll)
			if test.retry {
				assert.Equal(t, int32(2), attempts.Load())
			}
		})
	}
}

func TestMissingCompensator(t *testing.T) {
	eng := newTestEngine(t, argyll.Options{
		Handlers: step.Handlers{localStepType: {}},
	})
	err := eng.RegisterStep(&api.Step{
		ID:       "local",
		Name:     "Local",
		Type:     localStepType,
		Handling: api.HandlingCompensated,
	})
	assert.ErrorIs(t, err, api.ErrInvalidStep)
	assert.ErrorIs(t, err, step.ErrCompensatorRequired)
}

func newTestEngine(t *testing.T, opts argyll.Options) argyll.Engine {
	t.Helper()

	opts.Backend = func(pub timebox.Publisher) (timebox.Backend, error) {
		return memory.Open(memory.Config{Publisher: pub}), nil
	}

	eng, err := argyll.New(opts)
	assert.NoError(t, err)
	t.Cleanup(func() { _ = eng.Stop() })
	return eng
}
