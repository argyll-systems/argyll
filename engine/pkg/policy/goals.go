package policy

import (
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

// FlowComplete requires a successful Goal set and a terminal outcome for every planned Step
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

// FlowImpossible reports whether every Goal set has failed or contains an unreachable Goal
func FlowImpossible(fl *api.FlowState, canComplete func(api.StepID) bool) bool {
	for g := &fl.Plan.Goals; g != nil; g = g.Else {
		if goalSetFailed(g.Steps, fl) {
			continue
		}
		impossible := slices.ContainsFunc(g.Steps, func(sid api.StepID) bool {
			return !StepComplete(fl.Executions[sid].Status) && !canComplete(sid)
		})
		if !impossible {
			return false
		}
	}
	return true
}

// FailedGoal returns the first Goal to fail in the last Goal set to fail
func FailedGoal(fl *api.FlowState) (api.StepID, bool) {
	var res api.StepID
	for g := &fl.Plan.Goals; g != nil; g = g.Else {
		var first api.StepID
		for _, sid := range g.Steps {
			ex := fl.Executions[sid]
			if StepFailed(ex.Status) &&
				(first == "" || ex.Completion.Within(fl.Executions[first].Completion.Seq)) {
				first = sid
			}
		}
		seq := fl.Executions[first].Completion.Seq
		if first != "" && (res == "" || fl.Executions[res].Completion.Within(seq)) {
			res = first
		}
	}
	return res, res != ""
}

// StartGoals returns the first Goal set that has not failed
func StartGoals(fl *api.FlowState) []api.StepID {
	if active := activeGoals(fl); active != nil {
		return active.Steps
	}
	return nil
}

// KeptGoals retains the active Goals and their fallbacks until the active set succeeds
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

// UnusedFilter follows the providers used by each consumer and protects parent exports
func UnusedFilter(
	fl *api.FlowState, parent *api.Step, used func(api.StepID) ([]api.StepID, bool),
) func(api.StepID) bool {
	if fl.Status == api.FlowFailed {
		return func(api.StepID) bool { return true }
	}
	roots := slices.Clone(KeptGoals(fl))
	if parent != nil {
		roots = appendExports(roots, fl, parent)
	}

	var scope util.Set[api.StepID]
	for sid, ex := range fl.Executions {
		if ex.Status != api.StepSkipped {
			continue
		}
		if scope == nil {
			scope = GoalScope(fl.Plan, roots)
		}
		if scope.Contains(sid) {
			roots = append(roots, sid)
		}
	}
	kept := reachableSteps(fl.Plan, roots, used)
	return func(sid api.StepID) bool { return !kept.Contains(sid) }
}

// GoalScope returns the Goals and every planned Step that can feed them
func GoalScope(pl *api.ExecutionPlan, goals []api.StepID) util.Set[api.StepID] {
	return reachableSteps(pl, slices.Clone(goals), nil)
}

// ProviderScope returns the transitive providers of the given Steps
func ProviderScope(pl *api.ExecutionPlan, steps util.Set[api.StepID]) util.Set[api.StepID] {
	var todo []api.StepID
	for sid := range steps {
		todo = appendPlanned(todo, pl, sid)
	}
	return reachableSteps(pl, todo, nil)
}

func appendExports(roots []api.StepID, child *api.FlowState, parent *api.Step) []api.StepID {
	add := func(name api.Name) {
		if v, ok := child.FirstAttribute(name); ok && v.Step != "" {
			roots = append(roots, v.Step)
		}
	}
	for _, name := range parent.GetOutputArgs() {
		if m := parent.Attributes[name].Mapping(); m != nil && m.Selector != nil {
			for key := range child.Attributes {
				add(key)
			}
			return roots
		}
		mapped, _ := parent.MappedName(name)
		add(mapped)
	}
	return roots
}

func reachableSteps(
	pl *api.ExecutionPlan, todo []api.StepID, used func(api.StepID) ([]api.StepID, bool),
) util.Set[api.StepID] {
	res := util.Set[api.StepID]{}
	for len(todo) > 0 {
		sid := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if _, ok := pl.Steps[sid]; !ok || res.Contains(sid) {
			continue
		}
		res.Add(sid)
		if used == nil {
			todo = appendPlanned(todo, pl, sid)
			continue
		}
		if providers, ok := used(sid); ok {
			todo = append(todo, providers...)
			continue
		}
		todo = appendPlanned(todo, pl, sid)
	}
	return res
}

func appendPlanned(todo []api.StepID, pl *api.ExecutionPlan, sid api.StepID) []api.StepID {
	for name, attr := range pl.Steps[sid].Attributes {
		if attr.IsConsumer() {
			todo = append(todo, pl.ProvidersOf(name)...)
		}
	}
	return todo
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
