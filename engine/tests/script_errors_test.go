package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestScriptStepError verifies that script steps that throw errors fail gracefully and cause the
// flow to fail
func TestScriptStepError(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueA")

		stepB := helpers.NewScriptStep(
			"step-b", helpers.Lua(`error("Lua error message")`), "valueB",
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

		env.MockClient.SetResponse("step-a", api.Args{"valueA": "from-A"})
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
				"result": &api.AttributeEdges{
					Providers: []api.StepID{"step-c"},
					Consumers: []api.StepID{},
				},
			},
		}

		id := api.FlowID("test-script-error")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})

		assert.Equal(t, api.FlowFailed, fl.Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)

		assert.Equal(t, api.StepFailed, fl.Executions["step-b"].Status)
		assert.NotEmpty(t, fl.Executions["step-b"].Error)

		assert.Equal(t, api.StepFailed, fl.Executions["step-c"].Status)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 1)
		assert.Contains(t, invocations, api.StepID("step-a"))
	})
}

// TestScriptStepErrorLua verifies that Lua script steps that throw errors fail gracefully and cause
// the flow to fail
func TestScriptStepErrorLua(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueA")

		stepB := helpers.NewScriptStep(
			"step-b", helpers.Lua(`error("Lua error message")`), "valueB",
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

		env.MockClient.SetResponse("step-a", api.Args{"valueA": "from-A"})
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
				"result": &api.AttributeEdges{
					Providers: []api.StepID{"step-c"},
					Consumers: []api.StepID{},
				},
			},
		}

		id := api.FlowID("test-script-error-lua")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})

		assert.Equal(t, api.FlowFailed, fl.Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)

		assert.Equal(t, api.StepFailed, fl.Executions["step-b"].Status)
		assert.Contains(t, fl.Executions["step-b"].Error, "error message")

		assert.Equal(t, api.StepFailed, fl.Executions["step-c"].Status)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 1)
		assert.Contains(t, invocations, api.StepID("step-a"))
	})
}
