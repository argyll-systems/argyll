package engine

import (
	"fmt"
	"maps"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	attrCycleWalker struct {
		deps  api.AttributeGraph
		steps api.Steps
		stack stepSet
		done  stepSet
	}

	flowCycleWalker struct {
		steps    api.Steps
		children func(*api.Step) (*api.Goals, error)
		stack    stepSet
		done     stepSet
	}

	stepSet = util.Set[api.StepID]
)

func (w *attrCycleWalker) check(sid api.StepID) error {
	if w.done.Contains(sid) {
		return nil
	}
	if w.stack.Contains(sid) {
		return fmt.Errorf("%w: step %s", api.ErrCircularDependency, sid)
	}

	w.stack.Add(sid)
	defer w.stack.Remove(sid)

	attrs := w.steps[sid].Attributes
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		edges := w.deps[name]
		if !attrs[name].IsConsumer() || edges == nil {
			continue
		}
		for _, providerID := range edges.Providers {
			if err := w.check(providerID); err != nil {
				return err
			}
		}
	}

	w.done.Add(sid)
	return nil
}

func (w *flowCycleWalker) check(sid api.StepID) error {
	if w.done.Contains(sid) {
		return nil
	}
	if w.stack.Contains(sid) {
		return fmt.Errorf("%w: step %s", api.ErrCircularDependency, sid)
	}

	st, ok := w.steps[sid]
	if !ok {
		return nil
	}
	childIDs, err := w.children(st)
	if err != nil {
		return err
	}
	if childIDs == nil {
		w.done.Add(sid)
		return nil
	}

	w.stack.Add(sid)
	defer w.stack.Remove(sid)

	for _, goalID := range childIDs.AllSteps() {
		if err := w.check(goalID); err != nil {
			return err
		}
	}

	w.done.Add(sid)
	return nil
}

func detectPlanCycles(pl *api.ExecutionPlan) error {
	w := &attrCycleWalker{
		deps:  pl.Attributes,
		steps: pl.Steps,
		stack: stepSet{},
		done:  stepSet{},
	}
	for _, name := range slices.Sorted(maps.Keys(pl.Attributes)) {
		for _, sid := range pl.Attributes[name].Providers {
			if err := w.check(sid); err != nil {
				return err
			}
		}
	}
	return nil
}

func detectStepCycles(
	cat *api.CatalogState, newStep *api.Step, children func(*api.Step) (*api.Goals, error),
) error {
	if err := detectAttributeCycles(cat, newStep); err != nil {
		return err
	}
	return detectFlowCycles(cat, newStep, children)
}

func detectAttributeCycles(cat *api.CatalogState, newStep *api.Step) error {
	deps := cat.Attributes
	if existing, ok := cat.Steps[newStep.ID]; ok {
		deps = deps.RemoveStep(existing)
	}
	w := &attrCycleWalker{
		deps:  deps.AddStep(newStep),
		steps: stepsIncluding(cat, newStep),
		stack: stepSet{},
		done:  stepSet{},
	}
	return w.check(newStep.ID)
}

func detectFlowCycles(
	cat *api.CatalogState, newStep *api.Step, children func(*api.Step) (*api.Goals, error),
) error {
	steps := stepsIncluding(cat, newStep)
	w := &flowCycleWalker{
		steps:    steps,
		children: children,
		stack:    stepSet{},
		done:     stepSet{},
	}
	for _, sid := range slices.Sorted(maps.Keys(steps)) {
		if err := w.check(sid); err != nil {
			return err
		}
	}
	return nil
}
