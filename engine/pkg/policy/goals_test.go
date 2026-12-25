package policy_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

const chainLength = 1000

func BenchmarkGoalScope(b *testing.B) {
	pl := &api.ExecutionPlan{
		Steps:      api.Steps{},
		Attributes: api.AttributeGraph{},
	}
	blocking := util.Set[api.StepID]{}
	var last api.StepID
	for i := range chainLength {
		id := api.StepID(strconv.Itoa(i))
		name := api.Name(id)
		pl.Steps[id] = &api.Step{Attributes: api.AttributeSpecs{name: {Role: api.RoleRequired}}}
		if i > 0 {
			pl.Attributes[name] = &api.AttributeEdges{Providers: []api.StepID{last}}
		}
		blocking.Add(id)
		last = id
	}
	b.Run("planned", func(b *testing.B) {
		for b.Loop() {
			policy.GoalScope(pl, []api.StepID{last})
		}
	})
	b.Run("compensation wave", func(b *testing.B) {
		for b.Loop() {
			policy.ProviderScope(pl, blocking)
		}
	})
}

func TestFallbackGoals(t *testing.T) {
	pl := &api.ExecutionPlan{
		Goals: api.Goals{
			Steps: []api.StepID{"primary"},
			Else:  &api.Goals{Steps: []api.StepID{"fallback"}},
		},
		Steps: api.Steps{
			"primary":  {},
			"fallback": {Attributes: api.AttributeSpecs{"x": {Role: api.RoleRequired}}},
			"source":   {},
		},
		Attributes: api.AttributeGraph{"x": {Providers: []api.StepID{"source"}}},
	}
	fl := &api.FlowState{
		Plan: pl,
		Executions: api.Executions{
			"fallback": {Status: api.StepPending},
			"source":   {Status: api.StepPending},
		},
	}
	planned := func(api.StepID) ([]api.StepID, bool) { return nil, false }
	for _, tt := range []struct {
		primary          api.StepStatus
		kept             []api.StepID
		rollbackFallback bool
	}{
		{primary: api.StepPending, kept: pl.Goals.AllSteps()},
		{primary: api.StepCompleted, kept: pl.Goals.Steps, rollbackFallback: true},
	} {
		t.Run(string(tt.primary), func(t *testing.T) {
			fl.Executions["primary"] = api.ExecutionState{Status: tt.primary}
			assert.Equal(t, pl.Goals.Steps, policy.StartGoals(fl))
			assert.Equal(t, tt.kept, policy.KeptGoals(fl))
			rollsBack := policy.UnusedFilter(fl, nil, planned)
			assert.Equal(t, tt.rollbackFallback, rollsBack("source"))
			assert.Equal(t, tt.rollbackFallback, rollsBack("fallback"))
			assert.False(t, rollsBack("primary"))
			assert.False(t, policy.FlowComplete(fl))
		})
	}

	fl.Executions["primary"] = api.ExecutionState{
		Status: api.StepSkipped,
		Error:  policy.RequiredMatchSkipReason,
	}
	assert.Equal(t, pl.Goals.Else.Steps, policy.StartGoals(fl))
	assert.False(t, policy.FlowImpossible(fl, func(sid api.StepID) bool {
		return sid == "fallback"
	}))
	assert.True(t, policy.FlowImpossible(fl, func(api.StepID) bool { return false }))
	fl.Executions["source"] = api.ExecutionState{Status: api.StepCompleted}
	fl.Executions["fallback"] = api.ExecutionState{Status: api.StepSkipped}
	assert.True(t, policy.FlowComplete(fl))

	fl.Executions["fallback"] = api.ExecutionState{Status: api.StepFailed}
	assert.Empty(t, policy.StartGoals(fl))
	assert.Equal(t, pl.Goals.AllSteps(), policy.KeptGoals(fl))
	assert.False(t, policy.FlowComplete(fl))
	fl.Status = api.FlowFailed
	rollsBack := policy.UnusedFilter(fl, nil, planned)
	assert.True(t, rollsBack("source"))
	assert.True(t, rollsBack("primary"))
}

func TestRollbackUnused(t *testing.T) {
	fl := &api.FlowState{Plan: &api.ExecutionPlan{
		Goals: api.Goals{Steps: []api.StepID{"goal"}},
		Steps: api.Steps{"goal": {}, "used": {}, "unused": {}, "behind": {}},
	}}
	rollsBack := policy.UnusedFilter(fl, nil, func(sid api.StepID) ([]api.StepID, bool) {
		return map[api.StepID][]api.StepID{
			"goal":   {"used"},
			"unused": {"behind"},
		}[sid], true
	})
	assert.False(t, rollsBack("goal"))
	assert.False(t, rollsBack("used"))
	assert.True(t, rollsBack("unused"))
	assert.True(t, rollsBack("behind"))
}

func TestSatisfiedGoal(t *testing.T) {
	fl := &api.FlowState{Plan: &api.ExecutionPlan{
		Goals:    api.Goals{Steps: []api.StepID{"goal"}},
		Excluded: api.ExcludedSteps{Satisfied: map[api.StepID][]api.Name{"goal": {"x"}}},
	}}
	assert.True(t, policy.FlowComplete(fl))
}
