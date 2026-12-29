package openapi_test

import (
	_ "embed"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi"
)

var (
	//go:embed testdata/catalog-openapi.yaml
	catalogSpec string

	//go:embed testdata/orders-openapi.yaml
	ordersSpec string

	//go:embed testdata/edges-openapi.yaml
	edgeSpec string

	//go:embed testdata/duplicate-fields-openapi.yaml
	duplicateFieldsSpec string

	//go:embed testdata/path-override-openapi.yaml
	pathOverrideSpec string

	//go:embed testdata/jobs-openapi.yaml
	jobsSpec string
)

func TestAnalyzeContractNamesAndSchemas(t *testing.T) {
	res, err := openapi.AnalyzeContract(openapi.ContractInput{SpecText: catalogSpec}, nil, nil, nil)
	if !assert.NoError(t, err) {
		return
	}
	ops := map[api.StepID]openapi.Operation{}
	for _, op := range res.Operations {
		ops[op.ID] = op
	}

	// No operationId, so the ID comes from the method and path. Versions, by- segments, and
	// plurals are dropped from the entity
	byName := ops["get-v1-categories-by-name-name"]
	assert.Equal(t, "category", byName.Entity)
	assert.Equal(t, "https://catalog.example/api/v1/categories/by-name/{name}", byName.Endpoint)
	assert.Equal(t, []openapi.Arg{{
		Name:       "category",
		Type:       "object",
		JSONSchema: map[string]any{"type": "object"},
		Location:   "response",
		Confidence: "medium",
		Path:       "$",
	}}, byName.Outputs)

	// A path id names its entity, and allOf parts merge, from a vendor JSON media type
	address := ops["get-address"]
	assert.Equal(t, "address", address.Entity)
	assert.Equal(t, api.Name("address_id"), address.Inputs[0].Name)
	assert.Equal(t, "high", address.Inputs[0].Confidence)
	assert.Equal(t, "number", address.Inputs[0].Type)
	assert.Equal(t, []api.Name{"account_id", "status"}, argNames(address.Outputs))
	assert.Equal(t, "accountId", address.Outputs[0].Service)

	// An action word is skipped, and an array from any media type is the plural entity
	search := ops["search-companies"]
	assert.Equal(t, "company", search.Entity)
	assert.Equal(t, []api.Name{"companies"}, argNames(search.Outputs))
	assert.Equal(t, "array", search.Outputs[0].Type)

	// Request bodies keep nested schema facts, including enums and required fields
	inventory := ops["create-inventory"]
	assert.Equal(t, []api.Name{"notes", "shipment", "sku"}, argNames(inventory.Inputs))
	assert.Equal(t, "any", inventory.Inputs[0].Type)
	assert.Nil(t, inventory.Inputs[0].Schema)
	assert.Equal(t, &openapi.SchemaFacts{
		Type:     "object",
		Required: []string{"carrier"},
		Properties: map[string]openapi.SchemaFacts{
			"carrier": {
				Type: "string",
				Enum: []any{"ups", "dhl"},
			},
		},
	}, inventory.Inputs[1].Schema)
	assert.True(t, inventory.Inputs[2].Required)
}

func TestAnalyzeContractOperations(t *testing.T) {
	existing := []openapi.Step{{
		ID:       "place-order",
		Name:     "Place Order",
		Source:   "catalog",
		Required: []api.Name{"callback"},
	}}
	res, err := openapi.AnalyzeContract(
		openapi.ContractInput{SpecText: ordersSpec}, existing, nil, []string{"partial spec"},
	)
	if !assert.NoError(t, err) {
		return
	}
	ops := map[api.StepID]openapi.Operation{}
	for _, op := range res.Operations {
		ops[op.ID] = op
	}

	assert.Equal(t, "https://api.orders.example", res.BaseURL)
	assert.Equal(t, []string{"partial spec"}, res.Warnings)
	assert.Equal(t, api.StepID("place-order"), res.ExistingSteps[0].ID)
	assert.Contains(t, res.LLMHandoff, `"existing_steps":[`)
	assert.Contains(t, res.LLMHandoff, `"operations":[`)
	assert.Contains(t, res.LLMHandoff, `"argyll_capabilities":`)
	assert.NotContains(t, res.LLMHandoff, "partial spec")
	assert.NotContains(t, ops, "get-health")

	// Path parameters join the operation's own, query parameters join the endpoint, and the
	// engine's webhook header is not an input
	update := ops["update-order"]
	assert.Equal(t, "PUT", update.Method)
	assert.Equal(t,
		"https://api.orders.example/orders/{orderId}?notify={notify}", update.Endpoint)
	assert.Equal(t, []api.Name{"notify", "order_id", "status"}, argNames(update.Inputs))
	assert.Empty(t, update.Outputs)
	assert.Equal(t, "DELETE", ops["delete-order"].Method)

	// An async operation's callback body supplies its outputs
	place := ops["place-order"]
	assert.Equal(t, []api.Name{"receipt_id"}, argNames(place.Outputs))
	assert.Equal(t, map[string]any{"type": "string"}, place.Outputs[0].JSONSchema)

	// Without an entity, names fall back to the service field and are flagged
	lookup := ops["lookup"]
	assert.Empty(t, lookup.Entity)
	assert.Equal(t, "low", lookup.Inputs[0].Confidence)
	assert.Contains(t,
		res.Ambiguities, "could not confidently identify a canonical entity from path /v1/{code}")
	assert.Contains(t,
		res.Ambiguities, "low-confidence canonical input name for service field code")
}

func TestDistinctQueryFields(t *testing.T) {
	res, err := openapi.AnalyzeContract(
		openapi.ContractInput{SpecText: duplicateFieldsSpec}, nil, nil, nil,
	)
	if !assert.NoError(t, err) {
		return
	}
	inputs := res.Operations[0].Inputs
	if !assert.Len(t, inputs, 3) {
		return
	}
	assert.Equal(t, "customer-id", inputs[0].Service)
	assert.Equal(t, "customerId", inputs[1].Service)
	assert.Equal(t, "customer_id", inputs[2].Service)
	for _, arg := range inputs {
		assert.True(t, arg.Ambiguous)
	}
	assert.NotEmpty(t, res.Attributes[0].NameConflict)
	assert.True(t, res.Attributes[0].Conflict)
}

func TestOperationOverridesPathParameter(t *testing.T) {
	res, err := openapi.AnalyzeContract(
		openapi.ContractInput{SpecText: pathOverrideSpec}, nil, nil, nil,
	)
	if assert.NoError(t, err) && assert.Len(t, res.Operations[0].Inputs, 1) {
		arg := res.Operations[0].Inputs[0]
		assert.False(t, arg.Required)
		assert.Empty(t, arg.Schema.Enum)
		assert.Equal(t, map[string]any{"type": "string"}, arg.JSONSchema)
	}
}

func TestRepeatableOutputs(t *testing.T) {
	for range 20 {
		res, err := openapi.AnalyzeContract(
			openapi.ContractInput{SpecText: jobsSpec}, nil, nil, nil,
		)
		if !assert.NoError(t, err) || !assert.Len(t, res.Operations, 2) {
			return
		}
		ops := map[api.StepID]openapi.Operation{}
		for _, op := range res.Operations {
			ops[op.ID] = op
		}
		job := ops["start-job"].Outputs
		if !assert.Equal(t, []api.Name{"reason", "status", "status"}, argNames(job)) {
			return
		}
		assert.Equal(t, map[string]any{"type": "integer"}, job[1].JSONSchema)
		assert.Equal(t, map[string]any{"type": "string"}, job[2].JSONSchema)
		assert.Equal(t, []api.Name{"total"}, argNames(ops["add-report"].Outputs))

		var conflicts []api.Name
		for _, attr := range res.Attributes {
			if attr.Conflict {
				conflicts = append(conflicts, attr.Name)
			}
		}
		assert.Equal(t, []api.Name{"status"}, conflicts)
	}
}

func TestAnalyzeContractEdges(t *testing.T) {
	res, err := openapi.AnalyzeContract(openapi.ContractInput{SpecText: edgeSpec}, nil, nil, nil)
	if !assert.NoError(t, err) {
		return
	}
	ops := map[api.StepID]openapi.Operation{}
	for _, op := range res.Operations {
		ops[op.ID] = op
	}

	// Query arguments sort by name and extend a path that already has a query
	assert.Equal(t, "/search?mode=full&page={page}&term={term}", ops["search"].Endpoint)

	// Version and action segments are skipped when naming an id's entity
	assert.Equal(t, api.Name("account_id"), ops["get-account"].Inputs[0].Name)
	assert.Equal(t, api.Name("ticket_id"), ops["find-ticket"].Inputs[0].Name)
	assert.Equal(t, []api.Name{"id", "order_id"}, argNames(ops["get-any"].Inputs))

	assert.Equal(t, []api.Name{"status"}, argNames(ops["list-statuses"].Outputs))
	assert.Empty(t, ops["add-note"].Inputs)
	assert.Empty(t, ops["add-note"].Outputs)
	assert.True(t, ops["add-part"].Inputs[0].Required)
}

func TestAnalyzeContractSpecMap(t *testing.T) {
	spec := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   "Mapped",
			"version": "1",
		},
		"paths": map[string]any{},
	}
	res, err := openapi.AnalyzeContract(openapi.ContractInput{Spec: spec}, nil, nil, nil)
	assert.NoError(t, err)
	assert.Equal(t, "Mapped", res.Info.Title)
	assert.Empty(t, res.BaseURL)
}

func TestAnalyzeContractRejects(t *testing.T) {
	for _, spec := range []string{
		"",
		"openapi: [",
		"openapi: 3.0.3\npaths: {}\n",
	} {
		_, err := openapi.AnalyzeContract(openapi.ContractInput{SpecText: spec}, nil, nil, nil)
		assert.ErrorIs(t, err, openapi.ErrInvalidParams)
	}

	spec := map[string]any{"openapi": math.Inf(1)}
	_, err := openapi.AnalyzeContract(openapi.ContractInput{Spec: spec}, nil, nil, nil)
	assert.ErrorIs(t, err, openapi.ErrInvalidParams)
}

func argNames(args []openapi.Arg) []api.Name {
	res := make([]api.Name, len(args))
	for i, a := range args {
		res[i] = a.Name
	}
	return res
}
