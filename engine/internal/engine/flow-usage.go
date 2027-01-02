package engine

import (
	"maps"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

func (tx *flowTx) forwardUsage(usage api.Usage) error {
	if usage == nil {
		return nil
	}
	return tx.reportParentUsage()
}

// reportParentUsage carries a terminal Flow's usage total to the parent Work Item it already
// settled, so usage arriving after the Flow's outcome still reaches its parent
func (tx *flowTx) reportParentUsage() error {
	fl := tx.Value()
	if !policy.FlowTerminal(fl.Status) {
		return nil
	}
	target := &parentWork{}
	ok, err := readParentMeta(&fl, target)
	if !ok || err != nil {
		return err
	}
	usage := flowUsage(&fl)
	_, err = tx.flowTx(target.fs.FlowID, func(parentTx *flowTx) error {
		return parentTx.reportUsage(target, usage)
	})
	return err
}

func (tx *flowTx) reportUsage(target *parentWork, usage api.Usage) error {
	work, ok := tx.Value().Executions[target.fs.StepID].WorkItems[target.token]
	if !ok || policy.WorkAcceptsResult(work.Status) || maps.Equal(work.Usage, usage) {
		return nil
	}
	if err := events.Raise(tx.FlowAggregator, api.EventTypeChildUsageUpdated,
		api.ChildUsageUpdatedEvent{
			FlowID: tx.flowID,
			StepID: target.fs.StepID,
			Token:  target.token,
			Usage:  usage,
		},
	); err != nil {
		return err
	}
	return tx.reportParentUsage()
}

// flowUsage sums the usage every Work Item of a Flow reported, which for a Flow Step's Work Item
// already holds its own child Flow's usage
func flowUsage(fl *api.FlowState) api.Usage {
	groups := make([]api.WorkItems, 0, len(fl.Executions))
	for _, ex := range fl.Executions {
		groups = append(groups, ex.WorkItems)
	}
	return sumUsage(groups...)
}
