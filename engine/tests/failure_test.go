package tests

import (
	"errors"
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

const (
	reasonRuns        = 10
	minScriptRuns     = 10
	missingOutputRuns = 100
)

// TestChildMissingOutputReason checks that missing outputs are reported in mapped name order
func TestChildMissingOutputReason(t *testing.T) {
	s := helpers.NewScriptStep("s", helpers.Lua("return {}"), "x", "y")
	p := nested("p", "s")
	for name, mapped := range map[api.Name]string{"a": "y", "b": "x"} {
		p.Attributes[name] = &api.AttributeSpec{
			Role:   api.RoleOutput,
			Output: &api.OutputConfig{Mapping: &api.MappingConfig{Name: mapped}},
		}
	}
	r := prepare(t, s, p)
	for i := range missingOutputRuns {
		r.flowID = api.FlowID("missing" + strconv.Itoa(i))
		r.begin(goals("p"), nil)
		assert.Equal(t, "step p failed: flow output missing: x", r.state().Error)
	}
}

// TestPartialFlowFailure tests that when one Step in a Flow fails, independent Steps complete
// successfully while dependent Steps fail
func TestPartialFlowFailure(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueB", "valueC")

		stepB := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueB"}})
		stepB.ID = "step-b"
		stepB.WorkConfig = &api.WorkConfig{
			MaxRetries:  1,
			InitBackoff: 1,
			MaxBackoff:  1,
			BackoffType: api.BackoffTypeFixed,
		}
		stepB.Attributes["outputB"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		stepC := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueC"}})
		stepC.ID = "step-c"
		stepC.Attributes["outputC"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		stepD := helpers.NewTestStepWithArgs(helpers.StepArgs{
			Required: []api.Name{"outputB", "outputC"},
		})
		stepD.ID = "step-d"
		stepD.Attributes["result"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, env.Engine.RegisterStep(stepA))
		assert.NoError(t, env.Engine.RegisterStep(stepB))
		assert.NoError(t, env.Engine.RegisterStep(stepC))
		assert.NoError(t, env.Engine.RegisterStep(stepD))

		env.MockClient.SetResponse("step-a", api.Args{
			"valueB": "b-val",
			"valueC": "c-val",
		})
		// C's output is only published while D still needs it, and B failing fails D, so B holds
		// its failure until C has completed
		releaseB := make(chan struct{})
		env.MockClient.SetInvoke("step-b",
			func(*api.Step, api.Args, api.Metadata) (api.Args, error) {
				<-releaseB
				return nil, api.ErrWorkNotCompleted
			},
		)
		env.MockClient.SetResponse("step-c", api.Args{"outputC": "C-result"})
		env.MockClient.SetResponse("step-d", api.Args{"result": "done"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"step-d"}},
			Steps: api.Steps{
				"step-a": stepA,
				"step-b": stepB,
				"step-c": stepC,
				"step-d": stepD,
			},
			Attributes: api.AttributeGraph{
				"valueB": &api.AttributeEdges{
					Providers: []api.StepID{"step-a"},
					Consumers: []api.StepID{"step-b"},
				},
				"valueC": &api.AttributeEdges{
					Providers: []api.StepID{"step-a"},
					Consumers: []api.StepID{"step-c"},
				},
				"outputB": &api.AttributeEdges{
					Providers: []api.StepID{"step-b"},
					Consumers: []api.StepID{"step-d"},
				},
				"outputC": &api.AttributeEdges{
					Providers: []api.StepID{"step-c"},
					Consumers: []api.StepID{"step-d"},
				},
			},
		}

		id := api.FlowID("test-partial-failure")
		fsC := api.FlowStep{
			FlowID: id,
			StepID: "step-c",
		}
		env.WaitFor(wait.StepTerminal(fsC), func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		fl := env.WaitForFlowStatus(id, func() {
			close(releaseB)
		})

		assert.Equal(t, api.FlowFailed, fl.Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)

		assert.Equal(t, api.StepFailed, fl.Executions["step-b"].Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-c"].Status)

		assert.Equal(t, api.StepFailed, fl.Executions["step-d"].Status)

		assert.Equal(t, "b-val", fl.Attributes["valueB"][0].Value)
		assert.Equal(t, "c-val", fl.Attributes["valueC"][0].Value)
		assert.Equal(t, "C-result", fl.Attributes["outputC"][0].Value)
		assert.NotContains(t, fl.Attributes, "outputB")
		assert.NotContains(t, fl.Attributes, "result")

		invocations := env.MockClient.GetInvocations()
		assert.Contains(t, invocations, api.StepID("step-a"))
		assert.Contains(t, invocations, api.StepID("step-b"))
		assert.Contains(t, invocations, api.StepID("step-c"))
		assert.NotContains(t, invocations, api.StepID("step-d"))
	})
}

// TestWorkItemFailFast verifies that when any Work Item permanently fails, the Step fails
// immediately and remaining pending items are never started
func TestWorkItemFailFast(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		provider1 := helpers.NewStepWithOutputs("ff-provider-1", "items")
		provider2 := helpers.NewStepWithOutputs("ff-provider-2", "items")
		provider3 := helpers.NewStepWithOutputs("ff-provider-3", "items")

		consumer := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"items"}})
		consumer.ID = "ff-consumer"
		consumer.Attributes["items"].Required = &api.RequiredConfig{
			ForEach: true,
			Collect: api.InputCollectAll,
		}
		consumer.WorkConfig = &api.WorkConfig{Parallelism: 1}

		assert.NoError(t, env.Engine.RegisterStep(provider1))
		assert.NoError(t, env.Engine.RegisterStep(provider2))
		assert.NoError(t, env.Engine.RegisterStep(provider3))
		assert.NoError(t, env.Engine.RegisterStep(consumer))

		env.MockClient.SetResponse(provider1.ID, api.Args{"items": "a"})
		env.MockClient.SetResponse(provider2.ID, api.Args{"items": "b"})
		env.MockClient.SetResponse(provider3.ID, api.Args{"items": "c"})
		env.MockClient.SetError(consumer.ID, errors.New("boom"))

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{consumer.ID}},
			Steps: api.Steps{
				provider1.ID: provider1,
				provider2.ID: provider2,
				provider3.ID: provider3,
				consumer.ID:  consumer,
			},
			Attributes: api.AttributeGraph{
				"items": &api.AttributeEdges{
					Providers: []api.StepID{provider1.ID, provider2.ID, provider3.ID},
					Consumers: []api.StepID{consumer.ID},
				},
			},
		}

		id := api.FlowID("test-workitem-failfast")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})

		assert.Equal(t, api.FlowFailed, fl.Status)
		assert.Equal(t, api.StepFailed, fl.Executions[consumer.ID].Status)

		count := 0
		for _, sid := range env.MockClient.GetInvocations() {
			if sid == consumer.ID {
				count++
			}
		}
		assert.Equal(t, 1, count)
	})
}

func TestUnreachableStep(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("provider-step", "value")

		stepB := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"value"}})
		stepB.ID = "consumer-step"
		stepB.Attributes["result"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, env.Engine.RegisterStep(stepA))
		assert.NoError(t, env.Engine.RegisterStep(stepB))

		env.MockClient.SetError(stepA.ID, errors.New("boom"))

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{stepB.ID}},
			Steps: api.Steps{
				stepA.ID: stepA,
				stepB.ID: stepB,
			},
			Attributes: api.AttributeGraph{
				"value": &api.AttributeEdges{
					Providers: []api.StepID{stepA.ID},
					Consumers: []api.StepID{stepB.ID},
				},
				"result": &api.AttributeEdges{
					Providers: []api.StepID{stepB.ID},
					Consumers: []api.StepID{},
				},
			},
		}

		fl := env.WaitForFlowStatus("wf-unreachable", func() {
			err := env.Engine.StartPlan("wf-unreachable", pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowFailed, fl.Status)

		assert.Equal(t, api.StepFailed, fl.Executions[stepA.ID].Status)
		assert.Equal(t, api.StepFailed, fl.Executions[stepB.ID].Status)
		assert.Equal(t, "required input no longer available", fl.Executions[stepB.ID].Error)
		assert.NotContains(t, env.MockClient.GetInvocations(), stepB.ID)
	})
}

func TestSkippedProviderCascade(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		orderCreator := helpers.NewStepWithPredicate("order-creator", "false", "order")

		paymentProcessor := helpers.NewTestStepWithArgs(helpers.StepArgs{
			Required: []api.Name{"order"},
		})
		paymentProcessor.ID = "payment-processor"
		paymentProcessor.Attributes["payment"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		stockReservation := helpers.NewTestStepWithArgs(helpers.StepArgs{
			Required: []api.Name{"order"},
		})
		stockReservation.ID = "stock-reservation"
		stockReservation.Attributes["reservation"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		notificationSender := helpers.NewTestStepWithArgs(helpers.StepArgs{
			Required: []api.Name{"payment", "reservation"},
		})
		notificationSender.ID = "notification-sender"
		notificationSender.Attributes["notified"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, env.Engine.RegisterStep(orderCreator))
		assert.NoError(t, env.Engine.RegisterStep(paymentProcessor))
		assert.NoError(t, env.Engine.RegisterStep(stockReservation))
		assert.NoError(t, env.Engine.RegisterStep(notificationSender))

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{notificationSender.ID}},
			Steps: api.Steps{
				orderCreator.ID:       orderCreator,
				paymentProcessor.ID:   paymentProcessor,
				stockReservation.ID:   stockReservation,
				notificationSender.ID: notificationSender,
			},
			Attributes: api.AttributeGraph{
				"order": {
					Providers: []api.StepID{orderCreator.ID},
					Consumers: []api.StepID{paymentProcessor.ID, stockReservation.ID},
				},
				"payment": {
					Providers: []api.StepID{paymentProcessor.ID},
					Consumers: []api.StepID{notificationSender.ID},
				},
				"reservation": {
					Providers: []api.StepID{stockReservation.ID},
					Consumers: []api.StepID{notificationSender.ID},
				},
				"notified": {
					Providers: []api.StepID{notificationSender.ID},
					Consumers: []api.StepID{},
				},
			},
		}

		fl := env.WaitForFlowStatus("wf-skipped-provider", func() {
			err := env.Engine.StartPlan("wf-skipped-provider", pl)
			assert.NoError(t, err)
		})

		assert.Equal(t, api.FlowFailed, fl.Status)
		assert.Equal(t, api.StepSkipped, fl.Executions[orderCreator.ID].Status)

		for _, sid := range []api.StepID{
			paymentProcessor.ID,
			stockReservation.ID,
			notificationSender.ID,
		} {
			assert.Equal(t, api.StepFailed, fl.Executions[sid].Status)
			assert.Equal(t, "required input no longer available", fl.Executions[sid].Error)
		}

		invocations := env.MockClient.GetInvocations()
		assert.Empty(t, invocations)
	})
}

func TestFailureReason(t *testing.T) {
	broken := func(sid api.StepID) *api.Step {
		return helpers.NewScriptStep(sid, helpers.ArgEx("1 / 0"))
	}
	skipped := service("a", "x")
	skipped.Predicate = helpers.ArgEx("false")
	tolerant := optional("b", "x", api.InputCollectFirst)
	either := requires(service("b"), "x")
	every := requires(service("b"), "x")
	every.Attributes["x"].Required = &api.RequiredConfig{Collect: api.InputCollectAll}
	collected := requires(service("b"), "x")
	collected.Attributes["x"].Required = &api.RequiredConfig{Collect: api.InputCollectAny}
	sideInput := requires(optional("c", "q", api.InputCollectFirst), "w")
	pruned := requires(optional("b", "x", api.InputCollectFirst), "y")
	pruned.Attributes["y"].Match = helpers.ArgEx("false")
	requiresMatch := requires(service("b"), "y")
	requiresMatch.Attributes["y"].Match = helpers.ArgEx("false")
	brokenMatch := requires(service("g"), "x", "k")
	brokenMatch.Attributes["k"].Match = helpers.ArgEx("value / 0 > 1")

	for _, tt := range []struct {
		name  string
		goals []api.Goals
		steps []*api.Step
		act   func(*run)
		want  api.StepID
	}{
		{
			name:  "provider fails",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{
				service("a", "x"), requires(service("z", "y"), "x"), requires(service("b"), "y"),
			},
			act:  func(r *run) { r.fail("a") },
			want: "a",
		},
		{
			name:  "provider omits output",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{
				service("a", "x"), requires(service("z", "y"), "x"), requires(service("b"), "y"),
			},
			act:  func(r *run) { r.complete("a", nil) },
			want: "z",
		},
		{
			name:  "provider skipped",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{
				skipped, requires(service("z", "y"), "x"), requires(service("b"), "y"),
			},
			act:  func(*run) {},
			want: "z",
		},
		{
			name:  "optional provider tolerated",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{service("a", "x"), tolerant},
			act: func(r *run) {
				r.fail("a")
				r.fail("b")
			},
			want: "b",
		},
		{
			name:  "unrelated unreachable step",
			goals: []api.Goals{goals("c")},
			steps: []*api.Step{
				service("a", "x", "w"), requires(service("b", "q"), "x"), sideInput,
			},
			act:  func(r *run) { r.complete("a", nil) },
			want: "c",
		},
		{
			name:  "last of several providers",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{service("a", "x"), service("c", "x"), either},
			act: func(r *run) {
				r.fail("c")
				r.fail("a")
			},
			want: "a",
		},
		{
			name:  "last provider omits output",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{service("a", "x"), service("c", "x"), either},
			act: func(r *run) {
				r.fail("c")
				r.complete("a", nil)
			},
			want: "b",
		},
		{
			name:  "one of all providers",
			goals: []api.Goals{goals("b"), goals("f")},
			steps: []*api.Step{
				service("a", "x"), service("c", "x"), every, requires(service("f"), "x"),
			},
			act: func(r *run) {
				r.fail("c")
				r.fail("a")
			},
			want: "a",
		},
		{
			name:  "all providers with one still active",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{
				service("a", "x"), service("c", "x"), service("d", "x"), every,
			},
			act: func(r *run) {
				r.complete("a", api.Args{"x": 1})
				r.fail("c")
			},
			want: "c",
		},
		{
			name:  "any provider tolerated",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{service("a", "x"), collected},
			act: func(r *run) {
				r.fail("a")
				r.fail("b")
			},
			want: "b",
		},
		{
			name:  "match error after provider failed",
			goals: []api.Goals{goals("g")},
			steps: []*api.Step{service("a", "x"), service("z", "k"), brokenMatch},
			act: func(r *run) {
				r.fail("a")
				r.complete("z", api.Args{"k": 1})
			},
			want: "g",
		},
		{
			name:  "fallback fails",
			goals: []api.Goals{goals("a"), goals("b")},
			steps: []*api.Step{service("a"), service("b")},
			act: func(r *run) {
				r.fail("a")
				r.fail("b")
			},
			want: "b",
		},
		{
			name:  "fallback already impossible",
			goals: []api.Goals{goals("b"), goals("c")},
			steps: []*api.Step{service("a", "x"), tolerant, requires(service("c"), "x")},
			act: func(r *run) {
				r.fail("a")
				r.fail("b")
			},
			want: "b",
		},
		{
			name:  "provider shared by goal sets",
			goals: []api.Goals{goals("b"), goals("c")},
			steps: []*api.Step{
				service("a", "x"), requires(service("b"), "x"), requires(service("c"), "x"),
			},
			act:  func(r *run) { r.fail("a") },
			want: "a",
		},
		{
			name:  "goals blocked together",
			goals: []api.Goals{goals("c", "b")},
			steps: []*api.Step{
				service("a", "x", "y"), requires(service("b"), "x"), requires(service("c"), "y"),
			},
			act:  func(r *run) { r.complete("a", nil) },
			want: "b",
		},
		{
			name:  "one transaction",
			goals: []api.Goals{goals("a"), goals("b"), goals("c")},
			steps: []*api.Step{broken("a"), broken("b"), broken("c")},
			act:   func(*run) {},
			want:  "c",
		},
		{
			name:  "fallback pruned by match",
			goals: []api.Goals{goals("a"), goals("b")},
			steps: []*api.Step{service("a"), service("c", "y"), requiresMatch},
			act: func(r *run) {
				r.fail("a")
				r.complete("c", api.Args{"y": 1})
			},
			want: "a",
		},
		{
			name:  "goal pruned by match",
			goals: []api.Goals{goals("b")},
			steps: []*api.Step{service("a", "x"), service("c", "y"), pruned},
			act: func(r *run) {
				r.fail("a")
				r.complete("c", api.Args{"y": 1})
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for range reasonRuns {
				r := start(t, firstOf(tt.goals...), nil, tt.steps...)
				tt.act(r)
				want := engine.ErrFlowFailed.Error()
				if tt.want != "" {
					want = "step " + string(tt.want) + " failed: " + r.step(tt.want).Error
				}
				assert.Equal(t, api.FlowFailed, r.state().Status)
				assert.Equal(t, want, r.state().Error)
				r.restart()
				assert.Equal(t, want, r.state().Error)
			}
		})
	}
}

func TestGateStopsWaiting(t *testing.T) {
	all := requires(service("g"), "x")
	all.Attributes["x"].Required = &api.RequiredConfig{Collect: api.InputCollectAll}
	all.Attributes["x"].Match = helpers.ArgEx("true")
	first := requires(service("g"), "x", "k")
	first.Attributes["k"].Match = helpers.ArgEx("true")

	for _, tt := range []struct {
		name   string
		goal   *api.Step
		output api.Name
		status api.StepStatus
	}{
		{name: "all lost a provider", goal: all, output: "x", status: api.StepSkipped},
		{name: "first has a match", goal: first, output: "k", status: api.StepFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := start(t,
				firstOf(goals("g"), goals("f")), nil, tt.goal, service("a", "x"),
				service("b", tt.output), service("c", "w"), requires(service("f", tt.output), "w"))
			r.complete("b", api.Args{tt.output: 1})
			r.fail("a")
			assert.Equal(t, tt.status, r.step("g").Status)
			r.complete("c", api.Args{"w": 1})
			assert.Equal(t, api.StepActive, r.step("f").Status)
			r.restart()
			r.complete("f", api.Args{tt.output: 1})
			r.settled()
		})
	}
}

func TestUnneededTogether(t *testing.T) {
	r := prepare(t, service("g"), service("a", "x"), requires(service("f"), "x"))
	for i := range reasonRuns {
		r.flowID = api.FlowID(strconv.Itoa(i))
		r.begin(firstOf(goals("g"), goals("f")), nil)
		r.complete("g", nil)
		for _, sid := range []api.StepID{"a", "f"} {
			assert.Equal(t, api.StepSkipped, r.step(sid).Status)
			assert.Equal(t, engine.ErrOutputsNotNeeded.Error(), r.step(sid).Error)
		}
		r.settled()
	}
}

func TestGateError(t *testing.T) {
	for _, mode := range []api.InputCollect{
		api.InputCollectFirst, api.InputCollectLast, api.InputCollectAll,
	} {
		t.Run(string(mode), func(t *testing.T) {
			g := requires(service("g"), "x", "k")
			g.Attributes["k"].Required = &api.RequiredConfig{Collect: mode}
			g.Attributes["k"].Match = helpers.ArgEx("value / 0 > 1")
			r := prepare(t,
				g, service("a", "x"), service("b", "k"), service("c", "w"),
				requires(service("f", "k"), "w"))
			for i := range reasonRuns {
				r.flowID = api.FlowID(strconv.Itoa(i))
				r.begin(firstOf(goals("g"), goals("f")), nil)
				r.fail("a")
				r.complete("b", api.Args{"k": 1})
				assert.Equal(t, api.StepFailed, r.step("g").Status)
				assert.Contains(t, r.step("g").Error, engine.ErrMatchEvalFailed.Error())
				r.complete("c", api.Args{"w": 1})
				assert.Equal(t, api.StepActive, r.step("f").Status)
				r.restart()
				r.complete("f", api.Args{"k": 1})
				r.settled()
			}
		})
	}
}

func TestInvalidResult(t *testing.T) {
	for _, tt := range []struct {
		name  string
		src   string
		valid bool
	}{
		{name: "not a number", src: "return {y = 0 / 0}"},
		{name: "nested infinity", src: "return {y = {{z = -1 / 0}}}"},
		{name: "script panic", src: "local t = {} t.t = t return {y = t}"},
		{name: "valid", src: "return {y = 1}", valid: true},
	} {
		for _, inner := range []bool{false, true} {
			t.Run(tt.name+" nested "+strconv.FormatBool(inner), func(t *testing.T) {
				st := requires(helpers.NewScriptStep("s", helpers.Lua(tt.src), "y"), "x")
				goal := st.ID
				steps := []*api.Step{provider("a", "x"), service("f"), st}
				if inner {
					goal = "parent"
					steps = append(steps, requires(nested(goal, "s"), "x"))
				}
				r := start(t, firstOf(goals(goal), goals("f")), nil, steps...)
				r.complete("a", api.Args{"x": 1})
				assert.Equal(t, api.StepCompleted, r.step("a").Status)
				if tt.valid {
					r.check(goal, api.WorkSucceeded)
					r.check("a", api.WorkSucceeded)
					r.settled()
					return
				}
				r.check(goal, api.WorkFailed)
				assert.Equal(t, api.StepFailed, r.step(goal).Status)
				r.restart()
				r.complete("f", nil)
				r.undo("a")
				r.settled()
			})
		}
	}

	t.Run("memoized handler", func(t *testing.T) {
		st := service("s", "y")
		st.Handling = api.HandlingMemoized
		r := start(t, goals("s"), nil, st)
		r.complete("s", api.Args{"y": math.NaN()})
		r.check("s", api.WorkFailed)
		assert.Equal(t, api.FlowFailed, r.state().Status)
		again := *r
		again.flowID = "again"
		again.begin(goals("s"), nil)
		again.check("s", api.WorkActive)
	})
}

func TestScriptHealth(t *testing.T) {
	for _, tt := range []struct {
		name string
		src  string
	}{
		{name: "invalid outputs", src: "if x == 1 then return {y = 1} end return {y = 0 / 0}"},
		{name: "script failure", src: `if x == 1 then return {y = 1} end error("declined")`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			st := requires(helpers.NewScriptStep("s", helpers.Lua(tt.src), "y"), "x")
			r := prepare(t, st)
			r.runScript(api.FlowFailed, minScriptRuns-1)
			assert.Equal(t, api.HealthHealthy, r.scriptHealth().Status)
			r.runScript(api.FlowFailed, 1)
			h := r.scriptHealth()
			assert.Equal(t, api.HealthUnhealthy, h.Status)
			assert.Contains(t, h.Error, builtins.ErrScriptFailing.Error())

			r.runScript(api.FlowCompleted, 2*minScriptRuns)
			assert.Equal(t, api.HealthUnhealthy, r.scriptHealth().Status)
			r.runScript(api.FlowCompleted, minScriptRuns)
			assert.Equal(t, api.HealthHealthy, r.scriptHealth().Status)
			r.runScript(api.FlowFailed, 1)
			assert.Equal(t, api.HealthUnhealthy, r.scriptHealth().Status)
		})
	}

	t.Run("failure rate at the limit", func(t *testing.T) {
		src := "if x == 1 then return {y = 1} end return {y = 0 / 0}"
		st := requires(helpers.NewScriptStep("s", helpers.Lua(src), "y"), "x")
		r := prepare(t, st)
		r.runScript(api.FlowCompleted, 15)
		r.runScript(api.FlowFailed, 3)
		assert.Equal(t, api.HealthHealthy, r.scriptHealth().Status)
		for range 2 {
			r.runScript(api.FlowFailed, 1)
			assert.Equal(t, api.HealthUnhealthy, r.scriptHealth().Status)
		}
	})

	t.Run("updated script", func(t *testing.T) {
		st := requires(helpers.NewScriptStep("s", helpers.Lua("return {y = 0 / 0}"), "y"), "x")
		r := prepare(t, st)
		r.runScript(api.FlowFailed, minScriptRuns)
		assert.Equal(t, api.HealthUnhealthy, r.scriptHealth().Status)
		fixed := requires(helpers.NewScriptStep("s", helpers.Lua("return {y = x}"), "y"), "x")
		assert.NoError(t, r.environment.Engine.UpdateStep(fixed))
		assert.Equal(t, api.HealthHealthy, r.scriptHealth().Status)
	})

	t.Run("earlier script", func(t *testing.T) {
		st := requires(helpers.NewScriptStep("s", helpers.Lua("return {y = 0 / 0}"), "y"), "x")
		r := prepare(t, st)
		eng := r.environment.Engine
		pl, err := eng.CreatePlan(api.ExecutionPlanRequest{
			Goals: goals("s"),
			Init:  api.InitArgs{"x": {1}},
		})
		assert.NoError(t, err)
		fixed := requires(helpers.NewScriptStep("s", helpers.Lua("return {y = x}"), "y"), "x")
		assert.NoError(t, eng.UpdateStep(fixed))
		for range minScriptRuns {
			r.flowID += "+"
			assert.NoError(t, eng.StartPlan(r.flowID, pl))
			assert.Equal(t, api.FlowFailed, r.state().Status)
		}
		assert.Equal(t, api.HealthHealthy, r.scriptHealth().Status)
	})

	t.Run("memoized results", func(t *testing.T) {
		src := "if x == 1 then return {y = 1} end return {y = 0 / 0}"
		st := requires(helpers.NewScriptStep("s", helpers.Lua(src), "y"), "x")
		st.Handling = api.HandlingMemoized
		r := prepare(t, st)
		r.runScript(api.FlowFailed, minScriptRuns)
		r.runScript(api.FlowCompleted, 2*minScriptRuns)
		assert.Equal(t, api.HealthUnhealthy, r.scriptHealth().Status)
	})
}

func TestUsageOrder(t *testing.T) {
	costs := []float64{math.MaxFloat64, math.MaxFloat64, -math.MaxFloat64}

	t.Run("nested flow", func(t *testing.T) {
		r := prepare(t,
			service("a", "x"), requires(service("b", "y"), "x"), requires(service("c"), "y"),
			nested("parent", "c"))
		for i := range reasonRuns {
			r.flowID = api.FlowID(strconv.Itoa(i))
			r.begin(goals("parent"), nil)
			_, token := r.item("parent")
			child := r.child("parent")
			for i, sid := range []api.StepID{"a", "b", "c"} {
				fs, tkn := child.item(sid)
				attempt := api.Attempt{Token: tkn}
				out := api.Args{"x": 1, "y": 1}
				usage := api.Usage{"cost": costs[i]}
				assert.NoError(t, r.environment.Engine.CompleteWork(fs, attempt, out, usage))
			}
			assert.Equal(t,
				api.Usage{"cost": math.MaxFloat64}, r.step("parent").WorkItems[token].Usage)
			assert.Empty(t, r.events[api.ChildUsageUpdatedEvent](api.EventTypeChildUsageUpdated))
			r.settled()
		}
	})

	t.Run("work metric", func(t *testing.T) {
		st := forEach(service("s"), len(costs), "items")
		st.Attributes["cost"] = &api.AttributeSpec{
			Role:   api.RoleMetric,
			Metric: &api.MetricConfig{Selector: helpers.ArgEx("work.usage.cost")},
		}
		r := prepare(t, st)
		for i := range reasonRuns {
			r.flowID = api.FlowID(strconv.Itoa(i))
			r.begin(goals("s"), api.InitArgs{"items": {0, 1, 2}})
			fs := api.FlowStep{
				FlowID: r.flowID,
				StepID: "s",
			}
			next := 0
			for tkn := range r.step("s").WorkItems {
				attempt := api.Attempt{Token: tkn}
				usage := api.Usage{"cost": costs[next]}
				assert.NoError(t, r.environment.Engine.CompleteWork(fs, attempt, nil, usage))
				next++
			}
			assert.Equal(t,
				map[string]any{"step": "s", "value": math.MaxFloat64},
				r.state().Attributes["cost"][0].Value)
			r.settled()
		}
	})
}

func TestUsageOverflow(t *testing.T) {
	r := start(t,
		goals("parent"), nil, service("a", "x"), requires(service("b"), "x"), nested("parent", "b"))
	_, token := r.item("parent")
	child := r.child("parent")
	usage := api.Usage{"cost": math.MaxFloat64}
	for _, sid := range []api.StepID{"a", "b"} {
		fs, tkn := child.item(sid)
		attempt := api.Attempt{Token: tkn}
		assert.NoError(t, r.environment.Engine.CompleteWork(fs, attempt, api.Args{"x": 1}, usage))
	}
	assert.Equal(t, usage, r.step("parent").WorkItems[token].Usage)
	child.settled()
	r.settled()
	r.restart()
	assert.Equal(t, usage, r.step("parent").WorkItems[token].Usage)
}

func TestChildStartFailure(t *testing.T) {
	window := &api.AttributeSpec{
		Role: api.RoleOptional,
		Optional: &api.OptionalConfig{
			Collect:  api.InputCollectFirst,
			Deadline: windowMS,
		},
	}
	for _, tt := range []struct {
		name   string
		input  *api.AttributeSpec
		needs  api.Name
		settle func(*run)
		finish func(*run)
	}{
		{
			name:   "input the parent lacks",
			input:  &api.AttributeSpec{Role: api.RoleRequired},
			needs:  "z",
			settle: func(r *run) { r.complete("a", api.Args{"x": 1}) },
			finish: func(r *run) { r.undo("a") },
		},
		{
			name:   "provider fails",
			input:  window,
			needs:  "x",
			settle: func(r *run) { r.fail("a") },
			finish: func(*run) {},
		},
		{
			name:   "provider omits output",
			input:  window,
			needs:  "x",
			settle: func(r *run) { r.complete("a", nil) },
			finish: func(r *run) { r.undo("a") },
		},
		{
			name:   "window expires",
			input:  window,
			needs:  "x",
			settle: (*run).expire,
			finish: func(r *run) {
				r.complete("a", api.Args{"x": "late"})
				r.undo("a")
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := prepare(t, provider("a", "x"), service("f"))
			eng := r.environment.Engine
			child := requires(service("child"), tt.needs)
			child.Tags = api.Tags{"kind:inner"}
			assert.NoError(t, eng.RegisterStep(child))
			err := eng.RegisterSpace(api.Space{
				ID:   "inner",
				Name: "Inner",
				QBE:  api.SpaceQuery{{"kind:inner"}},
			})
			assert.NoError(t, err)
			parent := nested("parent", "child")
			parent.Flow.SpaceID = "inner"
			parent.Attributes["x"] = tt.input
			parent.Attributes["failures"] = &api.AttributeSpec{
				Role:   api.RoleMetric,
				Metric: &api.MetricConfig{Selector: helpers.ArgEx("work.failed")},
			}
			assert.NoError(t, eng.RegisterStep(parent))
			err = eng.RegisterFeed(&api.Feed{
				ID:         "failures",
				Name:       "Failures",
				Seed:       "0",
				Fold:       helpers.ArgEx("feed + failures.value"),
				Attributes: api.Slice[api.Name]{"failures"},
			})
			assert.NoError(t, err)
			r.begin(firstOf(goals("parent"), goals("f")), nil)
			tt.settle(r)
			r.unstartable("parent", tt.needs)
			assert.Equal(t, api.StepActive, r.step("f").Status)
			r.restart()
			tt.finish(r)
			r.complete("f", nil)
			r.settled()
			assert.EqualValues(t, 1, r.feed("failures"))
		})
	}

	t.Run("no fallback", func(t *testing.T) {
		child := requires(service("child"), "z")
		r := start(t, goals("parent"), nil, child, nested("parent", "child"))
		r.unstartable("parent", "z")
		assert.Equal(t, api.FlowFailed, r.state().Status)
		assert.Equal(t, "step parent failed: "+r.step("parent").Error, r.state().Error)
		r.deactivated()
	})

	t.Run("parallel items", func(t *testing.T) {
		child := requires(service("child"), "z")
		parent := forEach(nested("parent", "child"), 1, "items")
		init := api.InitArgs{"items": {"one", "two"}}
		r := start(t, goals("parent"), init, child, parent)
		assert.Equal(t, 1, r.stepFailures("parent"))
		assert.Len(t, r.step("parent").WorkItems, parallelItems)
		for _, work := range r.step("parent").WorkItems {
			assert.Equal(t, api.WorkFailed, work.Status)
		}
		assert.Equal(t, api.FlowFailed, r.state().Status)
		r.deactivated()
	})

	t.Run("nested deeper", func(t *testing.T) {
		child := requires(service("child"), "z")
		r := start(t,
			goals("parent"), nil, child, nested("middle", "child"), nested("parent", "middle"))
		middle := r.child("parent")
		middle.unstartable("middle", "z")
		middle.deactivated()
		assert.Equal(t, middle.state().Error, r.step("parent").Error)
		assert.Equal(t, api.FlowFailed, r.state().Status)
		r.deactivated()
	})
}

func (r *run) unstartable(sid api.StepID, missing api.Name) {
	r.test.Helper()
	ex := r.step(sid)
	assert.Equal(r.test, api.StepFailed, ex.Status)
	assert.Equal(r.test, 1, r.stepFailures(sid))
	assert.Contains(r.test, ex.Error, api.ErrRequiredInputs.Error())
	assert.Contains(r.test, ex.Error, string(missing))
	r.check(sid, api.WorkFailed)
}

func (r *run) runScript(want api.FlowStatus, count int) {
	r.test.Helper()
	x := 1
	if want == api.FlowFailed {
		x = 2
	}
	for range count {
		r.flowID += "+"
		r.begin(goals("s"), api.InitArgs{"x": {x}})
		assert.Equal(r.test, want, r.state().Status)
	}
}

func (r *run) scriptHealth() api.HealthState {
	r.test.Helper()
	h, err := r.environment.Engine.GetStepHealth("s")
	assert.NoError(r.test, err)
	assert.NoError(r.test, r.environment.Engine.RefreshStepHealth(nil))
	refreshed, err := r.environment.Engine.GetStepHealth("s")
	assert.NoError(r.test, err)
	assert.Equal(r.test, h.Status, refreshed.Status)
	return h
}

// firstOf chains Goal sets, each the fallback of the one before it
func firstOf(sets ...api.Goals) api.Goals {
	res := sets[0]
	if len(sets) > 1 {
		next := firstOf(sets[1:]...)
		res.Else = &next
	}
	return res
}

func requires(st *api.Step, names ...api.Name) *api.Step {
	for _, name := range names {
		st.Attributes[name] = &api.AttributeSpec{Role: api.RoleRequired}
	}
	return st
}

func nested(sid api.StepID, targets ...api.StepID) *api.Step {
	return &api.Step{
		ID:         sid,
		Name:       api.Name(sid),
		Type:       api.StepTypeFlow,
		Flow:       &api.FlowConfig{Goals: goals(targets...)},
		Attributes: api.AttributeSpecs{},
	}
}
