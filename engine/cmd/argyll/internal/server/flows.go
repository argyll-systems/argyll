package server

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/flow"
)

// Limits on flow requests
const (
	MaxFlowBodyBytes = 1 * 1024 * 1024 // 1 MB
	MaxQueryLimit    = 1000
)

var (
	ErrInvalidLimit        = errors.New("limit out of range")
	ErrInvalidIDPrefix     = errors.New("invalid ID prefix")
	ErrInvalidTags         = errors.New("invalid tags")
	ErrInvalidStatuses     = errors.New("invalid statuses")
	ErrQueryFlows          = errors.New("failed to query flows")
	ErrGetFlow             = errors.New("failed to get flow")
	ErrGetFlowStatus       = errors.New("failed to get flow status")
	ErrGetFlowEvents       = errors.New("failed to get flow events")
	ErrCreateExecutionPlan = errors.New("failed to create execution plan")
	ErrStartFlow           = errors.New("failed to start flow")
)

func (s *Server) queryFlows(c *gin.Context) {
	var req api.QueryFlowsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeProblem(c, api.ProblemInvalid, fmt.Errorf("%w: %w", ErrInvalidJSON, err))
		return
	}

	if req.IDPrefix != "" && api.InvalidIDChars.MatchString(req.IDPrefix) {
		writeProblem(c, api.ProblemInvalid, ErrInvalidIDPrefix)
		return
	}

	if !validQueryLimit(c, req.Limit) {
		return
	}

	if slices.Contains(req.Tags, "") {
		writeProblem(c, api.ProblemInvalid, ErrInvalidTags)
		return
	}

	if !validFlowStatuses(req.Statuses) {
		writeProblem(c, api.ProblemInvalid, ErrInvalidStatuses)
		return
	}

	resp, err := s.engine.QueryFlows(&req)
	writeFlowPage(c, resp, err)
}

func (s *Server) listFlows(c *gin.Context) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "0"))
	if err != nil {
		limit = -1
	}
	if !validQueryLimit(c, limit) {
		return
	}
	resp, err := s.engine.ListFlows(c.Query("cursor"), limit)
	writeFlowPage(c, resp, err)
}

func (s *Server) startFlow(c *gin.Context) {
	req, ok := bindJSON[*api.CreateFlowRequest](c, MaxFlowBodyBytes)
	if !ok {
		return
	}

	if err := req.Validate(); err != nil {
		writeProblem(c, api.ProblemInvalid, err)
		return
	}

	err := goalsError(s.engine.StartFlow(*req), req.Goals)
	writeFlowStarted(c, req.ID, err)
}

func (s *Server) startPlan(c *gin.Context) {
	req, ok := bindJSON[*api.StartPlanRequest](c, MaxFlowBodyBytes)
	if !ok {
		return
	}

	if err := req.Validate(); err != nil {
		writeProblem(c, api.ProblemInvalid, err)
		return
	}

	if err := s.engine.ValidatePlan(req.Plan); err != nil {
		writeProblem(c, api.ProblemInvalid, err)
		return
	}
	err := s.engine.StartPlan(req.ID, req.Plan, flow.WithTags(req.Tags))
	writeFlowStarted(c, req.ID, err)
}

func (s *Server) getFlow(c *gin.Context) {
	id := sanitizedParam[api.FlowID](c, "flow_id")
	fl, err := s.engine.GetFlowState(id)
	writeValue(c, ErrGetFlow, fl, flowError(err, id))
}

func (s *Server) getFlowEvents(c *gin.Context) {
	id := sanitizedParam[api.FlowID](c, "flow_id")
	evs, err := s.engine.GetFlowEvents(id)
	if writeError(c, writeErrorArgs{
		sentinel: ErrGetFlowEvents,
		err:      err,
	}) {
		return
	}
	if len(evs) == 0 {
		writeProblem(c, api.ProblemNotFound, fmt.Errorf("%w: %s", api.ErrFlowNotFound, id))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"events": evs,
		"count":  len(evs),
	})
}

func (s *Server) getFlowStatus(c *gin.Context) {
	id := sanitizedParam[api.FlowID](c, "flow_id")
	status, err := s.engine.GetFlowStatus(id)
	writeValue(c, ErrGetFlowStatus, api.FlowStatusResponse{
		ID:     id,
		Status: status,
	}, flowError(err, id))
}

func (s *Server) handlePlanPreview(c *gin.Context) {
	req, ok := bindJSON[*api.ExecutionPlanRequest](c, MaxFlowBodyBytes)
	if !ok {
		return
	}

	if !req.Goals.Valid() {
		writeProblem(c, api.ProblemInvalid, api.ErrGoalsRequired)
		return
	}

	pl, err := s.engine.PreviewPlan(*req)
	if writeError(c, writeErrorArgs{
		sentinel: ErrCreateExecutionPlan,
		err:      goalsError(err, req.Goals),
	}) {
		return
	}
	c.JSON(http.StatusOK, pl)
}

func validQueryLimit(c *gin.Context, limit int) bool {
	if limit >= 0 && limit <= MaxQueryLimit {
		return true
	}
	err := fmt.Errorf("%w: must be between 0 and %d", ErrInvalidLimit, MaxQueryLimit)
	writeProblem(c, api.ProblemInvalid, err)
	return false
}

func writeFlowPage(c *gin.Context, resp *api.QueryFlowsResponse, err error) {
	writeValue(c, ErrQueryFlows, resp, err)
}

func writeFlowStarted(c *gin.Context, id api.FlowID, err error) {
	if errors.Is(err, api.ErrFlowExists) {
		err = fmt.Errorf("%w: %s", err, id)
	}
	if writeError(c, writeErrorArgs{
		sentinel: ErrStartFlow,
		err:      err,
	}) {
		return
	}
	c.JSON(http.StatusCreated, api.FlowStartedResponse{
		FlowID: id,
	})
}

func goalsError(err error, goals api.Goals) error {
	if errors.Is(err, api.ErrGoalNotFound) || errors.Is(err, api.ErrSpaceNotFound) {
		return fmt.Errorf("%w: %v", err, goals)
	}
	return err
}

func validFlowStatuses(statuses []api.FlowStatus) bool {
	if len(statuses) == 0 {
		return true
	}
	for _, status := range statuses {
		if status != api.FlowActive &&
			status != api.FlowCompleted &&
			status != api.FlowFailed {
			return false
		}
	}
	return true
}

func flowError(err error, id api.FlowID) error {
	if errors.Is(err, api.ErrFlowNotFound) {
		return fmt.Errorf("%w: %s", err, id)
	}
	return err
}
