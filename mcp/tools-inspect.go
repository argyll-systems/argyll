package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

type (
	explainPlanInput struct {
		previewPlanInput
		StepID api.StepID `json:"step_id,omitempty" jsonschema:"Focus on this Step"`
	}

	conditionInput struct {
		Candidates []any             `json:"candidates" jsonschema:"Values to test individually"`
		ID         api.StepID        `json:"id,omitempty" jsonschema:"Step with a saved Match"`
		Attribute  api.Name          `json:"attribute,omitempty" jsonschema:"Saved Match input"`
		Operator   string            `json:"operator,omitempty" jsonschema:"< <= > >= == !="`
		Value      any               `json:"value,omitempty" jsonschema:"Comparison threshold"`
		Condition  *api.ScriptConfig `json:"condition,omitempty" jsonschema:"Argyll Match on value"`
	}
)

func (s *Server) registerInspectionTools(reg *toolRegistry) {
	addTool(reg, &mcp.Tool{
		Name: "find_attribute",
		Description: "Find Attribute names and nested fields, their producers and consumers. " +
			"Search by name or a keyword such as email.",
	}, s.findAttribute)
	addTool(reg, &mcp.Tool{
		Name: "assess_impact",
		Description: "Trace potential effects of removing a Step through downstream Steps, " +
			"Goals and Feeds. Reports alternative providers. Makes no changes.",
	}, s.assessImpact)
	addTool(reg, &mcp.Tool{
		Name: "explain_plan",
		Description: "Explain Step selection, exclusions, gates and missing inputs for a plan. " +
			"Use step_id to ask about one Step. " + goalsShape + ". " + initShape,
	}, s.explainPlan)
	addTool(reg, &mcp.Tool{
		Name: "explain_failure",
		Description: "Diagnose a Flow by ID using recorded errors, skipped Steps, unsatisfied " +
			"inputs and failed Work Items.",
	}, s.explainFailure)
	addTool(reg, &mcp.Tool{
		Name: "test_condition",
		Description: "Test candidates against a saved id and attribute, an operator and value, " +
			"or an explicit condition. Returns booleans in order without running a Flow.",
	}, s.testCondition)
}

func (s *Server) explainPlan(ctx context.Context, args *explainPlanInput) (any, error) {
	if !args.Goals.Valid() {
		return nil, api.ErrGoalsRequired
	}
	data, err := s.httpData(ctx, http.MethodPost, "/engine/plan", args.planRequest())
	if err != nil {
		return nil, err
	}
	var pl api.ExecutionPlan
	if err := json.Unmarshal(data, &pl); err != nil {
		return nil, err
	}
	var missing []api.Name
	for _, name := range pl.Required {
		if _, ok := pl.Init[name]; !ok {
			missing = append(missing, name)
		}
	}
	res := map[string]any{
		"goal_sets":      args.Goals.Sets(),
		"selected_steps": slices.Sorted(maps.Keys(pl.Steps)),
		"missing_inputs": missing,
		"excluded":       pl.Excluded,
		"gates":          planGates(&pl, args.StepID),
	}
	if args.StepID == "" {
		res["wiring"] = pl.Attributes
		return res, nil
	}
	st := pl.Steps[args.StepID]
	if st == nil {
		reason, err := s.exclusionReason(ctx, &pl, args)
		if err != nil {
			return nil, err
		}
		res["reason"] = reason
		return res, nil
	}
	res["reason"] = "selected as a dependency"
	if slices.Contains(args.Goals.AllSteps(), args.StepID) {
		res["reason"] = "listed in a Goal set"
	}
	res["inputs"] = inputSources(&pl, st, missing)
	res["predicate"] = st.Predicate
	return res, nil
}

func (s *Server) exclusionReason(
	ctx context.Context, pl *api.ExecutionPlan, args *explainPlanInput,
) (string, error) {
	id := args.StepID
	switch {
	case pl.Excluded.Blocked[id] != nil:
		return "blocked by a gate or input collection rule", nil
	case pl.Excluded.Satisfied[id] != nil:
		return "outputs already supplied by init", nil
	case pl.Excluded.Missing[id] != nil:
		return "provider omitted because inputs could not be satisfied", nil
	}
	cat, err := s.catalog(ctx, args.SpaceID)
	if err != nil {
		return "", err
	}
	if cat.Steps[id] == nil {
		return "", fmt.Errorf("%w: %s", api.ErrStepNotFound, id)
	}
	if scopedSteps(cat, args.SpaceID)[id] == nil {
		return "outside the selected Space", nil
	}
	return "outside the selected Goal dependencies", nil
}

func (s *Server) explainFailure(ctx context.Context, args idInput) (any, error) {
	if args.ID == "" {
		return nil, errInvalidParams("Flow id required")
	}
	fl, err := readEngine[api.FlowState](ctx, s, "/engine/flows/"+url.PathEscape(args.ID))
	if err != nil {
		return nil, err
	}
	var problems []map[string]any
	for _, id := range slices.Sorted(maps.Keys(fl.Executions)) {
		ex := fl.Executions[id]
		work := failedWork(ex.WorkItems)
		unmet := ex.Status == api.StepFailed || ex.Status == api.StepSkipped
		if !unmet && len(work) == 0 && ex.Error == "" && len(ex.Unsatisfied) == 0 {
			continue
		}
		issues := map[string]any{
			"step_id":     id,
			"status":      ex.Status,
			"error":       ex.Error,
			"work":        work,
			"unsatisfied": ex.Unsatisfied,
		}
		if fl.Plan != nil {
			issues["providers"] = planProviders(fl.Plan, ex.Unsatisfied)
		}
		problems = append(problems, issues)
	}
	return map[string]any{
		"flow_id": fl.ID,
		"status":  fl.Status,
		"error":   fl.Error,
		"steps":   problems,
	}, nil
}

func (s *Server) testCondition(ctx context.Context, args *conditionInput) (any, error) {
	if len(args.Candidates) == 0 {
		return nil, errInvalidParams("provide candidates")
	}
	match := args.Condition
	if args.Operator != "" || args.Value != nil {
		if match != nil {
			return nil, errInvalidParams("choose one condition")
		}
		g := gateDefinition{
			Operator: args.Operator,
			Value:    args.Value,
		}
		var err error
		match, err = g.match()
		if err != nil {
			return nil, err
		}
	}
	if args.ID != "" || args.Attribute != "" {
		if match != nil || args.ID == "" || args.Attribute == "" {
			return nil, errInvalidParams("supply id and attribute alone for a saved Match")
		}
		path := "/engine/steps/" + url.PathEscape(string(args.ID))
		st, err := readEngine[api.Step](ctx, s, path)
		if err != nil {
			return nil, err
		}
		attr := st.Attributes[args.Attribute]
		if attr == nil || attr.Match == nil {
			return nil, fmt.Errorf("%w: Step %q has no Match on %q",
				ErrInvalidParams, args.ID, args.Attribute)
		}
		match = attr.Match
	}
	program, err := compileMatch(match)
	if err != nil {
		return nil, err
	}
	result := make([]bool, len(args.Candidates))
	for i, v := range args.Candidates {
		ok, err := runMatch(program, v)
		if err != nil {
			return nil, fmt.Errorf("%w: candidates[%d]", err, i)
		}
		result[i] = ok
	}
	return map[string]any{"matches": result, "condition": match}, nil
}

func inputSources(pl *api.ExecutionPlan, st *api.Step, missing []api.Name) map[api.Name]any {
	res := map[api.Name]any{}
	for _, name := range st.GetAllInputArgs() {
		attr := st.Attributes[name]
		info := map[string]any{"role": attr.Role}
		edges := pl.Attributes[name]
		_, ok := pl.Init[name]
		switch {
		case ok:
			info["source"] = "init overrides providers"
		case edges != nil && len(edges.Providers) > 0:
			info["providers"] = edges.Providers
		case slices.Contains(missing, name):
			info["source"] = "external input needed"
		default:
			info["source"] = "no selected provider"
		}
		if attr.Match != nil {
			info["match"] = attr.Match
		}
		res[name] = info
	}
	return res
}

func failedWork(items api.WorkItems) []map[string]any {
	var res []map[string]any
	for _, token := range slices.Sorted(maps.Keys(items)) {
		work := items[token]
		failed := work.Status == api.WorkFailed || work.Status == api.WorkCompFailed
		if work.Error == "" && !failed {
			continue
		}
		res = append(res, map[string]any{
			"status":  work.Status,
			"error":   work.Error,
			"retries": work.RetryCount,
		})
	}
	return res
}

func planProviders(pl *api.ExecutionPlan, names []api.Name) map[api.Name][]api.StepID {
	res := map[api.Name][]api.StepID{}
	for _, name := range names {
		if edges := pl.Attributes[name]; edges != nil {
			res[name] = edges.Providers
		}
	}
	return res
}

func planGates(pl *api.ExecutionPlan, focus api.StepID) map[api.StepID]map[api.Name]string {
	res := map[api.StepID]map[api.Name]string{}
	for id, st := range pl.Steps {
		if focus != "" && focus != id {
			continue
		}
		for _, name := range policy.MatchGateNames(st) {
			if res[id] == nil {
				res[id] = map[api.Name]string{}
			}
			res[id][name] = gateDecision(pl, st.Attributes[name], name)
		}
	}
	return res
}

func gateDecision(pl *api.ExecutionPlan, attr *api.AttributeSpec, name api.Name) string {
	values, ok := pl.Init[name]
	if attr.IsFeed() {
		var v any
		v, ok = pl.FeedValues[attr.FeedID()]
		values = []any{v}
	}
	if !ok {
		return "pending"
	}
	facts := policy.RequiredMatchSpec{
		Attr:  attr,
		Match: evaluateMatch,
		Provider: policy.ProviderSummary{
			Terminal:     true,
			AllSucceeded: true,
		},
	}
	for _, v := range values {
		facts.Values = append(facts.Values, &api.AttributeValue{Value: v})
	}
	status, err := policy.RequiredMatchStatus(facts)
	if err != nil {
		return "evaluation error: " + err.Error()
	}
	if policy.MatchAllowsStepSkip(status) {
		return "closed"
	}
	return "open"
}
