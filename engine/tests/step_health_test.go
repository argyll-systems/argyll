package tests

import (
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/argyll-systems/timebox"
	"github.com/argyll-systems/timebox/memory"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

// pausedHealth holds the next health publication until it is released
type pausedHealth struct {
	timebox.Backend
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

const healthScript = "if x == 1 then return {} end return {y = 0 / 0}"

// TestPausedHealth tests that a publication overtaken by a new definition or a later run leaves the
// current health alone
func TestPausedHealth(t *testing.T) {
	runs := func(r *run) error {
		return r.environment.Engine.StartFlow(api.CreateFlowRequest{
			ID:    "paused",
			Goals: goals("s"),
			Init:  api.InitArgs{"x": {2}},
		})
	}
	refreshes := func(r *run) error {
		return r.environment.Engine.RefreshStepHealth(nil, nil)
	}
	replaces := func(r *run) {
		replacement := requires(service("s"), "x")
		assert.NoError(r.test, r.environment.Engine.UpdateStep(replacement))
	}
	succeeds := func(r *run) { r.runScript(api.FlowCompleted, 1) }

	for _, tt := range []struct {
		name    string
		publish func(*run) error
		during  func(*run)
		service bool
	}{
		{name: "run then replace", publish: runs, during: replaces, service: true},
		{name: "refresh then replace", publish: refreshes, during: replaces, service: true},
		{name: "run then success", publish: runs, during: succeeds},
	} {
		t.Run(tt.name, func(t *testing.T) {
			backend := &pausedHealth{
				Backend: memory.Open(),
				entered: make(chan struct{}),
				release: make(chan struct{}),
			}
			helpers.WithTestBackend(t, backend, func(env *helpers.TestEngineEnv) {
				r := &run{
					test:        t,
					environment: env,
					flowID:      "run",
				}
				eng := env.Engine
				assert.NoError(t, eng.RegisterStep(healthStep()))
				r.runScript(api.FlowCompleted, 11)
				r.runScript(api.FlowFailed, 2)
				if !tt.service {
					assert.Equal(t, api.HealthHealthy, r.health("s"))
				} else {
					r.runScript(api.FlowFailed, 1)
					assert.Equal(t, api.HealthUnhealthy, r.health("s"))
					assert.NoError(t, eng.UpdateStepHealth("s", api.HealthHealthy, ""))
				}

				backend.armed.Store(true)
				done := make(chan error, 1)
				go func() { done <- tt.publish(r) }()
				<-backend.entered
				tt.during(r)
				close(backend.release)
				assert.NoError(t, <-done)

				if !tt.service {
					assert.Equal(t, api.HealthHealthy, r.health("s"))
					return
				}
				assert.NotEqual(t, api.HealthUnhealthy, r.health("s"))
				r.flowID = "replaced"
				r.begin(goals("s"), api.InitArgs{"x": {1}})
				r.check("s", api.WorkActive)
			})
		})
	}
}

// TestPeerHealth tests that replacing a Step resets the health another node recorded for it
func TestPeerHealth(t *testing.T) {
	replacement := requires(service("s"), "x")
	same := healthStep()
	same.Name = "Renamed"
	for _, next := range []*api.Step{replacement, same} {
		t.Run(string(next.Type), func(t *testing.T) {
			r := prepare(t, healthStep())
			eng := r.environment.Engine
			peer := r.peer()
			peer.flowID = "peer"
			peer.runScript(api.FlowFailed, minScriptRuns)
			assert.Equal(t, api.HealthUnhealthy, r.health("s"))

			assert.NoError(t, eng.UpdateStep(next))
			assert.NotEqual(t, api.HealthUnhealthy, r.health("s"))
			if next.Type == api.StepTypeService {
				peer.flowID = "replaced"
				peer.begin(goals("s"), api.InitArgs{"x": {1}})
				peer.check("s", api.WorkActive)
				return
			}
			peer.runScript(api.FlowFailed, minScriptRuns-1)
			assert.Equal(t, api.HealthHealthy, r.health("s"))
			peer.runScript(api.FlowFailed, 1)
			assert.Equal(t, api.HealthUnhealthy, r.health("s"))
		})
	}
}

// TestReplacedHealth tests that Flows running an earlier definition leave the current one's health
// and statistics alone, even once the earlier definition is registered again
func TestReplacedHealth(t *testing.T) {
	r := prepare(t, healthStep())
	eng := r.environment.Engine
	pl, err := eng.CreatePlan(api.ExecutionPlanRequest{
		Goals: goals("s"),
		Init:  api.InitArgs{"x": {2}},
	})
	assert.NoError(t, err)
	r.runScript(api.FlowFailed, minScriptRuns)
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))

	current := healthStep()
	current.Name = "Current"
	assert.NoError(t, eng.UpdateStep(current))
	r.runScript(api.FlowFailed, minScriptRuns-1)
	for i := range minScriptRuns {
		assert.NoError(t, eng.StartPlan(api.FlowID("old"+strconv.Itoa(i)), pl))
	}
	assert.Equal(t, api.HealthHealthy, r.health("s"))
	r.runScript(api.FlowFailed, 1)
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))

	assert.NoError(t, eng.UpdateStep(healthStep()))
	assert.Equal(t, api.HealthHealthy, r.health("s"))
	r.runScript(api.FlowFailed, minScriptRuns-1)
	assert.Equal(t, api.HealthHealthy, r.health("s"))
}

// TestRetriedHealth tests that a run counts once when its transaction conflicts
func TestRetriedHealth(t *testing.T) {
	r := prepare(t, healthStep())
	for i := range minScriptRuns {
		assert.Equal(t, api.HealthHealthy, r.health("s"))
		r.flowID = api.FlowID("conflict" + strconv.Itoa(i))
		r.environment.ConflictOnNextAppend(r.flowID)
		r.begin(goals("s"), api.InitArgs{"x": {2}})
		assert.True(t, r.environment.ConflictFired())
	}
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))
}

// Append holds a request that publishes health while armed
func (p *pausedHealth) Append(reqs ...timebox.AppendRequest) error {
	for _, req := range reqs {
		for _, ev := range req.Events {
			if api.EventType(ev.Type) == api.EventTypeStepHealthChanged &&
				p.armed.CompareAndSwap(true, false) {
				close(p.entered)
				<-p.release
			}
		}
	}
	return p.Backend.Append(reqs...)
}

func (r *run) health(sid api.StepID) api.HealthStatus {
	r.test.Helper()
	h, err := r.environment.Engine.GetStepHealth(sid)
	assert.NoError(r.test, err)
	return h.Status
}

// peer returns a run on another node that shares this one's store
func (r *run) peer() *run {
	r.test.Helper()
	env := r.environment
	cfg := util.MutableCopy(env.Config)
	cfg.NodeID = "peer"
	deps := env.Dependencies()
	eng, unsub, err := env.NewEngineWithConfig(cfg, deps)
	assert.NoError(r.test, err)
	r.test.Cleanup(func() {
		unsub()
		assert.NoError(r.test, eng.Stop())
		deps.EventHub.Close()
	})
	other := *env
	other.Engine = eng
	res := *r
	res.environment = &other
	return &res
}

func healthStep() *api.Step {
	return requires(helpers.NewScriptStep("s", helpers.Lua(healthScript), "y"), "x")
}
