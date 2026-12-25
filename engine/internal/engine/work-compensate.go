package engine

import (
	"errors"
	"log/slog"
	"time"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/log"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
	"github.com/argyll-systems/argyll/engine/pkg/util/call"
)

type compRuntime struct {
	*ExecContext
}

// CompleteCompensation marks a compensation as successfully completed
func (e *Engine) CompleteCompensation(fs api.FlowStep, tkn api.Token) error {
	return e.flowTx(fs.FlowID, func(tx *flowTx) error {
		return tx.completeCompensation(fs.StepID, tkn)
	})
}

// FailCompensation marks a compensation as permanently failed
func (e *Engine) FailCompensation(fs api.FlowStep, tkn api.Token, errMsg string) error {
	return e.flowTx(fs.FlowID, func(tx *flowTx) error {
		return tx.failCompensation(fs.StepID, tkn, errMsg)
	})
}

// NotCompleteCompensation records a transient compensation failure and schedules a retry
func (e *Engine) NotCompleteCompensation(fs api.FlowStep, tkn api.Token, errMsg string) error {
	return e.flowTx(fs.FlowID, func(tx *flowTx) error {
		return tx.scheduleCompensationRetry(fs.StepID, tkn, errMsg)
	})
}

// CompleteWork records compensation success, so a compensator settles as an invocation does
func (r compRuntime) CompleteWork(tkn api.Token, _ api.Args) error {
	return r.engine.CompleteCompensation(r.flowStep(), tkn)
}

// RetryWork requests another compensation attempt within the retry limit
func (r compRuntime) RetryWork(tkn api.Token, cause error) error {
	return r.engine.NotCompleteCompensation(r.flowStep(), tkn, errorText(cause))
}

// FailWork records a permanent compensation failure
func (r compRuntime) FailWork(tkn api.Token, cause error) error {
	return r.engine.FailCompensation(r.flowStep(), tkn, errorText(cause))
}

// compensateFlow unwinds one wave in reverse dependency order, re-entered after every flow advance
// and compensation outcome to drive the next
func (tx *flowTx) compensateFlow() error {
	fl := tx.Value()
	if !hasCompensatableWork(&fl) || compensationActive(&fl) {
		return nil
	}
	wave, err := tx.nextCompensationWave(&fl)
	if err != nil {
		return err
	}
	for _, sid := range wave {
		st := fl.Plan.Steps[sid]
		if err := tx.startPendingCompensations(st, fl.Executions[sid]); err != nil {
			return err
		}
	}
	return nil
}

// nextCompensationWave returns the steps with succeeded work that no step still running or awaiting
// compensation depends on
func (tx *flowTx) nextCompensationWave(fl *api.FlowState) ([]api.StepID, error) {
	pending := util.Set[api.StepID]{}
	blocking := util.Set[api.StepID]{}
	rollsBack, err := tx.rollbackFilter(fl)
	if err != nil {
		return nil, err
	}
	for sid, ex := range fl.Executions {
		st, ok := fl.Plan.Steps[sid]
		if !ok || !rollsBack(sid) {
			continue
		}
		// A step still running may yet succeed or read upstream values, so it holds back its own
		// wave and every provider's
		if policy.CountActiveWorkItems(ex.WorkItems) > 0 ||
			policy.StepActive(ex.Status) && !policy.FlowTerminal(fl.Status) {
			blocking.Add(sid)
			continue
		}
		if !hasSucceededWork(&ex) {
			continue
		}
		comp, err := tx.Engine.steps.Compensator(st)
		if err != nil {
			return nil, err
		}
		if comp == nil {
			continue
		}
		pending.Add(sid)
		blocking.Add(sid)
	}

	if len(pending) == 0 {
		return nil, nil
	}
	blocked := policy.ProviderScope(fl.Plan, blocking)
	var wave []api.StepID
	for sid := range pending {
		if blocked.Contains(sid) {
			continue
		}
		wave = append(wave, sid)
	}
	return wave, nil
}

func (tx *flowTx) rollbackFilter(fl *api.FlowState) (func(api.StepID) bool, error) {
	target := &parentWork{}
	ok, err := parentMeta(fl, target)
	if err != nil {
		return nil, err
	}
	used := func(sid api.StepID) ([]api.StepID, bool) {
		ex := fl.Executions[sid]
		if policy.StepPending(ex.Status) {
			return nil, false
		}
		at := ex.Start
		if ex.Status == api.StepSkipped {
			at = ex.Completion
		}
		ev := tx.newStepEval(sid, fl, at.At)
		ev.through = at.Seq
		providers, err := ev.usedProviders()
		return providers, err == nil
	}
	if !ok || fl.Status == api.FlowFailed {
		return policy.UnusedFilter(fl, nil, used), nil
	}
	parent, err := tx.flowTx(target.fs.FlowID, func(*flowTx) error { return nil })
	if err != nil {
		return nil, err
	}
	if parent.Plan == nil {
		return nil, errors.Join(ErrGetFlowState, api.ErrFlowNotFound)
	}
	return policy.UnusedFilter(fl, parent.Plan.Steps[target.fs.StepID], used), nil
}

func (tx *flowTx) startPendingCompensations(st *api.Step, ex api.ExecutionState) error {
	if !hasSucceededWork(&ex) {
		return nil
	}

	comp, err := tx.Engine.steps.Compensator(st)
	if err != nil {
		return err
	}
	if comp == nil {
		return nil
	}

	toCompensate := map[api.Token]api.Args{}

	for tkn, work := range ex.WorkItems {
		if !policy.WorkSucceeded(work.Status) {
			continue
		}
		if err := tx.raiseCompStarted(st.ID, tkn); err != nil {
			return err
		}
		toCompensate[tkn] = compensationArgs(st, &ex, &work)
	}

	exec := tx.compensationContext(st)
	tx.OnSuccess(func(_ api.FlowState, _ []*timebox.Event) {
		for tkn, args := range toCompensate {
			go exec.performCompensation(args, tkn)
		}
	})
	return nil
}

func (tx *flowTx) completeCompensation(sid api.StepID, tkn api.Token) error {
	ex := tx.Value().Executions[sid]
	if !policy.WorkCompUnsettled(ex.WorkItems[tkn].Status) {
		return nil
	}
	return call.Perform(
		call.WithArgs(tx.raiseCompSucceeded, sid, tkn), tx.compensateFlow, tx.maybeDeactivate,
	)
}

func (tx *flowTx) failCompensation(sid api.StepID, tkn api.Token, errMsg string) error {
	ex := tx.Value().Executions[sid]
	if !policy.WorkCompUnsettled(ex.WorkItems[tkn].Status) {
		return nil
	}
	if err := tx.raiseCompFailed(sid, tkn, errMsg); err != nil {
		return err
	}
	return call.Perform(tx.compensateFlow, tx.maybeDeactivate)
}

func (tx *flowTx) scheduleCompensationRetry(sid api.StepID, tkn api.Token, errMsg string) error {
	ex := tx.Value().Executions[sid]
	work, ok := ex.WorkItems[tkn]
	if !ok || !policy.WorkCompActive(work.Status) {
		return nil
	}

	st := tx.Value().Plan.Steps[sid]
	if nextRetryAt, ok := tx.nextRetry(st, work.RetryCount); ok {
		err := tx.raiseCompRetryScheduled(raiseCompRetryScheduledArgs{
			stepID:      sid,
			token:       tkn,
			work:        work,
			errMsg:      errMsg,
			nextRetryAt: nextRetryAt,
		})
		if err != nil {
			return err
		}
		return tx.scheduleCompensationTask(sid, tkn, nextRetryAt)
	}

	return tx.failCompensation(sid, tkn, errMsg)
}

func (e *ExecContext) performCompensation(args api.Args, tkn api.Token) {
	comp, err := e.engine.steps.Compensator(e.step)
	if err != nil {
		slog.Error("Failed to resolve step compensator", log.StepID(e.stepID), log.Error(err))
		return
	}
	if comp == nil {
		return
	}
	rt := compRuntime{e}
	if err := comp(rt, e.step, args, tkn); err != nil {
		settleFailure(rt, tkn, err)
	}
}

func (tx *flowTx) compensationContext(st *api.Step) *ExecContext {
	return &ExecContext{
		engine:  tx.Engine,
		step:    st,
		meta:    tx.Value().Metadata,
		schemas: tx.Value().Plan.Schemas,
		secrets: tx.secrets,
		flowID:  tx.flowID,
		stepID:  st.ID,
	}
}

func (tx *flowTx) scheduleCompensationTask(sid api.StepID, tkn api.Token, retryAt time.Time) error {
	fs := api.FlowStep{
		FlowID: tx.flowID,
		StepID: sid,
	}
	return tx.scheduleEvent(compensateKey(fs, tkn), retryAt,
		compensationRetryReady,
		scheduledWork{
			StepID: sid,
			Token:  tkn,
		})
}

func (tx *flowTx) handleCompensationRetry(sid api.StepID, tkn api.Token) error {
	fl := tx.Value()
	if fl.ID == "" {
		return nil
	}

	ex := fl.Executions[sid]
	work, ok := ex.WorkItems[tkn]
	if !ok {
		return nil
	}
	now := tx.Now()
	retryAt, pending := policy.CompRetryAt(&work, now)
	if !pending {
		return nil
	}
	if retryAt.After(now) {
		return tx.scheduleCompensationTask(sid, tkn, retryAt)
	}

	st := fl.Plan.Steps[sid]
	if !tx.canDispatchLocally(st) {
		return ErrDispatchUnavailable
	}

	if err := tx.raiseCompStarted(sid, tkn); err != nil {
		return err
	}
	args := compensationArgs(st, &ex, &work)

	exec := tx.compensationContext(st)
	tx.OnSuccess(func(api.FlowState, []*timebox.Event) {
		go exec.performCompensation(args, tkn)
	})
	return nil
}

func (tx *flowTx) recoverCompensations() error {
	var rollsBack func(api.StepID) bool
	var seq int64
	for sid := range tx.Value().Executions {
		st, ok := tx.Value().Plan.Steps[sid]
		if !ok {
			continue
		}
		comp, err := tx.Engine.steps.Compensator(st)
		if err != nil {
			slog.Error("Failed to resolve step compensator", log.StepID(sid), log.Error(err))
			continue
		}
		if comp == nil {
			continue
		}
		if rollsBack == nil || seq != tx.NextSequence() {
			fl := tx.Value()
			rollsBack, err = tx.rollbackFilter(&fl)
			if err != nil {
				return err
			}
			seq = tx.NextSequence()
		}
		if err := tx.recoverStepCompensations(sid, rollsBack(sid)); err != nil {
			return err
		}
	}
	return nil
}

func (tx *flowTx) recoverStepCompensations(sid api.StepID, rollback bool) error {
	fl := tx.Value()
	ex := fl.Executions[sid]
	now := tx.Now()
	for tkn, work := range ex.WorkItems {
		if retryAt, ok := policy.CompRetryAt(&work, now); ok {
			if err := tx.scheduleCompensationTask(sid, tkn, retryAt); err != nil {
				return err
			}
			continue
		}
		if !policy.WorkSucceeded(work.Status) {
			continue
		}
		if rollback {
			return tx.compensateFlow()
		}
		if policy.StepFailed(ex.Status) {
			return tx.settleStep(sid)
		}
	}
	return nil
}

func (tx *flowTx) raiseCompStarted(sid api.StepID, tkn api.Token) error {
	if err := tx.checkWorkTransition(sid, tkn, api.WorkCompensating); err != nil {
		return err
	}
	st := tx.Value().Plan.Steps[sid]
	var hash string
	if st.HTTP != nil && st.HTTP.Compensate.Async() {
		hash = tx.newCallbackHash(tkn, api.ActionCompensate)
	}
	if err := events.Raise(tx.FlowAggregator, api.EventTypeCompStarted,
		api.CompStartedEvent{
			FlowID:   tx.flowID,
			StepID:   sid,
			Token:    tkn,
			Callback: hash,
		},
	); err != nil {
		return err
	}
	fl := tx.Value()
	if at, ok := tx.workDeadline(&fl, sid, tkn); ok {
		return tx.scheduleWorkDeadlineAt(sid, tkn, at)
	}
	return nil
}

func (tx *flowTx) raiseCompSucceeded(sid api.StepID, tkn api.Token) error {
	if err := tx.checkWorkTransition(sid, tkn, api.WorkCompensated); err != nil {
		return err
	}
	return events.Raise(tx.FlowAggregator, api.EventTypeCompSucceeded,
		api.CompSucceededEvent{
			FlowID: tx.flowID,
			StepID: sid,
			Token:  tkn,
		},
	)
}

func (tx *flowTx) raiseCompFailed(sid api.StepID, tkn api.Token, errMsg string) error {
	if err := tx.checkWorkTransition(sid, tkn, api.WorkCompFailed); err != nil {
		return err
	}
	return events.Raise(tx.FlowAggregator, api.EventTypeCompFailed,
		api.CompFailedEvent{
			FlowID: tx.flowID,
			StepID: sid,
			Token:  tkn,
			Error:  errMsg,
		},
	)
}

type raiseCompRetryScheduledArgs struct {
	stepID      api.StepID
	token       api.Token
	work        api.WorkState
	errMsg      string
	nextRetryAt time.Time
}

func (tx *flowTx) raiseCompRetryScheduled(args raiseCompRetryScheduledArgs) error {
	if err := tx.checkWorkTransition(args.stepID, args.token, api.WorkCompPending); err != nil {
		return err
	}
	return events.Raise(tx.FlowAggregator, api.EventTypeCompRetryScheduled,
		api.CompRetryScheduledEvent{
			FlowID:      tx.flowID,
			StepID:      args.stepID,
			Token:       args.token,
			RetryCount:  args.work.RetryCount + 1,
			NextRetryAt: args.nextRetryAt,
			Error:       args.errMsg,
		},
	)
}

// compensationPending reports whether succeeded work still owes an unstarted compensation, which a
// terminal flow must not deactivate out from under
func (tx *flowTx) compensationPending(fl *api.FlowState) (bool, error) {
	if !hasCompensatableWork(fl) {
		return false, nil
	}
	rollsBack, err := tx.rollbackFilter(fl)
	if err != nil {
		return false, err
	}
	for sid, ex := range fl.Executions {
		st, ok := fl.Plan.Steps[sid]
		if !ok || !hasSucceededWork(&ex) {
			continue
		}
		if !policy.StepFailed(ex.Status) && !rollsBack(sid) {
			continue
		}
		if comp, err := tx.steps.Compensator(st); err == nil && comp != nil {
			return true, nil
		}
	}
	return false, nil
}

func compensationActive(fl *api.FlowState) bool {
	for _, ex := range fl.Executions {
		for _, work := range ex.WorkItems {
			if policy.WorkCompUnsettled(work.Status) {
				return true
			}
		}
	}
	return false
}

func compensationArgs(st *api.Step, ex *api.ExecutionState, work *api.WorkState) api.Args {
	inputs := ex.Inputs.Apply(work.Inputs)
	res := api.Args{}
	for name, attr := range st.Attributes {
		if attr == nil || !attr.Compensated {
			continue
		}
		mapped, _ := st.MappedName(name)
		src := inputs
		if attr.IsOutput() {
			src = work.Outputs
		}
		if v, ok := src[mapped]; ok {
			res[mapped] = v
		}
	}
	return res
}

func hasCompensatableWork(fl *api.FlowState) bool {
	for sid, ex := range fl.Executions {
		if st, ok := fl.Plan.Steps[sid]; ok && st.CanCompensate() && hasSucceededWork(&ex) {
			return true
		}
	}
	return false
}

func hasSucceededWork(ex *api.ExecutionState) bool {
	for _, work := range ex.WorkItems {
		if policy.WorkSucceeded(work.Status) {
			return true
		}
	}
	return false
}

func compensateKey(fs api.FlowStep, tkn api.Token) []string {
	return []string{string(fs.FlowID), "comp", string(fs.StepID), string(tkn)}
}
