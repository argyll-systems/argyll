package engine

import (
	"time"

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
	held, err := tx.startStepWork(sid)
	if err != nil || !held {
		return err
	}
	if err := tx.raiseDispatchDeferred(sid); err != nil {
		return err
	}
	return tx.scheduleWorkDispatch(sid, tx.Now().Add(localDispatchBackoff))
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
	fl := tx.Value()
	ex := fl.Executions[sid]
	if policy.FlowTerminal(fl.Status) || !policy.StepActive(ex.Status) {
		return nil
	}

	work := ex.WorkItems[tkn]
	action, retryAt := policy.RetryStartDecision(&work, tx.Now())
	switch action {
	case policy.RetryStartWait:
		return tx.scheduleRetryTask(sid, tkn, retryAt)
	case policy.RetryStartCheckPending:
		return tx.dispatchStepWork(sid)
	default:
		return nil
	}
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
