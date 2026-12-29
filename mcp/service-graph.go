package mcp

import (
	"cmp"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
	"github.com/argyll-systems/argyll/mcp/openapi"
)

type (
	serviceNode struct {
		openapi.RegisteredStep
		Types      map[api.Name]string
		Service    string
		Unresolved []api.Name
	}

	catalogStep struct {
		ID       api.StepID `json:"id"`
		Name     api.Name   `json:"name"`
		Source   string     `json:"source"`
		Path     string     `json:"path,omitempty"`
		Required []api.Name `json:"required,omitempty"`
		Optional []api.Name `json:"optional,omitempty"`
		Outputs  []api.Name `json:"outputs,omitempty"`
	}

	relationship struct {
		SourceService string     `json:"source_service"`
		SourceStepID  api.StepID `json:"source_step_id"`
		TargetService string     `json:"target_service"`
		TargetStepID  api.StepID `json:"target_step_id"`
		Kind          string     `json:"kind"`
		Attributes    []api.Name `json:"attributes"`
	}

	missingAttr struct {
		missingAttrKey
		StepName   api.Name `json:"step_name"`
		Type       string   `json:"type,omitempty"`
		Kind       string   `json:"kind"`
		Confidence string   `json:"confidence"`
	}

	missingAttrKey struct {
		Service   string     `json:"service"`
		StepID    api.StepID `json:"step_id"`
		Attribute api.Name   `json:"attribute"`
	}
)

func existingCatalogPayload(steps []openapi.Step) []catalogStep {
	res := make([]catalogStep, 0, len(steps))
	for _, st := range steps {
		res = append(res, catalogStep(st.RegisteredStep))
	}
	return res
}

func landscapeNodes(existing []openapi.Step, specs []openapi.Result) []serviceNode {
	replaced := util.Set[api.StepID]{}
	for _, spec := range specs {
		for _, op := range spec.Operations {
			for _, id := range op.Replaces {
				replaced.Add(id)
			}
		}
	}
	nodes := make([]serviceNode, 0, len(existing))
	for _, st := range existing {
		if replaced.Contains(st.ID) {
			continue
		}
		nodes = append(nodes, serviceNode{
			RegisteredStep: st.RegisteredStep,
			Service:        "registered",
		})
	}
	return nodes
}

func operationNode(service string, op *openapi.Operation) serviceNode {
	node := serviceNode{
		Service: service,
		ID:      op.ID,
		Name:    api.Name(op.Summary),
		Source:  "contract",
		Types:   map[api.Name]string{},
	}
	for _, arg := range op.Inputs {
		if !arg.Required {
			continue
		}
		node.Types[arg.Name] = coalesceType(arg.Type)
		if arg.Ambiguous {
			node.Unresolved = append(node.Unresolved, arg.Name)
			continue
		}
		node.Required = append(node.Required, arg.Name)
	}
	for _, arg := range op.Outputs {
		if arg.Ambiguous || arg.Echo {
			continue
		}
		node.Outputs = append(node.Outputs, arg.Name)
		node.Types[arg.Name] = coalesceType(arg.Type)
	}
	slices.Sort(node.Required)
	slices.Sort(node.Outputs)
	return node
}

func relationships(nodes []serviceNode) []relationship {
	var res []relationship
	for _, src := range nodes {
		for _, dst := range nodes {
			if src.ID == dst.ID || src.Service == dst.Service {
				continue
			}
			attrs := sharedStrings(src.Outputs, dst.Required)
			if len(attrs) == 0 {
				continue
			}
			res = append(res, relationship{
				SourceService: src.Service,
				SourceStepID:  src.ID,
				TargetService: dst.Service,
				TargetStepID:  dst.ID,
				Attributes:    attrs,
				Kind:          "direct_dependency",
			})
		}
	}
	slices.SortFunc(res, func(a, b relationship) int {
		return cmp.Compare(a.SourceStepID, b.SourceStepID)
	})
	return res
}

func missingAttributes(nodes []serviceNode) []missingAttr {
	provided := map[api.Name]string{}
	for _, node := range nodes {
		for _, out := range node.Outputs {
			provided[out] = node.Types[out]
		}
	}

	seen := util.Set[missingAttrKey]{}
	var res []missingAttr
	for _, node := range nodes {
		for _, in := range slices.Concat(node.Required, node.Unresolved) {
			if _, ok := provided[in]; ok && !slices.Contains(node.Unresolved, in) {
				continue
			}
			key := missingAttrKey{
				Service:   node.Service,
				StepID:    node.ID,
				Attribute: in,
			}
			if seen.Contains(key) {
				continue
			}
			seen.Add(key)
			res = append(res, missingAttr{
				missingAttrKey: key,
				StepName:       node.Name,
				Type:           node.Types[in],
				Kind:           "unprovided_required_input",
				Confidence:     "high",
			})
		}
	}
	return res
}
