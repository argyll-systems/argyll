package mcp_test

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp"
	"github.com/argyll-systems/argyll/mcp/openapi"
)

var (
	//go:embed testdata/customer-info-openapi.yaml
	customerInfoSpec string

	//go:embed testdata/templates-openapi.yaml
	templatesSpec string

	//go:embed testdata/messages-openapi.yaml
	messagesSpec string

	//go:embed testdata/sender-openapi.yaml
	senderSpec string

	//go:embed testdata/sender-callback-openapi.yaml
	senderCallbackSpec string

	//go:embed testdata/registered-mapping-openapi.yaml
	registeredMappingSpec string
)

func TestAnalyzeOpenAPIReturnsFacts(t *testing.T) {
	sample := fixtureText(t, "customer-orders-openapi.yaml")
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_openapi_contract", map[string]any{
		"spec_text":          sample,
		"include_registered": false,
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)
	assert.Equal(t, "contract", payload["mode"])
	assert.NotContains(t, payload, "proposed_registrations")
	assert.NotContains(t, payload, "candidate_steps")
	assert.NotContains(t, payload, "recommended_steps")

	ops := payload["operations"].([]any)
	assert.NotEmpty(t, ops)
	for _, rawOp := range ops {
		op := rawOp.(map[string]any)
		inputs := op["inputs"].([]any)
		for _, rawArg := range inputs {
			arg := rawArg.(map[string]any)
			assert.NotContains(t, arg, "mapping")
		}
	}

	handoff := payload["llm_handoff_prompt"].(string)
	assert.Contains(t, handoff, "analyze_openapi_contract")
	assert.NotContains(t, handoff, "infer_openapi_steps")
}

func TestAnalyzeOpenAPIObjectResponse(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_openapi_contract", map[string]any{
		"spec_text":          customerInfoSpec,
		"include_registered": false,
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)

	ops := payload["operations"].([]any)
	outputs := ops[0].(map[string]any)["outputs"].([]any)
	names := argNames(outputs)
	assert.Contains(t, names, "customer_id")
	assert.Contains(t, names, "email_address")
	assert.Contains(t, names, "channel_preference")
	assert.NotContains(t, names, "customer")
	assert.NotContains(t, names, "get_customer_info")
}

func TestAnalyzeOpenAPIHealth(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_openapi_contract", map[string]any{
		"spec_text":          templatesSpec,
		"include_registered": false,
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)

	ops := payload["operations"].([]any)
	assert.Len(t, ops, 1)
	assert.Equal(t, "get-template", ops[0].(map[string]any)["id"])
}

func TestAnalyzeOpenAPIEndpointArgs(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_openapi_contract", map[string]any{
		"spec_text":          messagesSpec,
		"include_registered": false,
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)

	ops := payload["operations"].([]any)
	op := ops[0].(map[string]any)
	assert.Equal(t,
		"http://example.com/customers/{customerId}/messages?messageType={messageType}",
		op["endpoint"])
	inputs := op["inputs"].([]any)
	assert.Contains(t, argNames(inputs), "customer_id")
	assert.Contains(t, argNames(inputs), "message_type")
}

func TestAnalyzeOpenAPIEnumFactsDoNotCreateMatches(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_openapi_contract", map[string]any{
		"spec_text":          senderSpec,
		"include_registered": false,
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)

	ops := payload["operations"].([]any)
	inputs := ops[0].(map[string]any)["inputs"].([]any)
	found := false
	for _, raw := range inputs {
		arg := raw.(map[string]any)
		if arg["name"] != "channel_preference" {
			continue
		}
		assert.NotContains(t, arg, "match")
		assert.NotContains(t, arg, "mapping")
		schema := arg["schema"].(map[string]any)
		assert.Equal(t, []any{"sms"}, schema["enum"])
		found = true
	}
	assert.True(t, found)
}

func TestAnalyzeOpenAPIAsyncCallbackOutputs(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_openapi_contract", map[string]any{
		"spec_text":          senderCallbackSpec,
		"include_registered": false,
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)

	ops := payload["operations"].([]any)
	op := ops[0].(map[string]any)
	assert.NotContains(t, argNames(op["inputs"].([]any)), "argyll_webhook_url")
	outputs := argNames(op["outputs"].([]any))
	assert.Contains(t, outputs, "receipt_id")
	assert.Contains(t, outputs, "channel")
}

func TestAnalyzeOpenAPIRegisteredMapping(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_openapi_contract", map[string]any{
		"spec_text":          registeredMappingSpec,
		"include_registered": false,
		"existing_steps": map[string]any{
			"add-order": map[string]any{
				"http": map[string]any{"invoke": map[string]any{
					"method":   "POST",
					"endpoint": "http://shop/orders",
				}},
				"attributes": map[string]any{
					"contact": map[string]any{
						"role":     "required",
						"required": map[string]any{"mapping": map[string]any{"name": "email"}},
					},
					"remark": map[string]any{
						"role":     "optional",
						"optional": map[string]any{"mapping": map[string]any{"name": "note"}},
					},
					"price": map[string]any{
						"role":   "output",
						"output": map[string]any{"mapping": map[string]any{"name": "total"}},
					},
				},
			},
		},
	})

	var payload openapi.Result
	assert.NoError(t, json.Unmarshal([]byte(text), &payload))
	if !assert.Len(t, payload.Operations, 1) {
		return
	}
	names := map[api.Name]string{}
	op := payload.Operations[0]
	for _, arg := range slices.Concat(op.Inputs, op.Outputs) {
		names[arg.Name] = arg.Service
	}
	assert.Equal(t, map[api.Name]string{
		"contact": "email",
		"remark":  "note",
		"price":   "total",
	}, names)
}

func TestAnalyzeOpenAPIExistingSteps(t *testing.T) {
	spec := `
openapi: 3.0.3
info: {title: Empty, version: "1"}
paths: {}
`
	provided := map[string]any{
		"lookup": map[string]any{
			"name": "Lookup",
			"http": map[string]any{"invoke": map[string]any{
				"method":   "get",
				"endpoint": "http://svc/lookup",
			}},
			"attributes": map[string]any{
				"customer_id": map[string]any{"role": "required"},
				"region":      map[string]any{"role": "optional"},
				"customer":    map[string]any{"role": "output"},
				"ignored":     "not an attribute",
			},
		},
		"broken": "not a step",
	}

	for _, tc := range []struct {
		name    string
		engine  func() *http.Response
		ids     []string
		warning string
	}{
		{
			name: "merges registered steps without duplicates",
			engine: func() *http.Response {
				return jsonResponse(http.StatusOK, []byte(
					`{"steps":[{"id":"lookup","name":"Stale"},{"id":"notify"}],"count":2}`,
				))
			},
			ids: []string{"lookup", "notify"},
		},
		{
			name: "ignores a registry that is not an object",
			engine: func() *http.Response {
				return jsonResponse(http.StatusOK, []byte(`[]`))
			},
			ids: []string{"lookup"},
			warning: "could not load registered Steps from engine; analysis uses provided Steps " +
				"only",
		},
		{
			name: "falls back to provided steps when the engine fails",
			engine: func() *http.Response {
				return jsonResponse(http.StatusInternalServerError, []byte(`{}`))
			},
			ids: []string{"lookup"},
			warning: "could not load registered Steps from engine; analysis uses provided Steps " +
				"only",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hc := &http.Client{
				Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
					return tc.engine(), nil
				}),
			}
			c := newClient(t, mcp.NewServer("http://example", hc))
			text := callToolText(t, c, "analyze_openapi_contract", map[string]any{
				"spec_text":      spec,
				"existing_steps": provided,
			})

			var payload struct {
				Existing []openapi.RegisteredStep `json:"existing_steps"`
				Warnings []string                 `json:"warnings"`
			}
			assert.NoError(t, json.Unmarshal([]byte(text), &payload))
			ids := make([]string, len(payload.Existing))
			for i, st := range payload.Existing {
				ids[i] = string(st.ID)
			}
			assert.Equal(t, tc.ids, ids)
			assert.Equal(t, openapi.RegisteredStep{
				ID:       "lookup",
				Name:     "Lookup",
				Source:   "existing",
				Path:     "http://svc/lookup",
				Required: []api.Name{"customer_id"},
				Optional: []api.Name{"region"},
				Outputs:  []api.Name{"customer"},
			}, payload.Existing[0])
			if tc.warning != "" {
				assert.Contains(t, payload.Warnings, tc.warning)
			}
		})
	}
}

func argNames(args []any) []string {
	res := make([]string, 0, len(args))
	for _, raw := range args {
		arg := raw.(map[string]any)
		name, _ := arg["name"].(string)
		res = append(res, name)
	}
	return res
}
