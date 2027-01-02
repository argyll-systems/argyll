package engine

import (
	"encoding/json"
	"time"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/internal/engine/scheduler"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
)

// applyMemoized completes a Work Item from its memoized result, reporting whether there was one
func (tx *flowTx) applyMemoized(sid api.StepID, tkn api.Token) (bool, error) {
	st := tx.Value().Plan.Steps[sid]
	if st.DefaultedHandling() != api.HandlingMemoized {
		return false, nil
	}
	path, err := tx.memoPath(sid, tkn)
	if err != nil {
		return false, err
	}
	sched, err := tx.pendingMemo(path)
	if err != nil || sched == nil {
		return false, err
	}
	outputs, err := sched.Message.GetValue[api.Args]()
	if err != nil {
		return false, err
	}
	return true, tx.raiseWorkSucceeded(sid, tkn, outputs, nil)
}

// recordMemoized retains a memoized Step's first successful outputs for its definition and inputs
// until the Step's memo TTL elapses
func (tx *flowTx) recordMemoized(sid api.StepID, tkn api.Token, outputs api.Args) error {
	st := tx.Value().Plan.Steps[sid]
	if st.DefaultedHandling() != api.HandlingMemoized {
		return nil
	}
	path, err := tx.memoPath(sid, tkn)
	if err != nil {
		return err
	}
	sched, err := tx.pendingMemo(path)
	if err != nil || sched != nil {
		return err
	}
	data, err := json.Marshal(outputs)
	if err != nil {
		return err
	}
	return scheduler.Schedule(tx.storeTx.Transaction, path, tx.memoDeadline(st), &timebox.Message{
		AggregateID: events.FlowKey(tx.flowID),
		Type:        memoExpired,
		Data:        data,
	})
}

// pendingMemo returns the unexpired memoized result at path, read within the current transaction so
// its commit is checked against it
func (tx *flowTx) pendingMemo(path []string) (*timebox.Schedule, error) {
	sched, err := scheduler.Load(tx.storeTx.Transaction, path)
	if err != nil || sched == nil || !sched.At.After(tx.Now()) {
		return nil, err
	}
	return sched, nil
}

func (tx *flowTx) memoDeadline(st *api.Step) time.Time {
	ttl := tx.config.Work.MemoTTL
	if st.WorkConfig != nil && st.WorkConfig.MemoTTL > 0 {
		ttl = st.WorkConfig.MemoTTL
	}
	return tx.Now().Add(time.Duration(ttl) * time.Millisecond)
}

// memoPath keys a memoized result by the Step and everything that shapes the result: its inputs
// with any declared metadata, an agent's Schemas, and a child Flow's plan
func (tx *flowTx) memoPath(sid api.StepID, tkn api.Token) ([]string, error) {
	fl := tx.Value()
	st := fl.Plan.Steps[sid]
	stepKey, err := st.HashKey()
	if err != nil {
		return nil, err
	}

	ex := fl.Executions[sid]
	fs := api.FlowStep{
		FlowID: tx.flowID,
		StepID: sid,
	}
	shape := api.Args{"inputs": ex.Inputs.Apply(ex.WorkItems[tkn].Inputs)}
	if st.Type == api.StepTypeFlow {
		child := fl.Plan.Children[sid]
		shape["plan"] = child
		shape["metadata"] = childMetaInputs(child, childMetadata(&fl, fs, tkn))
	} else {
		shape["metadata"] = st.MetaInputs(fl.Metadata.ForWork(fs, tkn))
	}
	if st.Type == api.StepTypeAgent {
		shape["schemas"] = st.DeclaredSchemas(fl.Plan.Schemas)
		shape["name"] = st.Name
		shape["description"] = st.Description
	}
	shapeKey, err := shape.HashKey()
	if err != nil {
		return nil, err
	}
	return []string{"memo", stepKey, shapeKey}, nil
}

// childMetadata returns what a child Flow's Steps read, with the child Flow's ID standing in for
// the tokens that never recur. The plan already fixes each Step's own ID
func childMetadata(fl *api.FlowState, fs api.FlowStep, tkn api.Token) api.Metadata {
	id := childFlowID(fs, tkn)
	res := fl.Metadata.Apply(api.Metadata{
		api.MetaFlowID:          id,
		api.MetaWorkToken:       id,
		api.MetaParentFlowID:    fs.FlowID,
		api.MetaParentStepID:    fs.StepID,
		api.MetaParentWorkToken: id,
	})
	delete(res, api.MetaStepID)
	return res
}

func childMetaInputs(pl *api.ExecutionPlan, meta api.Metadata) api.Args {
	res := api.Args{}
	for _, st := range pl.Steps {
		for _, attr := range st.Attributes {
			if !attr.IsMeta() {
				continue
			}
			if value, ok := meta[attr.MetaKey()]; ok {
				res[api.Name(attr.MetaKey())] = value
			}
		}
	}
	// Deeper Flows have parents beneath this Work Item, started by Steps the plan already fixes
	below := meta.Apply(api.Metadata{api.MetaParentFlowID: meta[api.MetaFlowID]})
	delete(below, api.MetaParentStepID)
	for _, child := range pl.Children {
		res = res.Apply(childMetaInputs(child, below))
	}
	return res
}
