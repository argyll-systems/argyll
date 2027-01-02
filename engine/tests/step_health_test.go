package tests

import (
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argyll-systems/timebox"
	"github.com/argyll-systems/timebox/memory"
	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

// pausedHealth holds the next health publication until it is released
type pausedHealth struct {
	timebox.Backend
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

const (
	healthScript = "if x == 1 then return {} end return {y = 0 / 0}"

	oldEndpoint step.ResourceID = "http://old/health"
	newEndpoint step.ResourceID = "http://new/health"
)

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
		return r.environment.Engine.RefreshStepHealth(nil)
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
	same.Script.Source += " "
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

			assert.NoError(t, eng.UpdateStep(healthStep()))
			peer.runScript(api.FlowFailed, 1)
			assert.Equal(t, api.HealthHealthy, r.health("s"))
		})
	}
}

// TestReplacedHealth counts a saved plan's runs only while its Script matches the catalog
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
	current.Script.Source += " "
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
	for i := range minScriptRuns {
		assert.NoError(t, eng.StartPlan(api.FlowID("restored"+strconv.Itoa(i)), pl))
	}
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))
}

// TestSuppliedPlanHealth checks saved endpoints in both parent and child plans on two nodes
func TestSuppliedPlanHealth(t *testing.T) {
	a := service("a")
	b := service("b")
	s := service("s")
	a.HTTP.Health = string(oldEndpoint)
	b.HTTP.Health = string(oldEndpoint)
	s.HTTP.Health = string(newEndpoint)
	r := prepare(t, a, b, s, nested("p", "s"))
	e := r.environment.Engine
	pl, err := e.CreatePlan(api.ExecutionPlanRequest{Goals: goals("a", "b", "p")})
	if !assert.NoError(t, err) {
		return
	}
	next := service("a")
	next.HTTP.Health = s.HTTP.Health
	assert.NoError(t, e.UpdateStep(next))
	checked := map[step.ResourceID]api.HealthState{
		oldEndpoint: {Status: api.HealthUnhealthy, Error: "offline"},
		newEndpoint: {Status: api.HealthHealthy},
	}
	assert.NoError(t, e.RefreshStepHealth(checked))
	_, before, err := e.GetClusterStateSeq()
	assert.NoError(t, err)
	assert.NoError(t, e.RefreshStepHealth(checked))
	_, after, err := e.GetClusterStateSeq()
	assert.NoError(t, err)
	assert.Equal(t, before, after)
	assert.Equal(t, api.HealthHealthy, r.health("a"))
	assert.Equal(t, api.HealthUnhealthy, r.health("b"))
	assert.NoError(t, e.StartPlan(r.flowID, pl))
	r.check("a", api.WorkPending)
	r.check("b", api.WorkPending)
	r.child("p").check("s", api.WorkActive)

	peer := r.peer()
	peer.flowID = "other"
	other := peer.environment.Engine
	assert.NoError(t, other.RefreshStepHealth(map[step.ResourceID]api.HealthState{
		oldEndpoint: {Status: api.HealthHealthy},
		newEndpoint: {Status: api.HealthUnhealthy, Error: "offline"},
	}))
	assert.NoError(t, other.StartPlan(peer.flowID, pl))
	peer.check("a", api.WorkActive)
	peer.check("b", api.WorkActive)
	peer.child("p").check("s", api.WorkPending)

	assert.NoError(t, e.UnregisterStep("b"))
	assert.NoError(t, e.RefreshStepHealth(map[step.ResourceID]api.HealthState{
		newEndpoint: {Status: api.HealthUnhealthy, Error: "offline"},
	}))
	r.flowID = "unmonitored"
	assert.NoError(t, e.StartPlan(r.flowID, pl))
	r.check("a", api.WorkActive)
	r.check("b", api.WorkActive)
	r.child("p").check("s", api.WorkPending)
}

// TestEditedHealth tests that editing a Step's description leaves every node's health alone
func TestEditedHealth(t *testing.T) {
	r := prepare(t, healthStep())
	peer := r.peer()
	peer.flowID = "peer"
	eng := r.environment.Engine
	nodes := []*engine.Engine{eng, peer.environment.Engine}
	assert.NoError(t, nodes[1].RefreshStepHealth(nil))
	peer.runScript(api.FlowCompleted, 1)
	r.runScript(api.FlowFailed, minScriptRuns)

	for i, node := range nodes {
		next := healthStep()
		next.Description = "edit " + strconv.Itoa(i)
		assert.NoError(t, node.UpdateStep(next))
		cluster, err := eng.GetClusterState()
		assert.NoError(t, err)
		local := cluster.Nodes[eng.LocalNodeID()].Health["s"]
		assert.Equal(t, api.HealthUnhealthy, local.Status)
		assert.Equal(t, api.HealthHealthy, cluster.Nodes["peer"].Health["s"].Status)
	}
}

// TestReregisteredHealth tests that a removed Step leaves no run counts behind
func TestReregisteredHealth(t *testing.T) {
	r := prepare(t, healthStep())
	eng := r.environment.Engine
	r.runScript(api.FlowFailed, minScriptRuns)
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))

	assert.NoError(t, eng.UnregisterStep("s"))
	assert.NoError(t, eng.RegisterStep(healthStep()))
	assert.Equal(t, api.HealthHealthy, r.health("s"))
	r.runScript(api.FlowFailed, minScriptRuns-1)
	assert.Equal(t, api.HealthHealthy, r.health("s"))
}

// TestSharedHealth tests that changing or removing one Step keeps the check other Steps share
func TestSharedHealth(t *testing.T) {
	a := service("a")
	b := service("b")
	c := service("c")
	for _, st := range []*api.Step{a, b, c} {
		st.HTTP.Health = string(newEndpoint)
	}
	r := prepare(t, a, b, c)
	e := r.environment.Engine
	assert.NoError(t, e.RefreshStepHealth(map[step.ResourceID]api.HealthState{
		newEndpoint: {Status: api.HealthUnhealthy, Error: "offline"},
	}))

	next := service("a")
	next.HTTP.Health = string(oldEndpoint)
	assert.NoError(t, e.UpdateStep(next))
	assert.NoError(t, e.UnregisterStep("b"))
	assert.Equal(t, api.HealthUnknown, r.health("a"))
	assert.Equal(t, api.HealthUnhealthy, r.health("c"))
	r.begin(goals("a", "c"), nil)
	r.check("a", api.WorkActive)
	r.check("c", api.WorkPending)
}

// TestSharedRuns tests that removing one Step keeps the runs counted for a Script others share
func TestSharedRuns(t *testing.T) {
	other := healthStep()
	other.ID = "other"
	r := prepare(t, healthStep(), other)
	r.runScript(api.FlowFailed, minScriptRuns-1)
	assert.NoError(t, r.environment.Engine.UnregisterStep("other"))
	r.runScript(api.FlowFailed, 1)
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))
}

// TestReportedHealth tests that whichever of a report and a check came last decides dispatch, for
// every Step sharing the Resource
func TestReportedHealth(t *testing.T) {
	a := service("a")
	b := service("b")
	a.HTTP.Health = string(newEndpoint)
	b.HTTP.Health = string(newEndpoint)
	r := prepare(t, a, b)
	e := r.environment.Engine
	checked := map[step.ResourceID]api.HealthState{newEndpoint: {Status: api.HealthHealthy}}
	assert.NoError(t, e.RefreshStepHealth(checked))

	assert.NoError(t, e.UpdateStepHealth("a", api.HealthUnhealthy, "offline"))
	assert.Equal(t, api.HealthUnhealthy, r.health("a"))
	assert.Equal(t, api.HealthUnhealthy, r.health("b"))
	r.flowID = "reported"
	r.begin(goals("a", "b"), nil)
	r.check("a", api.WorkPending)
	r.check("b", api.WorkPending)

	assert.NoError(t, e.RefreshStepHealth(checked))
	assert.Equal(t, api.HealthHealthy, r.health("a"))
	assert.Equal(t, api.HealthHealthy, r.health("b"))
	r.flowID = "checked"
	r.begin(goals("a", "b"), nil)
	r.check("a", api.WorkActive)
	r.check("b", api.WorkActive)
}

// TestHealthAfterRestart tests that a node resumes from the health it last published
func TestHealthAfterRestart(t *testing.T) {
	st := service("s")
	st.HTTP.Health = string(newEndpoint)
	r := prepare(t, st)
	assert.NoError(t, r.environment.Engine.RefreshStepHealth(map[step.ResourceID]api.HealthState{
		newEndpoint: {Status: api.HealthUnhealthy, Error: "offline"},
	}))

	r.restart()
	e := r.environment.Engine
	assert.NoError(t, e.Start())
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))
	r.begin(goals("s"), nil)
	r.check("s", api.WorkPending)

	assert.NoError(t, e.RefreshStepHealth(map[step.ResourceID]api.HealthState{
		newEndpoint: {Status: api.HealthHealthy},
	}))
	r.flowID = "recovered"
	r.begin(goals("s"), nil)
	r.check("s", api.WorkActive)
}

// TestSuppliedScriptHealth checks that a supplied plan's Script runs count
func TestSuppliedScriptHealth(t *testing.T) {
	r := prepare(t, healthStep())
	e := r.environment.Engine
	pl, err := e.CreatePlan(api.ExecutionPlanRequest{
		Goals: goals("s"),
		Init:  api.InitArgs{"x": {2}},
	})
	if !assert.NoError(t, err) {
		return
	}
	for i := range minScriptRuns {
		assert.NoError(t, e.StartPlan(api.FlowID("failed"+strconv.Itoa(i)), pl))
	}
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))
}

// TestScriptHealthAfterRestart checks that startup publishes the new node's empty counts
func TestScriptHealthAfterRestart(t *testing.T) {
	r := prepare(t, healthStep())
	r.runScript(api.FlowFailed, minScriptRuns)
	assert.Equal(t, api.HealthUnhealthy, r.health("s"))

	r.restart()
	assert.NoError(t, r.environment.Engine.Start())
	assert.Equal(t, api.HealthHealthy, r.health("s"))
}

// TestReplacedServiceHealth checks that a delayed report cannot hold a different Service
func TestReplacedServiceHealth(t *testing.T) {
	release := make(chan struct{})
	finished := make(chan error, 1)
	invoke := func(rt step.Runtime, _ *api.Step, _ api.Args, tkn api.Token) error {
		if rt.FlowID() != "original" {
			return nil
		}
		<-release
		err := rt.UpdateHealth(api.HealthUnhealthy, assert.AnError)
		if err == nil {
			err = rt.CompleteWork(tkn, nil)
		}
		finished <- err
		return err
	}
	helpers.WithEngineDeps(t, engine.Dependencies{
		Steps: step.NewRegistry(step.Handlers{api.StepTypeService: {Invoke: invoke}}),
	}, func(e *engine.Engine) {
		original := service("s")
		assert.NoError(t, e.RegisterStep(original))
		req := api.CreateFlowRequest{
			ID:    "original",
			Goals: goals("s"),
		}
		assert.NoError(t, e.StartFlow(req))

		replacement := service("s")
		replacement.HTTP.Invoke.Endpoint = "http://example.com/new"
		assert.NoError(t, e.UpdateStep(replacement))
		close(release)
		select {
		case err := <-finished:
			assert.NoError(t, err)
		case <-time.After(wait.DefaultTimeout):
			assert.Fail(t, "original handler did not finish")
			return
		}

		req.ID = "replacement"
		assert.NoError(t, e.StartFlow(req))
		fl, err := e.GetFlowState(req.ID)
		assert.NoError(t, err)
		assert.Len(t, fl.Executions["s"].WorkItems, 1)
		for _, item := range fl.Executions["s"].WorkItems {
			assert.Equal(t, api.WorkActive, item.Status)
		}
	})
}

// TestEmbeddedNestedFlowHealth checks that only child reports determine both parent statuses
func TestEmbeddedNestedFlowHealth(t *testing.T) {
	r := prepare(t, service("s"), nested("p", "s"), nested("q", "p"))
	e := r.environment.Engine
	assert.NoError(t, e.UpdateStepHealth("s", api.HealthUnhealthy, "offline"))
	assert.NoError(t, e.RefreshStepHealth(nil))
	cluster, err := e.GetClusterState()
	assert.NoError(t, err)
	for _, sid := range []api.StepID{"p", "q"} {
		assert.Equal(t, api.HealthUnhealthy, cluster.Nodes[e.LocalNodeID()].Health[sid].Status)
		err = e.UpdateStepHealth(sid, api.HealthHealthy, "")
		assert.ErrorIs(t, err, api.ErrInvalidStepType)
	}
	assert.Equal(t, api.HealthUnhealthy, r.health("p"))
	assert.Equal(t, api.HealthUnhealthy, r.health("q"))

	assert.NoError(t, e.UpdateStepHealth("s", api.HealthHealthy, ""))
	assert.Equal(t, api.HealthHealthy, r.health("p"))
	assert.Equal(t, api.HealthHealthy, r.health("q"))
	assert.NoError(t, e.RefreshStepHealth(nil))
	cluster, err = e.GetClusterState()
	assert.NoError(t, err)
	assert.Equal(t, api.HealthHealthy, cluster.Nodes[e.LocalNodeID()].Health["q"].Status)
}

// TestFlowHealthAfterRestart checks that a saved Flow preview cannot mask a child's recovery
func TestFlowHealthAfterRestart(t *testing.T) {
	r := prepare(t, service("s"), nested("p", "s"))
	r.begin(goals("s"), nil)
	r.complete("s", nil)
	e := r.environment.Engine
	assert.NoError(t, e.UpdateStepHealth("s", api.HealthUnhealthy, "offline"))
	assert.NoError(t, e.RefreshStepHealth(nil))
	r.restart()
	e = r.environment.Engine
	assert.Equal(t, api.HealthUnhealthy, r.health("p"))
	assert.NoError(t, e.UpdateStepHealth("s", api.HealthHealthy, ""))
	assert.Equal(t, api.HealthHealthy, r.health("p"))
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
