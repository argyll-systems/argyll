package api

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	// CreateFlowRequest contains parameters for starting a new flow
	CreateFlowRequest struct {
		ExecutionPlanRequest
		ID   FlowID `json:"id"`
		Tags Tags   `json:"tags,omitempty"`
	}

	// StartPlanRequest contains an execution plan to start as a new flow
	StartPlanRequest struct {
		Plan *ExecutionPlan `json:"plan"`
		ID   FlowID         `json:"id"`
		Tags Tags           `json:"tags,omitempty"`
	}

	// ExecutionPlanRequest contains parameters for creating an execution plan
	ExecutionPlanRequest struct {
		Init    InitArgs `json:"init"`
		SpaceID SpaceID  `json:"space_id,omitempty"`
		Goals   Goals    `json:"goals"`
	}

	// FlowStartedResponse is returned when a flow start succeeds
	FlowStartedResponse struct {
		Message string `json:"message"`
		FlowID  FlowID `json:"flow_id"`
	}

	// QueryFlowsRequest contains filter criteria and pagination options
	QueryFlowsRequest struct {
		Tags     Tags         `json:"tags,omitempty"`
		IDPrefix string       `json:"id_prefix,omitempty"`
		Cursor   string       `json:"cursor,omitempty"`
		Statuses []FlowStatus `json:"statuses,omitempty"`
		Limit    int          `json:"limit,omitempty"`
	}

	// QueryFlowsResponse contains a list of flow summaries
	QueryFlowsResponse struct {
		NextCursor string            `json:"next_cursor,omitempty"`
		Flows      []*QueryFlowsItem `json:"flows"`
		Count      int               `json:"count"`
		HasMore    bool              `json:"has_more,omitempty"`
	}

	// QueryFlowsItem provides summary information about a flow
	QueryFlowsItem struct {
		ID        FlowID     `json:"id"`
		Status    FlowStatus `json:"status"`
		Timestamp time.Time  `json:"timestamp"`
		Tags      Tags       `json:"tags,omitempty"`
		Error     string     `json:"error,omitempty"`
	}

	// FlowStatusResponse provides the minimal flow status payload
	FlowStatusResponse struct {
		ID     FlowID     `json:"id"`
		Status FlowStatus `json:"status"`
	}

	// StepRegisteredResponse is returned when a step registration succeeds
	StepRegisteredResponse struct {
		Step    *Step  `json:"step"`
		Message string `json:"message"`
	}

	// StepsListResponse contains a list of registered steps
	StepsListResponse struct {
		Steps []*Step `json:"steps"`
		Count int     `json:"count"`
	}

	// SpaceRegisteredResponse is returned when a space write succeeds
	SpaceRegisteredResponse struct {
		Space   Space  `json:"space"`
		Message string `json:"message"`
	}

	// SpacePreviewResponse contains a normalized Space and selected Step IDs
	SpacePreviewResponse struct {
		Space   Space    `json:"space"`
		StepIDs []StepID `json:"step_ids"`
	}

	// SpacesListResponse contains a list of spaces
	SpacesListResponse struct {
		Spaces []Space `json:"spaces"`
		Count  int     `json:"count"`
	}

	// FeedRegisteredResponse is returned when a Feed write succeeds
	FeedRegisteredResponse struct {
		Feed    *Feed  `json:"feed"`
		Message string `json:"message"`
	}

	// FeedsListResponse contains a list of Feeds
	FeedsListResponse struct {
		Feeds []*Feed `json:"feeds"`
		Count int     `json:"count"`
	}

	// FeedResponse contains a Feed definition and its current value
	FeedResponse struct {
		Feed  *Feed     `json:"feed"`
		State FeedState `json:"state"`
	}

	// SchemaResponse is returned when a Schema write succeeds
	SchemaResponse struct {
		Schema  *Schema `json:"schema"`
		Message string  `json:"message"`
	}

	// SchemasListResponse contains a list of Schemas
	SchemasListResponse struct {
		Schemas []*Schema `json:"schemas"`
		Count   int       `json:"count"`
	}

	// HealthResponse provides service health information
	HealthResponse struct {
		Service string         `json:"service"`
		Details map[string]any `json:"details,omitempty"`
		HealthState
	}

	// MessageResponse contains a simple message string
	MessageResponse struct {
		Message string `json:"message"`
	}
)

// Request size limits for starting and planning flows
const (
	MaxFlowIDLen = 256
	MaxGoalCount = 64
	MaxInitKeys  = 128
	MaxTagCount  = 32
)

var (
	ErrFlowIDEmpty   = errors.New("flow ID empty")
	ErrFlowIDInvalid = errors.New("flow ID contains invalid characters")
	ErrFlowIDTooLong = errors.New("flow ID too long")
	ErrGoalsRequired = errors.New("at least one goal step is required")
	ErrTooManyGoals  = errors.New("too many goals")
	ErrTooManyInit   = errors.New("too many init keys")
	ErrTooManyTags   = errors.New("too many tags")
)

// Sanitized returns the request, or a copy with its flow ID and every ID it references sanitized
func (r *CreateFlowRequest) Sanitized() *CreateFlowRequest {
	if r == nil {
		return &CreateFlowRequest{}
	}
	req := r.ExecutionPlanRequest.Sanitized()
	id := SanitizeID(r.ID)
	if req == &r.ExecutionPlanRequest && id == r.ID {
		return r
	}
	res := util.MutableCopy(r)
	res.ExecutionPlanRequest = *req
	res.ID = id
	return res
}

// Validate checks that the request has a valid flow ID and at least one goal
func (r *CreateFlowRequest) Validate() error {
	if err := validateFlowID(r.ID); err != nil {
		return err
	}
	if !r.Goals.Valid() {
		return ErrGoalsRequired
	}
	if err := validateGoalCount(r.Goals); err != nil {
		return err
	}
	if err := validateInitCount(r.Init); err != nil {
		return err
	}
	return validateTags(r.Tags)
}

// Sanitized returns the request, or a copy with its flow ID sanitized. The plan is executed as
// written, so starting it rejects a plan whose Steps are not valid as they stand
func (r *StartPlanRequest) Sanitized() *StartPlanRequest {
	if r == nil {
		return &StartPlanRequest{}
	}
	id := SanitizeID(r.ID)
	if id == r.ID {
		return r
	}
	res := util.MutableCopy(r)
	res.ID = id
	return res
}

// Validate checks the request's flow ID and tags, and that its plan stays within the limits a
// created flow would
func (r *StartPlanRequest) Validate() error {
	if err := validateFlowID(r.ID); err != nil {
		return err
	}
	if err := validateTags(r.Tags); err != nil {
		return err
	}
	if r.Plan == nil {
		return fmt.Errorf("%w: missing plan", ErrInvalidPlan)
	}
	if err := validateGoalCount(r.Plan.Goals); err != nil {
		return err
	}
	return validateInitCount(r.Plan.Init)
}

// Sanitized returns the request, or a copy with its goal and Space IDs sanitized
func (r *ExecutionPlanRequest) Sanitized() *ExecutionPlanRequest {
	if r == nil {
		return &ExecutionPlanRequest{}
	}
	spaceID := SanitizeID(r.SpaceID)
	goals := r.Goals.Sanitized()
	if spaceID == r.SpaceID && goals == &r.Goals {
		return r
	}
	res := util.MutableCopy(r)
	res.SpaceID = spaceID
	res.Goals = *goals
	return res
}

func validateGoalCount(goals Goals) error {
	if len(goals.AllSteps()) > MaxGoalCount {
		return fmt.Errorf("%w: maximum is %d", ErrTooManyGoals, MaxGoalCount)
	}
	return nil
}

func validateInitCount(init InitArgs) error {
	if len(init) > MaxInitKeys {
		return fmt.Errorf("%w: maximum is %d", ErrTooManyInit, MaxInitKeys)
	}
	return nil
}

func validateTags(tags Tags) error {
	if len(tags) > MaxTagCount {
		return fmt.Errorf("%w: maximum is %d", ErrTooManyTags, MaxTagCount)
	}
	if slices.Contains(tags, "") {
		return ErrTagEmpty
	}
	return nil
}

func validateFlowID(id FlowID) error {
	if id == "" {
		return ErrFlowIDEmpty
	}
	if unsanitized(id) {
		return ErrFlowIDInvalid
	}
	if len(id) > MaxFlowIDLen {
		return fmt.Errorf("%w: maximum is %d", ErrFlowIDTooLong, MaxFlowIDLen)
	}
	return nil
}
