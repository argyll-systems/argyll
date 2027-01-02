package tests

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/flow"
	"github.com/argyll-systems/argyll/engine/pkg/step"
)

func TestMemoizationHit(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		s := helpers.NewTestStepWithArgs(helpers.StepArgs{})
		s.ID = "memo"
		s.Handling = api.HandlingMemoized
		s.Attributes["out"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, env.Engine.RegisterStep(s))
		env.MockClient.SetResponse("memo", api.Args{"out": "v1"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"memo"}},
			Steps: api.Steps{"memo": s},
		}

		id1 := api.FlowID("f1")
		err := env.Engine.StartPlan(id1, pl)
		assert.NoError(t, err)
		f1 := env.WaitForTerminalFlow(id1)
		assert.Equal(t, api.FlowCompleted, f1.Status)
		assert.Equal(t, "v1", f1.Attributes["out"][0].Value)
		assert.True(t, env.MockClient.WasInvoked("memo"))

		id2 := api.FlowID("f2")
		err = env.Engine.StartPlan(id2, pl)
		assert.NoError(t, err)
		f2 := env.WaitForTerminalFlow(id2)
		assert.Equal(t, api.FlowCompleted, f2.Status)
		assert.Equal(t, "v1", f2.Attributes["out"][0].Value)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 1)
	})
}

func TestMemoMetadata(t *testing.T) {
	for _, key := range []string{api.MetaFlowID, api.MetaWorkToken, api.MetaStepID, "tenant"} {
		for _, kind := range []api.StepType{api.StepTypeScript, api.StepTypeFlow} {
			t.Run(key+"/"+string(kind), func(t *testing.T) {
				s := helpers.NewScriptStep("s", helpers.Lua("return {y = m}"), "y")
				s.Attributes["m"] = &api.AttributeSpec{
					Role: api.RoleMeta,
					Meta: &api.MetaConfig{Key: key},
				}
				p := nested("p", "s")
				p.Attributes["y"] = &api.AttributeSpec{Role: api.RoleOutput}
				memo := s
				if kind == api.StepTypeFlow {
					memo = p
				}
				memo.Handling = api.HandlingMemoized

				r := start(t, goals(memo.ID), nil, s, p)
				pl := r.state().Plan
				var seen []any
				for i, tenant := range []string{"a", "a", "b"} {
					r.flowID = api.FlowID("flow" + strconv.Itoa(i))
					meta := flow.WithMetadata(api.Metadata{"tenant": tenant})
					assert.NoError(t, r.environment.Engine.StartPlan(r.flowID, pl, meta))
					r.settled()
					seen = append(seen, r.step(memo.ID).Outputs["y"])
				}
				shared := key == "tenant" || key == api.MetaStepID
				assert.Equal(t, shared, assert.ObjectsAreEqual(seen[0], seen[1]))
				assert.Equal(t, key == api.MetaStepID, assert.ObjectsAreEqual(seen[1], seen[2]))
			})
		}
	}
}

// TestMemoChildMetadata tests that identical items share a child's result unless metadata declared
// at any depth gives each child a value of its own
func TestMemoChildMetadata(t *testing.T) {
	for _, tt := range []struct {
		key    string
		depth  int
		shared bool
	}{
		{key: api.MetaParentFlowID, depth: 1, shared: true},
		{key: api.MetaParentStepID, depth: 1, shared: true},
		{key: api.MetaStepID, depth: 1, shared: true},
		{key: "tenant", depth: 1, shared: true},
		{key: api.MetaFlowID, depth: 1},
		{key: api.MetaParentFlowID, depth: 2},
		{key: api.MetaParentStepID, depth: 2, shared: true},
		{key: api.MetaStepID, depth: 2, shared: true},
		{key: "tenant", depth: 2, shared: true},
		{key: api.MetaFlowID, depth: 2},
	} {
		t.Run(tt.key+"/"+strconv.Itoa(tt.depth), func(t *testing.T) {
			s := helpers.NewScriptStep("s", helpers.Lua("return {y = m}"), "y")
			s.Attributes["m"] = &api.AttributeSpec{
				Role: api.RoleMeta,
				Meta: &api.MetaConfig{Key: tt.key},
			}
			inner := nested("inner", "s")
			inner.Attributes["y"] = &api.AttributeSpec{Role: api.RoleOutput}
			target := s.ID
			if tt.depth > 1 {
				target = inner.ID
			}
			p := forEach(nested("p", target), 1, "i")
			p.Attributes["y"] = &api.AttributeSpec{Role: api.RoleOutput}
			p.Handling = api.HandlingMemoized
			r := start(t, goals("p"), api.InitArgs{"i": {1, 1}}, p, inner, s)
			r.settled()

			started := 2
			if tt.shared {
				started = 1
			}
			assert.Len(t, r.events[api.WorkStartedEvent](api.EventTypeWorkStarted), started)
			var seen []any
			for _, work := range r.step("p").WorkItems {
				seen = append(seen, work.Outputs["y"])
			}
			assert.Len(t, seen, 2)
			assert.Equal(t, tt.shared, assert.ObjectsAreEqual(seen[0], seen[1]))
		})
	}
}

// TestMemoAgentPrompt checks that changing either part of the Step context invalidates a memo
func TestMemoAgentPrompt(t *testing.T) {
	calls := 0
	invoke := func(rt step.Runtime, st *api.Step, _ api.Args, tkn api.Token) error {
		calls++
		return rt.CompleteWork(tkn, api.Args{"out": string(st.Name) + st.Description})
	}
	env := helpers.NewTestEngineWithDeps(t, engine.Dependencies{
		Steps: step.NewRegistry(step.Handlers{
			api.StepTypeAgent: {Inline: true, Invoke: invoke},
		}),
	})
	defer env.Cleanup()
	st := &api.Step{
		ID:         "s",
		Name:       "first",
		Type:       api.StepTypeAgent,
		Handling:   api.HandlingMemoized,
		Attributes: api.AttributeSpecs{"out": {Role: api.RoleOutput}},
		Agent: &api.AgentConfig{
			Provider:  "test",
			Model:     "fake",
			Prologue:  "answer based on step context",
			MaxTurns:  1,
			MaxTokens: 1,
		},
	}
	r := &run{
		test:        t,
		environment: env,
	}
	assert.NoError(t, env.Engine.RegisterStep(st))
	for _, tt := range []struct {
		flowID      api.FlowID
		name        api.Name
		description string
		calls       int
	}{
		{flowID: "original", name: "first", calls: 1},
		{flowID: "renamed", name: "second", calls: 2},
		{flowID: "edited", name: "second", description: "changed", calls: 3},
		{flowID: "repeat", name: "second", description: "changed", calls: 3},
	} {
		next := st.Copy()
		next.Name = tt.name
		next.Description = tt.description
		assert.NoError(t, env.Engine.UpdateStep(next))
		r.flowID = tt.flowID
		r.begin(goals(st.ID), nil)
		assert.Equal(t, string(tt.name)+tt.description, r.step(st.ID).Outputs["out"])
		assert.Equal(t, tt.calls, calls)
	}
}

func TestMemoChildPlan(t *testing.T) {
	script := func(src string) *api.Step {
		return helpers.NewScriptStep("s", helpers.Lua(src), "y")
	}
	outer := nested("outer", "inner")
	inner := nested("inner", "s")
	for _, st := range []*api.Step{outer, inner} {
		st.Attributes["y"] = &api.AttributeSpec{Role: api.RoleOutput}
	}
	outer.Handling = api.HandlingMemoized
	r := prepare(t, outer, inner, script("return {y = 'old'}"))
	eng := r.environment.Engine

	run := func(fid api.FlowID) api.ExecutionState {
		r.flowID = fid
		r.begin(goals("outer"), nil)
		return r.step("outer")
	}
	assert.Equal(t, api.Args{"y": "old"}, run("one").Outputs)
	assert.Equal(t, api.Args{"y": "old"}, run("repeat").Outputs)
	assert.Empty(t, r.events[api.WorkStartedEvent](api.EventTypeWorkStarted))

	assert.NoError(t, eng.UpdateStep(script("return {y = 'new'}")))
	assert.Equal(t, api.Args{"y": "new"}, run("two").Outputs)

	assert.NoError(t, eng.UpdateStep(requires(script("return {y = 'old'}"), "z")))
	assert.Equal(t, api.StepFailed, run("three").Status)

	assert.NoError(t, eng.UpdateStep(script("return {y = 'old'}")))
	assert.Equal(t, api.Args{"y": "old"}, run("restored").Outputs)
	assert.Empty(t, r.events[api.WorkStartedEvent](api.EventTypeWorkStarted))
}

// TestMemoHeld tests that work held for an unhealthy Step, whether new or retrying, completes from
// a result memoized while it waits, and other work stays held
func TestMemoHeld(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		eng := env.Engine
		s := requires(service("s", "y"), "x")
		s.Handling = api.HandlingMemoized
		s.WorkConfig = &api.WorkConfig{
			MaxRetries:  1,
			InitBackoff: windowMS,
			MaxBackoff:  windowMS,
		}
		assert.NoError(t, eng.RegisterStep(s))
		assert.NoError(t, eng.Start())

		at := func(fid api.FlowID) *run {
			return &run{
				test:        t,
				environment: env,
				flowID:      fid,
			}
		}
		for _, fid := range []api.FlowID{"source", "retrying"} {
			at(fid).begin(goals("s"), api.InitArgs{"x": {"same"}})
		}
		at("retrying").retry("s")
		assert.NoError(t, eng.UpdateStepHealth("s", api.HealthUnhealthy, "down"))
		at("held").begin(goals("s"), api.InitArgs{"x": {"same"}})
		at("miss").begin(goals("s"), api.InitArgs{"x": {"other"}})
		at("held").check("s", api.WorkPending)

		at("source").complete("s", api.Args{"y": "done"})
		for _, fid := range []api.FlowID{"retrying", "held"} {
			assert.Equal(t, api.FlowCompleted, env.WaitForTerminalFlow(fid).Status)
			assert.Equal(t, api.Args{"y": "done"}, at(fid).step("s").Outputs)
		}
		at("miss").check("s", api.WorkPending)
	})
}

func TestMemoizationMiss(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		s := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"in"}})
		s.ID = "memo"
		s.Handling = api.HandlingMemoized
		s.Attributes["out"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}

		assert.NoError(t, env.Engine.RegisterStep(s))

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"memo"}},
			Steps: api.Steps{"memo": s},
		}

		env.MockClient.SetResponse("memo", api.Args{"out": "a"})
		id1 := api.FlowID("f1")
		err := env.Engine.StartPlan(id1, pl.SetInit(api.InitArgs{
			"in": {"a"},
		}))
		assert.NoError(t, err)
		f1 := env.WaitForTerminalFlow(id1)
		assert.Equal(t, api.FlowCompleted, f1.Status)
		assert.Equal(t, "a", f1.Attributes["out"][0].Value)

		env.MockClient.SetResponse("memo", api.Args{"out": "b"})
		id2 := api.FlowID("f2")
		err = env.Engine.StartPlan(id2, pl.SetInit(api.InitArgs{
			"in": {"b"},
		}))
		assert.NoError(t, err)
		f2 := env.WaitForTerminalFlow(id2)
		assert.Equal(t, api.FlowCompleted, f2.Status)
		assert.Equal(t, "b", f2.Attributes["out"][0].Value)
	})
}
