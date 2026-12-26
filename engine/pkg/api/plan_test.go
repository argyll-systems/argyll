package api_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

const (
	chainLength    = 1024
	maxAllocations = 64
)

func TestGoals(t *testing.T) {
	goals := api.Goals{
		Steps: []api.StepID{"a", "b"},
		Else:  &api.Goals{Steps: []api.StepID{"b", "c"}},
	}

	t.Run("sets", func(t *testing.T) {
		assert.Equal(t, [][]api.StepID{{"a", "b"}, {"b", "c"}}, goals.Sets())
	})

	t.Run("nil sets", func(t *testing.T) {
		var goals *api.Goals
		assert.Nil(t, goals.Sets())
	})

	t.Run("long chain allocation growth", func(t *testing.T) {
		var chain *api.Goals
		for range chainLength {
			chain = &api.Goals{
				Steps: []api.StepID{"a"},
				Else:  chain,
			}
		}
		assert.Len(t, chain.Sets(), chainLength)
		allocations := testing.AllocsPerRun(1, func() {
			assert.Len(t, chain.Sets(), chainLength)
		})
		assert.Less(t, allocations, float64(maxAllocations))
	})

	t.Run("all steps once", func(t *testing.T) {
		assert.Equal(t, []api.StepID{"a", "b", "c"}, goals.AllSteps())
	})

	t.Run("valid", func(t *testing.T) {
		assert.True(t, goals.Valid())
		assert.False(t, (&api.Goals{}).Valid())
		assert.False(t, (&api.Goals{
			Steps: []api.StepID{"a"},
			Else:  &api.Goals{},
		}).Valid())
	})

	t.Run("equal", func(t *testing.T) {
		same := api.Goals{
			Steps: []api.StepID{"a", "b"},
			Else:  &api.Goals{Steps: []api.StepID{"b", "c"}},
		}
		assert.True(t, goals.Equal(&same))
		assert.False(t, goals.Equal(&api.Goals{Steps: []api.StepID{"a", "b"}}))
	})
}

func TestGoalsCopy(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		var goals *api.Goals
		assert.Nil(t, goals.Copy())
	})

	t.Run("independent chain", func(t *testing.T) {
		goals := &api.Goals{
			Steps: []api.StepID{"a"},
			Else:  &api.Goals{Steps: []api.StepID{"b"}},
		}
		copied := goals.Copy()
		assert.Equal(t, goals, copied)

		copied.Steps[0] = "changed-a"
		copied.Else.Steps[0] = "changed-b"
		copied.Else.Else = &api.Goals{Steps: []api.StepID{"c"}}
		assert.Equal(t, [][]api.StepID{{"a"}, {"b"}}, goals.Sets())
	})
}

func TestPlanValidate(t *testing.T) {
	reader := &api.Step{
		ID: "reader",
		Attributes: api.AttributeSpecs{
			"input": {Role: api.RoleRequired},
			"total": {
				Role: api.RoleFeed,
				Feed: &api.FeedConfig{ID: "total"},
			},
		},
	}
	valid := func() *api.ExecutionPlan {
		return &api.ExecutionPlan{
			Init:     api.InitArgs{"input": {"value"}},
			Goals:    api.Goals{Steps: []api.StepID{reader.ID}},
			Steps:    api.Steps{reader.ID: reader},
			Required: []api.Name{"input"},
			Attributes: api.AttributeGraph{
				"input": {Consumers: api.Slice[api.StepID]{reader.ID}},
			},
			FeedValues: api.FeedValues{"total": float64(1)},
		}
	}

	t.Run("valid", func(t *testing.T) {
		assert.NoError(t, valid().Validate())
	})

	t.Run("goal excluded from the plan", func(t *testing.T) {
		pl := valid()
		pl.Goals.Steps = append(pl.Goals.Steps, "done")
		pl.Excluded.Satisfied = map[api.StepID][]api.Name{"done": {"out"}}
		pl.Init["out"] = []any{"ready"}
		assert.NoError(t, pl.Validate())
	})

	t.Run("empty required values", func(t *testing.T) {
		pl := valid()
		pl.Init = api.InitArgs{"input": {}}
		assert.NoError(t, pl.Validate())
	})

	for name, tc := range map[string]struct {
		change func(*api.ExecutionPlan) *api.ExecutionPlan
		want   error
	}{
		"missing plan": {
			change: func(*api.ExecutionPlan) *api.ExecutionPlan { return nil },
			want:   api.ErrInvalidPlan,
		},
		"no goals": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.Goals = api.Goals{}
				return pl
			},
			want: api.ErrGoalsRequired,
		},
		"goal not planned": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.Goals.Steps = []api.StepID{"absent"}
				return pl
			},
			want: api.ErrGoalNotFound,
		},
		"edge to an unplanned step": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.Attributes["x"] = &api.AttributeEdges{
					Providers: api.Slice[api.StepID]{"absent"},
				}
				return pl
			},
			want: api.ErrInvalidPlan,
		},
		"consumer listed as a provider": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.Attributes["input"].Providers = []api.StepID{reader.ID}
				return pl
			},
			want: api.ErrInvalidPlan,
		},
		"Feed listed as a Flow input": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.Attributes["total"] = &api.AttributeEdges{Consumers: []api.StepID{reader.ID}}
				return pl
			},
			want: api.ErrInvalidPlan,
		},
		"consumer missing the attribute": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.Attributes["absent"] = pl.Attributes["input"]
				return pl
			},
			want: api.ErrInvalidPlan,
		},
		"child of an unplanned step": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.Children = map[api.StepID]*api.ExecutionPlan{"absent": {}}
				return pl
			},
			want: api.ErrInvalidPlan,
		},
		"missing Feed value": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.FeedValues = nil
				return pl
			},
			want: api.ErrInvalidPlan,
		},
		"missing required init": {
			change: func(pl *api.ExecutionPlan) *api.ExecutionPlan {
				pl.Init = nil
				return pl
			},
			want: api.ErrRequiredInputs,
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, tc.change(valid()).Validate(), tc.want)
		})
	}
}

func TestPlanFeedSources(t *testing.T) {
	f := &api.Feed{
		ID:         "total",
		SpaceID:    "billing",
		Attributes: []api.Name{"amount"},
	}
	st := &api.Step{
		ID:         "charge",
		Attributes: api.AttributeSpecs{"amount": {Role: api.RoleOutput}},
	}
	pl := &api.ExecutionPlan{
		Goals: api.Goals{Steps: []api.StepID{st.ID}},
		Steps: api.Steps{st.ID: st},
		Feeds: api.PlanFeeds{
			f.ID: {
				Feed:    f,
				Sources: []api.StepID{st.ID},
			},
		},
	}
	assert.NoError(t, pl.ValidateStructure())
	st.Attributes["amount"].Role = api.RoleRequired
	assert.ErrorIs(t, pl.ValidateStructure(), api.ErrInvalidPlan)
}

func TestPlanSetInit(t *testing.T) {
	pl := &api.ExecutionPlan{
		Init:     api.InitArgs{"a": {"template"}},
		Required: []api.Name{"a"},
	}
	init := api.InitArgs{"a": {"item"}}

	res := pl.SetInit(init)
	assert.Equal(t, init, res.Init)
	assert.Equal(t, pl.Required, res.Required)
	assert.Equal(t, api.InitArgs{"a": {"template"}}, pl.Init)
}

func TestPlanEqual(t *testing.T) {
	pl := &api.ExecutionPlan{
		Init:  api.InitArgs{"a": {"x"}},
		Goals: api.Goals{Steps: []api.StepID{"s"}},
	}

	assert.True(t, pl.Equal(pl))
	assert.True(t, pl.Equal(pl.SetInit(api.InitArgs{"a": {"x"}})))
	assert.False(t, pl.Equal(pl.SetInit(api.InitArgs{"a": {"y"}})))
	assert.False(t, pl.Equal(nil))
}

func TestBuildDependencies(t *testing.T) {
	steps := api.Steps{
		"step-a": &api.Step{
			ID:   "step-a",
			Name: "Step A",
			Attributes: api.AttributeSpecs{
				"input1": {Role: api.RoleRequired},
				"result": {Role: api.RoleOutput},
			},
		},
		"step-b": &api.Step{
			ID:   "step-b",
			Name: "Step B",
			Attributes: api.AttributeSpecs{
				"result": {Role: api.RoleRequired},
				"final":  {Role: api.RoleOutput},
			},
		},
		"step-c": &api.Step{
			ID:   "step-c",
			Name: "Step C",
			Attributes: api.AttributeSpecs{
				"input1": {Role: api.RoleRequired},
				"data":   {Role: api.RoleOutput},
			},
		},
	}

	deps := buildGraph(steps)

	assert.Contains(t, deps, api.Name("input1"))
	assert.Contains(t, deps, api.Name("result"))
	assert.Contains(t, deps, api.Name("final"))
	assert.Contains(t, deps, api.Name("data"))

	assert.Len(t, deps["input1"].Providers, 0)
	assert.Len(t, deps["input1"].Consumers, 2)
	assert.Contains(t, deps["input1"].Consumers, api.StepID("step-a"))
	assert.Contains(t, deps["input1"].Consumers, api.StepID("step-c"))

	assert.Len(t, deps["result"].Providers, 1)
	assert.Len(t, deps["result"].Consumers, 1)
	assert.Contains(t, deps["result"].Providers, api.StepID("step-a"))
	assert.Contains(t, deps["result"].Consumers, api.StepID("step-b"))

	assert.Len(t, deps["final"].Providers, 1)
	assert.Len(t, deps["final"].Consumers, 0)
	assert.Contains(t, deps["final"].Providers, api.StepID("step-b"))

	assert.Len(t, deps["data"].Providers, 1)
	assert.Len(t, deps["data"].Consumers, 0)
	assert.Contains(t, deps["data"].Providers, api.StepID("step-c"))
}

func TestMultipleProviders(t *testing.T) {
	steps := api.Steps{
		"step-a": &api.Step{
			ID:   "step-a",
			Name: "Step A",
			Attributes: api.AttributeSpecs{
				"data": {Role: api.RoleOutput},
			},
		},
		"step-b": &api.Step{
			ID:   "step-b",
			Name: "Step B",
			Attributes: api.AttributeSpecs{
				"data": {Role: api.RoleOutput},
			},
		},
	}

	deps := buildGraph(steps)

	assert.Len(t, deps["data"].Providers, 2)
	assert.Contains(t, deps["data"].Providers, api.StepID("step-a"))
	assert.Contains(t, deps["data"].Providers, api.StepID("step-b"))
}

func TestEmptySteps(t *testing.T) {
	steps := api.Steps{}
	deps := buildGraph(steps)
	assert.Empty(t, deps)
}

func TestNoAttributes(t *testing.T) {
	steps := api.Steps{
		"step-a": &api.Step{
			ID:         "step-a",
			Name:       "Step A",
			Attributes: api.AttributeSpecs{},
		},
	}

	deps := buildGraph(steps)
	assert.Empty(t, deps)
}

func TestAddStep(t *testing.T) {
	graph := api.AttributeGraph{}

	stepA := &api.Step{
		ID:   "step-a",
		Name: "Step A",
		Attributes: api.AttributeSpecs{
			"input":  {Role: api.RoleRequired},
			"output": {Role: api.RoleOutput},
		},
	}

	graph = graph.AddStep(stepA)

	assert.Len(t, graph, 2)
	assert.Contains(t, graph, api.Name("input"))
	assert.Contains(t, graph, api.Name("output"))

	assert.Len(t, graph["input"].Providers, 0)
	assert.Len(t, graph["input"].Consumers, 1)
	assert.Contains(t, graph["input"].Consumers, api.StepID("step-a"))

	assert.Len(t, graph["output"].Providers, 1)
	assert.Len(t, graph["output"].Consumers, 0)
	assert.Contains(t, graph["output"].Providers, api.StepID("step-a"))
}

func TestAddStepExisting(t *testing.T) {
	graph := api.AttributeGraph{
		"data": &api.AttributeEdges{
			Providers: []api.StepID{"step-a"},
			Consumers: []api.StepID{},
		},
	}

	stepB := &api.Step{
		ID:   "step-b",
		Name: "Step B",
		Attributes: api.AttributeSpecs{
			"data": {Role: api.RoleRequired},
		},
	}

	graph = graph.AddStep(stepB)

	assert.Len(t, graph["data"].Providers, 1)
	assert.Len(t, graph["data"].Consumers, 1)
	assert.Contains(t, graph["data"].Providers, api.StepID("step-a"))
	assert.Contains(t, graph["data"].Consumers, api.StepID("step-b"))
}

func TestRemoveStep(t *testing.T) {
	graph := api.AttributeGraph{
		"input": &api.AttributeEdges{
			Providers: []api.StepID{},
			Consumers: []api.StepID{"step-a", "step-b"},
		},
		"output": &api.AttributeEdges{
			Providers: []api.StepID{"step-a"},
			Consumers: []api.StepID{"step-c"},
		},
	}

	stepA := &api.Step{
		ID:   "step-a",
		Name: "Step A",
		Attributes: api.AttributeSpecs{
			"input":  {Role: api.RoleRequired},
			"output": {Role: api.RoleOutput},
		},
	}

	graph = graph.RemoveStep(stepA)

	assert.Contains(t, graph, api.Name("input"))
	assert.Contains(t, graph, api.Name("output"))

	assert.Len(t, graph["input"].Consumers, 1)
	assert.Contains(t, graph["input"].Consumers, api.StepID("step-b"))
	assert.NotContains(t, graph["input"].Consumers, api.StepID("step-a"))

	assert.Len(t, graph["output"].Providers, 0)
	assert.Len(t, graph["output"].Consumers, 1)
	assert.Contains(t, graph["output"].Consumers, api.StepID("step-c"))
}

func TestRemoveStepDeletesEdges(t *testing.T) {
	graph := api.AttributeGraph{
		"data": &api.AttributeEdges{
			Providers: []api.StepID{"step-a"},
			Consumers: []api.StepID{},
		},
	}

	stepA := &api.Step{
		ID:   "step-a",
		Name: "Step A",
		Attributes: api.AttributeSpecs{
			"data": {Role: api.RoleOutput},
		},
	}

	graph = graph.RemoveStep(stepA)

	assert.NotContains(t, graph, api.Name("data"))
}

func TestRemoveStepNotFound(t *testing.T) {
	graph := api.AttributeGraph{
		"existing": &api.AttributeEdges{
			Providers: []api.StepID{"step-a"},
			Consumers: []api.StepID{},
		},
	}

	stepB := &api.Step{
		ID:   "step-b",
		Name: "Step B",
		Attributes: api.AttributeSpecs{
			"other": {Role: api.RoleOutput},
		},
	}

	graph = graph.RemoveStep(stepB)

	assert.Len(t, graph, 1)
	assert.Contains(t, graph, api.Name("existing"))
}

func TestAddStepIdempotent(t *testing.T) {
	graph := api.AttributeGraph{}

	stepA := &api.Step{
		ID:   "step-a",
		Name: "Step A",
		Attributes: api.AttributeSpecs{
			"input":  {Role: api.RoleRequired},
			"output": {Role: api.RoleOutput},
		},
	}

	graph = graph.AddStep(stepA).AddStep(stepA)

	assert.Len(t, graph["input"].Consumers, 1)
	assert.Len(t, graph["output"].Providers, 1)
}

func TestRemoveStepNotInEdges(t *testing.T) {
	graph := api.AttributeGraph{
		"input": &api.AttributeEdges{
			Providers: []api.StepID{},
			Consumers: []api.StepID{"step-a"},
		},
		"output": &api.AttributeEdges{
			Providers: []api.StepID{"step-a"},
			Consumers: []api.StepID{},
		},
	}

	stepB := &api.Step{
		ID:   "step-b",
		Name: "Step B",
		Attributes: api.AttributeSpecs{
			"input":  {Role: api.RoleRequired},
			"output": {Role: api.RoleOutput},
		},
	}

	graph = graph.RemoveStep(stepB)

	assert.Equal(t, api.Slice[api.StepID]{"step-a"}, graph["input"].Consumers)
	assert.Equal(t, api.Slice[api.StepID]{"step-a"}, graph["output"].Providers)
}

func buildGraph(steps api.Steps) api.AttributeGraph {
	graph := api.AttributeGraph{}
	for _, st := range steps {
		graph = graph.AddStep(st)
	}
	return graph
}
