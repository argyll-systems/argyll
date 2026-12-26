package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestMultipleGoals verifies that flows with multiple goal steps execute all necessary dependencies
// (union of paths) and only those steps
func TestMultipleGoals(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueB", "valueD")

		stepB := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueB"}})
		stepB.ID = "step-b"
		stepB.Attributes["valueC"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		stepC := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueC"}})
		stepC.ID = "step-c"
		stepC.Attributes["resultC"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		stepD := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueD"}})
		stepD.ID = "step-d"
		stepD.Attributes["resultD"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		stepE := helpers.NewStepWithOutputs("step-e", "valueE")

		assert.NoError(t, env.Engine.RegisterStep(stepA))
		assert.NoError(t, env.Engine.RegisterStep(stepB))
		assert.NoError(t, env.Engine.RegisterStep(stepC))
		assert.NoError(t, env.Engine.RegisterStep(stepD))
		assert.NoError(t, env.Engine.RegisterStep(stepE))

		env.MockClient.SetResponse("step-a", api.Args{
			"valueB": "from-A-B",
			"valueD": "from-A-D",
		})
		env.MockClient.SetResponse("step-b", api.Args{"valueC": "from-B"})
		env.MockClient.SetResponse("step-c", api.Args{"resultC": "done-C"})
		env.MockClient.SetResponse("step-d", api.Args{"resultD": "done-D"})
		env.MockClient.SetResponse("step-e", api.Args{"valueE": "from-E"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"step-c", "step-d"}},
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
					Providers: []api.StepID{"step-b"},
					Consumers: []api.StepID{"step-c"},
				},
				"valueD": &api.AttributeEdges{
					Providers: []api.StepID{"step-a"},
					Consumers: []api.StepID{"step-d"},
				},
				"resultC": &api.AttributeEdges{
					Providers: []api.StepID{"step-c"},
					Consumers: []api.StepID{},
				},
				"resultD": &api.AttributeEdges{
					Providers: []api.StepID{"step-d"},
					Consumers: []api.StepID{},
				},
			},
		}

		id := api.FlowID("test-multiple-goals")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})

		assert.Equal(t, api.FlowCompleted, fl.Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-c"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-d"].Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-b"].Status)

		assert.NotContains(t, fl.Executions, api.StepID("step-e"))

		assert.Equal(t, "from-A-B", fl.Attributes["valueB"][0].Value)
		assert.Equal(t, "from-B", fl.Attributes["valueC"][0].Value)
		assert.Equal(t, "from-A-D", fl.Attributes["valueD"][0].Value)
		assert.Equal(t, "done-C", fl.Attributes["resultC"][0].Value)
		assert.Equal(t, "done-D", fl.Attributes["resultD"][0].Value)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 4)
		assert.NotContains(t, invocations, api.StepID("step-e"))
	})
}
