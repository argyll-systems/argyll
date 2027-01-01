package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/argyll-systems/argyll/engine/internal/engine/script"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

type (
	stepEval struct {
		through int64
		when    time.Time
		engine  *Engine
		step    *api.Step
		flow    *api.FlowState
		stepID  api.StepID
	}

	optionalDecision struct {
		nextAt   time.Time
		err      error
		values   []*api.AttributeValue
		ready    bool
		fallback bool
	}

	stepInputs struct {
		args    api.Args
		sources api.InputSources
	}
)

var (
	ErrPredicateFalse = errors.New("predicate returned false")
)

// Matcher returns the engine's shared Match Predicate evaluator
func (e *Engine) Matcher(cfg *api.ScriptConfig, value any) (bool, error) {
	comp, err := e.scripts.Compile(script.MatchStep, cfg)
	if err != nil {
		return false, errors.Join(ErrPredicateCompileFailed, err)
	}

	env, err := e.scripts.Get(cfg.Language)
	if err != nil {
		return false, errors.Join(ErrScriptEnvFailed, err)
	}

	res, err := script.Evaluate(env, comp, script.MatchStep, api.Args{script.MatchValue: value})
	if err != nil {
		return false, errors.Join(ErrMatchEvalFailed, err)
	}
	matched, err := script.Bool(res)
	if err != nil {
		return false, errors.Join(ErrMatchEvalFailed, err)
	}
	return matched, nil
}

func (tx *flowTx) prepareStep(sid api.StepID) error {
	fl := tx.Value()

	ex := fl.Executions[sid]
	if !policy.StepPending(ex.Status) {
		return fmt.Errorf("%w: %s (status=%s)", ErrStepAlreadyPending, sid, ex.Status)
	}

	st := fl.Plan.Steps[sid]
	gate, err := tx.matchGate(st, &fl)
	if err != nil {
		return tx.failUnstartedStep(sid, stepInputs{}, err)
	}
	inputs, err := tx.collectStepInputs(st, &fl)
	if err != nil {
		return tx.failUnstartedStep(sid, inputs, err)
	}
	if policy.MatchAllowsStepSkip(gate.Status) {
		return tx.performSkip(sid, policy.RequiredMatchSkipReason, inputs, gate.Unmatched)
	}

	items, err := computeWorkItems(st, inputs.args)
	if err != nil {
		return tx.failUnstartedStep(sid, inputs, err)
	}
	tokens := newTokens(len(items))
	work := map[api.Token]api.Args{}
	for i, args := range items {
		run, err := tx.evaluateStepPredicate(st, inputs.args.Apply(args))
		if err != nil {
			return tx.failUnstartedStep(sid, inputs, err)
		}
		if !run {
			continue
		}
		work[tokens[i]] = args
	}
	if policy.PredicateRejectedAll(items, work) {
		return tx.performSkip(sid, ErrPredicateFalse.Error(), inputs, nil)
	}

	if err := events.Raise(tx.FlowAggregator, api.EventTypeStepStarted,
		api.StepStartedEvent{
			FlowID:    tx.flowID,
			StepID:    sid,
			Inputs:    inputs.args,
			Sources:   inputs.sources,
			WorkItems: work,
		},
	); err != nil {
		return err
	}

	return tx.continueStepWork(sid)
}

func (tx *flowTx) failUnstartedStep(sid api.StepID, inputs stepInputs, err error) error {
	if raiseErr := events.Raise(tx.FlowAggregator, api.EventTypeStepFailed,
		api.StepFailedEvent{
			FlowID:  tx.flowID,
			StepID:  sid,
			Error:   err.Error(),
			Inputs:  inputs.args,
			Sources: inputs.sources,
		},
	); raiseErr != nil {
		return raiseErr
	}

	return tx.advanceFlow()
}

func (tx *flowTx) performSkip(
	sid api.StepID, reason string, inputs stepInputs, unsatisfied []api.Name,
) error {
	if err := events.Raise(tx.FlowAggregator, api.EventTypeStepSkipped,
		api.StepSkippedEvent{
			FlowID:      tx.flowID,
			StepID:      sid,
			Reason:      reason,
			Inputs:      inputs.args,
			Sources:     inputs.sources,
			Unsatisfied: unsatisfied,
		},
	); err != nil {
		return err
	}
	if err := tx.deliverMetrics(tx.Value().Plan.Steps[sid], outcomeSkipped); err != nil {
		return err
	}
	return tx.advanceFlow()
}

func (tx *flowTx) canStartStepAt(
	sid api.StepID, fl *api.FlowState, when time.Time,
) (bool, time.Time) {
	return tx.newStepEval(sid, fl, when).canStart()
}

func (e *Engine) newStepEval(sid api.StepID, fl *api.FlowState, when time.Time) *stepEval {
	return &stepEval{
		through: math.MaxInt64,
		engine:  e,
		flow:    fl,
		stepID:  sid,
		step:    fl.Plan.Steps[sid],
		when:    when,
	}
}

func (e *Engine) evaluateStepPredicate(st *api.Step, inputs api.Args) (bool, error) {
	if st.Predicate == nil {
		return true, nil
	}

	comp, err := e.scripts.Compile(st, st.Predicate)
	if err != nil {
		return false, errors.Join(ErrPredicateCompileFailed, err)
	}

	env, err := e.scripts.Get(st.Predicate.Language)
	if err != nil {
		return false, errors.Join(ErrScriptEnvFailed, err)
	}

	res, err := script.Evaluate(env, comp, st, inputs)
	if err != nil {
		return false, errors.Join(ErrPredicateEvalFailed, err)
	}

	run, err := script.Bool(res)
	if err != nil {
		return false, errors.Join(ErrPredicateEvalFailed, err)
	}
	return run, nil
}

func (tx *flowTx) collectStepInputs(st *api.Step, fl *api.FlowState) (stepInputs, error) {
	inputs := api.Args{}
	sources := api.InputSources{}
	ev := tx.newStepEval(st.ID, fl, tx.Now())
	anchor, err := ev.requiredReadyAt()
	if err != nil {
		return stepInputs{}, err
	}

	for name, attr := range st.Attributes {
		if attr.IsConst() {
			inputs[name] = parseDefaultValue(attr.ConstValue())
			sources[name] = api.InputSource{Type: api.InputSourceConst}
			continue
		}
		if attr.IsFeed() {
			inputs[name] = fl.Plan.FeedValues[attr.FeedID()]
			sources[name] = api.InputSource{Type: api.InputSourceFeed}
			continue
		}
		if !attr.IsConsumer() {
			continue
		}

		var values []*api.AttributeValue
		if attr.IsOptional() {
			dec := ev.optionalDecisionAt(name, attr, anchor)
			switch {
			case dec.err != nil:
				return stepInputs{}, dec.err
			case !dec.ready:
				continue
			case dec.fallback && attr.OptionalDefault() != "":
				sources[name] = api.InputSource{Type: api.InputSourceDefault}
				tx.setStepInput(setStepInputArgs{
					inputs:    inputs,
					step:      st,
					name:      name,
					attribute: attr,
					value:     parseDefaultValue(attr.OptionalDefault()),
				})
				continue
			case dec.fallback:
				continue
			}
			values = dec.values
		} else if values, err = ev.inputValues(name, attr); err != nil {
			return stepInputs{}, err
		}
		val, ok := policy.ResolveInputValue(attr.Collect(), values)
		if !ok {
			continue
		}
		if fl.HasInit(name) {
			sources[name] = api.InputSource{Type: api.InputSourceInit}
		} else {
			sources[name] = api.InputSource{
				Type:  api.InputSourceStep,
				Steps: valueProviders(policy.ResolvedValues(attr.Collect(), values)),
			}
		}
		tx.setStepInput(setStepInputArgs{
			inputs:    inputs,
			step:      st,
			name:      name,
			attribute: attr,
			value:     val,
		})
	}
	return stepInputs{
		args:    inputs,
		sources: sources,
	}, nil
}

type setStepInputArgs struct {
	inputs    api.Args
	step      *api.Step
	name      api.Name
	attribute *api.AttributeSpec
	value     any
}

func (tx *flowTx) setStepInput(args setStepInputArgs) {
	val := tx.mapper.MapInput(args.step, args.name, args.attribute, args.value)
	mapped, _ := args.step.MappedName(args.name)
	args.inputs[mapped] = val
}

func (s *stepEval) canStart() (bool, time.Time) {
	ex := s.flow.Executions[s.stepID]
	if !policy.StepPending(ex.Status) {
		return false, time.Time{}
	}
	if !s.engine.areOutputsNeeded(s.stepID, s.flow, policy.StartGoals(s.flow), s.when) {
		return false, time.Time{}
	}

	// Let preparation record a closed or broken Match gate's outcome
	gate, err := s.engine.matchGate(s.step, s.flow)
	if err != nil || policy.MatchAllowsStepSkip(gate.Status) {
		return true, time.Time{}
	}

	anchor, err := s.requiredReadyAt()
	if err != nil {
		return true, time.Time{}
	}
	if anchor.At.IsZero() {
		return false, time.Time{}
	}

	optReady, nextAt := s.hasOptionalReady(anchor)
	if !optReady {
		return false, nextAt
	}
	return true, time.Time{}
}

func (s *stepEval) hasOptionalReady(anchor api.Position) (bool, time.Time) {
	blocked := false
	var nextAt time.Time

	for name, attr := range s.step.Attributes {
		if !attr.IsOptional() {
			continue
		}
		dec := s.optionalDecisionAt(name, attr, anchor)
		if !dec.ready {
			blocked = true
		}
		if !dec.nextAt.IsZero() &&
			(nextAt.IsZero() || dec.nextAt.Before(nextAt)) {
			nextAt = dec.nextAt
		}
	}

	return !blocked, nextAt
}

func (s *stepEval) hasOptionalDecision(name api.Name, attr *api.AttributeSpec) bool {
	anchor, err := s.requiredReadyAt()
	if err != nil {
		return false
	}
	return s.optionalDecisionAt(name, attr, anchor).ready
}

func (s *stepEval) optionalDecisionAt(
	name api.Name, attr *api.AttributeSpec, anchor api.Position,
) optionalDecision {
	if anchor.At.IsZero() {
		return optionalDecision{}
	}
	values, at, err := policy.CollectWindow(
		anchor.At, attr.OptionalDeadline(), s.valuesAt(name), s.optionalFilter(name, attr, anchor),
	)
	if err != nil {
		return optionalDecision{
			ready: true,
			err:   fmt.Errorf("%w: input %s", err, name),
		}
	}
	if attr.OptionalDeadline() == 0 {
		return s.resolveImmediateOptional(name, attr, values, anchor)
	}
	providers, last := policy.ProvidersAt(s.flow, name, s.through)
	fulfilled := policy.InputFulfilled(attr.Collect(), len(values), providers, s.flow.HasInit(name))
	if fulfilled && policy.FulfilledAt(attr.Collect(), values, last.At).Before(at) {
		return optionalDecision{
			ready:  true,
			values: values,
		}
	}
	if policy.OptionalFallback(attr.Collect(), !at.After(s.when), providers) {
		return optionalDecision{
			ready:    true,
			fallback: true,
			values:   values,
		}
	}
	return optionalDecision{nextAt: at}
}

// optionalFilter tests the candidates that arrived before an optional input's collection policy
// decided it
func (s *stepEval) optionalFilter(
	name api.Name, attr *api.AttributeSpec, anchor api.Position,
) func(*api.AttributeValue) (bool, error) {
	decided := int64(math.MaxInt64)
	decide := func(seq int64) { decided = min(decided, max(anchor.Seq, seq)) }
	if attr.OptionalDeadline() == 0 {
		decide(anchor.Seq)
	}
	collect := attr.Collect()
	if collect == api.InputCollectAll {
		if blocker, ok := policy.BlockingProvider(s.flow, name, collect); ok {
			decide(s.flow.Executions[blocker].Completion.Seq)
		}
	}
	return func(value *api.AttributeValue) (bool, error) {
		// Init values have no producing execution, so their sequence is zero
		at := s.flow.Executions[value.Step].Completion
		if !at.Within(decided) {
			return false, nil
		}
		ok, err := s.matches(attr, value)
		if ok && collect == api.InputCollectFirst {
			decide(at.Seq)
		}
		return ok, err
	}
}

func (s *stepEval) matches(attr *api.AttributeSpec, value *api.AttributeValue) (bool, error) {
	if !policy.InputHasMatch(attr) {
		return true, nil
	}
	return s.engine.Matcher(attr.Match, value.Value)
}

func (s *stepEval) resolveImmediateOptional(
	name api.Name, attr *api.AttributeSpec, values []*api.AttributeValue, anchor api.Position,
) optionalDecision {
	providers, _ := policy.ProvidersAt(s.flow, name, anchor.Seq)
	return optionalDecision{
		ready: true,
		fallback: !policy.InputFulfilled(
			attr.Collect(), len(values), providers, s.flow.HasInit(name),
		),
		values: values,
	}
}

func (s *stepEval) usedProviders() ([]api.StepID, error) {
	ex := s.flow.Executions[s.stepID]
	var res []api.StepID
	if policy.StepPrunedByRequiredMatch(ex.Status, ex.Error) {
		for _, name := range ex.Unsatisfied {
			res = append(res, valueProviders(s.valuesAt(name))...)
		}
		return res, nil
	}
	rejected := ex.Status == api.StepSkipped && ex.Error == ErrPredicateFalse.Error()
	if ex.Start.At.IsZero() && !rejected {
		return nil, nil
	}

	var anchor api.Position
	for name, attr := range s.step.Attributes {
		if !attr.IsConsumer() {
			continue
		}
		var err error
		if attr.IsOptional() && anchor.At.IsZero() {
			anchor, err = s.requiredReadyAt()
		}
		if err != nil {
			return nil, err
		}
		used, err := s.usedInputProviders(name, attr, anchor)
		if err != nil {
			return nil, err
		}
		res = append(res, used...)
	}
	return res, nil
}

func (s *stepEval) usedInputProviders(
	name api.Name, attr *api.AttributeSpec, anchor api.Position,
) ([]api.StepID, error) {
	var dec optionalDecision
	if attr.IsOptional() {
		dec = s.optionalDecisionAt(name, attr, anchor)
	} else {
		dec.values, dec.err = s.inputValues(name, attr)
	}
	if dec.err != nil {
		return nil, dec.err
	}

	if dec.fallback {
		return nil, nil
	}
	return valueProviders(policy.ResolvedValues(attr.Collect(), dec.values)), nil
}

// requiredReadyAt returns when the required inputs became satisfied, or zero while any is
// unsatisfied. collect:first counts from its first value
func (s *stepEval) requiredReadyAt() (api.Position, error) {
	res := api.Position{At: s.flow.CreatedAt}
	for name, attr := range s.step.Attributes {
		if !attr.IsRequired() {
			continue
		}
		providers, last := policy.ProvidersAt(s.flow, name, s.through)
		if policy.InputWaiting(attr.Collect(), providers) {
			return api.Position{}, nil
		}
		values, err := s.inputValues(name, attr)
		if err != nil {
			return api.Position{}, err
		}
		if !policy.InputFulfilled(attr.Collect(), len(values), providers, s.flow.HasInit(name)) {
			return api.Position{}, nil
		}
		at := policy.RequiredCompletion(attr.Collect(), values, last, s.flow.Executions)
		res = res.Latest(at)
	}
	return res, nil
}

func (s *stepEval) inputValues(
	name api.Name, attr *api.AttributeSpec,
) ([]*api.AttributeValue, error) {
	values := s.valuesAt(name)
	matched, _, err := policy.MatchCandidateValues(attr, values, s.engine.Matcher)
	return matched, err
}

func (s *stepEval) valuesAt(name api.Name) []*api.AttributeValue {
	values := s.flow.AttributeValues(name)
	for i, v := range values {
		if !s.flow.Executions[v.Step].Completion.Within(s.through) {
			return values[:i]
		}
	}
	return values
}

func valueProviders(values []*api.AttributeValue) []api.StepID {
	res := make([]api.StepID, 0, len(values))
	for _, value := range values {
		if value.Step != "" {
			res = append(res, value.Step)
		}
	}
	return res
}

func parseDefaultValue(value string) any {
	var result any
	if err := json.Unmarshal([]byte(value), &result); err != nil {
		return nil
	}
	return result
}
