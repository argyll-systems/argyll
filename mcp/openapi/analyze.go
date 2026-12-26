package openapi

import (
	openapi "github.com/getkin/kin-openapi/openapi3"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi/argyll"
)

type (
	// Args supplies an OpenAPI document and the Steps to compare it with
	Args struct {
		Spec              map[string]any `json:"spec,omitempty" jsonschema:"OpenAPI object"`
		ExistingSteps     map[string]any `json:"existing_steps,omitempty" jsonschema:"Steps by ID"`
		IncludeRegistered *bool          `json:"include_registered,omitempty"`
		SpecText          string         `json:"spec_text,omitempty" jsonschema:"OpenAPI text"`
	}

	// Step summarizes an existing Step for the analysis
	Step struct {
		ID       api.StepID
		Name     api.Name
		Source   string
		Method   string
		Path     string
		Required []api.Name
		Optional []api.Name
		Outputs  []api.Name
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

	// MappingCapability describes attribute mappings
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
		Info          Info             `json:"info"`
		Mode          string           `json:"mode,omitempty"`
		BaseURL       string           `json:"base_url,omitempty"`
		LLMHandoff    string           `json:"llm_handoff_prompt,omitempty"`
		ExistingSteps []RegisteredStep `json:"existing_steps,omitempty"`
		Operations    []Operation      `json:"operations,omitempty"`
		Ambiguities   []string         `json:"ambiguities,omitempty"`
		Warnings      []string         `json:"warnings,omitempty"`
		Capabilities  Capabilities     `json:"argyll_capabilities"`
	}
)

// AnalyzeContract extracts neutral contract facts from an OpenAPI document
func AnalyzeContract(args Args, existing []Step, warnings []string) (Result, error) {
	doc, err := parseDoc(args)
	if err != nil {
		return Result{}, err
	}

	ops := collectOperations(doc)
	var ambiguities []string
	for _, op := range ops {
		ambiguities = append(ambiguities, opAmbiguities(op)...)
	}
	info := infoPayload(doc)
	existingPayload := existingStepsPayload(existing)
	var components openapi.Schemas
	if doc.Components != nil {
		components = doc.Components.Schemas
	}
	operations := operationsPayload(ops, components)
	capabilities := argyll.Defaults()

	return Result{
		Capabilities:  capabilities,
		Mode:          "contract",
		Info:          info,
		BaseURL:       resolveBaseURL(doc),
		Warnings:      warnings,
		Ambiguities:   uniqueStrings(ambiguities),
		Operations:    operations,
		ExistingSteps: existingPayload,
		LLMHandoff: llmHandoffPrompt(handoffInput{
			Info:          info,
			Capabilities:  capabilities,
			Operations:    operations,
			ExistingSteps: existingPayload,
		}),
	}, nil
}

func coalesceType(s string) string {
	if s == "" {
		return "any"
	}
	return s
}
