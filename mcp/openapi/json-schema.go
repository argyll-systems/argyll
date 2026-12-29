package openapi

import (
	"encoding/json"
	"slices"
	"strings"

	openapi "github.com/getkin/kin-openapi/openapi3"
)

// schemaConverter turns OpenAPI schemas into JSON Schema 2020-12, gathering the components they
// reference into one $defs
type schemaConverter struct {
	components openapi.Schemas
	defs       map[string]any
}

const componentRefPrefix = "#/components/schemas/"

var (
	// Keywords whose value is a schema, a list of schemas, or a map of schemas by name
	schemaKeywords = []string{
		"items", "not", "additionalProperties", "contains", "propertyNames", "if", "then",
		"else", "unevaluatedItems", "unevaluatedProperties",
	}
	schemaListKeywords = []string{"allOf", "anyOf", "oneOf", "prefixItems"}
	schemaMapKeywords  = []string{"properties", "patternProperties", "dependentSchemas", "$defs"}

	// OpenAPI keywords that JSON Schema lacks, which only add noise for a model
	openAPIKeywords = []string{"nullable", "example", "xml", "discriminator", "externalDocs"}
)

func (c *schemaConverter) convert(s map[string]any) {
	if ref, ok := s["$ref"].(string); ok {
		s["$ref"] = c.define(ref)
	}
	if s["nullable"] == true {
		s["type"] = withNull(s["type"])
	}
	exclusiveBound(s, exclusiveBoundArgs{
		exclusive: "exclusiveMinimum",
		inclusive: "minimum",
	})
	exclusiveBound(s, exclusiveBoundArgs{
		exclusive: "exclusiveMaximum",
		inclusive: "maximum",
	})
	for _, k := range openAPIKeywords {
		delete(s, k)
	}
	for _, sub := range subschemas(s) {
		c.convert(sub)
	}
}

// define copies a referenced component into $defs once, and returns the reference to that copy
func (c *schemaConverter) define(ref string) string {
	name, ok := strings.CutPrefix(ref, componentRefPrefix)
	if !ok {
		return ref
	}
	name, rest, nested := strings.Cut(name, "/")
	if _, ok := c.defs[name]; !ok {
		// The placeholder stops a component that refers back to itself
		c.defs[name] = true
		doc, ok := decodeSchema(c.components[name])
		if ok {
			c.convert(doc)
			c.defs[name] = doc
		}
	}
	if nested {
		name += "/" + rest
	}
	return "#/$defs/" + name
}

// jsonSchema converts an OpenAPI schema into a self-contained JSON Schema 2020-12 document. An
// unconstrained value, or one that fails to encode, yields nil
func jsonSchema(ref *openapi.SchemaRef, components openapi.Schemas) map[string]any {
	doc, ok := decodeSchema(ref)
	if !ok || len(doc) == 0 {
		return nil
	}
	c := &schemaConverter{
		components: components,
		defs:       map[string]any{},
	}
	c.convert(doc)
	if len(c.defs) != 0 {
		doc["$defs"] = c.defs
	}
	return doc
}

func decodeSchema(ref *openapi.SchemaRef) (map[string]any, bool) {
	if ref == nil || ref.Value == nil {
		return nil, false
	}
	data, err := json.Marshal(ref.Value)
	if err != nil {
		return nil, false
	}
	var res map[string]any
	return res, json.Unmarshal(data, &res) == nil
}

// subschemas lists the schemas nested in a schema's keywords
func subschemas(s map[string]any) []map[string]any {
	var res []map[string]any
	for _, k := range schemaKeywords {
		if sub, ok := s[k].(map[string]any); ok {
			res = append(res, sub)
		}
	}
	for _, k := range schemaListKeywords {
		list, _ := s[k].([]any)
		for _, v := range list {
			if sub, ok := v.(map[string]any); ok {
				res = append(res, sub)
			}
		}
	}
	for _, k := range schemaMapKeywords {
		named, _ := s[k].(map[string]any)
		for _, v := range named {
			if sub, ok := v.(map[string]any); ok {
				res = append(res, sub)
			}
		}
	}
	return res
}

// withNull adds the null type that OpenAPI 3.0 nullable stands for
func withNull(t any) any {
	switch t := t.(type) {
	case string:
		return []any{t, "null"}
	case []any:
		if slices.Contains(t, any("null")) {
			return t
		}
		return append(t, "null")
	default:
		return t
	}
}

type exclusiveBoundArgs struct {
	exclusive string
	inclusive string
}

// exclusiveBound turns an OpenAPI 3.0 Boolean exclusive bound into the 2020-12 numeric form
func exclusiveBound(s map[string]any, args exclusiveBoundArgs) {
	flag, ok := s[args.exclusive].(bool)
	if !ok {
		return
	}
	delete(s, args.exclusive)
	if bound, ok := s[args.inclusive]; flag && ok {
		s[args.exclusive] = bound
		delete(s, args.inclusive)
	}
}
