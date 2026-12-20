package policy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

func TestValidChildPlan(t *testing.T) {
	goals := api.Goals{Steps: []api.StepID{"child"}}
	child := &api.ExecutionPlan{Goals: goals}
	for _, tc := range []struct {
		name  string
		goals *api.Goals
		child *api.ExecutionPlan
		gate  policy.MatchStatus
		want  bool
	}{
		{name: "no goals", gate: policy.MatchNotGated, want: true},
		{name: "matching", goals: &goals, child: child, gate: policy.MatchUnknown, want: true},
		{name: "closed", goals: &goals, gate: policy.MatchUnmatched, want: true},
		{name: "missing", goals: &goals, gate: policy.MatchUnknown},
		{name: "unexpected", child: child, gate: policy.MatchUnmatched},
		{name: "different", goals: &api.Goals{}, child: child, gate: policy.MatchUnmatched},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, policy.ValidChildPlan(tc.goals, tc.child, tc.gate))
		})
	}
}

func TestCheckFlowRetry(t *testing.T) {
	pl := &api.ExecutionPlan{
		Goals:      api.Goals{Steps: []api.StepID{"goal"}},
		Init:       api.InitArgs{"key": {1}},
		FeedValues: api.FeedValues{"feed": "old"},
	}
	empty := api.InitArgs{"key": {}}
	other := api.Goals{Steps: []api.StepID{"other"}}
	for _, tc := range []struct {
		name  string
		goals api.Goals
		init  api.InitArgs
		want  error
	}{
		{name: "equivalent JSON", goals: pl.Goals, init: api.InitArgs{"key": {float64(1)}}},
		{name: "changed init", goals: pl.Goals, init: empty, want: api.ErrFlowExists},
		{name: "changed goals", goals: other, init: pl.Init, want: api.ErrFlowExists},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := api.ExecutionPlanRequest{
				Goals: tc.goals,
				Init:  tc.init,
			}
			assert.ErrorIs(t, policy.CheckFlowRetry(pl, req), tc.want)
		})
	}
}

func TestCheckPlanRetry(t *testing.T) {
	pl := &api.ExecutionPlan{FeedValues: api.FeedValues{"feed": "old"}}
	for _, tc := range []struct {
		name  string
		value string
		want  error
	}{
		{name: "same snapshot", value: "old"},
		{name: "changed snapshot", value: "new", want: api.ErrFlowExists},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := policy.CheckPlanRetry(policy.PlanRetryArgs{
				Existing: pl,
				Proposed: &api.ExecutionPlan{FeedValues: api.FeedValues{"feed": tc.value}},
			})
			assert.ErrorIs(t, err, tc.want)
		})
	}
}
