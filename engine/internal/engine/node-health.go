package engine

import (
	"maps"
	"sync"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

// nodeHealth holds what this node last learned about each Resource
type nodeHealth struct {
	states map[step.ResourceID]api.HealthState
	runs   map[step.ResourceID]step.Runs
	mu     sync.RWMutex
}

func newNodeHealth() *nodeHealth {
	return &nodeHealth{
		states: map[step.ResourceID]api.HealthState{},
		runs:   map[step.ResourceID]step.Runs{},
	}
}

func (n *nodeHealth) empty() bool {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return len(n.states) == 0 && len(n.runs) == 0
}

func (n *nodeHealth) state(id step.ResourceID) (api.HealthState, bool) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	h, ok := n.states[id]
	return h, ok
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

// refresh records the latest checks and keeps only the Resources in use, unless used is out of date
func (n *nodeHealth) refresh(
	checked map[step.ResourceID]api.HealthState, used util.Set[step.ResourceID],
	current func() (bool, error),
) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if ok, err := current(); err != nil || !ok {
		return false, err
	}
	maps.Copy(n.states, checked)
	maps.DeleteFunc(n.states, func(id step.ResourceID, _ api.HealthState) bool {
		return !used.Contains(id)
	})
	maps.DeleteFunc(n.runs, func(id step.ResourceID, _ step.Runs) bool {
		return !used.Contains(id)
	})
	return true, nil
}
