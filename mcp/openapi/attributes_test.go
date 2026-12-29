package openapi_test

import (
	_ "embed"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi"
)

//go:embed testdata/shipments-openapi.yaml
var shipmentsSpec string

func TestSchemaListOrder(t *testing.T) {
	newOperation := func(id api.StepID, required, enum []any) openapi.Operation {
		return openapi.Operation{
			ID: id,
			Inputs: []openapi.Arg{{
				Name: "parcel",
				JSONSchema: map[string]any{
					"type":     []any{"object", "null"},
					"required": required,
					"properties": map[string]any{
						"size": map[string]any{"enum": enum},
					},
				},
			}},
		}
	}
	first := newOperation("a", []any{"size", "weight"}, []any{"s", "m", nil, 1, "1"})
	second := newOperation("b", []any{"weight", "size"}, []any{"1", 1, nil, "m", "s"})
	second.Inputs[0].JSONSchema["type"] = []any{"null", "object"}
	attrs := openapi.CollectAttributes([]openapi.Operation{first, second}, nil)
	if assert.Len(t, attrs, 1) {
		assert.False(t, attrs[0].Conflict)
	}
	assert.Equal(t, []any{"size", "weight"}, first.Inputs[0].JSONSchema["required"])

	other := newOperation("c", []any{"size"}, []any{"s", "m", nil, 1, "1"})
	attrs = openapi.CollectAttributes([]openapi.Operation{first, other}, nil)
	assert.True(t, attrs[0].Conflict)
}

func TestAnalyzeContractAttributes(t *testing.T) {
	registered := map[api.Name]any{
		"order_ref": map[string]any{"type": "string", "title": "Order"},
		"tracking":  map[string]any{"type": "integer"},
		"notes":     true,
		"unrelated": map[string]any{"type": "string"},
	}
	res, err := openapi.AnalyzeContract(
		openapi.ContractInput{SpecText: shipmentsSpec}, nil, registered, nil,
	)
	if !assert.NoError(t, err) {
		return
	}
	names := make([]api.Name, len(res.Attributes))
	attrs := map[api.Name]openapi.Attribute{}
	for i, attr := range res.Attributes {
		names[i] = attr.Name
		attrs[attr.Name] = attr
	}
	assert.Equal(t, []api.Name{"notes", "order_ref", "parcel", "tracking", "weight"}, names)
	assert.Contains(t, res.LLMHandoff, `"attributes":[`)

	order := attrs["order_ref"]
	assert.False(t, order.Conflict)
	assert.Equal(t, registered["order_ref"], order.Registered)
	if assert.Len(t, order.Candidates, 1) {
		assert.ElementsMatch(t,
			[]api.StepID{"create-shipment", "create-return"}, order.Candidates[0].Operations)
	}

	assert.True(t, attrs["weight"].Conflict)
	assert.Len(t, attrs["weight"].Candidates, 2)
	assert.True(t, attrs["parcel"].Conflict)

	assert.True(t, attrs["tracking"].Conflict)
	assert.Equal(t, []openapi.SchemaCandidate{{
		JSONSchema: map[string]any{"type": "string"},
		Operations: []api.StepID{"create-shipment"},
	}}, attrs["tracking"].Candidates)

	assert.False(t, attrs["notes"].Conflict)
	assert.Empty(t, attrs["notes"].Candidates)
}
