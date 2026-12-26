package log_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/log"
)

type errStub string

func TestFlowID(t *testing.T) {
	attr := log.FlowID(api.FlowID("flow-123"))
	assert.Equal(t, "flow_id=flow-123", attr.String())
}

func TestStepID(t *testing.T) {
	attr := log.StepID(api.StepID("step-abc"))
	assert.Equal(t, "step_id=step-abc", attr.String())
}

func TestStatus(t *testing.T) {
	attr := log.Status("completed")
	assert.Equal(t, "status=completed", attr.String())
}

func TestToken(t *testing.T) {
	attr := log.Token("token-xyz")
	assert.Equal(t, "token=token-xyz", attr.String())
}

func TestError(t *testing.T) {
	attr := log.Error(nil)
	assert.Equal(t, "error=", attr.String())

	attr = log.Error(errStub("boom"))
	assert.Equal(t, "error=boom", attr.String())
}

func TestErrorString(t *testing.T) {
	attr := log.ErrorString("badness")
	assert.Equal(t, "error=badness", attr.String())
}

func (e errStub) Error() string { return string(e) }
