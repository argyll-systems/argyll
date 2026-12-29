package openapi_test

import (
	_ "embed"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi"
)

var (
	//go:embed testdata/nodes-openapi.yaml
	nodesSpec string

	//go:embed testdata/nested-reference-openapi.yaml
	nestedReferenceSpec string
)

func TestJSONSchema(t *testing.T) {
	res, err := openapi.AnalyzeContract(openapi.ContractInput{SpecText: catalogSpec}, nil, nil, nil)
	if !assert.NoError(t, err) {
		return
	}
	ops := map[api.StepID]openapi.Operation{}
	for _, op := range res.Operations {
		ops[op.ID] = op
	}

	// Each value carries a JSON Schema ready to register for its Attribute
	inventory := ops["create-inventory"]
	assert.Nil(t, inventory.Inputs[0].JSONSchema)
	assert.Equal(t, map[string]any{
		"type":     "object",
		"required": []any{"carrier"},
		"properties": map[string]any{
			"carrier": map[string]any{"type": "string", "enum": []any{"ups", "dhl"}},
		},
	}, inventory.Inputs[1].JSONSchema)
	assert.Equal(t,
		map[string]any{"type": "string", "enum": []any{"open", "closed"}},
		ops["get-address"].Outputs[1].JSONSchema)
	assert.Equal(t, map[string]any{
		"type":  "array",
		"items": map[string]any{"type": "object"},
	}, ops["search-companies"].Outputs[0].JSONSchema)
}

func TestNestedSchemaReference(t *testing.T) {
	res, err := openapi.AnalyzeContract(
		openapi.ContractInput{SpecText: nestedReferenceSpec}, nil, nil, nil,
	)
	if !assert.NoError(t, err) || !assert.Len(t, res.Operations[0].Outputs, 1) {
		return
	}
	c := jsonschema.NewCompiler()
	assert.NoError(t, c.AddResource("urn:detail", res.Operations[0].Outputs[0].JSONSchema))
	schema, err := c.Compile("urn:detail")
	if assert.NoError(t, err) {
		assert.NoError(t, schema.Validate(map[string]any{"code": float64(1)}))
		assert.Error(t, schema.Validate(map[string]any{"code": "one"}))
	}
}

func TestJSONSchemaConversion(t *testing.T) {
	res, err := openapi.AnalyzeContract(openapi.ContractInput{SpecText: nodesSpec}, nil, nil, nil)
	if !assert.NoError(t, err) || !assert.Len(t, res.Operations, 1) {
		return
	}
	op := res.Operations[0]
	assert.Equal(t,
		map[string]any{"type": "integer", "minimum": float64(1)}, op.Inputs[0].JSONSchema)

	// Nullable becomes a null type, and OpenAPI-only keywords drop out
	outputs := map[api.Name]openapi.Arg{}
	for _, arg := range op.Outputs {
		outputs[arg.Name] = arg
	}
	assert.Equal(t, map[string]any{
		"type":      []any{"string", "null"},
		"maxLength": float64(20),
	}, outputs["label"].JSONSchema)
	assert.Equal(t, map[string]any{
		"type":             "number",
		"exclusiveMinimum": float64(0),
	}, outputs["weight"].JSONSchema)

	// A recursive component stays a reference into $defs
	parent := outputs["parent"].JSONSchema
	props, _ := parent["properties"].(map[string]any)
	assert.Equal(t, map[string]any{"$ref": "#/$defs/Node"}, props["parent"])
	defs, _ := parent["$defs"].(map[string]any)
	node, _ := defs["Node"].(map[string]any)
	nodeProps, _ := node["properties"].(map[string]any)
	assert.Equal(t, map[string]any{"$ref": "#/$defs/Node"}, nodeProps["parent"])

	// Nonempty arrays and closed objects keep their constraints
	assert.Equal(t, map[string]any{
		"type":     "array",
		"minItems": float64(1),
		"items":    map[string]any{"type": "string"},
	}, outputs["tags"].JSONSchema)
	assert.Equal(t, map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           map[string]any{"city": map[string]any{"type": "string"}},
	}, outputs["address"].JSONSchema)

	// Each document compiles on its own as JSON Schema 2020-12
	for name, arg := range outputs {
		c := jsonschema.NewCompiler()
		c.DefaultDraft(jsonschema.Draft2020)
		assert.NoError(t, c.AddResource("urn:"+string(name), arg.JSONSchema))
		_, err := c.Compile("urn:" + string(name))
		assert.NoError(t, err)
	}
}
