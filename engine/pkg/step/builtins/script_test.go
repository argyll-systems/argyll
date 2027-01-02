package builtins_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

func TestScriptValidationNil(t *testing.T) {
	reg := newRegistry(&testClient{})
	err := reg.Validate(&api.Step{Type: api.StepTypeScript})
	assert.ErrorIs(t, err, api.ErrScriptRequired)
}

func TestScriptValidationArgEx(t *testing.T) {
	reg := newRegistry(&testClient{})
	err := reg.Validate(&api.Step{
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangArgyll,
			Source:   "{result: 42}",
		},
		Attributes: api.AttributeSpecs{
			"result": {Role: api.RoleOutput},
		},
	})
	assert.NoError(t, err)
}

func TestScriptValidationLua(t *testing.T) {
	reg := newRegistry(&testClient{})
	err := reg.Validate(&api.Step{
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   "return {result = 42}",
		},
		Attributes: api.AttributeSpecs{
			"result": {Role: api.RoleOutput},
		},
	})
	assert.NoError(t, err)
}

func TestScriptHealthHealthy(t *testing.T) {
	reg := newRegistry(&testClient{})
	st := &api.Step{
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   "return {result = 42}",
		},
		Attributes: api.AttributeSpecs{
			"result": {Role: api.RoleOutput},
		},
	}
	h, err := reg.Health(st, step.Runs{})
	assert.NoError(t, err)
	assert.Equal(t, api.HealthHealthy, h.Status)
}

func TestScriptHealthRuns(t *testing.T) {
	reg := newRegistry(&testClient{})
	st := &api.Step{Type: api.StepTypeScript}
	for _, tt := range []struct {
		name   string
		total  int
		failed float64
		want   api.HealthStatus
	}{
		{name: "too few", total: 9, failed: 9, want: api.HealthHealthy},
		{name: "at the limit", total: 10, failed: 2, want: api.HealthHealthy},
		{name: "over", total: 10, failed: 2.5, want: api.HealthUnhealthy},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, err := reg.Health(st, step.Runs{
				Total:  tt.total,
				Failed: tt.failed,
			})
			assert.NoError(t, err)
			assert.Equal(t, tt.want, h.Status)
		})
	}
}

func TestScriptValidationInvalid(t *testing.T) {
	reg := newRegistry(&testClient{})
	st := &api.Step{
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   "!!!bad",
		},
	}
	assert.Error(t, reg.Validate(st))
}

func TestScriptOutput(t *testing.T) {
	reg := newRegistry(&testClient{})
	handler, err := reg.Lookup(api.StepTypeScript)
	assert.NoError(t, err)

	rt := newRuntime("flow-1", "step-1", nil)
	st := &api.Step{
		ID:   "step-1",
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   "return {result = 42}",
		},
		Attributes: api.AttributeSpecs{
			"result": {Role: api.RoleOutput},
		},
	}

	err = handler.Invoke(rt, st, api.Args{}, "token-1")
	assert.NoError(t, err)
	assert.Equal(t, 1, rt.completeCalls)
	assert.Equal(t, api.Args{"result": 42}, rt.completeOut)
	assert.Equal(t, 0, rt.healthCalls)
}

func TestScriptOutputArgEx(t *testing.T) {
	reg := newRegistry(&testClient{})
	handler, err := reg.Lookup(api.StepTypeScript)
	assert.NoError(t, err)

	rt := newRuntime("flow-1", "step-1", nil)
	st := &api.Step{
		ID:   "step-1",
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangArgyll,
			Source:   `{total: x * 2, label: "n"}`,
		},
		Attributes: api.AttributeSpecs{
			"x":     {Role: api.RoleRequired},
			"total": {Role: api.RoleOutput},
			"label": {Role: api.RoleOutput},
		},
	}

	err = handler.Invoke(rt, st, api.Args{"x": 21.0}, "token-1")
	assert.NoError(t, err)
	assert.Equal(t, 1, rt.completeCalls)
	assert.Equal(t, api.Args{
		"total": 42.0,
		"label": "n",
	}, rt.completeOut)
	assert.Equal(t, 0, rt.healthCalls)
}

func TestScriptFailure(t *testing.T) {
	reg := newRegistry(&testClient{})
	handler, err := reg.Lookup(api.StepTypeScript)
	assert.NoError(t, err)

	rt := newRuntime("flow-1", "step-1", nil)
	st := &api.Step{
		ID:   "step-1",
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   "!!!bad",
		},
	}

	err = handler.Invoke(rt, st, api.Args{}, "token-1")
	assert.Error(t, err)
	assert.ErrorIs(t, err, builtins.ErrScriptCompileFailed)
	assert.Equal(t, 0, rt.healthCalls)
}
