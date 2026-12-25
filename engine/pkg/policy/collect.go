package policy

import (
	"time"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	// ProviderSummary records whether providers have settled and supplied the input
	ProviderSummary struct {
		// Terminal is true when every planned provider has reached a terminal step state, whether
		// successful, failed, or skipped
		Terminal bool

		// AllSucceeded is true when every planned provider completed successfully and produced a
		// value for the collected attribute
		AllSucceeded bool

		// AllCollectable requires plan edges and a value from every terminal provider
		AllCollectable bool
	}

	// InputOutlook describes what a pending step's required input has and what its providers can
	// still deliver
	InputOutlook struct {
		HasInit        bool
		HasValue       bool
		AllCollectable bool
		Providable     func() bool
	}
)

// InitBlocksRuntime reports whether init values block a required input. An ungated collect:none
// waits for absence, so any value blocks it. A match predicate decides a gated one through its
// gate instead, and optional inputs fall back
func InitBlocksRuntime(attr *api.AttributeSpec, hasValues bool) bool {
	return hasValues &&
		attr.IsRequired() &&
		attr.Collect() == api.InputCollectNone &&
		!InputHasMatch(attr)
}

// RequiredInputMissing reports whether an input needs a value when init and providers supply none
func RequiredInputMissing(attr *api.AttributeSpec) bool {
	return attr.IsRequired() && attr.Collect() != api.InputCollectNone
}

// ExternalInput reports whether the plan must list an input in Required. A closed gate retains only
// the declared inputs that determine it. An unknown gate defers normal demand
func ExternalInput(attr *api.AttributeSpec, gate MatchStatus, declared bool) bool {
	if !attr.IsRequired() {
		return false
	}
	if MatchAllowsStepSkip(gate) {
		return declared && InputHasMatch(attr)
	}
	if !declared && !RequiredInputMissing(attr) {
		return false
	}
	return MatchAllowsNormalDemand(gate) || InputHasMatch(attr)
}

// RequiresAllProviders reports whether planning must keep every available provider for the
// attribute. collect:all cannot be satisfied by a subset of providers, unlike first, last, or some
func RequiresAllProviders(collect api.InputCollect) bool {
	return collect == api.InputCollectAll
}

// RequiredInputsAvailable reports whether required values are speculatively available. collect:none
// waits for absence instead
func RequiredInputsAvailable(st *api.Step, available func(api.Name) bool) bool {
	for name, attr := range st.Attributes {
		if RequiredInputMissing(attr) && !available(name) {
			return false
		}
	}
	return true
}

// StepOutputsSatisfied reports whether a step's declared outputs are already satisfied. A step with
// no declared outputs is not satisfied by output state
func StepOutputsSatisfied(st *api.Step, satisfied func(api.Name) bool) bool {
	hasOutputs := false
	for name, attr := range st.Attributes {
		if !attr.IsProducer() {
			continue
		}
		hasOutputs = true
		if !satisfied(name) {
			return false
		}
	}
	return hasOutputs
}

// StepInputGuaranteed reports whether a parent will pass the input to its child Flow
func StepInputGuaranteed(attr *api.AttributeSpec) bool {
	if attr.Collect() == api.InputCollectNone {
		return false
	}
	if attr.IsRequired() || attr.IsConst() || attr.IsFeed() {
		return true
	}
	return attr.IsOptional() && attr.OptionalDefault() != ""
}

// ProviderOutputNeeded reports whether a provider should still run for a pending consumer of this
// attribute. An init declaration always answers for it. Without one, collect:first stops at the
// first value and others continue
func ProviderOutputNeeded(collect api.InputCollect, o InputOutlook) bool {
	if o.HasInit {
		return false
	}
	if collect == api.InputCollectAll && !o.AllCollectable {
		return false
	}
	return !o.HasValue || collect != api.InputCollectFirst
}

// CollectsList reports whether the input resolves to a list of candidate values
func CollectsList(collect api.InputCollect) bool {
	return collect == api.InputCollectAll || collect == api.InputCollectSome
}

// OptionalFallback reports whether an unfulfilled optional input can stop waiting
func OptionalFallback(
	collect api.InputCollect, expired bool, count int, providers ProviderSummary,
) bool {
	if expired || providers.Terminal {
		return true
	}
	switch collect {
	case api.InputCollectNone:
		return count > 0
	case api.InputCollectAll:
		return !providers.AllCollectable
	}
	return false
}

// InputFulfilled applies collect-mode semantics over value count and provider state. An init
// declaration lets collect:some and collect:all resolve with zero values
func InputFulfilled(
	collect api.InputCollect, valueCount int, providers ProviderSummary, hasInit bool,
) bool {
	collected := valueCount > 0 || hasInit
	switch collect {
	case api.InputCollectNone:
		return providers.Terminal && valueCount == 0
	case api.InputCollectLast:
		return valueCount > 0 && providers.Terminal
	case api.InputCollectSome:
		return collected && providers.Terminal
	case api.InputCollectAll:
		return collected && providers.Terminal && providers.AllSucceeded
	default: // api.InputCollectFirst
		return valueCount > 0
	}
}

// InputSatisfiable reports whether a required input can still be satisfied. An init declaration
// satisfies collect:some and collect:all even with zero values
func InputSatisfiable(collect api.InputCollect, o InputOutlook) bool {
	switch collect {
	case api.InputCollectNone:
		return !o.HasValue
	case api.InputCollectAll:
		return o.AllCollectable && (o.HasInit || o.HasValue || o.Providable())
	case api.InputCollectSome:
		return o.HasInit || o.HasValue || o.Providable()
	default:
		return o.HasValue || o.Providable()
	}
}

// RequiredCompletion anchors a fulfilled first input to its first matching value. Other collection
// modes wait for the last provider
func RequiredCompletion(
	collect api.InputCollect, values []*api.AttributeValue, last api.Position,
	executions api.Executions,
) api.Position {
	if collect == api.InputCollectFirst && len(values) > 0 {
		return executions[values[0].Step].Completion
	}
	return last
}

// FulfilledAt returns when a fulfilled input became ready, which anchors its optional deadlines.
// collect:none is ready when its providers finished
func FulfilledAt(
	collect api.InputCollect, values []*api.AttributeValue, completedAt time.Time,
) time.Time {
	var at time.Time
	switch collect {
	case api.InputCollectNone:
		return completedAt
	case api.InputCollectLast:
		at = values[len(values)-1].SetAt
	case api.InputCollectAll, api.InputCollectSome:
		at = lastSetAt(values)
	default: // api.InputCollectFirst
		return values[0].SetAt
	}
	if completedAt.After(at) {
		return completedAt
	}
	return at
}

// CollectWindow returns values accepted before expiry and the resulting inactivity deadline. An
// expired window cannot be extended by later values
func CollectWindow(
	anchor time.Time, timeoutMS int64, values []*api.AttributeValue,
) ([]*api.AttributeValue, time.Time) {
	gap := time.Duration(timeoutMS) * time.Millisecond
	at := anchor.Add(gap)
	for i, value := range values {
		if timeoutMS == 0 {
			if value.SetAt.After(anchor) {
				return values[:i], at
			}
			continue
		}
		if !value.SetAt.Before(at) {
			return values[:i], at
		}
		if next := value.SetAt.Add(gap); next.After(at) {
			at = next
		}
	}
	return values, at
}

// ResolveInputValue selects a collect mode's argument from already-filtered values, where
// collect:some and collect:all resolve zero values to an empty list. Callers apply any deadline
// cutoff or match filtering first
func ResolveInputValue(collect api.InputCollect, values []*api.AttributeValue) (any, bool) {
	resolved := ResolvedValues(collect, values)
	if CollectsList(collect) {
		res := make([]any, 0, len(resolved))
		for _, v := range resolved {
			res = append(res, v.Value)
		}
		return res, true
	}
	if len(resolved) == 0 {
		return nil, false
	}
	return resolved[0].Value, true
}

// ResolvedValues returns the already-filtered values that a collect mode's argument draws from
func ResolvedValues(collect api.InputCollect, values []*api.AttributeValue) []*api.AttributeValue {
	if CollectsList(collect) || len(values) == 0 {
		return values
	}
	switch collect {
	case api.InputCollectNone:
		return nil
	case api.InputCollectLast:
		return values[len(values)-1:]
	}
	return values[:1]
}

func lastSetAt(values []*api.AttributeValue) time.Time {
	var at time.Time
	for _, v := range values {
		if !v.SetAt.IsZero() && (at.IsZero() || v.SetAt.After(at)) {
			at = v.SetAt
		}
	}
	return at
}
