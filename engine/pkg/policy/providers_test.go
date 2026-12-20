package policy_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

func TestProvidersAt(t *testing.T) {
	fl := &api.FlowState{
		Plan: &api.ExecutionPlan{Attributes: api.AttributeGraph{
			"x": {Providers: []api.StepID{"a", "b"}},
		}},
		Executions: api.Executions{
			"a": {Status: api.StepCompleted, Completion: api.Completion{Seq: 1}},
			"b": {Status: api.StepCompleted, Completion: api.Completion{Seq: 2}},
		},
		Attributes: api.AttributeValues{"x": {{Step: "a"}}},
	}
	early, last := policy.ProvidersAt(fl, "x", 1)
	assert.Equal(t, fl.Executions["a"].Completion, last)
	assert.False(t, early.Terminal)
	assert.False(t, early.AllSucceeded)
	assert.True(t, early.AllCollectable)

	both := api.AttributeValues{"x": {{Step: "a"}, {Step: "b"}}}
	for _, tt := range []struct {
		name    string
		status  api.StepStatus
		values  api.AttributeValues
		success bool
	}{
		{name: "missing output", status: api.StepCompleted, values: fl.Attributes},
		{name: "both supplied", status: api.StepCompleted, values: both, success: true},
		{name: "failed provider", status: api.StepFailed, values: both},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fl.Attributes = tt.values
			fl.Executions["b"] = api.ExecutionState{
				Status:     tt.status,
				Completion: api.Completion{Seq: 2},
			}
			current, last := policy.Providers(fl, "x")
			assert.Equal(t, fl.Executions["b"].Completion, last)
			assert.True(t, current.Terminal)
			assert.Equal(t, tt.success, current.AllCollectable)
			assert.Equal(t, tt.success, current.AllSucceeded)
		})
	}
}

func TestMissingProviders(t *testing.T) {
	fl := &api.FlowState{
		CreatedAt: time.Unix(1, 0),
		Plan:      &api.ExecutionPlan{},
	}
	missing, last := policy.Providers(fl, "missing")
	assert.Equal(t, fl.CreatedAt, last.At)
	assert.True(t, missing.Terminal)
	assert.True(t, missing.AllSucceeded)
	assert.False(t, missing.AllCollectable)
}

func TestHasInputProvider(t *testing.T) {
	pl := &api.ExecutionPlan{Attributes: api.AttributeGraph{
		"x": {},
		"y": {Providers: []api.StepID{"source"}},
	}}
	pending := api.ExecutionState{Status: api.StepPending}
	complete := api.ExecutionState{Status: api.StepCompleted}
	retained := api.ExecutionState{
		Status:  api.StepCompleted,
		Outputs: api.Args{"y": nil},
	}
	for _, tt := range []struct {
		name   string
		input  api.Name
		init   []api.Name
		source api.ExecutionState
		want   bool
	}{
		{name: "missing", input: "missing"},
		{name: "external", input: "x", want: true},
		{name: "init", input: "x", init: []api.Name{"x"}},
		{name: "pending", input: "y", source: pending, want: true},
		{name: "no output", input: "y", source: complete},
		{name: "retained nil", input: "y", source: retained, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fl := &api.FlowState{
				Plan:       pl,
				Init:       tt.init,
				Executions: api.Executions{"source": tt.source},
			}
			canComplete := func(api.StepID) bool { return true }
			assert.Equal(t, tt.want, policy.HasInputProvider(fl, tt.input, canComplete))
		})
	}
}
