package mcp

import (
	"context"
	"strings"

	"github.com/argyll-systems/argyll/mcp/openapi"
)

type (
	landscapeResult struct {
		Services        []serviceAnalysis   `json:"services"`
		RegisteredSteps []catalogStep       `json:"registered_steps"`
		Relationships   []relationship      `json:"relationships"`
		MissingAttrs    []missingAttr       `json:"missing_attributes"`
		Attributes      []openapi.Attribute `json:"attributes"`
		Warnings        []string            `json:"warnings"`
		Ambiguities     []string            `json:"ambiguities"`
	}

	serviceAnalysis struct {
		Analysis openapi.Result `json:"analysis"`
		Name     string         `json:"name"`
		Summary  serviceSummary `json:"summary"`
	}

	specResult struct {
		Analysis    openapi.Result `json:"analysis"`
		ServiceName string         `json:"service_name"`
		Summary     serviceSummary `json:"summary"`
	}

	serviceSummary struct {
		Name       string `json:"name"`
		Operations int    `json:"operations"`
	}

	analyzeServiceSpecInput struct {
		openapi.ContractInput
		Name string `json:"name,omitempty" jsonschema:"Service name"`
	}

	analyzeServiceLandscapeInput struct {
		openapi.StepSelection
		openapi.NamingChoice
		Services []serviceSpecInput `json:"services" jsonschema:"Service specs"`
	}

	serviceSpecInput struct {
		openapi.Document
		Name string `json:"name,omitempty" jsonschema:"Service name"`
	}

	generateStepImplInput struct {
		Step     map[string]any `json:"step" jsonschema:"Step registration"`
		Language string         `json:"language" jsonschema:"go or python"`
	}
)

func (s *Server) analyzeServiceSpec(
	ctx context.Context, args analyzeServiceSpecInput,
) (any, error) {
	existing, warnings := s.collectExistingSteps(ctx, args.StepSelection)
	schemas, schemaWarnings := s.collectExistingSchemas(ctx, args.StepSelection)
	spec, err := openapi.AnalyzeContract(
		args.ContractInput, existing, schemas, append(warnings, schemaWarnings...),
	)
	if err != nil {
		return nil, err
	}

	name := serviceName(args.Name, &spec)
	return specResult{
		ServiceName: name,
		Summary:     summaryPayload(name, &spec),
		Analysis:    spec,
	}, nil
}

func (s *Server) analyzeServiceLandscape(
	ctx context.Context, args analyzeServiceLandscapeInput,
) (any, error) {
	if len(args.Services) == 0 {
		return nil, errInvalidParams("services is required")
	}

	existing, warnings := s.collectExistingSteps(ctx, args.StepSelection)
	schemas, schemaWarnings := s.collectExistingSchemas(ctx, args.StepSelection)

	services := make([]serviceAnalysis, 0, len(args.Services))
	var ops []openapi.Operation
	var ambiguities []string
	allWarnings := append(warnings, schemaWarnings...)

	docs := make([]openapi.Document, len(args.Services))
	for i, svc := range args.Services {
		docs[i] = svc.Document
	}
	specs, err := openapi.AnalyzeLandscape(docs, existing, args.Naming)
	if err != nil {
		return nil, err
	}
	nodes := landscapeNodes(existing, specs)
	for i, spec := range specs {
		name := serviceName(args.Services[i].Name, &spec)
		services = append(services, serviceAnalysis{
			Name:     name,
			Summary:  summaryPayload(name, &spec),
			Analysis: spec,
		})
		for i := range spec.Operations {
			nodes = append(nodes, operationNode(name, &spec.Operations[i]))
		}
		ops = append(ops, spec.Operations...)
		allWarnings = append(allWarnings, spec.Warnings...)
		ambiguities = append(ambiguities, spec.Ambiguities...)
	}

	missing := missingAttributes(nodes)
	return landscapeResult{
		Services:        services,
		RegisteredSteps: existingCatalogPayload(existing),
		Relationships:   relationships(nodes),
		MissingAttrs:    missing,
		Attributes:      openapi.CollectAttributes(ops, schemas),
		Warnings:        uniqueStrings(allWarnings),
		Ambiguities:     uniqueStrings(ambiguities),
	}, nil
}

func serviceName(name string, spec *openapi.Result) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	title := strings.TrimSpace(spec.Info.Title)
	if title == "" {
		return "service"
	}
	return title
}

func summaryPayload(name string, spec *openapi.Result) serviceSummary {
	return serviceSummary{
		Name:       name,
		Operations: len(spec.Operations),
	}
}
