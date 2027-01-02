package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/cmd/argyll/internal/server"
	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

const (
	agentStepID       api.StepID = "agent-step"
	secondAgentStepID api.StepID = "agent-step-second"
)

func TestStartStop(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		checker := server.NewHealthChecker(env.Engine)
		assert.NotNil(t, checker)

		checker.Start()
		checker.Stop()
	})
}

func TestStopDuringProbe(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	svc := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(canceled)
	}))
	defer svc.Close()

	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := helpers.NewSimpleStep("slow-health")
		st.HTTP.Health = svc.URL
		assert.NoError(t, env.Engine.RegisterStep(st))

		checker := server.NewHealthChecker(env.Engine)
		defer checker.Stop()
		await := func(ch <-chan struct{}) {
			select {
			case <-ch:
			case <-time.After(time.Second):
				t.Error("nothing received")
			}
		}
		checker.Start()
		await(started)
		checker.Stop()
		await(canceled)

		assert.Never(t, func() bool {
			h, err := env.Engine.GetStepHealth(st.ID)
			return err != nil || h.Status == api.HealthUnhealthy
		}, 100*time.Millisecond, 5*time.Millisecond)
	})
}

func TestRegisterStepUnknown(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := helpers.NewSimpleStep("health-test-step")

		err := env.Engine.RegisterStep(st)
		assert.NoError(t, err)

		cluster, err := env.Engine.GetClusterState()
		assert.NoError(t, err)
		for _, node := range cluster.Nodes {
			if h, ok := node.Health[st.ID]; ok {
				assert.NotNil(t, h)
				assert.Equal(t, api.HealthUnknown, h.Status)
				return
			}
		}
		assert.Fail(t, "health-test-step not found in any node")
	})
}

func TestServiceHealth(t *testing.T) {
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer svc.Close()

	for _, tc := range []struct {
		name     string
		services builtins.Services
		want     api.HealthStatus
	}{
		{
			name:     "configured origin",
			services: builtins.Services{svc.URL: svc.Client().Transport},
			want:     api.HealthHealthy,
		},
		{
			name: "unconfigured origin",
			want: api.HealthUnhealthy,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := serviceDeps(t, tc.services)
			helpers.WithTestEnvDeps(t, deps, func(env *helpers.TestEngineEnv) {
				st := helpers.NewSimpleStep("protected")
				st.HTTP = &api.HTTPConfig{
					Invoke: api.HTTPAction{Endpoint: svc.URL},
					Health: svc.URL + "/health",
				}
				assert.NoError(t, env.Engine.RegisterStep(st))
				checker := server.NewHealthChecker(env.Engine)
				defer checker.Stop()
				env.WaitFor(wait.StepHealthChanged(st.ID, tc.want), checker.Start)
			})
		})
	}
}

func TestHealthReason(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		want   string
	}{
		{name: "known", status: "503 private", want: "HTTP 503 Service Unavailable"},
		{name: "unknown", status: "599 private", want: "HTTP 599"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := httptest.NewTLSServer(http.HandlerFunc(
				func(w http.ResponseWriter, _ *http.Request) {
					conn, _, err := http.NewResponseController(w).Hijack()
					if !assert.NoError(t, err) {
						return
					}
					_, err = fmt.Fprintf(conn, "HTTP/1.1 %s\r\n\r\n", tc.status)
					assert.NoError(t, err)
					assert.NoError(t, conn.Close())
				},
			))
			defer svc.Close()
			deps := serviceDeps(t, builtins.Services{svc.URL: svc.Client().Transport})
			helpers.WithTestEnvDeps(t, deps, func(env *helpers.TestEngineEnv) {
				st := helpers.NewSimpleStep("protected")
				st.HTTP = &api.HTTPConfig{
					Invoke: api.HTTPAction{Endpoint: svc.URL},
					Health: svc.URL + "/health",
				}
				assert.NoError(t, env.Engine.RegisterStep(st))
				checker := server.NewHealthChecker(env.Engine)
				defer checker.Stop()
				env.WaitFor(wait.StepHealthChanged(st.ID, api.HealthUnhealthy), checker.Start)

				cluster, err := env.Engine.GetClusterState()
				assert.NoError(t, err)
				assert.Len(t, cluster.Nodes, 1)
				for _, node := range cluster.Nodes {
					assert.Equal(t, tc.want, node.Health[st.ID].Error)
				}
			})
		})
	}
}

func TestHealthErrorText(t *testing.T) {
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", "https://bad url/?signature=private")
			w.WriteHeader(http.StatusFound)
			return
		}
		conn, _, err := http.NewResponseController(w).Hijack()
		if assert.NoError(t, err) {
			assert.NoError(t, conn.Close())
		}
	}))
	defer svc.Close()
	for _, tc := range []struct {
		name string
		url  string
		want string
	}{
		{
			name: "invalid",
			url:  "https://bad url/?signature=private",
			want: builtins.ErrInvalidEndpoint.Error(),
		},
		{
			name: "closed",
			url:  svc.URL + "/health?signature=private",
			want: "EOF",
		},
		{
			name: "redirect",
			url:  svc.URL + "/redirect",
			want: builtins.ErrServiceRedirect.Error(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				st := helpers.NewSimpleStep("unhealthy")
				st.HTTP.Health = tc.url
				assert.NoError(t, env.Engine.RegisterStep(st))
				checker := server.NewHealthChecker(env.Engine)
				defer checker.Stop()
				env.WaitFor(wait.StepHealthChanged(st.ID, api.HealthUnhealthy), checker.Start)

				h, err := env.Engine.GetStepHealth(st.ID)
				assert.NoError(t, err)
				want := fmt.Sprintf("node %s: %s", env.Engine.LocalNodeID(), tc.want)
				assert.Equal(t, want, h.Error)
			})
		})
	}
}

func TestHealthCheckHealthy(t *testing.T) {
	healthServer := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}),
	)
	defer healthServer.Close()

	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := &api.Step{
			ID:   "healthy-step",
			Name: "Healthy Step",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: healthServer.URL + "/execute",
				},
				Health: healthServer.URL + "/health",
			},
		}
		assert.NoError(t, env.Engine.RegisterStep(st))

		checker := server.NewHealthChecker(env.Engine)
		defer checker.Stop()

		env.WaitFor(wait.StepHealthChanged(st.ID, api.HealthHealthy), func() {
			checker.Start()
		})

		cluster, err := env.Engine.GetClusterState()
		assert.NoError(t, err)
		for _, node := range cluster.Nodes {
			if h, ok := node.Health[st.ID]; ok {
				assert.Equal(t, api.HealthHealthy, h.Status)
				return
			}
		}
		assert.Fail(t, "healthy-step not found in any node")
	})
}

func TestHealthCheckNetworkFail(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := &api.Step{
			ID:   "network-failure-step",
			Name: "Network Failure Step",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: "http://localhost:1/execute",
				},
				Health: "http://localhost:1/health",
			},
		}
		assert.NoError(t, env.Engine.RegisterStep(st))

		checker := server.NewHealthChecker(env.Engine)
		defer checker.Stop()

		env.WaitFor(wait.StepHealthChanged(st.ID, api.HealthUnhealthy), func() {
			checker.Start()
		})

		cluster, err := env.Engine.GetClusterState()
		assert.NoError(t, err)
		for _, node := range cluster.Nodes {
			if h, ok := node.Health[st.ID]; ok {
				assert.Equal(t, api.HealthUnhealthy, h.Status)
				assert.NotEmpty(t, h.Error)
				return
			}
		}
		assert.Fail(t, "network-failure-step not found in any node")
	})
}

func TestHealthCheckScript(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := &api.Step{
			ID:   "script-step",
			Name: "Script Step",
			Type: api.StepTypeScript,
			Attributes: api.AttributeSpecs{
				"result": {Role: api.RoleOutput},
			},
			Script: &api.ScriptConfig{
				Language: api.ScriptLangLua,
				Source:   "return {result = 42}",
			},
		}
		assert.NoError(t, env.Engine.RegisterStep(st))
		assert.NoError(t, env.Engine.UpdateStepHealth(st.ID, api.HealthUnknown, ""))

		checker := server.NewHealthChecker(env.Engine)
		defer checker.Stop()

		env.WaitFor(wait.StepHealthChanged(st.ID, api.HealthHealthy), func() {
			checker.Start()
		})

		cluster, err := env.Engine.GetClusterState()
		assert.NoError(t, err)
		for _, node := range cluster.Nodes {
			if h, ok := node.Health[st.ID]; ok {
				assert.Equal(t, api.HealthHealthy, h.Status)
				assert.Empty(t, h.Error)
				return
			}
		}
		assert.Fail(t, "script-step not found in any node")
	})
}

func TestHealthCheckFlowHealthy(t *testing.T) {
	healthServer := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}),
	)
	defer healthServer.Close()

	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		goal := &api.Step{
			ID:   "goal-step",
			Name: "Goal Step",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: healthServer.URL + "/execute",
				},
				Health: healthServer.URL + "/health",
			},
		}
		st := &api.Step{
			ID:   "flow-step",
			Name: "Flow Step",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{goal.ID}},
			},
			Attributes: api.AttributeSpecs{
				"result": {Role: api.RoleOutput},
			},
		}
		assert.NoError(t, env.Engine.RegisterStep(goal))
		assert.NoError(t, env.Engine.RegisterStep(st))

		checker := server.NewHealthChecker(env.Engine)
		defer checker.Stop()

		env.WaitFor(wait.StepHealthChanged(st.ID, api.HealthHealthy), func() {
			checker.Start()
		})

		cluster, err := env.Engine.GetClusterState()
		assert.NoError(t, err)
		for _, node := range cluster.Nodes {
			if h, ok := node.Health[st.ID]; ok {
				assert.Equal(t, api.HealthHealthy, h.Status)
				return
			}
		}
		assert.Fail(t, "flow-step not found in any node")
	})
}

func TestHealthCheckFlowUnhealthy(t *testing.T) {
	healthServer := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}),
	)
	defer healthServer.Close()

	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		goal := &api.Step{
			ID:   "bad-goal-step",
			Name: "Bad Goal Step",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: healthServer.URL + "/execute",
				},
				Health: healthServer.URL + "/health",
			},
		}
		st := &api.Step{
			ID:   "bad-flow-step",
			Name: "Bad Flow Step",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{goal.ID}},
			},
			Attributes: api.AttributeSpecs{
				"result": {Role: api.RoleOutput},
			},
		}
		assert.NoError(t, env.Engine.RegisterStep(goal))
		assert.NoError(t, env.Engine.RegisterStep(st))

		checker := server.NewHealthChecker(env.Engine)
		defer checker.Stop()

		env.WaitFor(wait.StepHealthChanged(st.ID, api.HealthUnhealthy), func() {
			checker.Start()
		})

		cluster, err := env.Engine.GetClusterState()
		assert.NoError(t, err)
		for _, node := range cluster.Nodes {
			if h, ok := node.Health[st.ID]; ok {
				assert.Equal(t, api.HealthUnhealthy, h.Status)
				assert.Contains(t, h.Error, goal.ID)
				return
			}
		}
		assert.Fail(t, "bad-flow-step not found in any node")
	})
}

func TestHealthCheckUnhealthy(t *testing.T) {
	healthServer := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}),
	)
	defer healthServer.Close()

	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := &api.Step{
			ID:   "unhealthy-step",
			Name: "Unhealthy Step",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{
					Endpoint: healthServer.URL + "/execute",
				},
				Health: healthServer.URL + "/health",
			},
		}
		assert.NoError(t, env.Engine.RegisterStep(st))

		checker := server.NewHealthChecker(env.Engine)
		defer checker.Stop()

		env.WaitFor(wait.StepHealthChanged(st.ID, api.HealthUnhealthy), func() {
			checker.Start()
		})

		cluster, err := env.Engine.GetClusterState()
		assert.NoError(t, err)
		for _, node := range cluster.Nodes {
			if h, ok := node.Health[st.ID]; ok {
				assert.Equal(t, api.HealthUnhealthy, h.Status)
				return
			}
		}
		assert.Fail(t, "unhealthy-step not found in any node")
	})
}

func TestCheckMultipleHTTPSteps(t *testing.T) {
	var calls atomic.Int32
	healthServer := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusOK)
		}),
	)
	defer healthServer.Close()

	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		for _, sfx := range []string{"a", "b", "c", "d", "e"} {
			st := &api.Step{
				ID:   api.StepID("multi-health-" + sfx),
				Name: "Multi Health Step",
				Type: api.StepTypeService,
				HTTP: &api.HTTPConfig{
					Invoke: api.HTTPAction{
						Endpoint: healthServer.URL + "/execute",
					},
					Health: healthServer.URL + "/health",
				},
			}
			assert.NoError(t, env.Engine.RegisterStep(st))
		}

		peer, err := engine.New(peerOnlyConfig(env.Config), env.Dependencies(), env.OpenBackend)
		if !assert.NoError(t, err) {
			return
		}
		defer func() { _ = peer.Stop() }()
		for i, node := range []*engine.Engine{env.Engine, peer} {
			checker := server.NewHealthChecker(node)
			defer checker.Stop()
			env.WaitForCount(5, wait.And(
				wait.Type(api.EventTypeStepHealthChanged),
				wait.PredicateFilter(func(ev api.StepHealthChangedEvent) bool {
					return ev.NodeID == node.LocalNodeID() && ev.Status == api.HealthHealthy
				}),
			), checker.Start)
			assert.EqualValues(t, i+1, calls.Load())
		}
	})
}

func TestConcurrentChecks(t *testing.T) {
	arrived := make(chan struct{})
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case arrived <- struct{}{}:
		case <-arrived:
		case <-time.After(time.Second):
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer svc.Close()

	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		for _, sid := range []api.StepID{"a", "b"} {
			st := helpers.NewSimpleStep(sid)
			st.HTTP.Health = svc.URL + "/" + string(sid)
			assert.NoError(t, env.Engine.RegisterStep(st))
		}
		assert.NoError(t, env.Engine.CheckStepHealth(t.Context()))
		for _, sid := range []api.StepID{"a", "b"} {
			h, err := env.Engine.GetStepHealth(sid)
			assert.NoError(t, err)
			assert.Equal(t, api.HealthHealthy, h.Status)
		}
	})
}

func TestAgentHealth(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   api.HealthStatus
		reason string
	}{
		{
			name:   "healthy",
			status: http.StatusOK,
			want:   api.HealthHealthy,
		},
		{
			name:   "error status",
			status: http.StatusInternalServerError,
			want:   api.HealthUnhealthy,
			reason: "HTTP 500",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			worker := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					assert.Equal(t, builtins.AgentHealthPath, r.URL.Path)
					w.WriteHeader(tc.status)
				}),
			)
			defer worker.Close()

			h := checkAgentHealth(t, builtins.AgentWorkers{"anthropic": worker.URL}, tc.want)
			assert.Equal(t, tc.want, h.Status)
			assert.Contains(t, h.Error, tc.reason)
			assert.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestAgentHealthNoWorker(t *testing.T) {
	h := checkAgentHealth(t, builtins.AgentWorkers{}, api.HealthUnhealthy)
	assert.Equal(t, api.HealthUnhealthy, h.Status)
	assert.Contains(t, h.Error, builtins.ErrNoAgentWorker.Error())
}

func TestAgentHealthUnreachable(t *testing.T) {
	h := checkAgentHealth(t,
		builtins.AgentWorkers{"anthropic": helpers.AgentWorkerURL}, api.HealthUnhealthy)
	assert.Equal(t, api.HealthUnhealthy, h.Status)
}

func TestAgentHealthTransport(t *testing.T) {
	var calls atomic.Int32
	worker := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer worker.Close()

	deps := serviceDeps(t, builtins.Services{worker.URL: worker.Client().Transport})
	service, err := deps.Steps.Lookup(api.StepTypeService)
	assert.NoError(t, err)
	deps.Steps = step.NewRegistry(step.Handlers{
		api.StepTypeService: service,
		api.StepTypeAgent: builtins.Agent(
			builtins.AgentWorkers{"anthropic": worker.URL},
			builtins.BaseCallbackURL(helpers.CallbackBaseURL), time.Second,
		),
	})
	helpers.WithTestEnvDeps(t, deps, func(env *helpers.TestEngineEnv) {
		shared := helpers.NewSimpleStep("shared")
		shared.HTTP.Health = worker.URL + builtins.AgentHealthPath
		assert.NoError(t, env.Engine.RegisterSteps(agentStep(), shared))
		assert.NoError(t, env.Engine.CheckStepHealth(t.Context()))

		h, err := env.Engine.GetStepHealth(agentStepID)
		assert.NoError(t, err)
		assert.Equal(t, api.HealthUnhealthy, h.Status)
		h, err = env.Engine.GetStepHealth(shared.ID)
		assert.NoError(t, err)
		assert.Equal(t, api.HealthHealthy, h.Status)
		assert.EqualValues(t, 1, calls.Load())
	})
}

func serviceDeps(t *testing.T, services builtins.Services) engine.Dependencies {
	t.Helper()
	client, err := builtins.NewHTTPClientWithServices(time.Second, services)
	assert.NoError(t, err)
	return engine.Dependencies{
		Steps: step.NewRegistry(step.Handlers{
			api.StepTypeService: builtins.HTTP(client, nil),
		}),
	}
}

func agentStep() *api.Step {
	return &api.Step{
		ID:   agentStepID,
		Name: "Agent Step",
		Type: api.StepTypeAgent,
		Agent: &api.AgentConfig{
			Provider:  "anthropic",
			Model:     "claude-sonnet-5-5",
			Prologue:  "# Score",
			MCP:       []api.MCPServer{{Server: "crm"}},
			MaxTurns:  1,
			MaxTokens: 1,
		},
	}
}

func checkAgentHealth(
	t *testing.T, workers builtins.AgentWorkers, want api.HealthStatus,
) api.HealthState {
	t.Helper()
	var res api.HealthState
	agent := builtins.Agent(workers, builtins.BaseCallbackURL(helpers.CallbackBaseURL), time.Second)
	// The catalog may have been populated on a node with a different set of workers
	if len(workers) == 0 {
		agent.Validate = nil
	}
	helpers.WithTestEnvDeps(t, engine.Dependencies{
		Steps: step.NewRegistry(step.Handlers{api.StepTypeAgent: agent}),
	}, func(env *helpers.TestEngineEnv) {
		st := agentStep()
		second := st.Copy()
		second.ID = secondAgentStepID

		checker := server.NewHealthChecker(env.Engine)
		defer checker.Stop()
		env.WaitForCount(2, wait.And(
			wait.Type(api.EventTypeStepHealthChanged),
			wait.PredicateFilter(func(ev api.StepHealthChangedEvent) bool {
				return ev.Status == want && (ev.StepID == st.ID || ev.StepID == second.ID)
			}),
		), func() {
			assert.NoError(t, env.Engine.RegisterSteps(st, second))
			checker.Start()
		})

		h, err := env.Engine.GetStepHealth(st.ID)
		assert.NoError(t, err)
		res = h
		if want == api.HealthUnhealthy {
			assert.NoError(t, env.Engine.StartFlow(api.CreateFlowRequest{
				ID:    "held",
				Goals: api.Goals{Steps: []api.StepID{st.ID}},
			}))
			fl, err := env.Engine.GetFlowState("held")
			if !assert.NoError(t, err) || !assert.Contains(t, fl.Executions, st.ID) {
				return
			}
			items := fl.Executions[st.ID].WorkItems
			assert.Len(t, items, 1)
			for _, item := range items {
				assert.Equal(t, api.WorkPending, item.Status)
			}
		}
	})
	return res
}
