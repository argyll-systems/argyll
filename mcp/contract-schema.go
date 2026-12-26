package mcp

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	openapi "github.com/getkin/kin-openapi/openapi3"
	"github.com/google/jsonschema-go/jsonschema"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/internal/guidance"
)

type (
	stepBody map[string]any

	contractInliner struct {
		components map[string]any
		active     map[string]bool
	}
)

const (
	engineContract  = "engine-api.yaml"
	componentPrefix = "#/components/schemas/"
)

// component inlines a referenced component. A cycle widens to any value, since tool clients
// and model providers do not follow references
func (c *contractInliner) component(ref string) (map[string]any, error) {
	name, _ := strings.CutPrefix(ref, componentPrefix)
	target, ok := c.components[name].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: unresolved reference %s", ErrToolSchema, ref)
	}
	if c.active[name] {
		return map[string]any{}, nil
	}
	c.active[name] = true
	defer delete(c.active, name)
	return c.schema(target)
}

// schema turns OpenAPI's example into examples and moves a default into the description,
// since tool clients apply schema defaults to the arguments they send
func (c *contractInliner) schema(node map[string]any) (map[string]any, error) {
	if ref, ok := node["$ref"].(string); ok {
		return c.component(ref)
	}
	res := make(map[string]any, len(node))
	for k, v := range node {
		var err error
		switch k {
		case "properties":
			res[k], err = c.schemaMap(v)
		case "items", "additionalProperties", "not":
			res[k], err = c.subschema(v)
		case "allOf", "anyOf", "oneOf":
			res[k], err = c.schemaList(v)
		case "example":
			res["examples"] = []any{v}
		case "default":
		default:
			res[k] = v
		}
		if err != nil {
			return nil, err
		}
	}
	if def, ok := node["default"]; ok {
		data, err := json.Marshal(def)
		if err != nil {
			return nil, err
		}
		desc, _ := res["description"].(string)
		res["description"] = strings.TrimSpace(desc + "\n\nDefault: `" + string(data) + "`")
	}
	return res, nil
}

func (c *contractInliner) subschema(v any) (any, error) {
	if m, ok := v.(map[string]any); ok {
		return c.schema(m)
	}
	return v, nil
}

func (c *contractInliner) schemaMap(v any) (any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return v, nil
	}
	res := make(map[string]any, len(m))
	for name, sub := range m {
		inlined, err := c.subschema(sub)
		if err != nil {
			return nil, err
		}
		res[name] = inlined
	}
	return res, nil
}

func (c *contractInliner) schemaList(v any) (any, error) {
	l, ok := v.([]any)
	if !ok {
		return v, nil
	}
	res := make([]any, len(l))
	for i, sub := range l {
		inlined, err := c.subschema(sub)
		if err != nil {
			return nil, err
		}
		res[i] = inlined
	}
	return res, nil
}

func contractSchemas() (map[reflect.Type]*jsonschema.Schema, error) {
	raw, err := guidance.Read(engineContract)
	if err != nil {
		return nil, err
	}
	doc, err := openapi.NewLoader().LoadFromData([]byte(raw))
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(doc.Components.Schemas)
	if err != nil {
		return nil, err
	}
	in := &contractInliner{active: map[string]bool{}}
	if err := json.Unmarshal(data, &in.components); err != nil {
		return nil, err
	}
	res := map[reflect.Type]*jsonschema.Schema{}
	for typ, name := range map[reflect.Type]string{
		reflect.TypeFor[stepBody]():  "StepRegistration",
		reflect.TypeFor[api.Goals](): "Goals",
	} {
		inlined, err := in.component(componentPrefix + name)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(inlined)
		if err != nil {
			return nil, err
		}
		res[typ] = &jsonschema.Schema{}
		if err := json.Unmarshal(data, res[typ]); err != nil {
			return nil, err
		}
	}
	return res, nil
}
