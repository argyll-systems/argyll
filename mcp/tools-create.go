package mcp

import (
	"cmp"
	"context"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	createServiceInput struct {
		mappedStepInput
		Endpoint string `json:"endpoint" jsonschema:"Running service URL, {input} fills a path"`
		Method   string `json:"method,omitempty" jsonschema:"GET, POST (default), PUT or DELETE"`
	}

	createFlowInput struct {
		mappedStepInput
		Goals        api.Goals   `json:"goals" jsonschema:"Existing Steps the child Flow reaches"`
		ChildSpaceID api.SpaceID `json:"child_space_id,omitempty" jsonschema:"Child's own Space"`
	}

	mappedStepInput struct {
		proposalScope
		ID      api.StepID     `json:"id"`
		Name    api.Name       `json:"name"`
		Tags    api.Tags       `json:"tags,omitempty" jsonschema:"Tags for Space selection"`
		Inputs  []api.Name     `json:"inputs" jsonschema:"Required Attributes"`
		Outputs []mappedOutput `json:"outputs" jsonschema:"Output names and JSON Schemas"`
	}

	mappedOutput struct {
		schemaInput
		Mapping *api.MappingConfig `json:"mapping,omitempty" jsonschema:"Output Mapping"`
	}
)

func (s *Server) createServiceStep(ctx context.Context, args *createServiceInput) (any, error) {
	st, outputs, err := args.step(api.StepTypeService)
	if err != nil {
		return nil, err
	}
	st.HTTP = &api.HTTPConfig{
		Invoke: api.HTTPAction{
			Method:   cmp.Or(args.Method, api.DefaultHTTPMethod),
			Endpoint: args.Endpoint,
		},
	}
	return s.createTypedStep(ctx, st, outputs, args.proposalScope)
}

func (s *Server) createFlowStep(ctx context.Context, args *createFlowInput) (any, error) {
	st, outputs, err := args.step(api.StepTypeFlow)
	if err != nil {
		return nil, err
	}
	st.Flow = &api.FlowConfig{
		Goals:   args.Goals,
		SpaceID: args.ChildSpaceID,
	}
	return s.createTypedStep(ctx, st, outputs, args.proposalScope)
}

func (s *Server) createTypedStep(
	ctx context.Context, st *api.Step, outputs []schemaInput, scope proposalScope,
) (any, error) {
	cat, err := s.catalog(ctx, scope.SpaceID)
	if err != nil {
		return nil, err
	}
	p := &proposal{steps: []*api.Step{st}}
	if err := p.checkSchemas(cat, outputs); err != nil {
		return nil, err
	}
	return s.createProposal(ctx, cat, p, scope)
}

func (m *mappedStepInput) step(typ api.StepType) (*api.Step, []schemaInput, error) {
	outputs := make([]schemaInput, len(m.Outputs))
	for i, out := range m.Outputs {
		outputs[i] = out.schemaInput
	}
	attrs, err := stepAttributes(m.Inputs, outputs)
	if err != nil {
		return nil, nil, err
	}
	for _, out := range m.Outputs {
		if out.Mapping != nil {
			attrs[out.Name].Output = &api.OutputConfig{Mapping: out.Mapping}
		}
	}
	return &api.Step{
		ID:         m.ID,
		Name:       m.Name,
		Tags:       m.Tags,
		Type:       typ,
		Attributes: attrs,
	}, outputs, nil
}
