package policy_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

const deadlineFallback = 30 * time.Second

func TestCanDispatchLocally(t *testing.T) {
	for _, tt := range []struct {
		name   string
		kind   api.StepType
		health api.HealthStatus
		local  bool
	}{
		{name: "preview", kind: api.StepTypeFlow, health: api.HealthUnhealthy, local: true},
		{name: "script", kind: api.StepTypeScript, health: api.HealthUnhealthy, local: true},
		{name: "unknown", kind: api.StepTypeService, health: api.HealthUnknown, local: true},
		{name: "unhealthy", kind: api.StepTypeService, health: api.HealthUnhealthy},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.local, policy.CanDispatchLocally(tt.kind, tt.health))
		})
	}
}

func TestPredicateRejectedAll(t *testing.T) {
	items := []api.Args{{}}
	for _, tt := range []struct {
		name       string
		candidates []api.Args
		accepted   map[api.Token]api.Args
		rejected   bool
	}{
		{name: "empty expansion"},
		{name: "all rejected", candidates: items, rejected: true},
		{name: "accepted", candidates: items, accepted: map[api.Token]api.Args{"ok": {}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.rejected, policy.PredicateRejectedAll(tt.candidates, tt.accepted))
		})
	}
}

func TestStepParallelism(t *testing.T) {
	assert.Equal(t, 1, policy.StepParallelism(&api.Step{}))
	assert.Equal(t, 1, policy.StepParallelism(&api.Step{
		WorkConfig: &api.WorkConfig{Parallelism: 0},
	}))
	assert.Equal(t, 3, policy.StepParallelism(&api.Step{
		WorkConfig: &api.WorkConfig{Parallelism: 3},
	}))
}

func TestCountActiveWorkItems(t *testing.T) {
	items := api.WorkItems{
		"a": {Status: api.WorkActive},
		"b": {Status: api.WorkPending},
		"c": {Status: api.WorkActive},
	}
	assert.Equal(t, 2, policy.CountActiveWorkItems(items))
}

func TestStepWorkCompletion(t *testing.T) {
	pending := policy.StepWorkCompletion(api.WorkItems{
		"a": {Status: api.WorkSucceeded},
		"b": {Status: api.WorkPending},
	})
	assert.False(t, pending.Done)
	assert.False(t, pending.Failed)

	failed := policy.StepWorkCompletion(api.WorkItems{
		"a": {Status: api.WorkSucceeded},
		"b": {
			Status: api.WorkFailed,
			Error:  "bad",
		},
	})
	assert.True(t, failed.Done)
	assert.True(t, failed.Failed)
	assert.Equal(t, "bad", failed.FailureError)

	// Fail-fast: a single failure marks Done immediately, even with active or pending siblings
	failFast := policy.StepWorkCompletion(api.WorkItems{
		"a": {Status: api.WorkActive},
		"b": {
			Status: api.WorkFailed,
			Error:  "boom",
		},
		"c": {Status: api.WorkPending},
	})
	assert.True(t, failFast.Done)
	assert.True(t, failFast.Failed)
	assert.Equal(t, "boom", failFast.FailureError)

	succeeded := policy.StepWorkCompletion(api.WorkItems{
		"a": {Status: api.WorkSucceeded},
	})
	assert.True(t, succeeded.Done)
	assert.False(t, succeeded.Failed)
}

func TestWorkDiscarded(t *testing.T) {
	for _, tt := range []struct {
		name     string
		flow     api.FlowStatus
		step     api.StepStatus
		handling api.Handling
		want     bool
	}{
		{name: "active", flow: api.FlowActive, step: api.StepActive},
		{name: "step failed", flow: api.FlowActive, step: api.StepFailed, want: true},
		{name: "flow failed", flow: api.FlowFailed, step: api.StepActive, want: true},
		{name: "memoized", flow: api.FlowFailed, handling: api.HandlingMemoized},
		{name: "compensated", step: api.StepFailed, handling: api.HandlingCompensated},
	} {
		t.Run(tt.name, func(t *testing.T) {
			st := &api.Step{Handling: tt.handling}
			assert.Equal(t, tt.want, policy.DiscardCallback(st, tt.flow, tt.step))
		})
	}
}

func TestWorkDeadline(t *testing.T) {
	started := time.Unix(1000, 0)
	st := &api.Step{
		ID:   "http-step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Timeout: 5000},
		},
	}

	at, ok := policy.WorkDeadline(st, &api.WorkState{
		Status:    api.WorkActive,
		StartedAt: started,
	}, deadlineFallback)
	assert.True(t, ok)
	assert.Equal(t, started.Add(5*time.Second), at)

	async := &api.Step{
		ID:   "async-step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Timeout: 5000,
				Mode:    api.ActionModeAsync,
			},
		},
	}
	at, ok = policy.WorkDeadline(async, &api.WorkState{
		Status:    api.WorkActive,
		StartedAt: started,
	}, deadlineFallback)
	assert.True(t, ok)
	assert.Equal(t, started.Add(5*time.Second), at)

	bare := &api.Step{
		ID:   "bare-step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{Invoke: api.HTTPAction{}},
	}
	at, ok = policy.WorkDeadline(bare, &api.WorkState{
		Status:    api.WorkActive,
		StartedAt: started,
	}, deadlineFallback)
	assert.True(t, ok)
	assert.Equal(t, started.Add(deadlineFallback), at)

	agent := &api.Step{
		ID:    "agent-step",
		Type:  api.StepTypeAgent,
		Agent: &api.AgentConfig{Timeout: 7000},
	}
	at, ok = policy.WorkDeadline(agent, &api.WorkState{
		Status:    api.WorkActive,
		StartedAt: started,
	}, deadlineFallback)
	assert.True(t, ok)
	assert.Equal(t, started.Add(7*time.Second), at)

	// A script has no timeout of its own, so the fallback bounds a lost invocation
	script := &api.Step{
		ID:   "script-step",
		Type: api.StepTypeScript,
	}
	at, ok = policy.WorkDeadline(script, &api.WorkState{
		Status:    api.WorkActive,
		StartedAt: started,
	}, deadlineFallback)
	assert.True(t, ok)
	assert.Equal(t, started.Add(deadlineFallback), at)
}

func TestCompensationDeadline(t *testing.T) {
	started := time.Unix(1000, 0)
	st := &api.Step{
		ID:   "comp-step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke:     api.HTTPAction{Timeout: 5000},
			Compensate: &api.HTTPAction{Timeout: 9000},
		},
	}

	at, ok := policy.WorkDeadline(st, &api.WorkState{
		Status:    api.WorkCompensating,
		StartedAt: started,
	}, deadlineFallback)
	assert.True(t, ok)
	assert.Equal(t, started.Add(9*time.Second), at)

	// Compensation without its own timeout inherits the invoke timeout
	inherited := &api.Step{
		ID:   "comp-inherit-step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke:     api.HTTPAction{Timeout: 5000},
			Compensate: &api.HTTPAction{},
		},
	}
	at, ok = policy.WorkDeadline(inherited, &api.WorkState{
		Status:    api.WorkCompensating,
		StartedAt: started,
	}, deadlineFallback)
	assert.True(t, ok)
	assert.Equal(t, started.Add(5*time.Second), at)
}

func TestNoWorkDeadline(t *testing.T) {
	started := time.Unix(1000, 0)
	active := &api.WorkState{
		Status:    api.WorkActive,
		StartedAt: started,
	}
	_, childDeadline := policy.WorkDeadline(
		&api.Step{Type: api.StepTypeFlow}, active, deadlineFallback,
	)
	assert.False(t, childDeadline)
	http := &api.Step{
		ID:   "http-step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{Invoke: api.HTTPAction{Timeout: 5000}},
	}

	script := &api.Step{
		ID:   "script-step",
		Type: api.StepTypeScript,
	}
	_, ok := policy.WorkDeadline(script, active, 0)
	assert.False(t, ok)

	_, ok = policy.WorkDeadline(nil, active, deadlineFallback)
	assert.False(t, ok)

	_, ok = policy.WorkDeadline(http, &api.WorkState{
		Status:    api.WorkPending,
		StartedAt: started,
	}, deadlineFallback)
	assert.False(t, ok)

	_, ok = policy.WorkDeadline(http, &api.WorkState{
		Status:    api.WorkSucceeded,
		StartedAt: started,
	}, deadlineFallback)
	assert.False(t, ok)

	_, ok = policy.WorkDeadline(http, &api.WorkState{
		Status: api.WorkActive,
	}, deadlineFallback)
	assert.False(t, ok)
}

func TestWorkReadyToDispatch(t *testing.T) {
	now := time.Unix(1000, 0)
	st := &api.Step{ID: "step"}

	assert.True(t, policy.WorkReadyToDispatch(st, &api.ExecutionState{
		WorkItems: api.WorkItems{"a": {Status: api.WorkPending}},
	}, now))

	assert.False(t, policy.WorkReadyToDispatch(st, &api.ExecutionState{
		WorkItems: api.WorkItems{
			"a": {Status: api.WorkActive},
			"b": {Status: api.WorkPending},
		},
	}, now))

	assert.False(t, policy.WorkReadyToDispatch(st, &api.ExecutionState{
		WorkItems: api.WorkItems{
			"a": {
				Status:      api.WorkPending,
				NextRetryAt: now.Add(time.Minute),
			},
		},
	}, now))
	assert.True(t, policy.WorkReadyToDispatch(st, &api.ExecutionState{
		WorkItems: api.WorkItems{
			"a": {
				Status:      api.WorkPending,
				NextRetryAt: now.Add(-time.Minute),
			},
		},
	}, now))

	assert.False(t, policy.WorkReadyToDispatch(st, &api.ExecutionState{
		WorkItems: api.WorkItems{"a": {Status: api.WorkSucceeded}},
	}, now))
}
