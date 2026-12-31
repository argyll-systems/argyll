package mcp_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

func TestFindAttribute(t *testing.T) {
	e, c := proposalClient(t)
	e.catalog = e.catalog.SetSchema(&api.Schema{
		Name: "user_info",
		Schema: json.RawMessage(`{"type":"object","properties":{
			"contact":{"$ref":"#/$defs/contact"},
			"other":{"type":"array","items":{"$ref":"#/$defs/contact"}}},
			"$defs":{"contact":{"properties":{
				"email":{"type":"string"},"self":{"$ref":"#/$defs/contact"}}}}}`),
	})
	e.catalog = e.catalog.SetSchema(&api.Schema{
		Name:   "other_email",
		Schema: json.RawMessage(`{"type":"string"}`),
	})
	e.catalog.Steps["reserve"].Attributes["user_info"] = &api.AttributeSpec{Role: api.RoleOptional}
	args := map[string]any{"query": "EMAIL", "space_id": "sales"}
	assert.JSONEq(t,
		`{"attributes":[{"name":"user_info","typed":true,"providers":["lookup"],
		"consumers":["reserve"],"paths":["user_info.contact.email","user_info.other[].email"]}]}`,
		callToolText(t, c, "find_attribute", args))
	delete(args, "space_id")
	assert.Contains(t, callToolText(t, c, "find_attribute", args), "other_email")
	args["query"] = "order"
	assert.Contains(t, callToolText(t, c, "find_attribute", args), `"typed":false`)
	args["query"] = " "
	assert.True(t, callToolFails(t, c, "find_attribute", args))
	assert.Empty(t, e.writes)
}

func TestImpact(t *testing.T) {
	e, c := proposalClient(t)
	steps := e.catalog.Steps
	steps["reserve"].Attributes["user_info"] = &api.AttributeSpec{Role: api.RoleRequired}
	steps["other"] = steps["lookup"].Copy()
	steps["other"].ID = "other"
	steps["checkout"] = &api.Step{
		ID:   "checkout",
		Flow: &api.FlowConfig{Goals: api.Goals{Steps: []api.StepID{"reserve"}}},
	}
	e.catalog.Feeds = api.Feeds{
		"inventory": {ID: "inventory", Attributes: []api.Name{"stock"}},
	}
	steps["lookup"].Attributes = api.Set(steps["lookup"].Attributes, "recent", &api.AttributeSpec{
		Role: api.RoleFeed,
		Feed: &api.FeedConfig{ID: "inventory"},
	})
	steps["lookup"].Attributes["also_recent"] = steps["lookup"].Attributes["recent"]
	args := map[string]any{"id": "lookup"}
	res := arguments(t, callToolText(t, c, "assess_impact", args))
	assert.Equal(t, []any{"checkout", "reserve"}, res["potentially_affected"])
	assert.Equal(t, []any{"inventory"}, res["feeds"])
	assert.Len(t, res["dependencies"], 3)
	edges, err := json.Marshal(res["dependencies"])
	assert.NoError(t, err)
	assert.Contains(t, string(edges), `"other_providers":["other"]`)
	assert.Contains(t, string(edges), `"goal":true`)
	assert.Contains(t, string(edges), `"feed":"inventory"`)
	args["space_id"] = "sales"
	assert.NotContains(t, callToolText(t, c, "assess_impact", args), "other_providers")
	args["id"] = "checkout"
	assert.True(t, callToolFails(t, c, "assess_impact", args))
	assert.Empty(t, e.writes)
}
