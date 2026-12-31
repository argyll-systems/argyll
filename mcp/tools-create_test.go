package mcp_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

const (
	serviceJSON = `{"id":"charge","name":"Charge","inputs":["user_info"],
		"endpoint":"https://service/users/{user_info}/charge",
		"outputs":[{"name":"charge_id","mapping":{"name":"id"},"schema":{"type":"string"}}]}`
	flowJSON = `{"id":"checkout","name":"Checkout","inputs":["order"],
		"external_inputs":["order"],"goals":{"steps":["reserve"]},"child_space_id":"sales",
		"outputs":[{"name":"checkout_stock","mapping":{"name":"stock"},
			"schema":{"type":"integer"}}]}`
)

func TestServiceStep(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, serviceJSON)
	callToolText(t, c, "create_service_step", args)
	assert.Equal(t, []string{"POST /engine/schemas", "POST /engine/steps"}, e.writes)
	st := e.catalog.Steps["charge"]
	if !assert.NotNil(t, st) {
		return
	}
	assert.Equal(t, api.StepTypeService, st.Type)
	assert.Equal(t, "POST", st.HTTP.Invoke.Method)
	assert.Equal(t, args["endpoint"], st.HTTP.Invoke.Endpoint)
	assert.True(t, st.Attributes["user_info"].IsRequired())
	assert.Equal(t, &api.MappingConfig{Name: "id"}, st.Attributes["charge_id"].Mapping())

	args["id"] = "notify"
	args["method"] = "PUT"
	args["outputs"] = []any{}
	callToolText(t, c, "create_service_step", args)
	assert.Equal(t, "PUT", e.catalog.Steps["notify"].HTTP.Invoke.Method)
	assert.Empty(t, e.catalog.Steps["notify"].GetOutputArgs())
	assert.Len(t, e.writes, 3)
}

func TestFlowStep(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, flowJSON)
	callToolText(t, c, "create_flow_step", args)
	assert.Equal(t, []string{"POST /engine/schemas", "POST /engine/steps"}, e.writes)
	st := e.catalog.Steps["checkout"]
	if !assert.NotNil(t, st) {
		return
	}
	assert.Equal(t, api.StepTypeFlow, st.Type)
	assert.Equal(t, [][]api.StepID{{"reserve"}}, st.Flow.Goals.Sets())
	assert.Equal(t, api.SpaceID("sales"), st.Flow.SpaceID)
	assert.Equal(t, &api.MappingConfig{Name: "stock"}, st.Attributes["checkout_stock"].Mapping())

	args["id"] = "summary"
	args["outputs"] = []any{map[string]any{
		"name":   "order_summary",
		"schema": map[string]any{"type": "integer"},
		"mapping": map[string]any{"selector": map[string]any{
			"language": "argyll",
			"source":   "order_summary.stock + 1",
		}},
	}}
	callToolText(t, c, "create_flow_step", args)
	mapping := e.catalog.Steps["summary"].Attributes["order_summary"].Mapping()
	assert.Equal(t, "order_summary.stock + 1", mapping.Selector.Source)

	callToolText(t, c, "validate_proposal", arguments(t, `{"steps":[{
		"id":"echo","name":"Echo","type":"flow","flow":{"goals":{"steps":["lookup"]}},
		"attributes":{"user_id":{"role":"const","const":{"value":"\"u1\""}},
			"caller":{"role":"output","output":{"mapping":{"name":"user_id"}}}}}]}`))

	st.Attributes["receipt"] = &api.AttributeSpec{Role: api.RoleOutput}
	callToolText(t, c, "connect_steps", arguments(t,
		`{"producer_id":"lookup","consumer_id":"checkout","attribute":"user_info"}`))
}

func TestCreateErrors(t *testing.T) {
	e, c := proposalClient(t)
	for _, tc := range []struct {
		name  string
		tool  string
		args  string
		field string
		value any
		want  string
	}{
		{
			name:  "missing endpoint",
			tool:  "create_service_step",
			args:  serviceJSON,
			field: "endpoint",
			value: "",
			want:  "endpoint empty",
		},
		{
			name:  "unknown path value",
			tool:  "create_service_step",
			args:  serviceJSON,
			field: "endpoint",
			value: "https://service/{account}",
			want:  "account",
		},
		{
			name:  "unknown method",
			tool:  "create_service_step",
			args:  serviceJSON,
			field: "method",
			value: "SEND",
			want:  "HTTP method",
		},
		{
			name:  "unprovided input",
			tool:  "create_service_step",
			args:  serviceJSON,
			field: "inputs",
			value: []string{"user_info", "card"},
			want:  `no provider for "card"`,
		},
		{
			name:  "existing Step",
			tool:  "create_service_step",
			args:  serviceJSON,
			field: "id",
			value: "reserve",
			want:  "already exists",
		},
		{
			name:  "repeated input",
			tool:  "create_service_step",
			args:  serviceJSON,
			field: "inputs",
			value: []string{"user_info", "user_info"},
			want:  "duplicate input",
		},
		{
			name:  "no Goals",
			tool:  "create_flow_step",
			args:  flowJSON,
			field: "goals",
			value: map[string]any{"steps": []string{}},
			want:  "minItems",
		},
		{
			name:  "unknown Goal",
			tool:  "create_flow_step",
			args:  flowJSON,
			field: "goals",
			value: map[string]any{"steps": []string{"missing"}},
			want:  "goal step not found: missing",
		},
		{
			name:  "child input not supplied",
			tool:  "create_flow_step",
			args:  flowJSON,
			field: "inputs",
			value: []string{},
			want:  `does not supply "order"`,
		},
		{
			name:  "output the child lacks",
			tool:  "create_flow_step",
			args:  flowJSON,
			field: "outputs",
			value: []any{map[string]any{
				"name":   "receipt",
				"schema": map[string]any{"type": "string"},
			}},
			want: `["order" "stock"]`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := arguments(t, tc.args)
			args[tc.field] = tc.value
			assert.Contains(t, callToolErrorText(t, c, tc.tool, args), tc.want)
		})
	}
	assert.Empty(t, e.writes)
}
