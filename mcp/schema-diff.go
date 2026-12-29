package mcp

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	schemaProgress struct {
		applied []map[string]any
		skipped []map[string]any
		pending []schemaDiff
	}

	schemaDiff struct {
		Current       any            `json:"current,omitempty"`
		Proposed      map[string]any `json:"proposed,omitempty"`
		Name          api.Name       `json:"name"`
		Action        string         `json:"action"`
		Reason        string         `json:"reason"`
		AffectedSteps []api.StepID   `json:"affected_steps,omitempty"`
		Blocked       bool           `json:"blocked,omitempty"`
	}
)

func (s *Server) applySchemas(
	ctx context.Context, diffs []schemaDiff, skipUpdates bool,
) (*schemaProgress, error) {
	res := &schemaProgress{}
	for i, d := range diffs {
		if d.Action == "skip" || d.updateDisabled(skipUpdates) {
			reason := d.Reason
			if d.Action == "update" {
				reason = "updates disabled for this apply call"
			}
			res.skipped = append(res.skipped, map[string]any{
				"name":   d.Name,
				"action": d.Action,
				"reason": reason,
			})
			continue
		}
		resp, err := s.writeSchema(ctx, &d)
		if err != nil {
			res.pending = diffs[i:]
			return res, err
		}
		res.applied = append(res.applied, map[string]any{
			"name":     d.Name,
			"action":   d.Action,
			"response": resp,
		})
	}
	return res, nil
}

func (s *Server) writeSchema(ctx context.Context, d *schemaDiff) (any, error) {
	body := schemaInput{
		Name:   d.Name,
		Schema: d.Proposed,
	}
	if d.Action == "create" {
		return s.httpPost(ctx, "/engine/schemas", body)
	}
	return s.httpPut(ctx, schemaPath(d.Name), body)
}

func (s *Server) currentSchemas(ctx context.Context) (map[api.Name]any, error) {
	payload, err := s.httpGet(ctx, "/engine/schemas")
	if err != nil {
		return nil, err
	}
	root, ok := asMap(payload)
	if !ok {
		return nil, errInvalidParams("engine schema payload was not an object")
	}
	res := map[api.Name]any{}
	items, _ := root["schemas"].([]any)
	for _, item := range items {
		sch, _ := asMap(item)
		if name := api.Name(stringValue(sch["name"])); name != "" {
			res[name] = sch["schema"]
		}
	}
	return res, nil
}

func (d *schemaDiff) updateDisabled(skipUpdates bool) bool {
	return skipUpdates && d.Action == "update"
}

type buildSchemaDiffsArgs struct {
	current     map[api.Name]any
	steps       map[api.StepID]map[string]any
	proposed    []registerSchemaInput
	stepDiffs   []stepDiff
	skipUpdates bool
}

func buildSchemaDiffs(args buildSchemaDiffsArgs) ([]schemaDiff, map[string]int) {
	known := util.Set[api.StepID]{}
	for _, d := range args.stepDiffs {
		if !d.updateDisabled(args.skipUpdates) {
			known.Add(d.ID)
		}
	}
	diffs := make([]schemaDiff, 0, len(args.proposed))
	counts := map[string]int{
		"create": 0,
		"update": 0,
		"skip":   0,
	}
	for _, sch := range args.proposed {
		d := schemaDiff{
			Name:     sch.Name,
			Proposed: sch.Schema,
			Action:   "create",
			Reason:   "Attribute has no registered Schema",
		}
		if curr, ok := args.current[sch.Name]; ok {
			d.Current = curr
			d.Action = "update"
			d.Reason = "proposed Schema differs from the registered Schema"
		}
		if util.EqualJSON(d.Current, sch.Schema) {
			d.Action = "skip"
			d.Reason = "proposed Schema is identical to the registered Schema"
		} else {
			d.AffectedSteps = slices.DeleteFunc(
				declaringSteps(args.steps, sch.Name), known.Contains,
			)
			existing := slices.DeleteFunc(
				slices.Sorted(slices.Values(sch.ExistingSteps)), known.Contains,
			)
			d.Blocked = !slices.Equal(d.AffectedSteps, slices.Compact(existing))
		}
		diffs = append(diffs, d)
		counts[d.Action]++
	}
	slices.SortFunc(diffs, func(a, b schemaDiff) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return diffs, counts
}

func declaringSteps(steps map[api.StepID]map[string]any, name api.Name) []api.StepID {
	var res []api.StepID
	for sid, st := range steps {
		attrs, _ := asMap(st["attributes"])
		if _, ok := attrs[string(name)]; ok {
			res = append(res, sid)
		}
	}
	slices.Sort(res)
	return res
}

func checkProposedSchemas(schemas []registerSchemaInput) error {
	seen := util.Set[api.Name]{}
	for i, sch := range schemas {
		if sch.Name == "" || sch.Schema == nil {
			return fmt.Errorf("%w: schemas[%d] needs name and schema", ErrInvalidParams, i)
		}
		if seen.Contains(sch.Name) {
			return fmt.Errorf("%w: %s", ErrDuplicateSchema, sch.Name)
		}
		seen.Add(sch.Name)
	}
	return nil
}

func checkBlockedSchemas(diffs []schemaDiff, skipUpdates bool) error {
	for _, d := range diffs {
		if d.Blocked && !d.updateDisabled(skipUpdates) {
			return fmt.Errorf("%w: %q is declared by Steps %q, which this call leaves unchanged. "+
				"For a new Attribute, use a fresh name prefixed by its business purpose in both "+
				"schemas and steps. Leave these Steps alone. List them in existing_steps only "+
				"when explicitly changing the type of an existing Attribute",
				ErrInvalidParams, d.Name, d.AffectedSteps)
		}
	}
	return nil
}

func untypedAttributes(
	current map[api.Name]any, schemas []registerSchemaInput, steps []stepDiff, skipUpdates bool,
) []api.Name {
	typed := util.Set[api.Name]{}
	for name := range current {
		typed.Add(name)
	}
	for _, sch := range schemas {
		typed.Add(sch.Name)
	}
	var res []api.Name
	for _, d := range steps {
		st := d.Proposed
		if d.updateDisabled(skipUpdates) {
			st = d.Current
		}
		for name := range st.Attributes {
			if !typed.Contains(name) {
				res = append(res, name)
			}
		}
	}
	return uniqueStrings(res)
}
