package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/argyll-systems/timebox/raft"
	"github.com/gin-gonic/gin"

	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/log"
)

// HealthChecker monitors the health of registered Step services
type HealthChecker struct {
	engine *engine.Engine
	ctx    context.Context
	cancel context.CancelFunc
}

const (
	healthCheckInterval = 30 * time.Second
	roleUnknown         = "unknown"
)

var (
	ErrGetStepHealth       = errors.New("failed to get step health")
	ErrAwaitingPersistence = errors.New("waiting for persistence")
)

// NewHealthChecker creates a health checker that periodically monitors HTTP Step service and agent
// worker availability and updates their health status
func NewHealthChecker(eng *engine.Engine) *HealthChecker {
	ctx, cancel := context.WithCancel(context.Background())
	return &HealthChecker{
		engine: eng,
		ctx:    ctx,
		cancel: cancel,
	}
}

// Start begins the health check loop
func (h *HealthChecker) Start() {
	go h.runHealthChecks()
}

// Stop gracefully shuts down the health checker
func (h *HealthChecker) Stop() {
	h.cancel()
}

func (h *HealthChecker) runHealthChecks() {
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
	if err := h.engine.CheckStepHealth(h.ctx); err != nil && h.ctx.Err() == nil {
		slog.Error("Failed to check step health", log.Error(err))
	}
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

func raftState(backend map[string]any) string {
	st, ok := backend["state"].(raft.State)
	if !ok {
		return roleUnknown
	}
	return string(st)
}
