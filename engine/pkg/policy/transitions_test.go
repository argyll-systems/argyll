package policy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type TestState string

const (
	StateInit     TestState = "init"
	StateRunning  TestState = "running"
	StateComplete TestState = "complete"
	StateFailed   TestState = "failed"
)

func TestCanTransition(t *testing.T) {
	transitions := policy.StateTransitions[TestState]{
		StateInit:     util.SetOf(StateRunning, StateFailed),
		StateRunning:  util.SetOf(StateRunning, StateComplete, StateFailed),
		StateComplete: {},
		StateFailed:   {},
	}

	for _, args := range []policy.TransitionArgs[TestState]{
		{From: StateInit, To: StateRunning},
		{From: StateInit, To: StateFailed},
		{From: StateRunning, To: StateComplete},
		{From: StateRunning, To: StateFailed},
	} {
		assert.True(t, transitions.CanTransition(args))
	}

	for _, args := range []policy.TransitionArgs[TestState]{
		// The table lists StateRunning as its own successor, but staying put is not a transition
		{From: StateRunning, To: StateRunning},
		{From: StateInit, To: StateComplete},
		{From: StateComplete, To: StateRunning},
		{From: StateFailed, To: StateRunning},
		{From: "unknown", To: StateRunning},
	} {
		assert.False(t, transitions.CanTransition(args))
	}
}

func TestIsTerminal(t *testing.T) {
	transitions := policy.StateTransitions[TestState]{
		StateInit:     util.SetOf(StateRunning, StateFailed),
		StateRunning:  util.SetOf(StateComplete, StateFailed),
		StateComplete: {},
		StateFailed:   {},
	}

	assert.False(t, transitions.IsTerminal(StateInit))
	assert.False(t, transitions.IsTerminal(StateRunning))

	assert.True(t, transitions.IsTerminal(StateComplete))
	assert.True(t, transitions.IsTerminal(StateFailed))
}
