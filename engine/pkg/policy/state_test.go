package policy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

func TestMetricsAwaitChildren(t *testing.T) {
	for _, tt := range []struct {
		name   string
		kind   api.StepType
		status api.StepStatus
		wait   bool
	}{
		{name: "completed", kind: api.StepTypeFlow, status: api.StepCompleted, wait: true},
		{name: "failed", kind: api.StepTypeFlow, status: api.StepFailed, wait: true},
		{name: "skipped", kind: api.StepTypeFlow, status: api.StepSkipped},
		{name: "service", kind: api.StepTypeService, status: api.StepCompleted},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.wait, policy.MetricsAwaitChildren(tt.kind, tt.status))
		})
	}
}

func TestStepStatusPolicy(t *testing.T) {
	assert.True(t, policy.StepPending(api.StepPending))
	assert.True(t, policy.StepActive(api.StepActive))
	assert.True(t, policy.StepFailed(api.StepFailed))

	assert.True(t, policy.StepComplete(api.StepCompleted))
	assert.True(t, policy.StepComplete(api.StepSkipped))
	assert.False(t, policy.StepComplete(api.StepFailed))

	assert.True(t, policy.StepSucceeded(api.StepCompleted))
	assert.False(t, policy.StepSucceeded(api.StepSkipped))
	assert.True(t, policy.StepTerminal(api.StepCompleted))
	assert.True(t, policy.StepTerminal(api.StepFailed))
}

func TestWorkAcceptsCompCallback(t *testing.T) {
	for status, accepted := range map[api.WorkStatus]bool{
		api.WorkCompPending:  true,
		api.WorkCompensating: true,
		api.WorkCompensated:  true,
		api.WorkCompFailed:   true,
		api.WorkSucceeded:    false,
		api.WorkFailed:       false,
	} {
		t.Run(string(status), func(t *testing.T) {
			assert.Equal(t, accepted, policy.WorkAcceptsCompCallback(status))
		})
	}
}

func TestWorkStatusPolicy(t *testing.T) {
	assert.True(t, policy.WorkActive(api.WorkActive))
	assert.False(t, policy.WorkActive(api.WorkPending))

	assert.True(t, policy.WorkBlocksFlowDeactivation(api.WorkPending))
	assert.True(t, policy.WorkBlocksFlowDeactivation(api.WorkActive))
	assert.True(t, policy.WorkBlocksFlowDeactivation(api.WorkCompPending))
	assert.True(t, policy.WorkBlocksFlowDeactivation(api.WorkCompensating))
	assert.False(t, policy.WorkBlocksFlowDeactivation(api.WorkSucceeded))
	assert.False(t, policy.WorkBlocksFlowDeactivation(api.WorkCompensated))
	assert.False(t, policy.WorkBlocksFlowDeactivation(api.WorkCompFailed))

	assert.True(t, policy.WorkSucceeded(api.WorkSucceeded))
	assert.False(t, policy.WorkSucceeded(api.WorkFailed))

	assert.True(t, policy.WorkPending(api.WorkPending))
	assert.False(t, policy.WorkPending(api.WorkActive))

	assert.True(t, policy.WorkNotCompleted(api.WorkNotCompleted))
	assert.False(t, policy.WorkNotCompleted(api.WorkSucceeded))

	assert.True(t, policy.WorkClaimableForRetry(api.WorkPending))
	assert.True(t, policy.WorkClaimableForRetry(api.WorkNotCompleted))
	assert.False(t, policy.WorkClaimableForRetry(api.WorkFailed))
	assert.False(t, policy.WorkClaimableForRetry(api.WorkActive))

	assert.True(t, policy.WorkCompPending(api.WorkCompPending))
	assert.False(t, policy.WorkCompPending(api.WorkCompensating))
	assert.True(t, policy.WorkCompActive(api.WorkCompensating))
	assert.False(t, policy.WorkCompActive(api.WorkCompPending))
	assert.True(t, policy.WorkCompUnsettled(api.WorkCompPending))
	assert.True(t, policy.WorkCompUnsettled(api.WorkCompensating))
	assert.False(t, policy.WorkCompUnsettled(api.WorkCompensated))

	assert.True(t, policy.WorkEffectStands(api.WorkSucceeded))
	assert.True(t, policy.WorkEffectStands(api.WorkCompFailed))
	assert.False(t, policy.WorkEffectStands(api.WorkCompensated))
	assert.False(t, policy.WorkEffectStands(api.WorkFailed))
}

func TestTransitionPolicy(t *testing.T) {
	assert.True(t, policy.FlowTerminal(api.FlowCompleted))
	assert.False(t, policy.FlowTerminal(api.FlowActive))

	for _, args := range []policy.TransitionArgs[api.WorkStatus]{
		{From: api.WorkPending, To: api.WorkActive},
		{From: api.WorkCompensating, To: api.WorkCompPending},
		{From: api.WorkCompPending, To: api.WorkCompensating},
	} {
		assert.True(t, policy.WorkCanTransition(args))
	}

	for _, args := range []policy.TransitionArgs[api.WorkStatus]{
		{From: api.WorkActive, To: api.WorkActive},
		{From: api.WorkCompensating, To: api.WorkCompensating},
		{From: api.WorkSucceeded, To: api.WorkActive},
	} {
		assert.False(t, policy.WorkCanTransition(args))
	}
}

func TestTransitionsRejectSameState(t *testing.T) {
	for status := range policy.FlowTransitions {
		assert.False(t, policy.FlowTransitions.CanTransition(
			policy.TransitionArgs[api.FlowStatus]{
				From: status,
				To:   status,
			},
		))
	}
	for status := range policy.StepTransitions {
		assert.False(t, policy.StepTransitions.CanTransition(
			policy.TransitionArgs[api.StepStatus]{
				From: status,
				To:   status,
			},
		))
	}
	for status := range policy.WorkTransitions {
		assert.False(t, policy.WorkTransitions.CanTransition(
			policy.TransitionArgs[api.WorkStatus]{
				From: status,
				To:   status,
			},
		))
	}
}
