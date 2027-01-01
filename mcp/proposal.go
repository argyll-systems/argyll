package mcp

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/argyll-systems/argex"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/step/builtins"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type proposal struct {
	steps    []*api.Step
	schemas  []*api.Schema
	selected []api.StepID
	required []api.Name
}

func (s *Server) prepareProposal(
	ctx context.Context, args *validateProposalInput,
) (*proposal, error) {
	if args.Agent == nil && args.Gate == nil && len(args.Steps) == 0 {
		return nil, errInvalidParams("supply agent, gate or steps")
	}
	if len(args.Steps) > 0 {
		if _, err := proposedSteps(args.Steps); err != nil {
			return nil, err
		}
	}
	cat, err := s.catalog(ctx, args.SpaceID)
	if err != nil {
		return nil, err
	}

	p := &proposal{}
	for _, raw := range args.Steps {
		st, err := decodeStep(raw)
		if err != nil {
			return nil, err
		}
		p.steps = append(p.steps, st)
	}
	schemas := args.Schemas
	if a := args.Agent; a != nil {
		if _, ok := cat.Steps[a.ID]; ok {
			return nil, fmt.Errorf("%w: Step %q already exists", ErrInvalidParams, a.ID)
		}
		if err := checkDetachedGate(cat.Steps, args); err != nil {
			return nil, err
		}
		if err := checkAgentInputs(cat, args); err != nil {
			return nil, err
		}
		st, err := s.agentStep(ctx, a)
		if err != nil {
			return nil, err
		}
		p.steps = append(p.steps, st)
		schemas = append(schemas, a.Outputs...)
	}
	if g := args.Gate; g != nil {
		st, err := g.apply(cat.Steps[g.ID])
		if err != nil {
			return nil, err
		}
		p.steps = append(p.steps, st)
	}
	if err := p.checkSchemas(cat, schemas); err != nil {
		return nil, err
	}
	return s.checkProposal(ctx, cat, p, args)
}

func (s *Server) checkProposal(
	ctx context.Context, cat *api.CatalogState, p *proposal, args *validateProposalInput,
) (*proposal, error) {
	before := scopedSteps(cat, args.SpaceID)
	for _, st := range p.steps {
		if cat.Steps[st.ID] != nil && before[st.ID] == nil {
			return nil, fmt.Errorf("%w: %s in selected scope", api.ErrStepNotFound, st.ID)
		}
	}
	goals, err := p.overlay(cat, args)
	if err != nil {
		return nil, err
	}
	pl, err := s.previewProposal(ctx, cat, args.SpaceID, goals)
	if err != nil {
		return nil, err
	}
	for _, st := range p.steps {
		if _, ok := pl.Steps[st.ID]; !ok {
			return nil, fmt.Errorf("%w: proposed Step %q is outside the plan",
				ErrInvalidParams, st.ID)
		}
	}
	if err := checkWiring(cat, before, pl, args); err != nil {
		return nil, err
	}
	for _, st := range p.steps {
		if before[st.ID] != nil {
			continue
		}
		if err := checkChildOutputs(pl.Children[st.ID], st); err != nil {
			return nil, err
		}
	}
	p.selected = slices.Sorted(maps.Keys(pl.Steps))
	p.required = pl.Required
	return p, nil
}

func (p *proposal) overlay(cat *api.CatalogState, args *validateProposalInput) (api.Goals, error) {
	var goals api.Goals
	for _, st := range p.steps {
		if slices.Contains(goals.Steps, st.ID) {
			return api.Goals{}, fmt.Errorf("%w: %s", ErrDuplicateStepID, st.ID)
		}
		goals.Steps = append(goals.Steps, st.ID)
		if err := addProposalStep(cat, st, args.SpaceID); err != nil {
			return api.Goals{}, err
		}
	}
	switch {
	case args.Goals != nil:
		goals = *args.Goals
	case args.Gate != nil:
		goals.Steps = []api.StepID{args.Gate.ID}
	}
	if !goals.Valid() {
		return api.Goals{}, api.ErrGoalsRequired
	}
	return goals, p.checkCycles(cat.Steps)
}

func (s *Server) previewProposal(
	ctx context.Context, cat *api.CatalogState, space api.SpaceID, goals api.Goals,
) (*api.ExecutionPlan, error) {
	return plan.Preview(&plan.Request{
		Catalog: *cat,
		Steps:   scopedSteps(cat, space),
		Goals:   goals,
		Match:   evaluateMatch,
		Children: func(st *api.Step) (*api.Goals, error) {
			if st.Flow != nil {
				return &st.Flow.Goals, nil
			}
			return nil, nil
		},
		FeedValue: func(f *api.Feed) (any, error) {
			path := "/engine/feeds/" + url.PathEscape(string(f.ID))
			res, err := readEngine[api.FeedResponse](ctx, s, path)
			if err != nil {
				return nil, err
			}
			return res.State.Value, nil
		},
	})
}

func (p *proposal) checkCycles(steps api.Steps) error {
	providers := outputProviders(steps)
	visited := map[api.StepID]bool{}
	var visit func(api.StepID) error
	visit = func(id api.StepID) error {
		done, ok := visited[id]
		if done {
			return nil
		}
		if ok {
			return fmt.Errorf("%w: %s", api.ErrCircularDependency, id)
		}
		visited[id] = false
		for _, name := range steps[id].GetAllInputArgs() {
			for _, sid := range providers[name] {
				if err := visit(sid); err != nil {
					return err
				}
			}
		}
		visited[id] = true
		return nil
	}
	for _, st := range p.steps {
		if err := visit(st.ID); err != nil {
			return err
		}
	}
	return nil
}

func scopedSteps(cat *api.CatalogState, space api.SpaceID) api.Steps {
	if space == api.NoSpace {
		return cat.Steps
	}
	return cat.SpaceSteps(space)
}

func outputProviders(steps api.Steps) map[api.Name][]api.StepID {
	res := map[api.Name][]api.StepID{}
	for id, st := range steps {
		for name, attr := range st.Attributes {
			if attr.IsProducer() {
				res[name] = append(res[name], id)
			}
		}
	}
	return res
}

func checkDetachedGate(steps api.Steps, args *validateProposalInput) error {
	if args.Gate != nil {
		return nil
	}
	words := searchWords(string(args.Agent.ID))
	target := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return w == "gate" })
	if len(target) == len(words) {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(steps)) {
		if slices.Equal(searchWords(string(id)), target) {
			return fmt.Errorf("%w: Step %q would leave %q ungated. Pass gate with id %q to "+
				"create_agent_step, or call gate_step if the output already exists",
				ErrInvalidParams, args.Agent.ID, id, id)
		}
	}
	return nil
}

func checkAgentInputs(cat *api.CatalogState, args *validateProposalInput) error {
	a := args.Agent
	if len(a.Inputs) > 0 {
		return nil
	}
	fields, err := mentionedFields(cat, args.SpaceID, a.Prologue)
	if err != nil {
		return err
	}
	if len(fields) == 0 {
		return fmt.Errorf("%w: Agent Step %q has no inputs. Find the Attribute it reads with "+
			"find_attribute and pass it in inputs", ErrInvalidParams, a.ID)
	}
	return fmt.Errorf("%w: Agent Step %q has no inputs, but its prologue mentions upstream "+
		"fields. %s", ErrInvalidParams, a.ID, inputHint(fields))
}

func checkWiring(
	cat *api.CatalogState, before api.Steps, pl *api.ExecutionPlan, args *validateProposalInput,
) error {
	prev := outputProviders(before)
	for _, id := range slices.Sorted(maps.Keys(pl.Steps)) {
		st := pl.Steps[id]
		for _, name := range st.GetRequiredArgs() {
			attr := st.Attributes[name]
			if !policy.RequiredInputMissing(attr) {
				continue
			}
			if edges := pl.Attributes[name]; edges != nil && len(edges.Providers) > 0 {
				continue
			}
			if len(prev[name]) == 0 && missingInput(before[id], name) {
				continue
			}
			if err := checkUnprovided(cat, args, st, name); err != nil {
				return err
			}
		}
	}
	return checkChildInputs(pl)
}

func missingInput(st *api.Step, name api.Name) bool {
	if st == nil {
		return false
	}
	attr := st.Attributes[name]
	return attr != nil && policy.RequiredInputMissing(attr)
}

func checkUnprovided(
	cat *api.CatalogState, args *validateProposalInput, st *api.Step, name api.Name,
) error {
	attrs := indexAttributes(scopedSteps(cat, args.SpaceID))
	words := searchWords(string(name))
	external := slices.Contains(args.ExternalInputs, name)
	if external && (len(words) == 1 || len(attrs[name].Consumers) > 1) {
		return nil
	}
	var fields []string
	for _, out := range slices.Sorted(maps.Keys(attrs)) {
		providers := attrs[out].Providers
		if len(providers) == 0 || slices.Contains(providers, st.ID) {
			continue
		}
		found, err := namedFields(cat.Schemas[out], out, words)
		if err != nil {
			return err
		}
		fields = append(fields, found...)
	}
	if len(fields) > 0 {
		return fmt.Errorf("%w: no provider for %q on %q, but upstream outputs have it. %s. "+
			"Choose a more specific name for a separate caller value",
			ErrInvalidParams, name, st.ID, inputHint(fields))
	}
	if external {
		return nil
	}
	return fmt.Errorf("%w: no provider for %q on %q in scope. Search with find_attribute and "+
		"reuse an upstream output. Use external_inputs only for a value the caller supplies",
		ErrInvalidParams, name, st.ID)
}

func inputHint(fields []string) string {
	hints := make([]string, len(fields))
	for i, path := range fields {
		name, _, _ := strings.Cut(path, ".")
		hints[i] = fmt.Sprintf("Pass %q in inputs to read %s", strings.TrimRight(name, "[]"), path)
	}
	return strings.Join(hints, ", or ")
}

func checkChildInputs(pl *api.ExecutionPlan) error {
	for _, id := range slices.Sorted(maps.Keys(pl.Children)) {
		st := pl.Steps[id]
		child, deferred, err := plan.ValidateChild(pl, st, &st.Flow.Goals, evaluateMatch)
		if err != nil {
			return err
		}
		for _, name := range child.Required {
			if _, ok := child.Init[name]; !ok && !deferred.Contains(name) {
				return fmt.Errorf("%w: Flow Step %q does not supply %q to its child, add the input",
					ErrInvalidParams, id, name)
			}
		}
		if err := checkChildInputs(child); err != nil {
			return err
		}
	}
	return nil
}

func checkChildOutputs(child *api.ExecutionPlan, st *api.Step) error {
	if child == nil {
		return nil
	}
	known := util.SetOf(slices.Collect(maps.Keys(outputProviders(child.Steps)))...)
	for _, name := range st.SortedArgNames() {
		known.Add(api.Name(name))
	}
	for _, name := range st.GetOutputArgs() {
		out, named := st.MappedName(name)
		if m := st.Attributes[name].Mapping(); !named && m != nil && m.Selector != nil {
			continue
		}
		if !known.Contains(out) {
			return fmt.Errorf("%w: child of Flow Step %q has no Attribute %q for output %q, "+
				"it has %q", ErrInvalidParams, st.ID, out, name, slices.Sorted(maps.Keys(known)))
		}
	}
	return nil
}

func addProposalStep(cat *api.CatalogState, st *api.Step, space api.SpaceID) error {
	switch st.Type {
	case api.StepTypeScript, api.StepTypeService, api.StepTypeFlow, api.StepTypeAgent:
	default:
		return fmt.Errorf("%w: unknown Step type %q", ErrInvalidParams, st.Type)
	}
	if err := st.Validate(); err != nil {
		return fmt.Errorf("%w: Step %q", err, st.ID)
	}
	if st.Type == api.StepTypeScript {
		if err := builtins.Script().Validate(st); err != nil {
			return fmt.Errorf("%w: Step %q", err, st.ID)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(st.Attributes)) {
		if err := checkAttribute(st.Attributes[name], cat.Schemas[name]); err != nil {
			return fmt.Errorf("%w: %s.%s", err, st.ID, name)
		}
	}
	st.Tags = st.Tags.Normalize()
	var ids []api.SpaceID
	for id, sp := range cat.Spaces.Defined {
		ok, err := selectsStep(&sp, st)
		if err != nil {
			return fmt.Errorf("%w: Space %q", err, id)
		}
		if ok {
			ids = append(ids, id)
		}
	}
	if space != api.NoSpace && !slices.Contains(ids, space) {
		return fmt.Errorf("%w: Space %q excludes Step %q, check its tags and selector",
			ErrInvalidParams, space, st.ID)
	}
	cat.Steps = cat.Steps.Set(st.ID, st)
	*cat = cat.SetStepSpaces(st.ID, ids)
	return nil
}

func selectsStep(sp *api.Space, st *api.Step) (bool, error) {
	if len(sp.QBE) > 0 {
		for _, term := range sp.QBE {
			if !slices.ContainsFunc(term, func(tag string) bool {
				return !slices.Contains(st.Tags, tag)
			}) {
				return true, nil
			}
		}
		return false, nil
	}
	tags := make([]any, len(st.Tags))
	for i, tag := range st.Tags {
		tags[i] = tag
	}
	attrs := map[string]any{}
	for name, attr := range st.Attributes {
		attrs[string(name)] = map[string]any{
			"role":        string(attr.Role),
			"compensated": attr.Compensated,
		}
	}
	return evaluateMatch(sp.Selector, map[string]any{
		"tags":       tags,
		"type":       string(st.Type),
		"handling":   string(st.DefaultedHandling()),
		"attributes": attrs,
	})
}

func evaluateMatch(cfg *api.ScriptConfig, value any) (bool, error) {
	program, err := compileMatch(cfg)
	if err != nil {
		return false, err
	}
	return runMatch(program, value)
}

func runMatch(program *argex.Program, value any) (bool, error) {
	v, err := program.Eval(map[string]any{"value": value})
	if err != nil {
		return false, err
	}
	match, ok := v.(bool)
	if !ok {
		return false, errInvalidParams("expected a boolean Match")
	}
	return match, nil
}
