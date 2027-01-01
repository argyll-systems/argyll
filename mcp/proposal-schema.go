package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/argyll-systems/argex"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

const proposalSchemaURL = "https://argyll.invalid/attribute"

func (p *proposal) checkSchemas(cat *api.CatalogState, schemas []schemaInput) error {
	seen := map[api.Name]bool{}
	for _, in := range schemas {
		if in.Name == "" || in.Schema == nil {
			return errInvalidParams("each output needs a name and schema")
		}
		if seen[in.Name] {
			return fmt.Errorf("%w: %s", ErrDuplicateSchema, in.Name)
		}
		seen[in.Name] = true
		raw, err := json.Marshal(in.Schema)
		if err != nil {
			return err
		}
		sch := &api.Schema{
			Name:   in.Name,
			Schema: raw,
		}
		if current := cat.Schemas[in.Name]; current != nil {
			if !current.Equal(sch) {
				return fmt.Errorf("%w: conflicting Schema for %q, use a distinct name",
					ErrInvalidParams, in.Name)
			}
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(cat.Steps)) {
			if _, ok := cat.Steps[id].Attributes[in.Name]; ok {
				return fmt.Errorf("%w: %q already declared by %q, use a distinct name",
					ErrInvalidParams, in.Name, id)
			}
		}
		if _, err := compileSchema(sch); err != nil {
			return err
		}
		p.schemas = append(p.schemas, sch)
		*cat = cat.SetSchema(sch)
	}
	return nil
}

func compileSchema(sch *api.Schema) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(sch.Schema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(jsonschema.SchemeURLLoader{})
	if err := c.AddResource(proposalSchemaURL, doc); err != nil {
		return nil, err
	}
	res, err := c.Compile(proposalSchemaURL)
	if err != nil {
		return nil, fmt.Errorf("%w: Schema %q", err, sch.Name)
	}
	return res, nil
}

func checkAttribute(attr *api.AttributeSpec, sch *api.Schema) error {
	raw := attr.OptionalDefault()
	if attr.IsConst() {
		raw = attr.ConstValue()
	}
	if raw == "" && attr.Match == nil {
		return nil
	}
	var compiled *jsonschema.Schema
	if sch != nil {
		var err error
		compiled, err = compileSchema(sch)
		if err != nil {
			return err
		}
	}
	if attr.Match != nil {
		if err := checkMatch(attr.Match, compiled); err != nil {
			return err
		}
	}
	if compiled == nil || raw == "" {
		return nil
	}
	v, err := jsonschema.UnmarshalJSON(strings.NewReader(raw))
	if err != nil {
		return err
	}
	if !policy.CollectsList(attr.Collect()) {
		return compiled.Validate(v)
	}
	items, ok := v.([]any)
	if !ok {
		return errInvalidParams("collected default must be an array")
	}
	for _, item := range items {
		if err := compiled.Validate(item); err != nil {
			return err
		}
	}
	return nil
}

func compileMatch(match *api.ScriptConfig) (*argex.Program, error) {
	if match == nil || match.Language != api.ScriptLangArgyll {
		return nil, api.ErrExpressionLanguage
	}
	expr, err := argex.Parse(match.Source)
	if err != nil {
		return nil, err
	}
	return argex.DefaultEnv().Compile(expr)
}

func checkMatch(match *api.ScriptConfig, sch *jsonschema.Schema) error {
	program, err := compileMatch(match)
	if err != nil {
		return err
	}
	if out := program.Output(); out.Known() && !out.Has(argex.KindBool) {
		return errInvalidParams("Match must return a boolean")
	}
	given := &argex.Shape{
		Kind:   argex.KindObject,
		Fields: map[string]*argex.Shape{"value": {Kind: schemaKind(sch)}},
	}
	if !program.Input().Satisfies(given) {
		return errInvalidParams("Match must test value using the Attribute Schema")
	}
	return nil
}

func resolveSchema(sch *jsonschema.Schema) *jsonschema.Schema {
	seen := map[*jsonschema.Schema]bool{}
	for sch != nil && sch.Types == nil && sch.Ref != nil && !seen[sch] {
		seen[sch] = true
		sch = sch.Ref
	}
	return sch
}

func schemaKind(sch *jsonschema.Schema) argex.Kind {
	sch = resolveSchema(sch)
	if sch == nil || sch.Types == nil {
		return argex.KindAny
	}
	var kind argex.Kind
	for _, typ := range sch.Types.ToStrings() {
		switch typ {
		case "integer", "number":
			kind |= argex.KindNumber
		case "string":
			kind |= argex.KindString
		case "boolean":
			kind |= argex.KindBool
		case "array":
			kind |= argex.KindArray
		case "object":
			kind |= argex.KindObject
		case "null":
			kind |= argex.KindNull
		}
	}
	return kind
}
