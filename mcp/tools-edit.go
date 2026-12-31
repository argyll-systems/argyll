package mcp

import (
	"context"
	"fmt"
	"maps"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	retryInput struct {
		stepTarget
		MaxRetries  *int    `json:"max_retries,omitempty" jsonschema:"0 resets, -1 unlimited"`
		BackoffType *string `json:"backoff_type,omitempty" jsonschema:"fixed, linear, exponential"`
		InitBackoff *int64  `json:"init_backoff,omitempty" jsonschema:"Initial delay in ms"`
		MaxBackoff  *int64  `json:"max_backoff,omitempty" jsonschema:"Maximum delay in ms"`
	}

	stepTarget struct {
		ID      api.StepID  `json:"id" jsonschema:"Existing Step ID"`
		SpaceID api.SpaceID `json:"space_id,omitempty"`
	}

	fallbackInput struct {
		ID       api.StepID   `json:"id,omitempty" jsonschema:"Flow Step to update"`
		SpaceID  api.SpaceID  `json:"space_id,omitempty"`
		Primary  []api.StepID `json:"primary_steps,omitempty" jsonschema:"For a one-off plan"`
		Fallback []api.StepID `json:"fallback_steps" jsonschema:"New last Goal set"`
	}

	cloneInput struct {
		SourceID    api.StepID        `json:"source_id"`
		ID          api.StepID        `json:"id" jsonschema:"New Step ID"`
		Name        api.Name          `json:"name" jsonschema:"New Step name"`
		SpaceID     api.SpaceID       `json:"space_id,omitempty"`
		Tags        api.Tags          `json:"tags,omitempty" jsonschema:"Replace tags"`
		Description *string           `json:"description,omitempty"`
		Endpoint    string            `json:"endpoint,omitempty" jsonschema:"HTTP endpoint"`
		Prologue    string            `json:"prologue,omitempty" jsonschema:"New prologue"`
		Script      *api.ScriptConfig `json:"script,omitempty" jsonschema:"New Script body"`
	}

	createScriptInput struct {
		proposalScope
		ID       api.StepID    `json:"id"`
		Name     api.Name      `json:"name"`
		Tags     api.Tags      `json:"tags,omitempty"`
		Inputs   []api.Name    `json:"inputs" jsonschema:"Required Attributes"`
		Outputs  []schemaInput `json:"outputs" jsonschema:"Output names and JSON Schemas"`
		Language string        `json:"language" jsonschema:"argyll or lua"`
		Source   string        `json:"source" jsonschema:"Return an object keyed by output names"`
	}
)

const (
	unlimitedRetries = -1

	mappingShape = `An output reads the result field of the same name unless mapping is {"name": ` +
		`"field"}, or has a selector script that sees the whole result under the output's name`
)

func (s *Server) registerEditTools(reg *toolRegistry) {
	addTool(reg, &mcp.Tool{
		Name: "connect_steps",
		Description: "Wire a producer output to a consumer input by Attribute name. " +
			"Optionally extract a nested field. Other providers of that name still participate.",
	}, s.connectSteps)
	addTool(reg, &mcp.Tool{
		Name: "set_fallback",
		Description: "Append a fallback Goal set to a saved Flow Step by id, or supply " +
			"primary_steps instead for an unsaved Goal chain. Never starts a Flow.",
	}, s.setFallback)
	addTool(reg, &mcp.Tool{
		Name: "configure_retry",
		Description: "Change only the supplied Step retry settings. Invocation and " +
			"compensation share this policy. Zero restores the engine default.",
	}, s.configureRetry)
	addTool(reg, &mcp.Tool{
		Name: "clone_step",
		Description: "Copy a Step to a new id and name with optional replacements. " +
			"Retains output names, so the clone can become an additional provider.",
	}, s.cloneStep)
	addTool(reg, &mcp.Tool{
		Name: "create_script_step",
		Description: "Create a Script Step for deterministic calculations. Checks syntax " +
			"without running it. Registers new output Schemas first, then the Step.",
	}, s.createScriptStep)
	addTool(reg, &mcp.Tool{
		Name: "create_service_step",
		Description: "Create a Service Step that calls an existing HTTP endpoint. " +
			mappingShape + ". Use register_step for async or compensated services. Registers " +
			"new output Schemas first, then the Step.",
	}, s.createServiceStep)
	addTool(reg, &mcp.Tool{
		Name: "create_flow_step",
		Description: "Create a Flow Step that runs existing Steps as a child Flow. Its inputs " +
			"reach the child by name and its outputs read the child's Attributes. " +
			mappingShape + ". " + goalsShape + ". Registers new output Schemas first, then " +
			"the Step.",
	}, s.createFlowStep)
}

func (s *Server) beginEdit(id api.StepID) error {
	if _, ok := s.editing.LoadOrStore(id, struct{}{}); ok {
		return fmt.Errorf("%w: Step %q is being edited, retry after it finishes", ErrStepBusy, id)
	}
	return nil
}

func (s *Server) editStep(
	ctx context.Context, target stepTarget, change func(*api.Step, *api.CatalogState) error,
) (any, error) {
	if err := s.beginEdit(target.ID); err != nil {
		return nil, err
	}
	defer s.editing.Delete(target.ID)
	cat, err := s.catalog(ctx, target.SpaceID)
	if err != nil {
		return nil, err
	}
	steps := scopedSteps(cat, target.SpaceID)
	prev := steps[target.ID]
	if prev == nil {
		return nil, fmt.Errorf("%w: %s in selected scope", api.ErrStepNotFound, target.ID)
	}
	st := prev.Copy()
	if err := change(st, cat); err != nil {
		return nil, err
	}
	return s.httpPut(ctx, "/engine/steps/"+url.PathEscape(string(st.ID)), st)
}

func (s *Server) editWiring(
	ctx context.Context, target stepTarget, change func(*api.Step, *api.CatalogState) error,
) (any, error) {
	return s.editStep(ctx, target, func(st *api.Step, cat *api.CatalogState) error {
		if err := change(st, cat); err != nil {
			return err
		}
		p := &proposal{steps: []*api.Step{st}}
		_, err := s.checkProposal(ctx, cat, p, &validateProposalInput{SpaceID: target.SpaceID})
		return err
	})
}

func (s *Server) configureRetry(ctx context.Context, args retryInput) (any, error) {
	if args.MaxRetries == nil && args.BackoffType == nil && args.InitBackoff == nil &&
		args.MaxBackoff == nil {
		return nil, errInvalidParams("supply one or more retry settings")
	}
	if args.MaxRetries != nil && *args.MaxRetries < unlimitedRetries {
		return nil, errInvalidParams("use -1 for unlimited retries")
	}
	return s.editStep(ctx, args.stepTarget, func(st *api.Step, _ *api.CatalogState) error {
		cfg := util.MutableCopy(st.WorkConfig)
		if args.MaxRetries != nil {
			cfg.MaxRetries = *args.MaxRetries
		}
		if args.BackoffType != nil {
			cfg.BackoffType = *args.BackoffType
		}
		if args.InitBackoff != nil {
			cfg.InitBackoff = *args.InitBackoff
		}
		if args.MaxBackoff != nil {
			cfg.MaxBackoff = *args.MaxBackoff
		}
		st.WorkConfig = cfg
		return st.Validate()
	})
}

func (s *Server) setFallback(ctx context.Context, args *fallbackInput) (any, error) {
	saved := args.ID != ""
	preview := len(args.Primary) > 0
	if saved == preview || len(args.Fallback) == 0 {
		return nil, errInvalidParams("provide fallback_steps and either id or primary_steps")
	}
	if preview {
		return s.previewFallback(ctx, args)
	}
	target := stepTarget{
		ID:      args.ID,
		SpaceID: args.SpaceID,
	}
	return s.editWiring(ctx, target, func(st *api.Step, _ *api.CatalogState) error {
		if st.Flow == nil {
			return errInvalidParams("id must name a Flow Step")
		}
		goals := st.Flow.Goals.Copy()
		if err := appendFallback(goals, args.Fallback); err != nil {
			return err
		}
		st.Flow = st.Flow.WithGoals(*goals)
		return nil
	})
}

func (s *Server) previewFallback(ctx context.Context, args *fallbackInput) (any, error) {
	goals := api.Goals{Steps: args.Primary}
	if err := appendFallback(&goals, args.Fallback); err != nil {
		return nil, err
	}
	result, err := s.explainPlan(ctx, &explainPlanInput{
		Goals:   goals,
		SpaceID: args.SpaceID,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"goals":   goals,
		"preview": result,
		"saved":   false,
	}, nil
}

func (s *Server) cloneStep(ctx context.Context, args *cloneInput) (any, error) {
	cat, err := s.catalog(ctx, args.SpaceID)
	if err != nil {
		return nil, err
	}
	src := scopedSteps(cat, args.SpaceID)[args.SourceID]
	if src == nil {
		return nil, fmt.Errorf("%w: %s", api.ErrStepNotFound, args.SourceID)
	}
	st := src.Copy()
	st.ID = args.ID
	st.Name = args.Name
	if args.Tags != nil {
		st.Tags = args.Tags
	}
	if args.Description != nil {
		st.Description = *args.Description
	}
	if args.Endpoint != "" && st.HTTP == nil {
		return nil, api.ErrHTTPNotAllowed
	}
	if args.Endpoint != "" {
		st.HTTP = util.MutableCopy(st.HTTP)
		st.HTTP.Invoke.Endpoint = args.Endpoint
	}
	if args.Prologue != "" && st.Agent == nil {
		return nil, api.ErrAgentNotAllowed
	}
	if args.Prologue != "" {
		st.Agent = util.MutableCopy(st.Agent)
		st.Agent.Prologue = args.Prologue
	}
	if args.Script != nil {
		st.Script = args.Script
	}
	p := &proposal{steps: []*api.Step{st}}
	return s.createProposal(ctx, cat, p, proposalScope{
		SpaceID:        args.SpaceID,
		ExternalInputs: src.GetRequiredArgs(),
	})
}

func (s *Server) createScriptStep(ctx context.Context, args *createScriptInput) (any, error) {
	attrs, err := typedAttributes(args.Inputs, args.Outputs)
	if err != nil {
		return nil, err
	}
	st := &api.Step{
		ID:   args.ID,
		Name: args.Name,
		Tags: args.Tags,
		Type: api.StepTypeScript,
		Script: &api.ScriptConfig{
			Language: args.Language,
			Source:   args.Source,
		},
		Attributes: attrs,
	}
	return s.createTypedStep(ctx, st, args.Outputs, args.proposalScope)
}

func (s *Server) createProposal(
	ctx context.Context, cat *api.CatalogState, p *proposal, scope proposalScope,
) (any, error) {
	st := p.steps[0]
	if _, ok := cat.Steps[st.ID]; ok {
		return nil, fmt.Errorf("%w: Step %q already exists", ErrInvalidParams, st.ID)
	}
	_, err := s.checkProposal(ctx, cat, p, &validateProposalInput{proposalScope: scope})
	if err != nil {
		return nil, err
	}
	return s.registerTypedStep(ctx, p)
}

func appendFallback(goals *api.Goals, fallback []api.StepID) error {
	if !validGoalSet(goals.Steps) || !validGoalSet(fallback) {
		return errInvalidParams("use distinct valid Step IDs in each Goal set")
	}
	ids := util.SetOf(fallback...)
	for {
		if maps.Equal(ids, util.SetOf(goals.Steps...)) {
			return errInvalidParams("Goal set already exists")
		}
		if goals.Else == nil {
			goals.Else = &api.Goals{Steps: fallback}
			return nil
		}
		goals = goals.Else
	}
}

func validGoalSet(ids []api.StepID) bool {
	for _, id := range ids {
		if id == "" || id != api.SanitizeID(id) {
			return false
		}
	}
	return len(util.SetOf(ids...)) == len(ids)
}
