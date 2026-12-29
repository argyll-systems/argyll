package openapi_test

import (
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi"
)

const (
	customerOp  = "add-customer /customers > id"
	orderOp     = "add-order /orders customerId > id"
	invoiceOp   = "add-invoice /invoices customerId > number"
	paymentOp   = "pay /payments orderId > receipt"
	shopOrderOp = "ship /shops/{shopId}/orders > id"

	customerNote = "registered attribute customer_email may supply service field email, " +
		"so use that name only if it means the same value"
	employeeNote = "registered attribute employee_email may supply service field email, " +
		"so use that name only if it means the same value"
	unclearNote = "attribute email may name different values across operations"
)

var (
	//go:embed testdata/accounts-openapi.yaml
	accountsSpec string

	//go:embed testdata/payments-openapi.yaml
	paymentsSpec string

	//go:embed testdata/order-status-openapi.yaml
	orderStatusSpec string

	//go:embed testdata/directory-openapi.yaml
	directorySpec string

	//go:embed testdata/customer-openapi.yaml
	customerSpec string
)

func TestInputOutputConflict(t *testing.T) {
	res, err := openapi.AnalyzeContract(
		openapi.ContractInput{SpecText: accountsSpec}, nil, nil, nil,
	)
	if !assert.NoError(t, err) {
		return
	}
	assert.Equal(t,
		[]api.Name{"currency", "id", "region", "status"}, argNames(res.Operations[0].Outputs))
	assert.Equal(t, []string{
		"attribute region is both an input and an output of open-account",
	}, res.Ambiguities)
	assert.False(t, res.Operations[0].Inputs[0].Ambiguous)
	assert.True(t, res.Operations[0].Outputs[2].Echo)
}

func TestLandscapeNames(t *testing.T) {
	res, err := openapi.AnalyzeLandscape([]openapi.Document{
		{SpecText: accountsSpec},
		{SpecText: paymentsSpec},
	}, nil, "")
	if !assert.NoError(t, err) || !assert.Len(t, res, 2) {
		return
	}
	assert.Equal(t, openapi.NamingAuto, res[0].AttributeNames)
	account := res[0].Operations[0]
	assert.Equal(t, map[api.Name]string{
		"account_currency": "currency",
		"account_id":       "id",
		"account_status":   "status",
		"region":           "region",
	}, serviceNames(account.Outputs))
	assert.Contains(t, account.Rationale, "named service field id as attribute account_id")
	assert.Contains(t, res[0].LLMHandoff, `"name":"account_id"`)

	payment := res[1].Operations[0]
	assert.Equal(t, []api.Name{"account_id", "region"}, argNames(payment.Inputs))
	assert.Equal(t, map[api.Name]string{
		"account_id":       "accountId",
		"payment_currency": "currency",
		"payment_id":       "id",
		"payment_status":   "payment_status",
		"status":           "status",
	}, serviceNames(payment.Outputs))
	assert.Equal(t, []string{
		"attribute account_id is both an input and an output of make-payment",
		"attribute region is shared by different resources, so confirm it means the same value",
		"attribute status may name different values across operations",
	}, res[1].Ambiguities)
}

func TestCatalogNames(t *testing.T) {
	in := openapi.ContractInput{SpecText: accountsSpec}
	for _, tc := range []struct {
		name  string
		step  openapi.Step
		names []api.Name
	}{
		{
			name: "another step declares the name",
			step: openapi.Step{
				ID:      "get-order",
				Outputs: []api.Name{"id", "region"},
			},
			names: []api.Name{"account_id", "currency", "region", "status"},
		},
		{
			name: "the catalog holds the qualified name",
			step: openapi.Step{
				ID:       "charge",
				Required: []api.Name{"account_status"},
			},
			names: []api.Name{"account_status", "currency", "id", "region"},
		},
		{
			name: "the same step declares the name",
			step: openapi.Step{
				ID:      "open-account",
				Outputs: []api.Name{"id", "status"},
			},
			names: []api.Name{"currency", "id", "region", "status"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := openapi.AnalyzeContract(in, []openapi.Step{tc.step}, nil, nil)
			if assert.NoError(t, err) {
				assert.Equal(t, tc.names, argNames(res.Operations[0].Outputs))
			}
		})
	}
}

func TestQualifiedNames(t *testing.T) {
	results, err := openapi.AnalyzeLandscape([]openapi.Document{
		{SpecText: accountsSpec},
		{SpecText: paymentsSpec},
	}, nil, openapi.NamingQualified)
	if !assert.NoError(t, err) || !assert.Len(t, results, 2) {
		return
	}
	res := results[1]
	op := res.Operations[0]
	assert.Equal(t, map[api.Name]string{
		"account_id":     "accountId",
		"payment_region": "region",
	}, serviceNames(op.Inputs))
	assert.Equal(t, map[api.Name]string{
		"account_id":       "accountId",
		"payment_currency": "currency",
		"payment_id":       "id",
		"payment_status":   "payment_status",
		"status":           "status",
	}, serviceNames(op.Outputs))
	assert.Contains(t, res.LLMHandoff, `"attribute_names":"qualified"`)
	assert.NotContains(t, res.LLMHandoff, "{{")
}

func TestAskNames(t *testing.T) {
	res, err := openapi.AnalyzeLandscape([]openapi.Document{
		{SpecText: accountsSpec},
		{SpecText: paymentsSpec},
	}, nil, openapi.NamingAsk)
	if !assert.NoError(t, err) || !assert.Len(t, res, 2) {
		return
	}
	account := res[0].Operations[0]
	payment := res[1].Operations[0]
	assert.Equal(t,
		[]api.Name{"currency", "id", "region", "status"}, argNames(account.Outputs))

	conflicts := map[api.Name][]openapi.NameOption{}
	ops := []openapi.Operation{account, payment}
	for _, attr := range openapi.CollectAttributes(ops, nil) {
		if attr.NameConflict != nil {
			conflicts[attr.Name] = attr.NameConflict
		}
	}
	accountOps := []api.StepID{"open-account"}
	paymentOps := []api.StepID{"make-payment"}
	assert.Equal(t, map[api.Name][]openapi.NameOption{
		"region": {
			{Name: "account_region", Operations: accountOps},
			{Name: "payment_region", Operations: paymentOps},
		},
		"currency": {
			{Name: "account_currency", Operations: accountOps},
			{Name: "payment_currency", Operations: paymentOps},
		},
		"id": {
			{Name: "account_id", Operations: accountOps},
			{Name: "payment_id", Operations: paymentOps},
		},
		"status": {
			{Name: "account_status", Operations: accountOps},
			{Operations: paymentOps},
		},
	}, conflicts)
	assert.Contains(t,
		res[0].Ambiguities, "attribute id may name different values across operations")
}

func TestAskSharedOption(t *testing.T) {
	res, err := openapi.AnalyzeContract(openapi.ContractInput{
		SpecText: orderStatusSpec,
		Naming:   openapi.NamingAsk,
	}, []openapi.Step{{ID: "ship", Outputs: []api.Name{"status"}}}, nil, nil)
	if !assert.NoError(t, err) || !assert.Len(t, res.Attributes, 1) {
		return
	}
	assert.Equal(t, []openapi.NameOption{{
		Name:       "order_status",
		Operations: []api.StepID{"get-order", "add-order"},
	}}, res.Attributes[0].NameConflict)
}

func TestResourceNames(t *testing.T) {
	other := strings.ReplaceAll(directorySpec, "customers", "warehouses")
	for _, choice := range []openapi.AttributeNaming{openapi.NamingAuto, openapi.NamingQualified} {
		results, err := openapi.AnalyzeLandscape([]openapi.Document{
			{SpecText: directorySpec},
			{SpecText: other},
		}, nil, choice)
		if !assert.NoError(t, err) || !assert.Len(t, results, 2) {
			return
		}
		for i, resource := range []string{"customer", "warehouse"} {
			ops := results[i].Operations
			assert.Equal(t, map[api.Name]string{
				api.Name(resource + "_external_id"): "externalId",
			}, serviceNames(ops[0].Outputs))
			assert.Equal(t, map[api.Name]string{
				api.Name(resource + "_address_id"): "id",
			}, serviceNames(ops[1].Outputs))
			assert.Empty(t, results[i].Ambiguities)
		}
	}
}

func TestSharedResourcePath(t *testing.T) {
	other := strings.ReplaceAll(accountsSpec, "openAccount", "importAccount")
	results, err := openapi.AnalyzeLandscape([]openapi.Document{
		{SpecText: accountsSpec},
		{SpecText: other},
	}, nil, openapi.NamingQualified)
	if !assert.NoError(t, err) || !assert.Len(t, results, 2) {
		return
	}
	for _, res := range results {
		for _, arg := range res.Operations[0].Outputs {
			assert.Equal(t, arg.Service == "region", arg.Echo)
			assert.Equal(t, !arg.Echo, arg.Ambiguous)
			assert.Empty(t, arg.SuggestedName)
		}
		assert.True(t, res.Operations[0].Inputs[0].Ambiguous)
	}
}

func TestQualifiedRoleConflict(t *testing.T) {
	res, err := openapi.AnalyzeContract(
		openapi.ContractInput{SpecText: customerSpec}, nil, nil, nil,
	)
	if !assert.NoError(t, err) || !assert.Len(t, res.Attributes, 1) {
		return
	}
	op := res.Operations[0]
	assert.Equal(t, api.Name("customer_id"), res.Attributes[0].Name)
	assert.Empty(t, res.Attributes[0].NameConflict)
	assert.False(t, op.Inputs[0].Ambiguous)
	assert.True(t, op.Outputs[0].Echo)
	assert.Equal(t, "id", op.Outputs[0].Service)
	assert.Contains(t,
		op.Ambiguities, "attribute customer_id is both an input and an output of "+string(op.ID))
}

func TestResourceIdentity(t *testing.T) {
	for _, tc := range []struct {
		name     string
		naming   openapi.AttributeNaming
		docs     []openapi.Document
		existing []openapi.Step
		want     map[api.StepID]string
	}{
		{
			name: "keeps distinct fields with and without the resource prefix",
			docs: []openapi.Document{
				newDocument("read /orders > status", "add /orders/create > orderStatus"),
				newDocument("audit /audits orderStatus >"),
			},
			want: map[api.StepID]string{
				"read":  "> status",
				"add":   "> order_status",
				"audit": "order_status >",
			},
		},
		{
			name:   "reports different fields that converge when qualified",
			naming: openapi.NamingQualified,
			docs: []openapi.Document{newDocument(
				"read /orders > status", "add /orders/create > orderStatus",
			)},
			want: map[api.StepID]string{
				"read": "> order_status!",
				"add":  "> order_status!",
			},
		},
		{
			name: "keeps a value passed between resources",
			docs: []openapi.Document{newDocument(
				"quote /rates pair > exchangeRate", "transfer /transfers exchangeRate > done",
			)},
			want: map[api.StepID]string{
				"quote":    "pair > exchange_rate",
				"transfer": "exchange_rate > done",
			},
		},
		{
			name: "a local consumer and its echo follow a renamed producer",
			docs: []openapi.Document{
				newService([]string{"https://crm"}, "get /customers > email"),
				newService([]string{"https://crm"}, "PUT update /customers/{id} email > email"),
				newDocument("use /orders customerEmail >"),
			},
			want: map[api.StepID]string{
				"get":    "> customer_email",
				"update": "customer_email customer_id > customer_email=",
				"use":    "customer_email >",
			},
		},
		{
			name:   "ask offers the same rename to a local producer and consumer",
			naming: openapi.NamingAsk,
			docs: []openapi.Document{
				newService([]string{"https://crm"}, "get /customers > email"),
				newService([]string{"https://crm"}, "PUT update /customers/{id} email > email"),
				newDocument("use /orders customerEmail >"),
			},
			want: map[api.StepID]string{
				"get":    "> email!",
				"update": "customer_id email! > email=",
				"use":    "customer_email >",
			},
		},
		{
			name: "an unrelated consumer cannot rename an output onto its Step's own input",
			docs: []openapi.Document{
				newDocument("add /orders orderStatus > status", "GET get /orders/{id} > status"),
				newDocument("bill /invoices status >"),
				newDocument("audit /audits orderStatus >"),
			},
			want: map[api.StepID]string{
				"add":   "order_status > status",
				"get":   "order_id > status",
				"bill":  "status >",
				"audit": "order_status >",
			},
		},
		{
			name: "an echoed key keeps its resource beside another key",
			docs: []openapi.Document{
				newDocument("DELETE drop /invoices/{id} > id"),
				newDocument(customerOp, "GET get /customers/{id} > name"),
			},
			want: map[api.StepID]string{
				"drop":         "invoice_id > invoice_id=",
				"add-customer": "> customer_id",
				"get":          "customer_id > name",
			},
		},
		{
			name: "keeps an input shared by resources",
			docs: []openapi.Document{newDocument(
				"subscribe /subscriptions email >", "send /receipts email >",
			)},
			want: map[api.StepID]string{
				"subscribe": "email >",
				"send":      "email >",
			},
		},
		{
			name: "keeps a key of another document",
			docs: []openapi.Document{newDocument(customerOp), newDocument(orderOp, invoiceOp)},
			want: map[api.StepID]string{
				"add-customer": "> customer_id",
				"add-order":    "customer_id > order_id",
				"add-invoice":  "customer_id > number",
			},
		},
		{
			name:     "keeps a key the catalog produces",
			docs:     []openapi.Document{newDocument(orderOp)},
			existing: []openapi.Step{{ID: "register", Outputs: []api.Name{"customer_id"}}},
			want:     map[api.StepID]string{"add-order": "customer_id > id"},
		},
		{
			name: "a registered primary key counts as the same producer as its contract",
			docs: []openapi.Document{newDocument(orderOp)},
			existing: []openapi.Step{{
				ID:      "register",
				Path:    "https://crm/customers",
				Outputs: []api.Name{"customer_id"},
			}},
			want: map[api.StepID]string{"add-order": "customer_id > order_id"},
		},
		{
			name:     "keeps a catalog key when every name is qualified",
			naming:   openapi.NamingQualified,
			docs:     []openapi.Document{newDocument(orderOp)},
			existing: []openapi.Step{{ID: "register", Outputs: []api.Name{"customer_id"}}},
			want:     map[api.StepID]string{"add-order": "customer_id > order_id"},
		},
		{
			name: "marks only the output of an echoed value",
			docs: []openapi.Document{
				newDocument(customerOp),
				newDocument("add-order /orders customerId > id customerId"),
			},
			want: map[api.StepID]string{
				"add-customer": "> customer_id",
				"add-order":    "customer_id > customer_id= order_id",
			},
		},
		{
			name: "recognizes a returned key under another field name",
			docs: []openapi.Document{
				newDocument(customerOp, "GET get-customer /customers/{customerId} > id name"),
				newDocument(orderOp),
			},
			want: map[api.StepID]string{
				"add-customer": "> customer_id",
				"get-customer": "customer_id > customer_id= name",
				"add-order":    "customer_id > order_id",
			},
		},
		{
			name: "a creation can allocate a fresh primary key",
			docs: []openapi.Document{newDocument("clone /customers/{customerId} > id")},
			want: map[api.StepID]string{"clone": "customer_id! > customer_id!"},
		},
		{
			name: "different path and body fields need separate mappings",
			docs: []openapi.Document{newDocument("change /customers/{customerId} id >")},
			want: map[api.StepID]string{"change": "customer_id! customer_id! >"},
		},
		{
			name: "joins a key returned under two field names",
			docs: []openapi.Document{
				newDocument(
					"add-customer /customers > customerId", "find-customer /customers/search > id",
				),
				newDocument(orderOp),
			},
			want: map[api.StepID]string{
				"add-customer":  "> customer_id",
				"find-customer": "> customer_id",
				"add-order":     "customer_id > order_id",
			},
		},
		{
			name: "keeps a key repeated in the path and the body",
			docs: []openapi.Document{
				newDocument(customerOp, "save-customer /customers/{id} id >"),
				newDocument(orderOp),
			},
			want: map[api.StepID]string{
				"add-customer":  "> customer_id",
				"save-customer": "customer_id customer_id >",
				"add-order":     "customer_id > order_id",
			},
		},
		{
			name: "keeps the name a replaced Step declares",
			docs: []openapi.Document{newDocument(orderOp)},
			existing: []openapi.Step{
				{
					ID:      "add-customer",
					Path:    "http://crm/customers",
					Outputs: []api.Name{"customer_id"},
				},
				{
					ID:      "add-order",
					Path:    "http://shop/orders",
					Outputs: []api.Name{"id"},
				},
				{
					ID:       "pack",
					Path:     "http://warehouse/packs",
					Required: []api.Name{"id"},
				},
			},
			want: map[api.StepID]string{"add-order": "customer_id > id"},
		},
		{
			name: "a declared key applies to the resource across operations and documents",
			docs: []openapi.Document{
				newDocument(orderOp, "lookup /orders/search > id"),
				newDocument(customerOp),
				newDocument(paymentOp),
			},
			existing: []openapi.Step{
				{
					ID:      "add-order",
					Path:    "http://shop/orders",
					Outputs: []api.Name{"id"},
				},
				{
					ID:      "add-customer",
					Path:    "http://crm/customers",
					Outputs: []api.Name{"customer_id"},
				},
				{
					ID:       "pack",
					Path:     "http://warehouse/packs",
					Required: []api.Name{"id"},
				},
			},
			want: map[api.StepID]string{
				"add-order":    "customer_id > id",
				"lookup":       "> id",
				"add-customer": "> customer_id",
				"pay":          "id > receipt",
			},
		},
		{
			name: "a local collection needs a unique owner",
			docs: []openapi.Document{newDocument(
				"ship /shops/{shopId}/orders > []", "restock /warehouses/{warehouseId}/orders > []",
				"audit /audits orders >",
			)},
			want: map[api.StepID]string{
				"ship":    "shop_id > shop_orders",
				"restock": "warehouse_id > warehouse_orders",
				"audit":   "orders! >",
			},
		},
		{
			name: "flags a collection that two resources define",
			docs: []openapi.Document{
				newDocument("ship /shops/{shopId}/orders > []"),
				newDocument("restock /warehouses/{warehouseId}/orders > []"),
				newDocument("audit /audits orders >"),
			},
			want: map[api.StepID]string{
				"ship":    "shop_id > shop_orders",
				"restock": "warehouse_id > warehouse_orders",
				"audit":   "orders! >",
			},
		},
		{
			name: "ignores a path prefix",
			docs: []openapi.Document{newDocument(
				"add-customer /api/customers > id", "add-order /api/orders customerId > id",
			)},
			want: map[api.StepID]string{
				"add-customer": "> customer_id",
				"add-order":    "customer_id > order_id",
			},
		},
		{
			name: "joins a nested resource with its own path",
			docs: []openapi.Document{newDocument(
				"add-order /customers/{customerId}/orders > id",
				"ship-order /orders/{id} > carrier",
			)},
			want: map[api.StepID]string{
				"add-order":  "customer_id > order_id",
				"ship-order": "order_id > carrier",
			},
		},
		{
			name: "joins a nested resource with another document",
			docs: []openapi.Document{
				newDocument("add-order /customers/{customerId}/orders > id"),
				newDocument(paymentOp),
			},
			want: map[api.StepID]string{
				"add-order": "customer_id > order_id",
				"pay":       "order_id > receipt",
			},
		},
		{
			name: "joins a parent resource with the service that defines it",
			docs: []openapi.Document{
				newDocument(customerOp),
				newDocument("add-order /customers/{customerId}/orders > id"),
				newDocument("bill /customers/{customerId}/invoices orderId > number"),
			},
			want: map[api.StepID]string{
				"add-customer": "> customer_id",
				"add-order":    "customer_id > order_id",
				"bill":         "customer_id order_id > number",
			},
		},
		{
			name: "joins a parent resource that no service defines",
			docs: []openapi.Document{
				newDocument("add-order /customers/{customerId}/orders > number"),
				newDocument("bill /customers/{customerId}/invoices > total"),
			},
			want: map[api.StepID]string{
				"add-order": "customer_id > number",
				"bill":      "customer_id > total",
			},
		},
		{
			name:   "separates one resource name with different parents",
			naming: openapi.NamingQualified,
			docs: []openapi.Document{
				newDocument("ship /shops/{shopId}/orders/{id} > total"),
				newDocument("restock /orders/{id} > total"),
			},
			want: map[api.StepID]string{
				"ship":    "shop_id shop_order_id > shop_order_total",
				"restock": "order_id > order_total",
			},
		},
		{
			name: "flags a key that two other documents define",
			docs: []openapi.Document{
				newDocument(shopOrderOp),
				newDocument("restock /orders > id"),
				newDocument(paymentOp),
			},
			want: map[api.StepID]string{
				"ship":    "shop_id > shop_order_id",
				"restock": "> order_id",
				"pay":     "order_id! > receipt",
			},
		},
		{
			name:   "separates a field from the nested resource it resembles",
			naming: openapi.NamingQualified,
			docs: []openapi.Document{newDocument(
				"summarize /customers > orderTotal", "add-order /customers/orders > total",
			)},
			want: map[api.StepID]string{
				"summarize": "> customer_order_total",
				"add-order": "> order_total",
			},
		},
		{
			name:   "separates fields that only start with a resource name",
			naming: openapi.NamingQualified,
			docs: []openapi.Document{newDocument(
				"add-order /orders > total", "report /reports order_by order_total >",
				"audit /audits order_by >",
			)},
			want: map[api.StepID]string{
				"add-order": "> order_total",
				"report":    "order_total report_order_by >",
				"audit":     "audit_order_by >",
			},
		},
		{
			name:   "flags names that still meet after qualifying",
			naming: openapi.NamingQualified,
			docs: []openapi.Document{newDocument(
				"summarize /customers > address_code",
				"add-address /customers/{id}/addresses > code",
				"add-shop-address /shops/{id}/addresses > code",
			)},
			want: map[api.StepID]string{
				"summarize":        "> customer_address_code!",
				"add-address":      "customer_id > customer_address_code!",
				"add-shop-address": "shop_id > shop_address_code",
			},
		},
		{
			name: "flags a name another service registered",
			docs: []openapi.Document{newDocument(orderOp)},
			existing: []openapi.Step{{
				ID:      "restock",
				Path:    "http://warehouse/orders?vendor={vendor}",
				Outputs: []api.Name{"id", "order_id"},
			}},
			want: map[api.StepID]string{"add-order": "customer_id > order_id!"},
		},
		{
			name: "separates another service's Step with the same ID",
			docs: []openapi.Document{newDocument(orderOp)},
			existing: []openapi.Step{{
				ID:      "add-order",
				Path:    "http://warehouse/restocks",
				Outputs: []api.Name{"id"},
			}},
			want: map[api.StepID]string{"add-order": "customer_id > order_id"},
		},
		{
			name: "recognizes the service at a changed host",
			docs: []openapi.Document{newDocument(orderOp, paymentOp)},
			existing: []openapi.Step{
				{
					ID:      "add-order",
					Path:    "http://orders:8080/orders",
					Outputs: []api.Name{"order_id"},
				},
				{
					ID:      "import-order",
					Path:    "http://orders:8080/orders/import",
					Outputs: []api.Name{"order_id"},
				},
			},
			want: map[api.StepID]string{
				"add-order": "customer_id > order_id",
				"pay":       "order_id > receipt",
			},
		},
		{
			name:   "keeps a whole response body",
			naming: openapi.NamingQualified,
			docs:   []openapi.Document{newDocument("list /orders > []")},
			want:   map[api.StepID]string{"list": "> orders"},
		},
		{
			name: "separates whole response bodies",
			docs: []openapi.Document{
				newDocument("ship /shops/{shopId}/orders > []"),
				newDocument("restock /orders > []"),
			},
			want: map[api.StepID]string{
				"ship":    "shop_id > shop_orders",
				"restock": "> orders",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			results, err := openapi.AnalyzeLandscape(tc.docs, tc.existing, tc.naming)
			if assert.NoError(t, err) {
				assert.Equal(t, tc.want, describeResults(results))
			}
		})
	}
}

func TestLinkedConsumerNote(t *testing.T) {
	results, err := openapi.AnalyzeLandscape([]openapi.Document{
		newDocument("add-customer /customers > email"),
		newDocument("add-order /orders email > number"),
		newDocument("send /messages customerEmail >"),
	}, nil, "")
	if assert.NoError(t, err) {
		assert.Equal(t, []string{
			"attribute customer_email takes service field email, which different resources " +
				"share, so confirm it means the same value",
		}, results[1].Ambiguities)
	}
}

func TestRestoredProducerNote(t *testing.T) {
	for _, tc := range []struct {
		name     api.Name
		field    string
		consumed string
		naming   openapi.AttributeNaming
	}{
		{name: "contact_email", field: "billingEmail", consumed: "contact_email"},
		{name: "contactId", field: "id", consumed: "contact_id"},
		{name: "contact_id", field: "id", consumed: "contact_id"},
		{name: "contact_id", field: "id", consumed: "contact_id", naming: openapi.NamingQualified},
	} {
		source := newService([]string{"https://source"}, "lookup /companies > "+tc.field)
		target := newService(
			[]string{"https://target"}, "submit /job-applications "+tc.consumed+" >",
		)
		existing := []openapi.Step{{
			ID:           "lookup",
			Path:         "https://source/companies",
			Method:       "POST",
			Outputs:      []api.Name{tc.name},
			ServiceNames: map[api.Name]string{tc.name: tc.field},
		}}
		for _, docs := range [][]openapi.Document{
			{target}, {target, source}, {source, target},
		} {
			res, err := openapi.AnalyzeLandscape(docs, existing, tc.naming)
			if !assert.NoError(t, err) {
				continue
			}
			i := slices.IndexFunc(res, func(r openapi.Result) bool {
				return r.Operations[0].ID == "submit"
			})
			submit := res[i].Operations[0]
			assert.Equal(t, string(tc.name), describeArgs(submit.Inputs))
			assert.Equal(t, []string{
				"attribute " + string(tc.name) + " is shared by different resources, " +
					"so confirm it means the same value",
			}, submit.Ambiguities)
		}
	}
}

func TestRegisteredConsumer(t *testing.T) {
	doc := newDocument("order /orders email > number")
	get := openapi.Step{
		ID:      "get",
		Path:    "https://crm/customers",
		Outputs: []api.Name{"customer_email"},
	}
	lookup := openapi.Step{
		ID:      "lookup",
		Path:    "https://staff/employees",
		Outputs: []api.Name{"employee_email"},
	}
	order := openapi.Step{
		ID:       "order",
		Path:     "https://shop/orders",
		Required: []api.Name{"customer_email"},
	}
	for _, tc := range []struct {
		mode       openapi.AttributeNaming
		registered []openapi.Step
		want       string
		suggested  api.Name
		notes      []string
	}{
		{
			mode:       openapi.NamingAuto,
			registered: []openapi.Step{get},
			want:       "email",
			notes:      []string{customerNote},
		},
		{
			mode:       openapi.NamingAuto,
			registered: []openapi.Step{get, lookup},
			want:       "email",
			notes:      []string{customerNote, employeeNote},
		},
		{
			mode:       openapi.NamingAuto,
			registered: []openapi.Step{get, lookup, order},
			want:       "customer_email",
		},
		{
			mode:       openapi.NamingAsk,
			registered: []openapi.Step{get},
			want:       "email!",
			suggested:  "customer_email",
			notes:      []string{unclearNote},
		},
		{
			mode:       openapi.NamingAsk,
			registered: []openapi.Step{get, lookup},
			want:       "email!",
			notes:      []string{unclearNote},
		},
		{
			mode:       openapi.NamingQualified,
			registered: []openapi.Step{get},
			want:       "order_email",
		},
	} {
		res, err := openapi.AnalyzeContract(openapi.ContractInput{
			Document: doc,
			Naming:   tc.mode,
		}, tc.registered, nil, nil)
		if assert.NoError(t, err) {
			in := res.Operations[0].Inputs
			assert.Equal(t, tc.want, describeArgs(in))
			assert.Equal(t, "email", in[0].Service)
			assert.Equal(t, tc.suggested, in[0].SuggestedName)
			assert.ElementsMatch(t, tc.notes, res.Ambiguities)
		}
	}
}

func TestRegisteredDependency(t *testing.T) {
	get := openapi.Step{
		ID:      "get",
		Path:    "https://crm/customers",
		Outputs: []api.Name{"customer_email"},
	}
	order := openapi.Step{
		ID:       "order",
		Path:     "https://shop/orders",
		Required: []api.Name{"customer_email"},
	}
	shop := newService([]string{"https://shop"}, "order /orders email > number")
	crm := newService([]string{"https://crm"}, "get /customers > email")
	for _, extra := range []openapi.Step{
		{ID: "lookup", Path: "https://staff/employees", Outputs: []api.Name{"email"}},
		{ID: "notify", Path: "https://mail/messages", Required: []api.Name{"email"}},
	} {
		t.Run(string(extra.ID), func(t *testing.T) {
			registered := []openapi.Step{get, order, extra}
			for range 2 {
				slices.Reverse(registered)
				res, err := openapi.AnalyzeContract(
					openapi.ContractInput{Document: shop}, registered, nil, nil,
				)
				if !assert.NoError(t, err) {
					return
				}
				op := res.Operations[0]
				assert.Equal(t, []api.StepID{"order"}, op.Replaces)
				assert.Equal(t, "customer_email", describeArgs(op.Inputs))
				assert.Equal(t, "email", op.Inputs[0].Service)
				for _, docs := range [][]openapi.Document{{shop, crm}, {crm, shop}} {
					results, err := openapi.AnalyzeLandscape(docs, registered, "")
					if assert.NoError(t, err) {
						assert.Equal(t, map[api.StepID]string{
							"get":   "> customer_email",
							"order": "customer_email > number",
						}, describeResults(results))
					}
				}
			}
		})
	}
}

func TestMultipleDeclaredInputs(t *testing.T) {
	emails := []api.Name{"customer_email", "employee_email"}
	doc := newService([]string{"https://shop"}, "order /orders email > number")
	registered := []openapi.Step{
		{ID: "get", Path: "https://crm/customers", Outputs: []api.Name{"customer_email"}},
		{ID: "staff", Path: "https://hr/employees", Outputs: []api.Name{"employee_email"}},
		{ID: "order", Path: "https://shop/orders", Required: emails},
		{ID: "lookup", Path: "https://staff/employees", Outputs: []api.Name{"email"}},
	}
	for _, steps := range [][]openapi.Step{registered[:3], registered} {
		res, err := openapi.AnalyzeContract(openapi.ContractInput{Document: doc}, steps, nil, nil)
		if assert.NoError(t, err) {
			assert.Equal(t, "email!", describeArgs(res.Operations[0].Inputs))
		}
	}
}

func TestReplacedProducer(t *testing.T) {
	registered := []openapi.Step{
		{ID: "get", Path: "https://crm/customers", Outputs: []api.Name{"customer_email"}},
		{ID: "order", Path: "https://shop/orders", Required: []api.Name{"customer_email"}},
		{ID: "lookup", Path: "https://staff/employees", Outputs: []api.Name{"email"}},
	}
	for _, field := range []string{"customerEmail", "name"} {
		t.Run(field, func(t *testing.T) {
			results, err := openapi.AnalyzeLandscape([]openapi.Document{
				newService([]string{"https://shop"}, "order /orders email > number"),
				newService([]string{"https://crm"}, "get /customers > "+field),
			}, registered, "")
			if assert.NoError(t, err) {
				assert.Equal(t, "customer_email", describeArgs(results[0].Operations[0].Inputs))
			}
		})
	}
}

func TestRegisteredSpelling(t *testing.T) {
	var (
		create = newService([]string{"https://crm"}, "create /customers > customerId")
		both   = newService(
			[]string{"https://crm"}, "create /customers > customerId",
			"GET get /customers/{customerId} > tier",
		)
		camel    = newService([]string{"https://bill"}, "bill /invoices customerId >")
		snake    = newService([]string{"https://bill"}, "bill /invoices customer_id >")
		producer = openapi.Step{
			ID:      "create",
			Path:    "https://crm/customers",
			Outputs: []api.Name{"customerId"},
		}
		consumer = openapi.Step{
			ID:       "order",
			Path:     "https://shop/orders",
			Required: []api.Name{"customerId"},
		}
	)
	for _, tc := range []struct {
		name     string
		naming   openapi.AttributeNaming
		docs     []openapi.Document
		existing []openapi.Step
		want     map[api.StepID]string
	}{
		{
			name:     "every new consumer follows a new producer",
			docs:     []openapi.Document{create, camel},
			existing: []openapi.Step{consumer},
			want:     map[api.StepID]string{"create": "> customerId", "bill": "customerId >"},
		},
		{
			name:     "a consumer in the producer's own spec follows it",
			docs:     []openapi.Document{both},
			existing: []openapi.Step{consumer},
			want:     map[api.StepID]string{"create": "> customerId", "get": "customerId > tier"},
		},
		{
			name:     "a consumer with another service spelling follows a new producer",
			docs:     []openapi.Document{create, snake},
			existing: []openapi.Step{consumer},
			want:     map[api.StepID]string{"create": "> customerId", "bill": "customerId >"},
		},
		{
			name:     "a consumer with another service spelling follows a replaced producer",
			docs:     []openapi.Document{create, snake},
			existing: []openapi.Step{producer},
			want:     map[api.StepID]string{"create": "> customerId", "bill": "customerId >"},
		},
		{
			name:     "a consumer with another service spelling follows a registered producer",
			docs:     []openapi.Document{snake},
			existing: []openapi.Step{producer},
			want:     map[api.StepID]string{"bill": "customerId >"},
		},
		{
			name: "a registered key mapped from id sets the spelling",
			docs: []openapi.Document{create, camel},
			existing: []openapi.Step{{
				ID:           "drop",
				Path:         "https://crm/customers/{id}",
				Method:       "DELETE",
				Required:     []api.Name{"customerId"},
				ServiceNames: map[api.Name]string{"customerId": "id"},
			}},
			want: map[api.StepID]string{"create": "> customerId", "bill": "customerId >"},
		},
		{
			name: "producers that map one key from different fields agree",
			docs: []openapi.Document{camel},
			existing: []openapi.Step{
				producer,
				{
					ID:           "import",
					Path:         "https://crm/customers",
					Method:       "PUT",
					Outputs:      []api.Name{"customerId"},
					ServiceNames: map[api.Name]string{"customerId": "number"},
				},
				{
					ID:       "bill",
					Path:     "https://bill/invoices",
					Required: []api.Name{"customerId"},
				},
			},
			want: map[api.StepID]string{"bill": "customerId >"},
		},
		{
			name: "a registered normalized name takes precedence",
			docs: []openapi.Document{create, camel},
			existing: []openapi.Step{consumer, {
				ID:       "ship",
				Path:     "https://depot/shipments",
				Required: []api.Name{"customer_id"},
			}},
			want: map[api.StepID]string{"create": "> customer_id", "bill": "customer_id >"},
		},
		{
			name:     "qualified follows the registered spelling",
			naming:   openapi.NamingQualified,
			docs:     []openapi.Document{create, camel},
			existing: []openapi.Step{consumer},
			want:     map[api.StepID]string{"create": "> customerId", "bill": "customerId >"},
		},
		{
			name:   "qualified keeps one spelling for a key mapped from id",
			naming: openapi.NamingQualified,
			docs: []openapi.Document{newService(
				[]string{"https://crm"}, "create /customers > customerId",
				"GET get /customers/{id} >",
			)},
			existing: []openapi.Step{
				producer,
				{
					ID:           "get",
					Path:         "https://crm/customers/{id}",
					Method:       "GET",
					Required:     []api.Name{"customerId"},
					ServiceNames: map[api.Name]string{"customerId": "id"},
				},
			},
			want: map[api.StepID]string{"create": "> customerId", "get": "customerId >"},
		},
		{
			name: "a restored mapping to a different field keeps its spelling private",
			docs: []openapi.Document{
				newService([]string{"https://source.example"}, "lookup /companies > billingEmail"),
				newService(
					[]string{"https://target.example"}, "submit /job-applications contact_email >",
				),
			},
			existing: []openapi.Step{{
				ID:           "lookup",
				Path:         "https://source.example/companies",
				Method:       "POST",
				Outputs:      []api.Name{"contactEmail"},
				ServiceNames: map[api.Name]string{"contactEmail": "billingEmail"},
			}},
			want: map[api.StepID]string{"lookup": "> contactEmail", "submit": "contact_email >"},
		},
		{
			name: "a registered name that adds the resource sets the spelling",
			docs: []openapi.Document{
				newService([]string{"https://crm"}, "GET get /customers/{id} > email"),
				newService([]string{"https://bill"}, "bill /invoices customerEmail >"),
			},
			existing: []openapi.Step{{
				ID:           "get",
				Path:         "https://crm/customers/{id}",
				Method:       "GET",
				Required:     []api.Name{"customerId"},
				Outputs:      []api.Name{"customerEmail"},
				ServiceNames: map[api.Name]string{"customerId": "id", "customerEmail": "email"},
			}},
			want: map[api.StepID]string{
				"get":  "customerId > customerEmail",
				"bill": "customerEmail >",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 {
				slices.Reverse(tc.docs)
				slices.Reverse(tc.existing)
				results, err := openapi.AnalyzeLandscape(tc.docs, tc.existing, tc.naming)
				if assert.NoError(t, err) {
					assert.Equal(t, tc.want, describeResults(results))
				}
			}
		})
	}

	res, err := openapi.AnalyzeContract(openapi.ContractInput{
		Document: newService([]string{"https://shop"}, "order /orders emailAddress >"),
	}, []openapi.Step{{
		ID:      "create",
		Path:    "https://crm/customers",
		Outputs: []api.Name{"emailAddress"},
	}}, nil, nil)
	if assert.NoError(t, err) {
		assert.Equal(t, "emailAddress", describeArgs(res.Operations[0].Inputs))
		assert.Contains(t,
			res.Operations[0].Ambiguities, "attribute emailAddress is shared by different "+
				"resources, so confirm it means the same value")
	}
}

func TestEstablishedNames(t *testing.T) {
	var (
		customers = newService([]string{"https://crm"}, "GET get-customer /customers/{id} > email")
		orders    = newService([]string{"https://shop"}, "add-order /orders email >")
		employees = newService([]string{"https://hr"}, "GET get-employee /employees/{id} > email")
		produce   = func(name api.Name) openapi.Step {
			return openapi.Step{
				ID:           "get-customer",
				Path:         "https://crm/customers/{customer_id}",
				Method:       "GET",
				Required:     []api.Name{"customer_id"},
				Outputs:      []api.Name{name},
				ServiceNames: map[api.Name]string{name: "email"},
			}
		}
		consume = func(names ...api.Name) openapi.Step {
			return openapi.Step{
				ID:       "add-order",
				Path:     "https://shop/orders",
				Required: names,
			}
		}
		mapped = openapi.Step{
			ID:           "add-order",
			Path:         "https://shop/orders",
			Required:     []api.Name{"contact"},
			ServiceNames: map[api.Name]string{"contact": "email"},
		}
		lookup = openapi.Step{
			ID:       "get-employee",
			Path:     "https://hr/employees/{employee_id}",
			Method:   "GET",
			Required: []api.Name{"employee_id"},
			Outputs:  []api.Name{"email"},
		}
	)
	for _, tc := range []struct {
		name     string
		naming   openapi.AttributeNaming
		docs     []openapi.Document
		existing []openapi.Step
		want     map[api.StepID]string
	}{
		{
			name: "a bare name stays beside a qualified one",
			docs: []openapi.Document{
				newService([]string{"https://shop"}, "add-order /orders email orderEmail >"),
			},
			existing: []openapi.Step{consume("email", "order_email")},
			want:     map[api.StepID]string{"add-order": "email order_email >"},
		},
		{
			name: "each of two names keeps its own producer",
			docs: []openapi.Document{
				newService([]string{"https://shop"}, "add-order /orders email customerEmail >"),
			},
			existing: []openapi.Step{
				produce("customer_email"), consume("customer_email", "email"), lookup,
			},
			want: map[api.StepID]string{"add-order": "customer_email email >"},
		},
		{
			name:     "a Mapping names the Attribute of a consumer",
			docs:     []openapi.Document{orders},
			existing: []openapi.Step{produce("contact"), mapped, lookup},
			want:     map[api.StepID]string{"add-order": "contact >"},
		},
		{
			name:     "a Mapping names the Attribute of a producer",
			docs:     []openapi.Document{customers},
			existing: []openapi.Step{produce("contact"), mapped},
			want:     map[api.StepID]string{"get-customer": "customer_id > contact"},
		},
		{
			name:     "a Mapping settles a qualified name",
			naming:   openapi.NamingQualified,
			docs:     []openapi.Document{orders},
			existing: []openapi.Step{produce("contact"), mapped},
			want:     map[api.StepID]string{"add-order": "contact >"},
		},
		{
			name: "a Mapping names an output that repeats an input field",
			docs: []openapi.Document{
				newService([]string{"https://shop"}, "PUT save /orders/{id} status > status"),
			},
			existing: []openapi.Step{{
				ID:           "save",
				Path:         "https://shop/orders/{order_id}",
				Method:       "PUT",
				Required:     []api.Name{"order_id", "status"},
				Outputs:      []api.Name{"new_status"},
				ServiceNames: map[api.Name]string{"new_status": "status"},
			}},
			want: map[api.StepID]string{"save": "order_id status > new_status"},
		},
		{
			name: "a name in the service's spelling needs no Mapping",
			docs: []openapi.Document{
				newService([]string{"https://shop"}, "add-order /orders contactEmail >"),
			},
			existing: []openapi.Step{consume("contactEmail")},
			want:     map[api.StepID]string{"add-order": "contactEmail >"},
		},
		{
			name:   "qualified adds the resource to a name in the service's spelling",
			naming: openapi.NamingQualified,
			docs: []openapi.Document{
				newService([]string{"https://shop"}, "add-order /orders contactEmail >"),
			},
			existing: []openapi.Step{consume("contactEmail")},
			want:     map[api.StepID]string{"add-order": "order_contact_email >"},
		},
		{
			name: "a Mapping to a different wire field cannot establish a spelling",
			docs: []openapi.Document{
				newService([]string{"https://shop"}, "add-order /orders contactEmail >"),
			},
			existing: []openapi.Step{produce("contactEmail")},
			want:     map[api.StepID]string{"add-order": "contact_email >"},
		},
		{
			name: "an additional producer cannot take an established spelling",
			docs: []openapi.Document{
				newService([]string{"https://hr"}, "hire /employees > contactEmail"),
			},
			existing: []openapi.Step{
				consume("contactEmail"),
				{ID: "create", Path: "https://crm/customers", Outputs: []api.Name{"contactEmail"}},
			},
			want: map[api.StepID]string{"hire": "> employee_contact_email"},
		},
		{
			name: "a Mapping outranks a bare key",
			docs: []openapi.Document{
				newService([]string{"https://shop"}, "GET get-order /orders/{id} > total"),
			},
			existing: []openapi.Step{
				{
					ID:           "get-order",
					Path:         "https://shop/orders/{order_ref}",
					Method:       "GET",
					Required:     []api.Name{"order_ref"},
					Outputs:      []api.Name{"total"},
					ServiceNames: map[api.Name]string{"order_ref": "id"},
				},
				{
					ID:      "import",
					Path:    "https://shop/orders",
					Outputs: []api.Name{"id"},
				},
			},
			want: map[api.StepID]string{"get-order": "order_ref > total"},
		},
		{
			name:     "a new producer takes another name",
			docs:     []openapi.Document{customers, orders, employees},
			existing: []openapi.Step{produce("email"), consume("email")},
			want: map[api.StepID]string{
				"get-customer": "customer_id > email",
				"add-order":    "email >",
				"get-employee": "employee_id > employee_email",
			},
		},
		{
			name:     "a new producer leaves an unanalyzed consumer linked",
			docs:     []openapi.Document{customers, employees},
			existing: []openapi.Step{produce("email"), consume("email")},
			want: map[api.StepID]string{
				"get-customer": "customer_id > email",
				"get-employee": "employee_id > employee_email",
			},
		},
		{
			name:     "a new producer leaves an unanalyzed producer linked",
			docs:     []openapi.Document{orders, employees},
			existing: []openapi.Step{produce("email"), consume("email")},
			want: map[api.StepID]string{
				"add-order":    "email >",
				"get-employee": "employee_id > employee_email",
			},
		},
		{
			name:     "two registered producers of one name need review",
			docs:     []openapi.Document{customers},
			existing: []openapi.Step{produce("email"), consume("email"), lookup},
			want:     map[api.StepID]string{"get-customer": "customer_id > email!"},
		},
		{
			name:     "a qualified name survives when every name is qualified",
			naming:   openapi.NamingQualified,
			docs:     []openapi.Document{orders},
			existing: []openapi.Step{produce("customer_email"), consume("customer_email")},
			want:     map[api.StepID]string{"add-order": "customer_email >"},
		},
		{
			name:     "a bare name gains its resource when every name is qualified",
			naming:   openapi.NamingQualified,
			docs:     []openapi.Document{orders},
			existing: []openapi.Step{produce("email"), consume("email")},
			want:     map[api.StepID]string{"add-order": "order_email >"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 {
				slices.Reverse(tc.docs)
				slices.Reverse(tc.existing)
				results, err := openapi.AnalyzeLandscape(tc.docs, tc.existing, tc.naming)
				if assert.NoError(t, err) {
					assert.Equal(t, tc.want, describeResults(results))
				}
			}
		})
	}

	res, err := openapi.AnalyzeContract(openapi.ContractInput{
		Document: orders,
		Naming:   openapi.NamingAsk,
	}, []openapi.Step{produce("contact"), mapped}, nil, nil)
	if assert.NoError(t, err) {
		in := res.Operations[0].Inputs
		assert.Equal(t, "email!", describeArgs(in))
		assert.Equal(t, api.Name("contact"), in[0].SuggestedName)
	}
}

func TestRepeatedIngestion(t *testing.T) {
	gateway := func(name string) []string { return []string{"https://gw/" + name} }
	for _, docs := range [][]openapi.Document{
		{
			newService(
				gateway("orders"), "add-order /orders email orderEmail invoiceId > id status",
				"GET get-order /orders/{id} > id email total",
				"nest /customers/{customerId}/orders > id",
			),
			newService(
				gateway("customers"), "add-customer /customers name > id email",
				"DELETE drop /customers/{id} > id",
			),
			newService(
				gateway("billing"), "add-invoice /invoices orderId customerEmail email > id",
				"PUT save-invoice /invoices/{id} name customerName > name",
			),
		},
		{
			newDocument("list /orders > []", "PUT save /orders/{id} status > status"),
			newDocument("audit /audits orders orderStatus >"),
			newDocument("GET read /customers/{id} > status name", "notify /messages status name >"),
		},
	} {
		for _, naming := range []openapi.AttributeNaming{
			openapi.NamingAuto, openapi.NamingQualified,
		} {
			t.Run(string(naming), func(t *testing.T) {
				first, err := openapi.AnalyzeLandscape(docs, nil, naming)
				if !assert.NoError(t, err) {
					return
				}
				want := describeResults(first)
				if naming == openapi.NamingAuto {
					for id, text := range want {
						want[id] = strings.ReplaceAll(text, "!", "")
					}
				}
				registered := registerResults(first)
				again, err := openapi.AnalyzeLandscape(docs, registered, naming)
				if assert.NoError(t, err) {
					assert.Equal(t, want, describeResults(again))
				}
				for _, doc := range docs {
					res, err := openapi.AnalyzeContract(openapi.ContractInput{
						Document: doc,
						Naming:   naming,
					}, registered, nil, nil)
					if assert.NoError(t, err) {
						assert.Subset(t, want, describeResults([]openapi.Result{res}))
					}
				}
			})
		}
	}
}

func TestGenericRegisteredNames(t *testing.T) {
	results, err := openapi.AnalyzeLandscape([]openapi.Document{newDocument(
		"add-product /products name status > sku", "PUT save-product /products/{id} name > name",
	)}, []openapi.Step{{
		ID:      "add-customer",
		Path:    "http://crm/customers",
		Outputs: []api.Name{"customer_name", "customer_status"},
	}}, "")
	if assert.NoError(t, err) {
		assert.Equal(t, map[api.StepID]string{
			"add-product":  "name status > sku",
			"save-product": "name product_id > name=",
		}, describeResults(results))
	}
}

func TestContestedBareKey(t *testing.T) {
	registered := []openapi.Step{
		{ID: "add-order", Path: "http://shop/orders", Outputs: []api.Name{"id"}},
		{ID: "pack", Path: "http://warehouse/packs", Required: []api.Name{"id"}},
	}
	res, err := openapi.AnalyzeContract(openapi.ContractInput{
		Document: newDocument("add-order /orders > id", "GET get-order /orders/{id} > total"),
		Naming:   openapi.NamingAsk,
	}, registered, nil, nil)
	if assert.NoError(t, err) {
		out := res.Operations[0].Outputs
		assert.Equal(t, "id!", describeArgs(out))
		assert.Equal(t, api.Name("order_id"), out[0].SuggestedName)
		assert.Equal(t, "order_id", describeArgs(res.Operations[1].Inputs))
	}

	pay := openapi.ContractInput{
		Document: newDocument("pay /payments orderId > receipt"),
		Naming:   openapi.NamingAsk,
	}
	res, err = openapi.AnalyzeContract(pay, registered[:1], nil, nil)
	if assert.NoError(t, err) {
		in := res.Operations[0].Inputs
		assert.Equal(t, "order_id!", describeArgs(in))
		assert.Equal(t, api.Name("id"), in[0].SuggestedName)
	}

	pay.Naming = openapi.NamingAuto
	res, err = openapi.AnalyzeContract(pay, []openapi.Step{registered[0], {
		ID:       "ship",
		Path:     "http://ship/shipments",
		Required: []api.Name{"order_id"},
	}}, nil, nil)
	if assert.NoError(t, err) {
		assert.Equal(t, "order_id!", describeArgs(res.Operations[0].Inputs))
	}

	registered = append(registered, openapi.Step{
		ID:      "add-customer",
		Path:    "http://crm/customers",
		Outputs: []api.Name{"id"},
	})
	res, err = openapi.AnalyzeContract(openapi.ContractInput{
		Document: newDocument("add-order /orders > id"),
	}, registered, nil, nil)
	if assert.NoError(t, err) {
		assert.Equal(t, "order_id", describeArgs(res.Operations[0].Outputs))
		assert.Contains(t,
			res.Ambiguities, "multiple registered resources produce id; review every consumer "+
				"before applying")
	}
}

func TestNormalizedOutputNames(t *testing.T) {
	doc := newDocument("read /orders > customerId customer_id")
	for _, mode := range []openapi.AttributeNaming{
		openapi.NamingAuto, openapi.NamingAsk, openapi.NamingQualified,
	} {
		res, err := openapi.AnalyzeContract(openapi.ContractInput{
			Document: doc,
			Naming:   mode,
		}, nil, nil, nil)
		if !assert.NoError(t, err) || !assert.Len(t, res.Operations[0].Outputs, 2) {
			return
		}
		out := res.Operations[0].Outputs
		assert.Equal(t, "customerId", out[0].Service)
		assert.Equal(t, "customer_id", out[1].Service)
		assert.True(t, out[0].Ambiguous)
		assert.True(t, out[1].Ambiguous)
		assert.NotEmpty(t, res.Attributes[0].NameConflict)
	}
}

func TestBodyRationale(t *testing.T) {
	results, err := openapi.AnalyzeLandscape([]openapi.Document{
		newDocument("ship /shops/{shopId}/orders > []"),
		newDocument("restock /orders > []"),
	}, nil, "")
	if assert.NoError(t, err) {
		assert.Contains(t,
			results[0].Operations[0].Rationale, "named the response body as attribute shop_orders")
	}
}

func TestLandscapeRejects(t *testing.T) {
	_, err := openapi.AnalyzeLandscape([]openapi.Document{{SpecText: "openapi: ["}}, nil, "")
	assert.ErrorIs(t, err, openapi.ErrInvalidParams)

	_, err = openapi.AnalyzeLandscape([]openapi.Document{{SpecText: accountsSpec}}, nil, "urn")
	assert.ErrorIs(t, err, openapi.ErrInvalidParams)
}

func newDocument(ops ...string) openapi.Document {
	paths := map[string]any{}
	for _, op := range ops {
		head, outputs, _ := strings.Cut(op, ">")
		fields := strings.Fields(head)
		method := "post"
		if !strings.HasPrefix(fields[1], "/") {
			method = strings.ToLower(fields[0])
			fields = fields[1:]
		}
		path := fields[1]
		params := []any{}
		for part := range strings.SplitSeq(path, "/") {
			if name, ok := strings.CutPrefix(part, "{"); ok {
				params = append(params, map[string]any{
					"name":     strings.TrimSuffix(name, "}"),
					"in":       "path",
					"required": true,
					"schema":   map[string]any{"type": "string"},
				})
			}
		}
		paths[path] = map[string]any{method: map[string]any{
			"operationId": fields[0],
			"parameters":  params,
			"requestBody": newContent(fields[2:]),
			"responses":   map[string]any{"200": newContent(strings.Fields(outputs))},
		}}
	}
	return openapi.Document{Spec: map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   "Test",
			"version": "1",
		},
		"paths": paths,
	}}
}

func newService(servers []string, ops ...string) openapi.Document {
	doc := newDocument(ops...)
	urls := make([]any, len(servers))
	for i, server := range servers {
		urls[i] = map[string]any{"url": server}
	}
	doc.Spec["servers"] = urls
	return doc
}

func newContent(fields []string) map[string]any {
	content := map[string]any{}
	props := map[string]any{}
	for _, field := range fields {
		props[field] = map[string]any{"type": "string"}
		content["application/json"] = map[string]any{"schema": map[string]any{
			"type":       "object",
			"properties": props,
		}}
		if field == "[]" {
			content["application/json"] = map[string]any{"schema": map[string]any{
				"type":  "array",
				"items": map[string]any{},
			}}
		}
	}
	return map[string]any{
		"description": "test",
		"content":     content,
	}
}

func registerResults(results []openapi.Result) []openapi.Step {
	var res []openapi.Step
	for i, result := range results {
		for _, op := range result.Operations {
			st := openapi.Step{
				ID:           op.ID,
				Path:         op.Endpoint,
				Method:       op.Method,
				ServiceNames: map[api.Name]string{},
			}
			if result.BaseURL == "" {
				st.Path = "http://host-" + strconv.Itoa(i) + op.Endpoint
			}
			for _, in := range op.Inputs {
				st.Required = append(st.Required, in.Name)
				st.ServiceNames[in.Name] = in.Service
			}
			for _, out := range op.Outputs {
				if !out.Echo {
					st.Outputs = append(st.Outputs, out.Name)
					st.ServiceNames[out.Name] = out.Service
				}
			}
			res = append(res, st)
		}
	}
	return res
}

func describeResults(results []openapi.Result) map[api.StepID]string {
	res := map[api.StepID]string{}
	for _, result := range results {
		for _, op := range result.Operations {
			res[op.ID] = strings.TrimSpace(
				describeArgs(op.Inputs) + " > " + describeArgs(op.Outputs),
			)
		}
	}
	return res
}

func describeArgs(args []openapi.Arg) string {
	res := make([]string, len(args))
	for i, arg := range args {
		res[i] = string(arg.Name)
		if arg.Ambiguous {
			res[i] += "!"
		}
		if arg.Echo {
			res[i] += "="
		}
	}
	return strings.Join(res, " ")
}

func serviceNames(args []openapi.Arg) map[api.Name]string {
	res := map[api.Name]string{}
	for _, arg := range args {
		res[arg.Name] = arg.Service
	}
	return res
}
