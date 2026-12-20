package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestPredicateSkipping tests that steps with false predicates are skipped and that flows fail when
// goal steps cannot complete due to skipped dependencies
func TestPredicateSkipping(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		stepA := helpers.NewStepWithOutputs("step-a", "valueA")

		stepB := helpers.NewStepWithPredicate("step-b", api.ScriptLangLua, "return false", "valueB")
		stepB.Attributes["valueA"] = &api.AttributeSpec{
			Role: api.RoleRequired,
		}

		env.MockClient.SetResponse("step-a", api.Args{"valueA": "from-A"})
		env.MockClient.SetResponse("step-b", api.Args{"valueB": "from-B"})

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
			},
		}

		id := api.FlowID("test-predicate-skip")
		err := env.Engine.RegisterStep(stepA)
		assert.NoError(t, err)
		err = env.Engine.RegisterStep(stepB)
		assert.NoError(t, err)

		fl := env.WaitForFlowStatus(id, func() {
			err = env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})

		execB := fl.Executions["step-b"]
		assert.Equal(t, api.StepSkipped, execB.Status)
		assert.Equal(t, "predicate returned false", execB.Error)

		assert.Equal(t, api.StepCompleted, fl.Executions["step-a"].Status)

		assert.Equal(t, api.StepSkipped, fl.Executions["step-b"].Status)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 1)
		assert.Contains(t, invocations, api.StepID("step-a"))
		assert.NotContains(t, invocations, api.StepID("step-b"))

		assert.Equal(t, "from-A", fl.Attributes["valueA"][0].Value)
		assert.NotContains(t, fl.Attributes, "valueB")
	})
}
