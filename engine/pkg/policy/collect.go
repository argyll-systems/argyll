package policy

import (
	"time"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	// ProviderSummary records whether providers have settled and supplied the input
	ProviderSummary struct {
		// Terminal is true when every planned provider has reached a terminal Step state, whether
		// successful, failed, or skipped
		Terminal bool

		// AllSucceeded is true when every planned provider completed successfully and produced a
		// value for the collected Attribute
		AllSucceeded bool

		// AllCollectable requires an init declaration, or plan edges and a value from every
		// terminal provider
		AllCollectable bool
	}

	// InputOutlook describes what a pending Step's required input has and what its providers can
	// still deliver
	InputOutlook struct {
		HasInit        bool
		HasValue       bool
		AllCollectable bool
		Providable     func() bool
	}
)

// RequiredInputMissing reports whether an input needs a value when init and providers supply none
func RequiredInputMissing(attr *api.AttributeSpec) bool {
	return attr.IsRequired() && attr.Collect() != api.InputCollectAny
}

// ExternalInput reports whether the plan must list an input in Required. A closed gate retains only
// the declared inputs that determine it. An unknown gate defers normal demand
func ExternalInput(attr *api.AttributeSpec, gate MatchStatus, declared bool) bool {
	if !attr.IsRequired() {
		return false
	}
	gates := InputHasMatch(attr) && attr.Collect() != api.InputCollectAny
	if MatchAllowsStepSkip(gate) {
		return declared && gates
	}
	if !declared && !RequiredInputMissing(attr) {
		return false
	}
	return MatchAllowsNormalDemand(gate) || gates
}

// RequiresAllProviders reports whether planning must keep every available provider for the
// Attribute. collect:all cannot be satisfied by a subset of providers, unlike the other modes
func RequiresAllProviders(collect api.InputCollect) bool {
	return collect == api.InputCollectAll
}

// RequiredInputsAvailable reports whether required values are speculatively available
func RequiredInputsAvailable(st *api.Step, available func(api.Name) bool) bool {
	for name, attr := range st.Attributes {
		if RequiredInputMissing(attr) && !available(name) {
			return false
		}
	}
	return true
}

// StepOutputsSatisfied reports whether a Step's declared outputs are already satisfied. A Step with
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
	if attr.IsRequired() || attr.IsConst() || attr.IsFeed() {
		return true
	}
	return attr.IsOptional() && attr.OptionalDefault() != ""
}

// ProviderDemandReadsValues reports whether an input's candidates can change its demand for more
// provider outputs
func ProviderDemandReadsValues(attr *api.AttributeSpec) bool {
	return attr.IsOptional() || attr.Collect() == api.InputCollectFirst
}

// ProviderOutputNeeded reports whether a provider should still run for a pending consumer of this
// Attribute. An init declaration always answers for it. Without one, collect:first stops at the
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
	switch collect {
	case api.InputCollectAll, api.InputCollectSome, api.InputCollectAny:
		return true
	default:
		return false
	}
}

// OptionalFallback reports whether an unfulfilled optional input can stop waiting
func OptionalFallback(collect api.InputCollect, expired bool, providers ProviderSummary) bool {
	return expired || providers.Terminal ||
		collect == api.InputCollectAll && !providers.AllCollectable
}

// InputWaiting reports whether a collect mode needs providers that have not finished, whatever the
// values so far
func InputWaiting(collect api.InputCollect, providers ProviderSummary) bool {
	return collect != api.InputCollectFirst && !providers.Terminal
}

// InputFulfilled applies collect-mode semantics over value count and provider state. collect:any
// resolves with whatever its settled providers supplied, and an init declaration lets collect:all
// resolve with zero values
func InputFulfilled(
	collect api.InputCollect, valueCount int, providers ProviderSummary, hasInit bool,
) bool {
	switch collect {
	case api.InputCollectAny:
		return providers.Terminal
	case api.InputCollectLast, api.InputCollectSome:
		return valueCount > 0 && providers.Terminal
	case api.InputCollectAll:
		return (valueCount > 0 || hasInit) && providers.Terminal && providers.AllSucceeded
	default: // api.InputCollectFirst
		return valueCount > 0
	}
}

// InputSatisfiable reports whether a required input can still be satisfied. An init declaration
// satisfies collect:all even with zero values
func InputSatisfiable(collect api.InputCollect, o InputOutlook) bool {
	switch collect {
	case api.InputCollectAny:
		return true
	case api.InputCollectAll:
		return o.AllCollectable && (o.HasInit || o.HasValue || o.Providable())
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

// FulfilledAt returns when a fulfilled input became ready, which anchors its optional deadlines
func FulfilledAt(
	collect api.InputCollect, values []*api.AttributeValue, completedAt time.Time,
) time.Time {
	var at time.Time
	switch collect {
	case api.InputCollectLast:
		at = values[len(values)-1].SetAt
	case api.InputCollectAll, api.InputCollectSome, api.InputCollectAny:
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
	accept func(*api.AttributeValue) (bool, error),
) ([]*api.AttributeValue, time.Time, error) {
	gap := time.Duration(timeoutMS) * time.Millisecond
	at := anchor.Add(gap)
	var accepted []*api.AttributeValue
	for _, value := range values {
		expired := !value.SetAt.Before(at)
		if timeoutMS == 0 {
			expired = value.SetAt.After(anchor)
		}
		if expired {
			break
		}
		ok, err := accept(value)
		if err != nil {
			return nil, time.Time{}, err
		}
		if !ok {
			continue
		}
		accepted = append(accepted, value)
		if next := value.SetAt.Add(gap); next.After(at) {
			at = next
		}
	}
	return accepted, at, nil
}

// ResolveInputValue selects a collect mode's argument from already-filtered values, where
// collect:any and collect:all resolve zero values to an empty list. Callers apply any deadline
// cutoff or Match filtering first
func ResolveInputValue(collect api.InputCollect, values []*api.AttributeValue) (any, bool) {
	resolved := ResolvedValues(collect, values)
	if len(resolved) == 0 && collect != api.InputCollectAll && collect != api.InputCollectAny {
		return nil, false
	}
	if !CollectsList(collect) {
		return resolved[0].Value, true
	}
	res := make([]any, 0, len(resolved))
	for _, v := range resolved {
		res = append(res, v.Value)
	}
	return res, true
}

// ResolvedValues returns the already-filtered values that a collect mode's argument draws from
func ResolvedValues(collect api.InputCollect, values []*api.AttributeValue) []*api.AttributeValue {
	if CollectsList(collect) || len(values) == 0 {
		return values
	}
	if collect == api.InputCollectLast {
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
