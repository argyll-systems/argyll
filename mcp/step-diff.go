package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	proposalDiff struct {
		steps        []stepDiff
		stepCounts   map[string]int
		schemas      []schemaDiff
		schemaCounts map[string]int
		untyped      []api.Name
	}

	stepDiff struct {
		Current  *api.Step      `json:"current,omitempty"`
		Proposed *api.Step      `json:"proposed,omitempty"`
		Diff     map[string]any `json:"diff,omitempty"`
		ID       api.StepID     `json:"id"`
		Action   string         `json:"action"`
		Reason   string         `json:"reason"`
		Fields   []string       `json:"fields,omitempty"`
	}

	applyProgress struct {
		schemas *schemaProgress
		applied []map[string]any
		skipped []map[string]any
	}
)

func (s *Server) diffProposedSteps(ctx context.Context, args diffProposedStepsInput) (any, error) {
	diff, err := s.diffProposal(ctx, args, false)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"summary": map[string]any{
			"create": diff.stepCounts["create"],
			"update": diff.stepCounts["update"],
			"skip":   diff.stepCounts["skip"],
			"total":  len(diff.steps),
			"schemas": map[string]any{
				"create": diff.schemaCounts["create"],
				"update": diff.schemaCounts["update"],
				"skip":   diff.schemaCounts["skip"],
				"total":  len(diff.schemas),
			},
		},
		"steps":              diff.steps,
		"schemas":            diff.schemas,
		"untyped_attributes": diff.untyped,
		"validation": "Comparison only; registration validates scripts and " +
			"catalog constraints",
	}, nil
}

func (s *Server) applyProposedSteps(
	ctx context.Context, args applyProposedStepsInput,
) (any, error) {
	diff, err := s.diffProposal(ctx, args.diffProposedStepsInput, args.SkipUpdates)
	if err != nil {
		return nil, err
	}
	if err := checkBlockedSchemas(diff.schemas, args.SkipUpdates); err != nil {
		return nil, err
	}

	var progress applyProgress
	progress.schemas, err = s.applySchemas(ctx, diff.schemas, args.SkipUpdates)
	if err != nil {
		return progress.failure(diff.steps, err), err
	}
	var appliedProposed []*api.Step
	for i, d := range diff.steps {
		switch d.Action {
		case "create":
			res, err := s.httpPost(ctx, "/engine/steps", d.Proposed)
			if err != nil {
				return progress.failure(diff.steps[i:], err), err
			}
			progress.applied = append(progress.applied, map[string]any{
				"id":       d.ID,
				"action":   "create",
				"response": res,
			})
			appliedProposed = append(appliedProposed, d.Proposed)
		case "update":
			if args.SkipUpdates {
				progress.skipped = append(progress.skipped, map[string]any{
					"id":     d.ID,
					"action": "update",
					"reason": "updates disabled for this apply call",
					"fields": d.Fields,
				})
				continue
			}
			res, err := s.httpPut(ctx, "/engine/steps/"+url.PathEscape(string(d.ID)), d.Proposed)
			if err != nil {
				return progress.failure(diff.steps[i:], err), err
			}
			progress.applied = append(progress.applied, map[string]any{
				"id":       d.ID,
				"action":   "update",
				"fields":   d.Fields,
				"response": res,
			})
			appliedProposed = append(appliedProposed, d.Proposed)
		default:
			progress.skipped = append(progress.skipped, map[string]any{
				"id":     d.ID,
				"action": d.Action,
				"reason": d.Reason,
			})
		}
	}

	verification, err := s.verifyAppliedSteps(ctx, appliedProposed)
	if err != nil {
		return progress.failure(nil, err), err
	}

	return map[string]any{
		"summary": map[string]any{
			"requested":           len(diff.steps),
			"create":              diff.stepCounts["create"],
			"update":              diff.stepCounts["update"],
			"skip":                diff.stepCounts["skip"],
			"applied":             len(progress.applied),
			"skipped":             len(progress.skipped),
			"verification_status": verification.Status,
			"verification_issues": len(verification.Issues),
			"schemas": map[string]any{
				"requested": len(diff.schemas),
				"create":    diff.schemaCounts["create"],
				"update":    diff.schemaCounts["update"],
				"skip":      diff.schemaCounts["skip"],
				"applied":   len(progress.schemas.applied),
				"skipped":   len(progress.schemas.skipped),
			},
		},
		"applied_schemas":    progress.schemas.applied,
		"skipped_schemas":    progress.schemas.skipped,
		"applied_steps":      progress.applied,
		"skipped_steps":      progress.skipped,
		"untyped_attributes": diff.untyped,
		"verification":       verification,
	}, nil
}

func (s *Server) diffProposal(
	ctx context.Context, args diffProposedStepsInput, skipUpdates bool,
) (*proposalDiff, error) {
	steps, err := proposedSteps(args.Steps)
	if err != nil {
		return nil, err
	}
	if err := checkProposedSchemas(args.Schemas); err != nil {
		return nil, err
	}
	currentSteps, err := s.currentSteps(ctx)
	if err != nil {
		return nil, err
	}
	currentSchemas, err := s.currentSchemas(ctx)
	if err != nil {
		return nil, err
	}
	stepDiffs, stepCounts, err := buildStepDiffs(currentSteps, steps)
	if err != nil {
		return nil, err
	}
	schemaDiffs, schemaCounts := buildSchemaDiffs(buildSchemaDiffsArgs{
		current:     currentSchemas,
		steps:       currentSteps,
		proposed:    args.Schemas,
		stepDiffs:   stepDiffs,
		skipUpdates: skipUpdates,
	})
	return &proposalDiff{
		steps:        stepDiffs,
		stepCounts:   stepCounts,
		schemas:      schemaDiffs,
		schemaCounts: schemaCounts,
		untyped:      untypedAttributes(currentSchemas, args.Schemas, stepDiffs, skipUpdates),
	}, nil
}

func (s *Server) verifyAppliedSteps(
	ctx context.Context, proposed []*api.Step,
) (semanticVerification, error) {
	var semantic []map[string]any
	for _, st := range proposed {
		fields, err := stepFields(st)
		if err != nil {
			return semanticVerification{}, err
		}
		if len(semanticConfigs(fields)) != 0 {
			semantic = append(semantic, fields)
		}
	}
	if len(semantic) == 0 {
		return semanticVerification{Status: "skipped"}, nil
	}
	current, err := s.currentSteps(ctx)
	if err != nil {
		return semanticVerification{}, err
	}
	return verifyAppliedSemantics(semantic, current), nil
}

func (s *Server) currentSteps(ctx context.Context) (map[api.StepID]map[string]any, error) {
	payload, err := s.httpGet(ctx, "/engine/steps")
	if err != nil {
		return nil, err
	}
	root, ok := asMap(payload)
	if !ok {
		return nil, errInvalidParams("engine step payload was not an object")
	}

	current := map[api.StepID]map[string]any{}
	if items, ok := root["steps"].([]any); ok {
		for _, item := range items {
			st, ok := asMap(item)
			if !ok {
				continue
			}
			id := api.StepID(stringValue(st["id"]))
			if id == "" {
				continue
			}
			current[id] = st
		}
	}
	return current, nil
}

func (p *applyProgress) failure(remaining []stepDiff, err error) map[string]any {
	res := map[string]any{
		"error":               err.Error(),
		"applied_schemas":     p.schemas.applied,
		"skipped_schemas":     p.schemas.skipped,
		"applied_steps":       p.applied,
		"skipped_steps":       p.skipped,
		"verification_status": "unknown",
		"note": "No rollback; a failed request may have committed. " +
			"Read the catalog before retrying",
	}
	switch {
	case len(p.schemas.pending) != 0:
		res["failed_schema"] = p.schemas.pending[0]
		res["pending_schemas"] = p.schemas.pending[1:]
		res["pending_steps"] = remaining
	case len(remaining) != 0:
		res["failed_step"] = remaining[0]
		res["pending_steps"] = remaining[1:]
	default:
		res["phase"] = "verification"
	}
	return res
}

func decodeStep(fields map[string]any) (*api.Step, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	var st api.Step
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func proposedSteps(steps []map[string]any) ([]map[string]any, error) {
	if len(steps) == 0 {
		return nil, errInvalidParams("steps is required")
	}
	seen := util.Set[api.StepID]{}
	for i, st := range steps {
		id := api.StepID(stringValue(st["id"]))
		if strings.TrimSpace(string(id)) == "" {
			return nil, fmt.Errorf("%w: steps[%d].id", ErrInvalidParams, i)
		}
		if api.SanitizeID(id) != id {
			return nil, fmt.Errorf("%w: %s", api.ErrStepIDInvalid, id)
		}
		if seen.Contains(id) {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateStepID, id)
		}
		if err := checkMatchPlacement(st); err != nil {
			return nil, fmt.Errorf("%w: steps[%d]", err, i)
		}
		seen.Add(id)
	}
	return steps, nil
}
