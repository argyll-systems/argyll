package plan

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	// Request contains the inputs needed to build an execution plan
	Request struct {
		Match     api.Matcher
		FeedValue FeedValueFunc
		Children  ChildrenFunc
		Catalog   api.CatalogState
		Steps     api.Steps
		Goals     api.Goals
		Init      api.InitArgs
	}

	// ChildrenFunc returns the child goal sets a step expands into
	ChildrenFunc func(*api.Step) (*api.Goals, error)

	// FeedValueFunc reads a Feed's current value
	FeedValueFunc func(*api.Feed) (any, error)

	builder struct {
		*planning
		*scope
		gates       map[api.StepID]policy.MatchGate
		satisfied   util.Set[api.Name]
		available   util.Set[api.Name]
		satisfiable util.Set[api.StepID]
		visited     util.Set[api.StepID]
		reported    util.Set[api.StepID]
		included    util.Set[api.StepID]
		missing     util.Set[api.Name]
		blocked     map[api.StepID][]api.Name
		steps       api.Steps
		attributes  api.AttributeGraph
	}

	planning struct {
		catalog   *api.CatalogState
		match     api.Matcher
		read      FeedValueFunc
		feeds     map[api.FeedID]feedRead
		providers selectProviders
		children  ChildrenFunc
		ancestors util.Set[api.StepID]
	}

	// scope is the part of the catalog one plan is built over. Names in unknown are declared like
	// init names, but their values arrive only when the plan starts
	scope struct {
		dependencies api.AttributeGraph
		candidates   api.Steps
		init         api.InitArgs
		unknown      util.Set[api.Name]
		goals        api.Goals
	}

	selectProviders func(*builder, []api.StepID) []api.StepID
)

// NewHealthPlanner returns a function that resolves Flow dependencies from one Feed snapshot
func NewHealthPlanner(req *Request) func(*api.Step, *api.Goals, api.SpaceID) (api.Steps, error) {
	p := newPlanning(req, strictProviders)
	var root *scope
	return func(st *api.Step, goals *api.Goals, space api.SpaceID) (api.Steps, error) {
		if root == nil {
			root = newScope(req)
		}
		p.snapshotFeeds([]*api.Step{st})
		if p.newBuilder(root).gateClosed(st) {
			// A closed goal keeps its own Feed values but has no child plan
			_, err := p.planFeedValues(readFeedIDs(api.Steps{st.ID: st}))
			return nil, err
		}
		child, err := p.scopeForChild(root, st, goals, space)
		if err != nil {
			return nil, err
		}
		b, pl, err := p.build(child)
		if err != nil {
			return nil, err
		}
		for id, step := range pl.Steps {
			if b.gateClosed(step) {
				delete(pl.Steps, id)
			}
		}
		return pl.Steps, nil
	}
}

// Create builds an execution plan for the request's goals, resolving dependencies and required
// inputs. Children from Request.Children are planned recursively into ExecutionPlan.Children
func Create(req *Request) (*api.ExecutionPlan, error) {
	return newPlanning(req, strictProviders).create(newScope(req))
}

// Preview builds an execution plan for preview purposes. Unlike Create, it falls back to
// unsatisfied provider chains when no satisfiable provider exists so the UI can show the full
// dependency path back to missing init inputs
func Preview(req *Request) (*api.ExecutionPlan, error) {
	return newPlanning(req, previewProviders).create(newScope(req))
}

func (p *planning) create(s *scope) (*api.ExecutionPlan, error) {
	b, pl, err := p.build(s)
	if err != nil || p.children == nil {
		return pl, err
	}
	for _, sid := range slices.Sorted(maps.Keys(pl.Steps)) {
		st := pl.Steps[sid]
		if b.gateClosed(st) {
			continue
		}
		child, err := p.childScope(s, st)
		if err != nil {
			return nil, err
		}
		if child == nil {
			continue
		}
		if p.ancestors.Contains(sid) {
			return nil, fmt.Errorf("%w: step %s", api.ErrCircularDependency, sid)
		}
		p.ancestors.Add(sid)
		childPlan, err := p.create(child)
		p.ancestors.Remove(sid)
		if err != nil {
			return nil, err
		}
		if pl.Children == nil {
			pl.Children = map[api.StepID]*api.ExecutionPlan{}
		}
		pl.Children[sid] = childPlan
	}
	return pl, nil
}

func (p *planning) childScope(parent *scope, st *api.Step) (*scope, error) {
	goals, err := p.children(st)
	if err != nil || goals == nil {
		return nil, err
	}
	spaceID := api.NoSpace
	if st.Flow != nil {
		spaceID = st.Flow.SpaceID
	}
	return p.scopeForChild(parent, st, goals, spaceID)
}

func (p *planning) scopeForChild(
	parent *scope, st *api.Step, goals *api.Goals, spaceID api.SpaceID,
) (*scope, error) {
	res := &scope{
		dependencies: parent.dependencies,
		candidates:   parent.candidates,
		goals:        *goals,
	}
	if _, ok := p.catalog.Spaces.Defined[spaceID]; spaceID != api.NoSpace && !ok {
		return nil, fmt.Errorf("%w: %s", api.ErrSpaceNotFound, spaceID)
	}
	if spaceID != api.NoSpace {
		res.candidates = p.catalog.SpaceSteps(spaceID)
		res.dependencies = dependencyGraph(res.candidates)
	}
	var err error
	res.init, res.unknown, err = p.childInit(st)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// childInit derives a child plan's init from its parent step's guaranteed inputs. Const and Feed
// values become init values, and every other input becomes a placeholder
func (p *planning) childInit(st *api.Step) (api.InitArgs, util.Set[api.Name], error) {
	init := api.InitArgs{}
	unknown := util.Set[api.Name]{}
	for name, attr := range st.Attributes {
		if !policy.StepInputGuaranteed(attr) {
			continue
		}
		mapped, _ := st.MappedName(name)
		if m := attr.Mapping(); m != nil && m.Selector != nil {
			unknown.Add(mapped)
			continue
		}
		switch {
		case attr.IsConst():
			init[mapped] = []any{constValue(attr.ConstValue())}
		case attr.IsFeed():
			value, err := p.feedValue(attr.FeedID())
			if err != nil {
				return nil, nil, err
			}
			init[mapped] = []any{value}
		default:
			unknown.Add(mapped)
		}
	}
	return init, unknown, nil
}

func (p *planning) build(s *scope) (*builder, *api.ExecutionPlan, error) {
	if err := validateGoals(s.candidates, s.goals); err != nil {
		return nil, nil, err
	}

	b := p.newBuilder(s)
	reachable := b.reachable()
	p.snapshotFeeds(reachable)
	b.computeSatisfiable(reachable)
	b.collectSteps()
	b.buildPlan()
	feedValues, err := p.planFeedValues(readFeedIDs(b.steps))
	if err != nil {
		return nil, nil, err
	}

	return b, &api.ExecutionPlan{
		Init:       s.init,
		Goals:      s.goals,
		Required:   b.getRequiredInputs(),
		Steps:      b.steps,
		Attributes: b.attributes,
		Feeds:      planFeeds(p.catalog, b.steps),
		FeedValues: feedValues,
		Schemas:    planSchemas(p.catalog, b.steps),
		Excluded:   b.buildExcluded(),
	}, nil
}

func (p *planning) newBuilder(s *scope) *builder {
	b := &builder{
		planning:    p,
		scope:       s,
		gates:       map[api.StepID]policy.MatchGate{},
		satisfied:   util.Set[api.Name]{},
		available:   util.Set[api.Name]{},
		satisfiable: util.Set[api.StepID]{},
		visited:     util.Set[api.StepID]{},
		reported:    util.Set[api.StepID]{},
		included:    util.Set[api.StepID]{},
		missing:     util.Set[api.Name]{},
		blocked:     map[api.StepID][]api.Name{},
		steps:       api.Steps{},
		attributes:  api.AttributeGraph{},
	}
	for name := range s.init {
		b.satisfied.Add(name)
	}
	for name := range s.unknown {
		b.satisfied.Add(name)
	}
	return b
}

func (b *builder) reachable() []*api.Step {
	seen := util.Set[api.StepID]{}
	todo := b.goals.AllSteps()
	var res []*api.Step
	for len(todo) > 0 {
		sid := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		st, ok := b.candidates[sid]
		if !ok || seen.Contains(sid) {
			continue
		}
		seen.Add(sid)
		res = append(res, st)
		for name, attr := range st.Attributes {
			if attr.IsConsumer() {
				todo = append(todo, b.findProviders(name)...)
			}
		}
	}
	return res
}

func (b *builder) computeSatisfiable(reachable []*api.Step) {
	for name := range b.satisfied {
		b.available.Add(name)
	}

	progress := true
	for progress {
		progress = false
		for _, st := range reachable {
			if b.satisfiable.Contains(st.ID) {
				continue
			}
			if len(b.blockedInputs(st)) > 0 {
				continue
			}
			if !policy.RequiredInputsAvailable(st, b.available.Contains) || b.gateClosed(st) {
				continue
			}

			b.satisfiable.Add(st.ID)
			progress = true
			for name, attr := range st.Attributes {
				if attr.IsProducer() {
					b.available.Add(name)
				}
			}
		}
	}
}

// collectSteps visits each goal set independently so the plan includes every fallback
func (b *builder) collectSteps() {
	seen := util.Set[api.StepID]{}
	for _, set := range b.goals.Sets() {
		b.visited = util.Set[api.StepID]{}
		for _, goalID := range set {
			b.collectStep(goalID)
		}
		maps.Copy(seen, b.visited)
	}
	b.visited = seen
}

func (b *builder) collectStep(sid api.StepID) {
	if b.visited.Contains(sid) {
		return
	}
	b.visited.Add(sid)

	st := b.candidates[sid]
	if b.outputsAvailable(st) {
		return
	}
	if blocked := b.blockedInputs(st); len(blocked) > 0 {
		b.blocked[sid] = blocked
		return
	}

	b.included.Add(sid)
	gate := b.gate(st)
	if policy.MatchAllowsStepSkip(gate.Status) {
		for name, attr := range st.Attributes {
			if attr.IsRequired() && policy.InputHasMatch(attr) && b.hasInit(name) {
				b.missing.Add(name)
			}
		}
		return
	}
	gateOpen := policy.MatchAllowsNormalDemand(gate.Status)
	for _, name := range st.GetAllInputArgs() {
		attr := st.Attributes[name]
		external := attr.IsRequired() && (gateOpen || policy.RequiredInputHasMatch(attr))
		if b.hasInit(name) {
			b.markSatisfied(name)
			if external {
				b.missing.Add(name)
			}
			continue
		}
		provided := b.includeProviders(name, attr)
		if external && policy.RequiredInputMissing(attr, provided) {
			b.missing.Add(name)
		}
	}
}

// gate returns a step's cached match decision against init and Feed snapshots. An evaluation
// error leaves it unknown, and the error recurs when the step runs
func (b *builder) gate(st *api.Step) policy.MatchGate {
	if g, ok := b.gates[st.ID]; ok {
		return g
	}
	g, err := policy.RequiredMatchStepGate(policy.RequiredMatchStep{
		Step: st,
		Values: func(name api.Name) []*api.AttributeValue {
			if attr := st.Attributes[name]; attr.IsFeed() {
				values, _ := b.feedCandidates(attr.FeedID())
				return values
			}
			return initAttributeValues(b.init[name])
		},
		Providers: func(name api.Name) policy.ProviderSummary {
			_, complete := b.init[name]
			if attr := st.Attributes[name]; attr.IsFeed() {
				_, complete = b.feedCandidates(attr.FeedID())
			}
			return policy.ProviderSummary{
				Terminal:     complete,
				AllSucceeded: complete,
			}
		},
		Match: b.match,
	})
	if err != nil {
		g = policy.MatchGate{Status: policy.MatchUnknown}
	}
	b.gates[st.ID] = g
	return g
}

func (b *builder) gateClosed(st *api.Step) bool {
	return policy.MatchAllowsStepSkip(b.gate(st).Status)
}

func (b *builder) blockedInputs(st *api.Step) []api.Name {
	var blocked []api.Name
	for name, attr := range st.Attributes {
		hasValues := len(b.init[name]) > 0 || b.unknown.Contains(name)
		if policy.InitBlocksRuntime(attr, hasValues) {
			blocked = append(blocked, name)
		}
	}
	slices.Sort(blocked)
	return blocked
}

func (b *builder) markSatisfied(name api.Name) {
	for _, providerID := range b.findProviders(name) {
		if b.outputsAvailable(b.candidates[providerID]) {
			b.reported.Add(providerID)
		}
	}
}

func (b *builder) hasInit(name api.Name) bool {
	_, ok := b.init[name]
	return ok || b.unknown.Contains(name)
}

func (b *builder) includeProviders(name api.Name, attr *api.AttributeSpec) bool {
	providers := b.openProviders(b.findProviders(name))
	if len(providers) == 0 {
		return false
	}

	selected := b.providers(b, providers)
	if policy.RequiresAllProviders(attr.Collect()) &&
		len(selected) != len(providers) {
		return false
	}

	for _, providerID := range providers {
		if !slices.Contains(selected, providerID) {
			b.reported.Add(providerID)
		}
	}

	for _, providerID := range selected {
		b.collectStep(providerID)
	}

	return len(selected) > 0
}

func (b *builder) openProviders(providers []api.StepID) []api.StepID {
	var res []api.StepID
	for _, id := range providers {
		g := b.gate(b.candidates[id])
		if !policy.MatchAllowsStepSkip(g.Status) {
			res = append(res, id)
			continue
		}
		b.blocked[id] = g.Unmatched
		b.reported.Add(id)
	}
	return res
}

func (b *builder) findProviders(name api.Name) []api.StepID {
	if deps, ok := b.dependencies[name]; ok {
		return deps.Providers
	}
	return nil
}

func (b *builder) outputsAvailable(st *api.Step) bool {
	return policy.StepOutputsSatisfied(st, b.satisfied.Contains)
}

// buildPlan records the included steps and their edges. A closed step provides nothing, and a
// consumer edge exists only where init or a provider edge supplies the input
func (b *builder) buildPlan() {
	included := slices.Sorted(maps.Keys(b.included))
	for _, id := range included {
		st := b.candidates[id]
		b.steps[id] = st
		if b.gateClosed(st) {
			continue
		}
		for name, attr := range st.Attributes {
			if attr.IsProducer() && !b.hasInit(name) {
				b.addProvider(name, id)
			}
		}
	}

	for _, id := range included {
		for name, attr := range b.candidates[id].Attributes {
			if attr.IsConsumer() && b.inputSatisfied(name) {
				b.addConsumer(name, id)
			}
		}
	}
}

func (b *builder) inputSatisfied(name api.Name) bool {
	if b.satisfied.Contains(name) {
		return true
	}
	edges, ok := b.attributes[name]
	return ok && len(edges.Providers) > 0
}

func (b *builder) missingRequired(st *api.Step) []api.Name {
	var missing []api.Name
	for name, attr := range st.Attributes {
		if attr.IsRequired() && !b.available.Contains(name) {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	return missing
}

func (b *builder) buildExcluded() api.ExcludedSteps {
	excluded := api.ExcludedSteps{
		Satisfied: map[api.StepID][]api.Name{},
		Blocked:   map[api.StepID][]api.Name{},
		Missing:   map[api.StepID][]api.Name{},
	}
	seen := maps.Clone(b.visited)
	maps.Copy(seen, b.reported)
	for sid := range seen {
		st := b.candidates[sid]
		if b.included.Contains(sid) {
			continue
		}
		if blocked := b.blocked[sid]; len(blocked) > 0 {
			excluded.Blocked[sid] = blocked
			continue
		}
		if b.outputsAvailable(st) {
			excluded.Satisfied[sid] = stepOutputNames(st)
			continue
		}
		if missing := b.missingRequired(st); len(missing) > 0 {
			excluded.Missing[sid] = missing
		}
	}
	return excluded
}

func (b *builder) addProvider(name api.Name, provider api.StepID) {
	edges, ok := b.attributes[name]
	if !ok {
		edges = &api.AttributeEdges{}
	}
	edges.Providers = append(edges.Providers, provider)
	b.attributes[name] = edges
}

func (b *builder) addConsumer(name api.Name, consumer api.StepID) {
	edges, ok := b.attributes[name]
	if !ok {
		edges = &api.AttributeEdges{}
	}
	edges.Consumers = append(edges.Consumers, consumer)
	b.attributes[name] = edges
}

func (b *builder) getRequiredInputs() []api.Name {
	return slices.Sorted(maps.Keys(b.missing))
}

func newPlanning(req *Request, providers selectProviders) *planning {
	return &planning{
		catalog:   &req.Catalog,
		match:     req.Match,
		read:      req.FeedValue,
		feeds:     map[api.FeedID]feedRead{},
		providers: providers,
		children:  req.Children,
		ancestors: util.Set[api.StepID]{},
	}
}

func newScope(req *Request) *scope {
	return &scope{
		dependencies: dependencyGraph(req.Steps),
		candidates:   req.Steps,
		init:         req.Init,
		goals:        req.Goals,
	}
}

func initAttributeValues(values []any) []*api.AttributeValue {
	res := make([]*api.AttributeValue, 0, len(values))
	for _, value := range values {
		res = append(res, &api.AttributeValue{Value: value})
	}
	return res
}

func constValue(raw string) any {
	var res any
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		return nil
	}
	return res
}

func stepOutputNames(st *api.Step) []api.Name {
	var outputs []api.Name
	for name, attr := range st.Attributes {
		if attr.IsProducer() {
			outputs = append(outputs, name)
		}
	}
	slices.Sort(outputs)
	return outputs
}

func strictProviders(b *builder, providers []api.StepID) []api.StepID {
	var res []api.StepID
	for _, id := range providers {
		if b.satisfiable.Contains(id) {
			res = append(res, id)
		}
	}
	return res
}

func previewProviders(b *builder, providers []api.StepID) []api.StepID {
	if res := strictProviders(b, providers); len(res) > 0 {
		return res
	}
	return providers
}

func dependencyGraph(steps api.Steps) api.AttributeGraph {
	res := api.AttributeGraph{}
	for _, st := range steps {
		res = res.AddStep(st)
	}
	return res
}
