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
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

const (
	agentStepID       api.StepID = "agent-step"
	secondAgentStepID api.StepID = "agent-step-second"
)

func TestStartStop(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		checker := server.NewHealthChecker(env.Engine, nil, nil)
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

		checker := server.NewHealthChecker(env.Engine, nil, nil)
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
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				st := helpers.NewSimpleStep("protected")
				st.HTTP = &api.HTTPConfig{
					Invoke: api.HTTPAction{Endpoint: svc.URL},
					Health: svc.URL + "/health",
				}
				assert.NoError(t, env.Engine.RegisterStep(st))
				checker := server.NewHealthChecker(env.Engine, nil, tc.services)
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
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				st := helpers.NewSimpleStep("protected")
				st.HTTP = &api.HTTPConfig{
					Invoke: api.HTTPAction{Endpoint: svc.URL},
					Health: svc.URL + "/health",
				}
				assert.NoError(t, env.Engine.RegisterStep(st))
				services := builtins.Services{svc.URL: svc.Client().Transport}
				checker := server.NewHealthChecker(env.Engine, nil, services)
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
				checker := server.NewHealthChecker(env.Engine, nil, nil)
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

		checker := server.NewHealthChecker(env.Engine, nil, nil)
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

		checker := server.NewHealthChecker(env.Engine, nil, nil)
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

		checker := server.NewHealthChecker(env.Engine, nil, nil)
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

		checker := server.NewHealthChecker(env.Engine, nil, nil)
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

		checker := server.NewHealthChecker(env.Engine, nil, nil)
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

		checker := server.NewHealthChecker(env.Engine, nil, nil)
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
	healthServer := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}),
	)
	defer healthServer.Close()

	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		for _, sfx := range []string{"a", "b", "c"} {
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

		checker := server.NewHealthChecker(env.Engine, nil, nil)
		checker.Start()
		defer checker.Stop()

		cluster, err := env.Engine.GetClusterState()
		assert.NoError(t, err)
		n := 0
		for _, node := range cluster.Nodes {
			n += len(node.Health)
		}
		assert.GreaterOrEqual(t, n, 3)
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

			h := checkAgentHealth(t, builtins.AgentWorkers{"anthropic": worker.URL}, nil, tc.want)
			assert.Equal(t, tc.want, h.Status)
			assert.Contains(t, h.Error, tc.reason)
			assert.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestAgentHealthNoWorker(t *testing.T) {
	h := checkAgentHealth(t, builtins.AgentWorkers{}, nil, api.HealthUnhealthy)
	assert.Equal(t, api.HealthUnhealthy, h.Status)
	assert.Contains(t, h.Error, builtins.ErrNoAgentWorker.Error())
}

func TestAgentHealthUnreachable(t *testing.T) {
	h := checkAgentHealth(t,
		builtins.AgentWorkers{"anthropic": helpers.AgentWorkerURL}, nil, api.HealthUnhealthy)
	assert.Equal(t, api.HealthUnhealthy, h.Status)
}

func TestAgentHealthTransport(t *testing.T) {
	var calls atomic.Int32
	worker := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer worker.Close()
	services := builtins.Services{worker.URL: worker.Client().Transport}
	checkAgentHealth(t,
		builtins.AgentWorkers{"anthropic": worker.URL}, services, api.HealthUnhealthy)
	assert.Zero(t, calls.Load())
}

func checkAgentHealth(
	t *testing.T, workers builtins.AgentWorkers, services builtins.Services, want api.HealthStatus,
) api.HealthState {
	t.Helper()
	var res api.HealthState
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := &api.Step{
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
		assert.NoError(t, env.Engine.RegisterStep(st))
		second := st.Copy()
		second.ID = secondAgentStepID
		assert.NoError(t, env.Engine.RegisterStep(second))

		checker := server.NewHealthChecker(env.Engine, workers, services)
		defer checker.Stop()
		env.WaitForCount(2, wait.And(
			wait.Type(api.EventTypeStepHealthChanged),
			wait.PredicateFilter(func(ev api.StepHealthChangedEvent) bool {
				return ev.Status == want && (ev.StepID == st.ID || ev.StepID == second.ID)
			}),
		), checker.Start)

		h, err := env.Engine.GetStepHealth(st.ID)
		assert.NoError(t, err)
		res = h
	})
	return res
}
