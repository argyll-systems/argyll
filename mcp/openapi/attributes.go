package openapi

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	// Attribute gathers the Schemas that operations imply for one Attribute name
	Attribute struct {
		Registered   any               `json:"registered,omitempty"`
		Name         api.Name          `json:"name"`
		Candidates   []SchemaCandidate `json:"candidates,omitempty"`
		NameConflict []NameOption      `json:"name_conflict,omitempty"`
		Conflict     bool              `json:"conflict,omitempty"`
	}

	// NameOption is one suggested Attribute name and the operations it suits
	NameOption struct {
		Name       api.Name     `json:"name,omitempty"`
		Operations []api.StepID `json:"operations"`
	}

	// SchemaCandidate is one distinct JSON Schema and the operations that use it
	SchemaCandidate struct {
		JSONSchema map[string]any `json:"json_schema"`
		Operations []api.StepID   `json:"operations"`
	}
)

const extensionPrefix = "x-"

var (
	annotationKeywords = []string{
		"title", "description", "default", "examples", "deprecated", "readOnly", "writeOnly",
		"$comment",
	}

	unorderedKeywords = []string{"required", "enum", "type"}
)

// CollectAttributes groups the operations' JSON Schemas by Attribute name, beside the registered
// Schemas. Schemas that differ only in annotations count as one
func CollectAttributes(ops []Operation, registered map[api.Name]any) []Attribute {
	candidates := map[api.Name][]SchemaCandidate{}
	conflicts := map[api.Name][]NameOption{}
	for _, op := range ops {
		for _, arg := range slices.Concat(op.Inputs, op.Outputs) {
			candidates[arg.Name] = addCandidate(candidates[arg.Name], op.ID, arg.JSONSchema)
			if arg.Ambiguous {
				conflicts[arg.Name] = addNameOption(conflicts[arg.Name], op.ID, arg.SuggestedName)
			}
		}
	}
	res := make([]Attribute, 0, len(candidates))
	for _, name := range slices.Sorted(maps.Keys(candidates)) {
		attr := Attribute{
			Name:         name,
			Registered:   registered[name],
			Candidates:   candidates[name],
			NameConflict: conflicts[name],
		}
		attr.Conflict = attr.conflicts()
		res = append(res, attr)
	}
	return res
}

func (a *Attribute) conflicts() bool {
	if len(a.Candidates) > 1 {
		return true
	}
	return a.Registered != nil && len(a.Candidates) == 1 &&
		!util.EqualJSON(schemaShape(a.Registered), schemaShape(a.Candidates[0].JSONSchema))
}

func addCandidate(
	candidates []SchemaCandidate, id api.StepID, schema map[string]any,
) []SchemaCandidate {
	if schema == nil {
		return candidates
	}
	shape := schemaShape(schema)
	for i, c := range candidates {
		if !util.EqualJSON(schemaShape(c.JSONSchema), shape) {
			continue
		}
		if !slices.Contains(c.Operations, id) {
			candidates[i].Operations = append(c.Operations, id)
		}
		return candidates
	}
	return append(candidates, SchemaCandidate{
		JSONSchema: schema,
		Operations: []api.StepID{id},
	})
}

func addNameOption(options []NameOption, id api.StepID, name api.Name) []NameOption {
	for i, opt := range options {
		if opt.Name != name {
			continue
		}
		if !slices.Contains(opt.Operations, id) {
			options[i].Operations = append(opt.Operations, id)
		}
		return options
	}
	return append(options, NameOption{
		Name:       name,
		Operations: []api.StepID{id},
	})
}

func schemaShape(schema any) any {
	data, err := json.Marshal(schema)
	if err != nil {
		return schema
	}
	var res any
	if err := json.Unmarshal(data, &res); err != nil {
		return schema
	}
	if doc, ok := res.(map[string]any); ok {
		normalizeShape(doc)
	}
	return res
}

func normalizeShape(schema map[string]any) {
	maps.DeleteFunc(schema, func(k string, _ any) bool {
		return slices.Contains(annotationKeywords, k) || strings.HasPrefix(k, extensionPrefix)
	})
	for _, k := range unorderedKeywords {
		if items, ok := schema[k].([]any); ok {
			slices.SortFunc(items, func(a, b any) int {
				left, _ := json.Marshal(a)
				right, _ := json.Marshal(b)
				return bytes.Compare(left, right)
			})
		}
	}
	for _, sub := range subschemas(schema) {
		normalizeShape(sub)
	}
}
