package events

import (
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/log"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

// Flow aggregate types and indexed Flow statuses
const (
	FlowPrefix          = "flow"
	FlowStatusActive    = "active"
	FlowStatusCompleted = "completed"
	FlowStatusFailed    = "failed"
	ChildFlowPrefix     = "child-flow"
)

// FlowAppliers contains the event applier functions for Flow events
var FlowAppliers = makeFlowAppliers()

// NewFlowState creates an empty Flow state with initialized maps for Attributes, Step executions,
// and timeouts
func NewFlowState() api.FlowState {
	return api.FlowState{
		Attributes: api.AttributeValues{},
		Executions: api.Executions{},
	}
}

// FlowKey returns the aggregate ID for a Flow, typed as a root or child Flow
func FlowKey[T ~string](flowID T) timebox.AggregateID {
	if strings.ContainsRune(string(flowID), ':') {
		return timebox.NewAggregateID(ChildFlowPrefix, timebox.ID(flowID))
	}
	return timebox.NewAggregateID(FlowPrefix, timebox.ID(flowID))
}

// ParseFlowID returns the Flow ID of a Flow aggregate
func ParseFlowID(id timebox.AggregateID) (api.FlowID, bool) {
	if !IsFlowEventID(id) {
		return "", false
	}
	return api.FlowID(id.Key), true
}

// FlowIndexer derives the status and tag indexes of Flow events
func FlowIndexer(evs []*timebox.Event) []*timebox.Index {
	res := make([]*timebox.Index, 0, len(evs))

	handleStarted := func(data api.FlowStartedEvent) {
		tags := make(map[string]bool, len(data.Tags))
		for _, tag := range data.Tags {
			tags[tag] = true
		}
		res = append(res, &timebox.Index{
			Status: new(FlowStatusActive),
			Tags:   tags,
		})
	}

	handleDeactivated := func(data api.FlowDeactivatedEvent) {
		res = append(res, &timebox.Index{
			Status: new(string(data.Status)),
		})
	}

	for _, ev := range evs {
		switch api.EventType(ev.Type) {
		case api.EventTypeFlowStarted:
			data, err := ev.GetValue[api.FlowStartedEvent]()
			if err != nil {
				logIndexDecodeFailure(ev, err)
				continue
			}
			handleStarted(data)
		case api.EventTypeFlowDeactivated:
			data, err := ev.GetValue[api.FlowDeactivatedEvent]()
			if err != nil {
				logIndexDecodeFailure(ev, err)
				continue
			}
			handleDeactivated(data)
		}
	}
	return res
}

// IsFlowEvent returns true if the event belongs to a Flow aggregate
func IsFlowEvent(ev *timebox.Event) bool {
	return IsFlowEventID(ev.AggregateID)
}

// IsFlowEventID returns true if the ID belongs to a Flow aggregate
func IsFlowEventID(id timebox.AggregateID) bool {
	return (id.Type == FlowPrefix || id.Type == ChildFlowPrefix) && id.Key != ""
}

// logIndexDecodeFailure reports an event the indexer cannot read. The indexer has no error path,
// and a lost start index hides an active Flow from recovery
func logIndexDecodeFailure(ev *timebox.Event, err error) {
	slog.Error("Flow index event decode failed",
		slog.String("aggregate_id", ev.AggregateID.String()),
		slog.Int64("sequence", ev.Sequence),
		slog.String("event_type", string(ev.Type)),
		log.Error(err))
}

func makeFlowAppliers() timebox.Appliers[api.FlowState] {
	return MakeAppliers(map[api.EventType]timebox.Applier[api.FlowState]{
		api.EventTypeFlowStarted:        timebox.MakeApplier(flowStarted),
		api.EventTypeFlowCompleted:      timebox.MakeApplier(flowCompleted),
		api.EventTypeFlowDeactivated:    timebox.MakeApplier(flowDeactivated),
		api.EventTypeFlowFailed:         timebox.MakeApplier(flowFailed),
		api.EventTypeStepStarted:        timebox.MakeApplier(stepStarted),
		api.EventTypeStepCompleted:      timebox.MakeApplier(stepCompleted),
		api.EventTypeStepFailed:         timebox.MakeApplier(stepFailed),
		api.EventTypeStepSkipped:        timebox.MakeApplier(stepSkipped),
		api.EventTypeAttributeSet:       timebox.MakeApplier(attributeSet),
		api.EventTypeWorkStarted:        timebox.MakeApplier(workStarted),
		api.EventTypeWorkSucceeded:      timebox.MakeApplier(workSucceeded),
		api.EventTypeWorkFailed:         timebox.MakeApplier(workFailed),
		api.EventTypeWorkNotCompleted:   timebox.MakeApplier(workNotCompleted),
		api.EventTypeWorkRetryScheduled: timebox.MakeApplier(workScheduled),
		api.EventTypeChildUsageUpdated:  timebox.MakeApplier(childUsageUpdated),
		api.EventTypeCompStarted:        timebox.MakeApplier(compStarted),
		api.EventTypeCompRetryScheduled: timebox.MakeApplier(compScheduled),
		api.EventTypeCompSucceeded:      timebox.MakeApplier(compSucceeded),
		api.EventTypeCompFailed:         timebox.MakeApplier(compFailed),
	})
}

func flowStarted(_ api.FlowState, ev *timebox.Event, data api.FlowStartedEvent) api.FlowState {
	execs := createExecutions(data.Plan)

	attributes := api.AttributeValues{}
	for key, values := range data.Plan.Init {
		attrs := make([]*api.AttributeValue, 0, len(values))
		for _, value := range values {
			attrs = append(attrs, &api.AttributeValue{
				Value: value,
				SetAt: ev.Timestamp,
			})
		}
		attributes[key] = attrs
	}

	return api.FlowState{
		ID:          data.FlowID,
		Status:      api.FlowActive,
		Plan:        data.Plan,
		Metadata:    data.Metadata,
		Tags:        data.Tags,
		Attributes:  attributes,
		Init:        slices.Sorted(maps.Keys(data.Plan.Init)),
		Executions:  execs,
		CreatedAt:   ev.Timestamp,
		LastUpdated: ev.Timestamp,
	}
}

func flowCompleted(fl api.FlowState, ev *timebox.Event, _ api.FlowCompletedEvent) api.FlowState {
	return fl.
		SetStatus(api.FlowCompleted).
		SetCompletedAt(ev.Timestamp).
		SetLastUpdated(ev.Timestamp)
}

func flowFailed(fl api.FlowState, ev *timebox.Event, data api.FlowFailedEvent) api.FlowState {
	return fl.
		SetStatus(api.FlowFailed).
		SetError(data.Error).
		SetCompletedAt(ev.Timestamp).
		SetLastUpdated(ev.Timestamp)
}

func flowDeactivated(
	fl api.FlowState, ev *timebox.Event, _ api.FlowDeactivatedEvent,
) api.FlowState {
	return fl.SetDeactivatedAt(ev.Timestamp).SetLastUpdated(ev.Timestamp)
}

func stepStarted(fl api.FlowState, ev *timebox.Event, data api.StepStartedEvent) api.FlowState {
	workItems := api.WorkItems{}
	for tkn, inputs := range data.WorkItems {
		workItems[tkn] = api.WorkState{
			Status: api.WorkPending,
			Inputs: inputs,
		}
	}

	ex := api.ExecutionState{
		Status:    api.StepPending,
		WorkItems: workItems,
	}

	updated := ex.
		SetStatus(api.StepActive).
		SetStart(asPosition(ev)).
		SetInputs(data.Inputs).
		SetSources(data.Sources)

	return fl.SetExecution(data.StepID, updated).SetLastUpdated(ev.Timestamp)
}

func stepCompleted(fl api.FlowState, ev *timebox.Event, data api.StepCompletedEvent) api.FlowState {
	ex := fl.Executions[data.StepID].
		SetStatus(api.StepCompleted).
		SetCompletion(asPosition(ev)).
		SetDuration(data.Duration).
		SetOutputs(data.Outputs)
	return fl.SetExecution(data.StepID, ex).SetLastUpdated(ev.Timestamp)
}

func stepFailed(fl api.FlowState, ev *timebox.Event, data api.StepFailedEvent) api.FlowState {
	ex := fl.Executions[data.StepID].
		SetStatus(api.StepFailed).
		SetError(data.Error).
		SetUnsatisfied(data.Unsatisfied).
		SetInputs(data.Inputs).
		SetSources(data.Sources).
		SetCompletion(asPosition(ev))
	return fl.SetExecution(data.StepID, ex).SetLastUpdated(ev.Timestamp)
}

func stepSkipped(fl api.FlowState, ev *timebox.Event, data api.StepSkippedEvent) api.FlowState {
	ex := fl.Executions[data.StepID].
		SetStatus(api.StepSkipped).
		SetError(data.Reason).
		SetUnsatisfied(data.Unsatisfied).
		SetInputs(data.Inputs).
		SetSources(data.Sources).
		SetCompletion(asPosition(ev))
	return fl.SetExecution(data.StepID, ex).SetLastUpdated(ev.Timestamp)
}

func attributeSet(fl api.FlowState, ev *timebox.Event, data api.AttributeSetEvent) api.FlowState {
	return fl.
		SetAttribute(data.Key, &api.AttributeValue{
			Value: data.Value,
			Step:  data.StepID,
			SetAt: ev.Timestamp,
		}).
		SetLastUpdated(ev.Timestamp)
}

func createExecutions(pl *api.ExecutionPlan) api.Executions {
	ex := api.Executions{}
	for sid := range pl.Steps {
		ex[sid] = api.ExecutionState{
			Status:    api.StepPending,
			WorkItems: api.WorkItems{},
		}
	}
	return ex
}

func workStarted(fl api.FlowState, ev *timebox.Event, data api.WorkStartedEvent) api.FlowState {
	ex := fl.Executions[data.StepID]
	work := ex.WorkItems[data.Token].
		SetStatus(api.WorkActive).
		SetStartedAt(ev.Timestamp).
		SetCompletedAt(time.Time{}).
		SetNextRetryAt(time.Time{}).
		AddCallback(data.Callback)

	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, work)).
		SetLastUpdated(ev.Timestamp)
}

func workSucceeded(fl api.FlowState, ev *timebox.Event, data api.WorkSucceededEvent) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}

	if len(item.Callbacks) > 0 {
		item.Discarded = policy.DiscardCallback(fl.Plan.Steps[data.StepID], fl.Status, ex.Status)
	}
	item = cancelRetry(item).
		SetStatus(api.WorkSucceeded).
		SetCompletedAt(ev.Timestamp).
		SetError("").
		SetOutputs(data.Outputs).
		AddUsage(data.Usage)

	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, item)).
		SetLastUpdated(ev.Timestamp)
}

func workFailed(fl api.FlowState, ev *timebox.Event, data api.WorkFailedEvent) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}

	item = cancelRetry(item).
		SetStatus(api.WorkFailed).
		SetCompletedAt(ev.Timestamp).
		SetError(data.Error).
		AddUsage(data.Usage)

	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, item)).
		SetLastUpdated(ev.Timestamp)
}

func workNotCompleted(
	fl api.FlowState, ev *timebox.Event, data api.WorkNotCompletedEvent,
) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}

	item = item.
		SetStatus(api.WorkNotCompleted).
		SetCompletedAt(ev.Timestamp).
		SetError(data.Error).
		AddUsage(data.Usage)

	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, item)).
		SetLastUpdated(ev.Timestamp)
}

func childUsageUpdated(
	fl api.FlowState, ev *timebox.Event, data api.ChildUsageUpdatedEvent,
) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}

	item = item.SetUsage(data.Usage)

	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, item)).
		SetLastUpdated(ev.Timestamp)
}

func workScheduled(
	fl api.FlowState, ev *timebox.Event, data api.WorkRetryScheduledEvent,
) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}

	item = item.
		SetStatus(api.WorkPending).
		SetRetryCount(data.RetryCount).
		SetNextRetryAt(data.NextRetryAt).
		SetError(data.Error)

	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, item)).
		SetLastUpdated(ev.Timestamp)
}

func compStarted(fl api.FlowState, ev *timebox.Event, data api.CompStartedEvent) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}
	// Each attempt restamps the start, so its deadline covers that attempt
	item = item.
		SetStatus(api.WorkCompensating).
		SetStartedAt(ev.Timestamp).
		SetNextRetryAt(time.Time{}).
		AddCallback(data.Callback)
	return fl.SetExecution(data.StepID, ex.SetWorkItem(data.Token, item))
}

func compScheduled(
	fl api.FlowState, ev *timebox.Event, data api.CompRetryScheduledEvent,
) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}
	item = item.
		SetStatus(api.WorkCompPending).
		SetRetryCount(data.RetryCount).
		SetNextRetryAt(data.NextRetryAt).
		SetError(data.Error)
	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, item)).
		SetLastUpdated(ev.Timestamp)
}

func compSucceeded(fl api.FlowState, ev *timebox.Event, data api.CompSucceededEvent) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}
	item = cancelRetry(item).
		SetStatus(api.WorkCompensated).
		SetCompletedAt(ev.Timestamp).
		SetError("")
	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, item)).
		SetLastUpdated(ev.Timestamp)
}

func compFailed(fl api.FlowState, ev *timebox.Event, data api.CompFailedEvent) api.FlowState {
	ex := fl.Executions[data.StepID]
	item, ok := ex.WorkItems[data.Token]
	if !ok {
		return fl
	}
	item = cancelRetry(item).
		SetStatus(api.WorkCompFailed).
		SetCompletedAt(ev.Timestamp).
		SetError(data.Error)
	return fl.
		SetExecution(data.StepID, ex.SetWorkItem(data.Token, item)).
		SetLastUpdated(ev.Timestamp)
}

// cancelRetry withdraws a retry still waiting to start when its Work Item settles
func cancelRetry(item api.WorkState) api.WorkState {
	if item.NextRetryAt.IsZero() {
		return item
	}
	return item.SetRetryCount(item.RetryCount - 1).SetNextRetryAt(time.Time{})
}

func asPosition(ev *timebox.Event) api.Position {
	return api.Position{
		At:  ev.Timestamp,
		Seq: ev.Sequence,
	}
}
