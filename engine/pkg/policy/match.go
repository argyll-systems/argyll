package policy

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	// RequiredMatchStep carries layer facts needed to evaluate required Match gates for a Step
	RequiredMatchStep struct {
		Step      *api.Step
		Values    func(api.Name) []*api.AttributeValue
		Providers func(api.Name) ProviderSummary
		Match     api.Matcher
		Since     time.Time
	}

	// RequiredMatchSpec carries layer facts needed to evaluate required Match gates for an
	// Attribute specification
	RequiredMatchSpec struct {
		Attr     *api.AttributeSpec
		Match    api.Matcher
		Values   []*api.AttributeValue
		Provider ProviderSummary
	}

	// MatchGate is a Step's combined required Match decision, with the inputs whose gates closed it
	// in name order
	MatchGate struct {
		Unmatched []api.Name
		Status    MatchStatus
	}

	// MatchStatus classifies a required Match gate as absent, pending, open, or closed
	MatchStatus int
)

// Match gate statuses, from no gate to a closed gate
const (
	MatchNotGated MatchStatus = iota
	MatchUnknown
	MatchMatched
	MatchUnmatched

	// RequiredMatchSkipReason identifies a Step skipped by a required Match
	RequiredMatchSkipReason = "required match did not match"
)

var (
	ErrMatcherMissing = errors.New("match evaluator missing")
)

// InputHasMatch reports whether an input (required, optional, or Feed) has a non-empty match
// Predicate that should filter its candidate values
func InputHasMatch(attr *api.AttributeSpec) bool {
	return attr.IsMatchable() && attr.Match != nil && attr.Match.Source != ""
}

// MatchGateNames returns the required and Feed inputs whose Match Predicates decide whether a Step
// runs, in name order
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

// RequiredMatchStepGate combines a Step's required Match gates, evaluated once each in name order.
// An error outranks every decision, then UNMATCHED, then UNKNOWN, then MATCHED
func RequiredMatchStepGate(facts RequiredMatchStep) (MatchGate, error) {
	return matchStepGate(facts, false)
}

// RuntimeMatchStepGate waits for the providers an input still needs before testing it for a skip.
// Until then it tests only the values set at or after Since, to report their Match errors
func RuntimeMatchStepGate(facts RequiredMatchStep) (MatchGate, error) {
	return matchStepGate(facts, true)
}

// RequiredInputHasMatch reports whether a required or Feed input has a Match Predicate that is
// evaluated before the Step starts. An optional input evaluates its own while collecting
func RequiredInputHasMatch(attr *api.AttributeSpec) bool {
	return (attr.IsRequired() || attr.IsFeed()) && InputHasMatch(attr)
}

// RequiredMatchStatus evaluates one required input's Match Predicate against each candidate value
// and applies the input's collect policy to those results. collect:any accepts zero matches, so its
// evaluation reports errors and leaves the Step ungated
func RequiredMatchStatus(facts RequiredMatchSpec) (MatchStatus, error) {
	if !InputHasMatch(facts.Attr) {
		return MatchNotGated, nil
	}

	matched, unmatched, err := MatchCandidateValues(facts.Attr, facts.Values, facts.Match)
	if err != nil {
		return MatchUnknown, err
	}

	collect := facts.Attr.Collect()
	if collect == api.InputCollectAny {
		return MatchNotGated, nil
	}
	if collect == api.InputCollectAll && unmatched > 0 {
		return MatchUnmatched, nil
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

// MatchAllowsStepSkip reports whether a gate status should prune the Step instead of starting work
func MatchAllowsStepSkip(status MatchStatus) bool {
	return status == MatchUnmatched
}

// StepPrunedByRequiredMatch reports whether a skipped Step was pruned by a required Match gate
// rather than by a Step Predicate
func StepPrunedByRequiredMatch(status api.StepStatus, reason string) bool {
	return status == api.StepSkipped && reason == RequiredMatchSkipReason
}

// MatchCandidateValues returns only candidate values that satisfy a required Match Predicate, plus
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
		attr := facts.Step.Attributes[name]
		collect := attr.Collect()
		providers := facts.Providers(name)
		if terminalOnly && collect == api.InputCollectAll && !providers.AllCollectable {
			providers.Terminal = true
		}
		waiting := terminalOnly && InputWaiting(collect, providers)
		values := facts.Values(name)
		if waiting {
			values = slices.DeleteFunc(slices.Clone(values), func(v *api.AttributeValue) bool {
				return v.SetAt.Before(facts.Since)
			})
		}
		decision, err := RequiredMatchStatus(RequiredMatchSpec{
			Attr:     attr,
			Values:   values,
			Provider: providers,
			Match:    facts.Match,
		})
		if err != nil {
			return MatchGate{Status: MatchUnknown}, fmt.Errorf("%w: input %s", err, name)
		}
		if waiting && decision != MatchNotGated {
			decision = MatchUnknown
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
