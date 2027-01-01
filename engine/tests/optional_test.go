package tests

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestClosedWindow tests that a value arriving after an optional input was decided is never tested,
// while an eligible one still reports its Match error
func TestClosedWindow(t *testing.T) {
	for _, collect := range []api.InputCollect{
		api.InputCollectFirst, api.InputCollectLast, api.InputCollectAll, api.InputCollectSome,
		api.InputCollectAny,
	} {
		for _, deadline := range []int64{0, windowMS} {
			g := optional("g", "x", collect)
			g.Attributes["x"].Optional.Deadline = deadline
			g.Attributes["x"].Match = helpers.ArgEx("1 / value > 0")
			g.Attributes["y"] = optional("g", "y", api.InputCollectFirst).Attributes["y"]
			g.Attributes["y"].Optional.Deadline = api.Hour
			steps := []*api.Step{g, service("a", "x"), service("b", "y")}

			t.Run(string(collect)+"/"+strconv.FormatInt(deadline, 10), func(t *testing.T) {
				r := start(t, goals("g", "a"), nil, steps...)
				r.elapsed.Add(deadline + 1)
				r.complete("a", api.Args{"x": 0})
				assert.Equal(t, api.StepPending, r.step("g").Status)
				r.restart()
				r.complete("b", api.Args{"y": 1})
				assert.Equal(t, api.Args{"x": "fallback", "y": 1}, r.step("g").Inputs)
				r.complete("g", nil)
				r.settled()
			})

			if deadline == 0 {
				continue
			}
			t.Run(string(collect)+"/eligible", func(t *testing.T) {
				r := start(t, goals("g", "a"), nil, steps...)
				r.complete("a", api.Args{"x": 0})
				r.complete("b", api.Args{"y": 1})
				assert.Equal(t, api.StepFailed, r.step("g").Status)
				assert.Contains(t, r.step("g").Error, "input x")
			})
		}
	}
}

// TestDecidedOptional tests that a collection policy's decision stands when a value its Match
// cannot evaluate arrives afterward
func TestDecidedOptional(t *testing.T) {
	for _, tt := range []struct {
		collect api.InputCollect
		settle  func(*run)
		want    any
	}{
		{
			collect: api.InputCollectFirst,
			settle:  func(r *run) { r.complete("a", api.Args{"x": 1}) },
			want:    1,
		},
		{
			collect: api.InputCollectAll,
			settle:  func(r *run) { r.fail("a") },
			want:    "fallback",
		},
	} {
		t.Run(string(tt.collect), func(t *testing.T) {
			g := optional("g", "x", tt.collect)
			g.Attributes["x"].Match = helpers.ArgEx("1 / value > 0")
			g.Attributes["y"] = optional("g", "y", api.InputCollectFirst).Attributes["y"]
			r := start(t,
				goals("g", "c"), nil, g, service("a", "x"), service("b", "y"), service("c", "x"))
			tt.settle(r)
			r.complete("c", api.Args{"x": 0})
			r.complete("b", api.Args{"y": 1})
			assert.Equal(t, api.Args{"x": tt.want, "y": 1}, r.step("g").Inputs)
		})
	}
}

// TestOptionalInputsWithDefaults verifies that Steps with optional inputs use default values when
// those inputs aren't provided by upstream Steps
func TestOptionalInputsWithDefaults(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueA")

		stepB := helpers.NewTestStepWithArgs(helpers.StepArgs{
			Required: []api.Name{"valueA"},
			Optional: []api.Name{"config"},
		})
		stepB.ID = "step-b"
		stepB.Attributes["config"].Optional = &api.OptionalConfig{
			Default: `{"key": "default"}`,
		}
		stepB.Attributes["result"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, env.Engine.RegisterStep(stepA))
		assert.NoError(t, env.Engine.RegisterStep(stepB))

		env.MockClient.SetResponse("step-a", api.Args{"valueA": "from-A"})
		env.MockClient.SetResponse("step-b", api.Args{"result": "done"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"step-b"}},
			Steps: api.Steps{
				"step-a": stepA,
				"step-b": stepB,
			},
			Attributes: api.AttributeGraph{
				"valueA": &api.AttributeEdges{
					Providers: []api.StepID{"step-a"},
					Consumers: []api.StepID{"step-b"},
				},
				"config": &api.AttributeEdges{
					Providers: []api.StepID{}, // No provider
					Consumers: []api.StepID{"step-b"},
				},
				"result": &api.AttributeEdges{
					Providers: []api.StepID{"step-b"},
					Consumers: []api.StepID{},
				},
			},
		}

		id := api.FlowID("test-optional-defaults")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})

		assert.Equal(t, api.FlowCompleted, fl.Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-b"].Status)

		assert.Equal(t, "from-A", fl.Attributes["valueA"][0].Value)

		assert.Equal(t, "done", fl.Attributes["result"][0].Value)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 2)
		assert.Contains(t, invocations, api.StepID("step-a"))
		assert.Contains(t, invocations, api.StepID("step-b"))
	})
}
