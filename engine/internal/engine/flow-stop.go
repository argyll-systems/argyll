package engine

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util/call"
)

type parentWork struct {
	fs    api.FlowStep
	token api.Token
}

var (
	ErrFlowFailed            = errors.New("flow failed")
	ErrFlowOutputMissing     = errors.New("flow output missing")
	ErrPartialParentMetadata = errors.New("partial parent metadata")
)

func (tx *flowTx) checkTerminal() error {
	if err := tx.failAbandonedWork(); err != nil {
		return err
	}
	fl := tx.Value()
	if policy.FlowTerminal(fl.Status) {
		return nil
	}
	if policy.FlowComplete(&fl) {
		if err := events.Raise(tx.FlowAggregator, api.EventTypeFlowCompleted,
			api.FlowCompletedEvent{
				FlowID: tx.flowID,
				Result: flowResult(&fl),
			},
		); err != nil {
			return err
		}
		return tx.maybeDeactivate()
	}
	if tx.IsFlowFailed(&fl) {
		errMsg := tx.resolveFailureReason(&fl)
		if err := events.Raise(tx.FlowAggregator, api.EventTypeFlowFailed,
			api.FlowFailedEvent{
				FlowID: tx.flowID,
				Error:  errMsg,
			},
		); err != nil {
			return err
		}
		return call.Perform(tx.skipUnstarted, tx.maybeDeactivate)
	}
	return nil
}

func (tx *flowTx) skipUnstarted() error {
	for sid, ex := range tx.Value().Executions {
		if !policy.StepPending(ex.Status) {
			continue
		}
		if err := tx.skipPending(sid, ErrFlowFailed); err != nil {
			return err
		}
	}
	return nil
}

// maybeDeactivate reports the outcome to the parent, then deactivates once the parent can no longer
// order a rollback
func (tx *flowTx) maybeDeactivate() error {
	if !policy.FlowTerminal(tx.Value().Status) ||
		!tx.Value().DeactivatedAt.IsZero() {
		return nil
	}
	// Compensation may start new work, so sweep before testing for active work rather than after
	if err := call.Perform(tx.failAbandonedWork, tx.compensateFlow); err != nil {
		return err
	}
	parent, err := tx.completeParentWork()
	if err != nil {
		return err
	}
	fl := tx.Value()
	if hasActiveWork(&fl) {
		return nil
	}
	if pending, err := tx.compensationPending(&fl); pending || err != nil {
		return err
	}
	return tx.deactivate(parent)
}

func (tx *flowTx) failAbandonedWork() error {
	fl := tx.Value()
	for sid, ex := range fl.Executions {
		if !policy.FlowTerminal(fl.Status) && !policy.StepTerminal(ex.Status) {
			continue
		}
		abandoned := false
		for tkn, work := range ex.WorkItems {
			if !policy.WorkClaimableForRetry(work.Status) {
				continue
			}
			err := tx.raiseWorkFailed(sid, tkn, "execution no longer active", nil)
			if err != nil {
				return err
			}
			abandoned = true
		}
		if !abandoned || !policy.StepActive(ex.Status) {
			continue
		}
		if _, err := tx.checkStepCompletion(sid); err != nil {
			return err
		}
	}
	return nil
}

func (tx *flowTx) deactivate(parent api.FlowState) error {
	fl := tx.Value()
	if !fl.DeactivatedAt.IsZero() {
		return nil
	}
	released, err := tx.parentReleased(parentReleasedArgs{
		flow:   &fl,
		parent: &parent,
	})
	if err != nil || !released {
		return err
	}
	if err := events.Raise(tx.FlowAggregator, api.EventTypeFlowDeactivated,
		api.FlowDeactivatedEvent{
			FlowID: tx.flowID,
			Status: fl.Status,
		},
	); err != nil {
		return err
	}
	if err := call.Perform(tx.foldSettledFeeds, tx.foldAncestorStepMetrics); err != nil {
		return err
	}
	return tx.releaseChildFlows()
}

type parentReleasedArgs struct {
	flow   *api.FlowState
	parent *api.FlowState
}

func (*flowTx) parentReleased(args parentReleasedArgs) (bool, error) {
	target := &parentWork{}
	ok, err := readParentMeta(args.flow, target)
	if err != nil {
		return false, err
	}
	parent := args.parent
	if !ok || parent.ID == "" || !parent.DeactivatedAt.IsZero() {
		return true, nil
	}
	work := parent.Executions[target.fs.StepID].WorkItems[target.token]
	return policy.WorkRollbackSettled(work.Status), nil
}

func (tx *flowTx) releaseChildFlows() error {
	fl := tx.Value()
	for sid, ex := range fl.Executions {
		st, ok := fl.Plan.Steps[sid]
		if !ok || st.Type != api.StepTypeFlow {
			continue
		}
		fs := api.FlowStep{
			FlowID: fl.ID,
			StepID: sid,
		}
		for tkn := range ex.WorkItems {
			if _, err := tx.flowTx(childFlowID(fs, tkn), func(child *flowTx) error {
				return child.maybeDeactivate()
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// completeParentWork settles this Flow's outcome with its parent in tx and returns the parent's
// resulting state, so both halves land in one commit
func (tx *flowTx) completeParentWork() (api.FlowState, error) {
	fl := tx.Value()
	target := &parentWork{}
	ok, err := readParentMeta(&fl, target)
	if !ok || err != nil {
		return api.FlowState{}, err
	}
	return tx.completeParentFlowWork(fl, target)
}

func (tx *flowTx) completeParentFlowWork(
	child api.FlowState, target *parentWork,
) (api.FlowState, error) {
	usage := flowUsage(&child)
	settle := func(parentTx *flowTx) error {
		parent := parentTx.Value()
		if parent.ID == "" {
			return errors.Join(ErrGetFlowState, api.ErrFlowNotFound)
		}

		ex := parent.Executions[target.fs.StepID]
		work := ex.WorkItems[target.token]
		if !policy.WorkAcceptsResult(work.Status) {
			return parentTx.reportUsage(target, usage)
		}
		if err := parentTx.settleChildWork(child, target, usage); err != nil {
			return err
		}
		return parentTx.reportParentUsage()
	}
	return tx.flowTx(target.fs.FlowID, settle)
}

func (tx *flowTx) settleChildWork(child api.FlowState, target *parentWork, usage api.Usage) error {
	if child.Status == api.FlowCompleted {
		outputs := child.GetAttributes()
		err := validateFlowOutputs(tx.Value().Plan.Steps[target.fs.StepID], outputs)
		if err != nil {
			return tx.failWork(target.fs.StepID, target.token, err.Error(), usage)
		}
		return tx.completeWork(target.fs.StepID, target.token, outputs, usage)
	}

	errMsg := child.Error
	if errMsg == "" {
		errMsg = "child flow failed"
	}
	return tx.failWork(target.fs.StepID, target.token, errMsg, usage)
}

// resolveFailureReason follows the last Goal set to fail back to the failure that made it
// impossible
func (e *Engine) resolveFailureReason(fl *api.FlowState) string {
	sid, ok := policy.FailedGoal(fl)
	if !ok {
		return ErrFlowFailed.Error()
	}
	for {
		provider, ok := e.failedProvider(sid, fl)
		if !ok {
			return fmt.Sprintf("step %s failed: %s", sid, fl.Executions[sid].Error)
		}
		sid = provider
	}
}

// failedProvider returns the provider whose failure first left one of a Step's required inputs
// unsatisfiable
func (e *Engine) failedProvider(sid api.StepID, fl *api.FlowState) (api.StepID, bool) {
	if fl.Executions[sid].Error != ErrInputUnavailable.Error() {
		return "", false
	}
	var first api.StepID
	for name, attr := range fl.Plan.Steps[sid].Attributes {
		if !attr.IsRequired() {
			continue
		}
		if ok, err := e.inputSatisfiable(name, attr, fl); ok || err != nil {
			continue
		}
		provider, ok := policy.BlockingProvider(fl, name, attr.Collect())
		if !ok {
			return "", false
		}
		done := fl.Executions[provider].Completion
		if first == "" || done.Within(fl.Executions[first].Completion.Seq) {
			first = provider
		}
	}
	return first, policy.StepFailed(fl.Executions[first].Status)
}

// flowResult includes initial outputs of Goals excluded as already satisfied
func flowResult(fl *api.FlowState) api.Args {
	res := api.Args{}
	for _, sid := range policy.StartGoals(fl) {
		maps.Copy(res, fl.Executions[sid].Outputs)
		for _, name := range fl.Plan.Excluded.Satisfied[sid] {
			if value, ok := fl.FirstAttribute(name); ok {
				res[name] = value.Value
			}
		}
	}
	return res
}

func readParentMeta(fl *api.FlowState, target *parentWork) (bool, error) {
	if err := validateParentMetadata(fl.Metadata); err != nil {
		return false, fmt.Errorf("%w: %s", err, fl.ID)
	}

	meta := fl.Metadata
	fid, hasFlowID := meta.GetString[api.FlowID](api.MetaParentFlowID)
	sid, hasStepID := meta.GetString[api.StepID](api.MetaParentStepID)
	tkn, hasToken := meta.GetString[api.Token](api.MetaParentWorkToken)

	if !hasFlowID && !hasStepID && !hasToken {
		return false, nil
	}

	target.fs = api.FlowStep{
		FlowID: fid,
		StepID: sid,
	}
	target.token = tkn
	return true, nil
}

func validateFlowOutputs(st *api.Step, outputs api.Args) error {
	var missing []string
	for name, attr := range st.Attributes {
		if !attr.IsOutput() {
			continue
		}
		mapped, ok := st.MappedName(name)
		if !ok {
			continue
		}
		if _, ok := outputs[mapped]; !ok {
			missing = append(missing, string(mapped))
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("%w: %s", ErrFlowOutputMissing, strings.Join(missing, ", "))
	}
	return nil
}

func validateParentMetadata(meta api.Metadata) error {
	_, hasFlowID := meta.GetString[api.FlowID](api.MetaParentFlowID)
	_, hasStepID := meta.GetString[api.StepID](api.MetaParentStepID)
	_, hasToken := meta.GetString[api.Token](api.MetaParentWorkToken)
	if !hasFlowID && !hasStepID && !hasToken {
		return nil
	}
	if hasFlowID && hasStepID && hasToken {
		return nil
	}
	return ErrPartialParentMetadata
}
