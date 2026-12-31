package mcp_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProposalSchemas(t *testing.T) {
	e, c := proposalClient(t)
	for _, tc := range []struct {
		schemaType string
		attribute  string
		valid      bool
	}{
		{
			schemaType: "integer",
			attribute:  `"const","const":{"value":"1"}`,
			valid:      true,
		},
		{
			schemaType: "integer",
			attribute:  `"const","const":{"value":"true"}`,
		},
		{
			schemaType: "null",
			attribute:  `"optional","optional":{"collect":"all","default":"[]"}`,
			valid:      true,
		},
		{
			schemaType: "integer",
			attribute:  `"optional","optional":{"collect":"all","default":"[false]"}`,
		},
		{
			schemaType: "integer",
			attribute:  `"optional","optional":{"collect":"some","default":"2"}`,
		},
	} {
		st := arguments(t, `{"id":"check","name":"Check","type":"script",
			"script":{"language":"argyll","source":"{}"},
			"attributes":{"input":{"role":`+tc.attribute+`}}}`)
		args := map[string]any{
			"steps": []any{st},
			"schemas": []any{map[string]any{
				"name": "input", "schema": map[string]string{"type": tc.schemaType},
			}},
		}
		assert.Equal(t, !tc.valid, callToolFails(t, c, "validate_proposal", args))
	}
	for _, tc := range []struct {
		schemaType string
		source     string
		valid      bool
	}{
		{schemaType: "string", source: "value < 80"},
		{schemaType: "object", source: "value < 80"},
		{schemaType: "boolean", source: "value == true", valid: true},
		{schemaType: "array", source: "value < 80"},
		{schemaType: "null", source: "value < 80"},
		{schemaType: "number", source: "value + 80"},
		{schemaType: "integer", source: "value +"},
		{schemaType: "integer", source: "value < 80", valid: true},
	} {
		t.Run(tc.schemaType, func(t *testing.T) {
			st := arguments(t, `{"id":"check","name":"Check","type":"script",
				"script":{"language":"argyll","source":"{}"},
				"attributes":{"input":{"role":"required",
					"match":{"language":"argyll","source":"`+tc.source+`"}}}}`)
			args := map[string]any{
				"steps":           []any{st},
				"external_inputs": []string{"input"},
				"schemas": []any{map[string]any{
					"name": "input", "schema": map[string]string{"type": tc.schemaType},
				}},
			}
			assert.Equal(t, !tc.valid, callToolFails(t, c, "validate_proposal", args))
		})
	}
	assert.Empty(t, e.writes)
}
