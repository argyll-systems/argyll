package mcp_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/argyll-systems/argex"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp"
)

const (
	connectJSON = `{"producer_id":"lookup","consumer_id":"reserve","attribute":"user_info"}`
	scriptJSON  = `{"id":"calculate","name":"Calculate","inputs":["price","count"],
		"external_inputs":["price","count"],"language":"argyll","source":"{total: price * count}",
		"outputs":[{"name":"total","schema":{"type":"number"}}]}`
	cloneJSON = `{"source_id":"reserve","id":"copy","name":"Copy"}`
)

func TestConfigureRetry(t *testing.T) {
	e, c := proposalClient(t)
	st := e.catalog.Steps["reserve"]
	st.WorkConfig.Parallelism = 4
	args := arguments(t, `{"id":"reserve","max_retries":5,"backoff_type":"exponential",
		"init_backoff":250,"max_backoff":4000}`)
	callToolText(t, c, "configure_retry", args)
	cfg := e.catalog.Steps["reserve"].WorkConfig
	assert.Equal(t, 5, cfg.MaxRetries)
	assert.Equal(t, "exponential", cfg.BackoffType)
	assert.Equal(t, int64(250), cfg.InitBackoff)
	assert.Equal(t, int64(4000), cfg.MaxBackoff)
	assert.Equal(t, 4, cfg.Parallelism)
	callToolText(t, c, "configure_retry", map[string]any{"id": "reserve", "max_retries": -1})
	updated := e.catalog.Steps["reserve"]
	assert.Equal(t, -1, updated.WorkConfig.MaxRetries)
	assert.Equal(t, cfg.BackoffType, updated.WorkConfig.BackoffType)
	assert.Equal(t, st.HTTP, updated.HTTP)
	assert.Len(t, e.writes, 2)
}

func TestConcurrentStepEdits(t *testing.T) {
	var other *sdk.ClientSession
	gate := arguments(t, gateJSON)
	hc := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/engine/catalog" {
			if other != nil {
				c := other
				other = nil
				assert.Contains(t, callToolErrorText(t, c, "gate_step", gate), "being edited")
			}
			return jsonResponse(http.StatusOK, []byte(checkoutJSON)), nil
		}
		return jsonResponse(http.StatusOK, []byte(`{}`)), nil
	})}
	s := mcp.NewServer("http://test", hc)
	c := newClient(t, s)
	other = newClient(t, s)
	args := arguments(t, `{"id":"reserve","max_retries":2}`)
	callToolText(t, c, "configure_retry", args)
	assert.Nil(t, other)
	callToolText(t, c, "configure_retry", args)
}

func TestFallback(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, `{"primary_steps":["reserve"],"fallback_steps":["lookup"]}`)
	e.plan = &api.ExecutionPlan{Steps: e.catalog.Steps}
	res := arguments(t, callToolText(t, c, "set_fallback", args))
	assert.Equal(t, false, res["saved"])
	assert.Equal(t, [][]api.StepID{{"reserve"}, {"lookup"}}, e.preview.Goals.Sets())
	assert.Empty(t, e.writes)
	st := &api.Step{
		ID:   "checkout",
		Name: "Checkout",
		Type: api.StepTypeFlow,
		Flow: &api.FlowConfig{
			Goals:   api.Goals{Steps: []api.StepID{"reserve"}},
			SpaceID: "sales",
		},
		Attributes: api.AttributeSpecs{
			"order":   {Role: api.RoleRequired},
			"user_id": {Role: api.RoleRequired},
		},
	}
	e.catalog.Steps[st.ID] = st
	delete(args, "primary_steps")
	args["id"] = "checkout"
	delete(st.Attributes, "user_id")
	assert.Contains(t, callToolErrorText(t, c, "set_fallback", args), "user_id")
	assert.Empty(t, e.writes)
	st.Attributes["user_id"] = &api.AttributeSpec{Role: api.RoleRequired}
	callToolText(t, c, "set_fallback", args)
	saved := e.catalog.Steps["checkout"].Flow
	assert.Equal(t, e.preview.Goals.Sets(), saved.Goals.Sets())
	assert.Equal(t, api.SpaceID("sales"), saved.SpaceID)
	assert.True(t, callToolFails(t, c, "set_fallback", args))
	args["fallback_steps"] = []string{"unknown"}
	assert.True(t, callToolFails(t, c, "set_fallback", args))
	assert.Equal(t, []string{"PUT /engine/steps/checkout"}, e.writes)
}

func TestCloneStep(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, cloneJSON)
	args["endpoint"] = "https://example.com/stock"
	args["description"] = "Reserve elsewhere"
	args["tags"] = []string{"warehouse"}
	callToolText(t, c, "clone_step", args)
	src := e.catalog.Steps["reserve"]
	st := e.catalog.Steps["copy"]
	if !assert.NotNil(t, st) {
		return
	}
	assert.Equal(t, "Reserve elsewhere", st.Description)
	assert.Equal(t, api.Tags{"warehouse"}, st.Tags)
	assert.Equal(t, "https://example.com/stock", st.HTTP.Invoke.Endpoint)
	assert.Equal(t, "https://service/order", src.HTTP.Invoke.Endpoint)
	assert.Equal(t, src.HTTP.Compensate, st.HTTP.Compensate)
	assert.Equal(t, src.Attributes, st.Attributes)
	assert.Equal(t, src.WorkConfig, st.WorkConfig)
	assert.True(t, callToolFails(t, c, "clone_step", args))
	assert.Equal(t, []string{"POST /engine/steps"}, e.writes)
}

func TestScriptStep(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, scriptJSON)
	callToolText(t, c, "create_script_step", args)
	assert.Equal(t, []string{"POST /engine/schemas", "POST /engine/steps"}, e.writes)
	st := e.catalog.Steps["calculate"]
	if !assert.NotNil(t, st) {
		return
	}
	assert.Equal(t, api.StepTypeScript, st.Type)
	assert.True(t, st.Attributes["price"].IsRequired())
	assert.True(t, st.Attributes["total"].IsOutput())
	v, err := argex.Eval(st.Script.Source, arguments(t, `{"price":10,"count":3}`))
	assert.NoError(t, err)
	raw, err := json.Marshal(v)
	assert.NoError(t, err)
	assert.JSONEq(t, `{"total":30}`, string(raw))
	args["id"] = "lua-total"
	args["language"] = "lua"
	args["source"] = "return {total = price * count}"
	callToolText(t, c, "create_script_step", args)
	assert.Len(t, e.writes, 3)
}

func TestEditErrors(t *testing.T) {
	e, c := proposalClient(t)
	for _, tc := range []struct {
		tool string
		args string
	}{
		{tool: "configure_retry", args: `{"id":"reserve"}`},
		{tool: "configure_retry", args: `{"id":"unknown","max_retries":5}`},
		{tool: "configure_retry", args: `{"id":"reserve","max_retries":-2}`},
		{tool: "configure_retry", args: `{"id":"reserve","backoff_type":"bad"}`},
		{tool: "configure_retry", args: `{"id":"reserve","init_backoff":30,"max_backoff":1}`},
		{tool: "set_fallback", args: `{"id":"reserve","fallback_steps":["lookup"]}`},
		{tool: "set_fallback", args: `{"primary_steps":["reserve"],"fallback_steps":[]}`},
		{tool: "set_fallback", args: `{"primary_steps":["reserve"],"fallback_steps":["reserve"]}`},
		{tool: "set_fallback", args: `{"primary_steps":["reserve"],"fallback_steps":[""]}`},
		{tool: "set_fallback", args: `{"primary_steps":["a","a"],"fallback_steps":["b"]}`},
		{tool: "set_fallback", args: `{"primary_steps":["a"],"fallback_steps":["B !"]}`},
		{tool: "clone_step", args: `{"id":"x","name":"X","source_id":"lookup","endpoint":"x"}`},
		{tool: "clone_step", args: `{"id":"x","name":"X","source_id":"reserve","prologue":"x"}`},
		{tool: "clone_step", args: `{"id":"x","name":"X","source_id":"missing"}`},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			assert.True(t, callToolFails(t, c, tc.tool, arguments(t, tc.args)))
		})
	}
	for k, v := range map[string]string{
		"attribute": "order", "producer_id": "missing", "field": "email || true", "input": "stock",
	} {
		args := arguments(t, connectJSON)
		args[k] = v
		assert.True(t, callToolFails(t, c, "connect_steps", args))
	}
	e.catalog.Steps["reserve"].Attributes["order"].Required = &api.RequiredConfig{
		Collect: api.InputCollectAll,
	}
	link := arguments(t, connectJSON)
	link["input"] = "order"
	link["field"] = "name"
	assert.True(t, callToolFails(t, c, "connect_steps", link))
	for k, v := range map[string]any{
		"source": "{", "language": "other", "outputs": []any{}, "external_inputs": []string{},
	} {
		args := arguments(t, scriptJSON)
		args[k] = v
		assert.True(t, callToolFails(t, c, "create_script_step", args))
	}
	assert.Empty(t, e.writes)
}
