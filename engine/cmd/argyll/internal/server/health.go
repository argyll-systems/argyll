package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/argyll-systems/timebox/raft"
	"github.com/gin-gonic/gin"

	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/log"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
)

type (
	// HealthChecker monitors the health of registered Step services
	HealthChecker struct {
		engine   *engine.Engine
		workers  builtins.AgentWorkers
		services builtins.Services
		ctx      context.Context
		cancel   context.CancelFunc
	}

	healthEndpoint struct {
		url   string
		agent bool
	}
)

const (
	healthCheckTimeout  = 3 * time.Second
	healthCheckInterval = 30 * time.Second
	httpErrorThreshold  = 400
	roleUnknown         = "unknown"
)

var (
	ErrGetStepHealth       = errors.New("failed to get step health")
	ErrAwaitingPersistence = errors.New("waiting for persistence")
)

// NewHealthChecker creates a health checker that periodically monitors HTTP Step service and agent
// worker availability and updates their health status
func NewHealthChecker(
	eng *engine.Engine, workers builtins.AgentWorkers, services builtins.Services,
) *HealthChecker {
	ctx, cancel := context.WithCancel(context.Background())
	return &HealthChecker{
		engine:   eng,
		workers:  workers,
		services: services,
		ctx:      ctx,
		cancel:   cancel,
	}
}

// Start begins the health check loop and event processing
func (h *HealthChecker) Start() {
	go h.healthCheckLoop()
}

// Stop gracefully shuts down the health checker
func (h *HealthChecker) Stop() {
	h.cancel()
}

func (h *HealthChecker) healthCheckLoop() {
	slog.Info("Health checker started")
	ticker := time.NewTicker(healthCheckInterval)
	defer ticker.Stop()

	h.checkAllSteps()

	for {
		select {
		case <-h.ctx.Done():
			return
		case <-ticker.C:
			h.checkAllSteps()
		}
	}
}

func (h *HealthChecker) checkAllSteps() {
	cat, err := h.engine.GetCatalogState()
	if err != nil {
		slog.Error("Failed to get catalog state", log.Error(err))
		return
	}

	probed := map[api.StepID]api.HealthState{}
	endpoints := map[healthEndpoint][]api.StepID{}
	for _, st := range cat.Steps {
		if !probesHealth(st) {
			continue
		}
		endpoint, err := h.resolveHealthEndpoint(st)
		if err != nil {
			probed[st.ID] = api.HealthState{
				Status: api.HealthUnhealthy,
				Error:  err.Error(),
			}
			continue
		}
		endpoints[endpoint] = append(endpoints[endpoint], st.ID)
	}

	// The engine derives script and Flow Step health on its own, so a pass with nothing probed
	// still refreshes those
	h.refresh(&cat, probed)

	var delay time.Duration
	if len(endpoints) > 1 {
		delay = healthCheckInterval / time.Duration(len(endpoints))
	}
	for endpoint, ids := range endpoints {
		health := h.probe(ids[0], endpoint)
		if h.ctx.Err() != nil {
			return
		}
		for _, sid := range ids {
			probed[sid] = health
		}
		h.refresh(&cat, probed)
		if delay > 0 {
			time.Sleep(delay)
		}
	}
}

func (h *HealthChecker) resolveHealthEndpoint(st *api.Step) (healthEndpoint, error) {
	if st.Type == api.StepTypeService {
		return healthEndpoint{url: st.HTTP.Health}, nil
	}
	base, ok := h.workers.URL(st.Agent.Provider)
	if !ok {
		return healthEndpoint{}, fmt.Errorf("%w: %s", builtins.ErrNoAgentWorker, st.Agent.Provider)
	}
	return healthEndpoint{
		url:   base + builtins.AgentHealthPath,
		agent: true,
	}, nil
}

func (h *HealthChecker) refresh(from *api.CatalogState, probed map[api.StepID]api.HealthState) {
	if err := h.engine.RefreshStepHealth(from, probed); err != nil {
		slog.Error("Failed to refresh step health", log.Error(err))
	}
}

func (h *HealthChecker) probe(sid api.StepID, endpoint healthEndpoint) api.HealthState {
	ctx, cancel := context.WithTimeout(h.ctx, healthCheckTimeout)
	defer cancel()
	resp, err := h.checkEndpoint(ctx, endpoint)
	if err != nil {
		slog.Error("Health check failed", log.StepID(sid), log.Error(err))
		return api.HealthState{
			Status: api.HealthUnhealthy,
			Error:  err.Error(),
		}
	}

	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= httpErrorThreshold {
		status := strings.TrimSpace(
			fmt.Sprintf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode)),
		)
		slog.Error("Health check failed", log.StepID(sid), log.Status(status))
		return api.HealthState{
			Status: api.HealthUnhealthy,
			Error:  "HTTP " + status,
		}
	}
	return api.HealthState{Status: api.HealthHealthy}
}

func (h *HealthChecker) checkEndpoint(
	ctx context.Context, endpoint healthEndpoint,
) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.url, nil)
	if err != nil {
		return nil, builtins.ErrInvalidEndpoint
	}
	if endpoint.agent {
		return builtins.Services{}.Do(http.DefaultClient, endpoint.url, req)
	}
	return h.services.Do(http.DefaultClient, endpoint.url, req)
}

func (s *Server) handleHealth(c *gin.Context) {
	details := s.statusDetails()
	backend, _ := details["backend"].(map[string]any)
	c.Header("X-Argyll-Raft-State", raftState(backend))
	c.JSON(http.StatusOK, api.HealthResponse{
		Service: "argyll-engine",
		Details: details,
		Status:  api.HealthHealthy,
	})
}

func (s *Server) handleReady(c *gin.Context) {
	backend, _ := s.statusDetails()["backend"].(map[string]any)
	c.Header("X-Argyll-Raft-State", raftState(backend))
	leader, _ := backend["leader_id"].(raft.ServerID)
	if leader == "" {
		writeProblem(c, api.ProblemUnavailable, ErrAwaitingPersistence)
		return
	}
	c.Status(http.StatusOK)
}

func (s *Server) handleEngineHealth(c *gin.Context) {
	cat, err := s.engine.GetCatalogState()
	if writeError(c, writeErrorArgs{
		sentinel: ErrGetCatalogState,
		err:      err,
	}) {
		return
	}
	cluster, err := s.engine.GetClusterState()
	if writeError(c, writeErrorArgs{
		sentinel: ErrGetClusterState,
		err:      err,
	}) {
		return
	}
	c.JSON(http.StatusOK, completeClusterHealth(cat, cluster))
}

func (s *Server) handleEngineHealthByID(c *gin.Context) {
	sid := sanitizedParam[api.StepID](c, "step_id")

	health, err := s.engine.GetStepHealth(sid)
	writeValue(c, ErrGetStepHealth, health, err)
}

func probesHealth(st *api.Step) bool {
	switch st.Type {
	case api.StepTypeService:
		return st.HTTP != nil && st.HTTP.Health != ""
	case api.StepTypeAgent:
		return st.Agent != nil
	default:
		return false
	}
}

func raftState(backend map[string]any) string {
	st, ok := backend["state"].(raft.State)
	if !ok {
		return roleUnknown
	}
	return string(st)
}
