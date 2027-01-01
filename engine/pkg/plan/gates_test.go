package plan_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
)

const (
	gateRuns            = 50
	wrapID   api.StepID = "wrap"
)

func TestClosedGoalKeepsOpenProviders(t *testing.T) {
	closed := withGate(planProvider("closed", "x"), "mode", `value == "on"`)
	open := planProvider("open", "x")
	consumer := planConsumer("consumer", "x", api.InputCollectAll)
	cat := makeCatalogState(api.Steps{
		closed.ID:   closed,
		open.ID:     open,
		consumer.ID: consumer,
	})
	init := api.InitArgs{"mode": {"off"}}
	goals := map[string]api.Goals{
		"closed first":   {Steps: []api.StepID{closed.ID, consumer.ID}},
		"consumer first": {Steps: []api.StepID{consumer.ID, closed.ID}},
		"else": {
			Steps: []api.StepID{closed.ID},
			Else:  &api.Goals{Steps: []api.StepID{consumer.ID}},
		},
	}

	for pn, create := range planners {
		for gn, g := range goals {
			t.Run(pn+" "+gn, func(t *testing.T) {
				pl, err := create(gateRequest(cat, g, init))
				assert.NoError(t, err)
				assert.Equal(t, api.Steps{
					closed.ID:   closed,
					open.ID:     open,
					consumer.ID: consumer,
				}, pl.Steps)
				assert.Equal(t, &api.AttributeEdges{
					Providers: []api.StepID{open.ID},
					Consumers: []api.StepID{consumer.ID},
				}, pl.Attributes["x"])
				assert.Equal(t, []api.Name{"mode"}, pl.Required)
			})
		}
	}
}

func TestClosedCollectAllProviders(t *testing.T) {
	closed := withGate(planProvider("closed", "x"), "mode", `value == "on"`)
	consumer := planConsumer("consumer", "x", api.InputCollectAll)
	cat := makeCatalogState(api.Steps{
		closed.ID:   closed,
		consumer.ID: consumer,
	})
	for name, create := range planners {
		t.Run(name, func(t *testing.T) {
			goals := api.Goals{Steps: []api.StepID{consumer.ID}}
			pl, err := create(gateRequest(cat, goals, api.InitArgs{"mode": {"off"}}))
			assert.NoError(t, err)
			assert.Equal(t, api.Steps{consumer.ID: consumer}, pl.Steps)
			assert.Equal(t, map[api.StepID][]api.Name{closed.ID: {"mode"}}, pl.Excluded.Blocked)
			assert.Equal(t, []api.Name{"x"}, pl.Required)
		})
	}
}

func TestBlockedPrimaryGoalPlanned(t *testing.T) {
	primary := planConsumer("primary", "x", api.InputCollectFirst)
	withGate(primary, "mode", `value == "on"`)
	fallback := planConsumer("fallback", "x", api.InputCollectFirst)
	cat := makeCatalogState(api.Steps{
		primary.ID:  primary,
		fallback.ID: fallback,
	})
	goals := api.Goals{
		Steps: []api.StepID{primary.ID},
		Else:  &api.Goals{Steps: []api.StepID{fallback.ID}},
	}
	for name, create := range planners {
		t.Run(name, func(t *testing.T) {
			pl, err := create(gateRequest(cat, goals, api.InitArgs{
				"x":    {1},
				"mode": {"off"},
			}))
			assert.NoError(t, err)
			assert.Equal(t, api.Steps{primary.ID: primary, fallback.ID: fallback}, pl.Steps)
			assert.NoError(t, pl.ValidateStructure())
		})
	}
}

func TestGatedCollectAny(t *testing.T) {
	load := planProvider("load", "data")
	send := planConsumer("send", "data", api.InputCollectFirst)
	send.Attributes["flag"] = &api.AttributeSpec{
		Role:     api.RoleRequired,
		Required: &api.RequiredConfig{Collect: api.InputCollectAny},
		Match:    helpers.ArgEx(`value == "stop"`),
	}
	cat := makeCatalogState(api.Steps{
		load.ID: load,
		send.ID: send,
	})
	goals := api.Goals{Steps: []api.StepID{send.ID}}

	for name, value := range map[string]any{
		"unmatched": "go",
		"matched":   "stop",
		"failing":   map[string]any{},
	} {
		t.Run(name, func(t *testing.T) {
			pl, err := plan.Create(gateRequest(cat, goals, api.InitArgs{"flag": {value}}))
			assert.NoError(t, err)
			assert.Equal(t, api.Steps{send.ID: send, load.ID: load}, pl.Steps)
			assert.Empty(t, pl.Excluded.Blocked)
			assert.Equal(t, []api.Name{"flag"}, pl.Required)
		})
	}
}

func TestGateErrorIsUnknown(t *testing.T) {
	load := planProvider("load", "data")
	send := planConsumer("send", "data", api.InputCollectFirst)
	withGate(send, "closed", `value == "on"`)
	withGate(send, "broken", `value.missing.field == 1`)
	cat := makeCatalogState(api.Steps{
		load.ID: load,
		send.ID: send,
	})
	init := api.InitArgs{
		"closed": {"off"},
		"broken": {"x"},
	}
	goals := api.Goals{Steps: []api.StepID{send.ID}}
	for range gateRuns {
		pl, err := plan.Create(gateRequest(cat, goals, init))
		assert.NoError(t, err)
		assert.Equal(t, api.Steps{send.ID: send, load.ID: load}, pl.Steps)
		assert.Equal(t, []api.Name{"broken", "closed"}, pl.Required)
	}
}

func TestSecondGateClosesStep(t *testing.T) {
	load := planProvider("load", "data")
	send := planConsumer("send", "data", api.InputCollectFirst)
	withGate(send, "a", `value == "on"`)
	withGate(send, "b", `value == "on"`)
	cat := makeCatalogState(api.Steps{
		load.ID: load,
		send.ID: send,
	})
	goals := api.Goals{Steps: []api.StepID{send.ID}}
	init := api.InitArgs{"a": {"on"}, "b": {"off"}}
	for range gateRuns {
		pl, err := plan.Create(gateRequest(cat, goals, init))
		assert.NoError(t, err)
		assert.Equal(t, api.Steps{send.ID: send}, pl.Steps)
	}
}

func TestBlockedNamesOnce(t *testing.T) {
	closed := planProvider("closed", "x")
	withGate(closed, "b", `value == "on"`)
	withGate(closed, "a", `value == "on"`)
	first := planConsumer("first", "x", api.InputCollectFirst)
	second := planConsumer("second", "x", api.InputCollectFirst)
	second.Attributes["result"] = &api.AttributeSpec{Role: api.RoleOutput}
	cat := makeCatalogState(api.Steps{
		closed.ID: closed,
		first.ID:  first,
		second.ID: second,
	})
	goals := api.Goals{Steps: []api.StepID{first.ID, second.ID}}
	init := api.InitArgs{"a": {"off"}, "b": {"off"}}
	for range gateRuns {
		pl, err := plan.Create(gateRequest(cat, goals, init))
		assert.NoError(t, err)
		assert.Equal(t, map[api.StepID][]api.Name{closed.ID: {"a", "b"}}, pl.Excluded.Blocked)
	}
}

func TestGateEvaluatedOnce(t *testing.T) {
	closed := withGate(planProvider("closed", "x"), "mode", `value == "on"`)
	first := planConsumer("first", "x", api.InputCollectFirst)
	second := planConsumer("second", "x", api.InputCollectAll)
	cat := makeCatalogState(api.Steps{
		closed.ID: closed,
		first.ID:  first,
		second.ID: second,
	})
	calls := 0
	goals := api.Goals{Steps: []api.StepID{first.ID, second.ID}}
	req := gateRequest(cat, goals, api.InitArgs{"mode": {"off"}})
	match := req.Match
	req.Match = func(cfg *api.ScriptConfig, value any) (bool, error) {
		calls++
		return match(cfg, value)
	}
	_, err := plan.Create(req)
	assert.NoError(t, err)
	assert.Equal(t, 1, calls)
}

func TestClosedFlowStepPlansNoChild(t *testing.T) {
	goal := planProvider("child-goal", "out")
	wrap := withGate(planProvider("wrap", "wrapped"), "mode", `value == "on"`)
	wrap.Flow = &api.FlowConfig{Goals: api.Goals{Steps: []api.StepID{goal.ID}}}
	cat := makeCatalogState(api.Steps{
		goal.ID: goal,
		wrap.ID: wrap,
	})
	req := gateRequest(cat, api.Goals{Steps: []api.StepID{wrap.ID}}, api.InitArgs{"mode": {"off"}})
	req.Children = subFlowChildren
	pl, err := plan.Create(req)
	assert.NoError(t, err)
	assert.Contains(t, pl.Steps, wrap.ID)
	assert.Nil(t, pl.Children)
}

func TestChildPlanInit(t *testing.T) {
	load := planProvider("load", "data")
	send := planConsumer("send", "data", api.InputCollectFirst)
	withGate(send, "kind", `value == "email"`)
	send.Attributes["total"] = &api.AttributeSpec{
		Role: api.RoleFeed,
		Feed: &api.FeedConfig{ID: "total"},
	}
	steps := func(kind *api.AttributeSpec) *api.CatalogState {
		wrap := planProvider(wrapID, "wrapped")
		wrap.Flow = &api.FlowConfig{Goals: api.Goals{Steps: []api.StepID{send.ID}}}
		wrap.Attributes["kind"] = kind
		cat := makeCatalogState(api.Steps{
			load.ID: load,
			send.ID: send,
			wrap.ID: wrap,
		})
		cat.Feeds = api.Feeds{"total": {ID: "total"}}
		return cat
	}
	create := func(cat *api.CatalogState, init api.InitArgs) (*api.ExecutionPlan, *feedReader) {
		r := &feedReader{results: []feedResult{{value: float64(1)}}}
		req := feedRequest(cat, r, wrapID)
		req.Init = init
		req.Children = subFlowChildren
		pl, err := plan.Create(req)
		assert.NoError(t, err)
		return pl, r
	}

	t.Run("a const closes the child gate", func(t *testing.T) {
		pl, r := create(steps(&api.AttributeSpec{
			Role:  api.RoleConst,
			Const: &api.ConstConfig{Value: `"postal"`},
		}), nil)
		child := pl.Children[wrapID]
		assert.Equal(t, api.InitArgs{"kind": {"postal"}}, child.Init)
		assert.Equal(t, api.Steps{send.ID: send}, child.Steps)
		assert.Equal(t, api.FeedValues{"total": float64(1)}, child.FeedValues)
		assert.Equal(t, 1, r.reads)
	})

	t.Run("a passed input leaves the child gate unknown", func(t *testing.T) {
		cat := steps(&api.AttributeSpec{Role: api.RoleRequired})
		pl, r := create(cat, api.InitArgs{"kind": {"postal"}})
		child := pl.Children[wrapID]
		assert.Empty(t, child.Init)
		assert.Equal(t, api.Steps{send.ID: send, load.ID: load}, child.Steps)
		assert.Equal(t, []api.Name{"kind"}, child.Required)
		assert.Equal(t, api.FeedValues{"total": float64(1)}, child.FeedValues)
		assert.Equal(t, 1, r.reads)
	})

	t.Run("a Feed input is the parent's snapshot", func(t *testing.T) {
		pl, r := create(steps(&api.AttributeSpec{
			Role: api.RoleFeed,
			Feed: &api.FeedConfig{ID: "total"},
		}), nil)
		child := pl.Children[wrapID]
		assert.Equal(t, api.InitArgs{"kind": {float64(1)}}, child.Init)
		assert.Equal(t, api.Steps{send.ID: send}, child.Steps)
		assert.Equal(t, 1, r.reads)
	})
}

func TestChildNeedsProviderForOmittedInputs(t *testing.T) {
	load := planProvider("load", "data")
	send := planConsumer("send", "data", api.InputCollectFirst)
	wrap := planProvider(wrapID, "wrapped")
	wrap.Flow = &api.FlowConfig{Goals: api.Goals{Steps: []api.StepID{send.ID}}}
	for name, attr := range map[string]*api.AttributeSpec{
		"meta": {Role: api.RoleMeta},
		"optional-any": {
			Role:     api.RoleOptional,
			Optional: &api.OptionalConfig{Collect: api.InputCollectAny},
		},
	} {
		wrap.Attributes["data"] = attr
		cat := makeCatalogState(api.Steps{
			load.ID: load,
			send.ID: send,
			wrap.ID: wrap,
		})
		req := gateRequest(cat, api.Goals{Steps: []api.StepID{wrap.ID}}, nil)
		req.Children = subFlowChildren
		for mode, create := range planners {
			t.Run(mode+"/"+name, func(t *testing.T) {
				pl, err := create(req)
				assert.NoError(t, err)
				child := pl.Children[wrap.ID]
				assert.Contains(t, child.Steps, load.ID)
				assert.Empty(t, child.Required)
			})
		}
	}
}

func TestCollectAnyPassedToChild(t *testing.T) {
	load := planProvider("load", "data")
	send := planConsumer("send", "data", api.InputCollectFirst)
	wrap := planConsumer(wrapID, "data", api.InputCollectAny)
	wrap.Type = api.StepTypeFlow
	wrap.Flow = &api.FlowConfig{Goals: api.Goals{Steps: []api.StepID{send.ID}}}
	cat := makeCatalogState(api.Steps{
		send.ID: send,
		wrap.ID: wrap,
	})
	req := gateRequest(cat, api.Goals{Steps: []api.StepID{wrap.ID}}, nil)
	req.Children = subFlowChildren
	for mode, create := range planners {
		t.Run(mode, func(t *testing.T) {
			pl, err := create(req)
			assert.NoError(t, err)
			assert.Empty(t, pl.Required)
			assert.NotContains(t, pl.Children[wrap.ID].Steps, load.ID)
			assert.Equal(t, []api.Name{"data"}, pl.Children[wrap.ID].Required)
		})
	}
}

func TestSatisfiedGoalSkipsDependencies(t *testing.T) {
	load := planProvider("load", "data")
	load.Attributes["total"] = feedInput("total")
	send := planConsumer("send", "data", api.InputCollectFirst)
	send.Attributes["seed"] = &api.AttributeSpec{Role: api.RoleRequired}
	cat := makeCatalogState(api.Steps{
		load.ID: load,
		send.ID: send,
	})
	cat.Feeds = api.Feeds{"total": {ID: "total"}}
	for mode, create := range planners {
		t.Run(mode, func(t *testing.T) {
			r := &feedReader{results: []feedResult{{err: errFeedRead}}}
			req := feedRequest(cat, r, send.ID)
			req.Init = api.InitArgs{"result": {1}}
			pl, err := create(req)
			assert.Equal(t, 1, r.reads)
			if assert.NoError(t, err) {
				assert.Empty(t, pl.Steps)
				assert.Empty(t, pl.Required)
				assert.Equal(t, []api.Name{"result"}, pl.Excluded.Satisfied[send.ID])
			}
		})
	}
}

func withGate(st *api.Step, name api.Name, src string) *api.Step {
	st.Attributes[name] = &api.AttributeSpec{
		Role:  api.RoleRequired,
		Match: helpers.ArgEx(src),
	}
	return st
}

func gateRequest(cat *api.CatalogState, goals api.Goals, init api.InitArgs) *plan.Request {
	return &plan.Request{
		Match:   helpers.Matcher(),
		Catalog: *cat,
		Steps:   cat.Steps,
		Goals:   goals,
		Init:    init,
	}
}
