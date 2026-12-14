package plan

import (
	"fmt"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

// ValidateChild returns the child template with known init and the names bound at dispatch
func ValidateChild(
	pl *api.ExecutionPlan, st *api.Step, goals *api.Goals, match api.Matcher,
) (*api.ExecutionPlan, util.Set[api.Name], error) {
	child := pl.Children[st.ID]
	if goals == nil && child == nil {
		return nil, nil, nil
	}
	p := newPlanning(&Request{Match: match}, strictProviders)
	for _, attr := range st.Attributes {
		if attr.IsFeed() {
			id := attr.FeedID()
			p.feeds[id] = feedRead{value: pl.FeedValues[id]}
		}
	}
	if child == nil && p.newBuilder(&scope{init: pl.Init}).gateClosed(st) {
		return nil, nil, nil
	}
	if child == nil || goals == nil || !goals.Equal(&child.Goals) {
		return nil, nil, fmt.Errorf("%w: invalid child plan for %s", api.ErrInvalidPlan, st.ID)
	}
	init, unknown, err := p.childInit(st)
	if err != nil {
		return nil, nil, err
	}
	return child.SetInit(init), unknown, nil
}

// ValidateDependencies checks the wiring and external inputs of a structurally valid plan
func ValidateDependencies(
	pl *api.ExecutionPlan, deferred util.Set[api.Name], match api.Matcher,
) error {
	if err := pl.ValidateSatisfied(deferred.Contains); err != nil {
		return err
	}
	p := newPlanning(&Request{Match: match}, strictProviders)
	for id, value := range pl.FeedValues {
		p.feeds[id] = feedRead{value: value}
	}
	b := p.newBuilder(&scope{
		init:    pl.Init,
		unknown: deferred,
	})
	linked := linkedSteps(pl.Attributes)
	required := util.SetOf(pl.Required...)
	consumed := util.Set[api.Name]{}
	for sid, st := range pl.Steps {
		for name, attr := range st.Attributes {
			if !attr.IsConsumer() || b.hasInit(name) {
				continue
			}
			consumed.Add(name)
			edges := pl.Attributes[name]
			if edges != nil && len(edges.Providers) > 0 {
				if !linked[name].Contains(sid) && !b.gateClosed(st) {
					return fmt.Errorf("%w: missing consumer %s for %q",
						api.ErrInvalidPlan, sid, name)
				}
				continue
			}
			if !required.Contains(name) && b.needsExternalInput(st, attr) {
				return fmt.Errorf("%w: step %s lacks required input %q",
					api.ErrInvalidPlan, sid, name)
			}
		}
	}
	for name := range required {
		if deferred != nil && !b.hasInit(name) && !consumed.Contains(name) {
			return fmt.Errorf("%w: undeclared child input %q", api.ErrInvalidPlan, name)
		}
	}
	for sid, st := range pl.Steps {
		for name, attr := range st.Attributes {
			if !attr.IsProducer() || !consumed.Contains(name) || linked[name].Contains(sid) {
				continue
			}
			if !b.gateClosed(st) {
				return fmt.Errorf("%w: missing provider %s for %q", api.ErrInvalidPlan, sid, name)
			}
		}
	}
	return nil
}

func (b *builder) needsExternalInput(st *api.Step, attr *api.AttributeSpec) bool {
	if !attr.IsRequired() || !policy.RequiredInputMissing(attr, false) {
		return false
	}
	gate := b.gate(st)
	return policy.MatchAllowsNormalDemand(gate.Status) ||
		gate.Status == policy.MatchUnknown && policy.RequiredInputHasMatch(attr)
}

// Each Step declares one role per name, already checked by ValidateStructure
func linkedSteps(graph api.AttributeGraph) map[api.Name]util.Set[api.StepID] {
	res := make(map[api.Name]util.Set[api.StepID], len(graph))
	for name, edges := range graph {
		ids := util.SetOf(edges.Providers...)
		for _, sid := range edges.Consumers {
			ids.Add(sid)
		}
		res[name] = ids
	}
	return res
}

func validateGoals(steps api.Steps, goals api.Goals) error {
	if !goals.Valid() {
		return api.ErrGoalsRequired
	}
	for _, goalID := range goals.AllSteps() {
		if _, ok := steps[goalID]; !ok {
			return api.ErrGoalNotFound
		}
	}
	return nil
}
