package helpers

import (
	"uuid"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// NewTestStep creates a basic HTTP step for testing with required, optional, and output attributes
func NewTestStep() *api.Step {
	return &api.Step{
		ID:   api.StepID("test-step-" + uuid.New().String()[:8]),
		Name: "Test Step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Endpoint: "http://localhost:8080/transform",
				Timeout:  30 * api.Second,
			},
		},
		Attributes: api.AttributeSpecs{
			"input": {
				Role: api.RoleRequired,
			},
			"optional": {
				Role: api.RoleOptional,
			},
			"output": {
				Role: api.RoleOutput,
			},
		},
	}
}

// StepArgs names the inputs of a test step
type StepArgs struct {
	Required []api.Name
	Optional []api.Name
}

// NewTestStepWithArgs creates an HTTP step with the specified required and optional input arguments
func NewTestStepWithArgs(args StepArgs) *api.Step {
	st := NewTestStep()

	st.Attributes = api.AttributeSpecs{}
	for _, arg := range args.Required {
		st.Attributes[arg] = &api.AttributeSpec{
			Role: api.RoleRequired,
		}
	}

	for _, arg := range args.Optional {
		st.Attributes[arg] = &api.AttributeSpec{
			Role: api.RoleOptional,
		}
	}

	return st
}

// NewSimpleStep creates a minimal HTTP step with the specified ID
func NewSimpleStep(id api.StepID) *api.Step {
	return &api.Step{
		ID:         id,
		Name:       "Test Step",
		Type:       api.StepTypeService,
		Attributes: api.AttributeSpecs{},
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://test:8080"},
		},
	}
}

// NewStepWithOutputs creates an HTTP step that produces the specified output attributes
func NewStepWithOutputs(id api.StepID, outputs ...api.Name) *api.Step {
	st := NewSimpleStep(id)
	if st.Attributes == nil {
		st.Attributes = api.AttributeSpecs{}
	}
	for _, name := range outputs {
		st.Attributes[name] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}
	}
	return st
}

// NewScriptStep creates a script step with the given script and output attributes
func NewScriptStep(id api.StepID, script *api.ScriptConfig, outputs ...api.Name) *api.Step {
	st := &api.Step{
		ID:         id,
		Name:       "Script Step",
		Type:       api.StepTypeScript,
		Script:     script,
		Attributes: api.AttributeSpecs{},
	}
	for _, name := range outputs {
		st.Attributes[name] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}
	}
	return st
}

// NewStepWithPredicate creates an HTTP step gated by an Argyll Expression
func NewStepWithPredicate(id api.StepID, src string, outputs ...api.Name) *api.Step {
	st := NewStepWithOutputs(id, outputs...)
	st.Predicate = ArgEx(src)
	return st
}

// ArgEx builds a script config for an Argyll Expression
func ArgEx(src string) *api.ScriptConfig {
	return &api.ScriptConfig{
		Language: api.ScriptLangArgyll,
		Source:   src,
	}
}

// Lua builds a script config for a Lua script
func Lua(src string) *api.ScriptConfig {
	return &api.ScriptConfig{
		Language: api.ScriptLangLua,
		Source:   src,
	}
}
