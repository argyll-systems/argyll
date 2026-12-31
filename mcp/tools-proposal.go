package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	validateProposalInput struct {
		proposalScope
		Agent   *agentDefinition `json:"agent,omitempty" jsonschema:"Proposed create_agent_step"`
		Gate    *gateDefinition  `json:"gate,omitempty" jsonschema:"Proposed gate_step"`
		Steps   []map[string]any `json:"steps,omitempty" jsonschema:"Whole Step registrations"`
		Schemas []schemaInput    `json:"schemas,omitempty" jsonschema:"New Attribute Schemas"`
		Goals   *api.Goals       `json:"goals,omitempty" jsonschema:"Default to the proposed Steps"`
	}

	createAgentInput struct {
		proposalScope
		agentDefinition
		Gate *gateDefinition `json:"gate,omitempty" jsonschema:"Existing Step to gate on an output"`
	}

	gateStepInput struct {
		proposalScope
		gateDefinition
	}

	proposalScope struct {
		SpaceID        api.SpaceID `json:"space_id,omitempty" jsonschema:"Target Space"`
		ExternalInputs []api.Name  `json:"external_inputs,omitempty" jsonschema:"Caller inputs"`
	}

	agentDefinition struct {
		ID        api.StepID     `json:"id"`
		Name      api.Name       `json:"name"`
		Inputs    []api.Name     `json:"inputs" jsonschema:"Upstream Attributes the prologue reads"`
		Outputs   []schemaInput  `json:"outputs" jsonschema:"Output names and their JSON Schemas"`
		Prologue  string         `json:"prologue" jsonschema:"How to derive each output"`
		Provider  api.ProviderID `json:"provider,omitempty" jsonschema:"The user's choice"`
		Model     api.ModelID    `json:"model,omitempty" jsonschema:"The user's choice"`
		Tags      api.Tags       `json:"tags,omitempty" jsonschema:"Tags for Space selection"`
		MaxTurns  int            `json:"max_turns,omitempty"`
		MaxTokens int            `json:"max_tokens,omitempty"`
	}

	gateDefinition struct {
		ID        api.StepID `json:"id" jsonschema:"Existing consumer Step ID"`
		Attribute api.Name   `json:"attribute" jsonschema:"Upstream output name"`
		Operator  string     `json:"operator" jsonschema:"One of < <= > >= == !="`
		Value     any        `json:"value" jsonschema:"Number or, for equality, string or boolean"`
	}
)

const (
	defaultAgentTurns  = 4
	defaultAgentTokens = 1024
)

func (s *Server) registerProposalTools(reg *toolRegistry) {
	addTool(reg, &mcp.Tool{
		Name: "create_agent_step",
		Description: "Create an Agent Step with required inputs and typed outputs. Ask the user " +
			"for its provider and model unless they named one. To run an existing Step " +
			"only when an output passes a comparison, also pass gate. Registers new Schemas " +
			"first. Writes are sequential.",
	}, s.createAgentStep)
	addTool(reg, &mcp.Tool{
		Name: "gate_step",
		Description: "Gate an existing Step on an existing output Attribute. Adds a required " +
			"input with a Match and preserves other settings. Use operator < for strictly below.",
	}, s.gateStep)
	addTool(reg, &mcp.Tool{
		Name: "validate_proposal",
		Description: "Check proposed Steps, Schemas, Space selection and external inputs " +
			"without writes. Pass agent and gate together to preview both changes. " +
			"Registration and runtime can still fail.",
	}, func(ctx context.Context, args *validateProposalInput) (any, error) {
		p, err := s.prepareProposal(ctx, args)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"selected_steps": p.selected,
			"required":       p.required,
			"steps":          p.steps,
			"schemas":        p.schemas,
		}, nil
	})
}

func (s *Server) createAgentStep(ctx context.Context, args *createAgentInput) (any, error) {
	g := args.Gate
	if g != nil {
		if err := s.beginEdit(g.ID); err != nil {
			return nil, err
		}
		defer s.editing.Delete(g.ID)
	}
	p, err := s.prepareProposal(ctx, &validateProposalInput{
		proposalScope: args.proposalScope,
		Agent:         &args.agentDefinition,
		Gate:          g,
	})
	if err != nil {
		return nil, err
	}
	res, err := s.registerTypedStep(ctx, p)
	if err != nil || g == nil {
		return res, err
	}
	gated, err := s.writeGate(ctx, p.steps[1], g.Attribute)
	if err != nil {
		return nil, fmt.Errorf("%w: Step %q created, gate on %q unconfirmed, finish with gate_step",
			err, args.ID, g.ID)
	}
	return map[string]any{
		"agent": res,
		"gate":  gated,
	}, nil
}

func (s *Server) registerTypedStep(ctx context.Context, p *proposal) (any, error) {
	var written []api.Name
	for _, sch := range p.schemas {
		if _, err := s.httpPost(ctx, "/engine/schemas", sch); err != nil {
			return nil, fmt.Errorf("%w: writing %q after Schemas %q, inspect before retry",
				err, sch.Name, written)
		}
		written = append(written, sch.Name)
	}
	res, err := s.httpPost(ctx, "/engine/steps", p.steps[0])
	if err != nil {
		return nil, fmt.Errorf("%w: after Schemas %q, check catalog before retry", err, written)
	}
	return res, nil
}

func (s *Server) gateStep(ctx context.Context, args *gateStepInput) (any, error) {
	if err := s.beginEdit(args.ID); err != nil {
		return nil, err
	}
	defer s.editing.Delete(args.ID)
	p, err := s.prepareProposal(ctx, &validateProposalInput{
		proposalScope: args.proposalScope,
		Gate:          &args.gateDefinition,
	})
	if err != nil {
		return nil, err
	}
	return s.writeGate(ctx, p.steps[0], args.Attribute)
}

func (s *Server) writeGate(ctx context.Context, st *api.Step, name api.Name) (any, error) {
	path := "/engine/steps/" + url.PathEscape(string(st.ID))
	res, err := s.httpPut(ctx, path, st)
	if err != nil {
		return nil, err
	}
	saved, err := readEngine[api.Step](ctx, s, path)
	if err != nil {
		return nil, fmt.Errorf("%w: update sent, check %q before retry", err, st.ID)
	}
	if saved.ID != st.ID || !st.Attributes[name].Equal(saved.Attributes[name]) {
		return nil, errInvalidParams("update sent but gate missing or changed on readback")
	}
	return res, nil
}

func (s *Server) agentStep(ctx context.Context, a *agentDefinition) (*api.Step, error) {
	attrs, err := typedAttributes(a.Inputs, a.Outputs)
	if err != nil {
		return nil, err
	}
	caps, err := readEngine[api.AgentCapabilities](ctx, s, "/engine/agents/capabilities")
	if err != nil {
		return nil, err
	}
	cfg := &api.AgentConfig{
		Prologue:  a.Prologue,
		MaxTurns:  cmp.Or(a.MaxTurns, defaultAgentTurns),
		MaxTokens: cmp.Or(a.MaxTokens, defaultAgentTokens),
	}
	for _, provider := range caps.Providers {
		if a.Provider != "" && provider.Provider != a.Provider {
			continue
		}
		for _, model := range provider.Models {
			if a.Model != "" && model.ID != a.Model {
				continue
			}
			if cfg.Model != "" {
				return nil, errInvalidParams("multiple models available, pass provider and model")
			}
			cfg.Provider = provider.Provider
			cfg.Model = model.ID
		}
	}
	if cfg.Model == "" {
		return nil, errInvalidParams("model unavailable, check agent_capabilities")
	}
	return &api.Step{
		ID:         a.ID,
		Name:       a.Name,
		Type:       api.StepTypeAgent,
		Tags:       a.Tags,
		Agent:      cfg,
		Attributes: attrs,
	}, nil
}

func (g *gateDefinition) apply(st *api.Step) (*api.Step, error) {
	if st == nil {
		return nil, fmt.Errorf("%w: %s", api.ErrStepNotFound, g.ID)
	}
	match, err := g.match()
	if err != nil {
		return nil, err
	}
	attr := api.AttributeSpec{Role: api.RoleRequired}
	if old, ok := st.Attributes[g.Attribute]; ok {
		if !old.IsRequired() || old.Collect() == api.InputCollectNone {
			return nil, errInvalidParams("gate conflicts with current role or collect")
		}
		if old.Match != nil && !old.Match.Equal(match) {
			return nil, errInvalidParams("different Match exists, inspect with get_step")
		}
		attr = *old
	}
	attr.Match = match
	next := st.Copy()
	next.Attributes = api.Set(st.Attributes, g.Attribute, &attr)
	return next, nil
}

func (g *gateDefinition) match() (*api.ScriptConfig, error) {
	switch g.Operator {
	case "==", "!=":
		switch g.Value.(type) {
		case string, bool, float64:
		default:
			return nil, errInvalidParams("compare with a number, string or boolean")
		}
	case "<", "<=", ">", ">=":
		if _, ok := g.Value.(float64); !ok {
			return nil, errInvalidParams("use a numeric threshold")
		}
	default:
		return nil, errInvalidParams("operator must be <, <=, >, >=, == or !=")
	}
	literal, err := json.Marshal(g.Value)
	if err != nil {
		return nil, err
	}
	return &api.ScriptConfig{
		Language: api.ScriptLangArgyll,
		Source:   "value " + g.Operator + " " + string(literal),
	}, nil
}

func typedAttributes(inputs []api.Name, outputs []schemaInput) (api.AttributeSpecs, error) {
	if len(outputs) == 0 {
		return nil, errInvalidParams("supply at least one typed output")
	}
	return stepAttributes(inputs, outputs)
}

func stepAttributes(inputs []api.Name, outputs []schemaInput) (api.AttributeSpecs, error) {
	attrs := api.AttributeSpecs{}
	for _, name := range inputs {
		if _, ok := attrs[name]; ok {
			return nil, fmt.Errorf("%w: duplicate input %q", ErrInvalidParams, name)
		}
		attrs[name] = &api.AttributeSpec{Role: api.RoleRequired}
	}
	for _, out := range outputs {
		if _, ok := attrs[out.Name]; ok {
			return nil, fmt.Errorf("%w: duplicate Attribute %q", ErrInvalidParams, out.Name)
		}
		attrs[out.Name] = &api.AttributeSpec{Role: api.RoleOutput}
	}
	return attrs, nil
}
