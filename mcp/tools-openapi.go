package mcp

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
	"github.com/argyll-systems/argyll/mcp/openapi"
)

func (s *Server) analyzeOpenAPIContract(
	ctx context.Context, args openapi.ContractInput,
) (any, error) {
	existing, warnings := s.collectExistingSteps(ctx, args.StepSelection)
	schemas, schemaWarnings := s.collectExistingSchemas(ctx, args.StepSelection)
	payload, err := openapi.AnalyzeContract(
		args, existing, schemas, append(warnings, schemaWarnings...),
	)
	if err != nil {
		return nil, err
	}
	return payload, nil
}

func (s *Server) collectExistingSchemas(
	ctx context.Context, args openapi.StepSelection,
) (map[api.Name]any, []string) {
	if args.IncludeRegistered != nil && !*args.IncludeRegistered {
		return nil, nil
	}
	schemas, err := s.currentSchemas(ctx)
	if err != nil {
		return nil, []string{
			"could not load registered Schemas from engine; analysis uses contract Schemas only",
		}
	}
	return schemas, nil
}

func (s *Server) collectExistingSteps(
	ctx context.Context, args openapi.StepSelection,
) ([]openapi.Step, []string) {
	res := normalizeExisting(args.ExistingSteps)
	if args.IncludeRegistered != nil && !*args.IncludeRegistered {
		return res, nil
	}

	loaded, err := s.currentSteps(ctx)
	if err != nil {
		return res, []string{
			"could not load registered Steps from engine; analysis uses provided Steps only",
		}
	}

	seen := util.Set[api.StepID]{}
	for _, st := range res {
		seen.Add(st.ID)
	}
	for id, st := range loaded {
		if !seen.Contains(id) {
			res = append(res, normalizeExistingStep(id, st))
		}
	}
	slices.SortFunc(res, func(a, b openapi.Step) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return res, nil
}

func normalizeExisting(steps map[string]any) []openapi.Step {
	var res []openapi.Step
	for id, item := range steps {
		st, ok := asMap(item)
		if !ok {
			continue
		}
		node := normalizeExistingStep(api.StepID(id), st)
		if node.ID == "" {
			continue
		}
		res = append(res, node)
	}

	slices.SortFunc(res, func(a, b openapi.Step) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return res
}

func normalizeExistingStep(id api.StepID, st map[string]any) openapi.Step {
	attrs, _ := asMap(st["attributes"])
	res := openapi.Step{
		ID:           api.StepID(stringValue(st["id"])),
		Name:         api.Name(stringValue(st["name"])),
		Source:       "existing",
		Required:     []api.Name{},
		Optional:     []api.Name{},
		Outputs:      []api.Name{},
		ServiceNames: map[api.Name]string{},
	}
	if res.ID == "" {
		res.ID = id
	}
	if httpCfg, ok := asMap(st["http"]); ok {
		if invoke, ok := asMap(httpCfg["invoke"]); ok {
			res.Method = strings.ToUpper(stringValue(invoke["method"]))
			res.Path = stringValue(invoke["endpoint"])
		}
	}

	for name, rawAttr := range attrs {
		attr, ok := asMap(rawAttr)
		if !ok {
			continue
		}
		role := stringValue(attr["role"])
		config, _ := asMap(attr[role])
		mapping, _ := asMap(config["mapping"])
		if field := stringValue(mapping["name"]); field != "" {
			res.ServiceNames[api.Name(name)] = field
		}
		switch api.AttributeRole(role) {
		case api.RoleRequired:
			res.Required = append(res.Required, api.Name(name))
		case api.RoleOptional:
			res.Optional = append(res.Optional, api.Name(name))
		case api.RoleOutput:
			res.Outputs = append(res.Outputs, api.Name(name))
		default:
			res.Other = append(res.Other, api.Name(name))
		}
	}

	slices.Sort(res.Required)
	slices.Sort(res.Optional)
	slices.Sort(res.Outputs)
	return res
}
