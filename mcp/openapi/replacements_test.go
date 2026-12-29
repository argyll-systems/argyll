package openapi_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi"
)

const (
	getOrderOp   = "GET get-order /orders/{id} > total"
	orderV2Op    = "add-order /v2/orders customerId > id"
	getOrderV2Op = "GET get-order /v2/orders/{id} > total"
	shipmentOp   = "ship /shipments orderId > tracking"
)

func TestReplacedEndpoint(t *testing.T) {
	doc := newDocument("add-order /orders > total")
	doc.Spec["servers"] = []any{map[string]any{"url": "http://shop/v1"}}
	st := openapi.Step{
		ID:      "place-order",
		Path:    "http://shop/v1/orders",
		Method:  "POST",
		Outputs: []api.Name{"total"},
	}
	other := st
	other.Path = "http://shop/v1/quotes"
	for want, step := range map[api.Name]openapi.Step{
		"total":       st,
		"order_total": other,
	} {
		res, err := openapi.AnalyzeContract(
			openapi.ContractInput{Document: doc}, []openapi.Step{step}, nil, nil,
		)
		if assert.NoError(t, err) {
			op := res.Operations[0]
			assert.Equal(t, []api.Name{want}, argNames(op.Outputs))
			assert.Equal(t, step.Path == st.Path, slices.Contains(op.Replaces, step.ID))
		}
	}
}

func TestGatewayServices(t *testing.T) {
	doc := newDocument("place /orders > id")
	doc.Spec["servers"] = []any{map[string]any{"url": "https://gw/shop"}}
	local := openapi.Step{
		ID:      "legacy",
		Path:    "https://gw/shop/orders",
		Method:  "POST",
		Outputs: []api.Name{"id"},
	}
	foreign := openapi.Step{
		ID:      "place",
		Path:    "https://gw/warehouse/orders",
		Method:  "POST",
		Outputs: []api.Name{"id"},
	}
	for _, path := range []string{"/orders", "/orders/{orderId}"} {
		foreign.Path = "https://gw/warehouse" + path
		res, err := openapi.AnalyzeContract(
			openapi.ContractInput{Document: doc}, []openapi.Step{local, foreign}, nil, nil,
		)
		if assert.NoError(t, err) {
			op := res.Operations[0]
			assert.Equal(t, []api.StepID{"legacy"}, op.Replaces)
			assert.Equal(t, []api.Name{"order_id"}, argNames(op.Outputs))
		}
	}
	local.ID = "place"
	local.Method = "GET"
	res, err := openapi.AnalyzeContract(
		openapi.ContractInput{Document: doc}, []openapi.Step{local}, nil, nil,
	)
	if assert.NoError(t, err) {
		assert.Equal(t, []api.StepID{"place"}, res.Operations[0].Replaces)
	}
}

func TestMovedService(t *testing.T) {
	for _, tc := range []struct {
		server     string
		registered string
	}{
		{registered: "http://orders:8080"},
		{registered: "http://gw/api"},
		{server: "http://orders/v2", registered: "http://orders/v1"},
		{server: "http://orders/api", registered: "http://orders/service/api"},
		{server: "http://orders", registered: "http://orders/base"},
		{server: "http://orders", registered: "https://orders"},
	} {
		doc := newDocument(
			"add-order /orders customerId > id", "get-order /orders/{id} > total",
			"ship /shipments orderId > tracking",
		)
		if tc.server != "" {
			doc.Spec["servers"] = []any{map[string]any{"url": tc.server}}
		}
		res, err := openapi.AnalyzeContract(openapi.ContractInput{Document: doc}, []openapi.Step{
			{
				ID:      "add-order",
				Path:    tc.registered + "/orders",
				Outputs: []api.Name{"order_id"},
			},
			{
				ID:       "fetch-order",
				Path:     tc.registered + "/orders/{order_id}",
				Required: []api.Name{"order_id"},
			},
			{
				ID:      "import-orders",
				Path:    tc.registered + "/orders",
				Method:  "PUT",
				Outputs: []api.Name{"order_id"},
			},
		}, nil, nil)
		if !assert.NoError(t, err) {
			return
		}
		for i, want := range []struct {
			args     string
			replaces []api.StepID
		}{
			{args: "customer_id > order_id", replaces: []api.StepID{"add-order"}},
			{args: "order_id > total", replaces: []api.StepID{"fetch-order"}},
			{args: "order_id > tracking"},
		} {
			op := res.Operations[i]
			assert.Equal(t, want.args, describeArgs(op.Inputs)+" > "+describeArgs(op.Outputs))
			assert.Equal(t, want.replaces, op.Replaces)
		}
		assert.Contains(t, res.LLMHandoff, `"replaces":["fetch-order"]`)
	}
}

func TestReplacementOrder(t *testing.T) {
	first := newDocument("create-a /orders > sku")
	second := newDocument("create-b /orders > total")
	registered := []openapi.Step{
		{ID: "create-a", Path: "https://gw/shared/orders"},
		{ID: "create-b", Path: "https://gw/shared/orders"},
		{ID: "unmatched", Path: "https://gw/shared/orders"},
	}
	for _, docs := range [][]openapi.Document{{first, second}, {second, first}} {
		results, err := openapi.AnalyzeLandscape(docs, registered, "")
		if !assert.NoError(t, err) || !assert.Len(t, results, 2) {
			return
		}
		for _, res := range results {
			op := res.Operations[0]
			assert.Equal(t, []api.StepID{op.ID}, op.Replaces)
			assert.Contains(t,
				op.Ambiguities, "multiple operations match registered step unmatched")
		}
	}
}

func TestExplicitService(t *testing.T) {
	shop := newDocument("place /orders > id", "GET show /orders/{id} > total")
	shop.Spec["servers"] = []any{map[string]any{"url": "https://shop.example/api"}}
	other := newDocument("receive /orders > batch", "GET fetch /orders/{orderId} > quantity")
	other.Spec["servers"] = []any{map[string]any{"url": "https://other.example/stock"}}
	registered := []openapi.Step{
		{ID: "place", Path: "https://other.example/stock/orders"},
		{ID: "legacy", Path: "https://other.example/stock/orders/{id}", Method: "GET"},
	}
	for _, docs := range [][]openapi.Document{{shop}, {shop, other}, {other, shop}} {
		results, err := openapi.AnalyzeLandscape(docs, registered, "")
		if !assert.NoError(t, err) {
			return
		}
		matches := map[api.StepID][]api.StepID{}
		for _, res := range results {
			for _, op := range res.Operations {
				matches[op.ID] = op.Replaces
			}
		}
		assert.Empty(t, matches["place"])
		assert.Empty(t, matches["show"])
		if len(docs) == 2 {
			assert.Equal(t, []api.StepID{"place"}, matches["receive"])
			assert.Equal(t, []api.StepID{"legacy"}, matches["fetch"])
		}
	}
}

func TestMethodChange(t *testing.T) {
	doc := newDocument("place /orders > id")
	doc.Spec["servers"] = []any{map[string]any{"url": "https://gw/shop"}}
	path := doc.Spec["paths"].(map[string]any)["/orders"].(map[string]any)
	path["get"] = map[string]any{
		"operationId": "list",
		"responses":   map[string]any{"200": newContent([]string{"records"})},
	}
	registered := []openapi.Step{{
		ID:     "place",
		Path:   "https://gw/shop/orders",
		Method: "GET",
	}}
	res, err := openapi.AnalyzeContract(openapi.ContractInput{Document: doc}, registered, nil, nil)
	if assert.NoError(t, err) && assert.Len(t, res.Operations, 2) {
		assert.Empty(t, res.Operations[0].Replaces)
		assert.Equal(t, []api.StepID{"place"}, res.Operations[1].Replaces)
	}
}

func TestGatewayPrefix(t *testing.T) {
	doc := newDocument("place /api/orders > id")
	registered := []openapi.Step{
		{ID: "place", Path: "http://gw/api/orders", Outputs: []api.Name{"id"}},
		{ID: "stock", Path: "http://gw/api/warehouse/orders", Outputs: []api.Name{"id"}},
	}
	res, err := openapi.AnalyzeContract(openapi.ContractInput{Document: doc}, registered, nil, nil)
	if assert.NoError(t, err) {
		assert.Equal(t, []api.StepID{"place"}, res.Operations[0].Replaces)
		assert.Equal(t, "api_order_id", describeArgs(res.Operations[0].Outputs))
		assert.NotEmpty(t, res.Ambiguities)
	}
}

func TestGatewayNeighbor(t *testing.T) {
	res, err := openapi.AnalyzeContract(openapi.ContractInput{
		Document: newDocument("add-order /orders > id"),
	}, []openapi.Step{
		{
			ID:      "add-order",
			Path:    "http://gw/orders",
			Outputs: []api.Name{"order_id"},
		},
		{
			ID:      "restock",
			Path:    "http://gw/warehouse/orders",
			Outputs: []api.Name{"order_id"},
		},
	}, nil, nil)
	if assert.NoError(t, err) {
		assert.Equal(t, []api.StepID{"add-order"}, res.Operations[0].Replaces)
		assert.Equal(t, "order_id!", describeArgs(res.Operations[0].Outputs))
	}
}

func TestGatewayConsumer(t *testing.T) {
	registered := []openapi.Step{
		{
			ID:       "get-order",
			Path:     "https://gw/orders-svc/orders/{order_id}",
			Method:   "GET",
			Required: []api.Name{"order_id"},
			Outputs:  []api.Name{"total"},
		},
		{
			ID:       "add-order",
			Path:     "https://gw/orders-svc/customers/{customer_id}/orders",
			Required: []api.Name{"customer_id"},
			Outputs:  []api.Name{"order_id"},
		},
		{
			ID:       "get-user",
			Path:     "https://gw/user-svc/users/{user_id}",
			Method:   "GET",
			Required: []api.Name{"user_id"},
		},
		{
			ID:   "ping",
			Path: "https://gw",
		},
	}
	for _, naming := range []openapi.AttributeNaming{
		openapi.NamingAuto, openapi.NamingAsk, openapi.NamingQualified,
	} {
		res, err := openapi.AnalyzeContract(openapi.ContractInput{
			Document: newService([]string{"https://gw/ship-svc"}, "ship /shipments orderId >"),
			Naming:   naming,
		}, registered, nil, nil)
		if assert.NoError(t, err) {
			assert.Equal(t, "order_id", describeArgs(res.Operations[0].Inputs))
		}
	}
}

func TestDeclaredServerEvidence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		servers  []string
		endpoint string
		sibling  string
	}{
		{
			name:     "a relative server cannot authorize a different host",
			servers:  []string{"https://gw", "/api"},
			endpoint: "https://other/orders",
		},
		{
			name:     "a relative first server cannot authorize a different host",
			servers:  []string{"/api", "https://gw"},
			endpoint: "https://other/api/orders",
		},
		{
			name:     "a registered item anchors the collection",
			servers:  []string{"https://gw"},
			endpoint: "https://gw/warehouse/orders",
			sibling:  "https://gw/orders/{order_id}",
		},
		{
			name:     "a nested collection anchors the service at its secondary server",
			servers:  []string{"https://shop", "https://gw"},
			endpoint: "https://gw/warehouse/orders",
			sibling:  "https://gw/customers/{customer_id}/orders",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registered := []openapi.Step{{
				ID:      "add-order",
				Path:    tc.endpoint,
				Outputs: []api.Name{"batch"},
			}}
			if tc.sibling != "" {
				registered = append(registered, openapi.Step{
					ID:       "read",
					Path:     tc.sibling,
					Method:   "GET",
					Required: []api.Name{"order_id"},
				})
			}
			doc := newService(tc.servers, "add-order /orders > id")
			for range 2 {
				slices.Reverse(registered)
				res, err := openapi.AnalyzeContract(
					openapi.ContractInput{Document: doc}, registered, nil, nil,
				)
				if assert.NoError(t, err) {
					assert.Empty(t, res.Operations[0].Replaces)
					assert.Contains(t,
						res.Ambiguities, "step ID add-order is registered at "+tc.endpoint+
							"; confirm that it is the same service before reusing the ID, "+
							"or choose a distinct ID")
				}
			}
		})
	}
}

func TestServiceIdentity(t *testing.T) {
	var (
		linked = map[api.StepID]string{
			"add-order": "customer_id > order_id",
			"get-order": "order_id > total",
			"ship":      "order_id > tracking",
		}
		replaced = map[api.StepID][]api.StepID{
			"add-order": {"add-order"},
			"get-order": {"get-order"},
		}
		registered = func(server string) []openapi.Step {
			return []openapi.Step{
				{
					ID:       "add-order",
					Path:     server + "/orders",
					Required: []api.Name{"customer_id"},
					Outputs:  []api.Name{"order_id"},
				},
				{
					ID:       "get-order",
					Path:     server + "/orders/{order_id}",
					Method:   "GET",
					Required: []api.Name{"order_id"},
				},
			}
		}
	)
	for _, tc := range []struct {
		name     string
		docs     []openapi.Document
		existing []openapi.Step
		want     map[api.StepID]string
		replaces map[api.StepID][]api.StepID
		notes    []string
	}{
		{
			name: "documents with one server describe one service",
			docs: []openapi.Document{
				newService([]string{"http://shop"}, orderOp),
				newService([]string{"https://shop/"}, getOrderOp),
				newDocument(shipmentOp),
			},
			want: linked,
		},
		{
			name: "documents that share any server describe one service",
			docs: []openapi.Document{
				newService([]string{"https://shop", "https://stage"}, orderOp),
				newService([]string{"https://stage", "https://next"}, getOrderOp),
				newDocument(shipmentOp),
			},
			want: linked,
		},
		{
			name: "a chain of shared servers describes one service",
			docs: []openapi.Document{
				newService([]string{"https://shop", "https://stage"}, orderOp),
				newService(
					[]string{"https://next", "https://stage"}, "GET list /orders/all > rows",
				),
				newService([]string{"https://next"}, getOrderOp),
				newDocument(shipmentOp),
			},
			want: map[api.StepID]string{
				"add-order": "customer_id > order_id",
				"list":      "> rows",
				"get-order": "order_id > total",
				"ship":      "order_id > tracking",
			},
		},
		{
			name: "a loopback server does not join services",
			docs: []openapi.Document{
				newService([]string{"https://shop", "http://localhost:8080"}, orderOp),
				newService([]string{"https://depot", "http://localhost:8080"}, getOrderOp),
				newDocument(shipmentOp),
			},
			want: map[api.StepID]string{
				"add-order": "customer_id > id",
				"get-order": "order_id > total",
				"ship":      "order_id! > tracking",
			},
		},
		{
			name: "the second half of a version change follows the first",
			docs: []openapi.Document{newService([]string{"http://shop/v2"}, orderOp)},
			existing: []openapi.Step{
				registered("http://shop/v1")[0], registered("http://shop/v2")[1],
			},
			want:     map[api.StepID]string{"add-order": "customer_id > order_id"},
			replaces: map[api.StepID][]api.StepID{"add-order": {"add-order"}},
		},
		{
			name: "a half-finished version change completes",
			docs: []openapi.Document{
				newService([]string{"http://shop/v2"}, orderOp, getOrderOp),
				newDocument(shipmentOp),
			},
			existing: []openapi.Step{
				registered("http://shop/v2")[0], registered("http://shop/v1")[1],
			},
			want:     linked,
			replaces: replaced,
		},
		{
			name: "a registered path outside the spec belongs to its server",
			docs: []openapi.Document{
				newService([]string{"http://shop"}, getOrderOp), newDocument(shipmentOp),
			},
			existing: []openapi.Step{{
				ID:       "add-order",
				Path:     "http://shop/customers/{customer_id}/orders",
				Required: []api.Name{"customer_id"},
				Outputs:  []api.Name{"order_id"},
			}},
			want: map[api.StepID]string{
				"get-order": "order_id > total",
				"ship":      "order_id > tracking",
			},
		},
		{
			name: "every declared server can host a registered Step",
			docs: []openapi.Document{
				newService(
					[]string{"https://api.example.com", "http://shop:8080"}, orderOp, getOrderOp,
				),
				newDocument(shipmentOp),
			},
			existing: registered("http://shop:8080"),
			want:     linked,
			replaces: replaced,
		},
		{
			name: "a version in the path can change",
			docs: []openapi.Document{
				newService([]string{"http://shop"}, orderV2Op, getOrderV2Op),
				newDocument(shipmentOp),
			},
			existing: registered("http://shop/v1"),
			want:     linked,
			replaces: replaced,
		},
		{
			name: "a version in the path can change without a server",
			docs: []openapi.Document{
				newDocument(orderV2Op, getOrderV2Op), newDocument(shipmentOp),
			},
			existing: registered("http://shop/v1"),
			want:     linked,
			replaces: replaced,
		},
		{
			name: "an undeclared host needs confirmation",
			docs: []openapi.Document{
				newService([]string{"https://api.example.com"}, orderOp),
			},
			existing: registered("http://shop:8080")[:1],
			want:     map[api.StepID]string{"add-order": "customer_id > order_id!"},
			notes: []string{
				"step ID add-order is registered at http://shop:8080/orders; confirm that it is " +
					"the same service before reusing the ID, or choose a distinct ID",
			},
		},
		{
			name: "a gateway neighbor keeps its Steps when the service has its own",
			docs: []openapi.Document{newService([]string{"https://gw"}, orderOp, getOrderOp)},
			existing: append(registered("https://gw/warehouse"), openapi.Step{
				ID:      "place",
				Path:    "https://gw/orders",
				Outputs: []api.Name{"order_id"},
			}),
			want: map[api.StepID]string{
				"add-order": "customer_id > order_id!",
				"get-order": "order_id! > total",
			},
			replaces: map[api.StepID][]api.StepID{"add-order": {"place"}},
			notes: []string{
				"step ID add-order is registered at https://gw/warehouse/orders; confirm that it " +
					"is the same service before reusing the ID, or choose a distinct ID",
			},
		},
		{
			name:     "an added deployment prefix needs confirmation",
			docs:     []openapi.Document{newService([]string{"https://gw"}, orderOp)},
			existing: registered("https://gw/warehouse")[:1],
			want:     map[api.StepID]string{"add-order": "customer_id > order_id"},
			replaces: map[api.StepID][]api.StepID{"add-order": {"add-order"}},
			notes: []string{
				"registered step add-order is at https://gw/warehouse/orders; confirm that it is " +
					"the same service before replacing it",
			},
		},
		{
			name: "a deletion returns the key it received",
			docs: []openapi.Document{newDocument(
				"add-order /orders > id", "DELETE drop-order /orders/{id} > id",
			)},
			want: map[api.StepID]string{
				"add-order":  "> order_id",
				"drop-order": "order_id > order_id=",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 {
				slices.Reverse(tc.docs)
				results, err := openapi.AnalyzeLandscape(tc.docs, tc.existing, "")
				if !assert.NoError(t, err) {
					return
				}
				replaces := map[api.StepID][]api.StepID{}
				var notes []string
				for _, res := range results {
					notes = append(notes, res.Ambiguities...)
					for _, op := range res.Operations {
						if op.Replaces != nil {
							replaces[op.ID] = op.Replaces
						}
					}
				}
				assert.Equal(t, tc.want, describeResults(results))
				assert.Len(t, replaces, len(tc.replaces))
				for id, want := range tc.replaces {
					assert.Equal(t, want, replaces[id])
				}
				assert.Subset(t, notes, tc.notes)
			}
		})
	}
}
