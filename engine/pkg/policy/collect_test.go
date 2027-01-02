package policy_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

func TestExternalInput(t *testing.T) {
	plain := &api.AttributeSpec{Role: api.RoleRequired}
	optional := &api.AttributeSpec{Role: api.RoleOptional}
	cfg := &api.ScriptConfig{Source: "true"}
	gated := requiredMatch(cfg, api.InputCollectFirst)
	anyOf := requiredMatch(cfg, api.InputCollectAny)

	for _, tt := range []struct {
		name     string
		input    *api.AttributeSpec
		gate     policy.MatchStatus
		declared bool
		external bool
	}{
		{name: "optional", input: optional, gate: policy.MatchMatched, declared: true},
		{name: "required", input: plain, gate: policy.MatchNotGated, external: true},
		{name: "deferred", input: plain, gate: policy.MatchUnknown, declared: true},
		{name: "gate input", input: gated, gate: policy.MatchUnknown, external: true},
		{name: "closed", input: gated, gate: policy.MatchUnmatched},
		{name: "init", input: gated, gate: policy.MatchUnmatched, declared: true, external: true},
		{name: "any", input: anyOf, gate: policy.MatchMatched},
		{name: "any init", input: anyOf, gate: policy.MatchMatched, declared: true, external: true},
		{name: "any deferred", input: anyOf, gate: policy.MatchUnknown, declared: true},
		{name: "any closed", input: anyOf, gate: policy.MatchUnmatched, declared: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.external, policy.ExternalInput(tt.input, tt.gate, tt.declared))
		})
	}
}

func TestCollectsList(t *testing.T) {
	for collect, list := range map[api.InputCollect]bool{
		api.InputCollectAny:   true,
		api.InputCollectSome:  true,
		api.InputCollectAll:   true,
		api.InputCollectFirst: false,
		api.InputCollectLast:  false,
	} {
		t.Run(string(collect), func(t *testing.T) {
			assert.Equal(t, list, policy.CollectsList(collect))
		})
	}
}

func TestOptionalFallback(t *testing.T) {
	open := policy.ProviderSummary{AllCollectable: true}
	done := terminalProvider()
	for _, tt := range []struct {
		name     string
		collect  api.InputCollect
		state    policy.ProviderSummary
		expired  bool
		fallback bool
	}{
		{name: "expired", collect: api.InputCollectAll, state: open, expired: true, fallback: true},
		{name: "pending", collect: api.InputCollectAll, state: open},
		{name: "impossible", collect: api.InputCollectAll, fallback: true},
		{name: "any pending", collect: api.InputCollectAny},
		{name: "any expired", collect: api.InputCollectAny, expired: true, fallback: true},
		{name: "some pending", collect: api.InputCollectSome},
		{name: "some done", collect: api.InputCollectSome, state: done, fallback: true},
		{name: "more possible", collect: api.InputCollectLast},
		{name: "done", collect: api.InputCollectLast, state: done, fallback: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := policy.OptionalFallback(tt.collect, tt.expired, tt.state)
			assert.Equal(t, tt.fallback, got)
		})
	}
}

func TestRequiredCompletion(t *testing.T) {
	first := api.Position{Seq: 1}
	last := api.Position{Seq: 2}
	ex := api.Executions{"a": {Completion: first}}
	values := []*api.AttributeValue{{Step: "a"}}
	for collect, want := range map[api.InputCollect]api.Position{
		api.InputCollectFirst: first,
		api.InputCollectAll:   last,
	} {
		t.Run(string(collect), func(t *testing.T) {
			assert.Equal(t, want, policy.RequiredCompletion(collect, values, last, ex))
		})
	}
}

func TestRequiresAllProviders(t *testing.T) {
	for collect, all := range map[api.InputCollect]bool{
		api.InputCollectAll:   true,
		api.InputCollectFirst: false,
		api.InputCollectLast:  false,
		api.InputCollectSome:  false,
		api.InputCollectAny:   false,
	} {
		t.Run(string(collect), func(t *testing.T) {
			assert.Equal(t, all, policy.RequiresAllProviders(collect))
		})
	}
}

func TestCollectWindow(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		timeout int64
		arrival []time.Duration
		count   int
		end     time.Duration
	}{
		{
			name:    "empty",
			timeout: 1000,
			end:     time.Second,
		},
		{
			name:    "already available",
			timeout: 1000,
			arrival: []time.Duration{-time.Second, 0},
			count:   2,
			end:     time.Second,
		},
		{
			name:    "each arrival extends",
			timeout: 1000,
			arrival: []time.Duration{500 * time.Millisecond, 1200 * time.Millisecond},
			count:   2,
			end:     2200 * time.Millisecond,
		},
		{
			name:    "a gap closes permanently",
			timeout: 1000,
			arrival: []time.Duration{
				500 * time.Millisecond, 1600 * time.Millisecond,
				1700 * time.Millisecond,
			},
			count: 1,
			end:   1500 * time.Millisecond,
		},
		{
			name:    "expiry boundary",
			timeout: 1000,
			arrival: []time.Duration{time.Second},
			end:     time.Second,
		},
		{
			name:    "zero does not wait",
			arrival: []time.Duration{0, time.Nanosecond},
			count:   1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var values []*api.AttributeValue
			for _, at := range tt.arrival {
				values = append(values, &api.AttributeValue{
					SetAt: base.Add(at),
				})
			}
			seen := 0
			got, at, err := policy.CollectWindow(
				base, tt.timeout, values, func(*api.AttributeValue) (bool, error) {
					seen++
					return true, nil
				},
			)
			assert.NoError(t, err)
			assert.Len(t, got, tt.count)
			assert.Equal(t, tt.count, seen)
			assert.Equal(t, base.Add(tt.end), at)
		})
	}

	t.Run("rejected arrivals do not extend", func(t *testing.T) {
		values := []*api.AttributeValue{{SetAt: base.Add(500 * time.Millisecond)}}
		got, at, err := policy.CollectWindow(
			base, 1000, values, func(*api.AttributeValue) (bool, error) { return false, nil },
		)
		assert.NoError(t, err)
		assert.Empty(t, got)
		assert.Equal(t, base.Add(time.Second), at)
	})

	t.Run("error", func(t *testing.T) {
		_, _, err := policy.CollectWindow(
			base, 1000, []*api.AttributeValue{{SetAt: base}},
			func(*api.AttributeValue) (bool, error) { return false, assert.AnError },
		)
		assert.ErrorIs(t, err, assert.AnError)
	})
}

func TestRequiredInputMissing(t *testing.T) {
	for _, tt := range []struct {
		name    string
		input   *api.AttributeSpec
		missing bool
	}{
		{name: "first", input: requiredMatch(nil, api.InputCollectFirst), missing: true},
		{name: "some", input: requiredMatch(nil, api.InputCollectSome), missing: true},
		{name: "any", input: requiredMatch(nil, api.InputCollectAny)},
		{name: "optional", input: &api.AttributeSpec{Role: api.RoleOptional}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.missing, policy.RequiredInputMissing(tt.input))
		})
	}
}

func TestResolvedValues(t *testing.T) {
	values := []*api.AttributeValue{{Step: "a"}, {Step: "b"}, {Step: "c"}}
	for _, tt := range []struct {
		collect  api.InputCollect
		expected []*api.AttributeValue
	}{
		{collect: api.InputCollectFirst, expected: values[:1]},
		{collect: api.InputCollectLast, expected: values[2:]},
		{collect: api.InputCollectSome, expected: values},
		{collect: api.InputCollectAny, expected: values},
		{collect: api.InputCollectAll, expected: values},
	} {
		t.Run(string(tt.collect), func(t *testing.T) {
			assert.Equal(t, tt.expected, policy.ResolvedValues(tt.collect, values))
			assert.Empty(t, policy.ResolvedValues(tt.collect, nil))
		})
	}
}

func TestProviderDemandReadsValues(t *testing.T) {
	for _, collect := range []api.InputCollect{
		api.InputCollectFirst, api.InputCollectLast, api.InputCollectAll, api.InputCollectSome,
		api.InputCollectAny,
	} {
		required := &api.AttributeSpec{
			Role:     api.RoleRequired,
			Required: &api.RequiredConfig{Collect: collect},
		}
		optional := &api.AttributeSpec{
			Role:     api.RoleOptional,
			Optional: &api.OptionalConfig{Collect: collect},
		}
		first := collect == api.InputCollectFirst
		assert.Equal(t, first, policy.ProviderDemandReadsValues(required))
		assert.True(t, policy.ProviderDemandReadsValues(optional))
	}
}

func TestProviderOutputNeeded(t *testing.T) {
	assert.False(t, policy.ProviderOutputNeeded(api.InputCollectFirst, policy.InputOutlook{
		HasValue:       true,
		AllCollectable: true,
	}))
	assert.True(t, policy.ProviderOutputNeeded(api.InputCollectFirst, policy.InputOutlook{
		HasValue:       false,
		AllCollectable: true,
	}))
	assert.True(t, policy.ProviderOutputNeeded(api.InputCollectLast, policy.InputOutlook{
		HasValue:       true,
		AllCollectable: true,
	}))
	assert.True(t, policy.ProviderOutputNeeded(api.InputCollectSome, policy.InputOutlook{
		HasValue:       true,
		AllCollectable: true,
	}))
	assert.True(t, policy.ProviderOutputNeeded(api.InputCollectAny, policy.InputOutlook{
		HasValue:       true,
		AllCollectable: true,
	}))
	assert.True(t, policy.ProviderOutputNeeded(api.InputCollectAll, policy.InputOutlook{
		HasValue:       true,
		AllCollectable: true,
	}))
	assert.False(t, policy.ProviderOutputNeeded(api.InputCollectAll, policy.InputOutlook{
		HasValue:       true,
		AllCollectable: false,
	}))
	assert.False(t, policy.ProviderOutputNeeded(api.InputCollectAll, policy.InputOutlook{
		HasInit:        true,
		HasValue:       false,
		AllCollectable: true,
	}))
}

func TestRequiredInputsAvailable(t *testing.T) {
	st := &api.Step{
		Attributes: api.AttributeSpecs{
			"input": {Role: api.RoleRequired},
			"out":   {Role: api.RoleOutput},
		},
	}

	assert.True(t, policy.RequiredInputsAvailable(st, func(name api.Name) bool {
		return name == "input"
	}))
	assert.False(t, policy.RequiredInputsAvailable(st, func(api.Name) bool {
		return false
	}))
}

func TestStepOutputsSatisfied(t *testing.T) {
	st := &api.Step{
		Attributes: api.AttributeSpecs{
			"in":  {Role: api.RoleRequired},
			"out": {Role: api.RoleOutput},
		},
	}

	assert.True(t, policy.StepOutputsSatisfied(st, func(name api.Name) bool {
		return name == "out"
	}))
	assert.False(t, policy.StepOutputsSatisfied(st, func(api.Name) bool {
		return false
	}))
	assert.False(t, policy.StepOutputsSatisfied(&api.Step{}, func(api.Name) bool {
		return true
	}))
}

func TestStepInputGuaranteed(t *testing.T) {
	assert.True(t, policy.StepInputGuaranteed(&api.AttributeSpec{
		Role: api.RoleRequired,
	}))
	assert.True(t, policy.StepInputGuaranteed(&api.AttributeSpec{
		Role: api.RoleConst,
	}))
	assert.True(t, policy.StepInputGuaranteed(&api.AttributeSpec{
		Role: api.RoleOptional,
		Optional: &api.OptionalConfig{
			Default: "true",
		},
	}))
	assert.False(t, policy.StepInputGuaranteed(&api.AttributeSpec{
		Role: api.RoleOptional,
	}))
}

func TestInputFulfilled(t *testing.T) {
	terminal := policy.ProviderSummary{
		Terminal:     true,
		AllSucceeded: true,
	}
	incomplete := policy.ProviderSummary{
		Terminal:     false,
		AllSucceeded: true,
	}
	partial := policy.ProviderSummary{
		Terminal:     true,
		AllSucceeded: false,
	}

	first := api.InputCollectFirst
	assert.True(t, policy.InputFulfilled(first, 1, incomplete, false))
	assert.False(t, policy.InputFulfilled(first, 0, terminal, false))
	assert.False(t, policy.InputFulfilled(first, 0, terminal, true))

	last := api.InputCollectLast
	assert.True(t, policy.InputFulfilled(last, 1, terminal, false))
	assert.False(t, policy.InputFulfilled(last, 1, incomplete, false))
	assert.False(t, policy.InputFulfilled(last, 0, terminal, true))

	some := api.InputCollectSome
	assert.True(t, policy.InputFulfilled(some, 1, partial, false))
	assert.False(t, policy.InputFulfilled(some, 1, incomplete, false))
	assert.False(t, policy.InputFulfilled(some, 0, terminal, false))
	assert.False(t, policy.InputFulfilled(some, 0, terminal, true))

	anyOf := api.InputCollectAny
	assert.True(t, policy.InputFulfilled(anyOf, 1, terminal, false))
	assert.False(t, policy.InputFulfilled(anyOf, 1, incomplete, false))
	assert.True(t, policy.InputFulfilled(anyOf, 1, partial, false))
	assert.True(t, policy.InputFulfilled(anyOf, 0, terminal, false))
	assert.False(t, policy.InputFulfilled(anyOf, 0, incomplete, false))
	assert.True(t, policy.InputFulfilled(anyOf, 0, terminal, true))

	all := api.InputCollectAll
	assert.True(t, policy.InputFulfilled(all, 1, terminal, false))
	assert.False(t, policy.InputFulfilled(all, 1, incomplete, false))
	assert.False(t, policy.InputFulfilled(all, 1, partial, false))
	assert.False(t, policy.InputFulfilled(all, 0, terminal, false))
	assert.True(t, policy.InputFulfilled(all, 0, terminal, true))
}

func TestInputSatisfiable(t *testing.T) {
	yes := func() bool { return true }
	no := func() bool { return false }
	modes := []api.InputCollect{api.InputCollectFirst, api.InputCollectLast, api.InputCollectSome}

	for _, collect := range modes {
		assert.True(t, policy.InputSatisfiable(collect, policy.InputOutlook{
			HasValue:   true,
			Providable: no,
		}))
		assert.True(t, policy.InputSatisfiable(collect, policy.InputOutlook{
			Providable: yes,
		}))
		assert.False(t, policy.InputSatisfiable(collect, policy.InputOutlook{
			Providable: no,
		}))
		assert.False(t, policy.InputSatisfiable(collect, policy.InputOutlook{
			HasInit:    true,
			Providable: no,
		}))
	}

	all := api.InputCollectAll
	assert.True(t, policy.InputSatisfiable(all, policy.InputOutlook{
		HasValue:       true,
		AllCollectable: true,
		Providable:     no,
	}))
	assert.True(t, policy.InputSatisfiable(all, policy.InputOutlook{
		AllCollectable: true,
		Providable:     yes,
	}))
	assert.False(t, policy.InputSatisfiable(all, policy.InputOutlook{
		HasValue:   true,
		Providable: yes,
	}))
	assert.False(t, policy.InputSatisfiable(all, policy.InputOutlook{
		AllCollectable: true,
		Providable:     no,
	}))
	assert.True(t, policy.InputSatisfiable(all, policy.InputOutlook{
		HasInit:        true,
		AllCollectable: true,
		Providable:     no,
	}))

	assert.True(t, policy.InputSatisfiable(api.InputCollectAny, policy.InputOutlook{
		Providable: no,
	}))
}

func TestFulfilledAt(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	done := base.Add(time.Hour)
	values := []*api.AttributeValue{
		{Value: "a", SetAt: base.Add(time.Minute)},
		{Value: "b", SetAt: base.Add(3 * time.Minute)},
		{Value: "c", SetAt: base.Add(2 * time.Minute)},
	}

	assert.Equal(t, base.Add(time.Minute), policy.FulfilledAt(api.InputCollectFirst, values, done))
	for _, collect := range []api.InputCollect{
		api.InputCollectLast, api.InputCollectAll, api.InputCollectSome, api.InputCollectAny,
	} {
		t.Run(string(collect), func(t *testing.T) {
			assert.Equal(t, done, policy.FulfilledAt(collect, values, done))
			at := base.Add(3 * time.Minute)
			if collect == api.InputCollectLast {
				at = values[len(values)-1].SetAt
			}
			assert.Equal(t, at, policy.FulfilledAt(collect, values, base))
			assert.Equal(t, at, policy.FulfilledAt(collect, values, time.Time{}))
		})
	}
	assert.Equal(t, done, policy.FulfilledAt(api.InputCollectAny, nil, done))
}

func TestResolveInputValue(t *testing.T) {
	values := []*api.AttributeValue{
		{Value: "a"},
		{Value: "b"},
	}

	val, ok := policy.ResolveInputValue(api.InputCollectFirst, values)
	assert.True(t, ok)
	assert.Equal(t, "a", val)

	val, ok = policy.ResolveInputValue(api.InputCollectLast, values)
	assert.True(t, ok)
	assert.Equal(t, "b", val)

	val, ok = policy.ResolveInputValue(api.InputCollectSome, values)
	assert.True(t, ok)
	assert.Equal(t, []any{"a", "b"}, val)

	val, ok = policy.ResolveInputValue(api.InputCollectAny, values)
	assert.True(t, ok)
	assert.Equal(t, []any{"a", "b"}, val)

	val, ok = policy.ResolveInputValue(api.InputCollectAll, values)
	assert.True(t, ok)
	assert.Equal(t, []any{"a", "b"}, val)

	_, ok = policy.ResolveInputValue(api.InputCollectFirst, nil)
	assert.False(t, ok)

	_, ok = policy.ResolveInputValue(api.InputCollectLast, nil)
	assert.False(t, ok)

	_, ok = policy.ResolveInputValue(api.InputCollectSome, nil)
	assert.False(t, ok)

	val, ok = policy.ResolveInputValue(api.InputCollectAny, nil)
	assert.True(t, ok)
	assert.Equal(t, []any{}, val)

	val, ok = policy.ResolveInputValue(api.InputCollectAll, nil)
	assert.True(t, ok)
	assert.Equal(t, []any{}, val)
}
