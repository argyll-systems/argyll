package policy_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

const repeatedRuns = 50

func TestRequiredMatchStatus(t *testing.T) {
	cfg := &api.ScriptConfig{
		Language: api.ScriptLangArgyll,
		Source:   "value.kind",
	}
	matched := func(*api.ScriptConfig, any) (bool, error) {
		return true, nil
	}
	unmatched := func(*api.ScriptConfig, any) (bool, error) {
		return false, nil
	}
	failed := func(*api.ScriptConfig, any) (bool, error) {
		return false, errors.New("boom")
	}

	tests := []struct {
		name     string
		attr     *api.AttributeSpec
		values   []*api.AttributeValue
		provider policy.ProviderSummary
		match    func(*api.ScriptConfig, any) (bool, error)
		expected policy.MatchStatus
		err      bool
	}{
		{
			name:     "not gated",
			attr:     &api.AttributeSpec{Role: api.RoleRequired},
			expected: policy.MatchNotGated,
		},
		{
			name:     "unknown without values",
			attr:     requiredMatch(cfg, api.InputCollectFirst),
			provider: policy.ProviderSummary{},
			match:    matched,
			expected: policy.MatchUnknown,
		},
		{
			name:     "matched",
			attr:     requiredMatch(cfg, api.InputCollectFirst),
			values:   matchValues(map[string]any{"kind": "email"}),
			match:    matched,
			expected: policy.MatchMatched,
		},
		{
			name:     "unmatched",
			attr:     requiredMatch(cfg, api.InputCollectFirst),
			values:   matchValues(map[string]any{"kind": "postal"}),
			provider: terminalProvider(),
			match:    unmatched,
			expected: policy.MatchUnmatched,
		},
		{
			name: "last collect waits for terminal providers",
			attr: requiredMatch(cfg, api.InputCollectLast),
			values: matchValues(
				map[string]any{"kind": "email"}, map[string]any{"kind": "postal"},
			),
			match:    matched,
			expected: policy.MatchUnknown,
		},
		{
			name: "last collect matches after terminal providers",
			attr: requiredMatch(cfg, api.InputCollectLast),
			values: matchValues(
				map[string]any{"kind": "email"}, map[string]any{"kind": "postal"},
			),
			provider: terminalProvider(),
			match:    matched,
			expected: policy.MatchMatched,
		},
		{
			name:     "some collect matches one accepted candidate",
			attr:     requiredMatch(cfg, api.InputCollectSome),
			values:   matchValues("email", "postal"),
			provider: terminalProvider(),
			match:    matchString("email"),
			expected: policy.MatchMatched,
		},
		{
			name:     "some collect closes without matches",
			attr:     requiredMatch(cfg, api.InputCollectSome),
			values:   matchValues("postal"),
			provider: terminalProvider(),
			match:    matchString("email"),
			expected: policy.MatchUnmatched,
		},
		{
			name:     "any collect leaves the step ungated",
			attr:     requiredMatch(cfg, api.InputCollectAny),
			values:   matchValues("postal"),
			provider: terminalProvider(),
			match:    matchString("email"),
			expected: policy.MatchNotGated,
		},
		{
			name:     "any collect reports an eval error",
			attr:     requiredMatch(cfg, api.InputCollectAny),
			values:   matchValues("email"),
			match:    failed,
			expected: policy.MatchUnknown,
			err:      true,
		},
		{
			name:     "all collect fails on any unmatched candidate",
			attr:     requiredMatch(cfg, api.InputCollectAll),
			values:   matchValues("email", "postal"),
			match:    matchString("email"),
			expected: policy.MatchUnmatched,
		},
		{
			name:     "all collect matches after terminal providers",
			attr:     requiredMatch(cfg, api.InputCollectAll),
			values:   matchValues("email", "email"),
			provider: terminalProvider(),
			match:    matchString("email"),
			expected: policy.MatchMatched,
		},
		{
			name:     "eval error",
			attr:     requiredMatch(cfg, api.InputCollectFirst),
			values:   matchValues("email"),
			match:    failed,
			expected: policy.MatchUnknown,
			err:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, err := policy.RequiredMatchStatus(policy.RequiredMatchSpec{
				Attr:     tt.attr,
				Values:   tt.values,
				Provider: tt.provider,
				Match:    tt.match,
			})
			assert.Equal(t, tt.err, err != nil)
			assert.Equal(t, tt.expected, status)
		})
	}
}

func TestMatchAllowsNormalDemand(t *testing.T) {
	assert.True(t, policy.MatchAllowsNormalDemand(policy.MatchNotGated))
	assert.True(t, policy.MatchAllowsNormalDemand(policy.MatchMatched))
	assert.False(t, policy.MatchAllowsNormalDemand(policy.MatchUnmatched))
}

func TestMatchCandidateForEachValues(t *testing.T) {
	cfg := &api.ScriptConfig{
		Language: api.ScriptLangArgyll,
		Source:   "match",
	}
	attr := requiredMatch(cfg, api.InputCollectAll)
	attr.Required.ForEach = true
	calls := 0

	matched, unmatched, err := policy.MatchCandidateValues(
		attr,
		matchValues("keep", "drop", "keep"),
		func(_ *api.ScriptConfig, value any) (bool, error) {
			calls++
			return value == "keep", nil
		},
	)

	assert.NoError(t, err)
	assert.Equal(t, 3, calls)
	assert.Equal(t, 1, unmatched)
	if assert.Len(t, matched, 2) {
		assert.Equal(t, "keep", matched[0].Value)
		assert.Equal(t, "keep", matched[1].Value)
	}
}

func TestMatchAllowsStepSkip(t *testing.T) {
	assert.True(t, policy.MatchAllowsStepSkip(policy.MatchUnmatched))
	assert.False(t, policy.MatchAllowsStepSkip(policy.MatchMatched))
	assert.False(t, policy.MatchAllowsStepSkip(policy.MatchNotGated))
}

func TestStepPrunedByRequiredMatch(t *testing.T) {
	assert.True(t, policy.StepPrunedByRequiredMatch(
		api.StepSkipped, policy.RequiredMatchSkipReason,
	))
	assert.False(t, policy.StepPrunedByRequiredMatch(
		api.StepCompleted, policy.RequiredMatchSkipReason,
	))
	assert.False(t, policy.StepPrunedByRequiredMatch(api.StepSkipped, "other reason"))
}

func TestMatchGateNames(t *testing.T) {
	cfg := &api.ScriptConfig{Source: "true"}
	st := &api.Step{
		Attributes: api.AttributeSpecs{
			"plain":  {Role: api.RoleRequired},
			"output": {Role: api.RoleOutput},
			"optional": {
				Role:  api.RoleOptional,
				Match: cfg,
			},
		},
	}
	assert.Empty(t, policy.MatchGateNames(st))
	st.Attributes["z"] = requiredMatch(cfg, api.InputCollectFirst)
	st.Attributes["a"] = &api.AttributeSpec{
		Role:  api.RoleFeed,
		Feed:  &api.FeedConfig{ID: "total"},
		Match: cfg,
	}
	assert.Equal(t, []api.Name{"a", "z"}, policy.MatchGateNames(st))
}

func TestRuntimeMatchError(t *testing.T) {
	for _, collect := range []api.InputCollect{
		api.InputCollectFirst, api.InputCollectLast, api.InputCollectAll, api.InputCollectSome,
		api.InputCollectAny,
	} {
		t.Run(string(collect), func(t *testing.T) {
			attr := requiredMatch(&api.ScriptConfig{Source: "true"}, collect)
			_, err := policy.RuntimeMatchStepGate(policy.RequiredMatchStep{
				Step:   &api.Step{Attributes: api.AttributeSpecs{"key": attr}},
				Values: func(api.Name) []*api.AttributeValue { return matchValues("value") },
				Providers: func(api.Name) policy.ProviderSummary {
					return policy.ProviderSummary{AllCollectable: true}
				},
				Match: func(*api.ScriptConfig, any) (bool, error) { return false, assert.AnError },
			})
			assert.ErrorIs(t, err, assert.AnError)
		})
	}
}

func TestRuntimeMatchStepGate(t *testing.T) {
	for _, tc := range []struct {
		name      string
		collect   api.InputCollect
		providers policy.ProviderSummary
		status    policy.MatchStatus
		unmatched []api.Name
	}{
		{
			name:    "any pending",
			collect: api.InputCollectAny,
			status:  policy.MatchNotGated,
		},
		{
			name:      "any terminal",
			collect:   api.InputCollectAny,
			providers: terminalProvider(),
			status:    policy.MatchNotGated,
		},
		{
			name:      "all pending",
			collect:   api.InputCollectAll,
			providers: policy.ProviderSummary{AllCollectable: true},
			status:    policy.MatchUnknown,
		},
		{
			name:      "all lost a provider",
			collect:   api.InputCollectAll,
			status:    policy.MatchUnmatched,
			unmatched: []api.Name{"key"},
		},
		{
			name:    "first has a match",
			collect: api.InputCollectFirst,
			status:  policy.MatchMatched,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attr := requiredMatch(&api.ScriptConfig{Source: "true"}, tc.collect)
			gate, err := policy.RuntimeMatchStepGate(policy.RequiredMatchStep{
				Step:      &api.Step{Attributes: api.AttributeSpecs{"key": attr}},
				Values:    func(api.Name) []*api.AttributeValue { return matchValues("value") },
				Providers: func(api.Name) policy.ProviderSummary { return tc.providers },
				Match:     matchString("value"),
			})
			assert.NoError(t, err)
			assert.Equal(t, tc.status, gate.Status)
			assert.Equal(t, tc.unmatched, gate.Unmatched)
		})
	}
}

// TestWaitingMatch checks tied arrivals while waiting and all candidates at the final decision
func TestWaitingMatch(t *testing.T) {
	values := matchValues("old", "new", "also new")
	now := time.Unix(1, 0)
	values[1].SetAt = now
	values[2].SetAt = now
	attr := requiredMatch(&api.ScriptConfig{Source: "true"}, api.InputCollectLast)
	var seen []any
	facts := policy.RequiredMatchStep{
		Step:   &api.Step{Attributes: api.AttributeSpecs{"key": attr}},
		Values: func(api.Name) []*api.AttributeValue { return values },
		Providers: func(api.Name) policy.ProviderSummary {
			return policy.ProviderSummary{}
		},
		Match: func(_ *api.ScriptConfig, value any) (bool, error) {
			seen = append(seen, value)
			return value == "old", nil
		},
		Since: now,
	}
	gate, err := policy.RuntimeMatchStepGate(facts)
	assert.NoError(t, err)
	assert.Equal(t, policy.MatchUnknown, gate.Status)
	assert.Equal(t, []any{"new", "also new"}, seen)

	seen = nil
	facts.Providers = func(api.Name) policy.ProviderSummary { return terminalProvider() }
	gate, err = policy.RuntimeMatchStepGate(facts)
	assert.NoError(t, err)
	assert.Equal(t, policy.MatchMatched, gate.Status)
	assert.Equal(t, []any{"old", "new", "also new"}, seen)
}

func TestRequiredMatchStepGate(t *testing.T) {
	cfg := &api.ScriptConfig{
		Language: api.ScriptLangArgyll,
		Source:   "value.kind",
	}
	st := &api.Step{
		Attributes: api.AttributeSpecs{
			"kind":   requiredMatch(cfg, api.InputCollectFirst),
			"region": requiredMatch(cfg, api.InputCollectFirst),
			"other":  {Role: api.RoleRequired},
		},
	}
	values := map[api.Name][]*api.AttributeValue{
		"kind":   matchValues("email"),
		"region": matchValues("us"),
	}
	valuesFor := func(name api.Name) []*api.AttributeValue {
		return values[name]
	}
	providers := func(api.Name) policy.ProviderSummary {
		return terminalProvider()
	}

	gate, err := policy.RequiredMatchStepGate(policy.RequiredMatchStep{
		Step:      st,
		Values:    valuesFor,
		Providers: providers,
		Match: func(_ *api.ScriptConfig, value any) (bool, error) {
			return value == "email" || value == "us", nil
		},
	})
	assert.NoError(t, err)
	assert.Equal(t, policy.MatchGate{Status: policy.MatchMatched}, gate)

	gate, err = policy.RequiredMatchStepGate(policy.RequiredMatchStep{
		Step:      st,
		Values:    valuesFor,
		Providers: providers,
		Match:     matchString("email"),
	})
	assert.NoError(t, err)
	assert.Equal(t, policy.MatchGate{
		Unmatched: []api.Name{"region"},
		Status:    policy.MatchUnmatched,
	}, gate)

	gate, err = policy.RequiredMatchStepGate(policy.RequiredMatchStep{
		Step:      st,
		Values:    valuesFor,
		Providers: providers,
		Match:     matchString("none"),
	})
	assert.NoError(t, err)
	assert.Equal(t, []api.Name{"kind", "region"}, gate.Unmatched)

	gate, err = policy.RequiredMatchStepGate(policy.RequiredMatchStep{
		Step: st,
		Values: func(name api.Name) []*api.AttributeValue {
			if name == "region" {
				return nil
			}
			return values[name]
		},
		Providers: func(name api.Name) policy.ProviderSummary {
			if name == "region" {
				return policy.ProviderSummary{}
			}
			return terminalProvider()
		},
		Match: matchString("email"),
	})
	assert.NoError(t, err)
	assert.Equal(t, policy.MatchUnknown, gate.Status)
}

func TestRequiredMatchStepGateErrorPrecedence(t *testing.T) {
	cfg := &api.ScriptConfig{
		Language: api.ScriptLangArgyll,
		Source:   "value",
	}
	st := &api.Step{
		Attributes: api.AttributeSpecs{
			"closed": requiredMatch(cfg, api.InputCollectFirst),
			"broken": requiredMatch(cfg, api.InputCollectFirst),
		},
	}
	errBroken := errors.New("broken")
	for range repeatedRuns {
		gate, err := policy.RequiredMatchStepGate(policy.RequiredMatchStep{
			Step: st,
			Values: func(name api.Name) []*api.AttributeValue {
				return matchValues(string(name))
			},
			Providers: func(api.Name) policy.ProviderSummary {
				return terminalProvider()
			},
			Match: func(_ *api.ScriptConfig, value any) (bool, error) {
				if value == "broken" {
					return false, errBroken
				}
				return false, nil
			},
		})
		assert.ErrorIs(t, err, errBroken)
		assert.Equal(t, policy.MatchGate{Status: policy.MatchUnknown}, gate)
	}
}

func TestMatchCandidateValuesMissingMatcher(t *testing.T) {
	attr := requiredMatch(&api.ScriptConfig{
		Language: api.ScriptLangArgyll,
		Source:   "value",
	}, api.InputCollectFirst)
	_, _, err := policy.MatchCandidateValues(attr, matchValues("x"), nil)
	assert.ErrorIs(t, err, policy.ErrMatcherMissing)
}

func matchString(want string) func(*api.ScriptConfig, any) (bool, error) {
	return func(_ *api.ScriptConfig, value any) (bool, error) {
		return value == want, nil
	}
}

func matchValues(values ...any) []*api.AttributeValue {
	res := make([]*api.AttributeValue, 0, len(values))
	for _, value := range values {
		res = append(res, &api.AttributeValue{Value: value})
	}
	return res
}

func terminalProvider() policy.ProviderSummary {
	return policy.ProviderSummary{
		Terminal:     true,
		AllSucceeded: true,
	}
}

func requiredMatch(cfg *api.ScriptConfig, collect api.InputCollect) *api.AttributeSpec {
	return &api.AttributeSpec{
		Role:     api.RoleRequired,
		Required: &api.RequiredConfig{Collect: collect},
		Match:    cfg,
	}
}
