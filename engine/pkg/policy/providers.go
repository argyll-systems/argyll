package policy

import (
	"math"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// Providers summarizes all planned providers at the current Flow state
func Providers(fl *api.FlowState, name api.Name) (ProviderSummary, api.Completion) {
	return ProvidersAt(fl, name, math.MaxInt64)
}

// ProvidersAt returns the provider outcomes visible through seq and their latest completion
func ProvidersAt(fl *api.FlowState, name api.Name, seq int64) (ProviderSummary, api.Completion) {
	deps, ok := fl.Plan.Attributes[name]
	res := ProviderSummary{
		Terminal:       true,
		AllSucceeded:   true,
		AllCollectable: ok,
	}
	if !ok || len(deps.Providers) == 0 {
		return res, api.Completion{At: fl.CreatedAt}
	}
	var last api.Completion
	for _, sid := range deps.Providers {
		ex := fl.Executions[sid]
		if !StepTerminal(ex.Status) || !ex.Completion.Within(seq) {
			res.Terminal = false
			continue
		}
		last = last.Latest(ex.Completion)
		if !StepSucceeded(ex.Status) || !hasValueFrom(fl, name, sid) {
			res.AllCollectable = false
		}
	}
	res.AllSucceeded = res.Terminal && res.AllCollectable
	return res, last
}

// HasInputProvider checks for a retained output or a provider that can still complete
func HasInputProvider(fl *api.FlowState, name api.Name, canComplete func(api.StepID) bool) bool {
	deps, ok := fl.Plan.Attributes[name]
	if !ok {
		return false
	}
	if len(deps.Providers) == 0 {
		return !fl.HasInit(name)
	}
	for _, sid := range deps.Providers {
		ex := fl.Executions[sid]
		if !StepTerminal(ex.Status) && canComplete(sid) {
			return true
		}
		if _, ok := ex.Outputs[name]; ok && StepSucceeded(ex.Status) {
			return true
		}
	}
	return false
}

func hasValueFrom(fl *api.FlowState, name api.Name, sid api.StepID) bool {
	for _, v := range fl.AttributeValues(name) {
		if v.Step == sid {
			return true
		}
	}
	return false
}
