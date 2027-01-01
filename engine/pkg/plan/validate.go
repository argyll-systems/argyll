package plan

import (
	"fmt"
	"maps"
	"slices"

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
	gate := policy.MatchUnknown
	if child == nil {
		gate = p.newBuilder(&scope{init: pl.Init}).gate(st).Status
	}
	if !policy.ValidChildPlan(goals, child, gate) {
		return nil, nil, fmt.Errorf("%w: invalid child plan for %s", api.ErrInvalidPlan, st.ID)
	}
	if child == nil {
		return nil, nil, nil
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
	steps := slices.Sorted(maps.Keys(pl.Steps))
	for _, sid := range steps {
		st := pl.Steps[sid]
		for _, name := range slices.Sorted(maps.Keys(st.Attributes)) {
			attr := st.Attributes[name]
			if !attr.IsConsumer() || b.hasInit(name) {
				continue
			}
			consumed.Add(name)
			edges := pl.Attributes[name]
			hasProviders := edges != nil && len(edges.Providers) > 0
			if hasProviders && !linked[name].Contains(sid) && !b.gateClosed(st) {
				return fmt.Errorf("%w: missing consumer %s for %q", api.ErrInvalidPlan, sid, name)
			}
			if hasProviders || required.Contains(name) {
				continue
			}
			if b.needsExternalInput(st, attr) {
				return fmt.Errorf("%w: step %s lacks required input %q",
					api.ErrInvalidPlan, sid, name)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(required)) {
		if deferred != nil && !b.hasInit(name) && !consumed.Contains(name) {
			return fmt.Errorf("%w: undeclared child input %q", api.ErrInvalidPlan, name)
		}
	}
	for _, sid := range steps {
		st := pl.Steps[sid]
		for _, name := range slices.Sorted(maps.Keys(st.Attributes)) {
			attr := st.Attributes[name]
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

// Avoid evaluating match scripts when the input needs no value
func (b *builder) needsExternalInput(st *api.Step, attr *api.AttributeSpec) bool {
	if !policy.RequiredInputMissing(attr) {
		return false
	}
	return policy.ExternalInput(attr, b.gate(st).Status, false)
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
			return fmt.Errorf("%w: %s", api.ErrGoalNotFound, goalID)
		}
	}
	return nil
}
