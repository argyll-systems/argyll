package engine

import (
	"errors"
	"maps"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util/call"
)

var (
	ErrOutputsNotNeeded = errors.New("outputs not needed")
)

func (tx *flowTx) advanceFlow() error {
	return call.Perform(
		tx.settlePending,
		tx.checkTerminal,
		tx.startReadyPendingSteps,
		tx.compensateFlow,
		tx.scheduleTimeouts,
	)
}

// settlePending fails every unreachable pending Step before each skip, so the outcome never depends
// on iteration order, repeating until nothing changes
func (tx *flowTx) settlePending() error {
	for {
		failed, err := tx.checkUnreachable()
		if err != nil {
			return err
		}
		if failed {
			continue
		}
		skipped, err := tx.skipPendingUnused()
		if err != nil || !skipped {
			return err
		}
	}
}

func (tx *flowTx) skipPendingUnused() (bool, error) {
	fl := tx.Value()
	for sid, ex := range fl.Executions {
		if !policy.StepPending(ex.Status) {
			continue
		}
		if tx.areOutputsNeeded(sid, &fl, policy.KeptGoals(&fl), tx.Now()) {
			continue
		}

		if err := events.Raise(tx.FlowAggregator, api.EventTypeStepSkipped,
			api.StepSkippedEvent{
				FlowID: tx.flowID,
				StepID: sid,
				Reason: ErrOutputsNotNeeded.Error(),
			},
		); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// checkUnreachable fails the first pending Step that can no longer complete because its required
// inputs cannot be satisfied
func (tx *flowTx) checkUnreachable() (bool, error) {
	fl := tx.Value()
	for sid, ex := range fl.Executions {
		if !policy.StepPending(ex.Status) {
			continue
		}
		if tx.canStepComplete(sid, &fl) {
			continue
		}

		st := fl.Plan.Steps[sid]
		reason := "required input no longer available"
		inputs, err := tx.collectStepInputs(st, &fl)
		if err != nil {
			reason = err.Error()
		}

		if err := events.Raise(tx.FlowAggregator, api.EventTypeStepFailed,
			api.StepFailedEvent{
				FlowID:  tx.flowID,
				StepID:  sid,
				Error:   reason,
				Inputs:  inputs.args,
				Sources: inputs.sources,
			},
		); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (tx *flowTx) startReadyPendingSteps() error {
	for !policy.FlowTerminal(tx.Value().Status) {
		ready := tx.readyPendingSteps()
		if len(ready) == 0 {
			return nil
		}
		for _, sid := range ready {
			fl := tx.Value()
			if policy.FlowTerminal(fl.Status) {
				return nil
			}
			if !policy.StepPending(fl.Executions[sid].Status) {
				continue
			}
			if err := tx.prepareStep(sid); err != nil {
				return err
			}
		}
	}
	return nil
}

func (tx *flowTx) readyPendingSteps() []api.StepID {
	fl := tx.Value()
	now := tx.Now()
	var res []api.StepID
	for _, sid := range slices.Sorted(maps.Keys(fl.Executions)) {
		if !policy.StepPending(fl.Executions[sid].Status) {
			continue
		}
		if ready, _ := tx.canStartStepAt(sid, &fl, now); ready {
			res = append(res, sid)
		}
	}
	return res
}
