package mcp_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

func TestExplainPlan(t *testing.T) {
	e, c := proposalClient(t)
	e.plan = &api.ExecutionPlan{}
	assert.NoError(t, json.Unmarshal([]byte(`{
		"steps":{
			"reserve":{"id":"reserve","attributes":{
				"order":{"role":"required"},"currency":{"role":"optional"},
				"risk":{"role":"required","match":{"language":"argyll","source":"value < 80"}},
				"region":{"role":"required"}}},
			"score":{"id":"score"}
		},
		"attributes":{"risk":{"providers":["score"],"consumers":["reserve"]}},
		"init":{"region":["north"]},"required":["order","region"],
		"excluded":{"blocked":{"held":["flag"]},"missing":{"alt":["address"]},
			"satisfied":{"load":["region"]}}}`), e.plan))
	args := arguments(t, `{"goals":{"steps":["reserve"]},"init":{"region":["north"]}}`)
	res := arguments(t, callToolText(t, c, "explain_plan", args))
	assert.Equal(t, []any{"order"}, res["missing_inputs"])
	assert.NotNil(t, res["wiring"])
	assert.Equal(t, api.InitArgs{"region": {"north"}}, e.preview.Init)
	for id, reason := range map[string]string{
		"reserve": "Goal set", "score": "dependency", "held": "blocked",
		"alt": "omitted", "load": "supplied", "lookup": "outside the selected Goal",
	} {
		t.Run(id, func(t *testing.T) {
			args["step_id"] = id
			result := arguments(t, callToolText(t, c, "explain_plan", args))
			assert.Contains(t, result["reason"], reason)
		})
	}
	args["step_id"] = "reserve"
	text := callToolText(t, c, "explain_plan", args)
	assert.Contains(t, text, "init overrides")
	assert.Contains(t, text, `"providers":["score"]`)
	assert.Contains(t, text, `"match"`)
	assert.Contains(t, text, `"risk":"pending"`)
	e.plan.Init["risk"] = []any{float64(80)}
	assert.Contains(t, callToolText(t, c, "explain_plan", args), `"risk":"closed"`)
	e.plan.Init["risk"] = []any{float64(50)}
	assert.Contains(t, callToolText(t, c, "explain_plan", args), `"risk":"open"`)
	attr := e.plan.Steps["reserve"].Attributes["risk"]
	attr.Role = api.RoleFeed
	attr.Feed = &api.FeedConfig{ID: "recent"}
	e.plan.FeedValues = api.FeedValues{"recent": float64(90)}
	assert.Contains(t, callToolText(t, c, "explain_plan", args), `"risk":"closed"`)
	attr.Match.Source = "("
	assert.Contains(t, callToolText(t, c, "explain_plan", args), "evaluation error")
	args["step_id"] = "lookup"
	args["space_id"] = "agents"
	assert.Contains(t, callToolText(t, c, "explain_plan", args), "outside the selected Space")
	args["step_id"] = "unknown"
	assert.True(t, callToolFails(t, c, "explain_plan", args))
	assert.Empty(t, e.writes)
}

func TestExplainFailure(t *testing.T) {
	e, c := proposalClient(t)
	e.flow = &api.FlowState{}
	assert.NoError(t, json.Unmarshal([]byte(`{
		"id":"failed","status":"failed","error":"no remaining goals",
		"plan":{"attributes":{"risk":{"providers":["score"]}}},
		"executions":{
			"lookup":{"status":"completed","work_items":{"ok":{"status":"succeeded"}}},
			"score":{"status":"failed","inputs":{"secret":"private"},
				"work_items":{"token":{"status":"failed","retry_count":3,"error":"timeout"}}},
			"reserve":{"status":"failed","unsatisfied":["risk"]},
			"later":{"status":"skipped","error":"unused"}
		}}`), e.flow))
	args := map[string]any{"id": "failed"}
	text := callToolText(t, c, "explain_failure", args)
	for _, expected := range []string{"timeout", "unused", "no remaining goals",
		`"retries":3`, `"providers":{"risk":["score"]}`} {
		assert.Contains(t, text, expected)
	}
	for _, ignored := range []string{"private", "lookup", "token"} {
		assert.NotContains(t, text, ignored)
	}
	args["id"] = ""
	assert.True(t, callToolFails(t, c, "explain_failure", args))
	assert.Empty(t, e.writes)
}

func TestConditions(t *testing.T) {
	e, c := proposalClient(t)
	e.catalog.Steps["reserve"].Attributes["order"].Match = &api.ScriptConfig{
		Language: "argyll",
		Source:   "value < 80",
	}
	for _, raw := range []string{
		`{"id":"reserve","attribute":"order"}`,
		`{"condition":{"language":"argyll","source":"value < 80"}}`,
		`{"operator":"<","value":80}`,
	} {
		t.Run(raw, func(t *testing.T) {
			args := arguments(t, raw)
			args["candidates"] = []float64{50, 79.99, 80, 90}
			res := arguments(t, callToolText(t, c, "test_condition", args))
			assert.Equal(t, []any{true, true, false, false}, res["matches"])
		})
	}
	for _, raw := range []string{
		`{"candidates":[]}`,
		`{"candidates":[1],"operator":"<","value":"1"}`,
		`{"candidates":[1],"id":"reserve","attribute":"absent"}`,
		`{"candidates":[1],"id":"reserve","operator":"==","value":1}`,
		`{"candidates":[1],"condition":{"language":"argyll","source":"value"}}`,
		`{"candidates":[1],"condition":{"language":"argyll","source":"("}}`,
		`{"candidates":[1],"condition":{"language":"lua","source":"return true"}}`,
		`{"candidates":[1],"operator":"==","condition":{"language":"argyll","source":"true"}}`,
	} {
		t.Run(raw, func(t *testing.T) {
			assert.True(t, callToolFails(t, c, "test_condition", arguments(t, raw)))
		})
	}
	assert.Empty(t, e.writes)
}
