package policy

import (
	"bytes"
	"encoding/json"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// ValidChildPlan checks a supplied child against its parent Step. Only a closed gate permits
// omitting a child that has goals
func ValidChildPlan(goals *api.Goals, child *api.ExecutionPlan, gate MatchStatus) bool {
	if child == nil {
		return goals == nil || MatchAllowsStepSkip(gate)
	}
	return goals != nil && goals.Equal(&child.Goals)
}

// CheckFlowRetry accepts a repeated goal-based start with the original goals and init, regardless
// of changes to the catalog or Feed snapshots
func CheckFlowRetry(pl *api.ExecutionPlan, req api.ExecutionPlanRequest) error {
	if !pl.Goals.Equal(&req.Goals) {
		return api.ErrFlowExists
	}
	existing, err := json.Marshal(pl.Init)
	if err != nil {
		return api.ErrFlowExists
	}
	proposed, err := json.Marshal(req.Init)
	if err != nil || !bytes.Equal(existing, proposed) {
		return api.ErrFlowExists
	}
	return nil
}

// PlanRetryArgs pairs a running or completed Flow's plan with a repeated start
type PlanRetryArgs struct {
	Existing *api.ExecutionPlan
	Proposed *api.ExecutionPlan
}

// CheckPlanRetry accepts a repeated explicit start only for the same execution plan
func CheckPlanRetry(args PlanRetryArgs) error {
	if args.Existing.Equal(args.Proposed) {
		return nil
	}
	return api.ErrFlowExists
}
