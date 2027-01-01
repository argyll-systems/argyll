package engine

import (
	"errors"
	"fmt"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// scriptRuns counts the recent runs of one catalog revision on this node, where failed keeps the
// fractions that halving leaves
type scriptRuns struct {
	revision int64
	total    int
	failed   float64
}

const (
	scriptHealthRuns  = 20
	scriptFailureRate = 0.2
)

var (
	ErrScriptFailing = errors.New("script failing")
)

// recordScriptRun counts a run of the registered definition once, however often its transaction
// retries, and records any health the run changes
func (e *Engine) recordScriptRun(st *api.Step, failed bool) error {
	counted := false
	return e.settleHealth(func(tx *catalogTx) (bool, error) {
		cat := tx.ag.Value()
		if !cat.Steps[st.ID].Equal(st) {
			return false, nil
		}
		rev := cat.Revisions[st.ID]
		if !counted {
			tx.countScriptRun(st.ID, rev, failed)
			counted = true
		}
		return tx.setStepHealth(tx.LocalNodeID(), st.ID, tx.scriptHealth(st.ID, rev))
	})
}

// countScriptRun halves the counts at the limit, so recent runs outweigh older ones
func (e *Engine) countScriptRun(sid api.StepID, rev int64, failed bool) {
	e.scriptMu.Lock()
	defer e.scriptMu.Unlock()

	runs := e.scriptRuns[sid]
	if runs.revision > rev {
		return
	}
	if runs.revision < rev {
		runs = scriptRuns{revision: rev}
	}
	runs.total++
	if failed {
		runs.failed++
	}
	if runs.total == scriptHealthRuns {
		runs.total /= 2
		runs.failed /= 2
	}
	e.scriptRuns[sid] = runs
}

func (e *Engine) scriptHealth(sid api.StepID, rev int64) api.HealthState {
	e.scriptMu.Lock()
	defer e.scriptMu.Unlock()

	runs := e.scriptRuns[sid]
	if runs.revision != rev || runs.total < scriptHealthRuns/2 ||
		runs.failed <= scriptFailureRate*float64(runs.total) {
		return api.HealthState{Status: api.HealthHealthy}
	}
	return api.HealthState{
		Status: api.HealthUnhealthy,
		Error: fmt.Sprintf(
			"%s: over %.0f%% of recent runs", ErrScriptFailing, 100*scriptFailureRate,
		),
	}
}
