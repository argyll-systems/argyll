package engine

import (
	"fmt"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

func (tx *flowTx) checkStepCompletion(sid api.StepID) (bool, error) {
	fl := tx.Value()
	ex, ok := fl.Executions[sid]
	if !ok || !policy.StepActive(ex.Status) {
		return false, fmt.Errorf("%w: expected %s to be active, got %s",
			ErrInvariantViolated, sid, ex.Status)
	}

	completion := policy.StepWorkCompletion(ex.WorkItems)
	if !completion.Done {
		return false, nil
	}

	st := fl.Plan.Steps[sid]
	if completion.Failed {
		return true, tx.failFinishedStep(st, &ex, completion.FailureError)
	}

	produced := tx.collectStepOutputs(ex.WorkItems, st)
	metrics := tx.stepMetrics(st, outcomeSucceeded)
	outputs := tx.consumedOutputs(st, produced.Apply(metrics), &fl)
	dur := max(tx.Now().Sub(ex.Start.At).Milliseconds(), int64(0))

	if err := tx.recordAttributes(st, outputs); err != nil {
		return false, err
	}

	if err := events.Raise(tx.FlowAggregator, api.EventTypeStepCompleted,
		api.StepCompletedEvent{
			FlowID:   tx.flowID,
			StepID:   sid,
			Outputs:  outputs,
			Duration: dur,
		},
	); err != nil {
		return false, err
	}
	return true, tx.foldCompletedFeeds(foldCompletedFeedsArgs{
		step:    st,
		outputs: produced,
		metrics: metrics,
	})
}

func (tx *flowTx) failFinishedStep(st *api.Step, ex *api.ExecutionState, reason string) error {
	if err := events.Raise(tx.FlowAggregator, api.EventTypeStepFailed,
		api.StepFailedEvent{
			FlowID: tx.flowID,
			StepID: st.ID,
			Error:  reason,
			Inputs: ex.Inputs,
		},
	); err != nil {
		return err
	}
	return tx.deliverMetrics(st, outcomeFailed)
}

// deliverMetrics measures a Step that finished without completing, records the metric values its
// consumers need, and folds them into Feeds. Outputs come only from completed Steps
func (tx *flowTx) deliverMetrics(st *api.Step, outcome stepOutcome) error {
	fl := tx.Value()
	metrics := tx.stepMetrics(st, outcome)
	if err := tx.recordAttributes(st, tx.consumedOutputs(st, metrics, &fl)); err != nil {
		return err
	}
	if policy.MetricsAwaitChildren(st.Type, fl.Executions[st.ID].Status) {
		return tx.foldFlowStepMetrics(st.ID)
	}
	return tx.foldFeeds(st.ID, metrics)
}

func (tx *flowTx) recordAttributes(st *api.Step, outputs api.Args) error {
	for key, value := range outputs {
		if err := events.Raise(tx.FlowAggregator, api.EventTypeAttributeSet,
			api.AttributeSetEvent{
				FlowID: tx.flowID,
				StepID: st.ID,
				Key:    key,
				Value:  value,
			},
		); err != nil {
			return err
		}
	}
	return nil
}

func (tx *flowTx) consumedOutputs(st *api.Step, outputs api.Args, fl *api.FlowState) api.Args {
	res := api.Args{}
	goals := policy.KeptGoals(fl)
	if slices.Contains(goals, st.ID) {
		for name, value := range outputs {
			if fl.HasInit(name) {
				continue
			}
			res[name] = value
		}
		return res
	}

	scope := policy.GoalScope(fl.Plan, goals)
	for name, value := range outputs {
		attr := st.Attributes[name]
		if attr.IsProducer() && tx.needsOutput(name, fl, scope, tx.Now()) {
			res[name] = value
		}
	}
	return res
}

func (tx *flowTx) handlePredicateFailure(sid api.StepID, inputs api.Args, err error) error {
	if raiseErr := events.Raise(tx.FlowAggregator, api.EventTypeStepFailed,
		api.StepFailedEvent{
			FlowID: tx.flowID,
			StepID: sid,
			Error:  err.Error(),
			Inputs: inputs,
		},
	); raiseErr != nil {
		return raiseErr
	}

	return tx.advanceFlow()
}

func (tx *flowTx) settleStep(sid api.StepID) error {
	var completed bool
	if policy.StepActive(tx.Value().Executions[sid].Status) {
		var err error
		completed, err = tx.checkStepCompletion(sid)
		if err != nil {
			return err
		}
	}
	fl := tx.Value()
	ex := fl.Executions[sid]
	if policy.StepFailed(ex.Status) {
		err := tx.startPendingCompensations(fl.Plan.Steps[sid], ex)
		if err != nil {
			return err
		}
	}
	if policy.FlowTerminal(tx.Value().Status) {
		return tx.maybeDeactivate()
	}
	if completed {
		return tx.advanceFlow()
	}
	if policy.StepActive(ex.Status) {
		return tx.continueStepWork(sid)
	}
	return tx.compensateFlow()
}
