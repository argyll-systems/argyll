package openapi

import (
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi/argyll"
	"github.com/argyll-systems/argyll/mcp/openapi/handoff"
)

type (
	// ContractInput supplies an OpenAPI document and the Steps to compare it with
	ContractInput struct {
		Document
		StepSelection
	}

	// Document supplies an OpenAPI document as an object or text
	Document struct {
		Spec     map[string]any `json:"spec,omitempty" jsonschema:"OpenAPI object"`
		SpecText string         `json:"spec_text,omitempty" jsonschema:"OpenAPI text"`
	}

	// StepSelection identifies the Steps to compare with an OpenAPI document
	StepSelection struct {
		ExistingSteps     map[string]any `json:"existing_steps,omitempty" jsonschema:"Steps by ID"`
		IncludeRegistered *bool          `json:"include_registered,omitempty"`
	}

	// Step summarizes an existing Step for the analysis
	Step struct {
		RegisteredStep
		Method string
	}

	// Info identifies the analyzed API
	Info struct {
		Title       string `json:"title"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}

	// Arg describes one input or output of an operation
	Arg struct {
		Schema     *SchemaFacts   `json:"schema,omitempty"`
		JSONSchema map[string]any `json:"json_schema,omitempty"`
		Name       api.Name       `json:"name"`
		Type       string         `json:"type,omitempty"`
		Location   string         `json:"location,omitempty"`
		Confidence string         `json:"confidence,omitempty"`
		Service    string         `json:"service_name,omitempty"`
		Path       string         `json:"path,omitempty"`
		Required   bool           `json:"required,omitempty"`
	}

	// SchemaFacts holds the parts of a schema that inform planning
	SchemaFacts struct {
		Properties map[string]SchemaFacts `json:"properties,omitempty"`
		Type       string                 `json:"type,omitempty"`
		Required   []string               `json:"required,omitempty"`
		Enum       []any                  `json:"enum,omitempty"`
	}

	// Capabilities describes what an Argyll Step can express
	Capabilities = argyll.Capabilities

	// MappingCapability describes Attribute Mappings
	MappingCapability = argyll.MappingCapability

	// MatchCapability describes input matches
	MatchCapability = argyll.MatchCapability

	// EndpointCapability describes endpoint parameters
	EndpointCapability = argyll.EndpointCapability

	// Operation describes one API operation as a candidate Step
	Operation struct {
		ID          api.StepID `json:"id"`
		Method      string     `json:"method,omitempty"`
		Path        string     `json:"path,omitempty"`
		Endpoint    string     `json:"endpoint,omitempty"`
		Summary     string     `json:"summary,omitempty"`
		Description string     `json:"description,omitempty"`
		Entity      string     `json:"entity,omitempty"`
		Inputs      []Arg      `json:"inputs"`
		Outputs     []Arg      `json:"outputs"`
		Rationale   []string   `json:"rationale"`
		Ambiguities []string   `json:"ambiguities"`
	}

	// RegisteredStep reports an existing Step in the result
	RegisteredStep struct {
		ID       api.StepID `json:"id"`
		Name     api.Name   `json:"name"`
		Source   string     `json:"source"`
		Path     string     `json:"path,omitempty"`
		Required []api.Name `json:"required"`
		Optional []api.Name `json:"optional"`
		Outputs  []api.Name `json:"outputs"`
	}

	// Result holds the facts extracted from an OpenAPI document
	Result struct {
		handoffInput
		Mode        string   `json:"mode,omitempty"`
		BaseURL     string   `json:"base_url,omitempty"`
		LLMHandoff  string   `json:"llm_handoff_prompt,omitempty"`
		Ambiguities []string `json:"ambiguities,omitempty"`
		Warnings    []string `json:"warnings,omitempty"`
	}

	handoffInput struct {
		Info          Info             `json:"info"`
		ExistingSteps []RegisteredStep `json:"existing_steps,omitempty"`
		Operations    []Operation      `json:"operations,omitempty"`
		Capabilities  Capabilities     `json:"argyll_capabilities"`
	}
)

// AnalyzeContract extracts neutral contract facts from an OpenAPI document
func AnalyzeContract(in ContractInput, existing []Step, warnings []string) (Result, error) {
	doc, err := parseDoc(in.Document)
	if err != nil {
		return Result{}, err
	}

	res := Result{
		Mode:          "contract",
		Info:          infoPayload(doc),
		BaseURL:       resolveBaseURL(doc),
		Warnings:      warnings,
		Operations:    collectOperations(doc),
		ExistingSteps: existingStepsPayload(existing),
		Capabilities:  argyll.Defaults(),
	}
	var ambiguities []string
	for _, op := range res.Operations {
		ambiguities = append(ambiguities, op.Ambiguities...)
	}
	res.Ambiguities = uniqueStrings(ambiguities)
	res.LLMHandoff = handoff.Prompt(&res.handoffInput)
	return res, nil
}

func coalesceType(s string) string {
	if s == "" {
		return "any"
	}
	return s
}
