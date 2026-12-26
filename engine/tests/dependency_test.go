package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestDependencyChain tests that a linear dependency chain A→B→C executes correctly with proper
// attribute propagation
func TestDependencyChain(t *testing.T) {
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

		assert.NoError(t, env.Engine.RegisterStep(stepA))
		assert.NoError(t, env.Engine.RegisterStep(stepB))
		assert.NoError(t, env.Engine.RegisterStep(stepC))

		env.MockClient.SetResponse("step-a", api.Args{"valueA": "from-A"})
		env.MockClient.SetResponse("step-b", api.Args{"valueB": "from-B"})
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

		id := api.FlowID("test-dependency-chain")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-b"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-c"].Status)

		assert.Equal(t, "from-A", fl.Attributes["valueA"][0].Value)
		assert.Equal(t, "from-B", fl.Attributes["valueB"][0].Value)
		assert.Equal(t, "done", fl.Attributes["result"][0].Value)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 3)
		assert.Contains(t, invocations, api.StepID("step-a"))
		assert.Contains(t, invocations, api.StepID("step-b"))
		assert.Contains(t, invocations, api.StepID("step-c"))
	})
}

// TestDiamondDependencies tests that a diamond dependency pattern A→B,C→D executes correctly
// with parallel execution of B and C
func TestDiamondDependencies(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueB", "valueC")

		stepB := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"valueB"}})
		stepB.ID = "step-b"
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
		stepD.Attributes["final"] = &api.AttributeSpec{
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
		env.MockClient.SetResponse("step-b", api.Args{"outputB": "B-result"})
		env.MockClient.SetResponse("step-c", api.Args{"outputC": "C-result"})
		env.MockClient.SetResponse("step-d", api.Args{"final": "done"})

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

		id := api.FlowID("test-diamond")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-b"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-c"].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions["step-d"].Status)

		assert.Equal(t, "b-val", fl.Attributes["valueB"][0].Value)
		assert.Equal(t, "c-val", fl.Attributes["valueC"][0].Value)
		assert.Equal(t, "B-result", fl.Attributes["outputB"][0].Value)
		assert.Equal(t, "C-result", fl.Attributes["outputC"][0].Value)
		assert.Equal(t, "done", fl.Attributes["final"][0].Value)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 4)
		assert.Contains(t, invocations, api.StepID("step-a"))
		assert.Contains(t, invocations, api.StepID("step-b"))
		assert.Contains(t, invocations, api.StepID("step-c"))
		assert.Contains(t, invocations, api.StepID("step-d"))
	})
}
