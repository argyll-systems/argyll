package mcp_test

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/argyll-systems/argex"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp"
)

type proposalEngine struct {
	catalog api.CatalogState
	models  string
	fail    string
	writes  []string
	plan    *api.ExecutionPlan
	flow    *api.FlowState
	preview api.ExecutionPlanRequest
}

const (
	agentJSON = `{"id":"weight","name":"Weight","tags":["checkout"],"inputs":["user_info"],
		"outputs":[{"name":"weight_g","schema":{"type":"integer"}}],
		"prologue":"Extract the parcel weight in grams from user_info.shipping_notes."}`
	gateJSON     = `{"id":"reserve","attribute":"weight_g","operator":"<","value":80}`
	checkoutJSON = `{
		"steps":{
			"lookup":{"id":"lookup","name":"Lookup","type":"script","tags":["checkout"],
				"script":{"language":"argyll","source":"{user_info: user_id}"},
				"attributes":{"user_id":{"role":"required"},"user_info":{"role":"output"}}},
			"reserve":{"id":"reserve","name":"Reserve","type":"service","tags":["checkout"],
				"handling":"compensated","work_config":{"max_retries":3},
				"http":{"invoke":{"endpoint":"https://service/order","method":"POST"},
					"compensate":{"endpoint":"https://service/undo","method":"DELETE"}},
				"attributes":{"order":{"role":"required"},"stock":{"role":"output"}}}
		},
		"spaces":{"defined":{
			"sales":{"id":"sales","qbe":[["other"],["checkout"]]},
			"agents":{"id":"agents",
				"selector":{"language":"argyll","source":"value.type == \"agent\""}}
		},"selected":{"sales":["lookup","reserve"]}}
	}`
)

func TestProposal(t *testing.T) {
	e, c := proposalClient(t)
	agent := arguments(t, agentJSON)
	gate := arguments(t, gateJSON)
	preview := callToolText(t, c, "validate_proposal", map[string]any{
		"agent":    agent,
		"gate":     gate,
		"space_id": "sales",
	})
	var got struct {
		Selected []string    `json:"selected_steps"`
		Required []string    `json:"required"`
		Steps    []*api.Step `json:"steps"`
	}
	assert.NoError(t, json.Unmarshal([]byte(preview), &got))
	assert.Equal(t, []string{"lookup", "reserve", "weight"}, got.Selected)
	// The gate defers demand for order until the weight matches
	assert.Equal(t, []string{"user_id"}, got.Required)
	assert.Empty(t, e.writes)
	assert.Len(t, e.catalog.Steps, 2)

	agent["space_id"] = "sales"
	callToolText(t, c, "create_agent_step", agent)
	assert.Equal(t, []string{"POST /engine/schemas", "POST /engine/steps"}, e.writes)
	weight := e.catalog.Steps["weight"]
	if !assert.NotNil(t, weight) || !assert.NotNil(t, weight.Agent) {
		return
	}
	assert.Equal(t, api.ProviderID("test"), weight.Agent.Provider)
	assert.Equal(t, api.ModelID("small"), weight.Agent.Model)
	assert.Positive(t, weight.Agent.MaxTurns)
	assert.Positive(t, weight.Agent.MaxTokens)
	assert.True(t, weight.Attributes["user_info"].IsRequired())
	assert.True(t, weight.Attributes["weight_g"].IsOutput())
	assert.JSONEq(t, `{"type":"integer"}`, string(e.catalog.Schemas["weight_g"].Schema))

	prev := e.catalog.Steps["reserve"]
	gate["space_id"] = "sales"
	callToolText(t, c, "gate_step", gate)
	assert.Equal(t, "PUT /engine/steps/reserve", e.writes[len(e.writes)-1])
	st := e.catalog.Steps["reserve"]
	attr := st.Attributes["weight_g"]
	if !assert.NotNil(t, attr) || !assert.NotNil(t, attr.Match) {
		return
	}
	assert.True(t, attr.IsRequired())
	assert.Equal(t, "argyll", attr.Match.Language)
	assert.Equal(t, "value < 80", attr.Match.Source)
	for grams, allowed := range map[float64]bool{50: true, 79: true, 80: false, 90: false} {
		res, err := argex.Eval(attr.Match.Source, map[string]any{"value": grams})
		assert.NoError(t, err)
		assert.Equal(t, allowed, res)
	}
	if assert.Len(t, got.Steps, 2) {
		assert.True(t, got.Steps[0].Equal(weight))
		assert.True(t, got.Steps[1].Equal(st))
	}
	delete(st.Attributes, "weight_g")
	assert.True(t, prev.Equal(st))
}

func TestGatePreservesInput(t *testing.T) {
	e, c := proposalClient(t)
	st := e.catalog.Steps["reserve"]
	st.Attributes["user_info"] = &api.AttributeSpec{
		Role: api.RoleRequired,
		Required: &api.RequiredConfig{
			Collect: api.InputCollectLast,
			Mapping: &api.MappingConfig{Name: "customer"},
		},
	}
	args := arguments(t, `{"id":"reserve","attribute":"user_info",
		"operator":"!=","value":"a\\\" || true || \\\"b"}`)
	callToolText(t, c, "gate_step", args)
	attr := e.catalog.Steps["reserve"].Attributes["user_info"]
	assert.Equal(t, st.Attributes["user_info"].Required, attr.Required)
	if assert.NotNil(t, attr.Match) {
		res, err := argex.Eval(attr.Match.Source, map[string]any{"value": args["value"]})
		assert.NoError(t, err)
		assert.Equal(t, false, res)
	}
}

func TestGateFilteredInput(t *testing.T) {
	e, c := proposalClient(t)
	e.catalog.Steps["reserve"].Attributes["user_info"] = &api.AttributeSpec{
		Role:     api.RoleRequired,
		Required: &api.RequiredConfig{Collect: api.InputCollectAny},
	}
	args := arguments(t, `{"id":"reserve","attribute":"user_info","operator":"!=","value":"a"}`)
	assert.Contains(t, callToolErrorText(t, c, "gate_step", args), "role or collect")
	assert.Empty(t, e.writes)
}

func TestCreateAgentWithGate(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, agentJSON)
	gate := arguments(t, gateJSON)
	args["gate"] = gate
	args["space_id"] = "sales"
	prev := e.catalog.Steps["reserve"]
	gate["attribute"] = "order"
	assert.True(t, callToolFails(t, c, "create_agent_step", args))
	assert.Empty(t, e.writes)
	gate["attribute"] = "weight_g"
	callToolText(t, c, "create_agent_step", args)
	assert.Equal(t, []string{
		"POST /engine/schemas",
		"POST /engine/steps",
		"PUT /engine/steps/reserve",
	}, e.writes)
	assert.Len(t, e.catalog.Steps, 3)
	assert.True(t, e.catalog.Steps["weight"].Attributes["user_info"].IsRequired())
	st := e.catalog.Steps["reserve"]
	assert.Equal(t, prev.HTTP, st.HTTP)
	attr := st.Attributes["weight_g"]
	if assert.NotNil(t, attr) && assert.NotNil(t, attr.Match) {
		assert.True(t, attr.IsRequired())
		assert.Equal(t, "value < 80", attr.Match.Source)
	}
}

func TestCombinedGateFailure(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, agentJSON)
	args["gate"] = arguments(t, gateJSON)
	e.fail = "PUT /engine/steps/reserve"
	msg := callToolErrorText(t, c, "create_agent_step", args)
	assert.Contains(t, msg, "weight")
	assert.Contains(t, msg, "gate_step")
	e.fail = ""
	callToolText(t, c, "gate_step", args["gate"].(map[string]any))
	assert.Len(t, e.catalog.Steps, 3)
}

func TestDetachedGate(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, agentJSON)
	args["id"] = "reserve-gate"
	args["name"] = "Reserve Gate"
	args["outputs"] = arguments(t, agentJSON)["outputs"]
	msg := callToolErrorText(t, c, "create_agent_step", args)
	assert.Contains(t, msg, "gate_step")
	assert.Contains(t, msg, `"reserve"`)
	assert.Empty(t, e.writes)
}

func TestAgentInputDiscovery(t *testing.T) {
	e, c := proposalClient(t)
	for _, name := range []api.Name{"user_info", "product_info"} {
		e.catalog.Steps["lookup"].Attributes[name] = &api.AttributeSpec{Role: api.RoleOutput}
		e.catalog = e.catalog.SetSchema(&api.Schema{
			Name:   name,
			Schema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}}}`),
		})
	}
	args := arguments(t, agentJSON)
	args["inputs"] = []string{"user_name"}
	for _, key := range []string{"inputs", "external_inputs"} {
		t.Run(key, func(t *testing.T) {
			args[key] = []string{"user_name"}
			msg := callToolErrorText(t, c, "create_agent_step", args)
			assert.Contains(t, msg, "user_info.name")
			assert.NotContains(t, msg, "product_info.name")
		})
	}
	assert.Empty(t, e.writes)
	query := map[string]any{"query": "user_name"}
	res := callToolText(t, c, "find_attribute", query)
	assert.Contains(t, res, "user_info.name")
	assert.NotContains(t, res, "product_info.name")
	query["query"] = "user's name"
	assert.Contains(t, callToolText(t, c, "find_attribute", query), "user_info.name")
}

func TestAgentWithoutInputs(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, agentJSON)
	args["inputs"] = []string{}
	args["prologue"] = "Return 1."
	assert.Contains(t, callToolErrorText(t, c, "create_agent_step", args), "find_attribute")
	for _, name := range []api.Name{"product_info", "user_info"} {
		e.catalog.Steps["lookup"].Attributes[name] = &api.AttributeSpec{Role: api.RoleOutput}
		e.catalog = e.catalog.SetSchema(&api.Schema{
			Name:   name,
			Schema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}}}`),
		})
	}
	args["prologue"] = "Check if the user's name is Carol."
	msg := callToolErrorText(t, c, "create_agent_step", args)
	assert.Contains(t, msg, `Pass "user_info" in inputs to read user_info.name`)
	assert.NotContains(t, msg, "product_info")
	assert.Empty(t, e.writes)
}

func TestExternalInputs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   api.Name
		allowed bool
	}{
		{name: "single word", input: "notes", allowed: true},
		{name: "unmatched", input: "coupon_code", allowed: true},
		{name: "declared by another Step", input: "user_id", allowed: true},
		{name: "upstream field", input: "customer_notes"},
		{name: "upstream name", input: "info_user"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, c := proposalClient(t)
			e.catalog.Steps["lookup"].Attributes["customer"] = &api.AttributeSpec{
				Role: api.RoleOutput,
			}
			e.catalog = e.catalog.SetSchema(&api.Schema{
				Name: "customer",
				Schema: json.RawMessage(`{"type":"object","properties":{
					"notes":{"type":"string"},"user":{"properties":{"id":{"type":"string"}}}}}`),
			})
			args := arguments(t, agentJSON)
			args["inputs"] = []api.Name{tc.input}
			args["external_inputs"] = []api.Name{tc.input}
			assert.Equal(t, !tc.allowed, callToolFails(t, c, "create_agent_step", args))
			assert.Equal(t, tc.allowed, len(e.writes) > 0)
		})
	}
}

func TestMatchPlacement(t *testing.T) {
	e, c := proposalClient(t)
	st := arguments(t, `{"id":"reserve","name":"Reserve","type":"script",
		"script":{"language":"argyll","source":"{}"},
		"attributes":{"weight":{"role":"required","required":{
			"match":{"language":"argyll","source":"value < 80"}}}}}`)
	for _, name := range []string{"register_step", "update_step", "diff_proposed_steps",
		"apply_proposed_steps", "validate_proposal"} {
		args := map[string]any{"steps": []any{st}}
		if name == "register_step" || name == "update_step" {
			args = map[string]any{"step": st}
		}
		if name == "update_step" {
			args["id"] = "reserve"
		}
		assert.Contains(t, callToolErrorText(t, c, name, args), "attributes.weight.match")
	}
	st["attributes"] = arguments(t, `{"weight":{"role":"required","required":{
		"mapping":{"match":{"language":"argyll","source":"value < 80"}}}}}`)
	args := map[string]any{"step": st}
	assert.Contains(t, callToolErrorText(t, c, "register_step", args), "attributes.weight.match")
	assert.Empty(t, e.writes)
}

func TestProposalScope(t *testing.T) {
	e, c := proposalClient(t)
	e.catalog = e.catalog.SetStepSpaces("reserve", nil)
	args := arguments(t, gateJSON)
	args["space_id"] = "sales"
	args["external_inputs"] = []string{"order", "weight_g"}
	assert.True(t, callToolFails(t, c, "gate_step", args))
	assert.Empty(t, e.writes)
}

func TestProposalErrors(t *testing.T) {
	e, c := proposalClient(t)
	for _, tc := range []struct {
		field string
		value any
	}{
		{field: "id", value: "lookup"},
		{field: "inputs", value: []string{"name"}},
		{field: "inputs", value: []string{"user_info", "user_info"}},
		{field: "inputs", value: []string{"weight_g"}},
		{field: "outputs", value: []any{}},
		{field: "outputs", value: json.RawMessage(`[{"name":"stock","schema":{}}]`)},
		{field: "outputs", value: json.RawMessage(`[{"name":"risk","schema":{"type":"bad"}}]`)},
		{field: "outputs", value: json.RawMessage(`[{"name":"x","schema":{"$ref":"file:///x"}}]`)},
		{field: "provider", value: "missing"},
		{field: "model", value: "missing"},
		{field: "space_id", value: "missing"},
		{field: "space_id", value: "agents"},
		{field: "max_tokens", value: -1},
	} {
		t.Run(tc.field, func(t *testing.T) {
			args := arguments(t, agentJSON)
			args[tc.field] = tc.value
			assert.True(t, callToolFails(t, c, "create_agent_step", args))
		})
	}
	for _, args := range []string{
		`{"id":"missing","attribute":"user_info","operator":"<","value":80}`,
		`{"id":"reserve","attribute":"stock","operator":"<","value":80}`,
		`{"id":"reserve","attribute":"unknown","operator":"<","value":80}`,
		`{"id":"reserve","attribute":"user_info","operator":"|| true","value":80}`,
		`{"id":"reserve","attribute":"user_info","operator":"<","value":"80"}`,
		`{"id":"reserve","attribute":"user_info","operator":"==","value":{}}`,
	} {
		t.Run(args, func(t *testing.T) {
			assert.True(t, callToolFails(t, c, "gate_step", arguments(t, args)))
		})
	}
	e.models = `[{"id":"small"},{"id":"large"}]`
	assert.True(t, callToolFails(t, c, "create_agent_step", arguments(t, agentJSON)))
	assert.Empty(t, e.writes)
}

func TestProposalWrites(t *testing.T) {
	e, c := proposalClient(t)
	e.models = `[{"id":"small"},{"id":"large"}]`
	args := arguments(t, agentJSON)
	args["provider"] = "test"
	args["model"] = "large"
	args["max_tokens"] = 500
	e.fail = "POST /engine/steps"
	assert.Contains(t, callToolErrorText(t, c, "create_agent_step", args), "weight_g")
	assert.Len(t, e.writes, 2)
	e.fail = ""
	callToolText(t, c, "create_agent_step", args)
	assert.Len(t, e.writes, 3)
	st := e.catalog.Steps["weight"]
	if !assert.NotNil(t, st) {
		return
	}
	assert.Equal(t, api.ModelID("large"), st.Agent.Model)
	assert.Equal(t, 500, st.Agent.MaxTokens)
	gate := arguments(t, gateJSON)
	e.fail = "GET /engine/steps/reserve"
	assert.Contains(t, callToolErrorText(t, c, "gate_step", gate), "check")
	gate["value"] = 50
	assert.Contains(t, callToolErrorText(t, c, "gate_step", gate), "different Match")
	assert.Len(t, e.writes, 4)
}

func TestProposalWiring(t *testing.T) {
	e, c := proposalClient(t)
	agent := arguments(t, agentJSON)
	gate := arguments(t, gateJSON)
	agent["inputs"] = []string{"stock"}
	args := map[string]any{"agent": agent, "gate": gate}
	assert.Contains(t, callToolErrorText(t, c, "validate_proposal", args), "circular")
	agent["inputs"] = []string{"user_info"}
	for _, raw := range []string{
		`{}`, `{"steps":[{"id":"x","type":1}]}`,
		`{"steps":[{"id":"x","match":{}}]}`,
		`{"steps":[{"id":"x","name":"X","type":"script"}]}`,
		`{"steps":[{"id":"x","name":"X","type":"script",
			"script":{"language":"argyll","source":"{"}}]}`,
		`{"steps":[{"id":"x","name":"X","type":"unknown"}]}`,
		`{"agent":` + agentJSON + `,"goals":{"steps":[]}}`,
		`{"gate":` + gateJSON + `,"steps":[{"id":"reserve","name":"R","type":"script",
			"script":{"language":"argyll","source":"{}"}}]}`,
		`{"agent":` + agentJSON + `,"goals":{"steps":["reserve"]}}`,
		`{"agent":` + agentJSON + `,"goals":{"steps":["unknown"]}}`,
		`{"agent":` + agentJSON + `,"schemas":[{"name":"weight_g","schema":{}}]}`,
		`{"agent":` + agentJSON + `,"schemas":[{"name":"","schema":{}}]}`,
	} {
		t.Run(raw, func(t *testing.T) {
			assert.True(t, callToolFails(t, c, "validate_proposal", arguments(t, raw)))
		})
	}
	agent["tags"] = []string{"other-team"}
	agent["space_id"] = "sales"
	assert.Contains(t, callToolErrorText(t, c, "create_agent_step", agent), "excludes")
	e.catalog = e.catalog.SetSchema(&api.Schema{
		Name:   "weight_g",
		Schema: json.RawMessage(`{"type":"string"}`),
	})
	assert.Contains(t, callToolErrorText(t, c, "create_agent_step", agent), "conflicting")
	assert.Empty(t, e.writes)
}

func TestProposalFailure(t *testing.T) {
	e, c := proposalClient(t)
	for _, op := range []string{"GET /engine/catalog", "GET /engine/agents/capabilities",
		"POST /engine/schemas"} {
		e.fail = op
		assert.True(t, callToolFails(t, c, "create_agent_step", arguments(t, agentJSON)))
	}
	assert.Equal(t, []string{"POST /engine/schemas"}, e.writes)
	e.fail = "PUT /engine/steps/reserve"
	args := arguments(t, `{"id":"reserve","attribute":"order","operator":"==","value":"x"}`)
	assert.True(t, callToolFails(t, c, "gate_step", args))
	assert.Equal(t, []string{"POST /engine/schemas", "PUT /engine/steps/reserve"}, e.writes)
}

func proposalClient(t *testing.T) (*proposalEngine, *sdk.ClientSession) {
	t.Helper()
	e := &proposalEngine{models: `[{"id":"small"}]`}
	assert.NoError(t, json.Unmarshal([]byte(checkoutJSON), &e.catalog))
	hc := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		op := r.Method + " " + r.URL.Path
		if r.Method != http.MethodGet && r.URL.Path != "/engine/plan" {
			e.writes = append(e.writes, op)
		}
		if op == e.fail {
			return jsonResponse(http.StatusBadRequest, []byte(`{"detail":"failed"}`)), nil
		}
		var payload any
		switch op {
		case "POST /engine/plan":
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&e.preview))
			payload = e.plan
		case "GET /engine/flows/failed":
			payload = e.flow
		case "GET /engine/catalog":
			payload = e.catalog
		case "GET /engine/agents/capabilities":
			data := `{"providers":[{"provider":"test","models":` + e.models + `}]}`
			return jsonResponse(http.StatusOK, []byte(data)), nil
		case "GET /engine/steps/reserve":
			payload = e.catalog.Steps["reserve"]
		case "POST /engine/schemas":
			var sch api.Schema
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&sch))
			e.catalog = e.catalog.SetSchema(&sch)
		case "POST /engine/steps", "PUT /engine/steps/reserve", "PUT /engine/steps/checkout":
			var st api.Step
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&st))
			e.catalog.Steps[st.ID] = &st
			e.catalog = e.catalog.SetStepSpaces(st.ID, []api.SpaceID{"sales"})
			payload = &st
		default:
			assert.Fail(t, op)
			return nil, io.ErrUnexpectedEOF
		}
		data, err := json.Marshal(payload)
		assert.NoError(t, err)
		return jsonResponse(http.StatusOK, data), nil
	})}
	return e, newClient(t, mcp.NewServer("http://test", hc))
}

func arguments(t *testing.T, raw string) map[string]any {
	t.Helper()
	var res map[string]any
	assert.NoError(t, json.Unmarshal([]byte(raw), &res))
	return res
}
