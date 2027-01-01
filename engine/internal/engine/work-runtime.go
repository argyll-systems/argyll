package engine

import (
	"errors"
	"log/slog"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/log"
	"github.com/argyll-systems/argyll/engine/pkg/step"
)

type (
	workRuntime struct {
		*ExecContext
		attempt int
	}

	// txRuntime settles an Inline handler's work in the transaction that started it, keeping the
	// first settlement error to abort that transaction
	txRuntime struct {
		tx      *flowTx
		sid     api.StepID
		attempt int
		err     error
	}
)

// Attempt returns the number of the invocation attempt, counting from zero
func (r workRuntime) Attempt() int {
	return r.attempt
}

// CompleteWork records a Work Item's success with its outputs
func (r workRuntime) CompleteWork(tkn api.Token, outputs api.Args) error {
	return r.engine.CompleteWork(r.flowStep, r.currentAttempt(tkn), outputs, nil)
}

// RetryWork requests another attempt within the retry limit
func (r workRuntime) RetryWork(tkn api.Token, cause error) error {
	return r.engine.RetryWork(r.flowStep, r.currentAttempt(tkn), cause, nil)
}

// FailWork records a permanent Work Item failure
func (r workRuntime) FailWork(tkn api.Token, cause error) error {
	return r.engine.FailWork(r.flowStep, r.currentAttempt(tkn), cause, nil)
}

// FlowID returns the ID of the Flow the Step runs in
func (r *txRuntime) FlowID() api.FlowID {
	return r.tx.flowID
}

// StepID returns the ID of the executing Step
func (r *txRuntime) StepID() api.StepID {
	return r.sid
}

// Attempt returns the number of the invocation attempt, counting from zero
func (r *txRuntime) Attempt() int {
	return r.attempt
}

// Metadata returns the metadata sent with each invocation
func (r *txRuntime) Metadata() api.Metadata {
	return r.tx.Value().Metadata
}

// Schemas returns the Schemas the Flow's plan recorded
func (r *txRuntime) Schemas() api.Schemas {
	return r.tx.Value().Plan.Schemas
}

// CallbackSecret returns the secret that authorizes callbacks for a Work Item
func (r *txRuntime) CallbackSecret(tkn api.Token) string {
	return r.tx.secrets[tkn]
}

// UpdateHealth records the Step's health once the transaction commits
func (r *txRuntime) UpdateHealth(s api.HealthStatus, cause error) error {
	st := r.tx.Value().Plan.Steps[r.sid]
	h := api.HealthState{
		Status: s,
		Error:  errorText(cause),
	}
	r.tx.OnSuccess(func(api.FlowState, []*timebox.Event) {
		if err := r.tx.reportStepHealth(st, h); err != nil {
			slog.Error("Failed to update step health", log.StepID(r.sid), log.Error(err))
		}
	})
	return nil
}

// CompleteWork records a Work Item's success with its outputs
func (r *txRuntime) CompleteWork(tkn api.Token, outputs api.Args) error {
	err := r.tx.recordWorkSucceeded(r.sid, tkn, outputs, nil)
	if errors.Is(err, ErrInvalidOutputs) {
		return err
	}
	return r.settle(err)
}

// RetryWork requests another attempt within the retry limit
func (r *txRuntime) RetryWork(tkn api.Token, cause error) error {
	err := r.tx.raiseWorkNotCompleted(r.sid, tkn, errorText(cause), nil)
	if err == nil {
		err = r.tx.scheduleRetry(r.sid, tkn)
	}
	return r.settle(err)
}

// FailWork records a permanent Work Item failure
func (r *txRuntime) FailWork(tkn api.Token, cause error) error {
	return r.settle(r.tx.raiseWorkFailed(r.sid, tkn, errorText(cause), nil))
}

func (r workRuntime) currentAttempt(tkn api.Token) api.Attempt {
	return api.Attempt{
		Token:  tkn,
		Number: r.attempt,
	}
}

func (r *txRuntime) settle(err error) error {
	if r.err == nil {
		r.err = err
	}
	return err
}

func settleFailure(rt step.Runtime, tkn api.Token, err error) {
	if errors.Is(err, api.ErrInvalidWorkTransition) {
		return
	}

	if errors.Is(err, api.ErrWorkNotCompleted) {
		if recErr := rt.RetryWork(tkn, err); recErr != nil {
			slog.Error("Failed to record work not completed",
				log.FlowID(rt.FlowID()),
				log.StepID(rt.StepID()),
				log.Error(recErr))
		}
		return
	}

	if recErr := rt.FailWork(tkn, err); recErr != nil {
		slog.Error("Failed to record work failure",
			log.FlowID(rt.FlowID()),
			log.StepID(rt.StepID()),
			log.Error(recErr))
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
