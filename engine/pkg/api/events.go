package api

import "time"

type (
	// StepRegisteredEvent is emitted when a Step is registered with the engine
	StepRegisteredEvent struct {
		Step   *Step     `json:"step"`
		Spaces []SpaceID `json:"spaces,omitempty"`
	}

	// StepUnregisteredEvent is emitted when a Step is removed from the engine
	StepUnregisteredEvent struct {
		StepID StepID    `json:"step_id"`
		Spaces []SpaceID `json:"spaces,omitempty"`
	}

	// StepUpdatedEvent is emitted when a Step definition is modified
	StepUpdatedEvent struct {
		Step   *Step     `json:"step"`
		Spaces []SpaceID `json:"spaces,omitempty"`
	}

	// SpaceRegisteredEvent is emitted when a Space is registered
	SpaceRegisteredEvent struct {
		Space   Space    `json:"space"`
		StepIDs []StepID `json:"step_ids,omitempty"`
	}

	// SpaceUpdatedEvent is emitted when a Space is updated
	SpaceUpdatedEvent struct {
		Space   Space    `json:"space"`
		StepIDs []StepID `json:"step_ids,omitempty"`
	}

	// SpaceUnregisteredEvent is emitted when a Space is removed
	SpaceUnregisteredEvent struct {
		SpaceID SpaceID `json:"space_id"`
	}

	// FeedRegisteredEvent is emitted when a Feed is registered
	FeedRegisteredEvent struct {
		Feed *Feed `json:"feed"`
	}

	// FeedUpdatedEvent is emitted when a Feed definition is replaced
	FeedUpdatedEvent struct {
		Feed *Feed `json:"feed"`
	}

	// FeedUnregisteredEvent is emitted when a Feed is removed
	FeedUnregisteredEvent struct {
		FeedID FeedID `json:"feed_id"`
	}

	// SchemaRegisteredEvent is emitted when an Attribute name gains a Schema
	SchemaRegisteredEvent struct {
		Schema *Schema `json:"schema"`
	}

	// SchemaUpdatedEvent is emitted when an Attribute name's Schema is replaced
	SchemaUpdatedEvent struct {
		Schema *Schema `json:"schema"`
	}

	// SchemaUnregisteredEvent is emitted when an Attribute name returns to untyped
	SchemaUnregisteredEvent struct {
		Name Name `json:"name"`
	}

	// FeedFoldedEvent records the value one contribution produced
	FeedFoldedEvent struct {
		Value   any    `json:"value"`
		FeedID  FeedID `json:"feed_id"`
		Version string `json:"version"`
	}

	// FeedFoldFailedEvent records a contribution the Fold rejected
	FeedFoldFailedEvent struct {
		Outputs Args   `json:"outputs"`
		FeedID  FeedID `json:"feed_id"`
		Version string `json:"version"`
		FlowID  FlowID `json:"flow_id"`
		StepID  StepID `json:"step_id"`
		Error   string `json:"error"`
	}

	// StepHealthChangedEvent is emitted when a Step's health status changes
	StepHealthChangedEvent struct {
		NodeID NodeID       `json:"node_id"`
		StepID StepID       `json:"step_id"`
		Status HealthStatus `json:"status"`
		Error  string       `json:"error,omitempty"`
	}

	// FlowStartedEvent is emitted when a Flow execution begins
	FlowStartedEvent struct {
		Plan     *ExecutionPlan `json:"plan"`
		Metadata Metadata       `json:"metadata,omitempty"`
		Tags     Tags           `json:"tags,omitempty"`
		FlowID   FlowID         `json:"flow_id"`
	}

	// FlowCompletedEvent is emitted when a Flow completes successfully
	FlowCompletedEvent struct {
		Result Args   `json:"result"`
		FlowID FlowID `json:"flow_id"`
	}

	// FlowFailedEvent is emitted when a Flow fails
	FlowFailedEvent struct {
		FlowID FlowID `json:"flow_id"`
		Error  string `json:"error"`
	}

	// StepStartedEvent is emitted when a Step begins execution
	StepStartedEvent struct {
		Inputs    Args           `json:"inputs"`
		Sources   InputSources   `json:"sources,omitempty"`
		WorkItems map[Token]Args `json:"work_items"`
		FlowID    FlowID         `json:"flow_id"`
		StepID    StepID         `json:"step_id"`
	}

	// StepCompletedEvent is emitted when a Step completes successfully
	StepCompletedEvent struct {
		Outputs  Args   `json:"outputs"`
		FlowID   FlowID `json:"flow_id"`
		StepID   StepID `json:"step_id"`
		Duration int64  `json:"duration"`
	}

	// StepFailedEvent is emitted when a Step fails
	StepFailedEvent struct {
		FlowID      FlowID       `json:"flow_id"`
		StepID      StepID       `json:"step_id"`
		Error       string       `json:"error"`
		Inputs      Args         `json:"inputs,omitempty"`
		Sources     InputSources `json:"sources,omitempty"`
		Unsatisfied []Name       `json:"unsatisfied,omitempty"`
	}

	// StepSkippedEvent is emitted when a Step is skipped due to Predicate
	StepSkippedEvent struct {
		FlowID      FlowID       `json:"flow_id"`
		StepID      StepID       `json:"step_id"`
		Reason      string       `json:"reason"`
		Inputs      Args         `json:"inputs,omitempty"`
		Sources     InputSources `json:"sources,omitempty"`
		Unsatisfied []Name       `json:"unsatisfied,omitempty"`
	}

	// AttributeSetEvent is emitted when a Flow Attribute value is set
	AttributeSetEvent struct {
		Value  any    `json:"value"`
		FlowID FlowID `json:"flow_id"`
		StepID StepID `json:"step_id"`
		Key    Name   `json:"key"`
	}

	// WorkStartedEvent is emitted when a Work Item begins execution
	WorkStartedEvent struct {
		Inputs   Args   `json:"inputs"`
		FlowID   FlowID `json:"flow_id"`
		StepID   StepID `json:"step_id"`
		Token    Token  `json:"token"`
		Callback string `json:"callback,omitempty"`
	}

	// WorkSucceededEvent is emitted when a Work Item succeeds
	WorkSucceededEvent struct {
		Outputs Args   `json:"outputs"`
		Usage   Usage  `json:"usage,omitempty"`
		FlowID  FlowID `json:"flow_id"`
		StepID  StepID `json:"step_id"`
		Token   Token  `json:"token"`
	}

	// ChildUsageUpdatedEvent replaces a settled Flow Step Work Item's usage with its child Flow's
	// latest total
	ChildUsageUpdatedEvent struct {
		Usage  Usage  `json:"usage"`
		FlowID FlowID `json:"flow_id"`
		StepID StepID `json:"step_id"`
		Token  Token  `json:"token"`
	}

	// WorkFailedEvent is emitted when a Work Item fails permanently
	WorkFailedEvent struct {
		Usage  Usage  `json:"usage,omitempty"`
		FlowID FlowID `json:"flow_id"`
		StepID StepID `json:"step_id"`
		Token  Token  `json:"token"`
		Error  string `json:"error"`
	}

	// WorkNotCompletedEvent is emitted when a Work Item fails transiently
	WorkNotCompletedEvent struct {
		Usage  Usage  `json:"usage,omitempty"`
		FlowID FlowID `json:"flow_id"`
		StepID StepID `json:"step_id"`
		Token  Token  `json:"token"`
		Error  string `json:"error"`
	}

	// WorkRetryScheduledEvent is emitted when a failed Work Item is to be retried
	WorkRetryScheduledEvent struct {
		NextRetryAt time.Time `json:"next_retry_at"`
		FlowID      FlowID    `json:"flow_id"`
		StepID      StepID    `json:"step_id"`
		Token       Token     `json:"token"`
		Error       string    `json:"error"`
		RetryCount  int       `json:"retry_count"`
	}

	// DispatchDeferredEvent is emitted when runnable work cannot be started immediately and must be
	// picked up later
	DispatchDeferredEvent struct {
		FlowID FlowID `json:"flow_id"`
		StepID StepID `json:"step_id"`
	}

	// FlowDeactivatedEvent is emitted when a Flow becomes inactive
	FlowDeactivatedEvent struct {
		FlowID FlowID     `json:"flow_id"`
		Status FlowStatus `json:"status"`
	}

	// CompStartedEvent is emitted when compensation begins for a Work Item
	CompStartedEvent struct {
		FlowID   FlowID `json:"flow_id"`
		StepID   StepID `json:"step_id"`
		Token    Token  `json:"token"`
		Callback string `json:"callback,omitempty"`
	}

	// CompRetryScheduledEvent is emitted when compensation awaits a retry
	CompRetryScheduledEvent struct {
		NextRetryAt time.Time `json:"next_retry_at"`
		FlowID      FlowID    `json:"flow_id"`
		StepID      StepID    `json:"step_id"`
		Token       Token     `json:"token"`
		Error       string    `json:"error"`
		RetryCount  int       `json:"retry_count"`
	}

	// CompSucceededEvent is emitted when compensation succeeds
	CompSucceededEvent struct {
		FlowID FlowID `json:"flow_id"`
		StepID StepID `json:"step_id"`
		Token  Token  `json:"token"`
	}

	// CompFailedEvent is emitted when compensation fails permanently
	CompFailedEvent struct {
		FlowID FlowID `json:"flow_id"`
		StepID StepID `json:"step_id"`
		Token  Token  `json:"token"`
		Error  string `json:"error"`
	}

	// EventType names the kind of event an aggregate records
	EventType string
)

// Event types of the catalog, cluster, Feed, and Flow aggregates
const (
	EventTypeStepRegistered     EventType = "step_registered"
	EventTypeStepUnregistered   EventType = "step_unregistered"
	EventTypeStepUpdated        EventType = "step_updated"
	EventTypeSpaceRegistered    EventType = "space_registered"
	EventTypeSpaceUpdated       EventType = "space_updated"
	EventTypeSpaceUnregistered  EventType = "space_unregistered"
	EventTypeFeedRegistered     EventType = "feed_registered"
	EventTypeFeedUpdated        EventType = "feed_updated"
	EventTypeFeedUnregistered   EventType = "feed_unregistered"
	EventTypeSchemaRegistered   EventType = "schema_registered"
	EventTypeSchemaUpdated      EventType = "schema_updated"
	EventTypeSchemaUnregistered EventType = "schema_unregistered"
	EventTypeFeedFolded         EventType = "feed_folded"
	EventTypeFeedFoldFailed     EventType = "feed_fold_failed"
	EventTypeStepHealthChanged  EventType = "step_health_changed"
	EventTypeFlowDeactivated    EventType = "flow_deactivated"
	EventTypeFlowStarted        EventType = "flow_started"
	EventTypeFlowCompleted      EventType = "flow_completed"
	EventTypeFlowFailed         EventType = "flow_failed"
	EventTypeAttributeSet       EventType = "attribute_set"
	EventTypeStepStarted        EventType = "step_started"
	EventTypeStepCompleted      EventType = "step_completed"
	EventTypeStepFailed         EventType = "step_failed"
	EventTypeStepSkipped        EventType = "step_skipped"
	EventTypeWorkStarted        EventType = "work_started"
	EventTypeWorkSucceeded      EventType = "work_succeeded"
	EventTypeWorkFailed         EventType = "work_failed"
	EventTypeWorkNotCompleted   EventType = "work_not_completed"
	EventTypeWorkRetryScheduled EventType = "work_retry_scheduled"
	EventTypeChildUsageUpdated  EventType = "child_usage_updated"
	EventTypeDispatchDeferred   EventType = "dispatch_deferred"
	EventTypeCompStarted        EventType = "comp_started"
	EventTypeCompRetryScheduled EventType = "comp_retry_scheduled"
	EventTypeCompSucceeded      EventType = "comp_succeeded"
	EventTypeCompFailed         EventType = "comp_failed"
)
