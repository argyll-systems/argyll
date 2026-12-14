package plan_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
)

type (
	planner func(*plan.Request) (*api.ExecutionPlan, error)

	feedReader struct {
		results []feedResult
		reads   int
	}

	feedResult struct {
		value any
		err   error
	}
)

var (
	errFeedRead = errors.New("feed read failed")
)

var planners = map[string]planner{
	"create":  plan.Create,
	"preview": plan.Preview,
}

func TestPlanFeeds(t *testing.T) {
	charge := planProvider("charge", "amount")
	refund := planProvider("refund", "amount")
	reader := planProvider("reader", "ran")
	reader.Attributes["total"] = &api.AttributeSpec{
		Role: api.RoleFeed,
		Feed: &api.FeedConfig{ID: "order-total"},
	}
	unrelated := planProvider("unrelated", "x")
	total := &api.Feed{
		ID:         "order-total",
		Attributes: api.Slice[api.Name]{"amount"},
	}
	idle := &api.Feed{
		ID:         "idle",
		Attributes: api.Slice[api.Name]{"missing"},
	}

	t.Run("includes consumed and sourced Feeds", func(t *testing.T) {
		cat := makeCatalogState(api.Steps{
			"charge":    charge,
			"reader":    reader,
			"unrelated": unrelated,
		})
		cat.Feeds = api.Feeds{
			total.ID: total,
			idle.ID:  idle,
		}

		pl, err := feedPlan(cat, "charge", "reader")
		assert.NoError(t, err)
		sourced := api.PlanFeed{
			Feed:    total,
			Sources: []api.StepID{"charge"},
		}
		assert.Equal(t, api.PlanFeeds{total.ID: sourced}, pl.Feeds)
	})

	t.Run("omits a read Feed without sources", func(t *testing.T) {
		cat := makeCatalogState(api.Steps{"reader": reader})
		cat.Feeds = api.Feeds{total.ID: total}

		pl, err := feedPlan(cat, "reader")
		assert.NoError(t, err)
		assert.Nil(t, pl.Feeds)
		assert.Contains(t, pl.FeedValues, total.ID)
	})

	t.Run("sources every provider of the Attribute", func(t *testing.T) {
		cat := makeCatalogState(api.Steps{
			"charge": charge,
			"refund": refund,
		})
		cat.Feeds = api.Feeds{total.ID: total}

		pl, err := feedPlan(cat, "charge", "refund")
		assert.NoError(t, err)
		sources := api.Slice[api.StepID]{"charge", "refund"}
		assert.Equal(t, sources, pl.Feeds[total.ID].Sources)
	})

	t.Run("restricts sources to the Feed's Space", func(t *testing.T) {
		cat := makeCatalogState(api.Steps{
			"charge": charge,
			"refund": refund,
		})
		spaced := &api.Feed{
			ID:         "order-total",
			Attributes: api.Slice[api.Name]{"amount"},
			SpaceID:    "billing",
		}
		cat.Feeds = api.Feeds{spaced.ID: spaced}
		cat.Spaces.Selected = api.Map[api.SpaceID, api.Slice[api.StepID]]{
			"billing": {"refund"},
		}

		pl, err := feedPlan(cat, "charge", "refund")
		assert.NoError(t, err)
		assert.Equal(t, api.Slice[api.StepID]{"refund"}, pl.Feeds[spaced.ID].Sources)

		pl, err = feedPlan(cat, "charge")
		assert.NoError(t, err)
		assert.Nil(t, pl.Feeds)
	})

	t.Run("omits Feeds when none apply", func(t *testing.T) {
		cat := makeCatalogState(api.Steps{"unrelated": unrelated})
		cat.Feeds = api.Feeds{total.ID: total}

		pl, err := feedPlan(cat, "unrelated")
		assert.NoError(t, err)
		assert.Nil(t, pl.Feeds)
	})
}

func TestFeedReadsUpFront(t *testing.T) {
	reader := planProvider("reader", "ran")
	reader.Attributes["mode"] = &api.AttributeSpec{
		Role: api.RoleFeed,
		Feed: &api.FeedConfig{ID: "mode"},
	}
	unrelated := planProvider("unrelated", "x")
	feeds := api.Feeds{
		"mode": {ID: "mode"},
		"idle": {ID: "idle"},
	}

	t.Run("reads only Feeds the goals can reach", func(t *testing.T) {
		cat := makeCatalogState(api.Steps{
			reader.ID:    reader,
			unrelated.ID: unrelated,
		})
		cat.Feeds = feeds
		r := &feedReader{results: []feedResult{{value: "on"}}}
		pl, err := plan.Create(feedRequest(cat, r, unrelated.ID))
		assert.NoError(t, err)
		assert.Nil(t, pl.FeedValues)
		assert.Zero(t, r.reads)
	})

	t.Run("reads Feeds of a child Space's Steps", func(t *testing.T) {
		st := planProvider("sub-flow", "expanded")
		st.Flow = &api.FlowConfig{
			Goals:   api.Goals{Steps: []api.StepID{reader.ID}},
			SpaceID: "payments",
		}
		cat := makeCatalogState(api.Steps{
			reader.ID: reader,
			st.ID:     st,
		})
		cat.Feeds = feeds
		cat.Spaces = api.Spaces{
			Defined: api.Map[api.SpaceID, api.Space]{
				"payments": {
					ID:  "payments",
					QBE: api.SpaceQuery{{"domain:payments"}},
				},
			},
			Selected: api.Map[api.SpaceID, api.Slice[api.StepID]]{
				"payments": {reader.ID},
			},
		}
		r := &feedReader{results: []feedResult{{value: "on"}}}
		steps := api.Steps{st.ID: st}

		pl, err := plan.Create(&plan.Request{
			Match:     helpers.Matcher(),
			FeedValue: r.read,
			Children:  subFlowChildren,
			Catalog:   *cat,
			Steps:     steps,
			Goals:     api.Goals{Steps: []api.StepID{st.ID}},
		})
		assert.NoError(t, err)
		assert.Equal(t, api.FeedValues{"mode": "on"}, pl.Children[st.ID].FeedValues)
		assert.Equal(t, 1, r.reads)
	})
}

func TestFeedSnapshotOrder(t *testing.T) {
	load := planProvider("load", "data")
	load.Attributes["price"] = feedInput("price")
	send := planConsumer("send", "data", api.InputCollectFirst)
	send.Attributes["mode"] = feedInput("mode")
	send.Attributes["mode"].Match = luaMatch(`return value == "on"`)
	send.Attributes["alias"] = feedInput("mode")
	fallback := planProvider("fallback", "sent")
	fallback.Attributes["mode"] = feedInput("mode")
	fallback.Attributes["limit"] = feedInput("limit")
	idle := planProvider("idle", "unused")
	idle.Attributes["other"] = feedInput("other")
	send.Flow = &api.FlowConfig{Goals: api.Goals{Steps: []api.StepID{idle.ID}}}
	cat := makeCatalogState(api.Steps{
		load.ID:     load,
		send.ID:     send,
		fallback.ID: fallback,
		idle.ID:     idle,
	})
	cat.Feeds = api.Feeds{
		"mode":  {ID: "mode"},
		"price": {ID: "price"},
		"limit": {ID: "limit"},
		"other": {ID: "other"},
	}

	for name, create := range planners {
		t.Run(name, func(t *testing.T) {
			var reads []api.FeedID
			match := helpers.Matcher()
			want := []api.FeedID{"mode", "price", "limit"}
			matches := 0
			pl, err := create(&plan.Request{
				Children: subFlowChildren,
				Catalog:  *cat,
				Steps:    cat.Steps,
				Goals: api.Goals{
					Steps: []api.StepID{send.ID},
					Else:  &api.Goals{Steps: []api.StepID{fallback.ID}},
				},
				Init: api.InitArgs{"mode": {"on"}},
				FeedValue: func(f *api.Feed) (any, error) {
					reads = append(reads, f.ID)
					return "off", nil
				},
				Match: func(cfg *api.ScriptConfig, value any) (bool, error) {
					matches++
					assert.ElementsMatch(t, want, reads)
					return match(cfg, value)
				},
			})
			if !assert.NoError(t, err) {
				return
			}
			assert.Equal(t, 1, matches)
			assert.ElementsMatch(t, want, reads)
			assert.NotContains(t, pl.Steps, load.ID)
			assert.Nil(t, pl.Children)
			assert.Empty(t, pl.Required)
			assert.Equal(t, api.FeedValues{"mode": "off", "limit": "off"}, pl.FeedValues)
		})
	}
}

func TestChildSpaceSnapshots(t *testing.T) {
	reader := planProvider("reader", "result")
	reader.Attributes["shared"] = feedInput("shared")
	reader.Attributes["mode"] = feedInput("mode")
	reader.Attributes["mode"].Match = luaMatch(`return value == "on"`)
	reader.Attributes["data"] = &api.AttributeSpec{Role: api.RoleRequired}
	load := planProvider("load", "data")
	load.Attributes["price"] = feedInput("price")
	outside := planProvider("outside", "data")
	outside.Attributes["outside"] = feedInput("outside")
	idle := planProvider("idle", "unused")
	idle.Attributes["idle"] = feedInput("idle")
	first := planProvider("first", "a")
	second := planProvider("second", "b")
	for _, st := range []*api.Step{first, second} {
		st.Flow = &api.FlowConfig{
			Goals:   api.Goals{Steps: []api.StepID{reader.ID}},
			SpaceID: "payments",
		}
	}
	first.Attributes["shared"] = feedInput("shared")
	cat := makeCatalogState(api.Steps{
		first.ID:   first,
		second.ID:  second,
		reader.ID:  reader,
		load.ID:    load,
		outside.ID: outside,
		idle.ID:    idle,
	})
	cat.Feeds = api.Feeds{
		"shared":  {ID: "shared"},
		"mode":    {ID: "mode"},
		"price":   {ID: "price"},
		"idle":    {ID: "idle"},
		"outside": {ID: "outside"},
	}
	cat.Spaces = api.Spaces{
		Defined: api.Map[api.SpaceID, api.Space]{"payments": {ID: "payments"}},
		Selected: api.Map[api.SpaceID, api.Slice[api.StepID]]{
			"payments": {reader.ID, load.ID, idle.ID},
		},
	}

	for name, create := range planners {
		t.Run(name, func(t *testing.T) {
			var reads []api.FeedID
			match := helpers.Matcher()
			want := []api.FeedID{"shared", "mode", "price"}
			pl, err := create(&plan.Request{
				Children: subFlowChildren,
				Catalog:  *cat,
				Steps:    api.Steps{first.ID: first, second.ID: second},
				Goals:    api.Goals{Steps: []api.StepID{first.ID, second.ID}},
				FeedValue: func(f *api.Feed) (any, error) {
					reads = append(reads, f.ID)
					if f.ID == "price" {
						return nil, errFeedRead
					}
					return "off", nil
				},
				Match: func(cfg *api.ScriptConfig, value any) (bool, error) {
					assert.ElementsMatch(t, want, reads)
					return match(cfg, value)
				},
			})
			if !assert.NoError(t, err) {
				return
			}
			assert.ElementsMatch(t, want, reads)
			assert.Equal(t, api.FeedValues{"shared": "off"}, pl.FeedValues)
			for _, sid := range []api.StepID{first.ID, second.ID} {
				child := pl.Children[sid]
				if assert.NotNil(t, child) {
					assert.Equal(t, api.Steps{reader.ID: reader}, child.Steps)
					assert.Equal(t,
						api.FeedValues{"shared": "off", "mode": "off"}, child.FeedValues)
				}
			}
		})
	}
}

func TestFeedErrorAcrossPlans(t *testing.T) {
	load := planProvider("load", "data")
	load.Attributes["total"] = feedInput("total")
	closed := withGate(planConsumer("closed", "data", api.InputCollectFirst), "run", "return value")
	reader := planProvider("reader", "seen")
	reader.Attributes["total"] = feedInput("total")
	wrap := planProvider("wrap", "wrapped")
	wrap.Flow = &api.FlowConfig{Goals: api.Goals{Steps: []api.StepID{reader.ID}}}
	cat := makeCatalogState(api.Steps{
		load.ID:   load,
		closed.ID: closed,
		reader.ID: reader,
		wrap.ID:   wrap,
	})
	cat.Feeds = api.Feeds{"total": {ID: "total"}}

	for name, create := range planners {
		t.Run(name, func(t *testing.T) {
			r := &feedReader{results: []feedResult{{err: errFeedRead}, {value: "ok"}}}
			req := feedRequest(cat, r, closed.ID, wrap.ID)
			req.Init = api.InitArgs{"run": {false}}
			var children []api.StepID
			req.Children = func(st *api.Step) (*api.Goals, error) {
				children = append(children, st.ID)
				assert.Equal(t, 1, r.reads)
				return subFlowChildren(st)
			}
			_, err := create(req)
			assert.ErrorIs(t, err, errFeedRead)
			assert.Equal(t, []api.StepID{wrap.ID}, children)
			assert.Equal(t, 1, r.reads)
		})
	}
}

func TestFeedMatchGatesPlan(t *testing.T) {
	load := planProvider("load", "data")
	send := planProvider("send", "sent")
	send.Attributes["data"] = &api.AttributeSpec{Role: api.RoleRequired}
	send.Attributes["mode"] = &api.AttributeSpec{
		Role: api.RoleFeed,
		Feed: &api.FeedConfig{ID: "mode"},
		Match: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   `return value == "on"`,
		},
	}
	notify := planConsumer("notify", "sent", api.InputCollectFirst)
	cat := makeCatalogState(api.Steps{
		load.ID:   load,
		send.ID:   send,
		notify.ID: notify,
	})
	cat.Feeds = api.Feeds{"mode": {ID: "mode"}}

	for name, create := range planners {
		t.Run(name, func(t *testing.T) {
			t.Run("unmatched value prunes providers", func(t *testing.T) {
				r := &feedReader{results: []feedResult{{value: "off"}}}
				pl, err := create(feedRequest(cat, r, send.ID))
				assert.NoError(t, err)
				assert.Equal(t, api.Steps{send.ID: send}, pl.Steps)
				assert.Empty(t, pl.Attributes)
				assert.Empty(t, pl.Required)
				assert.Empty(t, pl.Excluded.Blocked)
				assert.Equal(t, api.FeedValues{"mode": "off"}, pl.FeedValues)
				assert.Equal(t, 1, r.reads)
			})

			t.Run("matched value keeps providers", func(t *testing.T) {
				r := &feedReader{results: []feedResult{{value: "on"}}}
				pl, err := create(feedRequest(cat, r, send.ID))
				assert.NoError(t, err)
				assert.Equal(t, api.Steps{send.ID: send, load.ID: load}, pl.Steps)
				assert.Equal(t, api.Slice[api.StepID]{load.ID}, pl.Attributes["data"].Providers)
				assert.Empty(t, pl.Required)
				assert.Equal(t, api.FeedValues{"mode": "on"}, pl.FeedValues)
				assert.Equal(t, 1, r.reads)
			})

			t.Run("null is a value", func(t *testing.T) {
				r := &feedReader{results: []feedResult{{value: nil}}}
				pl, err := create(feedRequest(cat, r, send.ID))
				assert.NoError(t, err)
				assert.NotContains(t, pl.Steps, load.ID)
				assert.Equal(t, api.FeedValues{"mode": nil}, pl.FeedValues)
			})

			t.Run("unmatched value excludes a gated provider", func(t *testing.T) {
				r := &feedReader{results: []feedResult{{value: "off"}}}
				pl, err := create(feedRequest(cat, r, notify.ID))
				assert.NoError(t, err)
				assert.Equal(t, api.Steps{notify.ID: notify}, pl.Steps)
				assert.Equal(t, []api.Name{"mode"}, pl.Excluded.Blocked[send.ID])
				assert.Equal(t, []api.Name{"sent"}, pl.Required)
				assert.Nil(t, pl.FeedValues)
				assert.Equal(t, 1, r.reads)
			})

			t.Run("permanent read error fails the plan once", func(t *testing.T) {
				r := &feedReader{results: []feedResult{{err: errFeedRead}}}
				_, err := create(feedRequest(cat, r, send.ID))
				assert.ErrorIs(t, err, errFeedRead)
				assert.Equal(t, 1, r.reads)
			})

			t.Run("transient read error is kept for the plan", func(t *testing.T) {
				r := &feedReader{results: []feedResult{
					{err: errFeedRead}, {value: "on"},
				}}
				_, err := create(feedRequest(cat, r, send.ID))
				assert.ErrorIs(t, err, errFeedRead)
				assert.Equal(t, 1, r.reads)
			})

			t.Run("read error on an excluded reader", func(t *testing.T) {
				r := &feedReader{results: []feedResult{{err: errFeedRead}}}
				other := planProvider("other", "sent")
				cat := makeCatalogState(api.Steps{
					send.ID:   send,
					other.ID:  other,
					notify.ID: notify,
				})
				cat.Feeds = api.Feeds{"mode": {ID: "mode"}}
				pl, err := create(feedRequest(cat, r, notify.ID))
				assert.NoError(t, err)
				assert.Equal(t, api.Steps{notify.ID: notify, other.ID: other}, pl.Steps)
				assert.Empty(t, pl.Excluded.Blocked)
				assert.Equal(t, 1, r.reads)
			})
		})
	}

	t.Run("missing reader fails the plan", func(t *testing.T) {
		_, err := plan.Create(&plan.Request{
			Match:   helpers.Matcher(),
			Catalog: *cat,
			Steps:   cat.Steps,
			Goals:   api.Goals{Steps: []api.StepID{send.ID}},
		})
		assert.ErrorIs(t, err, plan.ErrFeedReaderMissing)
	})

	t.Run("missing Feed fails the plan", func(t *testing.T) {
		cat := makeCatalogState(cat.Steps)
		r := &feedReader{results: []feedResult{{value: "on"}}}
		_, err := plan.Create(feedRequest(cat, r, send.ID))
		assert.ErrorIs(t, err, api.ErrFeedNotFound)
		assert.Zero(t, r.reads)
	})
}

func TestClosedHealthFeedGate(t *testing.T) {
	goal := planProvider("goal", "result")
	goal.Attributes["child"] = feedInput("child")
	wrap := planProvider("wrap", "out")
	wrap.Attributes["mode"] = feedInput("mode")
	wrap.Attributes["mode"].Match = luaMatch(`return value == "on"`)
	cat := makeCatalogState(api.Steps{goal.ID: goal, wrap.ID: wrap})
	cat.Feeds = api.Feeds{"mode": {ID: "mode"}, "child": {ID: "child"}, "extra": {ID: "extra"}}
	req := feedRequest(cat, nil, goal.ID)
	var reads []api.FeedID
	req.FeedValue = func(f *api.Feed) (any, error) {
		reads = append(reads, f.ID)
		if f.ID == "mode" {
			return "off", nil
		}
		return nil, errFeedRead
	}
	steps, err := plan.NewHealthPlanner(req)(wrap, &req.Goals, api.NoSpace)
	assert.NoError(t, err)
	assert.Empty(t, steps)
	assert.Equal(t, []api.FeedID{"mode"}, reads)

	reads = nil
	wrap.Attributes["extra"] = feedInput("extra")
	_, err = plan.NewHealthPlanner(req)(wrap, &req.Goals, api.NoSpace)
	assert.ErrorIs(t, err, errFeedRead)
	assert.ElementsMatch(t, []api.FeedID{"mode", "extra"}, reads)
}

func TestHealthFeedError(t *testing.T) {
	goal := planProvider("goal", "result")
	cat := makeCatalogState(api.Steps{goal.ID: goal})
	cat.Feeds = api.Feeds{"mode": {ID: "mode"}}
	r := &feedReader{results: []feedResult{{err: errFeedRead}, {value: "ok"}}}
	req := feedRequest(cat, r, goal.ID)
	check := plan.NewHealthPlanner(req)
	wrap := &api.Step{Attributes: api.AttributeSpecs{"mode": feedInput("mode")}}
	for _, id := range []api.StepID{"first", "second"} {
		wrap.ID = id
		_, err := check(wrap, &req.Goals, api.NoSpace)
		assert.ErrorIs(t, err, errFeedRead)
	}
	assert.Equal(t, 1, r.reads)

	steps, err := plan.NewHealthPlanner(req)(wrap, &req.Goals, api.NoSpace)
	assert.NoError(t, err)
	assert.Contains(t, steps, goal.ID)
	assert.Equal(t, 2, r.reads)
}

func (r *feedReader) read(*api.Feed) (any, error) {
	res := r.results[min(r.reads, len(r.results)-1)]
	r.reads++
	return res.value, res.err
}

func feedPlan(cat *api.CatalogState, goals ...api.StepID) (*api.ExecutionPlan, error) {
	r := &feedReader{results: []feedResult{{}}}
	return plan.Create(feedRequest(cat, r, goals...))
}

func feedRequest(cat *api.CatalogState, r *feedReader, goals ...api.StepID) *plan.Request {
	return &plan.Request{
		Match:     helpers.Matcher(),
		FeedValue: r.read,
		Catalog:   *cat,
		Steps:     cat.Steps,
		Goals:     api.Goals{Steps: goals},
	}
}

func feedInput(id api.FeedID) *api.AttributeSpec {
	return &api.AttributeSpec{
		Role: api.RoleFeed,
		Feed: &api.FeedConfig{ID: id},
	}
}
