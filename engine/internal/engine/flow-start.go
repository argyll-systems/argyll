package engine

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/flow"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
	"github.com/argyll-systems/argyll/engine/pkg/util/call"
)

type flowTx struct {
	storeTx
	*FlowAggregator
	flowID  api.FlowID
	secrets map[api.Token]string
}

var (
	ErrInvariantViolated = errors.New("engine invariant violated")
)

// StartFlow validates a request, plans it against the catalog, and starts the Flow it describes
func (e *Engine) StartFlow(req api.CreateFlowRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	fl, err := e.GetFlowState(req.ID)
	if err == nil {
		return policy.CheckFlowRetry(fl.Plan, req.ExecutionPlanRequest)
	}
	if !errors.Is(err, api.ErrFlowNotFound) {
		return err
	}
	pl, err := e.CreatePlan(req.ExecutionPlanRequest)
	if err != nil {
		return err
	}
	opts := flow.Defaults(flow.WithTags(req.Tags))
	return e.flowTx(req.ID, func(tx *flowTx) error {
		if fl := tx.Value(); fl.ID != "" {
			return policy.CheckFlowRetry(fl.Plan, req.ExecutionPlanRequest)
		}
		return tx.startPlan(pl, opts)
	})
}

// CreatePlan builds an Execution Plan over the current catalog, narrowed to a Space when given
func (e *Engine) CreatePlan(req api.ExecutionPlanRequest) (*api.ExecutionPlan, error) {
	planReq, err := e.planRequest(req)
	if err != nil {
		return nil, err
	}
	return plan.Create(planReq)
}

// PreviewPlan builds a plan to show rather than run. Unlike CreatePlan, it keeps providers nothing
// can satisfy, so a caller can show the chain back to missing init inputs
func (e *Engine) PreviewPlan(req api.ExecutionPlanRequest) (*api.ExecutionPlan, error) {
	planReq, err := e.planRequest(req)
	if err != nil {
		return nil, err
	}
	return plan.Preview(planReq)
}

// StartPlan runs a trusted plan and checks its required inputs when the Flow starts
func (e *Engine) StartPlan(fid api.FlowID, pl *api.ExecutionPlan, apps ...flow.Applier) error {
	opts := flow.Defaults(apps...)
	return e.flowTx(fid, func(tx *flowTx) error {
		return tx.startPlan(pl, opts)
	})
}

// ValidatePlan checks a supplied plan tree against this engine's handlers and script languages
// before runtime inputs are bound
func (e *Engine) ValidatePlan(pl *api.ExecutionPlan) error {
	return e.validatePlan(pl, nil, stepSet{})
}

// Children returns the child Goal sets a Step expands into
func (e *Engine) Children(st *api.Step) (*api.Goals, error) {
	return e.steps.Children(st)
}

func (e *Engine) validatePlan(
	pl *api.ExecutionPlan, deferred util.Set[api.Name], ancestors stepSet,
) error {
	if err := pl.ValidateStructure(); err != nil {
		return err
	}
	if err := detectPlanCycles(pl); err != nil {
		return fmt.Errorf("%w: %w", api.ErrInvalidPlan, err)
	}
	schemas, err := compilePlanSchemas(pl.Schemas)
	if err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(pl.Feeds)) {
		if _, err := e.prepareFeed(pl.Feeds[id].Feed); err != nil {
			return fmt.Errorf("%w: Feed %s: %w", api.ErrInvalidPlan, id, err)
		}
	}
	for _, sid := range slices.Sorted(maps.Keys(pl.Steps)) {
		st := pl.Steps[sid]
		if err := e.validateStep(st); err != nil {
			return fmt.Errorf("%w: step %s: %w", api.ErrInvalidPlan, sid, err)
		}
		if err := e.checkTypedStep(schemas.forStep(st), st); err != nil {
			return fmt.Errorf("%w: step %s: %w", api.ErrInvalidPlan, sid, err)
		}
		goals, err := e.Children(st)
		if err != nil {
			return fmt.Errorf("%w: step %s: %w", api.ErrInvalidPlan, sid, err)
		}
		child, inputs, err := plan.ValidateChild(pl, st, goals, e.Matcher)
		if err != nil {
			return err
		}
		if child == nil {
			continue
		}
		if ancestors.Contains(sid) {
			return fmt.Errorf("%w: %w: step %s", api.ErrInvalidPlan, api.ErrCircularDependency, sid)
		}
		ancestors.Add(sid)
		err = e.validatePlan(child, inputs, ancestors)
		ancestors.Remove(sid)
		if err != nil {
			return fmt.Errorf("%w: child of %s", err, sid)
		}
	}
	return plan.ValidateDependencies(pl, deferred, e.Matcher)
}

func (e *Engine) planRequest(req api.ExecutionPlanRequest) (*plan.Request, error) {
	cat, err := e.GetCatalogState()
	if err != nil {
		return nil, err
	}

	if _, ok := cat.Spaces.Defined[req.SpaceID]; req.SpaceID != api.NoSpace && !ok {
		return nil, fmt.Errorf("%w: %s", api.ErrSpaceNotFound, req.SpaceID)
	}
	steps := cat.Steps
	if req.SpaceID != api.NoSpace {
		steps = cat.SpaceSteps(req.SpaceID)
	}

	return &plan.Request{
		Match:     e.Matcher,
		FeedValue: e.feedValue,
		Children:  e.Children,
		Catalog:   cat,
		Steps:     steps,
		Goals:     req.Goals,
		Init:      req.Init,
	}, nil
}

func (tx *flowTx) startPlan(pl *api.ExecutionPlan, opts *flow.Options) error {
	fl := tx.Value()
	if fl.ID != "" {
		return policy.CheckPlanRetry(policy.PlanRetryArgs{
			Existing: fl.Plan,
			Proposed: pl,
		})
	}
	if err := call.Perform(
		call.WithArg(validateParentMetadata, opts.Metadata),
		pl.ValidateInputs,
	); err != nil {
		return err
	}
	if err := events.Raise(tx.FlowAggregator, api.EventTypeFlowStarted,
		api.FlowStartedEvent{
			FlowID:   tx.flowID,
			Plan:     pl,
			Metadata: opts.Metadata,
			Tags:     opts.Tags,
		},
	); err != nil {
		return err
	}
	return tx.advanceFlow()
}

func (tx *flowTx) startChildFlow(sid api.StepID, tkn api.Token, inputs api.Args) error {
	fl := tx.Value()
	childPlan := fl.Plan.Children[sid]
	if childPlan == nil {
		return fmt.Errorf("%w: missing child plan for %s", api.ErrInvalidPlan, sid)
	}
	fs := api.FlowStep{
		FlowID: fl.ID,
		StepID: sid,
	}
	init := api.InitArgs{}
	for name, value := range inputs {
		init[name] = []any{value}
	}
	pl := childPlan.SetInit(init)
	if err := pl.ValidateInputs(); err != nil {
		return tx.raiseWorkFailed(sid, tkn, err.Error(), nil)
	}
	opts := flow.Defaults(flow.WithMetadata(fl.Metadata), flow.WithParent(fs, tkn))
	_, err := tx.flowTx(childFlowID(fs, tkn), func(child *flowTx) error {
		return child.startPlan(pl, opts)
	})
	return err
}

func (e *Engine) flowTx(fid api.FlowID, fn func(*flowTx) error) error {
	return e.flowStore.Transact(
		func(t *timebox.Transaction) error {
			tx := storeTx{
				Engine:      e,
				Transaction: t,
			}
			_, err := tx.flowTx(fid, fn)
			return err
		},
	)
}

func (tx storeTx) flowTx(fid api.FlowID, fn func(*flowTx) error) (api.FlowState, error) {
	return tx.Exec(tx.flowExec, events.FlowKey(fid),
		func(_ api.FlowState, ag *FlowAggregator) error {
			return fn(&flowTx{
				storeTx:        tx,
				FlowAggregator: ag,
				flowID:         fid,
			})
		},
	)
}

func childFlowID(parent api.FlowStep, tkn api.Token) api.FlowID {
	return api.FlowID(fmt.Sprintf("%s:%s:%s", parent.FlowID, parent.StepID, tkn))
}
