package policy

import (
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

// FlowComplete requires a successful goal set and a terminal outcome for every planned Step
func FlowComplete(fl *api.FlowState) bool {
	active := activeGoals(fl)
	if active == nil || !goalsComplete(active.Steps, fl) {
		return false
	}
	for sid := range fl.Plan.Steps {
		if !StepTerminal(fl.Executions[sid].Status) {
			return false
		}
	}
	return true
}

// FlowImpossible reports whether every goal set has failed or contains an unreachable goal
func FlowImpossible(fl *api.FlowState, canComplete func(api.StepID) bool) bool {
	for g := &fl.Plan.Goals; g != nil; g = g.Else {
		if goalSetFailed(g.Steps, fl) {
			continue
		}
		impossible := slices.ContainsFunc(g.Steps, func(sid api.StepID) bool {
			ex := fl.Executions[sid]
			return !StepPrunedByRequiredMatch(ex.Status, ex.Error) && !canComplete(sid)
		})
		if !impossible {
			return false
		}
	}
	return true
}

// StartGoals returns the first goal set that has not failed
func StartGoals(fl *api.FlowState) []api.StepID {
	if active := activeGoals(fl); active != nil {
		return active.Steps
	}
	return nil
}

// KeptGoals retains the active goals and their fallbacks until the active set succeeds
func KeptGoals(fl *api.FlowState) []api.StepID {
	active := activeGoals(fl)
	if active == nil {
		return fl.Plan.Goals.AllSteps()
	}
	if goalsComplete(active.Steps, fl) {
		return active.Steps
	}
	return active.AllSteps()
}

// RollbackFilter selects Steps outside the retained goals' dependencies, or every Step if the Flow
// failed. The filter applies only to this Flow snapshot
func RollbackFilter(fl *api.FlowState) func(api.StepID) bool {
	if fl.Status == api.FlowFailed {
		return func(api.StepID) bool { return true }
	}
	kept := GoalScope(fl.Plan, KeptGoals(fl))
	return func(sid api.StepID) bool { return !kept.Contains(sid) }
}

// GoalScope returns the goals and every planned Step that can feed them
func GoalScope(pl *api.ExecutionPlan, goals []api.StepID) util.Set[api.StepID] {
	res := util.Set[api.StepID]{}
	todo := slices.Clone(goals)
	for len(todo) > 0 {
		sid := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		st, ok := pl.Steps[sid]
		if !ok || res.Contains(sid) {
			continue
		}
		res.Add(sid)
		for name, attr := range st.Attributes {
			if deps, ok := pl.Attributes[name]; ok && attr.IsConsumer() {
				todo = append(todo, deps.Providers...)
			}
		}
	}
	return res
}

func activeGoals(fl *api.FlowState) *api.Goals {
	for g := &fl.Plan.Goals; g != nil; g = g.Else {
		if !goalSetFailed(g.Steps, fl) {
			return g
		}
	}
	return nil
}

func goalSetFailed(goals []api.StepID, fl *api.FlowState) bool {
	viable := false
	for _, sid := range goals {
		ex := fl.Executions[sid]
		if StepFailed(ex.Status) {
			return true
		}
		if !StepPrunedByRequiredMatch(ex.Status, ex.Error) {
			viable = true
		}
	}
	return !viable
}

func goalsComplete(goals []api.StepID, fl *api.FlowState) bool {
	for _, sid := range goals {
		if _, ok := fl.Plan.Excluded.Satisfied[sid]; ok {
			continue
		}
		if !StepComplete(fl.Executions[sid].Status) {
			return false
		}
	}
	return true
}
