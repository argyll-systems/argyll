package script_test

import (
	"testing"

	"github.com/argyll-systems/argyll/engine/internal/engine/script"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type benchCase struct {
	name  string
	argEx string
}

// compilePadding varies a source so repeated compiles miss the script cache
const compilePadding = 64

// matchDoc is the shape a Space selector sees: stable Step metadata
var matchDoc = map[string]any{
	"tags": []any{
		"domain:payments", "capability:create", "environment:production",
		"market:europe", "tier:gold", "example",
	},
	"type":     "service",
	"handling": "standard",
	"attributes": map[string]any{
		"score":  map[string]any{"role": "output", "compensated": false},
		"amount": map[string]any{"role": "required", "compensated": false},
	},
}

// predicateArgs is the shape a Step predicate sees: its input arguments
var predicateArgs = api.Args{
	"user_info": map[string]any{
		"id": "u-1", "name": "Alice", "account_type": "business",
		"credit_limit": 5000.0,
	},
	"product_info": map[string]any{
		"name": "Professional Laptop", "price": 2499.0, "in_stock": true,
	},
	"quantity": 3.0,
}

var predicateStep = &api.Step{
	Attributes: api.AttributeSpecs{
		"user_info":    {Role: api.RoleRequired},
		"product_info": {Role: api.RoleRequired},
		"quantity":     {Role: api.RoleRequired},
	},
}

// matchCases evaluate one document, as Space selectors and attribute matches do
var matchCases = []benchCase{
	{
		name:  "SingleTag",
		argEx: `"domain:payments" in value.tags`,
	},
	{
		name:  "TagAnd",
		argEx: `"domain:payments" in value.tags && "environment:production" in value.tags`,
	},
	{
		name:  "TagOr",
		argEx: `"market:europe" in value.tags || "market:all" in value.tags`,
	},
	{
		name: "QBETwoTerms",
		argEx: `("domain:payments" in value.tags && "tier:gold" in value.tags) || ("domain:risk" ` +
			`in value.tags && "environment:production" in value.tags)`,
	},
	{
		name:  "TagMiss",
		argEx: `"domain:nonexistent" in value.tags`,
	},
	{
		name: "NestedMetadata",
		argEx: `"domain:payments" in value.tags && value.type=="service" && ` +
			`value.handling=="standard" && value.attributes.score.role=="output" && ` +
			`value.attributes.score.compensated==false`,
	},
	{
		name: "AttributeRoles",
		argEx: `value.attributes.score.role == "output" || value.attributes.amount.role == ` +
			`"required"`,
	},
}

// predicateCases evaluate a Step's input arguments
var predicateCases = []benchCase{
	{
		name:  "FieldEquals",
		argEx: `product_info.name=="Professional Laptop"`,
	},
	{
		name:  "NumericCompare",
		argEx: `quantity>1 && user_info.credit_limit>=product_info.price`,
	},
	{
		name:  "MultiField",
		argEx: `user_info.account_type=="business" && product_info.in_stock==true && quantity<=10`,
	},
}

func BenchmarkMatch(b *testing.B) {
	env := script.NewArgExEnv()

	for _, c := range matchCases {
		comp := compileForBench(b, env, script.MatchStep, c.argEx)

		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := evalMatch(env, comp, matchDoc); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkPredicate(b *testing.B) {
	env := script.NewArgExEnv()

	for _, c := range predicateCases {
		comp := compileForBench(b, env, predicateStep, c.argEx)

		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, err := evalPredicate(env, comp, predicateStep, predicateArgs)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkMatchParallel(b *testing.B) {
	env := script.NewArgExEnv()
	comp := compileForBench(b, env, script.MatchStep, matchCases[0].argEx)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := evalMatch(env, comp, matchDoc); err != nil {
				b.Error(err)
				return
			}
		}
	})
}

// BenchmarkCompile measures per-script compilation, hoisting environment setup out of the loop
// and defeating the script cache with a distinct but semantically identical source per iteration
func BenchmarkCompile(b *testing.B) {
	env := script.NewArgExEnv()

	for _, c := range matchCases {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				i++
				compileForBench(b, env, script.MatchStep, padArgEx(c.argEx, i))
			}
		})
	}
}

// BenchmarkNewEnv measures one-time environment construction
func BenchmarkNewEnv(b *testing.B) {
	b.Run("lua", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			script.NewLuaEnv()
		}
	})
	b.Run("ArgEx", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			script.NewArgExEnv()
		}
	})
}

func compileForBench(
	b *testing.B, env script.Environment, st *api.Step, src string,
) script.Compiled {
	b.Helper()
	c, err := env.Compile(st, &api.ScriptConfig{Source: src})
	if err != nil {
		b.Fatal(err)
	}
	return c
}

func padArgEx(src string, i int) string {
	var pad [compilePadding]byte
	for bit := range pad {
		pad[bit] = ' '
		if uint64(i)>>bit&1 != 0 {
			pad[bit] = '\t'
		}
	}
	return string(pad[:]) + src
}
