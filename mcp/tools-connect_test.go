package mcp_test

import (
	"encoding/json"
	"testing"

	"github.com/argyll-systems/argex"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

func TestConnectSteps(t *testing.T) {
	e, c := proposalClient(t)
	st := e.catalog.Steps["reserve"]
	st.Attributes["email"] = &api.AttributeSpec{
		Role: api.RoleOptional,
		Optional: &api.OptionalConfig{
			Default: `"unknown"`,
			Mapping: &api.MappingConfig{Name: "recipient"},
		},
	}
	args := arguments(t, connectJSON)
	args["input"] = "email"
	args["field"] = "contact.email"
	args["space_id"] = "sales"
	callToolText(t, c, "connect_steps", args)
	updated := e.catalog.Steps["reserve"]
	assert.Equal(t, st.HTTP, updated.HTTP)
	assert.Equal(t, st.Attributes["order"], updated.Attributes["order"])
	assert.NotContains(t, updated.Attributes, api.Name("email"))
	attr := updated.Attributes["user_info"]
	if !assert.NotNil(t, attr) || !assert.NotNil(t, attr.Mapping()) {
		return
	}
	assert.True(t, attr.IsOptional())
	assert.Equal(t, `"unknown"`, attr.OptionalDefault())
	assert.Equal(t, "recipient", attr.Mapping().Name)
	src := attr.Mapping().Selector.Source
	assert.Equal(t, "recipient.contact.email", src)
	v, err := argex.Eval(src, arguments(t, `{"recipient":{"contact":{"email":"a@b.test"}}}`))
	assert.NoError(t, err)
	assert.Equal(t, "a@b.test", v)
	assert.True(t, callToolFails(t, c, "connect_steps", args))
	delete(args, "input")
	assert.True(t, callToolFails(t, c, "connect_steps", args))
	assert.Len(t, e.writes, 1)
}

func TestAddInput(t *testing.T) {
	e, c := proposalClient(t)
	args := arguments(t, connectJSON)
	args["input"] = "customer"
	callToolText(t, c, "connect_steps", args)
	st := e.catalog.Steps["reserve"]
	assert.Equal(t, "customer", st.Attributes["user_info"].Mapping().Name)
	assert.True(t, st.Attributes["user_info"].IsRequired())
	assert.Equal(t, []string{"PUT /engine/steps/reserve"}, e.writes)
}

func TestConnectTypedField(t *testing.T) {
	e, c := proposalClient(t)
	e.catalog = e.catalog.SetSchema(&api.Schema{
		Name: "user_info",
		Schema: json.RawMessage(`{"type":"object","properties":{"contact":{"$ref":"#/$defs/info"}},
			"$defs":{"info":{"type":"object","additionalProperties":false,
				"properties":{"email":{"type":"string"}}}}}`),
	})
	args := arguments(t, connectJSON)
	for _, path := range []string{"contact.emali", "contact.email.extra"} {
		args["field"] = path
		assert.True(t, callToolFails(t, c, "connect_steps", args))
	}
	assert.Empty(t, e.writes)
	args["field"] = "contact.email"
	callToolText(t, c, "connect_steps", args)
	assert.Len(t, e.writes, 1)
}
