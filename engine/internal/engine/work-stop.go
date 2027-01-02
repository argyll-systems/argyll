package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util/call"
)

var (
	ErrInvalidOutputs = errors.New("invalid outputs")
	ErrStepNotInPlan  = errors.New("step not in execution plan")
)

// CompleteWork marks a Work Item as successfully completed with the given output values, counting
// the usage of an attempt still in progress
func (e *Engine) CompleteWork(
	fs api.FlowStep, attempt api.Attempt, outputs api.Args, usage api.Usage,
) error {
	return e.flowTx(fs.FlowID, func(tx *flowTx) error {
		counted, err := tx.validateUsage(fs.StepID, attempt, usage)
		if err != nil {
			return err
		}
		err = tx.completeWork(fs.StepID, attempt.Token, outputs, counted)
		if errors.Is(err, ErrInvalidOutputs) {
			err = tx.failWork(fs.StepID, attempt.Token, err.Error(), counted)
		}
		if err != nil {
			return err
		}
		return tx.forwardUsage(counted)
	})
}

// FailWork marks a Work Item as failed with the error that ended it, counting the usage of an
// attempt still in progress
func (e *Engine) FailWork(
	fs api.FlowStep, attempt api.Attempt, cause error, usage api.Usage,
) error {
	return e.flowTx(fs.FlowID, func(tx *flowTx) error {
		counted, err := tx.validateUsage(fs.StepID, attempt, usage)
		if err != nil {
			return err
		}
		if err := tx.failWork(fs.StepID, attempt.Token, errorText(cause), counted); err != nil {
			return err
		}
		return tx.forwardUsage(counted)
	})
}

// RetryWork marks a Work Item's current attempt as not completed with the error that interrupted it
// and the usage it reported, leaving its retry settings to try again
func (e *Engine) RetryWork(
	fs api.FlowStep, attempt api.Attempt, cause error, usage api.Usage,
) error {
	return e.flowTx(fs.FlowID, func(tx *flowTx) error {
		work, err := tx.lookupWorkItem(fs.StepID, attempt.Token)
		if err != nil {
			return err
		}
		if work.RetryCount != attempt.Number {
			return fmt.Errorf("%w: attempt %d ended", api.ErrInvalidWorkTransition, attempt.Number)
		}
		if err := tx.retryWork(fs.StepID, attempt.Token, errorText(cause), usage); err != nil {
			return err
		}
		return tx.forwardUsage(usage)
	})
}

func (tx *flowTx) lookupWorkItem(sid api.StepID, tkn api.Token) (api.WorkState, error) {
	ex, ok := tx.Value().Executions[sid]
	if !ok {
		return api.WorkState{}, fmt.Errorf("%w: %s", ErrStepNotInPlan, sid)
	}
	if work, ok := ex.WorkItems[tkn]; ok {
		return work, nil
	}
	return api.WorkState{}, fmt.Errorf("%w: %s", api.ErrWorkItemNotFound, tkn)
}

// validateUsage rejects unissued attempts and drops usage reported after an attempt ended
func (tx *flowTx) validateUsage(
	sid api.StepID, attempt api.Attempt, usage api.Usage,
) (api.Usage, error) {
	work, err := tx.lookupWorkItem(sid, attempt.Token)
	if err != nil {
		return nil, err
	}
	// A pending retry reserves a number before the attempt starts
	last := work.RetryCount
	if work.Status == api.WorkPending {
		last--
	}
	if work.StartedAt.IsZero() || attempt.Number < 0 || attempt.Number > last {
		return nil, fmt.Errorf("%w: attempt %d never started",
			api.ErrInvalidWorkTransition, attempt.Number)
	}
	if !policy.WorkActive(work.Status) || work.RetryCount != attempt.Number {
		return nil, nil
	}
	return usage, nil
}

func (tx *flowTx) completeWork(
	sid api.StepID, tkn api.Token, outputs api.Args, usage api.Usage,
) error {
	if err := tx.recordWorkSucceeded(sid, tkn, outputs, usage); err != nil {
		return err
	}
	return tx.settleStep(sid)
}

func (tx *flowTx) failWork(sid api.StepID, tkn api.Token, errMsg string, usage api.Usage) error {
	if err := tx.raiseWorkFailed(sid, tkn, errMsg, usage); err != nil {
		return err
	}
	return tx.settleStep(sid)
}

func (tx *flowTx) retryWork(
	sid api.StepID, tkn api.Token, errMsg string, usage api.Usage,
) error {
	if err := tx.raiseWorkNotCompleted(sid, tkn, errMsg, usage); err != nil {
		return err
	}
	return tx.handleWorkNotCompleted(sid, tkn)
}

func (tx *flowTx) checkWorkTransition(
	sid api.StepID, tkn api.Token, toStatus api.WorkStatus,
) error {
	work, err := tx.lookupWorkItem(sid, tkn)
	if err != nil {
		return err
	}

	if !policy.WorkCanTransition(policy.TransitionArgs[api.WorkStatus]{
		From: work.Status,
		To:   toStatus,
	}) {
		return fmt.Errorf("%w: %s -> %s", api.ErrInvalidWorkTransition, work.Status, toStatus)
	}

	return nil
}

func (tx *flowTx) handleWorkNotCompleted(sid api.StepID, tkn api.Token) error {
	if policy.FlowTerminal(tx.Value().Status) {
		return tx.maybeDeactivate()
	}
	if !policy.StepActive(tx.Value().Executions[sid].Status) {
		return call.Perform(tx.failAbandonedWork, tx.compensateFlow)
	}
	return call.Perform(call.WithArgs(tx.scheduleRetry, sid, tkn), call.WithArg(tx.settleStep, sid))
}

func (tx *flowTx) recordWorkSucceeded(
	sid api.StepID, tkn api.Token, outputs api.Args, usage api.Usage,
) error {
	if err := tx.raiseWorkSucceeded(sid, tkn, outputs, usage); err != nil {
		return err
	}
	return tx.recordMemoized(sid, tkn, outputs)
}

func (tx *flowTx) raiseWorkSucceeded(
	sid api.StepID, tkn api.Token, outputs api.Args, usage api.Usage,
) error {
	if err := tx.checkWorkTransition(sid, tkn, api.WorkSucceeded); err != nil {
		return err
	}
	if err := events.Raise(tx.FlowAggregator, api.EventTypeWorkSucceeded,
		api.WorkSucceededEvent{
			FlowID:  tx.flowID,
			StepID:  sid,
			Token:   tkn,
			Outputs: outputs,
			Usage:   usage,
		},
	); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidOutputs, err)
	}
	return nil
}

func (tx *flowTx) raiseWorkFailed(
	sid api.StepID, tkn api.Token, errMsg string, usage api.Usage,
) error {
	if err := tx.checkWorkTransition(sid, tkn, api.WorkFailed); err != nil {
		return err
	}
	return events.Raise(tx.FlowAggregator, api.EventTypeWorkFailed,
		api.WorkFailedEvent{
			FlowID: tx.flowID,
			StepID: sid,
			Token:  tkn,
			Error:  errMsg,
			Usage:  usage,
		},
	)
}

func (tx *flowTx) raiseRetryScheduled(
	sid api.StepID, tkn api.Token, work api.WorkState, nextRetryAt time.Time,
) error {
	if err := tx.checkWorkTransition(sid, tkn, api.WorkPending); err != nil {
		return err
	}
	return events.Raise(tx.FlowAggregator, api.EventTypeWorkRetryScheduled,
		api.WorkRetryScheduledEvent{
			FlowID:      tx.flowID,
			StepID:      sid,
			Token:       tkn,
			RetryCount:  work.RetryCount + 1,
			NextRetryAt: nextRetryAt,
			Error:       work.Error,
		},
	)
}

func (tx *flowTx) raiseWorkNotCompleted(
	sid api.StepID, tkn api.Token, errMsg string, usage api.Usage,
) error {
	if err := tx.checkWorkTransition(sid, tkn, api.WorkNotCompleted); err != nil {
		return err
	}
	return events.Raise(tx.FlowAggregator, api.EventTypeWorkNotCompleted,
		api.WorkNotCompletedEvent{
			FlowID: tx.flowID,
			StepID: sid,
			Token:  tkn,
			Error:  errMsg,
			Usage:  usage,
		},
	)
}
