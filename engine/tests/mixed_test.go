package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestMixedStepTypes tests that HTTP and Script steps can work together in a single flow
func TestMixedStepTypes(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueA")

		stepB := helpers.NewScriptStep(
			"step-b", helpers.Lua(`return {valueB = "transformed-" .. valueA}`), "valueB",
		)
		stepB.Attributes["valueA"] = &api.AttributeSpec{
			Role: api.RoleRequired,
		}

		stepC := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueB"}})
		stepC.ID = "step-c"
		stepC.Attributes["result"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, env.Engine.RegisterStep(stepA))
		assert.NoError(t, env.Engine.RegisterStep(stepB))
		assert.NoError(t, env.Engine.RegisterStep(stepC))

		env.MockClient.SetResponse("step-a", api.Args{"valueA": "data"})
		env.MockClient.SetResponse("step-c", api.Args{"result": "done"})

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

		id := api.FlowID("test-mixed-types")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-b"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-c"].Status)

		assert.Equal(t, "data", fl.Attributes["valueA"][0].Value)
		assert.Equal(t, "transformed-data", fl.Attributes["valueB"][0].Value)
		assert.Equal(t, "done", fl.Attributes["result"][0].Value)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 2)
		assert.Contains(t, invocations, api.StepID("step-a"))
		assert.NotContains(t, invocations, api.StepID("step-b"))
		assert.Contains(t, invocations, api.StepID("step-c"))
	})
}
