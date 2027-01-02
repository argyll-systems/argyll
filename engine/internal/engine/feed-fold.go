package engine

import (
	"errors"
	"maps"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

var (
	ErrFeedFoldFailed = errors.New("feed fold failed")
)

func (tx storeTx) feedTx(f *api.Feed, fn func(*FeedAggregator) error) (api.FeedState, error) {
	return tx.Exec(tx.feedExec, events.FeedKey(f.ID, f.Version()),
		func(_ api.FeedState, ag *FeedAggregator) error {
			return fn(ag)
		},
	)
}

type foldCompletedFeedsArgs struct {
	step    *api.Step
	outputs api.Args
	metrics api.Args
}

// foldCompletedFeeds folds a just-completed Step's Metrics, and its outputs when nothing can
// compensate them, since they are final from this moment
func (tx *flowTx) foldCompletedFeeds(args foldCompletedFeedsArgs) error {
	if len(tx.Value().Plan.Feeds) == 0 {
		return nil
	}
	comp, err := tx.steps.Compensator(args.step)
	if err != nil {
		return err
	}
	nested := policy.MetricsAwaitChildren(args.step.Type, api.StepCompleted)
	if nested && comp == nil {
		if err := tx.foldFeeds(args.step.ID, args.outputs); err != nil {
			return err
		}
	}
	switch {
	case nested:
		return tx.foldFlowStepMetrics(args.step.ID)
	case comp != nil:
		return tx.foldFeeds(args.step.ID, args.metrics)
	default:
		return tx.foldFeeds(args.step.ID, args.outputs.Apply(args.metrics))
	}
}

// foldSettledFeeds folds, at deactivation, the outputs of completed Steps with a compensator whose
// work was not compensated
func (tx *flowTx) foldSettledFeeds() error {
	fl := tx.Value()
	if len(fl.Plan.Feeds) == 0 {
		return nil
	}
	for _, sid := range slices.Sorted(maps.Keys(fl.Executions)) {
		ex := fl.Executions[sid]
		st, ok := fl.Plan.Steps[sid]
		if !ok || !policy.StepSucceeded(ex.Status) {
			continue
		}
		comp, err := tx.steps.Compensator(st)
		if err != nil {
			return err
		}
		if comp == nil {
			continue
		}
		outputs := tx.collectStepOutputs(prepareWorkForFold(ex.WorkItems), st)
		if err := tx.foldFeeds(sid, outputs); err != nil {
			return err
		}
	}
	return nil
}

// foldFlowStepMetrics folds a finished Flow Step's Metrics once every Flow beneath it has
// deactivated, since only then has every descendant reported its usage
func (tx *flowTx) foldFlowStepMetrics(sid api.StepID) error {
	fl := tx.Value()
	if fl.Plan == nil || len(fl.Plan.Feeds) == 0 {
		return nil
	}
	ex := fl.Executions[sid]
	outcome, ok := finishedOutcome(ex.Status)
	if !ok {
		return nil
	}
	done, err := tx.descendantsDeactivated(sid)
	if err != nil || !done {
		return err
	}
	return tx.foldFeeds(sid, tx.stepMetrics(fl.Plan.Steps[sid], outcome))
}

func (tx *flowTx) foldAncestorStepMetrics() error {
	fl := tx.Value()
	target := &parentWork{}
	ok, err := readParentMeta(&fl, target)
	if !ok || err != nil {
		return err
	}
	_, err = tx.flowTx(target.fs.FlowID, func(parentTx *flowTx) error {
		if err := parentTx.foldFlowStepMetrics(target.fs.StepID); err != nil {
			return err
		}
		if parentTx.Value().DeactivatedAt.IsZero() {
			return nil
		}
		return parentTx.foldAncestorStepMetrics()
	})
	return err
}

func (tx *flowTx) descendantsDeactivated(sid api.StepID) (bool, error) {
	fs := api.FlowStep{
		FlowID: tx.flowID,
		StepID: sid,
	}
	for tkn := range tx.Value().Executions[sid].WorkItems {
		var done bool
		_, err := tx.flowTx(childFlowID(fs, tkn), func(child *flowTx) error {
			var err error
			done, err = child.treeDeactivated()
			return err
		})
		if err != nil || !done {
			return false, err
		}
	}
	return true, nil
}

func (tx *flowTx) treeDeactivated() (bool, error) {
	fl := tx.Value()
	if fl.ID == "" {
		return true, nil
	}
	if fl.DeactivatedAt.IsZero() {
		return false, nil
	}
	for sid, st := range fl.Plan.Steps {
		if st.Type != api.StepTypeFlow {
			continue
		}
		if done, err := tx.descendantsDeactivated(sid); err != nil || !done {
			return false, err
		}
	}
	return true, nil
}

func (tx *flowTx) foldFeeds(sid api.StepID, outputs api.Args) error {
	fl := tx.Value()
	for _, id := range slices.Sorted(maps.Keys(fl.Plan.Feeds)) {
		pf := fl.Plan.Feeds[id]
		if !slices.Contains(pf.Sources, sid) {
			continue
		}
		f := pf.Feed
		matched := api.Args{}
		for _, name := range f.Attributes {
			if v, ok := outputs[name]; ok {
				matched[name] = v
			}
		}
		if len(matched) == 0 {
			continue
		}
		if err := tx.foldFeed(f, sid, matched); err != nil {
			return err
		}
	}
	return nil
}

func (tx *flowTx) foldFeed(f *api.Feed, sid api.StepID, outputs api.Args) error {
	version := f.Version()
	_, err := tx.feedTx(f, func(ag *FeedAggregator) error {
		current, err := feedValue(f, ag.Value())
		if err != nil {
			return err
		}
		next, err := tx.evaluateFold(f, outputs.Set(api.FeedCurrent, current))
		if err == nil && util.EqualJSON(current, next) {
			return nil
		}
		if err == nil {
			err = events.Raise(ag, api.EventTypeFeedFolded,
				api.FeedFoldedEvent{
					Value:   next,
					FeedID:  f.ID,
					Version: version,
				},
			)
		}
		if err == nil {
			return nil
		}
		return events.Raise(ag, api.EventTypeFeedFoldFailed,
			api.FeedFoldFailedEvent{
				Outputs: outputs,
				FeedID:  f.ID,
				Version: version,
				FlowID:  tx.flowID,
				StepID:  sid,
				Error:   err.Error(),
			},
		)
	})
	return err
}

func (e *Engine) evaluateFold(f *api.Feed, args api.Args) (any, error) {
	res, err := e.scripts.Evaluate(feedFoldStep(f), f.Fold, args)
	if err != nil {
		return nil, errors.Join(ErrFeedFoldFailed, err)
	}
	return res, nil
}

// feedFoldStep builds the synthetic Step a Fold compiles against, exposing the Feed's current value
// and each of its Attributes
func feedFoldStep(f *api.Feed) *api.Step {
	attrs := api.AttributeSpecs{
		api.FeedCurrent: {Role: api.RoleRequired},
	}
	for _, name := range f.Attributes {
		attrs[name] = &api.AttributeSpec{Role: api.RoleRequired}
	}
	return &api.Step{
		ID:         api.StepID("feed:" + string(f.ID)),
		Attributes: attrs,
	}
}

func feedValue(f *api.Feed, state api.FeedState) (any, error) {
	if state.Version != "" {
		return state.Value, nil
	}
	return f.SeedValue()
}

func prepareWorkForFold(items api.WorkItems) api.WorkItems {
	res := maps.Clone(items)
	for tkn, work := range items {
		if policy.WorkEffectStands(work.Status) {
			res[tkn] = work.SetStatus(api.WorkSucceeded)
		}
	}
	return res
}

func finishedOutcome(status api.StepStatus) (stepOutcome, bool) {
	switch {
	case policy.StepSucceeded(status):
		return outcomeSucceeded, true
	case policy.StepFailed(status):
		return outcomeFailed, true
	default:
		return 0, false
	}
}
