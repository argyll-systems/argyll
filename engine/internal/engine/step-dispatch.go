package engine

import (
	"errors"
	"time"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

const localDispatchBackoff = 1 * time.Second

var (
	ErrDispatchUnavailable = errors.New("dispatch unavailable")
)

func (tx *flowTx) recoverWorkDispatch(fl *api.FlowState) error {
	now := tx.Now()
	steps := findWorkDispatchSteps(fl, now)
	if steps.IsEmpty() {
		return nil
	}

	for sid := range steps {
		if err := tx.scheduleWorkDispatch(sid, now); err != nil {
			return err
		}
	}
	return nil
}

func (tx *flowTx) scheduleWorkDispatch(sid api.StepID, at time.Time) error {
	fs := api.FlowStep{
		FlowID: tx.flowID,
		StepID: sid,
	}
	return tx.scheduleEvent(workDispatchKey(fs), at, workDispatchRequested, sid)
}

func (tx *flowTx) handleWorkDispatch(sid api.StepID) error {
	fl := tx.Value()
	if policy.FlowTerminal(fl.Status) || !policy.StepActive(fl.Executions[sid].Status) {
		return nil
	}
	return tx.dispatchStepWork(sid)
}

// dispatchStepWork starts a Step's due work from its scheduled wakeup, which stays armed for work
// this node cannot dispatch
func (tx *flowTx) dispatchStepWork(sid api.StepID) error {
	held, err := tx.startStepWork(sid)
	if err == nil && held {
		return ErrDispatchUnavailable
	}
	return err
}

func (tx *flowTx) raiseDispatchDeferred(sid api.StepID) error {
	return events.Raise(tx.FlowAggregator, api.EventTypeDispatchDeferred,
		api.DispatchDeferredEvent{
			FlowID: tx.flowID,
			StepID: sid,
		},
	)
}

func findWorkDispatchSteps(fl *api.FlowState, now time.Time) util.Set[api.StepID] {
	steps := util.Set[api.StepID]{}

	for sid, ex := range fl.Executions {
		if !policy.StepActive(ex.Status) {
			continue
		}
		st, ok := fl.Plan.Steps[sid]
		if !ok {
			continue
		}
		if policy.WorkReadyToDispatch(st, &ex, now) {
			steps.Add(sid)
		}
	}

	return steps
}

func workDispatchKey(fs api.FlowStep) []string {
	return []string{string(fs.FlowID), "dispatch", string(fs.StepID)}
}
