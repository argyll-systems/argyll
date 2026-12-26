package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestInitialFlowInputs verifies that flows can start with pre-populated attributes that aren't
// produced by any step. These initial inputs are provided when the flow starts and are available to
// all steps
func TestInitialFlowInputs(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		// No step produces initialValue or configValue, so both must arrive as initial flow inputs
		stepA := helpers.NewTestStepWithArgs(helpers.StepArgs{
			Required: []api.Name{"initialValue", "configValue"},
		})
		stepA.ID = "step-a"
		stepA.Attributes["result"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, env.Engine.RegisterStep(stepA))

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"step-a"}},
			Steps: api.Steps{
				"step-a": stepA,
			},
			Attributes: api.AttributeGraph{
				"initialValue": &api.AttributeEdges{
					Providers: []api.StepID{}, // No provider
					Consumers: []api.StepID{"step-a"},
				},
				"configValue": &api.AttributeEdges{
					Providers: []api.StepID{}, // No provider
					Consumers: []api.StepID{"step-a"},
				},
				"result": &api.AttributeEdges{
					Providers: []api.StepID{"step-a"},
					Consumers: []api.StepID{},
				},
			},
		}

		env.MockClient.SetResponse(stepA.ID, api.Args{
			"result": "computed from initial inputs",
		})

		initialInputs := api.InitArgs{
			"initialValue": {"user-provided"},
			"configValue":  {42},
		}

		id := api.FlowID("test-initial-inputs")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl.SetInit(initialInputs))
			assert.NoError(t, err)
		})

		assert.Equal(t, api.FlowCompleted, fl.Status)

		execA := fl.Executions["step-a"]
		assert.NotNil(t, execA)
		assert.Equal(t, api.StepCompleted, execA.Status)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 1)
		assert.Contains(t, invocations, api.StepID("step-a"))

		assert.Equal(t, "user-provided", fl.Attributes["initialValue"][0].Value)
		assert.EqualValues(t, 42, fl.Attributes["configValue"][0].Value)
		assert.Equal(t, "computed from initial inputs", fl.Attributes["result"][0].Value)

		assert.Equal(t, api.StepID(""), fl.Attributes["initialValue"][0].Step)
		assert.Equal(t, api.StepID(""), fl.Attributes["configValue"][0].Step)

		assert.Equal(t, api.StepID("step-a"), fl.Attributes["result"][0].Step)
	})
}

func TestRequiredInputsMissing(t *testing.T) {
	helpers.WithStartedEngine(t, func(eng *engine.Engine) {
		st := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"customer_id"}})
		st.ID = "requires-input"
		st.Attributes["result"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, eng.RegisterStep(st))

		pl := &api.ExecutionPlan{
			Goals:    api.Goals{Steps: []api.StepID{st.ID}},
			Steps:    api.Steps{st.ID: st},
			Required: []api.Name{"customer_id"},
		}

		err := eng.StartPlan("wf-missing-required", pl)
		assert.ErrorIs(t, err, api.ErrRequiredInputs)
	})
}
