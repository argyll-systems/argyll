package tests

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestInitialFlowInputs verifies that Flows can start with pre-populated Attributes that aren't
// produced by any Step. These initial inputs are provided when the Flow starts and are available to
// all Steps
func TestInitialFlowInputs(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		// No Step produces initialValue or configValue, so both must arrive as initial Flow inputs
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

// TestChildInit tests that a value passed to a child Flow answers for its input in place of the
// child's own provider, whatever the Collection Policy
func TestChildInit(t *testing.T) {
	for _, tt := range []struct {
		collect api.InputCollect
		want    any
	}{
		{collect: api.InputCollectFirst, want: 42},
		{collect: api.InputCollectLast, want: 42},
		{collect: api.InputCollectAll, want: []any{42}},
		{collect: api.InputCollectSome, want: []any{42}},
		{collect: api.InputCollectAny, want: []any{42}},
	} {
		for _, match := range []bool{false, true} {
			for _, provided := range []bool{false, true} {
				name := fmt.Sprintf("%s match %t provider %t", tt.collect, match, provided)
				t.Run(name, func(t *testing.T) {
					outer := nested("outer", "p")
					outer.Attributes["x"] = &api.AttributeSpec{Role: api.RoleOptional}
					p := nested("p", "g")
					p.Attributes["x"] = &api.AttributeSpec{Role: api.RoleOptional}
					g := requires(service("g"), "x")
					g.Attributes["x"].Required = &api.RequiredConfig{Collect: tt.collect}
					if match {
						g.Attributes["x"].Match = helpers.ArgEx("value == 42")
					}
					steps := []*api.Step{outer, p, g}
					if provided {
						steps = append(steps, provider("a", "x"))
					}
					r := start(t, goals("outer"), api.InitArgs{"x": {42}}, steps...)

					child := r.child("outer").child("p")
					child.restart()
					if provided {
						assert.Equal(t, api.StepSkipped, child.step("a").Status)
					}
					assert.Equal(t, api.Args{"x": tt.want}, child.step("g").Inputs)
					child.complete("g", nil)
					child.settled()
					r.settled()
				})
			}
		}
	}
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
