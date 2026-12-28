package engine

import (
	"time"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

// ShouldRetry reports whether the Step's retry limit permits another attempt
func (e *Engine) ShouldRetry(st *api.Step, work *api.WorkState) bool {
	return policy.ShouldRetry(e.resolveRetryConfig(st.WorkConfig), work.RetryCount)
}

// CalculateNextRetry calculates the next retry time using the configured backoff strategy
func (e *Engine) CalculateNextRetry(config *api.WorkConfig, retryCount int) time.Time {
	return policy.RetryAt(e.Now(), e.resolveRetryConfig(config), retryCount)
}

func (tx *flowTx) nextRetry(st *api.Step, count int) (time.Time, bool) {
	config := tx.resolveRetryConfig(st.WorkConfig)
	if !policy.ShouldRetry(config, count) {
		return time.Time{}, false
	}
	return policy.RetryAt(tx.Now(), config, count), true
}

func (tx *flowTx) scheduleRetry(sid api.StepID, tkn api.Token) error {
	ex := tx.Value().Executions[sid]
	if !policy.StepActive(ex.Status) {
		return nil
	}

	work, ok := ex.WorkItems[tkn]
	if !ok || !policy.WorkNotCompleted(work.Status) {
		return nil
	}

	st := tx.Value().Plan.Steps[sid]
	if nextRetryAt, ok := tx.nextRetry(st, work.RetryCount); ok {
		err := tx.raiseRetryScheduled(sid, tkn, work, nextRetryAt)
		if err != nil {
			return err
		}
		return tx.scheduleRetryTask(sid, tkn, nextRetryAt)
	}

	return tx.raiseWorkFailed(sid, tkn, work.Error, nil)
}

func (tx *flowTx) continueStepWork(sid api.StepID) error {
	st := tx.Value().Plan.Steps[sid]
	started, err := tx.startPendingWork(st)
	if err != nil {
		return err
	}
	if len(started) > 0 {
		return tx.startContinuedWork(sid, st, started)
	}
	if len(tx.Value().Executions[sid].WorkItems) == 0 {
		return tx.settleStep(sid)
	}
	return nil
}

func (tx *flowTx) startContinuedWork(sid api.StepID, st *api.Step, started api.WorkItems) error {
	if st.Type == api.StepTypeFlow {
		return nil
	}
	tx.OnSuccess(func(fl api.FlowState, _ []*timebox.Event) {
		ex := fl.Executions[sid]
		tx.newExecContext(st, ex.Inputs, fl.Metadata).executeWorkItems(started)
	})
	return nil
}

func (tx *flowTx) scheduleRetryTask(sid api.StepID, tkn api.Token, retryAt time.Time) error {
	fs := api.FlowStep{
		FlowID: tx.flowID,
		StepID: sid,
	}
	return tx.scheduleEvent(retryKey(fs, tkn), retryAt, workRetryReady, scheduledWork{
		StepID: sid,
		Token:  tkn,
	})
}

func (tx *flowTx) handleRetry(sid api.StepID, tkn api.Token) error {
	var inputs api.Args
	var st *api.Step
	var meta api.Metadata

	fl := tx.Value()
	if fl.ID == "" || policy.FlowTerminal(fl.Status) {
		return nil
	}

	ex := fl.Executions[sid]
	if _, ok := ex.WorkItems[tkn]; !ok {
		return nil
	}

	st = fl.Plan.Steps[sid]

	work := ex.WorkItems[tkn]
	if policy.WorkClaimableForRetry(work.Status) &&
		!tx.canDispatchLocally(st) {
		return ErrDispatchUnavailable
	}

	inputs = ex.Inputs
	meta = fl.Metadata

	started, retryAt, err := tx.startRetryWorkItem(st, tkn)
	if err != nil {
		return err
	}
	if !retryAt.IsZero() {
		return tx.scheduleRetryTask(sid, tkn, retryAt)
	}
	if len(started) == 0 {
		return nil
	}

	tx.OnSuccess(func(api.FlowState, []*timebox.Event) {
		tx.newExecContext(st, inputs, meta).executeWorkItems(started)
	})
	return nil
}

func (e *Engine) resolveRetryConfig(config *api.WorkConfig) *api.WorkConfig {
	return policy.RetryConfig(policy.RetryConfigArgs{
		Step:     config,
		Defaults: &e.config.Work,
	})
}

func retryKey(fs api.FlowStep, tkn api.Token) []string {
	return []string{string(fs.FlowID), "retry", string(fs.StepID), string(tkn)}
}
