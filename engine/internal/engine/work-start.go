package engine

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/log"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/step"
)

type (
	// ExecContext holds the context for a single Step execution
	ExecContext struct {
		engine   *Engine
		step     *api.Step
		inputs   api.Args
		meta     api.Metadata
		schemas  api.Schemas
		secrets  map[api.Token]string
		flowStep api.FlowStep
	}

	// MultiArgs maps Attribute names to value arrays for parallel execution
	MultiArgs map[api.Name][]any
)

var (
	ErrStepAlreadyPending     = errors.New("step not pending")
	ErrUnsupportedStepType    = errors.New("unsupported step type")
	ErrPredicateCompileFailed = errors.New("predicate compilation failed")
	ErrScriptEnvFailed        = errors.New("failed to get script environment")
	ErrPredicateEvalFailed    = errors.New("predicate evaluation failed")
	ErrMatchEvalFailed        = errors.New("match evaluation failed")
)

// FlowID returns the ID of the Flow the Step runs in
func (e *ExecContext) FlowID() api.FlowID {
	return e.flowStep.FlowID
}

// StepID returns the ID of the executing Step
func (e *ExecContext) StepID() api.StepID {
	return e.flowStep.StepID
}

// Metadata returns the metadata sent with each invocation
func (e *ExecContext) Metadata() api.Metadata {
	return e.meta
}

// Schemas returns the Schemas the Flow's plan recorded
func (e *ExecContext) Schemas() api.Schemas {
	return e.schemas
}

// UpdateHealth records the Step's health along with what caused it
func (e *ExecContext) UpdateHealth(s api.HealthStatus, cause error) error {
	return e.engine.reportStepHealth(e.step, api.HealthState{
		Status: s,
		Error:  errorText(cause),
	})
}

// CallbackSecret returns the secret that authorizes callbacks for a Work Item
func (e *ExecContext) CallbackSecret(tkn api.Token) string {
	return e.secrets[tkn]
}

func (tx *flowTx) newExecContext(st *api.Step, inputs api.Args, meta api.Metadata) *ExecContext {
	return &ExecContext{
		engine: tx.Engine,
		flowStep: api.FlowStep{
			FlowID: tx.flowID,
			StepID: st.ID,
		},
		step:    st,
		inputs:  inputs,
		meta:    meta,
		schemas: tx.Value().Plan.Schemas,
		secrets: tx.secrets,
	}
}

func (e *ExecContext) executeWorkItems(items api.WorkItems) {
	for tkn, work := range items {
		if !policy.WorkActive(work.Status) {
			continue
		}

		go e.performWorkItem(tkn, &work)
	}
}

func (e *ExecContext) performWorkItem(tkn api.Token, work *api.WorkState) {
	inputs := e.inputs.Apply(work.Inputs)
	rt := workRuntime{
		ExecContext: e,
		attempt:     work.RetryCount,
	}
	if err := rt.performWork(inputs, tkn); err != nil {
		settleFailure(rt, tkn, err)
	}
}

func (r workRuntime) performWork(inputs api.Args, tkn api.Token) error {
	handler, err := r.engine.steps.Lookup(r.step.Type)
	if err != nil {
		return errors.Join(ErrUnsupportedStepType, err)
	}
	return handler.Invoke(r, r.step, inputs, tkn)
}

// startStepWork starts a Step's due work in token order and settles whatever finishes at once. It
// reports whether due work remains that this node cannot dispatch
func (tx *flowTx) startStepWork(sid api.StepID) (bool, error) {
	ex := tx.Value().Executions[sid]
	if !policy.StepActive(ex.Status) {
		return false, fmt.Errorf("%w: expected %s to be active, got %s",
			ErrInvariantViolated, sid, ex.Status)
	}

	st := tx.Value().Plan.Steps[sid]
	now := tx.Now()
	started := api.WorkItems{}
	dispatchable, err := tx.canDispatchLocally(st)
	if err != nil {
		return false, err
	}
	h, err := tx.steps.Lookup(st.Type)
	inline := err == nil && h.Inline
	limit := policy.StepParallelism(st)
	active := policy.CountActiveWorkItems(ex.WorkItems)
	held := false
	settled := len(ex.WorkItems) == 0
	for _, tkn := range slices.Sorted(maps.Keys(ex.WorkItems)) {
		ex = tx.Value().Executions[sid]
		work := ex.WorkItems[tkn]
		action, _ := policy.RetryStartDecision(&work, now)
		if action != policy.RetryStartCheckPending {
			continue
		}
		if !policy.StepActive(ex.Status) || active >= limit {
			break
		}

		hit, err := tx.applyMemoized(sid, tkn)
		if err != nil {
			return false, err
		}
		if !hit && !dispatchable {
			held = true
			continue
		}
		if !hit {
			err = tx.raiseWorkStarted(sid, tkn, ex.Inputs.Apply(work.Inputs))
		}
		if err != nil {
			return false, err
		}
		ex = tx.Value().Executions[sid]
		work = ex.WorkItems[tkn]
		if policy.WorkActive(work.Status) {
			started[tkn] = work
			active++
			continue
		}
		settled = true
		if work.Status == api.WorkFailed {
			break
		}
		// A child Flow that settles at once may have started its siblings
		if st.Type == api.StepTypeFlow {
			active = policy.CountActiveWorkItems(ex.WorkItems)
		}
	}

	if len(started) > 0 && st.Type != api.StepTypeFlow && !inline {
		tx.OnSuccess(func(fl api.FlowState, _ []*timebox.Event) {
			ex := fl.Executions[sid]
			tx.newExecContext(st, ex.Inputs, fl.Metadata).executeWorkItems(started)
		})
	}
	if settled && policy.StepActive(tx.Value().Executions[sid].Status) {
		return false, tx.settleStep(sid)
	}
	return held, nil
}

func (tx *flowTx) raiseWorkStarted(sid api.StepID, tkn api.Token, inputs api.Args) error {
	if err := tx.checkWorkTransition(sid, tkn, api.WorkActive); err != nil {
		return err
	}
	st := tx.Value().Plan.Steps[sid]
	var hash string
	if st.Type == api.StepTypeAgent || st.HTTP != nil && st.HTTP.Invoke.Async() {
		hash = tx.newCallbackHash(tkn, api.ActionInvoke)
	}
	if err := events.Raise(tx.FlowAggregator, api.EventTypeWorkStarted,
		api.WorkStartedEvent{
			FlowID:   tx.flowID,
			StepID:   sid,
			Token:    tkn,
			Inputs:   inputs,
			Callback: hash,
		},
	); err != nil {
		return err
	}
	if h, err := tx.steps.Lookup(st.Type); err == nil && h.Inline {
		if err := tx.invokeInline(h, st, tkn, inputs); err != nil {
			return err
		}
	}
	fl := tx.Value()
	if at, ok := tx.workDeadline(&fl, sid, tkn); ok {
		if err := tx.scheduleWorkDeadlineAt(sid, tkn, at); err != nil {
			return err
		}
	}
	if st.Type == api.StepTypeFlow {
		return tx.startChildFlow(sid, tkn, inputs)
	}
	return nil
}

// newCallbackHash keeps the raw secret local to the transaction that dispatches the attempt
func (tx *flowTx) newCallbackHash(tkn api.Token, action api.CallbackAction) string {
	secret := rand.Text()
	if tx.secrets == nil {
		tx.secrets = map[api.Token]string{}
	}
	tx.secrets[tkn] = secret
	return api.CallbackHash(action, secret)
}

func (tx *flowTx) invokeInline(
	h *step.Handler, st *api.Step, tkn api.Token, inputs api.Args,
) error {
	rt := &txRuntime{
		tx:      tx,
		sid:     st.ID,
		attempt: tx.Value().Executions[st.ID].WorkItems[tkn].RetryCount,
	}
	err := h.Invoke(rt, st, inputs, tkn)
	if rt.err != nil {
		return rt.err
	}
	if st.Type == api.StepTypeScript {
		tx.OnSuccess(func(api.FlowState, []*timebox.Event) {
			if err := tx.recordScriptRun(st, err != nil); err != nil {
				slog.Error("Failed to update step health", log.StepID(st.ID), log.Error(err))
			}
		})
	}
	if err != nil {
		settleFailure(rt, tkn, err)
	}
	return rt.err
}
