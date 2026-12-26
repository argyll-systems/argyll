package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestOptionalInputsWithDefaults verifies that steps with optional inputs use default values when
// those inputs aren't provided by upstream steps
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
