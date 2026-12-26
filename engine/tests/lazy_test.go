package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestLazyEvaluation tests that only steps required to reach the goal are executed, even when many
// other steps are registered
func TestLazyEvaluation(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueA")

		stepB := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueA"}})
		stepB.ID = "step-b"
		stepB.Attributes["valueB"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		stepC := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueB"}})
		stepC.ID = "step-c"
		stepC.Attributes["result"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		stepD := helpers.NewStepWithOutputs("step-d", "valueD")
		stepE := helpers.NewStepWithOutputs("step-e", "valueE")
		stepF := helpers.NewStepWithOutputs("step-f", "valueF")
		stepG := helpers.NewStepWithOutputs("step-g", "valueG")
		stepH := helpers.NewStepWithOutputs("step-h", "valueH")
		stepI := helpers.NewStepWithOutputs("step-i", "valueI")
		stepJ := helpers.NewStepWithOutputs("step-j", "valueJ")

		assert.NoError(t, env.Engine.RegisterStep(stepA))
		assert.NoError(t, env.Engine.RegisterStep(stepB))
		assert.NoError(t, env.Engine.RegisterStep(stepC))
		assert.NoError(t, env.Engine.RegisterStep(stepD))
		assert.NoError(t, env.Engine.RegisterStep(stepE))
		assert.NoError(t, env.Engine.RegisterStep(stepF))
		assert.NoError(t, env.Engine.RegisterStep(stepG))
		assert.NoError(t, env.Engine.RegisterStep(stepH))
		assert.NoError(t, env.Engine.RegisterStep(stepI))
		assert.NoError(t, env.Engine.RegisterStep(stepJ))

		env.MockClient.SetResponse("step-a", api.Args{"valueA": "from-A"})
		env.MockClient.SetResponse("step-b", api.Args{"valueB": "from-B"})
		env.MockClient.SetResponse("step-c", api.Args{"result": "done"})
		env.MockClient.SetResponse("step-d", api.Args{"valueD": "from-D"})
		env.MockClient.SetResponse("step-e", api.Args{"valueE": "from-E"})
		env.MockClient.SetResponse("step-f", api.Args{"valueF": "from-F"})
		env.MockClient.SetResponse("step-g", api.Args{"valueG": "from-G"})
		env.MockClient.SetResponse("step-h", api.Args{"valueH": "from-H"})
		env.MockClient.SetResponse("step-i", api.Args{"valueI": "from-I"})
		env.MockClient.SetResponse("step-j", api.Args{"valueJ": "from-J"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"step-c"}},
			Steps: api.Steps{
				"step-a": stepA,
				"step-b": stepB,
				"step-c": stepC,
			},
			Attributes: api.AttributeGraph{
				"valueA": &api.AttributeEdges{
					Providers: []api.StepID{"step-a"},
					Consumers: []api.StepID{"step-b"},
				},
				"valueB": &api.AttributeEdges{
					Providers: []api.StepID{"step-b"},
					Consumers: []api.StepID{"step-c"},
				},
			},
		}

		id := api.FlowID("test-lazy-eval")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)

		assert.Len(t, fl.Executions, 3)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-b"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-c"].Status)

		assert.NotContains(t, fl.Executions, api.StepID("step-d"))
		assert.NotContains(t, fl.Executions, api.StepID("step-e"))
		assert.NotContains(t, fl.Executions, api.StepID("step-f"))
		assert.NotContains(t, fl.Executions, api.StepID("step-g"))
		assert.NotContains(t, fl.Executions, api.StepID("step-h"))
		assert.NotContains(t, fl.Executions, api.StepID("step-i"))
		assert.NotContains(t, fl.Executions, api.StepID("step-j"))

		assert.Len(t, fl.Attributes, 3)
		assert.Equal(t, "from-A", fl.Attributes["valueA"][0].Value)
		assert.Equal(t, "from-B", fl.Attributes["valueB"][0].Value)
		assert.Equal(t, "done", fl.Attributes["result"][0].Value)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 3)
		assert.Contains(t, invocations, api.StepID("step-a"))
		assert.Contains(t, invocations, api.StepID("step-b"))
		assert.Contains(t, invocations, api.StepID("step-c"))
		assert.NotContains(t, invocations, api.StepID("step-d"))
		assert.NotContains(t, invocations, api.StepID("step-e"))
		assert.NotContains(t, invocations, api.StepID("step-f"))
		assert.NotContains(t, invocations, api.StepID("step-g"))
		assert.NotContains(t, invocations, api.StepID("step-h"))
		assert.NotContains(t, invocations, api.StepID("step-i"))
		assert.NotContains(t, invocations, api.StepID("step-j"))
	})
}
