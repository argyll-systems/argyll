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

	// stepResources names the Resource each Step's health belongs to
	stepResources map[api.StepID]step.ResourceID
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

// refresh records the latest checks and keeps only the Resources in use
func (n *nodeHealth) refresh(checked map[step.ResourceID]api.HealthState, used stepResources) {
	n.mu.Lock()
	defer n.mu.Unlock()
	maps.Copy(n.states, checked)
	n.states = copyUsed(n.states, used)
	n.runs = copyUsed(n.runs, used)
}

func copyUsed[T any](from map[step.ResourceID]T, used stepResources) map[step.ResourceID]T {
	res := map[step.ResourceID]T{}
	for _, id := range used {
		if v, ok := from[id]; ok {
			res[id] = v
		}
	}
	return res
}
