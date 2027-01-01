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
	ErrInputUnavailable = errors.New("required input no longer available")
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

// settlePending fails every unreachable pending Step, then skips the unneeded ones together, so the
// outcome never depends on iteration order, repeating until nothing changes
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
	goals := policy.KeptGoals(&fl)
	skipped := false
	for sid, ex := range fl.Executions {
		if !policy.StepPending(ex.Status) {
			continue
		}
		if tx.areOutputsNeeded(sid, &fl, goals, tx.Now()) {
			continue
		}
		if err := tx.skipPending(sid, ErrOutputsNotNeeded); err != nil {
			return false, err
		}
		skipped = true
	}
	return skipped, nil
}

func (tx *flowTx) skipPending(sid api.StepID, reason error) error {
	return events.Raise(tx.FlowAggregator, api.EventTypeStepSkipped,
		api.StepSkippedEvent{
			FlowID: tx.flowID,
			StepID: sid,
			Reason: reason.Error(),
		},
	)
}

// checkUnreachable fails the first pending Step that can no longer complete because its required
// inputs cannot be satisfied
func (tx *flowTx) checkUnreachable() (bool, error) {
	fl := tx.Value()
	for _, sid := range slices.Sorted(maps.Keys(fl.Executions)) {
		if !policy.StepPending(fl.Executions[sid].Status) {
			continue
		}
		if tx.canStepComplete(sid, &fl) {
			continue
		}

		st := fl.Plan.Steps[sid]
		reason := ErrInputUnavailable.Error()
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

// startReadyPendingSteps rechecks each Step as its turn comes, since one that settles at once can
// change which Goals are active
func (tx *flowTx) startReadyPendingSteps() error {
	for started := true; started; {
		started = false
		for _, sid := range slices.Sorted(maps.Keys(tx.Value().Executions)) {
			fl := tx.Value()
			if policy.FlowTerminal(fl.Status) {
				return nil
			}
			if ready, _ := tx.canStartStepAt(sid, &fl, tx.Now()); !ready {
				continue
			}
			if err := tx.prepareStep(sid); err != nil {
				return err
			}
			started = true
		}
	}
	return nil
}
