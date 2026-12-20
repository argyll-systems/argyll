package policy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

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
			rollsBack := policy.RollbackFilter(fl)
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
	rollsBack := policy.RollbackFilter(fl)
	assert.True(t, rollsBack("source"))
	assert.True(t, rollsBack("primary"))
}

func TestSatisfiedGoal(t *testing.T) {
	fl := &api.FlowState{Plan: &api.ExecutionPlan{
		Goals:    api.Goals{Steps: []api.StepID{"goal"}},
		Excluded: api.ExcludedSteps{Satisfied: map[api.StepID][]api.Name{"goal": {"x"}}},
	}}
	assert.True(t, policy.FlowComplete(fl))
}
