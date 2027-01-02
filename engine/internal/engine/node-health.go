package engine

import (
	"maps"
	"sync"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step"
)

type (
	// nodeHealth holds what this node last learned about each Resource
	nodeHealth struct {
		states map[step.ResourceID]api.HealthState
		runs   map[step.ResourceID]step.Runs
		mu     sync.RWMutex
	}

	// resourceSteps holds the Steps whose health belongs to each Resource
	resourceSteps map[step.ResourceID]api.Steps
)

func newNodeHealth() *nodeHealth {
	return &nodeHealth{
		states: map[step.ResourceID]api.HealthState{},
		runs:   map[step.ResourceID]step.Runs{},
	}
}

func (n *nodeHealth) state(id step.ResourceID) api.HealthState {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if h, ok := n.states[id]; ok {
		return h
	}
	return api.HealthState{Status: api.HealthUnknown}
}

func (n *nodeHealth) recentRuns(id step.ResourceID) step.Runs {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.runs[id]
}

func (n *nodeHealth) report(id step.ResourceID, h api.HealthState) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.states[id] = h
}

func (n *nodeHealth) countRun(id step.ResourceID, failed bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.runs[id] = n.runs[id].Add(failed)
}

func (n *nodeHealth) forget(id step.ResourceID) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.states, id)
	delete(n.runs, id)
}

// refresh records the latest checks and drops Resources no longer in use
func (n *nodeHealth) refresh(checked map[step.ResourceID]api.HealthState, used resourceSteps) {
	n.mu.Lock()
	defer n.mu.Unlock()
	maps.Copy(n.states, checked)
	maps.DeleteFunc(n.states, func(id step.ResourceID, _ api.HealthState) bool {
		return len(used[id]) == 0
	})
	maps.DeleteFunc(n.runs, func(id step.ResourceID, _ step.Runs) bool {
		return len(used[id]) == 0
	})
}
