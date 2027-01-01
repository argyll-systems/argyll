package policy

import (
	"math"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// Providers summarizes all planned providers at the current Flow state
func Providers(fl *api.FlowState, name api.Name) (ProviderSummary, api.Position) {
	return ProvidersAt(fl, name, math.MaxInt64)
}

// ProvidersAt returns the provider outcomes visible through seq and their latest completion. A name
// that init declares has no provider to wait for
func ProvidersAt(fl *api.FlowState, name api.Name, seq int64) (ProviderSummary, api.Position) {
	_, ok := fl.Plan.Attributes[name]
	declared := fl.HasInit(name)
	res := ProviderSummary{
		Terminal:       true,
		AllSucceeded:   true,
		AllCollectable: ok || declared,
	}
	providers := fl.Plan.ProvidersOf(name)
	if declared || len(providers) == 0 {
		return res, api.Position{At: fl.CreatedAt}
	}
	var last api.Position
	for _, sid := range providers {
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
	if _, ok := fl.Plan.Attributes[name]; !ok || fl.HasInit(name) {
		return false
	}
	providers := fl.Plan.ProvidersOf(name)
	if len(providers) == 0 {
		return true
	}
	for _, sid := range providers {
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

// BlockingProvider returns the provider whose outcome left an input unsatisfiable
func BlockingProvider(
	fl *api.FlowState, name api.Name, collect api.InputCollect,
) (api.StepID, bool) {
	firstDecides := collect == api.InputCollectAll
	var res api.StepID
	for _, sid := range fl.Plan.ProvidersOf(name) {
		ex := fl.Executions[sid]
		if !StepTerminal(ex.Status) {
			continue
		}
		if firstDecides && StepSucceeded(ex.Status) && hasValueFrom(fl, name, sid) {
			continue
		}
		earlier := ex.Completion.Within(fl.Executions[res].Completion.Seq)
		if res == "" || earlier == firstDecides {
			res = sid
		}
	}
	return res, res != ""
}

func hasValueFrom(fl *api.FlowState, name api.Name, sid api.StepID) bool {
	for _, v := range fl.AttributeValues(name) {
		if v.Step == sid {
			return true
		}
	}
	return false
}
