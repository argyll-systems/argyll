package openapi

import (
	"fmt"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi/argyll"
	"github.com/argyll-systems/argyll/mcp/openapi/handoff"
)

type (
	// ContractInput supplies an OpenAPI document and the Steps to compare it with
	ContractInput struct {
		Document
		StepSelection
		NamingChoice
	}

	// NamingChoice carries the user's choice of Attribute naming
	NamingChoice struct {
		Naming AttributeNaming `json:"attribute_names,omitempty" jsonschema:"auto, qualified, ask"`
	}

	// AttributeNaming selects how service fields become Attribute names
	AttributeNaming string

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
		Method       string
		Other        []api.Name
		ServiceNames map[api.Name]string
	}

	// Info identifies the analyzed API
	Info struct {
		Title       string `json:"title"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}

	// Operation describes one API operation as a candidate Step
	Operation struct {
		Replaces    []api.StepID `json:"replaces,omitempty"`
		ID          api.StepID   `json:"id"`
		Method      string       `json:"method,omitempty"`
		Path        string       `json:"path,omitempty"`
		Endpoint    string       `json:"endpoint,omitempty"`
		Summary     string       `json:"summary,omitempty"`
		Description string       `json:"description,omitempty"`
		Entity      string       `json:"entity,omitempty"`
		Inputs      []Arg        `json:"inputs"`
		Outputs     []Arg        `json:"outputs"`
		Rationale   []string     `json:"rationale"`
		Ambiguities []string     `json:"ambiguities"`
	}

	// Arg describes one input or output of an operation
	Arg struct {
		Schema        *SchemaFacts   `json:"schema,omitempty"`
		JSONSchema    map[string]any `json:"json_schema,omitempty"`
		Name          api.Name       `json:"name"`
		SuggestedName api.Name       `json:"suggested_name,omitempty"`
		Type          string         `json:"type,omitempty"`
		Location      string         `json:"location,omitempty"`
		Confidence    string         `json:"confidence,omitempty"`
		Service       string         `json:"service_name,omitempty"`
		Path          string         `json:"path,omitempty"`
		Required      bool           `json:"required,omitempty"`
		Ambiguous     bool           `json:"ambiguous,omitempty"`
		Echo          bool           `json:"echo,omitempty"`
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
		servers     []string
	}

	handoffInput struct {
		Info           Info             `json:"info"`
		AttributeNames AttributeNaming  `json:"attribute_names"`
		ExistingSteps  []RegisteredStep `json:"existing_steps,omitempty"`
		Operations     []Operation      `json:"operations,omitempty"`
		Attributes     []Attribute      `json:"attributes,omitempty"`
		Capabilities   Capabilities     `json:"argyll_capabilities"`
	}
)

const (
	// NamingAuto qualifies ambiguous names with their resource
	NamingAuto AttributeNaming = "auto"

	// NamingQualified qualifies every name with its resource
	NamingQualified AttributeNaming = "qualified"

	// NamingAsk reports ambiguous names for the user to resolve
	NamingAsk AttributeNaming = "ask"
)

// AnalyzeContract extracts neutral contract facts from an OpenAPI document
func AnalyzeContract(
	in ContractInput, existing []Step, schemas map[api.Name]any, warnings []string,
) (Result, error) {
	results, err := extractFacts([]Document{in.Document}, existing, in.Naming)
	if err != nil {
		return Result{}, err
	}
	res := results[0]
	res.Warnings = warnings
	res.ExistingSteps = existingStepsPayload(existing)
	res.complete(schemas)
	return res, nil
}

// AnalyzeLandscape extracts neutral contract facts from OpenAPI documents that share a catalog,
// giving each Attribute one name across them
func AnalyzeLandscape(docs []Document, existing []Step, naming AttributeNaming) ([]Result, error) {
	results, err := extractFacts(docs, existing, naming)
	if err != nil {
		return nil, err
	}
	for i := range results {
		results[i].complete(nil)
	}
	return results, nil
}

func (r *Result) complete(schemas map[api.Name]any) {
	var ambiguities []string
	for _, op := range r.Operations {
		ambiguities = append(ambiguities, op.Ambiguities...)
	}
	r.Ambiguities = uniqueStrings(ambiguities)
	r.Attributes = CollectAttributes(r.Operations, schemas)
	r.LLMHandoff = handoff.Prompt(&r.handoffInput)
}

func extractFacts(docs []Document, existing []Step, naming AttributeNaming) ([]Result, error) {
	switch naming {
	case "":
		naming = NamingAuto
	case NamingAuto, NamingQualified, NamingAsk:
	default:
		return nil, fmt.Errorf("%w: attribute_names must be %s, %s, or %s",
			ErrInvalidParams, NamingAuto, NamingQualified, NamingAsk)
	}
	res := make([]Result, 0, len(docs))
	for _, src := range docs {
		doc, err := parseDoc(src)
		if err != nil {
			return nil, err
		}
		res = append(res, Result{
			Mode:           "contract",
			Info:           infoPayload(doc),
			AttributeNames: naming,
			BaseURL:        resolveBaseURL(doc),
			Operations:     collectOperations(doc),
			Capabilities:   argyll.Defaults(),
			servers:        resolveServers(doc),
		})
	}
	disambiguate(res, existing, naming)
	return res, nil
}

func coalesceType(s string) string {
	if s == "" {
		return "any"
	}
	return s
}
