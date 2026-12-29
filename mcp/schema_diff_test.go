package mcp_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp"
)

type (
	schemaEngine struct {
		fail   string
		writes []string
		bodies []map[string]any
	}

	schemaPayload struct {
		Schemas []struct {
			Name     string   `json:"name"`
			Action   string   `json:"action"`
			Affected []string `json:"affected_steps"`
			Blocked  bool     `json:"blocked"`
		} `json:"schemas"`
		Applied        []map[string]any `json:"applied_schemas"`
		Skipped        []map[string]any `json:"skipped_schemas"`
		Failed         map[string]any   `json:"failed_schema"`
		Pending        []map[string]any `json:"pending_schemas"`
		PendingSteps   []map[string]any `json:"pending_steps"`
		Untyped        []string         `json:"untyped_attributes"`
		SkippedSteps   []map[string]any `json:"skipped_steps"`
		AppliedSteps   []map[string]any `json:"applied_steps"`
		FailedStep     map[string]any   `json:"failed_step"`
		VerifiedStatus string           `json:"verification_status"`
	}
)

const (
	typedSteps = `{"steps":[
		{"id":"ship","name":"Ship","attributes":{"order_ref":{"role":"required"}}},
		{"id":"audit","name":"Audit","attributes":{
			"order_ref":{"role":"required"},"total":{"role":"required"}}}
	],"count":2}`

	typedSchemas = `{"schemas":[
		{"name":"region","schema":{"type":"string"}},
		{"name":"total","schema":{"type":"number"}}
	],"count":2}`
)

func TestDiffProposedSchemas(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", &http.Client{Transport: &schemaEngine{}}))
	text := callToolText(t, c, "diff_proposed_steps", map[string]any{
		"steps": []any{newShipStep()},
		"schemas": []any{
			newSchema("total", "integer"),
			newSchema("region", "string"),
			newSchema("order_ref", "string"),
			newSchema("tracking", "string"),
		},
	})
	var payload schemaPayload
	assert.NoError(t, json.Unmarshal([]byte(text), &payload))
	assert.Equal(t, []string{"notes"}, payload.Untyped)
	if !assert.Len(t, payload.Schemas, 4) {
		return
	}

	order := payload.Schemas[0]
	assert.Equal(t, "order_ref", order.Name)
	assert.Equal(t, "create", order.Action)
	assert.Equal(t, []string{"audit"}, order.Affected)
	assert.True(t, order.Blocked)

	assert.Equal(t, "region", payload.Schemas[1].Name)
	assert.Equal(t, "skip", payload.Schemas[1].Action)

	assert.Equal(t, "total", payload.Schemas[2].Name)
	assert.Equal(t, "update", payload.Schemas[2].Action)
	assert.True(t, payload.Schemas[2].Blocked)

	assert.Equal(t, "tracking", payload.Schemas[3].Name)
	assert.Equal(t, "create", payload.Schemas[3].Action)
	assert.False(t, payload.Schemas[3].Blocked)
}

func TestApplyProposedSchemas(t *testing.T) {
	order := newSchema("order_ref", "string")
	order["existing_steps"] = []string{"ship", "audit"}
	total := newSchema("total", "integer")
	total["existing_steps"] = []string{"audit"}
	args := map[string]any{
		"steps":   []any{newShipStep()},
		"schemas": []any{total, order, newSchema("region", "string"), newSchema("a/b", "string")},
	}

	t.Run("writes schemas before steps", func(t *testing.T) {
		eng := &schemaEngine{}
		c := newClient(t, mcp.NewServer("http://example", &http.Client{Transport: eng}))
		text := callToolText(t, c, "apply_proposed_steps", args)
		var payload schemaPayload
		assert.NoError(t, json.Unmarshal([]byte(text), &payload))
		assert.Equal(t, []string{
			"POST /engine/schemas",
			"POST /engine/schemas",
			"PUT /engine/schemas/total",
			"PUT /engine/steps/ship",
		}, eng.writes)
		assert.Equal(t, map[string]any{
			"name":   "order_ref",
			"schema": map[string]any{"type": "string"},
		}, eng.bodies[1])
		assert.Len(t, payload.Applied, 3)
		if assert.Len(t, payload.Skipped, 1) {
			assert.Equal(t, "region", payload.Skipped[0]["name"])
		}
		assert.Equal(t, []string{"notes", "tracking"}, payload.Untyped)
	})

	t.Run("stops at a rejected schema", func(t *testing.T) {
		eng := &schemaEngine{fail: `"name":"order_ref"`}
		c := newClient(t, mcp.NewServer("http://example", &http.Client{Transport: eng}))
		text := callToolErrorText(t, c, "apply_proposed_steps", args)
		var payload schemaPayload
		assert.NoError(t, json.Unmarshal([]byte(text), &payload))
		assert.Len(t, eng.writes, 2)
		assert.Len(t, payload.Applied, 1)
		assert.Equal(t, "order_ref", payload.Failed["name"])
		assert.Len(t, payload.Pending, 2)
		assert.Len(t, payload.PendingSteps, 1)
		assert.Empty(t, payload.FailedStep)
		assert.Equal(t, "unknown", payload.VerifiedStatus)
	})

	t.Run("reports written schemas when a step fails", func(t *testing.T) {
		eng := &schemaEngine{fail: `"id":"ship"`}
		c := newClient(t, mcp.NewServer("http://example", &http.Client{Transport: eng}))
		text := callToolErrorText(t, c, "apply_proposed_steps", args)
		var payload schemaPayload
		assert.NoError(t, json.Unmarshal([]byte(text), &payload))
		assert.Len(t, payload.Applied, 3)
		assert.Empty(t, payload.Failed)
		assert.Equal(t, "ship", payload.FailedStep["id"])
	})
}

func TestApplySchemasSkipsUpdates(t *testing.T) {
	eng := &schemaEngine{}
	c := newClient(t, mcp.NewServer("http://example", &http.Client{Transport: eng}))
	st := newShipStep()
	delete(st["attributes"].(map[string]any), "order_ref")
	text := callToolText(t, c, "apply_proposed_steps", map[string]any{
		"steps":        []any{st},
		"schemas":      []any{newSchema("total", "integer"), newSchema("notes", "string")},
		"skip_updates": true,
	})
	var payload schemaPayload
	assert.NoError(t, json.Unmarshal([]byte(text), &payload))
	assert.Equal(t, []string{"POST /engine/schemas"}, eng.writes)
	assert.Len(t, payload.SkippedSteps, 1)
	assert.Equal(t, []string{"order_ref"}, payload.Untyped)
	if assert.Len(t, payload.Skipped, 1) {
		assert.Equal(t, "updates disabled for this apply call", payload.Skipped[0]["reason"])
	}
}

func TestSkippedStepBlocksSchema(t *testing.T) {
	eng := &schemaEngine{}
	c := newClient(t, mcp.NewServer("http://example", &http.Client{Transport: eng}))
	order := newSchema("order_ref", "string")
	order["existing_steps"] = []string{"audit"}
	args := map[string]any{
		"steps":        []any{newShipStep()},
		"schemas":      []any{order},
		"skip_updates": true,
	}
	assert.Contains(t, callToolErrorText(t, c, "apply_proposed_steps", args), `["audit" "ship"]`)
	assert.Empty(t, eng.writes)

	order["existing_steps"] = []string{"audit", "ship"}
	callToolText(t, c, "apply_proposed_steps", args)
	assert.Equal(t, []string{"POST /engine/schemas"}, eng.writes)
}

func TestProposedSchemasReject(t *testing.T) {
	stale := newSchema("tracking", "string")
	stale["existing_steps"] = []string{"audit"}
	for name, schemas := range map[string][]any{
		"declared elsewhere": {newSchema("order_ref", "string")},
		"changes a shared":   {newSchema("total", "integer")},
		"wrong steps":        {stale},
		"duplicate name":     {newSchema("notes", "string"), newSchema("notes", "number")},
		"empty name":         {newSchema("", "string")},
	} {
		t.Run(name, func(t *testing.T) {
			eng := &schemaEngine{}
			c := newClient(t, mcp.NewServer("http://example", &http.Client{Transport: eng}))
			assert.True(t, callToolFails(t, c, "apply_proposed_steps", map[string]any{
				"steps":   []any{newShipStep()},
				"schemas": schemas,
			}))
			assert.Empty(t, eng.writes)
		})
	}
}

func TestProposedSchemasLoadFailure(t *testing.T) {
	for name, resp := range map[string]string{
		"engine failure": "",
		"not an object":  `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			hc := &http.Client{Transport: roundTripperFunc(
				func(r *http.Request) (*http.Response, error) {
					if r.URL.Path != "/engine/schemas" {
						return jsonResponse(http.StatusOK, []byte(typedSteps)), nil
					}
					if resp == "" {
						return jsonResponse(http.StatusInternalServerError, []byte(`{}`)), nil
					}
					return jsonResponse(http.StatusOK, []byte(resp)), nil
				},
			)}
			c := newClient(t, mcp.NewServer("http://example", hc))
			assert.True(t, callToolFails(t, c, "diff_proposed_steps", map[string]any{
				"steps": []any{newShipStep()},
			}))
		})
	}
}

func TestLandscapeAttributes(t *testing.T) {
	registered := `{"schemas":[{"name":"customer_id","schema":{"type":"integer"}}],"count":1}`
	hc := &http.Client{Transport: roundTripperFunc(
		func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/engine/schemas" {
				return jsonResponse(http.StatusOK, []byte(registered)), nil
			}
			return jsonResponse(http.StatusOK, []byte(`{"steps":[]}`)), nil
		},
	)}
	c := newClient(t, mcp.NewServer("http://example", hc))
	text := callToolText(t, c, "analyze_service_landscape", map[string]any{
		"services": []map[string]any{
			{"name": "customer-service", "spec_text": customerServiceOpenAPI},
			{"name": "order-service", "spec_text": orderServiceOpenAPI},
		},
	})
	var payload struct {
		Attributes []struct {
			Name       string         `json:"name"`
			Registered map[string]any `json:"registered"`
			Candidates []struct {
				Operations []string `json:"operations"`
			} `json:"candidates"`
			Conflict bool `json:"conflict"`
		} `json:"attributes"`
		Warnings []string `json:"warnings"`
	}
	assert.NoError(t, json.Unmarshal([]byte(text), &payload))
	assert.Empty(t, payload.Warnings)
	found := false
	for _, attr := range payload.Attributes {
		if attr.Name != "customer_id" {
			continue
		}
		found = true
		assert.True(t, attr.Conflict)
		assert.Equal(t, map[string]any{"type": "integer"}, attr.Registered)
		if assert.Len(t, attr.Candidates, 1) {
			assert.ElementsMatch(t,
				[]string{"lookup-customer-by-email", "create-order"},
				attr.Candidates[0].Operations)
		}
	}
	assert.True(t, found)
}

func (e *schemaEngine) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodGet {
		if r.URL.Path == "/engine/schemas" {
			return jsonResponse(http.StatusOK, []byte(typedSchemas)), nil
		}
		return jsonResponse(http.StatusOK, []byte(typedSteps)), nil
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, err
	}
	write := r.Method + " " + r.URL.EscapedPath()
	e.writes = append(e.writes, write)
	e.bodies = append(e.bodies, body)
	if e.fail != "" && strings.Contains(string(data), e.fail) {
		return jsonResponse(http.StatusConflict, []byte(`{"error":"conflict"}`)), nil
	}
	return jsonResponse(http.StatusOK, []byte(`{}`)), nil
}

func newShipStep() map[string]any {
	return map[string]any{
		"id":   "ship",
		"name": "Ship Order",
		"attributes": map[string]any{
			"order_ref": map[string]any{"role": "required"},
			"region":    map[string]any{"role": "required"},
			"notes":     map[string]any{"role": "optional"},
			"tracking":  map[string]any{"role": "output"},
		},
	}
}

func newSchema(name api.Name, typ string) map[string]any {
	return map[string]any{
		"name":   name,
		"schema": map[string]any{"type": typ},
	}
}
