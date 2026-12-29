package mcp_test

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/mcp"
)

var (
	//go:embed testdata/customer-service-openapi.yaml
	customerServiceOpenAPI string

	//go:embed testdata/order-service-openapi.yaml
	orderServiceOpenAPI string

	//go:embed testdata/dependency-service-openapi.yaml.tmpl
	dependencyServiceOpenAPI string

	//go:embed testdata/dependency-request.yaml.tmpl
	dependencyRequest string

	//go:embed testdata/registered-customer-step.json
	registeredCustomerStep []byte
)

func TestAnalyzeServiceSpec(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_service_spec", map[string]any{
		"name":      "customer-service",
		"spec_text": customerServiceOpenAPI,
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)
	assert.Equal(t, "customer-service", payload["service_name"])

	summary := payload["summary"].(map[string]any)
	assert.Equal(t, float64(1), summary["operations"])
	assert.NotContains(t, summary, "recommended_steps")
}

func TestAnalyzeServiceLandscape(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_service_landscape", map[string]any{
		"services": []map[string]any{
			{"name": "customer-service", "spec_text": customerServiceOpenAPI},
			{"name": "order-service", "spec_text": orderServiceOpenAPI},
		},
		"include_registered": false,
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)

	relationships := payload["relationships"].([]any)
	assert.NotEmpty(t, relationships)

	missing := payload["missing_attributes"].([]any)
	assert.NotEmpty(t, missing)
	for _, item := range missing {
		attr := item.(map[string]any)
		assert.NotEmpty(t, attr["service"])
		assert.NotEmpty(t, attr["step_id"])
		assert.NotEmpty(t, attr["attribute"])
	}
}

func TestLandscapeConflicts(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	for _, field := range []string{"status", "reference"} {
		customer := strings.ReplaceAll(customerServiceOpenAPI, "customerId", field)
		order := strings.ReplaceAll(orderServiceOpenAPI, "customerId", field)
		for _, choice := range []string{"ask", "auto"} {
			text := callToolText(t, c, "analyze_service_landscape", map[string]any{
				"include_registered": false,
				"attribute_names":    choice,
				"services": []map[string]any{
					{"spec_text": customer},
					{"spec_text": order},
				},
			})
			var payload struct {
				Relationships []any `json:"relationships"`
				Missing       []struct {
					Name string `json:"attribute"`
				} `json:"missing_attributes"`
				Attributes []struct {
					Name    string `json:"name"`
					Options []any  `json:"name_conflict"`
				} `json:"attributes"`
				Ambiguities []string `json:"ambiguities"`
			}
			assert.NoError(t, json.Unmarshal([]byte(text), &payload))
			var missing []string
			for _, attr := range payload.Missing {
				missing = append(missing, attr.Name)
			}
			options := 0
			if choice == "ask" {
				options = 2
				assert.Empty(t, payload.Relationships)
				assert.Contains(t, missing, field)
			} else {
				assert.Len(t, payload.Relationships, 1)
				assert.NotContains(t, missing, field)
				assert.Contains(t, payload.Ambiguities, "attribute "+field+
					" is shared by different resources, so confirm it means the same value")
			}
			var names []string
			for _, attr := range payload.Attributes {
				names = append(names, attr.Name)
				if attr.Name == field {
					assert.Len(t, attr.Options, options)
				}
			}
			assert.Contains(t, names, field)
		}
	}
}

func TestLandscapeDependencies(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	customer := dependencyService(dependencyServiceArgs{
		resource: "customers",
		output:   "{type: object, properties: {email: {type: string}}}",
	})
	order := dependencyService(dependencyServiceArgs{
		resource:    "orders",
		input:       "email",
		inputSchema: "{type: integer}",
		output:      "{}",
	})
	mail := dependencyService(dependencyServiceArgs{
		resource: "messages",
		input:    "customerEmail",
		output:   "{}",
	})
	orderMail := dependencyService(dependencyServiceArgs{
		resource:    "messages",
		input:       "orderEmail",
		inputSchema: "{type: integer}",
		output:      "{}",
	})
	list := dependencyService(dependencyServiceArgs{
		resource: "orders",
		output:   "{type: array, items: {type: string}}",
	})
	audit := dependencyService(dependencyServiceArgs{
		resource:    "audits",
		input:       "orders",
		inputSchema: "{type: array, items: {type: string}}",
		output:      "{}",
	})
	charge := dependencyService(dependencyServiceArgs{
		resource: "charges",
		input:    "chargeAmount",
		output:   "{type: object, properties: {amount: {type: integer}}}",
	})
	purchase := dependencyService(dependencyServiceArgs{
		resource:    "purchases",
		input:       "amount",
		inputSchema: "{type: integer}",
		output:      "{}",
	})
	signup := dependencyService(dependencyServiceArgs{
		resource: "signups",
		output:   "{type: object, properties: {email: {type: string}}}",
	})
	profile := dependencyService(dependencyServiceArgs{
		resource:    "profiles",
		input:       "email",
		inputSchema: "{type: string, format: email}",
		output:      "{type: object, properties: {email: {type: string}}}",
	})
	notice := dependencyService(dependencyServiceArgs{
		resource: "notices",
		input:    "email",
		output:   "{}",
	})
	registered := map[string]any{
		"http": map[string]any{"invoke": map[string]any{
			"endpoint": "https://shop/orders",
			"method":   "POST",
		}},
		"attributes": map[string]any{"orders": map[string]any{"role": "output"}},
	}
	create := dependencyService(dependencyServiceArgs{
		resource: "customers",
		output:   "{type: object, properties: {customerId: {type: string}}}",
	})
	place := dependencyService(dependencyServiceArgs{
		resource: "orders",
		input:    "customerId",
		output:   "{}",
	})
	producer := map[string]any{"customers": map[string]any{
		"http": map[string]any{"invoke": map[string]any{
			"endpoint": "https://shop/customers",
			"method":   "POST",
		}},
		"attributes": map[string]any{"customerId": map[string]any{"role": "output"}},
	}}
	consumer := map[string]any{"orders": map[string]any{
		"http": map[string]any{"invoke": map[string]any{
			"endpoint": "https://shop/orders",
			"method":   "POST",
		}},
		"attributes": map[string]any{"customerId": map[string]any{"role": "required"}},
	}}
	for _, tc := range []struct {
		name      string
		services  []map[string]any
		existing  map[string]any
		mode      string
		links     []string
		missing   []string
		conflicts []string
	}{
		{
			name:     "a new consumer follows the registered spelling of a re-ingested output",
			services: []map[string]any{create, place},
			existing: producer,
			links:    []string{"orders:customerId"},
		},
		{
			name:     "a consumer alone finds the registered output by its service spelling",
			services: []map[string]any{place},
			existing: producer,
			links:    []string{"orders:customerId"},
		},
		{
			name:     "a new producer preserves a re-ingested consumer's service spelling",
			services: []map[string]any{place, create},
			existing: consumer,
			links:    []string{"orders:customerId"},
		},
		{
			name:     "a producer alone finds the registered consumer by its service spelling",
			services: []map[string]any{create},
			existing: consumer,
			links:    []string{"orders:customerId"},
		},
		{
			name:     "qualified normalizes the service spelling on both sides",
			services: []map[string]any{create, place},
			existing: producer,
			mode:     "qualified",
			links:    []string{"orders:customer_id"},
		},
		{
			name:      "a qualified consumer keeps both links and exposes the schema conflict",
			conflicts: []string{"customer_email"},
			services:  []map[string]any{customer, order, mail},
			links:     []string{"orders:customer_email", "messages:customer_email"},
		},
		{
			name:      "a consumer cannot rename another consumer away from its producer",
			services:  []map[string]any{customer, order, orderMail},
			links:     []string{"orders:email"},
			missing:   []string{"order_email"},
			conflicts: []string{"email"},
		},
		{
			name:     "a collection satisfies its consumer",
			services: []map[string]any{list, audit},
			links:    []string{"audits:orders"},
		},
		{
			name:     "a qualified collection satisfies its consumer",
			services: []map[string]any{list, audit},
			mode:     "qualified",
			links:    []string{"audits:orders"},
		},
		{
			name:     "a registered collection satisfies its consumer",
			services: []map[string]any{audit},
			existing: map[string]any{"orders": registered},
			links:    []string{"audits:orders"},
		},
		{
			name:     "a replaced provider appears only once",
			services: []map[string]any{list, audit},
			existing: map[string]any{"legacy": registered},
			links:    []string{"audits:orders"},
		},
		{
			name:     "a removed output stops satisfying consumers",
			services: []map[string]any{order, audit},
			existing: map[string]any{"orders": registered},
			missing:  []string{"email", "orders"},
		},
		{
			name:      "an echo with another schema keeps the links",
			services:  []map[string]any{signup, profile, notice},
			links:     []string{"profiles:email", "notices:email"},
			conflicts: []string{"email"},
		},
		{
			name:     "different input and output fields are not echoes",
			services: []map[string]any{charge, purchase},
			links:    []string{"purchases:amount"},
			missing:  []string{"charge_amount"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{
				"include_registered": false,
				"services":           tc.services,
				"attribute_names":    tc.mode,
			}
			if tc.existing != nil {
				args["existing_steps"] = tc.existing
			}
			text := callToolText(t, c, "analyze_service_landscape", args)
			var payload struct {
				Attributes []struct {
					Name     string `json:"name"`
					Conflict bool   `json:"conflict"`
				} `json:"attributes"`
				Relationships []struct {
					Target     string   `json:"target_step_id"`
					Attributes []string `json:"attributes"`
				} `json:"relationships"`
				Missing []struct {
					Name string `json:"attribute"`
				} `json:"missing_attributes"`
				Registered []any `json:"registered_steps"`
			}
			assert.NoError(t, json.Unmarshal([]byte(text), &payload))
			var links, missing []string
			for _, link := range payload.Relationships {
				links = append(links, link.Target+":"+strings.Join(link.Attributes, ","))
			}
			for _, attr := range payload.Missing {
				missing = append(missing, attr.Name)
			}
			var conflicts []string
			for _, attr := range payload.Attributes {
				if attr.Conflict {
					conflicts = append(conflicts, attr.Name)
				}
			}
			assert.ElementsMatch(t, tc.conflicts, conflicts)
			assert.ElementsMatch(t, tc.links, links)
			assert.ElementsMatch(t, tc.missing, missing)
			assert.Len(t, payload.Registered, len(tc.existing))
		})
	}
}

func TestLandscapeEcho(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	order := strings.ReplaceAll(
		orderServiceOpenAPI, "required: [id]\n                properties:",
		"required: [id]\n                properties:\n                  customerId: {type: string}",
	)
	assert.NotEqual(t, orderServiceOpenAPI, order)
	text := callToolText(t, c, "analyze_service_landscape", map[string]any{
		"include_registered": false,
		"services": []map[string]any{
			{"spec_text": customerServiceOpenAPI},
			{"spec_text": order},
		},
	})
	var payload struct {
		Relationships []struct {
			Attributes []string `json:"attributes"`
		} `json:"relationships"`
	}
	assert.NoError(t, json.Unmarshal([]byte(text), &payload))
	if assert.Len(t, payload.Relationships, 1) {
		assert.Equal(t, []string{"customer_id"}, payload.Relationships[0].Attributes)
	}
	assert.Contains(t, text, `"echo":true`)
}

func TestRegisteredNameConflict(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	order := strings.ReplaceAll(orderServiceOpenAPI, "customerId", "reference")
	text := callToolText(t, c, "analyze_service_landscape", map[string]any{
		"include_registered": false,
		"attribute_names":    "ask",
		"services":           []map[string]any{{"spec_text": order}},
		"existing_steps": map[string]any{
			"lookup": map[string]any{
				"attributes": map[string]any{
					"reference": map[string]any{"role": "output"},
				},
			},
		},
	})
	var payload struct {
		Relationships []any `json:"relationships"`
		Missing       []struct {
			Name string `json:"attribute"`
		} `json:"missing_attributes"`
	}
	assert.NoError(t, json.Unmarshal([]byte(text), &payload))
	assert.Empty(t, payload.Relationships)
	var missing []string
	for _, attr := range payload.Missing {
		missing = append(missing, attr.Name)
	}
	assert.Contains(t, missing, "reference")
	assert.Contains(t, text, `"suggested_name":"order_reference"`)
}

func TestAttributeNamesChoice(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	services := []map[string]any{{"name": "order-service", "spec_text": orderServiceOpenAPI}}
	for naming, name := range map[string]string{
		"auto":      `"name":"items"`,
		"qualified": `"name":"order_items"`,
		"ask":       `"name":"items"`,
	} {
		assert.Contains(t, callToolText(t, c, "analyze_service_landscape", map[string]any{
			"services":           services,
			"include_registered": false,
			"attribute_names":    naming,
		}), name)
		assert.Contains(t, callToolText(t, c, "analyze_service_spec", map[string]any{
			"spec_text":          orderServiceOpenAPI,
			"include_registered": false,
			"attribute_names":    naming,
		}), name)
	}
	assert.Contains(t, callToolErrorText(t, c, "analyze_openapi_contract", map[string]any{
		"spec_text":          orderServiceOpenAPI,
		"include_registered": false,
		"attribute_names":    "urn",
	}), "attribute_names must be auto, qualified, or ask")
}

func TestGenerateStepImplScript(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "generate_step_impl", map[string]any{
		"language": "go",
		"step": map[string]any{
			"id":   "normalize-customer-age",
			"name": "Normalize Customer Age",
			"type": "script",
			"script": map[string]any{
				"language": "lua",
				"source":   "return {customer_age = customer_age}",
			},
			"attributes": map[string]any{
				"customer_age":        map[string]any{"role": "required"},
				"target_customer_age": map[string]any{"role": "output"},
			},
		},
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)
	assert.Equal(t, "script", payload["step_type"])
	assert.Equal(t, []any{"customer_age"}, payload["inputs"])
	assert.Equal(t, []any{"target_customer_age"}, payload["outputs"])

	code := payload["code"].(string)
	assert.Contains(t, code, "json.Unmarshal")
	assertFormattedGo(t, code)
	assert.Contains(t, code, "Register")
}

func TestGenerateStepImplService(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "generate_step_impl", map[string]any{
		"language": "go",
		"step": map[string]any{
			"id":   "lookup-user",
			"name": "Lookup User",
			"type": "service",
			"http": map[string]any{
				"invoke": map[string]any{
					"endpoint": "http://users/{user_id}",
					"method":   "GET",
					"mode":     "async",
				},
			},
		},
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)
	assert.Equal(t, "service", payload["step_type"])
	assert.Equal(t, "async", payload["action_mode"])

	code := payload["code"].(string)
	registration := payload["registration"].(map[string]any)
	invoke := registration["http"].(map[string]any)["invoke"].(map[string]any)
	assert.Equal(t, "GET", invoke["method"])
	assert.Equal(t, "async", invoke["mode"])
	assert.Contains(t, code, "Register")
}

func TestRegisteredServiceLandscape(t *testing.T) {
	hc := &http.Client{
		Transport: roundTripperFunc(
			func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/engine/steps" || r.Method != http.MethodGet {
					return jsonResponse(http.StatusNotFound, []byte(`{"error":"not found"}`)), nil
				}
				return jsonResponse(http.StatusOK, registeredCustomerStep), nil
			},
		),
	}
	c := newClient(t, mcp.NewServer("http://example", hc))
	text := callToolText(t, c, "analyze_service_landscape", map[string]any{
		"services": []map[string]any{{"name": "order-service", "spec_text": orderServiceOpenAPI}},
	})

	var payload map[string]any
	err := json.Unmarshal([]byte(text), &payload)
	assert.NoError(t, err)
	assert.Equal(t, []any{
		map[string]any{
			"id":       "lookup-customer-by-email",
			"name":     "Lookup Customer By Email",
			"source":   "existing",
			"required": []any{"customer_email"},
			"outputs":  []any{"customer_id"},
		},
	}, payload["registered_steps"])
}

func TestServiceAnalysisRejects(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	for tool, args := range map[string]map[string]any{
		"analyze_service_spec":      {"spec_text": "openapi: ["},
		"analyze_service_landscape": {"services": []map[string]any{}},
		"generate_step_impl":        {"language": "go"},
	} {
		assert.True(t, callToolFails(t, c, tool, args))
	}
	assert.True(t, callToolFails(t, c, "analyze_service_landscape", map[string]any{
		"services":           []map[string]any{{"spec_text": "openapi: ["}},
		"include_registered": false,
	}))
	assert.True(t, callToolFails(t, c, "generate_step_impl", map[string]any{
		"language": "rust",
		"step":     map[string]any{"id": "s"},
	}))
}

func TestUntitledServiceLandscape(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "analyze_service_landscape", map[string]any{
		"services": []map[string]any{{
			"spec_text": "openapi: 3.0.3\ninfo: {title: \" \", version: \"1\"}\npaths: {}\n",
		}},
		"include_registered": false,
	})

	var payload struct {
		Services []struct {
			Name string `json:"name"`
		} `json:"services"`
	}
	assert.NoError(t, json.Unmarshal([]byte(text), &payload))
	assert.Equal(t, "service", payload.Services[0].Name)
}

func TestGenerateStepImplPythonScript(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolText(t, c, "generate_step_impl", map[string]any{
		"language": "python",
		"step": map[string]any{
			"id":     "tally",
			"name":   "tally",
			"type":   "script",
			"script": map[string]any{"language": "argyll", "source": "{}"},
			"attributes": map[string]any{
				"count": map[string]any{"role": "output"},
			},
		},
	})

	var payload map[string]any
	assert.NoError(t, json.Unmarshal([]byte(text), &payload))
	assert.Equal(t, "tally", payload["step_name"])
	assert.Equal(t, "script", payload["step_type"])
	registration := payload["registration"].(map[string]any)
	assert.Equal(t, "argyll", registration["script"].(map[string]any)["language"])
}

func TestGenerateStepImplLanguage(t *testing.T) {
	c := newClient(t, mcp.NewServer("http://example", nil))
	text := callToolErrorText(t, c, "generate_step_impl", map[string]any{
		"language": "python",
		"step": map[string]any{
			"id": "tally", "name": "tally", "type": "script",
			"script": map[string]any{"source": "elapsed"},
		},
	})
	assert.Contains(t, text, "script_language must be lua or argyll")
}

type dependencyServiceArgs struct {
	resource    string
	input       string
	inputSchema string
	output      string
}

func dependencyService(args dependencyServiceArgs) map[string]any {
	request := ""
	if args.inputSchema == "" {
		args.inputSchema = "{type: string}"
	}
	if args.input != "" {
		request = fmt.Sprintf(dependencyRequest, args.input, args.inputSchema)
	}
	return map[string]any{
		"spec_text": fmt.Sprintf(dependencyServiceOpenAPI, args.resource, request, args.output),
	}
}
