package policy

import "github.com/argyll-systems/argyll/engine/pkg/api"

// FlowTerminal reports whether a Flow has reached an outcome state. Terminal Flows should not start
// more Steps or work, though active work may still need to finish before deactivation
func FlowTerminal(status api.FlowStatus) bool {
	return FlowTransitions.IsTerminal(status)
}

// StepTerminal reports whether a Step can no longer change state
func StepTerminal(status api.StepStatus) bool {
	return StepTransitions.IsTerminal(status)
}

// StepComplete reports whether a Step counts as done for Flow completion Skipped Steps are complete
// because the engine intentionally determined their outputs are not needed
func StepComplete(status api.StepStatus) bool {
	return status == api.StepCompleted || status == api.StepSkipped
}

// StepSucceeded reports whether a Step completed with outputs available for downstream consumers
func StepSucceeded(status api.StepStatus) bool {
	return status == api.StepCompleted
}

// StepPending reports whether a Step is waiting to be started or skipped
func StepPending(status api.StepStatus) bool {
	return status == api.StepPending
}

// StepActive reports whether a Step has started and owns Work Items
func StepActive(status api.StepStatus) bool {
	return status == api.StepActive
}

// StepFailed reports whether a Step reached a failed terminal state
func StepFailed(status api.StepStatus) bool {
	return status == api.StepFailed
}

// MetricsAwaitChildren reports whether a Step's Feed Metrics must wait for final child usage
func MetricsAwaitChildren(kind api.StepType, status api.StepStatus) bool {
	if kind != api.StepTypeFlow {
		return false
	}
	return StepSucceeded(status) || StepFailed(status)
}

// WorkCanTransition reports whether a Work Item status change is valid
func WorkCanTransition(args TransitionArgs[api.WorkStatus]) bool {
	return WorkTransitions.CanTransition(args)
}

// WorkActive reports whether a Work Item is currently executing
func WorkActive(status api.WorkStatus) bool {
	return status == api.WorkActive
}

// WorkBlocksFlowDeactivation reports whether a Work Item still prevents a terminal Flow from being
// deactivated. Pending work can still be claimed or cancelled, active work may still report back,
// and compensating work must finish before the Flow is considered fully settled
func WorkBlocksFlowDeactivation(status api.WorkStatus) bool {
	return status == api.WorkPending ||
		status == api.WorkActive ||
		status == api.WorkCompPending ||
		status == api.WorkCompensating
}

// WorkSucceeded reports whether a Work Item produced successful outputs
func WorkSucceeded(status api.WorkStatus) bool {
	return status == api.WorkSucceeded
}

// WorkPending reports whether a Work Item is waiting to be dispatched
func WorkPending(status api.WorkStatus) bool {
	return status == api.WorkPending
}

// WorkNotCompleted reports whether a Work Item asked to be retried rather than finalized
func WorkNotCompleted(status api.WorkStatus) bool {
	return status == api.WorkNotCompleted
}

// WorkClaimableForRetry reports whether retry task handling may try to start the Work Item
func WorkClaimableForRetry(status api.WorkStatus) bool {
	return status == api.WorkPending || status == api.WorkNotCompleted
}

// WorkCompActive reports whether a Work Item is in the compensation phase
func WorkCompActive(status api.WorkStatus) bool {
	return status == api.WorkCompensating
}

// WorkCompPending reports whether compensation awaits dispatch
func WorkCompPending(status api.WorkStatus) bool {
	return status == api.WorkCompPending
}

// WorkCompUnsettled reports whether compensation can still take an outcome
func WorkCompUnsettled(status api.WorkStatus) bool {
	return WorkCompPending(status) || WorkCompActive(status)
}

// WorkAcceptsCompCallback includes settled compensation attempts so duplicate callbacks succeed
func WorkAcceptsCompCallback(status api.WorkStatus) bool {
	return WorkCompUnsettled(status) || workCompSettled(status)
}

// WorkAcceptsResult reports whether a Work Item can still take an outcome
func WorkAcceptsResult(status api.WorkStatus) bool {
	return status == api.WorkPending ||
		status == api.WorkActive ||
		status == api.WorkNotCompleted
}

// WorkRollbackSettled reports whether a rollback can no longer be requested
func WorkRollbackSettled(status api.WorkStatus) bool {
	return status == api.WorkFailed || workCompSettled(status)
}

// WorkEffectStands reports whether a Work Item's effect remains in place, which includes work whose
// compensation failed
func WorkEffectStands(status api.WorkStatus) bool {
	return WorkSucceeded(status) || status == api.WorkCompFailed
}

func workCompSettled(status api.WorkStatus) bool {
	return status == api.WorkCompensated || status == api.WorkCompFailed
}
