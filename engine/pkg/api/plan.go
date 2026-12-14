package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

type (
	// ExecutionPlan represents the compiled execution plan for a flow
	ExecutionPlan struct {
		Excluded   ExcludedSteps             `json:"excluded"`
		Steps      Steps                     `json:"steps"`
		Children   map[StepID]*ExecutionPlan `json:"children,omitempty"`
		Attributes AttributeGraph            `json:"attributes"`
		Feeds      PlanFeeds                 `json:"feeds,omitempty"`
		FeedValues FeedValues                `json:"feed_values,omitempty"`
		Schemas    Schemas                   `json:"schemas,omitempty"`
		Init       InitArgs                  `json:"init"`
		Goals      Goals                     `json:"goals"`
		Required   []Name                    `json:"required"`
	}

	// Goals is a chain of fallback goal sets. Every one of Steps must complete or skip, and Else is
	// attempted only when Steps becomes impossible
	Goals struct {
		Else  *Goals   `json:"else,omitempty"`
		Steps []StepID `json:"steps"`
	}

	// ExcludedSteps contains steps encountered during dependency traversal that were not included
	// in the plan. Only steps reachable from the goal set appear here, so unrelated catalog steps
	// are not represented
	ExcludedSteps struct {
		// Satisfied maps step ID to output names that were already available from init state,
		// making the step's execution unnecessary
		Satisfied map[StepID][]Name `json:"satisfied,omitempty"`

		// Blocked maps step ID to input names whose init values prevent the step from ever
		// satisfying its collection policy, or whose init or Feed values close its match gate
		Blocked map[StepID][]Name `json:"blocked,omitempty"`

		// Missing maps step ID to the required input names that could not be satisfied, including
		// alternative providers rejected in favor of a satisfiable one
		Missing map[StepID][]Name `json:"missing,omitempty"`
	}

	// AttributeGraph is a dependency graph of attribute producers/consumers
	AttributeGraph Map[Name, *AttributeEdges]

	// AttributeEdges tracks which steps provide and consume an attribute
	AttributeEdges struct {
		Providers Slice[StepID] `json:"providers"`
		Consumers Slice[StepID] `json:"consumers"`
	}
)

var (
	ErrRequiredInputs = NewProblemError(ProblemInvalid, "required inputs not provided")
	ErrInvalidPlan    = NewProblemError(ProblemInvalid, "invalid execution plan")
)

// SetInit returns a copy of the plan that starts with the given init
func (p *ExecutionPlan) SetInit(init InitArgs) *ExecutionPlan {
	res := *p
	res.Init = init
	return &res
}

// Equal reports whether two plans describe the same execution
func (p *ExecutionPlan) Equal(other *ExecutionPlan) bool {
	if p == other {
		return true
	}
	if p == nil || other == nil {
		return false
	}
	pj, err := json.Marshal(p)
	if err != nil {
		return false
	}
	oj, err := json.Marshal(other)
	return err == nil && bytes.Equal(pj, oj)
}

// Validate checks one plan's structure, satisfied exclusions, and inputs, without its children
func (p *ExecutionPlan) Validate() error {
	if err := p.ValidateStructure(); err != nil {
		return err
	}
	if err := p.ValidateSatisfied(nil); err != nil {
		return err
	}
	return p.ValidateInputs()
}

// ValidateStructure checks one plan before runtime inputs are bound
func (p *ExecutionPlan) ValidateStructure() error {
	if p == nil {
		return fmt.Errorf("%w: missing plan", ErrInvalidPlan)
	}
	if !p.Goals.Valid() {
		return fmt.Errorf("%w: %w", ErrInvalidPlan, ErrGoalsRequired)
	}
	for _, sid := range p.Goals.AllSteps() {
		if !p.Excluded.Contains(sid) && p.Steps[sid] == nil {
			return fmt.Errorf("%w: %w: %s", ErrInvalidPlan, ErrGoalNotFound, sid)
		}
	}
	for sid, outputs := range p.Excluded.Satisfied {
		_, blocked := p.Excluded.Blocked[sid]
		_, missing := p.Excluded.Missing[sid]
		if len(outputs) == 0 || blocked || missing {
			return fmt.Errorf("%w: invalid satisfied step %s", ErrInvalidPlan, sid)
		}
	}
	for sid := range p.Excluded.Blocked {
		if _, missing := p.Excluded.Missing[sid]; missing {
			return fmt.Errorf("%w: conflicting exclusions for step %s", ErrInvalidPlan, sid)
		}
	}
	for sid, st := range p.Steps {
		if st == nil || st.ID != sid || p.Excluded.Contains(sid) {
			return fmt.Errorf("%w: step %s", ErrInvalidPlan, sid)
		}
		for name, attr := range st.Attributes {
			if attr == nil {
				return fmt.Errorf("%w: missing attribute %s on %s", ErrInvalidPlan, name, sid)
			}
		}
	}
	for name, edges := range p.Attributes {
		if edges == nil {
			return fmt.Errorf("%w: missing edges for %q", ErrInvalidPlan, name)
		}
		for _, sid := range edges.Providers {
			attr := p.edgeAttribute(sid, name)
			if attr == nil || !attr.IsProducer() {
				return fmt.Errorf("%w: step %s does not provide %q", ErrInvalidPlan, sid, name)
			}
		}
		for _, sid := range edges.Consumers {
			attr := p.edgeAttribute(sid, name)
			if attr == nil || !attr.IsConsumer() {
				return fmt.Errorf("%w: step %s does not consume %q", ErrInvalidPlan, sid, name)
			}
		}
	}
	for sid, child := range p.Children {
		if p.Steps[sid] == nil || child == nil {
			return fmt.Errorf("%w: invalid child plan for %s", ErrInvalidPlan, sid)
		}
	}
	for id, pf := range p.Feeds {
		if pf.Feed == nil || pf.Feed.ID != id || len(pf.Sources) == 0 {
			return fmt.Errorf("%w: invalid Feed %s", ErrInvalidPlan, id)
		}
		for _, sid := range pf.Sources {
			st := p.Steps[sid]
			if st == nil || !pf.Feed.acceptsOutput(st) {
				return fmt.Errorf("%w: invalid source %s for Feed %s", ErrInvalidPlan, sid, id)
			}
		}
	}
	return p.validateFeedValues()
}

// ValidateSatisfied checks excluded outputs against init and deferred child inputs
func (p *ExecutionPlan) ValidateSatisfied(deferred func(Name) bool) error {
	for sid, outputs := range p.Excluded.Satisfied {
		for _, name := range outputs {
			if _, ok := p.Init[name]; !ok && (deferred == nil || !deferred(name)) {
				return fmt.Errorf("%w: satisfied step %s lacks init output %q",
					ErrInvalidPlan, sid, name)
			}
		}
	}
	return nil
}

// ValidateInputs checks that init declares each required name, including empty lists
func (p *ExecutionPlan) ValidateInputs() error {
	if p == nil {
		return fmt.Errorf("%w: missing plan", ErrInvalidPlan)
	}
	var missing []Name
	for _, required := range p.Required {
		if _, ok := p.Init[required]; !ok {
			missing = append(missing, required)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %v", ErrRequiredInputs, missing)
	}
	return nil
}

// Contains reports whether the plan excluded a step for any reason
func (e *ExcludedSteps) Contains(sid StepID) bool {
	_, satisfied := e.Satisfied[sid]
	_, blocked := e.Blocked[sid]
	_, missing := e.Missing[sid]
	return satisfied || blocked || missing
}

// Copy returns a deep copy of the goal chain and its step slices
func (g *Goals) Copy() *Goals {
	if g == nil {
		return nil
	}
	res := &Goals{}
	dst := res
	for src := g; src != nil; src = src.Else {
		dst.Steps = slices.Clone(src.Steps)
		if src.Else != nil {
			dst.Else = &Goals{}
			dst = dst.Else
		}
	}
	return res
}

// Sanitized returns the goal chain, or a copy with every step ID sanitized
func (g *Goals) Sanitized() *Goals {
	if g == nil {
		return nil
	}
	els := g.Else.Sanitized()
	steps, changed := sanitizeIDs(g.Steps)
	if els == g.Else && !changed {
		return g
	}
	return &Goals{
		Else:  els,
		Steps: steps,
	}
}

// Sets returns the chain's goal sets in the order they are attempted
func (g *Goals) Sets() [][]StepID {
	var res [][]StepID
	for next := g; next != nil; next = next.Else {
		res = append(res, next.Steps)
	}
	return res
}

// AllSteps returns every goal step in the chain once, in the order the chain names them
func (g *Goals) AllSteps() []StepID {
	var res []StepID
	for _, set := range g.Sets() {
		for _, sid := range set {
			if slices.Contains(res, sid) {
				continue
			}
			res = append(res, sid)
		}
	}
	return res
}

// Valid reports whether every goal set in the chain names at least one step
func (g *Goals) Valid() bool {
	return len(g.Steps) > 0 && (g.Else == nil || g.Else.Valid())
}

// Equal reports whether two chains name the same goal sets in the same order
func (g *Goals) Equal(other *Goals) bool {
	if g == other {
		return true
	}
	if g == nil || other == nil {
		return false
	}
	return slices.EqualFunc(g.Sets(), other.Sets(), slices.Equal)
}

// AddStep adds a step's contributions to the graph
func (g AttributeGraph) AddStep(st *Step) AttributeGraph {
	res := maps.Clone(g)

	for name, attr := range st.Attributes {
		edges, ok := res[name]
		if !ok {
			edges = &AttributeEdges{
				Providers: []StepID{},
				Consumers: []StepID{},
			}
		}

		if attr.IsProducer() {
			edges = edges.addProvider(st.ID)
		}

		if attr.IsConsumer() {
			edges = edges.addConsumer(st.ID)
		}

		res[name] = edges
	}

	return res
}

// RemoveStep removes a step's contributions from the graph
func (g AttributeGraph) RemoveStep(st *Step) AttributeGraph {
	res := maps.Clone(g)

	for name, attr := range st.Attributes {
		if _, ok := g[name]; !ok {
			continue
		}

		edges := res[name]

		if attr.IsProducer() {
			edges = edges.removeProvider(st.ID)
		}

		if attr.IsConsumer() {
			edges = edges.removeConsumer(st.ID)
		}

		if edges.isEmpty() {
			delete(res, name)
		} else {
			res[name] = edges
		}
	}

	return res
}

func (p *ExecutionPlan) edgeAttribute(sid StepID, name Name) *AttributeSpec {
	if st := p.Steps[sid]; st != nil {
		return st.Attributes[name]
	}
	return nil
}

func (p *ExecutionPlan) validateFeedValues() error {
	for sid, st := range p.Steps {
		for name, attr := range st.Attributes {
			if !attr.IsFeed() {
				continue
			}
			if _, ok := p.FeedValues[attr.FeedID()]; !ok {
				return fmt.Errorf("%w: no value for Feed %s read by %s attribute %q",
					ErrInvalidPlan, attr.FeedID(), sid, name)
			}
		}
	}
	return nil
}

func (e *AttributeEdges) addProvider(stepID StepID) *AttributeEdges {
	if slices.Contains(e.Providers, stepID) {
		return e
	}

	return &AttributeEdges{
		Providers: e.Providers.Append(stepID),
		Consumers: e.Consumers,
	}
}

func (e *AttributeEdges) addConsumer(stepID StepID) *AttributeEdges {
	if slices.Contains(e.Consumers, stepID) {
		return e
	}

	return &AttributeEdges{
		Providers: e.Providers,
		Consumers: e.Consumers.Append(stepID),
	}
}

func (e *AttributeEdges) removeProvider(stepID StepID) *AttributeEdges {
	if !slices.Contains(e.Providers, stepID) {
		return e
	}

	return &AttributeEdges{
		Providers: e.Providers.Remove(
			func(id StepID) bool { return id == stepID },
		),
		Consumers: e.Consumers,
	}
}

func (e *AttributeEdges) removeConsumer(stepID StepID) *AttributeEdges {
	if !slices.Contains(e.Consumers, stepID) {
		return e
	}

	return &AttributeEdges{
		Providers: e.Providers,
		Consumers: e.Consumers.Remove(
			func(id StepID) bool { return id == stepID },
		),
	}
}

func (e *AttributeEdges) isEmpty() bool {
	return len(e.Providers) == 0 && len(e.Consumers) == 0
}
