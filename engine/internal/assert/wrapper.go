package assert

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/engine/scheduler"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/config"
)

type (
	// Getter reads a flow's attribute values
	Getter interface {
		GetAttribute(api.FlowID, api.Name) (any, bool, error)
	}

	// FlowRef groups a Getter and FlowID for assertion helpers
	FlowRef struct {
		Getter Getter
		FlowID api.FlowID
	}

	// Wrapper wraps testify assertions with Argyll-specific helpers
	Wrapper struct {
		*testing.T
		*assert.Assertions
		Require *assert.Assertions
	}
)

// DefaultRetryInterval is the default polling interval for Eventually checks
const DefaultRetryInterval = 100 * time.Millisecond

// New creates a new test assertion wrapper with both assert and require from testify plus
// Argyll-specific helpers
func New(t *testing.T) *Wrapper {
	return &Wrapper{
		T:          t,
		Assertions: assert.New(t),
		Require:    assert.New(t),
	}
}

// StepValid asserts that a step is valid
func (w *Wrapper) StepValid(st *api.Step) {
	w.Helper()
	w.NoError(st.Validate())
	w.NotEmpty(st.ID)
	w.NotEmpty(st.Name)

	switch st.Type {
	case api.StepTypeService:
		w.NotNil(st.HTTP)
		if st.HTTP != nil {
			w.NotEmpty(st.HTTP.Invoke.Endpoint)
		}
	case api.StepTypeScript:
		w.NotNil(st.Script)
		if st.Script != nil {
			w.NotEmpty(st.Script.Language)
			w.NotEmpty(st.Script.Source)
		}
	}
}

// StepInvalid asserts that a step is invalid
func (w *Wrapper) StepInvalid(st *api.Step, expectedErrorContains string) {
	w.Helper()
	err := st.Validate()
	w.Error(err)
	if err != nil && expectedErrorContains != "" {
		w.Contains(err.Error(), expectedErrorContains)
	}
}

// FlowStatus asserts the status of a flow
func (w *Wrapper) FlowStatus(fl *api.FlowState, expected api.FlowStatus) {
	w.Helper()
	w.Equal(expected, fl.Status)
}

// FlowHasState asserts that a flow has specific state keys
func (w *Wrapper) FlowHasState(ref FlowRef, keys ...api.Name) {
	w.Helper()
	for _, key := range keys {
		_, ok, err := ref.Getter.GetAttribute(ref.FlowID, key)
		w.NoError(err)
		w.True(ok)
	}
}

// FlowStateEquals asserts that a state key has the expected value
func (w *Wrapper) FlowStateEquals(ref FlowRef, key api.Name, expected any) {
	w.Helper()
	val, ok, err := ref.Getter.GetAttribute(ref.FlowID, key)
	w.NoError(err)
	w.True(ok)
	w.Equal(expected, val)
}

// ConfigValid asserts that a configuration is valid
func (w *Wrapper) ConfigValid(cfg *config.Config) {
	w.Helper()
	w.NoError(cfg.Validate())
	w.True(cfg.StepTimeout > 0)
}

// ConfigInvalid asserts that a configuration is invalid
func (w *Wrapper) ConfigInvalid(cfg *config.Config, contains string) {
	w.Helper()
	err := cfg.Validate()
	w.Error(err)
	if contains != "" {
		w.Contains(err.Error(), contains)
	}
}

// Eventually runs a condition repeatedly until it passes or times out
func (w *Wrapper) Eventually(
	condition func() bool, timeout time.Duration, msg string,
) {
	w.Helper()
	deadline := scheduler.Now().Add(timeout)
	for scheduler.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(DefaultRetryInterval)
	}
	w.Fail(msg)
}

// EventuallyWithError runs a condition that returns an error until it succeeds or times out
func (w *Wrapper) EventuallyWithError(
	condition func() error, timeout time.Duration, msg string,
) {
	w.Helper()
	deadline := scheduler.Now().Add(timeout)
	var lastErr error
	for scheduler.Now().Before(deadline) {
		err := condition()
		if err == nil {
			return
		}
		lastErr = err
		time.Sleep(DefaultRetryInterval)
	}
	if lastErr != nil {
		w.Fail(msg + ": last error: " + lastErr.Error())
		return
	}
	w.Fail(msg)
}
