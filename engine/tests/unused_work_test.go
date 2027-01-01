package tests

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argyll-systems/timebox"
	"github.com/argyll-systems/timebox/memory"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/config"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

type run struct {
	test        *testing.T
	environment *helpers.TestEngineEnv
	flowID      api.FlowID
	elapsed     *atomic.Int64
}

const (
	windowMS           = 250
	parallelItems      = 2
	benchmarkConsumers = 100
)

// BenchmarkUnusedWork measures Flow advancement through a race and two compensation waves
func BenchmarkUnusedWork(b *testing.B) {
	for _, handling := range []api.Handling{api.HandlingStandard, api.HandlingCompensated} {
		b.Run(string(handling), func(b *testing.B) {
			env := &helpers.TestEngineEnv{MockClient: helpers.NewMockClient()}
			deps := env.Dependencies()
			defer deps.EventHub.Close()
			open := func(pub timebox.Publisher) (timebox.Backend, error) {
				return memory.Open(memory.Config{Publisher: pub}), nil
			}
			eng, err := engine.New(config.NewDefaultConfig(), deps, open)
			assert.NoError(b, err)
			defer func() { assert.NoError(b, eng.Stop()) }()
			build := func(sid api.StepID, name api.Name) *api.Step {
				if handling == api.HandlingCompensated {
					return provider(sid, name)
				}
				return service(sid, name)
			}
			late := build("late", "x")
			late.Attributes["a"] = &api.AttributeSpec{Role: api.RoleRequired}
			steps := []*api.Step{build("source", "a"), build("winner", "x"), late}
			var targets api.Goals
			for i := range benchmarkConsumers {
				g := service(api.StepID("goal" + strconv.Itoa(i)))
				g.Attributes["x"] = &api.AttributeSpec{
					Role:  api.RoleRequired,
					Match: helpers.ArgEx("value > 0"),
				}
				steps = append(steps, g)
				targets.Steps = append(targets.Steps, g.ID)
			}
			assert.NoError(b, eng.RegisterSteps(steps...))
			pl, err := eng.CreatePlan(api.ExecutionPlanRequest{Goals: targets})
			assert.NoError(b, err)
			var id int
			for b.Loop() {
				id++
				fs := api.FlowStep{FlowID: api.FlowID(strconv.Itoa(id))}
				assert.NoError(b, eng.StartPlan(fs.FlowID, pl))
				for _, sid := range []api.StepID{"source", "winner", "late"} {
					fs.StepID = sid
					fl, err := eng.GetFlowState(fs.FlowID)
					assert.NoError(b, err)
					assert.Len(b, fl.Executions[sid].WorkItems, 1)
					for token := range fl.Executions[sid].WorkItems {
						out := api.Args{"a": true, "x": 1}
						assert.NoError(b, eng.CompleteWork(fs, api.Attempt{Token: token}, out, nil))
					}
				}
				if handling == api.HandlingStandard {
					continue
				}
				for _, sid := range []api.StepID{"late", "source"} {
					fs.StepID = sid
					fl, err := eng.GetFlowState(fs.FlowID)
					assert.NoError(b, err)
					assert.Len(b, fl.Executions[sid].WorkItems, 1)
					for token, work := range fl.Executions[sid].WorkItems {
						assert.Equal(b, api.WorkCompensating, work.Status)
						assert.NoError(b, eng.CompleteCompensation(fs, token))
					}
				}
			}
		})
	}
}

func TestUnusedWork(t *testing.T) {
	for _, shared := range []bool{false, true} {
		name := "unwinds the late provider before its source"
		if shared {
			name = "keeps the source a second consumer used"
		}
		t.Run(name, func(t *testing.T) {
			source := provider("source", "a")
			late := provider("late", "x")
			late.Attributes["a"] = &api.AttributeSpec{Role: api.RoleRequired}
			goal := optional("goal", "x", api.InputCollectFirst)
			if shared {
				goal.Attributes["a"] = &api.AttributeSpec{Role: api.RoleRequired}
			}
			r := start(t, goals("goal"), nil, source, late, goal)
			r.complete("source", api.Args{"a": "used"})
			r.expire()
			assert.Equal(t, "fallback", r.step("goal").Inputs["x"])
			r.complete("goal", nil)
			r.check("source", api.WorkSucceeded)
			r.check("late", api.WorkActive)
			r.complete("late", api.Args{"x": "late"})
			r.check("source", api.WorkSucceeded)
			r.undo("late")
			if shared {
				assert.Equal(t, "used", r.step("goal").Inputs["a"])
				r.check("source", api.WorkSucceeded)
			} else {
				r.undo("source")
			}
			r.settled()
		})
	}
	for _, mode := range []api.InputCollect{
		api.InputCollectLast, api.InputCollectAll, api.InputCollectSome, api.InputCollectAny,
	} {
		t.Run("discards partial "+string(mode), func(t *testing.T) {
			r := start(t,
				goals("goal"), nil, provider("early", "x"), provider("late", "x"),
				optional("goal", "x", mode))
			r.complete("early", api.Args{"x": "partial"})
			assert.Len(t, r.state().Attributes["x"], 1)
			assert.Equal(t, api.StepPending, r.step("goal").Status)
			r.expire()
			assert.Equal(t, "fallback", r.step("goal").Inputs["x"])
			r.complete("goal", nil)
			r.complete("late", api.Args{"x": "late"})
			r.undo("early")
			r.undo("late")
			r.settled()
		})
	}
}

func TestCollectionUsage(t *testing.T) {
	for _, role := range []api.AttributeRole{api.RoleRequired, api.RoleOptional} {
		for _, tt := range []struct {
			mode  api.InputCollect
			value any
			loser api.StepID
		}{
			{mode: api.InputCollectFirst, value: "a", loser: "b"},
			{mode: api.InputCollectLast, value: "b", loser: "a"},
			{mode: api.InputCollectSome, value: []any{"a", "b"}},
			{mode: api.InputCollectAny, value: []any{"a", "b"}},
			{mode: api.InputCollectAll, value: []any{"a", "b"}},
		} {
			t.Run(string(role)+" "+string(tt.mode), func(t *testing.T) {
				goal := optional("goal", "x", tt.mode)
				if role == api.RoleRequired {
					goal.Attributes["x"] = &api.AttributeSpec{
						Role:     role,
						Required: &api.RequiredConfig{Collect: tt.mode},
					}
				}
				r := start(t, goals("goal"), nil, provider("a", "x"), provider("b", "x"), goal)
				for _, sid := range []api.StepID{"a", "b"} {
					r.complete(sid, api.Args{"x": string(sid)})
				}
				assert.Equal(t, tt.value, r.step("goal").Inputs["x"])
				if tt.loser != "" {
					r.check(tt.loser, api.WorkCompensating)
				}
				r.complete("goal", nil)
				for _, sid := range []api.StepID{"a", "b"} {
					if sid == tt.loser {
						r.undo(sid)
						continue
					}
					r.check(sid, api.WorkSucceeded)
				}
				r.settled()
			})
		}
	}
}

func TestFrozenUsage(t *testing.T) {
	t.Run("first", func(t *testing.T) {
		goal := requires(service("goal"), "x")
		goal.Attributes["x"].Match = helpers.ArgEx("value > 0")
		other := optional("other", "x", api.InputCollectAny)
		other.Attributes["x"].Match = helpers.ArgEx("false")
		r := start(t,
			goals("goal", "other"), nil, provider("a", "x"), provider("b", "x"), goal, other)
		r.complete("a", api.Args{"x": 1})
		assert.Equal(t, api.StepActive, r.step("goal").Status)
		assert.EqualValues(t, 1, r.step("goal").Inputs["x"])
		r.complete("b", api.Args{"x": "not a number"})
		assert.Len(t, r.state().Attributes["x"], 2)
		assert.Equal(t, []any{}, r.step("other").Inputs["x"])
		r.complete("goal", nil)
		r.complete("other", nil)
		r.check("a", api.WorkSucceeded)
		r.undo("b")
		r.settled()
	})
	t.Run("zero deadline observes required readiness within a timestamp", func(t *testing.T) {
		goal := optional("goal", "x", api.InputCollectFirst)
		goal.Attributes["x"].Optional.Deadline = 0
		goal.Attributes["ready"] = &api.AttributeSpec{Role: api.RoleRequired}
		goal.Attributes["wait"] = optional("wait", "wait", api.InputCollectFirst).Attributes["wait"]
		other := optional("other", "x", api.InputCollectAny)
		other.Attributes["x"].Match = helpers.ArgEx("false")
		r := start(t,
			goals("goal", "other"), nil, provider("a", "x"), service("ready", "ready"),
			service("wait", "wait"), goal, other)
		r.complete("ready", api.Args{"ready": true})
		r.complete("a", api.Args{"x": "late"})
		r.check("a", api.WorkSucceeded)
		r.complete("wait", api.Args{"wait": true})
		assert.Equal(t, "fallback", r.step("goal").Inputs["x"])
		r.complete("goal", nil)
		r.complete("other", nil)
		r.undo("a")
		r.settled()
	})
}

func TestSkipUsage(t *testing.T) {
	kinds := []string{"predicate", "match", "failure", "unreachable", "error", "unneeded"}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			s := service("s", "y")
			s.Attributes["x"] = &api.AttributeSpec{Role: api.RoleRequired}
			m := optional("m", "y", api.InputCollectFirst)
			m.Attributes["z"] = &api.AttributeSpec{Role: api.RoleOutput}
			g := optional("g", "z", api.InputCollectFirst)
			if kind == "predicate" || kind == "match" || kind == "unneeded" {
				g.Attributes["z"].Match = helpers.ArgEx("false")
			}
			steps := []*api.Step{provider("a", "x"), s, m, g}
			switch kind {
			case "predicate":
				s.Predicate = helpers.ArgEx(`x != "a"`)
			case "match":
				s.Attributes["x"].Match = helpers.ArgEx(`value != "a"`)
			case "error":
				s.Attributes["x"].Match = helpers.ArgEx("value > 0")
			case "unreachable", "unneeded":
				s.Attributes["other"] = &api.AttributeSpec{Role: api.RoleRequired}
				steps = append(steps, service("other", "other"))
			}
			r := start(t, goals("g"), nil, steps...)
			r.complete("a", api.Args{"x": "a"})
			switch kind {
			case "failure":
				r.fail("s")
				assert.False(t, r.step("s").Start.At.IsZero())
			case "unreachable":
				r.fail("other")
				assert.True(t, r.step("s").Start.At.IsZero())
			case "error":
				assert.Contains(t, r.step("s").Error, engine.ErrMatchEvalFailed.Error())
				assert.True(t, r.step("s").Start.At.IsZero())
			case "unneeded":
				r.expire()
				r.complete("other", api.Args{"other": true})
			}
			if kind == "unneeded" {
				assert.Equal(t, api.StepSkipped, r.step("s").Status)
			} else {
				assert.Equal(t, "fallback", r.step("m").Inputs["y"])
				r.complete("m", api.Args{"z": "result"})
			}
			if kind == "failure" || kind == "unreachable" || kind == "error" {
				assert.Equal(t, api.StepFailed, r.step("s").Status)
				assert.Equal(t, "result", r.step("g").Inputs["z"])
			}
			r.restart()
			r.complete("g", nil)
			if kind == "predicate" || kind == "match" {
				assert.Equal(t, api.StepSkipped, r.step("s").Status)
				r.check("a", api.WorkSucceeded)
			} else {
				r.undo("a")
			}
			r.settled()
		})
	}
}

func TestChildUsage(t *testing.T) {
	for _, tt := range []struct {
		name    string
		mapping api.MappingConfig
		want    any
		used    bool
	}{
		{
			name:    "rename",
			mapping: api.MappingConfig{Name: "x"},
			want:    "a",
			used:    true,
		},
		{
			name:    "unrelated output",
			mapping: api.MappingConfig{Name: "y"},
			want:    "child",
		},
		{
			name:    "selector",
			mapping: api.MappingConfig{Selector: helpers.ArgEx("export.x")},
			want:    "a",
			used:    true,
		},
		{
			name: "selector with required mapped key",
			mapping: api.MappingConfig{
				Name:     "x",
				Selector: helpers.ArgEx("42"),
			},
			want: 42,
			used: true,
		},
		{
			name: "dynamic key",
			mapping: api.MappingConfig{
				Selector: helpers.ArgEx("export[export.key]"),
			},
			want: "a",
			used: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parent := &api.Step{
				ID:   "parent",
				Name: "Parent",
				Type: api.StepTypeFlow,
				Flow: &api.FlowConfig{Goals: goals("child")},
				Attributes: api.AttributeSpecs{
					"export": {
						Role:   api.RoleOutput,
						Output: &api.OutputConfig{Mapping: &tt.mapping},
					},
				},
			}
			g := service("child", "y", "key")
			g.Attributes["x"] = &api.AttributeSpec{
				Role:     api.RoleRequired,
				Required: &api.RequiredConfig{Collect: api.InputCollectLast},
			}
			r := start(t,
				goals("parent"), nil, provider("a", "x"), provider("b", "x"),
				provider("c", "x"), g, parent)
			_, token := r.item("parent")
			child := *r
			child.flowID = r.flowID + ":parent:" + api.FlowID(token)
			for _, sid := range []api.StepID{"a", "b", "c"} {
				child.complete(sid, api.Args{"x": string(sid)})
			}
			assert.Equal(t, "c", child.step("child").Inputs["x"])
			child.restart()
			child.complete("child", api.Args{"y": "child", "key": "x"})
			assert.EqualValues(t, tt.want, r.step("parent").Outputs["export"])
			child.undo("b")
			if tt.used {
				child.check("a", api.WorkSucceeded)
			} else {
				child.undo("a")
			}
			child.check("c", api.WorkSucceeded)
			child.settled()
			r.settled()
		})
	}
}

func TestParallelUsage(t *testing.T) {
	for _, outcome := range []string{"failure", "abandoned", "late", "success"} {
		t.Run(outcome, func(t *testing.T) {
			b := provider("b", "y")
			b.WorkConfig = &api.WorkConfig{Parallelism: parallelItems}
			b.Attributes["x"] = &api.AttributeSpec{Role: api.RoleRequired}
			b.Attributes["items"] = &api.AttributeSpec{
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					Collect: api.InputCollectAll,
					ForEach: true,
				},
			}
			r := start(t,
				goals("g"), api.InitArgs{"items": {"one", "two"}}, provider("a", "x"), b,
				optional("g", "y", api.InputCollectFirst))
			r.complete("a", api.Args{"x": "a"})
			fs := api.FlowStep{
				FlowID: r.flowID,
				StepID: "b",
			}
			var first api.Token
			var second api.Token
			for token, item := range r.step("b").WorkItems {
				if item.Inputs["items"] == "one" {
					first = token
				} else {
					second = token
				}
			}
			attempt := api.Attempt{Token: second}
			eng := r.environment.Engine
			if outcome == "success" {
				r.expire()
				out := api.Args{"y": "first"}
				assert.NoError(t, eng.CompleteWork(fs, api.Attempt{Token: first}, out, nil))
			} else {
				assert.NoError(t, eng.FailWork(fs, api.Attempt{Token: first}, assert.AnError, nil))
			}
			if outcome == "abandoned" {
				assert.NoError(t, eng.RetryWork(fs, attempt, assert.AnError, nil))
				assert.Equal(t, api.WorkFailed, r.step("b").WorkItems[second].Status)
				r.undo("a")
				assert.Equal(t, api.FlowActive, r.state().Status)
				r.complete("g", nil)
				r.settled()
				return
			}
			r.complete("g", nil)
			assert.Equal(t, api.WorkActive, r.step("b").WorkItems[second].Status)
			r.check("a", api.WorkSucceeded)
			if outcome == "late" {
				assert.NoError(t, eng.RetryWork(fs, attempt, assert.AnError, nil))
				assert.Equal(t, api.WorkFailed, r.step("b").WorkItems[second].Status)
				r.undo("a")
				r.settled()
				return
			}
			usage := api.Usage{"cost": 1}
			assert.NoError(t, eng.CompleteWork(fs, attempt, api.Args{"y": "late"}, usage))
			work := r.step("b").WorkItems[second]
			assert.Equal(t, api.WorkCompensating, work.Status)
			assert.Equal(t, api.Args{"y": "late"}, work.Outputs)
			assert.Equal(t, usage, work.Usage)
			assert.Equal(t, api.FlowCompleted, r.state().Status)
			assert.True(t, r.state().DeactivatedAt.IsZero())
			r.restart()
			eng = r.environment.Engine
			if outcome == "success" {
				assert.Equal(t, api.WorkCompensating, r.step("b").WorkItems[first].Status)
				assert.NoError(t, eng.CompleteCompensation(fs, first))
				assert.True(t, r.state().DeactivatedAt.IsZero())
			}
			r.check("a", api.WorkSucceeded)
			assert.ErrorIs(t,
				eng.CompleteWork(fs, attempt, nil, usage), api.ErrInvalidWorkTransition)
			assert.Equal(t, usage, r.step("b").WorkItems[second].Usage)
			assert.NoError(t, eng.CompleteCompensation(fs, second))
			r.undo("a")
			r.settled()
		})
	}
}

func TestTerminalRetry(t *testing.T) {
	b := provider("b", "y")
	b.Attributes["x"] = &api.AttributeSpec{Role: api.RoleRequired}
	r := start(t, goals("b", "g"), nil, provider("a", "x"), b, service("g"))
	r.complete("a", api.Args{"x": "a"})
	r.fail("g")
	r.check("a", api.WorkSucceeded)
	fs, token := r.item("b")
	r.retry("b")
	assert.NoError(t, r.environment.Engine.RecoverFlow(r.flowID))
	r.undo("a")
	r.check("b", api.WorkFailed)
	assert.Equal(t, api.StepFailed, r.step("b").Status)
	assert.Equal(t, api.FlowFailed, r.state().Status)
	deactivated := r.state().DeactivatedAt
	assert.False(t, deactivated.IsZero())
	r.restart()
	attempt := api.Attempt{Token: token}
	err := r.environment.Engine.CompleteWork(fs, attempt, api.Args{"y": "late"}, nil)
	assert.ErrorIs(t, err, api.ErrInvalidWorkTransition)
	r.check("b", api.WorkFailed)
	assert.Equal(t, api.StepFailed, r.step("b").Status)
	assert.Equal(t, deactivated, r.state().DeactivatedAt)
}

func TestTerminalPendingRetry(t *testing.T) {
	r := start(t, goals("b", "g"), nil, service("b"), service("g"))
	r.retry("b")
	r.check("b", api.WorkPending)
	r.fail("g")
	r.check("b", api.WorkFailed)
	assert.Equal(t, api.StepFailed, r.step("b").Status)
	assert.Equal(t, api.FlowFailed, r.state().Status)
	r.deactivated()
}

func TestTerminalParallel(t *testing.T) {
	for _, tt := range []struct {
		name     string
		handling api.Handling
		problem  *api.ProblemDetails
		status   api.WorkStatus
		err      error
	}{
		{
			name:     "compensated success",
			handling: api.HandlingCompensated,
			status:   api.WorkCompensating,
		},
		{
			name:     "compensated retry",
			handling: api.HandlingCompensated,
			problem:  &api.ProblemDetails{Status: http.StatusServiceUnavailable},
			status:   api.WorkFailed,
		},
		{
			name:     "compensated failure",
			handling: api.HandlingCompensated,
			problem:  &api.ProblemDetails{Status: http.StatusUnprocessableEntity},
			status:   api.WorkFailed,
		},
		{
			name:     "standard success",
			handling: api.HandlingStandard,
			status:   api.WorkSucceeded,
			err:      builtins.ErrCallbackRejected,
		},
		{
			name:     "standard retry",
			handling: api.HandlingStandard,
			problem:  &api.ProblemDetails{Status: http.StatusServiceUnavailable},
			status:   api.WorkFailed,
		},
		{
			name:     "standard failure",
			handling: api.HandlingStandard,
			problem:  &api.ProblemDetails{Status: http.StatusUnprocessableEntity},
			status:   api.WorkFailed,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := service("b", "y")
			if tt.handling == api.HandlingCompensated {
				b = provider("b", "y")
			}
			b.WorkConfig = &api.WorkConfig{Parallelism: parallelItems}
			b.Attributes["x"] = &api.AttributeSpec{Role: api.RoleRequired}
			b.Attributes["items"] = &api.AttributeSpec{
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					Collect: api.InputCollectAll,
					ForEach: true,
				},
			}
			b.Attributes["result"] = &api.AttributeSpec{
				Role: api.RoleMetric,
				Metric: &api.MetricConfig{
					Selector: helpers.ArgEx("{ok: succeeded, cost: work.usage.cost}"),
				},
			}
			r := prepare(t, provider("a", "x"), b, service("g"))
			err := r.environment.Engine.RegisterFeed(&api.Feed{
				ID:         "results",
				Name:       "Results",
				Seed:       "[]",
				Fold:       helpers.ArgEx("[...feed, result.value]"),
				Attributes: api.Slice[api.Name]{"result"},
			})
			assert.NoError(t, err)
			urls := make(chan string, parallelItems)
			r.environment.MockClient.SetInvoke("b",
				func(_ *api.Step, _ api.Args, md api.Metadata) (api.Args, error) {
					url, _ := md[api.MetaWebhookURL].(string)
					urls <- url
					return nil, nil
				},
			)
			r.begin(goals("b", "g"), api.InitArgs{"items": {"one", "two"}})
			r.complete("a", api.Args{"x": "a"})
			fs := api.FlowStep{
				FlowID: r.flowID,
				StepID: "b",
			}
			waiting, waitingSecret := callback(t, urls)
			late, secret := callback(t, urls)
			attempt := api.Attempt{Token: waiting}
			assert.NoError(t,
				r.environment.Engine.RetryWork(fs, attempt, assert.AnError, api.Usage{"cost": 3}))
			assert.Equal(t, api.WorkPending, r.step("b").WorkItems[waiting].Status)

			r.fail("g")
			assert.Equal(t, api.FlowFailed, r.state().Status)
			assert.True(t, r.state().DeactivatedAt.IsZero())
			assert.Equal(t, api.WorkFailed, r.step("b").WorkItems[waiting].Status)
			assert.Equal(t, api.WorkActive, r.step("b").WorkItems[late].Status)
			assert.Equal(t, api.StepFailed, r.step("b").Status)
			failure := []any{
				map[string]any{
					"ok":   false,
					"cost": 3.0,
				},
			}
			assert.EqualValues(t, failure, r.feed("results"))
			abandoned := &builtins.CallbackRequest{
				FlowStep: fs,
				Token:    waiting,
				Action:   api.ActionInvoke,
				Secret:   waitingSecret,
				Outputs:  api.Args{"y": "abandoned"},
				Usage:    api.Usage{"cost": 10},
			}
			reject := func() {
				t.Helper()
				err := builtins.Callback(r.environment.Engine, abandoned)
				assert.ErrorIs(t, err, builtins.ErrCallbackRejected)
				ex := r.step("b")
				assert.Equal(t, api.StepFailed, ex.Status)
				assert.Equal(t, api.WorkFailed, ex.WorkItems[waiting].Status)
				assert.Equal(t, api.Usage{"cost": 3}, ex.WorkItems[waiting].Usage)
				assert.False(t, r.compensated("b", waiting))
				assert.Equal(t, 1, r.stepFailures("b"))
				assert.EqualValues(t, failure, r.feed("results"))
			}
			reject()
			r.restart()
			reject()
			assert.Equal(t, api.WorkActive, r.step("b").WorkItems[late].Status)
			r.check("a", api.WorkSucceeded)

			req := &builtins.CallbackRequest{
				FlowStep: fs,
				Token:    late,
				Action:   api.ActionInvoke,
				Secret:   secret,
				Problem:  tt.problem,
				Usage:    api.Usage{"cost": 4},
			}
			if tt.problem == nil {
				req.Outputs = api.Args{"y": "late"}
			}
			assert.ErrorIs(t, builtins.Callback(r.environment.Engine, req), tt.err)
			r.restart()
			assert.ErrorIs(t, builtins.Callback(r.environment.Engine, req), tt.err)
			reject()
			item := r.step("b").WorkItems[late]
			assert.Equal(t, tt.status, item.Status)
			assert.Equal(t, api.Usage{"cost": 4}, item.Usage)
			assert.Equal(t, tt.status == api.WorkCompensating, r.compensated("b", late))

			if tt.status == api.WorkCompensating {
				r.check("a", api.WorkSucceeded)
				assert.True(t, r.state().DeactivatedAt.IsZero())
				assert.NoError(t, r.environment.Engine.CompleteCompensation(fs, late))
			}
			r.undo("a")
			r.deactivated()
			r.restart()
			reject()
			assert.Equal(t, api.FlowFailed, r.state().Status)
			r.deactivated()
		})
	}
}

func TestTerminalUnstarted(t *testing.T) {
	for _, tt := range []struct {
		name   string
		settle func(*run)
		status api.StepStatus
	}{
		{
			name:   "provider succeeds late",
			settle: func(r *run) { r.complete("a", api.Args{"x": "late"}) },
			status: api.StepCompleted,
		},
		{
			name:   "provider fails late",
			settle: func(r *run) { r.fail("a") },
			status: api.StepFailed,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := requires(service("b", "y"), "x")
			c := requires(service("c"), "y")
			r := start(t, goals("c", "g"), nil, service("a", "x"), b, c, service("g"))
			r.fail("g")
			r.unstarted("b", "c")
			assert.Equal(t, api.StepActive, r.step("a").Status)
			assert.True(t, r.state().DeactivatedAt.IsZero())
			tt.settle(r)
			assert.Equal(t, tt.status, r.step("a").Status)
			r.deactivated()
			r.restart()
			r.swept("b", "c")
		})
	}
	for _, retained := range []bool{false, true} {
		name := "provider waits to retry"
		targets := goals("b", "g")
		if retained {
			name = "goal waits to retry"
			targets = goals("b", "g", "a")
		}
		t.Run(name, func(t *testing.T) {
			a := service("a")
			a.Attributes["measured"] = &api.AttributeSpec{
				Role:   api.RoleMetric,
				Metric: &api.MetricConfig{Selector: helpers.ArgEx("succeeded")},
			}
			b := requires(service("b"), "measured")
			b.Attributes["unmeasured"] = &api.AttributeSpec{
				Role:   api.RoleMetric,
				Metric: &api.MetricConfig{Selector: helpers.ArgEx("skipped")},
			}
			r := prepare(t, a, b, service("g"))
			for _, metric := range []api.Name{"measured", "unmeasured"} {
				err := r.environment.Engine.RegisterFeed(&api.Feed{
					ID:         api.FeedID(metric),
					Name:       metric,
					Seed:       "[]",
					Fold:       helpers.ArgEx("[...feed, " + string(metric) + ".value]"),
					Attributes: api.Slice[api.Name]{metric},
				})
				assert.NoError(t, err)
			}
			r.begin(targets, nil)
			r.retry("a")
			r.fail("g")
			r.unstarted("b")
			assert.Equal(t, api.StepFailed, r.step("a").Status)
			_, ok := r.state().Attributes["measured"]
			assert.Equal(t, retained, ok)
			assert.EqualValues(t, []any{false}, r.feed("measured"))
			assert.EqualValues(t, []any{}, r.feed("unmeasured"))
			r.deactivated()
			r.swept("b")
		})
	}
	t.Run("optional window expires", func(t *testing.T) {
		b := optional("b", "x", api.InputCollectFirst)
		c := optional("c", "x", api.InputCollectFirst)
		c.Attributes["x"].Optional.Deadline = 1
		r := start(t, goals("b", "g"), nil, provider("a", "x"), b, service("g"), c)
		r.fail("g")
		r.unstarted("b")
		before, err := r.environment.Engine.GetFlowEvents(r.flowID)
		assert.NoError(t, err)
		r.elapsed.Add(windowMS)
		assert.NoError(t, r.environment.Engine.Start())
		control := *r
		control.flowID = "control"
		fs := api.FlowStep{
			FlowID: control.flowID,
			StepID: "c",
		}
		r.environment.WaitFor(wait.StepStarted(fs), func() {
			control.begin(goals("c"), nil)
			r.elapsed.Add(1)
		})
		assert.Equal(t, "fallback", control.step("c").Inputs["x"])
		after, err := r.environment.Engine.GetFlowEvents(r.flowID)
		assert.NoError(t, err)
		assert.Equal(t, before, after)
		r.complete("a", api.Args{"x": "late"})
		r.undo("a")
		r.deactivated()
		r.swept("b")
	})
	t.Run("child flow releases its parent", func(t *testing.T) {
		r := start(t,
			firstOf(goals("parent"), goals("f")), nil, provider("a", "x"),
			requires(service("b"), "x"), service("g"), service("f"), nested("parent", "b", "g"))
		child := r.child("parent")
		child.fail("g")
		child.unstarted("b")
		assert.Equal(t, api.StepFailed, r.step("parent").Status)
		assert.Equal(t, api.StepActive, r.step("f").Status)
		child.complete("a", api.Args{"x": "late"})
		child.undo("a")
		child.deactivated()
		child.swept("b")
		r.complete("f", nil)
		r.settled()
	})
}

func TestTerminalOutput(t *testing.T) {
	for _, retained := range []bool{false, true} {
		name := "provider"
		targets := goals("b", "g")
		if retained {
			name = "goal"
			targets = goals("b", "g", "a")
		}
		t.Run(name, func(t *testing.T) {
			a := provider("a", "x")
			a.Attributes["x"].Compensated = true
			r := start(t, targets, nil, a, requires(service("b"), "x"), service("g"))
			undone := make(chan api.Args, 2)
			r.environment.MockClient.SetCompensate("a",
				func(_ *api.Step, args api.Args, _ api.Metadata) error {
					undone <- args
					return nil
				},
			)
			r.fail("g")
			r.unstarted("b")
			out := api.Args{"x": "late"}
			r.complete("a", out)
			_, token := r.item("a")
			ex := r.step("a")
			assert.Equal(t, api.StepCompleted, ex.Status)
			assert.Equal(t, out, ex.WorkItems[token].Outputs)
			assert.False(t, ex.WorkItems[token].Discarded)
			if retained {
				assert.Equal(t, out, ex.Outputs)
				assert.Len(t, r.state().Attributes["x"], 1)
			} else {
				assert.Empty(t, ex.Outputs)
				assert.NotContains(t, r.state().Attributes, api.Name("x"))
			}
			select {
			case args := <-undone:
				assert.Equal(t, out, args)
			case <-time.After(wait.DefaultTimeout):
				t.Fatal("timeout waiting for compensation")
			}
			r.undo("a")
			r.deactivated()
			r.restart()
			r.swept("b")
			assert.Empty(t, undone)
			assert.Len(t, r.events[api.CompStartedEvent](api.EventTypeCompStarted), 1)
		})
	}
}

func TestTerminalOrder(t *testing.T) {
	b := provider("b", "y")
	b.Attributes["x"] = &api.AttributeSpec{Role: api.RoleRequired}
	r := start(t, goals("b", "g"), nil, provider("a", "x"), b, service("g"))
	r.complete("a", api.Args{"x": "a"})
	r.fail("g")
	assert.Equal(t, api.FlowFailed, r.state().Status)
	r.restart()
	r.check("a", api.WorkSucceeded)
	r.complete("b", api.Args{"y": "late"})
	r.check("a", api.WorkSucceeded)
	r.restart()
	r.check("a", api.WorkSucceeded)
	r.undo("b")
	r.undo("a")
	r.deactivated()
}

func TestSkippedGoal(t *testing.T) {
	skipping := func(outputs ...api.Name) *api.Step {
		p := service("p", outputs...)
		p.Predicate = helpers.ArgEx("false")
		return p
	}
	for _, order := range [][]api.StepID{{"b", "a"}, {"a", "b"}} {
		t.Run(string(order[0])+" finishes first", func(t *testing.T) {
			p := requires(skipping(), "x")
			r := start(t, goals("p", "b"), nil, provider("a", "x"), p, service("b"))
			for _, sid := range order {
				assert.Equal(t, api.FlowActive, r.state().Status)
				r.complete(sid, api.Args{"x": "a"})
			}
			assert.Equal(t, api.StepSkipped, r.step("p").Status)
			assert.Equal(t, engine.ErrPredicateFalse.Error(), r.step("p").Error)
			r.check("a", api.WorkSucceeded)
			r.settled()
			r.restart()
			r.settled()
		})
	}
	t.Run("fallback waits for its pending goal", func(t *testing.T) {
		r := start(t,
			firstOf(goals("g"), goals("p", "b")), nil, service("g"), service("a", "x"), skipping(),
			requires(service("b"), "x"))
		r.fail("g")
		assert.Equal(t, api.StepSkipped, r.step("p").Status)
		assert.Equal(t, api.StepPending, r.step("b").Status)
		assert.Equal(t, api.FlowActive, r.state().Status)
		r.complete("a", api.Args{"x": "a"})
		r.complete("b", nil)
		r.settled()
	})
	for _, fallback := range []bool{false, true} {
		name := "skipped provider leaves its consumer unreachable"
		if fallback {
			name += " and activates the fallback"
		}
		t.Run(name, func(t *testing.T) {
			targets := []api.Goals{goals("p", "b")}
			steps := []*api.Step{skipping("y"), requires(service("b"), "y")}
			if fallback {
				targets = append(targets, goals("f"))
				steps = append(steps, service("f"))
			}
			r := start(t, firstOf(targets...), nil, steps...)
			assert.Equal(t, api.StepSkipped, r.step("p").Status)
			assert.Equal(t, api.StepFailed, r.step("b").Status)
			if !fallback {
				assert.Equal(t, api.FlowFailed, r.state().Status)
				r.deactivated()
				return
			}
			assert.Equal(t, api.FlowActive, r.state().Status)
			r.complete("f", nil)
			r.settled()
		})
	}
}

func TestSkippedRetention(t *testing.T) {
	for _, kind := range []string{"succeeds", "fails"} {
		t.Run("primary "+kind, func(t *testing.T) {
			a := provider("a", "x")
			a.Attributes["extra"] = &api.AttributeSpec{Role: api.RoleOutput}
			b := requires(service("b"), "x")
			p := optional("p", "z", api.InputCollectFirst)
			p.Predicate = helpers.ArgEx("false")
			targets := firstOf(goals("b", "p"), goals("a", "g"))
			r := start(t, targets, nil, a, b, service("g", "z"), p)
			r.fail("g")
			assert.Equal(t, api.StepSkipped, r.step("p").Status)
			assert.Equal(t, api.StepPending, r.step("b").Status)
			assert.Equal(t, api.FlowActive, r.state().Status)
			out := api.Args{"x": "late", "extra": "kept"}
			r.complete("a", out)
			assert.Equal(t, out, r.step("a").Outputs)
			assert.Len(t, r.state().Attributes["extra"], 1)
			assert.Equal(t, "late", r.step("b").Inputs["x"])
			if kind == "succeeds" {
				r.complete("b", nil)
				r.check("a", api.WorkSucceeded)
				r.settled()
				return
			}
			r.fail("b")
			assert.Equal(t, api.FlowFailed, r.state().Status)
			r.undo("a")
			r.deactivated()
		})
	}
}

func TestFallbackUsage(t *testing.T) {
	for _, kind := range []string{"succeeds", "fails"} {
		t.Run(kind, func(t *testing.T) {
			primary := service("primary")
			primary.Attributes["x"] = &api.AttributeSpec{Role: api.RoleRequired}
			fallback := service("fallback")
			fallback.Attributes["x"] = &api.AttributeSpec{
				Role:     api.RoleRequired,
				Required: &api.RequiredConfig{Collect: api.InputCollectLast},
			}
			targets := goals("primary")
			next := goals("fallback")
			targets.Else = &next
			r := start(t, targets, nil, provider("a", "x"), provider("b", "x"), primary, fallback)
			r.complete("a", api.Args{"x": "a"})
			r.complete("b", api.Args{"x": "b"})
			r.check("b", api.WorkSucceeded)
			assert.Equal(t, api.StepPending, r.step("fallback").Status)
			r.restart()
			if kind == "succeeds" {
				r.complete("primary", nil)
				r.undo("b")
				r.check("a", api.WorkSucceeded)
			} else {
				r.fail("primary")
				assert.Equal(t, "b", r.step("fallback").Inputs["x"])
				r.complete("fallback", nil)
				r.undo("a")
				r.check("b", api.WorkSucceeded)
			}
			r.settled()
		})
	}
}

func TestInitUsage(t *testing.T) {
	a := provider("a", "x")
	a.Attributes["y"] = &api.AttributeSpec{Role: api.RoleOutput}
	g := optional("g", "y", api.InputCollectFirst)
	g.Attributes["x"] = &api.AttributeSpec{Role: api.RoleRequired}
	r := start(t, goals("g"), api.InitArgs{"x": {"init"}}, a, g)
	r.expire()
	r.complete("a", api.Args{"x": "ignored", "y": "late"})
	assert.Equal(t, "init", r.step("g").Inputs["x"])
	r.complete("g", nil)
	r.undo("a")
	r.settled()
}

func TestOptionalUsage(t *testing.T) {
	for _, kind := range []string{"immediate", "init", "equal default", "no default"} {
		t.Run(kind, func(t *testing.T) {
			g := optional("g", "x", api.InputCollectFirst)
			g.Attributes["ready"] = &api.AttributeSpec{Role: api.RoleRequired}
			cfg := g.Attributes["x"].Optional
			var init api.InitArgs
			a := provider("a", "x")
			switch kind {
			case "immediate":
				cfg.Deadline = 0
			case "init":
				cfg.Deadline = 0
				init = api.InitArgs{"x": {"init"}}
				a.Attributes["extra"] = &api.AttributeSpec{Role: api.RoleOutput}
				extra := optional("g", "extra", api.InputCollectFirst)
				g.Attributes["extra"] = extra.Attributes["extra"]
			case "no default":
				cfg.Default = ""
			}
			r := start(t, goals("g"), init, a, service("ready", "ready"), g)
			if kind == "immediate" || kind == "equal default" {
				r.complete("a", api.Args{"x": "fallback"})
				r.complete("ready", api.Args{"ready": true})
				assert.Equal(t, "fallback", r.step("g").Inputs["x"])
				r.complete("g", nil)
				r.check("a", api.WorkSucceeded)
				r.settled()
				return
			}
			r.complete("ready", api.Args{"ready": true})
			r.expire()
			if kind == "init" {
				assert.Equal(t, "init", r.step("g").Inputs["x"])
			} else {
				assert.NotContains(t, r.step("g").Inputs, "x")
			}
			r.complete("a", api.Args{"x": "late"})
			r.complete("g", nil)
			r.undo("a")
			r.settled()
		})
	}
}

func TestUnusedRetry(t *testing.T) {
	a := provider("a", "x")
	a.HTTP.Compensate.Mode = api.ActionModeSync
	a.WorkConfig = &api.WorkConfig{
		MaxRetries:  1,
		InitBackoff: windowMS,
		MaxBackoff:  windowMS,
		BackoffType: api.BackoffTypeFixed,
	}
	r := start(t, goals("g"), nil, a, optional("g", "x", api.InputCollectFirst))
	var calls atomic.Int32
	r.environment.MockClient.SetCompensate("a",
		func(*api.Step, api.Args, api.Metadata) error {
			if calls.Add(1) == 1 {
				return api.ErrWorkNotCompleted
			}
			return nil
		},
	)
	r.expire()
	r.restart()
	r.complete("g", nil)
	fs, token := r.item("a")
	r.environment.WaitFor(wait.CompRetryScheduled(fs), func() {
		r.complete("a", api.Args{"x": "late"})
	})
	r.check("a", api.WorkCompPending)
	r.restart()
	assert.True(t, r.state().DeactivatedAt.IsZero())
	assert.EqualValues(t, 1, calls.Load())
	r.elapsed.Add(windowMS)
	r.environment.WaitFor(wait.FlowDeactivated(r.flowID), func() {
		assert.NoError(t, r.environment.Engine.Start())
	})
	r.check("a", api.WorkCompensated)
	assert.Equal(t, 1, r.step("a").WorkItems[token].RetryCount)
	assert.EqualValues(t, 2, calls.Load())
	r.settled()
}

func TestUnusedFailure(t *testing.T) {
	r := start(t, goals("g"), nil, provider("a", "x"), optional("g", "x", api.InputCollectFirst))
	r.expire()
	r.complete("g", nil)
	r.complete("a", api.Args{"x": "late"})
	fs, token := r.item("a")
	attempt := api.Attempt{Token: token}
	assert.NoError(t, r.environment.Engine.NotCompleteCompensation(fs, attempt, "retry"))
	assert.NoError(t, r.environment.Engine.RecoverFlow(r.flowID))
	r.check("a", api.WorkCompPending)
	assert.True(t, r.state().DeactivatedAt.IsZero())
	assert.NoError(t, r.environment.Engine.FailCompensation(fs, token, "permanent"))
	assert.NoError(t, r.environment.Engine.CompleteCompensation(fs, token))
	r.check("a", api.WorkCompFailed)
	r.settled()
}

func TestPendingUsage(t *testing.T) {
	g := service("goal")
	g.Attributes["x"] = &api.AttributeSpec{Role: api.RoleRequired}
	g.Attributes["ready"] = &api.AttributeSpec{Role: api.RoleRequired}
	r := start(t,
		goals("goal"), nil, provider("a", "x"), provider("b", "x"), service("ready", "ready"), g)
	r.complete("a", api.Args{"x": "first"})
	r.complete("b", api.Args{"x": "second"})
	assert.Equal(t, api.StepPending, r.step("goal").Status)
	r.check("a", api.WorkSucceeded)
	r.check("b", api.WorkSucceeded)
	r.complete("ready", api.Args{"ready": true})
	assert.Equal(t, "first", r.step("goal").Inputs["x"])
	r.check("b", api.WorkCompensating)
	r.complete("goal", nil)
	r.undo("b")
	r.check("a", api.WorkSucceeded)
	r.settled()
}

func TestAnyUsage(t *testing.T) {
	t.Run("values no match accepts are undone", func(t *testing.T) {
		g := requires(service("goal"), "x")
		g.Attributes["x"].Required = &api.RequiredConfig{Collect: api.InputCollectAny}
		g.Attributes["x"].Match = helpers.ArgEx("value > 1")
		r := start(t, goals("goal"), nil, provider("a", "x"), provider("b", "x"), g)
		r.complete("a", api.Args{"x": 1})
		r.complete("b", api.Args{"x": 2})
		assert.Equal(t, api.Args{"x": []any{2}}, r.step("goal").Inputs)
		r.complete("goal", nil)
		r.undo("a")
		r.check("b", api.WorkSucceeded)
		r.settled()
	})
	t.Run("expiry falls back while a provider is outstanding", func(t *testing.T) {
		g := optional("goal", "x", api.InputCollectAny)
		r := start(t, goals("goal"), nil, provider("a", "x"), g)
		r.expire()
		assert.Equal(t, "fallback", r.step("goal").Inputs["x"])
		r.complete("a", nil)
		r.complete("goal", nil)
		r.undo("a")
		r.settled()
	})
}

func (r *run) restart() {
	r.test.Helper()
	env := r.environment
	deps := env.Dependencies()
	r.test.Cleanup(deps.EventHub.Close)
	deps.Clock = env.Engine.Now
	assert.NoError(r.test, env.Engine.Stop())
	eng, err := engine.New(env.Config, deps, env.OpenBackend)
	assert.NoError(r.test, err)
	env.Engine = eng
	assert.NoError(r.test, eng.RecoverFlow(r.flowID))
}

func (r *run) state() api.FlowState {
	r.test.Helper()
	fl, err := r.environment.Engine.GetFlowState(r.flowID)
	assert.NoError(r.test, err)
	return fl
}

func (r *run) step(sid api.StepID) api.ExecutionState {
	r.test.Helper()
	return r.state().Executions[sid]
}

func (r *run) item(sid api.StepID) (api.FlowStep, api.Token) {
	r.test.Helper()
	items := r.step(sid).WorkItems
	assert.Len(r.test, items, 1)
	for token := range items {
		return api.FlowStep{
			FlowID: r.flowID,
			StepID: sid,
		}, token
	}
	return api.FlowStep{}, ""
}

func (r *run) child(sid api.StepID) *run {
	r.test.Helper()
	_, token := r.item(sid)
	res := *r
	res.flowID = r.flowID + ":" + api.FlowID(sid) + ":" + api.FlowID(token)
	return &res
}

func (r *run) complete(sid api.StepID, out api.Args) {
	r.test.Helper()
	fs, token := r.item(sid)
	attempt := api.Attempt{Token: token}
	assert.NoError(r.test, r.environment.Engine.CompleteWork(fs, attempt, out, nil))
}

func (r *run) fail(sid api.StepID) {
	r.test.Helper()
	fs, token := r.item(sid)
	attempt := api.Attempt{Token: token}
	assert.NoError(r.test, r.environment.Engine.FailWork(fs, attempt, assert.AnError, nil))
}

func (r *run) retry(sid api.StepID) {
	r.test.Helper()
	_, token := r.item(sid)
	r.retryItem(sid, token)
}

func (r *run) expire() {
	r.test.Helper()
	r.elapsed.Add(windowMS)
	assert.NoError(r.test, r.environment.Engine.RecoverFlow(r.flowID))
}

func (r *run) check(sid api.StepID, status api.WorkStatus) {
	r.test.Helper()
	_, token := r.item(sid)
	assert.Equal(r.test, status, r.step(sid).WorkItems[token].Status)
}

func (r *run) undo(sid api.StepID) {
	r.test.Helper()
	r.check(sid, api.WorkCompensating)
	assert.True(r.test, r.state().DeactivatedAt.IsZero())
	fs, token := r.item(sid)
	assert.NoError(r.test, r.environment.Engine.CompleteCompensation(fs, token))
	r.check(sid, api.WorkCompensated)
}

func (r *run) settled() {
	r.test.Helper()
	assert.Equal(r.test, api.FlowCompleted, r.state().Status)
	r.deactivated()
}

func (r *run) deactivated() {
	r.test.Helper()
	fl := r.state()
	assert.False(r.test, fl.DeactivatedAt.IsZero())
	for _, ex := range fl.Executions {
		assert.True(r.test, policy.StepTerminal(ex.Status))
	}
}

func (r *run) unstarted(ids ...api.StepID) {
	r.test.Helper()
	assert.Equal(r.test, api.FlowFailed, r.state().Status)
	for _, sid := range ids {
		ex := r.step(sid)
		assert.Equal(r.test, api.StepSkipped, ex.Status)
		assert.Equal(r.test, engine.ErrFlowFailed.Error(), ex.Error)
		assert.Empty(r.test, ex.WorkItems)
	}
}

func (r *run) swept(ids ...api.StepID) {
	r.test.Helper()
	evs, err := r.environment.Engine.GetFlowEvents(r.flowID)
	assert.NoError(r.test, err)
	var order []api.EventType
	for _, ev := range evs {
		switch typ := api.EventType(ev.Type); typ {
		case api.EventTypeFlowCompleted, api.EventTypeFlowFailed, api.EventTypeStepSkipped,
			api.EventTypeFlowDeactivated:
			order = append(order, typ)
		}
	}
	want := []api.EventType{api.EventTypeFlowFailed}
	for range ids {
		want = append(want, api.EventTypeStepSkipped)
	}
	assert.Equal(r.test, append(want, api.EventTypeFlowDeactivated), order)
	var skipped []api.StepID
	for _, ev := range r.events[api.StepSkippedEvent](api.EventTypeStepSkipped) {
		skipped = append(skipped, ev.StepID)
	}
	assert.ElementsMatch(r.test, ids, skipped)
	r.unstarted(ids...)
}

func (r *run) begin(targets api.Goals, init api.InitArgs) {
	r.test.Helper()
	err := r.environment.Engine.StartFlow(api.CreateFlowRequest{
		ID:    r.flowID,
		Goals: targets,
		Init:  init,
	})
	assert.NoError(r.test, err)
}

func (r *run) stepFailures(sid api.StepID) int {
	r.test.Helper()
	var n int
	for _, ev := range r.events[api.StepFailedEvent](api.EventTypeStepFailed) {
		if ev.StepID == sid {
			n++
		}
	}
	return n
}

func (r *run) compensated(sid api.StepID, tkn api.Token) bool {
	r.test.Helper()
	for _, ev := range r.events[api.CompStartedEvent](api.EventTypeCompStarted) {
		if ev.StepID == sid && ev.Token == tkn {
			return true
		}
	}
	return false
}

func (r *run) events[T any](typ api.EventType) []T {
	r.test.Helper()
	evs, err := r.environment.Engine.GetFlowEvents(r.flowID)
	assert.NoError(r.test, err)
	var res []T
	for _, ev := range evs {
		if api.EventType(ev.Type) != typ {
			continue
		}
		var data T
		assert.NoError(r.test, json.Unmarshal(ev.Data, &data))
		res = append(res, data)
	}
	return res
}

func (r *run) feed(id api.FeedID) any {
	r.test.Helper()
	res, err := r.environment.Engine.GetFeed(id)
	assert.NoError(r.test, err)
	return res.State.Value
}

func start(t *testing.T, targets api.Goals, init api.InitArgs, steps ...*api.Step) *run {
	t.Helper()
	r := prepare(t, steps...)
	r.begin(targets, init)
	return r
}

func prepare(t *testing.T, steps ...*api.Step) *run {
	t.Helper()
	elapsed := &atomic.Int64{}
	base := time.Now().UTC()
	env := helpers.NewTestEngineWithDeps(t, engine.Dependencies{
		Clock: func() time.Time {
			return base.Add(time.Duration(elapsed.Load()) * time.Millisecond)
		},
	})
	t.Cleanup(env.Cleanup)
	assert.NoError(t, env.Engine.RegisterSteps(steps...))
	return &run{
		test:        t,
		environment: env,
		flowID:      "usage",
		elapsed:     elapsed,
	}
}

func callback(t *testing.T, urls <-chan string) (api.Token, string) {
	t.Helper()
	select {
	case url := <-urls:
		path, secret, ok := strings.Cut(url, "/invoke/")
		assert.True(t, ok)
		return api.Token(path[strings.LastIndexByte(path, '/')+1:]), secret
	case <-time.After(wait.DefaultTimeout):
		t.Fatal("timeout waiting for invocation")
		return "", ""
	}
}

func goals(ids ...api.StepID) api.Goals {
	return api.Goals{Steps: ids}
}

func service(sid api.StepID, outputs ...api.Name) *api.Step {
	st := helpers.NewStepWithOutputs(sid, outputs...)
	st.HTTP.Invoke.Mode = api.ActionModeAsync
	return st
}

func provider(sid api.StepID, output api.Name) *api.Step {
	st := service(sid, output)
	st.Handling = api.HandlingCompensated
	st.HTTP.Compensate = &api.HTTPAction{
		Endpoint: "http://test:8080/undo",
		Mode:     api.ActionModeAsync,
	}
	return st
}

func optional(sid api.StepID, name api.Name, mode api.InputCollect) *api.Step {
	st := service(sid)
	st.Attributes[name] = &api.AttributeSpec{
		Role: api.RoleOptional,
		Optional: &api.OptionalConfig{
			Collect:  mode,
			Default:  `"fallback"`,
			Deadline: windowMS,
		},
	}
	return st
}
