package policy

import (
	"errors"
	"fmt"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	// RequiredMatchStep carries layer facts needed to evaluate required match gates for a step
	RequiredMatchStep struct {
		Step      *api.Step
		Values    func(api.Name) []*api.AttributeValue
		Providers func(api.Name) ProviderSummary
		Match     api.Matcher
	}

	// RequiredMatchSpec carries layer facts needed to evaluate required match gates for an
	// attribute specification
	RequiredMatchSpec struct {
		Attr     *api.AttributeSpec
		Match    api.Matcher
		Values   []*api.AttributeValue
		Provider ProviderSummary
	}

	// MatchGate is a step's combined required match decision, with the inputs whose gates closed it
	// in name order
	MatchGate struct {
		Unmatched []api.Name
		Status    MatchStatus
	}

	// MatchStatus classifies a required match gate as absent, pending, open, or closed
	MatchStatus int
)

// Match gate statuses, from no gate to a closed gate
const (
	MatchNotGated MatchStatus = iota
	MatchUnknown
	MatchMatched
	MatchUnmatched

	// RequiredMatchSkipReason identifies a Step skipped by a required match
	RequiredMatchSkipReason = "required match did not match"
)

var (
	ErrMatcherMissing = errors.New("match evaluator missing")
)

// InputHasMatch reports whether an input (required, optional, or feed) has a non-empty match
// predicate that should filter its candidate values
func InputHasMatch(attr *api.AttributeSpec) bool {
	return attr.IsMatchable() && attr.Match != nil && attr.Match.Source != ""
}

// MatchGateNames returns the required and Feed inputs that gate a Step, in name order
func MatchGateNames(st *api.Step) []api.Name {
	var names []api.Name
	for name, attr := range st.Attributes {
		if RequiredInputHasMatch(attr) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// RequiredMatchStepGate combines a step's required match gates, evaluated once each in name order.
// An error outranks every decision, then UNMATCHED, then UNKNOWN, then MATCHED
func RequiredMatchStepGate(facts RequiredMatchStep) (MatchGate, error) {
	return matchStepGate(facts, false)
}

// RuntimeMatchStepGate waits for terminal providers before testing each input for a skip
func RuntimeMatchStepGate(facts RequiredMatchStep) (MatchGate, error) {
	return matchStepGate(facts, true)
}

// RequiredInputHasMatch reports whether a required or feed input has a match predicate that gates
// step-level readiness and skip decisions. An optional input's match predicate filters its
// candidates but never gates the step
func RequiredInputHasMatch(attr *api.AttributeSpec) bool {
	return (attr.IsRequired() || attr.IsFeed()) && InputHasMatch(attr)
}

// RequiredMatchStatus evaluates one required input's match predicate against each candidate value
// and applies the input's collect policy to those results
func RequiredMatchStatus(facts RequiredMatchSpec) (MatchStatus, error) {
	if !InputHasMatch(facts.Attr) {
		return MatchNotGated, nil
	}

	matched, unmatched, err := MatchCandidateValues(facts.Attr, facts.Values, facts.Match)
	if err != nil {
		return MatchUnknown, err
	}

	collect := facts.Attr.Collect()
	if collect == api.InputCollectNone && len(matched) > 0 {
		return MatchUnmatched, nil
	}
	if collect == api.InputCollectAll && unmatched > 0 {
		return MatchUnmatched, nil
	}
	// A collect:some gate opens on the first match, before the full list is ready
	if collect == api.InputCollectSome {
		collect = api.InputCollectFirst
	}
	if InputFulfilled(collect, len(matched), facts.Provider, false) {
		return MatchMatched, nil
	}
	if facts.Provider.Terminal {
		return MatchUnmatched, nil
	}
	return MatchUnknown, nil
}

// MatchAllowsNormalDemand reports whether a gate status allows non-gate required inputs to demand
// their producers
func MatchAllowsNormalDemand(status MatchStatus) bool {
	return status == MatchNotGated || status == MatchMatched
}

// MatchAllowsStepSkip reports whether a gate status should prune the step instead of starting work
func MatchAllowsStepSkip(status MatchStatus) bool {
	return status == MatchUnmatched
}

// StepPrunedByRequiredMatch reports whether a skipped step was pruned by a required match gate
// rather than by a step predicate
func StepPrunedByRequiredMatch(status api.StepStatus, reason string) bool {
	return status == api.StepSkipped && reason == RequiredMatchSkipReason
}

// MatchCandidateValues returns only candidate values that satisfy a required match predicate, plus
// the count of candidates that were evaluated and failed
func MatchCandidateValues(
	attr *api.AttributeSpec, values []*api.AttributeValue, match api.Matcher,
) ([]*api.AttributeValue, int, error) {
	if !InputHasMatch(attr) {
		return values, 0, nil
	}
	if match == nil {
		return nil, 0, ErrMatcherMissing
	}

	matched := make([]*api.AttributeValue, 0, len(values))
	unmatched := 0
	for _, val := range values {
		ok, err := match(attr.Match, val.Value)
		if err != nil {
			return nil, 0, err
		}
		if ok {
			matched = append(matched, val)
			continue
		}
		unmatched++
	}
	return matched, unmatched, nil
}

func matchStepGate(facts RequiredMatchStep, terminalOnly bool) (MatchGate, error) {
	res := MatchGate{Status: MatchNotGated}
	for _, name := range MatchGateNames(facts.Step) {
		providers := facts.Providers(name)
		if terminalOnly && !providers.Terminal {
			res.Status = MatchUnknown
			continue
		}
		attr := facts.Step.Attributes[name]
		decision, err := RequiredMatchStatus(RequiredMatchSpec{
			Attr:     attr,
			Values:   facts.Values(name),
			Provider: providers,
			Match:    facts.Match,
		})
		if err != nil {
			return MatchGate{Status: MatchUnknown}, fmt.Errorf("%w: input %s", err, name)
		}
		switch decision {
		case MatchUnmatched:
			res.Unmatched = append(res.Unmatched, name)
		case MatchUnknown:
			res.Status = MatchUnknown
		case MatchMatched:
			if res.Status == MatchNotGated {
				res.Status = MatchMatched
			}
		}
	}
	if len(res.Unmatched) > 0 {
		res.Status = MatchUnmatched
	}
	return res, nil
}
