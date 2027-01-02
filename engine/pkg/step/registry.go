// Package step defines the contract between Argyll and Step implementations
package step

import (
	"errors"
	"fmt"
	"maps"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	// Registry answers which handler runs a Step
	Registry struct {
		handlers Handlers
	}

	// Handlers maps each Step type to the implementation that runs it
	Handlers api.Map[api.StepType, *Handler]

	// Handler describes the capabilities supplied by a Step implementation. An Inline handler's
	// Invoke runs in the transaction starting its work and reruns on retry, so it must be pure,
	// bounded, and free of I/O
	Handler struct {
		Validate   ValidateFunc
		Invoke     WorkFunc
		Health     HealthFunc
		Resource   ResourceFunc
		Children   ChildrenFunc
		Compensate WorkFunc
		Inline     bool
	}

	// ValidateFunc validates step-type-specific configuration
	ValidateFunc func(*api.Step) error

	// WorkFunc runs a Step's Work Item, or reverses a completed one when it compensates, in which
	// case it receives only the compensated Attributes
	WorkFunc func(Runtime, *api.Step, api.Args, api.Token) error

	// Runtime exposes engine services available during work execution. RetryWork lets the work's
	// retry settings try again and FailWork never does
	Runtime interface {
		FlowID() api.FlowID
		StepID() api.StepID
		Attempt() int
		Metadata() api.Metadata
		Schemas() api.Schemas
		CompleteWork(api.Token, api.Args) error
		RetryWork(api.Token, error) error
		FailWork(api.Token, error) error
		UpdateHealth(api.HealthStatus, error) error
	}

	// HealthFunc judges a Step without I/O, given the runs an Inline handler has made on this node
	HealthFunc func(*api.Step, Runs) api.HealthState

	// ResourceFunc returns the Resource a Step's health belongs to
	ResourceFunc func(*api.Step) (Resource, error)

	// ChildrenFunc reports the Goal sets a Step expands into
	ChildrenFunc func(*api.Step) *api.Goals
)

var (
	ErrCompensatorRequired = errors.New("compensator required")
)

// NewRegistry freezes a handler set for lock-free lookup
func NewRegistry(handlers Handlers) *Registry {
	return &Registry{handlers: maps.Clone(handlers)}
}

// Lookup returns the handler registered for a Step type
func (r *Registry) Lookup(stepType api.StepType) (*Handler, error) {
	handler, ok := r.handlers[stepType]
	if !ok {
		return nil, fmt.Errorf("%w: %s", api.ErrInvalidStepType, stepType)
	}
	return handler, nil
}

// Validate dispatches step-type-specific validation to the handler
func (r *Registry) Validate(st *api.Step) error {
	handler, err := r.Lookup(st.Type)
	if err != nil {
		return err
	}
	if st.CanCompensate() && handler.Compensate == nil {
		return ErrCompensatorRequired
	}
	if handler.Validate == nil {
		return nil
	}
	return handler.Validate(st)
}

// Health reports a Step's health, unknown when the handler evaluates none
func (r *Registry) Health(st *api.Step, runs Runs) (api.HealthState, error) {
	handler, err := r.Lookup(st.Type)
	if err != nil {
		return api.HealthState{}, err
	}
	if handler.Health == nil {
		return api.HealthState{Status: api.HealthUnknown}, nil
	}
	return handler.Health(st, runs), nil
}

// Resource returns what a Step's health belongs to, its own hash when the handler names nothing
func (r *Registry) Resource(st *api.Step) (Resource, error) {
	if handler, err := r.Lookup(st.Type); err == nil && handler.Resource != nil {
		return handler.Resource(st)
	}
	return HashResource(st)
}

// Children returns the Goal sets a Step expands into
func (r *Registry) Children(st *api.Step) (*api.Goals, error) {
	handler, err := r.Lookup(st.Type)
	if err != nil || handler.Children == nil {
		return nil, err
	}
	return handler.Children(st), nil
}

// Compensator returns the Step's compensation, nil when it has none
func (r *Registry) Compensator(st *api.Step) (WorkFunc, error) {
	handler, err := r.Lookup(st.Type)
	if err != nil || !st.CanCompensate() {
		return nil, err
	}
	return handler.Compensate, nil
}

// With returns a copy of the handlers extended by others, where a later set replaces a Step type an
// earlier one registers
func (h Handlers) With(others ...Handlers) Handlers {
	return api.Apply(h, others...)
}
