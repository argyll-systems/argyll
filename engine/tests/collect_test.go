package tests

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// TestSuppliedPlanWithoutProvider checks a required input after a separate Match gate opens
func TestSuppliedPlanWithoutProvider(t *testing.T) {
	for _, mode := range []api.InputCollect{"first", "last", "all", "some", "any"} {
		t.Run(string(mode), func(t *testing.T) {
			g := requires(collects(mode, "g", "x", ""), "gate")
			g.Attributes["gate"].Match = helpers.ArgEx("value > 0")
			r := prepare(t, service("a", "gate"), g)
			e := r.environment.Engine
			pl, err := e.CreatePlan(api.ExecutionPlanRequest{Goals: goals("g")})
			if !assert.NoError(t, err) {
				return
			}
			pl.Attributes = api.AttributeGraph{}.AddStep(pl.Steps["a"]).AddStep(pl.Steps["g"])
			assert.NoError(t, e.ValidatePlan(pl))
			assert.NoError(t, e.StartPlan(r.flowID, pl))
			r.complete("a", api.Args{"gate": 1})
			r.restart()
			if mode == api.InputCollectAny {
				assert.Equal(t, api.StepActive, r.step("g").Status)
				return
			}
			r.deactivated()
			assert.Equal(t, api.StepFailed, r.step("g").Status)
			assert.Equal(t, api.FlowFailed, r.state().Status)
		})
	}
}

func TestCollectAny(t *testing.T) {
	a := service("a", "x")
	b := service("b", "x")
	for _, tt := range []struct {
		name  string
		match string
		steps []*api.Step
		init  api.InitArgs
		act   func(*run)
		want  []any
	}{
		{
			name: "no providers",
			want: []any{},
		},
		{
			name: "empty init",
			init: api.InitArgs{"x": {}},
			want: []any{},
		},
		{
			name: "init",
			init: api.InitArgs{"x": {2, 1}},
			want: []any{2, 1},
		},
		{
			name:  "init without matches",
			match: "value > 5",
			init:  api.InitArgs{"x": {1, 2}},
			want:  []any{},
		},
		{
			name:  "providers without values",
			steps: []*api.Step{a, b},
			act: func(r *run) {
				r.complete("a", nil)
				r.complete("b", nil)
			},
			want: []any{},
		},
		{
			name:  "failed providers",
			steps: []*api.Step{a, b},
			act: func(r *run) {
				r.fail("a")
				r.fail("b")
			},
			want: []any{},
		},
		{
			name:  "skipped provider",
			steps: []*api.Step{requires(service("s", "x"), "k"), service("k", "k"), b},
			act: func(r *run) {
				r.fail("k")
				r.complete("b", api.Args{"x": 1})
			},
			want: []any{1},
		},
		{
			name:  "no matches",
			match: "value > 5",
			steps: []*api.Step{a, b},
			act: func(r *run) {
				r.complete("a", api.Args{"x": 1})
				r.complete("b", api.Args{"x": 2})
			},
			want: []any{},
		},
		{
			name:  "completion order",
			match: "value > 1",
			steps: []*api.Step{a, b, service("c", "x")},
			act: func(r *run) {
				r.complete("c", api.Args{"x": 3})
				r.complete("a", api.Args{"x": 1})
				r.complete("b", api.Args{"x": 2})
			},
			want: []any{3, 2},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := collectAny("g", "x", tt.match)
			r := start(t, goals("g"), tt.init, append(tt.steps, g)...)
			if tt.act != nil {
				r.check("b", api.WorkActive)
				assert.Equal(t, api.StepPending, r.step("g").Status)
				tt.act(r)
			}
			r.restart()
			assert.EqualValues(t, api.Args{"x": tt.want}, r.step("g").Inputs)
			r.complete("g", nil)
			r.settled()
		})
	}
}

func TestCollectAnyWaits(t *testing.T) {
	r := start(t, goals("g"), nil, service("a", "x"), service("b", "x"), collectAny("g", "x", ""))
	r.complete("a", api.Args{"x": 1})
	r.restart()
	assert.Equal(t, api.StepPending, r.step("g").Status)
	r.complete("b", nil)
	assert.Equal(t, api.Args{"x": []any{1}}, r.step("g").Inputs)
}

func TestCollectAnyMatchError(t *testing.T) {
	r := start(t, goals("g"), nil, service("a", "x"), collectAny("g", "x", "value / 0 > 1"))
	r.complete("a", api.Args{"x": 1})
	assert.Equal(t, api.StepFailed, r.step("g").Status)
	assert.Contains(t, r.step("g").Error, engine.ErrMatchEvalFailed.Error())
	assert.Equal(t, api.FlowFailed, r.state().Status)
}

func TestCollectAnyOptional(t *testing.T) {
	for _, tt := range []struct {
		name string
		act  func(*run)
		want any
	}{
		{
			name: "expired",
			act:  (*run).expire,
			want: "fallback",
		},
		{
			name: "expired after a value",
			act: func(r *run) {
				r.complete("a", api.Args{"x": 2})
				r.expire()
			},
			want: "fallback",
		},
		{
			name: "finished without matches",
			act: func(r *run) {
				r.complete("a", api.Args{"x": 1})
				r.complete("b", nil)
			},
			want: []any{},
		},
		{
			name: "finished",
			act: func(r *run) {
				r.complete("a", api.Args{"x": 2})
				r.complete("b", api.Args{"x": 3})
			},
			want: []any{2, 3},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := optional("g", "x", api.InputCollectAny)
			g.Attributes["x"].Match = helpers.ArgEx("value > 1")
			r := start(t, goals("g"), nil, service("a", "x"), service("b", "x"), g)
			tt.act(r)
			r.restart()
			assert.Equal(t, tt.want, r.step("g").Inputs["x"])
		})
	}
}

func TestCollectAnyPredicate(t *testing.T) {
	for _, tt := range []struct {
		predicate string
		values    []any
		want      api.StepStatus
	}{
		{predicate: "length(x) == 0", want: api.StepActive},
		{predicate: "length(x) > 0", want: api.StepSkipped},
		{predicate: "length(x) == 0", values: []any{1}, want: api.StepSkipped},
		{predicate: "length(x) == 1", values: []any{1}, want: api.StepActive},
		{predicate: "length(x) >= 3", values: []any{1, 2}, want: api.StepSkipped},
		{predicate: "length(x) >= 3", values: []any{1, 2, 3}, want: api.StepActive},
	} {
		t.Run(tt.predicate+" "+string(tt.want), func(t *testing.T) {
			g := collectAny("g", "x", "")
			g.Predicate = helpers.ArgEx(tt.predicate)
			r := start(t, goals("g"), api.InitArgs{"x": tt.values}, g)
			assert.Equal(t, tt.want, r.step("g").Status)
			if tt.want == api.StepSkipped {
				r.settled()
			}
		})
	}
}

func TestCollectAnyForEach(t *testing.T) {
	g := collectAny("g", "x", "value > 5")
	g.Attributes["x"].Required.ForEach = true
	r := start(t, goals("g"), nil, provider("a", "x"), g)
	r.complete("a", api.Args{"x": 1})
	assert.Equal(t, api.StepCompleted, r.step("g").Status)
	assert.Empty(t, r.step("g").WorkItems)
	r.undo("a")
	r.settled()
}

func TestCollectAnyChild(t *testing.T) {
	g := collectAny("g", "x", "value > 1")
	r := start(t, goals("outer"), nil,
		nested("outer", "p"), nested("p", "g"), provider("a", "x"), provider("b", "x"), g)
	child := r.child("outer").child("p")
	child.complete("a", api.Args{"x": 1})
	child.restart()
	assert.Equal(t, api.StepPending, child.step("g").Status)
	child.complete("b", api.Args{"x": 2})
	assert.Equal(t, api.Args{"x": []any{2}}, child.step("g").Inputs)
	child.complete("g", nil)
	child.undo("a")
	child.check("b", api.WorkSucceeded)
	child.settled()
	r.settled()
}

func TestCollectSome(t *testing.T) {
	for _, tt := range []struct {
		name   string
		match  string
		act    func(*run)
		status api.StepStatus
		want   any
	}{
		{
			name: "one value",
			act: func(r *run) {
				r.complete("a", api.Args{"x": 1})
				r.fail("b")
			},
			status: api.StepActive,
			want:   []any{1},
		},
		{
			name: "zero values",
			act: func(r *run) {
				r.complete("a", nil)
				r.fail("b")
			},
			status: api.StepFailed,
		},
		{
			name:  "one match",
			match: "value > 1",
			act: func(r *run) {
				r.complete("a", api.Args{"x": 1})
				r.complete("b", api.Args{"x": 2})
			},
			status: api.StepActive,
			want:   []any{2},
		},
		{
			name:  "zero matches",
			match: "value > 5",
			act: func(r *run) {
				r.complete("a", api.Args{"x": 1})
				r.complete("b", api.Args{"x": 2})
			},
			status: api.StepSkipped,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := collects(api.InputCollectSome, "g", "x", tt.match)
			r := start(t, goals("g"), nil, service("a", "x"), service("b", "x"), g)
			assert.Equal(t, api.StepPending, r.step("g").Status)
			tt.act(r)
			r.restart()
			assert.Equal(t, tt.status, r.step("g").Status)
			assert.Equal(t, tt.want, r.step("g").Inputs["x"])
		})
	}

	t.Run("for each", func(t *testing.T) {
		g := collects(api.InputCollectSome, "g", "x", "value > 5")
		g.Attributes["x"].Required.ForEach = true
		r := start(t, goals("g"), nil, provider("a", "x"), g)
		r.complete("a", api.Args{"x": 1})
		assert.Equal(t, api.StepSkipped, r.step("g").Status)
		r.undo("a")
		r.deactivated()
	})

	t.Run("optional", func(t *testing.T) {
		r := start(t, goals("g"), nil, service("a", "x"), optional("g", "x", api.InputCollectSome))
		r.complete("a", nil)
		assert.Equal(t, "fallback", r.step("g").Inputs["x"])
	})
}

func collectAny(sid api.StepID, name api.Name, match string) *api.Step {
	return collects(api.InputCollectAny, sid, name, match)
}

func collects(collect api.InputCollect, sid api.StepID, name api.Name, match string) *api.Step {
	st := requires(service(sid), name)
	st.Attributes[name].Required = &api.RequiredConfig{Collect: collect}
	if match != "" {
		st.Attributes[name].Match = helpers.ArgEx(match)
	}
	return st
}
