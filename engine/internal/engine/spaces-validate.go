package engine

import (
	"fmt"
	"maps"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

func (e *Engine) validateSpaceSubFlows(cat *api.CatalogState, newStep *api.Step) error {
	steps := stepsIncluding(cat, newStep)
	for _, id := range slices.Sorted(maps.Keys(steps)) {
		st := steps[id]
		if st.Flow == nil || st.Flow.SpaceID == api.NoSpace {
			continue
		}
		sp, ok := cat.Spaces.Defined[st.Flow.SpaceID]
		if !ok {
			return fmt.Errorf("%w: %s", api.ErrSpaceNotFound, st.Flow.SpaceID)
		}
		if err := e.validateSubFlowGoals(steps, st, sp); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) validateSpaceGoals(cat *api.CatalogState, sp api.Space) error {
	for _, id := range slices.Sorted(maps.Keys(cat.Steps)) {
		st := cat.Steps[id]
		if st.Flow == nil || st.Flow.SpaceID != sp.ID {
			continue
		}
		if err := e.validateSubFlowGoals(cat.Steps, st, sp); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) validateSubFlowGoals(steps api.Steps, st *api.Step, sp api.Space) error {
	for _, goalID := range st.Flow.Goals.AllSteps() {
		goal, ok := steps[goalID]
		if !ok {
			return fmt.Errorf("%w: %s", api.ErrStepNotFound, goalID)
		}
		matches, err := e.spaceMatches(sp, goal)
		if err != nil {
			return err
		}
		if !matches {
			return fmt.Errorf("%w: %s", ErrSpaceGoalExcluded, goalID)
		}
	}
	return nil
}

func spaceSubFlow(cat *api.CatalogState, spaceID api.SpaceID) (api.StepID, bool) {
	for _, id := range slices.Sorted(maps.Keys(cat.Steps)) {
		if f := cat.Steps[id].Flow; f != nil && f.SpaceID == spaceID {
			return id, true
		}
	}
	return "", false
}

func spaceFeed(cat *api.CatalogState, spaceID api.SpaceID) (api.FeedID, bool) {
	for _, id := range slices.Sorted(maps.Keys(cat.Feeds)) {
		if cat.Feeds[id].SpaceID == spaceID {
			return id, true
		}
	}
	return "", false
}

func spaceSubFlowGoal(cat *api.CatalogState, goalID api.StepID) (api.StepID, bool) {
	for _, id := range slices.Sorted(maps.Keys(cat.Steps)) {
		f := cat.Steps[id].Flow
		if f != nil && f.SpaceID != api.NoSpace && slices.Contains(f.Goals.AllSteps(), goalID) {
			return id, true
		}
	}
	return "", false
}
