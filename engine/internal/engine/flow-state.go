package engine

import (
	"errors"
	"slices"
	"time"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

var (
	ErrInvalidFlowStatus = errors.New("invalid indexed flow status")
)

// GetFlowState retrieves the current state of a Flow by its ID
func (e *Engine) GetFlowState(fid api.FlowID) (api.FlowState, error) {
	state, _, err := e.GetFlowStateSeq(fid)
	return state, err
}

// GetFlowStatus retrieves the current indexed status of a Flow by its ID
func (e *Engine) GetFlowStatus(fid api.FlowID) (api.FlowStatus, error) {
	key := events.FlowKey(fid)
	status, err := e.flowStore.GetAggregateStatus(key)
	if err != nil {
		return "", err
	}
	if status == "" {
		return "", api.ErrFlowNotFound
	}

	switch api.FlowStatus(status) {
	case api.FlowActive, api.FlowCompleted, api.FlowFailed:
		return api.FlowStatus(status), nil
	default:
		return "", ErrInvalidFlowStatus
	}
}

// GetFlowEvents retrieves all events for a Flow aggregate
func (e *Engine) GetFlowEvents(fid api.FlowID) ([]*timebox.Event, error) {
	return e.flowStore.GetEvents(events.FlowKey(fid), 0)
}

// GetFlowStateSeq retrieves the current state and next sequence for a Flow
func (e *Engine) GetFlowStateSeq(fid api.FlowID) (api.FlowState, int64, error) {
	var nextSeq int64
	st, err := e.flowExec.Exec(events.FlowKey(fid),
		func(fl api.FlowState, ag *FlowAggregator) error {
			nextSeq = ag.NextSequence()
			return nil
		},
	)
	if err != nil {
		return api.FlowState{}, 0, err
	}

	if st.ID == "" {
		return api.FlowState{}, 0, api.ErrFlowNotFound
	}

	return st, nextSeq, nil
}

// GetAttribute retrieves a specific Attribute value from the Flow state, returning the value,
// whether it exists, and any error
func (e *Engine) GetAttribute(fid api.FlowID, attr api.Name) (any, bool, error) {
	fl, err := e.GetFlowState(fid)
	if err != nil {
		return nil, false, err
	}

	if av := fl.Attributes[attr]; len(av) > 0 {
		return av[0].Value, true, nil
	}
	return nil, false, nil
}

// IsFlowFailed determines if a Flow has failed by checking whether every one of its Goal sets has
// become impossible
func (e *Engine) IsFlowFailed(fl *api.FlowState) bool {
	return policy.FlowImpossible(fl, func(sid api.StepID) bool {
		return e.canStepComplete(sid, fl)
	})
}

// HasInputProvider checks if a required Attribute has at least one Step that can provide it in the
// Flow Execution Plan. Providers for a name declared by init come only from the plan
func (e *Engine) HasInputProvider(name api.Name, fl *api.FlowState) bool {
	return policy.HasInputProvider(fl, name, func(sid api.StepID) bool {
		return e.canStepComplete(sid, fl)
	})
}

func (e *Engine) areOutputsNeeded(
	sid api.StepID, fl *api.FlowState, goals []api.StepID, when time.Time,
) bool {
	if slices.Contains(goals, sid) {
		return true
	}
	scope := policy.GoalScope(fl.Plan, goals)
	return e.needsOutputs(fl.Plan.Steps[sid], fl, scope, when)
}

func (e *Engine) canStepComplete(sid api.StepID, fl *api.FlowState) bool {
	if _, ok := fl.Plan.Excluded.Satisfied[sid]; ok {
		return true
	}
	st, ok := fl.Plan.Steps[sid]
	if !ok {
		return false
	}
	ex := fl.Executions[sid]
	if policy.StepTerminal(ex.Status) {
		return policy.StepSucceeded(ex.Status)
	}

	// Let preparation record a closed gate's skip, or a broken gate's failure and its cause
	gate, err := e.matchGate(st, fl)
	if err != nil || !policy.MatchAllowsNormalDemand(gate.Status) {
		return true
	}

	for name, attr := range st.Attributes {
		if !attr.IsRequired() {
			continue
		}
		ok, err := e.inputSatisfiable(name, attr, fl)
		if err != nil {
			return true
		}
		if !ok {
			return false
		}
	}

	return true
}

func (e *Engine) inputSatisfiable(
	name api.Name, attr *api.AttributeSpec, fl *api.FlowState,
) (bool, error) {
	supplied, err := e.inputHasValue(name, attr, fl)
	if err != nil {
		return false, err
	}
	providers, _ := policy.Providers(fl, name)
	return policy.InputSatisfiable(attr.Collect(), policy.InputOutlook{
		HasInit:        fl.HasInit(name),
		HasValue:       supplied,
		AllCollectable: providers.AllCollectable,
		Providable: func() bool {
			return e.HasInputProvider(name, fl)
		},
	}), nil
}

func (e *Engine) matchGate(st *api.Step, fl *api.FlowState) (policy.MatchGate, error) {
	// A failing candidate settles its Step at once, unless only a fallback Goal still needs it
	var since time.Time
	if fl.Plan.Goals.Else == nil {
		since = fl.LastUpdated
	}
	return policy.RuntimeMatchStepGate(policy.RequiredMatchStep{
		Step:  st,
		Since: since,
		Values: func(name api.Name) []*api.AttributeValue {
			if attr := st.Attributes[name]; attr.IsFeed() {
				return []*api.AttributeValue{{Value: fl.Plan.FeedValues[attr.FeedID()]}}
			}
			return fl.AttributeValues(name)
		},
		Providers: func(name api.Name) policy.ProviderSummary {
			if st.Attributes[name].IsFeed() {
				return policy.ProviderSummary{
					Terminal:     true,
					AllSucceeded: true,
				}
			}
			providers, _ := policy.Providers(fl, name)
			return providers
		},
		Match: e.Matcher,
	})
}

func (e *Engine) needsOutputs(
	st *api.Step, fl *api.FlowState, scope util.Set[api.StepID], when time.Time,
) bool {
	for name, attr := range st.Attributes {
		if attr.IsProducer() && e.needsOutput(name, fl, scope, when) {
			return true
		}
	}
	return false
}

func (e *Engine) needsOutput(
	name api.Name, fl *api.FlowState, scope util.Set[api.StepID], when time.Time,
) bool {
	deps, ok := fl.Plan.Attributes[name]
	if !ok || len(deps.Consumers) == 0 {
		return false
	}

	for _, sid := range deps.Consumers {
		ex, ok := fl.Executions[sid]
		if !ok || !policy.StepPending(ex.Status) || !scope.Contains(sid) {
			continue
		}
		consumer := fl.Plan.Steps[sid]
		input := consumer.Attributes[name]
		if input == nil {
			continue
		}
		gate, err := e.matchGate(consumer, fl)
		if err != nil || policy.MatchAllowsStepSkip(gate.Status) {
			continue
		}
		s := e.newStepEval(sid, fl, when)
		if input.IsOptional() && s.hasOptionalDecision(name, input) {
			continue
		}
		hasValue, err := e.inputHasValue(name, input, fl)
		if err != nil {
			continue
		}
		providers, _ := policy.Providers(fl, name)
		if policy.ProviderOutputNeeded(input.Collect(), policy.InputOutlook{
			HasInit:        fl.HasInit(name),
			HasValue:       hasValue,
			AllCollectable: providers.AllCollectable,
		}) {
			return true
		}
	}
	return false
}

// inputHasValue reports whether an input has a candidate its Match Predicate accepts. A Match error
// means preparation will fail the Step with that error
func (e *Engine) inputHasValue(
	name api.Name, attr *api.AttributeSpec, fl *api.FlowState,
) (bool, error) {
	matched, _, err := policy.MatchCandidateValues(attr, fl.AttributeValues(name), e.Matcher)
	return len(matched) > 0, err
}

func hasActiveWork(fl *api.FlowState) bool {
	for _, ex := range fl.Executions {
		for _, work := range ex.WorkItems {
			if policy.WorkBlocksFlowDeactivation(work.Status) {
				return true
			}
		}
	}
	return false
}
