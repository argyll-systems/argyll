# Execution algorithm

This describes how Argyll plans and runs a Flow. Pseudocode covers the decisions and their order. Links lead to the code for the mechanics. The implementation is in `engine/internal/engine`, `engine/pkg/policy`, `engine/pkg/plan`, and `engine/pkg/step/builtins`.

## Notation and state

`EMIT` raises an event and immediately applies its reducer, so `STATE` is new after every emission. `AFTER_COMMIT` registers an external action that runs once the transaction commits. An error aborts the transaction unless the pseudocode handles it.

```text
Flow:
    plan (including its init), attributes, executions, metadata, tags
    status = ACTIVE | COMPLETED | FAILED
    createdAt, completedAt, deactivatedAt, error

Step execution:
    status = PENDING | ACTIVE | COMPLETED | FAILED | SKIPPED
    start, completion: Position
    frozen inputs and their sources, retained outputs, work items, error,
    unsatisfied inputs

Work item:
    token, per-item inputs, outputs, usage, callback hashes
    status = PENDING | ACTIVE | SUCCEEDED | FAILED | NOT_COMPLETED
           | COMPENSATING | COMP_PENDING | COMPENSATED | COMP_FAILED
    startedAt, completedAt, retryCount, nextRetryAt, error, discarded

Attribute value:
    value, producing step (none for an init value), SetAt

Position:
    At  = timestamp of the event
    Seq = sequence of that event within its flow

LATEST(a, b): b IF b.Seq > a.Seq ELSE a

Work transitions:
    PENDING       -> ACTIVE | SUCCEEDED | FAILED
    ACTIVE        -> SUCCEEDED | FAILED | NOT_COMPLETED
    NOT_COMPLETED -> PENDING | SUCCEEDED | FAILED
    SUCCEEDED     -> COMPENSATING
    COMPENSATING  -> COMP_PENDING | COMPENSATED | COMP_FAILED
    COMP_PENDING  -> COMPENSATING | COMPENSATED | COMP_FAILED
```

COMPLETED, FAILED, and SKIPPED Steps are terminal, as are COMPLETED and FAILED Flows. Sequences order events within a Flow, and timestamps measure elapsed time. Init values and the flow-start anchor use sequence zero.

## Transactions and events

A transaction joins every aggregate it touches, stages their events, and commits them atomically with any scheduled tasks. A version conflict reruns the whole command against fresh state, up to a configured limit. Each attempt reads the clock once as `tx.now`, which stamps all its events and drives all its decisions. `AFTER_COMMIT` actions run only for the attempt that commits.

Reducers in [flow.go](../engine/pkg/events/flow.go) record what each event carries. These effects matter to the algorithm:

- `flow_started` creates a PENDING execution for each planned Step, records every init name, and appends each init value.
- `step_started` freezes the Step's inputs and creates its PENDING Work Items.
- `step_started` sets `start`, and `step_completed`, `step_failed`, and `step_skipped` set `completion`, each to its event's position.
- `attribute_set` appends a value, so values keep their arrival order.
- `work_started` and `comp_started` restart the attempt clock and add the attempt's callback hash.
- `work_succeeded`, `work_failed`, and `work_not_completed` add the attempt's usage to the Work Item. `child_usage_updated` replaces it.
- When applying `work_succeeded` for an invocation with a callback, the reducer sets `discarded` if handling is standard and the Step or Flow was already terminal. This decision follows event order and survives replay, clock changes, and later sibling failures.
- `work_retry_scheduled` and `comp_retry_scheduled` set the incremented `retryCount` and `nextRetryAt`. A result that settles the item before that retry starts restores the earlier `retryCount` and clears `nextRetryAt`.
- A success clears the item's error, and a failure replaces it.

Flow transactions advance execution. WebSocket publication notifies subscribers after commit.

## Planning

Sources: [plan.go](../engine/pkg/plan/plan.go), [feeds.go](../engine/pkg/plan/feeds.go), [collect.go](../engine/pkg/policy/collect.go), [match.go](../engine/pkg/policy/match.go).

An init key is a declaration of intent. Its presence states that the listed values, possibly none, are the resolved values for that name, and freezes the name for the Flow. Its absence leaves the name to providers. A placeholder is a name a parent Step is guaranteed to pass to its child Flow. It counts as declared, and its value arrives when the child starts.

```text
CREATE_PLAN(request):
    select catalog steps in the requested space, or all steps
    require valid, nonempty goal sets and existing goal step IDs
    declared := init names and placeholder names
    reachable := steps the goals reach through the providers of their inputs
    SNAPSHOT_FEED every Feed a reachable step reads

    available := declared
    REPEAT until no progress:
        FOR each reachable step with an unclosed gate and every required FIRST, LAST,
            ALL, and SOME input available:
                mark the step satisfiable and its output names available

    FOR each goal set, including ELSE sets, with fresh visit marks:
        FOR each goal in the set: COLLECT_PLAN_STEP(goal)

    record included steps, init, and external required inputs
    build provider edges from included steps with unclosed gates, for undeclared names
    build consumer edges for inputs that are declared or have a provider edge
    classify visited and reported steps that are not included
        as blocked, satisfied, or missing
    copy the catalog schema of every attribute name the included steps declare
    record the snapshot of every Feed an included step reads
    record each Feed that included steps contribute to, with those steps as sources

    FOR each included step with child goals and an unclosed gate, in step ID order:
        reject recursive nesting through an ancestor step
        select the child's configured space, or keep this plan's steps when it has none
        CHILD_INIT(step)
        recursively build and attach the child's plan, sharing Feed snapshots

COLLECT_PLAN_STEP(step):
    IF already visited: RETURN
    mark visited
    IF the step has outputs and all are declared: RETURN

    include step
    gate := PLANNING_GATE(step)
    IF gate is UNMATCHED:
        record its declared, match-gated required inputs as externally required
        RETURN, since a closed step skips and needs no other input

    FOR each required or optional input:
        external := input is required AND
            (gate is MATCHED or NOT_GATED OR the input is match-gated)
        IF the input is declared:
            report providers whose outputs are all declared for exclusion
            IF external: record the input as externally required
            CONTINUE

        providers := catalog providers for the input
        report providers with a closed gate as blocked, and remove them
        selected := satisfiable providers
        IF collect is ALL and selected omits any provider:
            selected := none
        ELSE:
            report omitted providers for exclusion
            FOR each selected provider: COLLECT_PLAN_STEP(provider)
        IF selected is empty AND external AND collect is not ANY:
            record the input as externally required

PLANNING_GATE(step):
    evaluate MATCH_STATUS once per step and plan for each match-gated input, where
        an init-declared name has its init values as candidates and is complete
        a feed input has its snapshot as the only candidate and is complete once read
        a placeholder or undeclared name has no candidates and is incomplete
    IF any evaluation fails: RETURN UNKNOWN
    RETURN UNMATCHED if any is, otherwise UNKNOWN if any is,
        otherwise MATCHED if any is, otherwise NOT_GATED

CHILD_INIT(step), under each input's mapped name:
    const and feed inputs become init values
    required inputs and optional inputs with defaults become placeholders

SNAPSHOT_FEED(feed):
    read the Feed once for the whole plan tree, keeping its value or error
    an error fails planning when the plan needs the value
```

A closed gate means `PLANNING_GATE` returned UNMATCHED. A closed Step would only skip, so the planner selects its alternatives, or records the input as externally required when none remain. A Goal Step with a closed gate stays in the plan, where it skips.

A plan's required list names every external required input. Subtract the names declared in `init` to find the inputs still needed. The preview planner uses the same traversal, and falls back to all of an input's providers when none are satisfiable.

An Attribute name accepts any JSON value until the catalog registers a JSON Schema for it. A Flow keeps the Schemas its plan copied. The engine checks Schemas when Steps, Schemas, and supplied plans arrive, against const values and optional defaults, and passes runtime values through. It also checks that typed inputs fit the shape each Argyll Expression needs, as argex infers it. Each input takes its Schema's shape under its Collection Policy: an array for `all`, `some`, and `any`, one item at a time under `for_each`, possibly absent when optional, and any value after an input Selector. A `match` script reads one candidate value. A Script Step's result shape must satisfy the Schema of each output it produces. Lua Script Steps, Metric Selectors, Feed Folds, and Space Selectors stay untyped.

## Starting a Flow

Sources: [flow-start.go](../engine/internal/engine/flow-start.go), [validate.go](../engine/pkg/plan/validate.go).

```text
START_FLOW(request):
    IF flow request.id exists: RETURN success if its goal sets and init match the request,
        otherwise flow-already-exists
    plan := CREATE_PLAN(request)
    TRANSACT:
        IF another start won: repeat the check above
        BEGIN_PLAN(request.id, plan, request.tags)

BEGIN_PLAN(id, plan, options):
    IF flow id exists: RETURN success if its plan equals plan, otherwise flow-already-exists
    validate parent metadata
    require plan.init to declare every name in plan.required
    EMIT flow_started(plan, metadata, tags)
    ADVANCE_FLOW()
```

Goal-based starts compare Goals and init, so concurrent requests share the winning Flow even when their Feed snapshots differ. Each Flow checks required inputs when it starts, since a child receives its runtime values at dispatch. A child runs its saved plan. Values that arrive only at runtime, such as an optional parent input without a default, join that plan's init and satisfy collection like any declared name, while the Goals and Steps the planner excluded stay as planned.

`POST /engine/flows/plan` accepts a complete plan tree, including Steps outside the catalog. The handler calls `ValidatePlan` on the tree, then `StartPlan`, which enters `BEGIN_PLAN` directly. Validation checks each plan's structure, cycles, Schemas, Steps, and Feed Folds, and its wiring under the same match and collection rules as the planner. A child plan must match its parent Step's Goals, and may be absent when that Step's gate is closed. Embedded applications call `ValidatePlan` for plans from other sources, since `StartPlan` trusts its caller.

## Collect policy and Match gates

Sources: [collect.go](../engine/pkg/policy/collect.go), [match.go](../engine/pkg/policy/match.go), [providers.go](../engine/pkg/policy/providers.go).

A Match Predicate filters an input's candidate values and keeps their arrival order. On a Feed input, or a required input under `first`, `last`, `all`, or `some`, it also gates the Step, and the input is match-gated. An optional or `any` input accepts having no matches, so its Match Predicate only filters.

```text
INPUT_VALUES(input):
    RETURN recorded values, filtered by the input's match predicate if it has one

PROVIDERS(name, cutoff = INFINITY):
    a name init declares has no planned providers here
    a provider is terminal when its step is terminal with completion.Seq <= cutoff
    terminal     := every planned provider is terminal
    collectable  := init declares the name or the plan has edges for it, and every
                    terminal provider COMPLETED and recorded a value
    allSucceeded := terminal AND every provider COMPLETED and recorded a value
    last         := latest completion among terminal providers,
                    or Position(STATE.createdAt, 0) with no planned providers

INPUT_FULFILLED(mode, name, values, providers):
    FIRST:       values is nonempty
    LAST | SOME: values is nonempty AND providers.terminal
    ALL:         (values is nonempty OR init declares name) AND providers.allSucceeded
    ANY:         providers.terminal

RESOLVE_VALUE(mode, values):
    FIRST:     first value, or OMIT when empty
    LAST:      last value, or OMIT when empty
    SOME:      array of values in arrival order, or OMIT when empty
    ALL | ANY: array of values in arrival order, possibly empty

MATCH_STATUS(input, candidates, providers):
    matched, unmatched := evaluate the predicate against all candidates
    ANY:   RETURN NOT_GATED
    ALL:   UNMATCHED if any unmatched
    FIRST: MATCHED if any matched
    otherwise, IF NOT providers.terminal: RETURN UNKNOWN
    LAST | SOME: MATCHED if any matched, otherwise UNMATCHED
    ALL:   MATCHED if any matched AND providers.allSucceeded, otherwise UNMATCHED
    FIRST: UNMATCHED

GATE_WAITING(input):
    FIRST: no value matches AND NOT providers.terminal
    ALL:   NOT providers.terminal AND providers.collectable
    otherwise: NOT providers.terminal

CLOSED_MATCH_INPUTS(step):
    FOR each required or feed input with a match predicate, in name order:
        IF MATCH_STATUS fails: RETURN the error, naming the input
        IF NOT GATE_WAITING: collect the input if its status is UNMATCHED
            // ALL counts its providers as terminal here
```

A Feed input's gate tests the one value the plan captured, so the planner decides it. An evaluation error takes precedence over gate decisions, including the decision to wait for more providers. The planner keeps every candidate and the Step fails with the error at runtime. Once a closed gate has skipped its Step, later candidates leave that outcome alone, even ones whose evaluation would fail.

While a gate waits for providers, the engine can check just the candidates from the current advance for errors. It includes every candidate tied at the same timestamp. A fallback Goal can become active after its candidates arrive, so Flows with fallbacks check all candidates. The engine also checks all candidates for `first` and for the final decision.

An empty init list has these results:

| Input | `first`, `last`, `some` | `all` | `any` |
| --- | --- | --- | --- |
| Required | Step fails | empty list | empty list |
| Required with match | Step skips | Step skips | empty list |
| Optional | default or omitted | empty list | empty list |

With a nonempty init list, an `any` input and an optional `all` input resolve to the values their Match Predicate accepts, possibly none. `some` collects one or more values and `any` collects zero or more. A Step Predicate states any other count, such as `length(signals) >= 3`.

A `for_each` input requires `collect: all`, `collect: some`, or `collect: any`, and Step preparation fans its list out into one Work Item per element.

## Required readiness and optional windows

Sources: [step-start.go](../engine/internal/engine/step-start.go), [step-continue.go](../engine/internal/engine/step-continue.go).

The latest event that completed a Step's required inputs is its anchor. Every optional input's window opens there.

```text
REQUIRED_READY_AT(step):
    anchor := Position(STATE.createdAt, 0)
    FOR each required input:
        IF NOT INPUT_FULFILLED: RETURN NOT_READY
        IF collect is FIRST: at := completion of the step that produced the first of
            INPUT_VALUES(input), or sequence zero for an init value
        ELSE: at := last from PROVIDERS(input.name)
        anchor := LATEST(anchor, at)
    RETURN anchor

COLLECT_WINDOW(input, anchor):
    deadline := anchor.At + input.deadline
    decided := INFINITY
    IF input.deadline = 0: decided := anchor.Seq
    IF collect is ALL: decided := completion.Seq of the first provider that finished
        without a value, or anchor.Seq if later
    FOR each recorded value in arrival order:
        IF input.deadline > 0 AND value.SetAt >= deadline: BREAK
        IF its producing step completed after decided: CONTINUE
        IF input has a match predicate:
            IF it fails: RETURN ERROR naming the input
            IF it rejects value: CONTINUE
        accept value
        deadline := MAX(deadline, value.SetAt + input.deadline)
        IF collect is FIRST: decided := its producing step's completion.Seq,
            or anchor.Seq if later
    RETURN accepted, deadline

OPTIONAL_DECISION(step, input, anchor, now):
    IF anchor is NOT_READY: RETURN WAIT
    accepted, deadline := COLLECT_WINDOW(input, anchor), or RETURN its ERROR

    IF input.deadline = 0:
        providers := PROVIDERS(input.name, anchor.Seq)
        RETURN USE(accepted) if INPUT_FULFILLED, otherwise FALLBACK

    providers := PROVIDERS(input.name)
    IF INPUT_FULFILLED and it became fulfilled before deadline: RETURN USE(accepted)
    IF providers.terminal OR now >= deadline: RETURN FALLBACK
    IF collect is ALL AND NOT providers.collectable: RETURN FALLBACK
    RETURN WAIT_UNTIL(deadline)
```

An input becomes fulfilled at the first accepted value for `first`, and at the later of the last accepted value and the last provider completion for the other modes.

FALLBACK uses the configured JSON default, or omits the input when it has none. Partial results are discarded. An `any` input whose providers all finish before the deadline is fulfilled, so it resolves to an empty list when they supplied no accepted value. USE, FALLBACK, and ERROR all count as decided, so the Step starts, and preparation fails it on an ERROR.

Each accepted value arriving while the window is open extends it. A zero deadline freezes collection at the anchor. A value that arrives once the input is decided is never tested, so it cannot change the decision or fail the Step, even while another optional input keeps the Step waiting. For example, a `collect: any` FALLBACK stays in place when Argyll later skips an unneeded provider.

## Goals and output demand

Sources: [flow-state.go](../engine/internal/engine/flow-state.go), [goals.go](../engine/pkg/policy/goals.go).

```text
GOAL_SET_FAILED(goals):
    any goal is FAILED, or a required match skipped every goal

ACTIVE_GOALS():
    first goal set in the ordered ELSE chain without GOAL_SET_FAILED, or NONE

KEPT_GOALS():
    IF ACTIVE_GOALS() is NONE: RETURN all goals from all sets
    IF the active set is complete: RETURN its goals
    RETURN its goals and those of its remaining ELSE sets

GOAL_SCOPE(goals):
    goals and every step reached backwards through their inputs' planned providers

CAN_STEP_COMPLETE(step):
    IF the plan excludes step as satisfied: RETURN TRUE
    IF step is terminal: RETURN step is COMPLETED
    IF CLOSED_MATCH_INPUTS(step) fails or is nonempty: RETURN TRUE
        // Preparation records the skip or the failure
    IF any match-gated input is GATE_WAITING: RETURN TRUE
    FOR each required input:
        IF INPUT_VALUES fails: RETURN TRUE
        supplied := INPUT_VALUES is nonempty OR HAS_PROVIDER(input.name)
        declared := init declares input.name
        FIRST | LAST | SOME: require supplied
        ALL: require PROVIDERS(input.name).collectable AND (declared OR supplied)
        ANY: no requirement
    RETURN whether every requirement held

HAS_PROVIDER(name):
    IF init declares name: RETURN FALSE
    RETURN any provider COMPLETED and retained name,
        or is nonterminal and CAN_STEP_COMPLETE

FLOW_FAILED():
    every goal set satisfies GOAL_SET_FAILED, or has a goal that is not SKIPPED
        and fails CAN_STEP_COMPLETE

NEEDS_OUTPUT(name, scope):
    RETURN FALSE if init declares name
    RETURN TRUE if any planned consumer of name in scope:
        is PENDING, with CLOSED_MATCH_INPUTS empty and without error
        reads name through an input that is required or still undecided
        has a match predicate that evaluates without error
        for collect:ALL, has PROVIDERS(name).collectable
        for collect:FIRST, has no value yet

OUTPUTS_NEEDED(step, goals):
    step is in goals, or any output or metric satisfies
        NEEDS_OUTPUT(name, GOAL_SCOPE(goals))
```

Demand is shared across consumers: one decided optional input leaves the demand of every other pending consumer in place. When a Step that runs for other reasons also outputs a declared name, that output is discarded.

## Advancing a Flow

Source: [flow-continue.go](../engine/internal/engine/flow-continue.go).

Every path that changes Flow state ends here, inside the same transaction.

```text
ADVANCE_FLOW():
    SETTLE_PENDING()
    CHECK_TERMINAL()
    START_READY_PENDING_STEPS()
    COMPENSATE_FLOW()
    SCHEDULE_OPTIONAL_TIMEOUTS()

SETTLE_PENDING():
    REPEAT until neither applies:
        IF any PENDING step, in step ID order, fails CAN_STEP_COMPLETE:
            EMIT step_failed(required input unavailable, or the input error)
        ELSE FOR each PENDING step that fails OUTPUTS_NEEDED(step, KEPT_GOALS()):
            EMIT step_skipped("outputs not needed")
                // One snapshot decides them all, so a skipped provider fails none of them

CAN_START(step):
    IF step is not PENDING: RETURN FALSE
    IF NOT OUTPUTS_NEEDED(step, ACTIVE_GOALS()): RETURN FALSE
    IF CLOSED_MATCH_INPUTS or REQUIRED_READY_AT fails: RETURN TRUE
    IF CLOSED_MATCH_INPUTS is nonempty: RETURN TRUE
        // Preparation records the skip or the failure
    RETURN REQUIRED_READY_AT is ready AND every optional input is decided

START_READY_PENDING_STEPS():
    REPEAT until no step starts:
        FOR each step, in step ID order:
            IF flow is terminal: RETURN
            IF CAN_START(step): PREPARE_STEP(step)
                // A step that settles at once can change the active goals
```

Failing every unreachable Step before each skip keeps the outcome independent of iteration order.

## Preparing a Step

Sources: [step-start.go](../engine/internal/engine/step-start.go), [work-items.go](../engine/internal/engine/work-items.go).

```text
PREPARE_STEP(step):
    closed := CLOSED_MATCH_INPUTS(step)
    inputs := COLLECT_STEP_INPUTS(step)
    IF either failed: FAIL(error)
    IF closed is nonempty: SKIP(required match, inputs, closed)

    items := COMPUTE_WORK_ITEMS(step, inputs)
    IF it failed: FAIL(error, inputs)
    FOR each item:
        evaluate the step predicate on inputs overlaid with the item's inputs
        IF it fails: FAIL(predicate error, inputs)
        keep the item under a fresh work token, ascending in item order, if the
            predicate is TRUE
    IF there were items and none were kept: SKIP(predicate false, inputs)
    EMIT step_started(inputs, kept items)
    CONTINUE_STEP_WORK(step)

    where FAIL(...) is EMIT step_failed, ADVANCE_FLOW, and RETURN
      and SKIP(...) is EMIT step_skipped, DELIVER_METRICS(step, SKIPPED),
          ADVANCE_FLOW, and RETURN

COLLECT_STEP_INPUTS(step):
    const:    its parsed JSON constant
    feed:     the value the plan captured
    required: RESOLVE_VALUE over INPUT_VALUES
    optional: RESOLVE_VALUE over the values of a USE decision, the default on FALLBACK,
              the error on ERROR, or OMIT while waiting
    map each required and optional value, keeping the original if its mapping fails
    store each value under its handler argument name, except those that resolve to OMIT
    record each stored value's source under its attribute name:
        const, feed, or default when one of those supplied it
        init when the flow's init declares the attribute
        step otherwise, with the producing steps of the values RESOLVE_VALUE used

COMPUTE_WORK_ITEMS(step, inputs):
    arrays := array values of for_each inputs
    IF arrays is empty: RETURN one item with no overrides
    IF any array is empty: RETURN no items
    IF the Cartesian product exceeds 10,000 items: RETURN an error
    RETURN the product as per-item input overrides, in array order with the first input
        by name varying slowest
```

`step_started`, `step_failed`, and `step_skipped` carry the sources beside the inputs.

A Step with zero Work Items completes immediately. `step_started` freezes the inputs and accepted items, and dispatch, retries, and recovery all use them as recorded.

## Work dispatch

Sources: [work-start.go](../engine/internal/engine/work-start.go), [step-dispatch.go](../engine/internal/engine/step-dispatch.go), [builtins](../engine/pkg/step/builtins).

```text
CONTINUE_STEP_WORK(step):
    IF START_STEP_WORK(step) is HELD:
        EMIT dispatch_deferred
        schedule a dispatch wakeup after the local dispatch backoff

START_STEP_WORK(step):
    canDispatch := step is a nested flow or a Script Step, or its local health is not UNHEALTHY
    FOR each work token in sorted order:
        IF item is not PENDING or its nextRetryAt > tx.now: CONTINUE
        IF step is no longer ACTIVE or its active items reach its parallelism
            (default 1): BREAK
        IF MEMO_LOOKUP finds outputs: EMIT work_succeeded(memoized outputs)
        ELSE IF canDispatch: START_WORK_ITEM(step, item)
        ELSE: hold the item and CONTINUE
        IF item is now FAILED: BREAK
    AFTER_COMMIT invoke the items it started whose handler is not inline, concurrently
    IF step is ACTIVE, and any item finished above or step has no work items:
        SETTLE_STEP(step)
            // Continues the step, so it also answers for the held items
    ELSE IF any item was held: RETURN HELD

START_WORK_ITEM(step, item):
    EMIT work_started(token, inputs, hash of a fresh callback secret for an Agent
        or async HTTP step)
    IF step's handler is inline, as for a Script Step: run it and record any result it
        reports in this transaction
    IF item is still ACTIVE: schedule the attempt deadline, if the item has one
    IF step is a nested flow: START_CHILD_FLOW(step, item)

ON_DISPATCH_WAKEUP(step):
    IF flow is missing, terminal, or deactivated, or step is not ACTIVE: RETURN
    IF START_STEP_WORK(step) is HELD: ask the scheduler to retry this delivery
```

Handlers add the Step's meta Attributes to its inputs. A synchronous handler completes the Work Item with its response. Agent and async HTTP handlers send a callback URL carrying the attempt's secret, and the item waits for that callback or its deadline. Outputs with no JSON form count as a failure. After commit, the engine counts runs and failures on this node for each Script's Resource, and the Script handler judges health from those counts. Memo hits do not count. The engine halves both counts at 20 runs, keeping fractional failures. The Step is unhealthy while it has at least 10 counted runs and more than 20% failed. A restarted node, or a Resource used again after its last Step is removed, starts counting again. This health is informational, so a Script Step keeps running and can recover.

Each node checks the current catalog every 30 seconds. A handler names the Resource a Step's health belongs to, and all health is kept by that Resource's ID. A Service uses its configured health URL and an Agent uses its worker on that node, checked at the worker's `/health` URL. A Script, or a Service without a health URL, uses a URN containing the hash of its behavior. Steps with the same Resource ID share one health. `CheckStepHealth` checks each distinct Resource once per pass, all at the same time, with a three-second timeout per GET. An Agent's worker and a Service are separate Resources even at the same URL, and worker checks use no Service credentials. A missing worker, transport error or HTTP status of 400 or higher means unhealthy. An embedded engine calls `CheckStepHealth` itself.

The latest results stay in memory on that node. Dispatch looks up the Step in the saved plan, including retries and compensation, and unknown health does not hold work. A direct report from `UpdateStepHealth` applies to every Step sharing the Resource until its next check or the next time its handler judges it.

The node publishes `step_health_changed` for each registered Step whose status or error changes. A Script run can change that report immediately after commit. Resource checks and Script counts produce no separate events. Registering a Step or changing its Resource publishes what this node already knows of that Resource, or unknown until the next pass checks it, and resets the Step's health on other nodes. Any other edit keeps its health.

On a Step update or removal, each node drops local reports and Script run counts for Resources the catalog no longer uses. Steps that still share a Resource keep its history.

A retryable handler error calls `RETRY_WORK`, or `RETRY_COMPENSATION` for a compensator. A stale settlement is ignored. Every other handler error is permanent, and calls `FAIL_WORK` or `SETTLE_COMPENSATION`.

### Callbacks

Sources: [callback.go](../engine/pkg/step/builtins/callback.go), [webhooks.go](../engine/cmd/argyll/internal/server/webhooks.go).

A callback names its Flow, Step, and work token, and its secret must match a hash recorded for the same phase, invocation or compensation. Any earlier attempt in that phase can still complete or permanently fail the item, while a retryable failure counts only for the attempt in progress. The engine rejects a callback that names an unknown Flow, execution, Work Item, or secret.

An invocation callback reports outputs, which complete the item, or a problem, which retries the item when it is retryable and fails it otherwise. Agent callbacks also report usage. A compensation callback completes the compensation, or fails it with the reported problem.

The engine rejects a reported success if the item failed or its result was discarded. The reporting system must undo its work idempotently. An accepted success stays accepted on redelivery, even if a sibling later fails. A discarded success stays rejected. Other stale invocation reports are acknowledged as duplicates.

## Work settlement and retained outputs

Sources: [work-stop.go](../engine/internal/engine/work-stop.go), [step-stop.go](../engine/internal/engine/step-stop.go), [work-memo.go](../engine/internal/engine/work-memo.go).

Every settlement validates its work transition. The engine counts usage reported by an attempt in progress, including failed attempts. A late result can still settle the item after its attempt ends, and the usage it reports is left out.

```text
COMPLETE_WORK(step, token, attempt, outputs, usage):
    counted := COUNTED_USAGE(step, token, attempt, usage)
    EMIT work_succeeded(token, outputs, counted)
    IF outputs have no JSON form: FAIL_WORK with the encoding error and RETURN
        // The event is not recorded
    record outputs for memoization
    SETTLE_STEP(step)

FAIL_WORK(step, token, attempt, error, usage):
    counted := COUNTED_USAGE(step, token, attempt, usage)
    EMIT work_failed(token, error, counted)
    SETTLE_STEP(step)

COUNTED_USAGE(step, token, attempt, usage):
    RETURN usage IF item is ACTIVE and attempt is its current attempt, otherwise none

RETRY_WORK(step, token, attempt, error, usage):
    IF attempt is not the item's current attempt: RETURN as a duplicate
    EMIT work_not_completed(token, error, usage)
    IF flow is terminal: MAYBE_DEACTIVATE() and RETURN
    IF step is not ACTIVE: FAIL_ABANDONED_WORK(), COMPENSATE_FLOW(), and RETURN
    SCHEDULE_RETRY(step, token)
    SETTLE_STEP(step)

SETTLE_STEP(step):
    settled := step is ACTIVE AND CHECK_STEP_COMPLETION(step)
    IF step is FAILED: START_STEP_COMPENSATIONS(step)
    IF flow is terminal: MAYBE_DEACTIVATE()
    ELSE IF settled: ADVANCE_FLOW()
    ELSE IF step is ACTIVE: CONTINUE_STEP_WORK(step)
    ELSE: COMPENSATE_FLOW()

CHECK_STEP_COMPLETION(step):
    IF any work item is FAILED:
        EMIT step_failed(its error)
        DELIVER_METRICS(step, FAILED)
        RETURN TRUE
    IF any item is PENDING, ACTIVE, or NOT_COMPLETED: RETURN FALSE
    outputs := COLLECT_STEP_OUTPUTS(step)
    metrics := STEP_METRICS(step, COMPLETED)
    retained := RETAINED(step, outputs with metrics)
    FOR each retained value: EMIT attribute_set(step, name, value)
    EMIT step_completed(retained, duration)
    FOLD_COMPLETED_FEEDS(step, outputs, metrics)
    RETURN TRUE

RETAINED(step, values):
    IF step is in KEPT_GOALS(): RETURN values whose names init leaves undeclared
    RETURN values satisfying NEEDS_OUTPUT(name, GOAL_SCOPE(KEPT_GOALS()))

COLLECT_STEP_OUTPUTS(step):
    exclude discarded results
    no SUCCEEDED items:   RETURN no outputs
    step has one item:    raw := its outputs
    step has several:     raw[name] := array of objects in work token order, each holding one
                          SUCCEEDED item's output and its for_each argument values
    map declared outputs from raw, omitting absent outputs and failed mappings
```

`work_succeeded` preserves raw outputs in work history. `RETAINED` selects the values to publish as Flow Attributes. For example, a late value for an optional input that already took its default stays in work history unless a retained Goal or another consumer needs it.

An active item can succeed after its Step or Flow ends. The engine records the raw result and counts usage only for the current active attempt. Terminal reports must identify an attempt that started, including reports made through the embedded API. It compensates work with compensated handling and caches memoized results as usual. For a discarded callback result, the engine keeps the raw outputs in work history and returns the rejection to the reporting system. Step outputs and Feed Folds use accepted results. When retries are exhausted, the engine fails the item before releasing its providers. A subsequent success for that failed item receives a rejection regardless of handling.

### Memoization

Memoization applies to Steps with `memoized` handling. A memoized result is the pending `memo_expired` task for a key made of the Step hash and a hash of the item's inputs and declared metadata inputs. An Agent Step adds its name, description, and declared Schemas. A Flow Step adds its saved child plan, including nested plans and captured Feed values. The key also includes the declared metadata inputs for every Step in the child plan, with the values carried by its own Flow. Work that declares `flow_id` or `work_token` therefore never shares a result, while the callback address an attempt receives in `webhook_url` stays out of the key. The task carries the raw outputs, and `MEMO_LOOKUP` reads it inside the current transaction. The first recorded success wins, because the commit is checked against the task the transaction read. Its delivery at the memo TTL removes it. The TTL is the Step's `work_config.memo_ttl`, defaulted from the engine's `MEMO_TTL`.

## Retries, deadlines, and scheduled tasks

Sources: [retry.go](../engine/pkg/policy/retry.go), [work-continue.go](../engine/internal/engine/work-continue.go), [work-deadline.go](../engine/internal/engine/work-deadline.go), [schedule-event.go](../engine/internal/engine/schedule-event.go).

A Step's nonzero retry settings override the engine defaults. Negative `max_retries` retries without limit. The delay is `init_backoff` when fixed, `init_backoff * (retryCount + 1)` when linear, and `init_backoff * 2 ^ retryCount` when exponential, capped at `max_backoff`. An unknown backoff type uses the fixed delay. Invocation and compensation share these settings and the item's `retryCount`. Registration and engine startup reject a timeout, backoff, or memo TTL above 100 years.

```text
SCHEDULE_RETRY(step, token):
    IF retries remain:
        EMIT work_retry_scheduled(token, retryCount + 1, at)
        schedule the retry task at at
    ELSE:
        EMIT work_failed(token, last error)

ON_RETRY_WAKEUP(step, token):
    IF flow is missing or terminal, step is not ACTIVE, or item is not PENDING: RETURN
    IF nextRetryAt > tx.now: re-arm at nextRetryAt and RETURN
    IF START_STEP_WORK(step) is HELD: ask the scheduler to retry this delivery

ON_WORK_DEADLINE(step, token):
    IF the item has no deadline: RETURN
    IF its deadline > tx.now: re-arm at the deadline and RETURN
    IF item is COMPENSATING: RETRY_COMPENSATION(deadline exceeded)
    ELSE: RETRY_WORK(deadline exceeded)

SCHEDULE_OPTIONAL_TIMEOUTS():
    IF flow is terminal: RETURN
    FOR each optional input of a PENDING step whose OPTIONAL_DECISION is WAIT_UNTIL(at):
        schedule a timeout task at at, whose delivery calls ADVANCE_FLOW()
            while the step is PENDING
```

An ACTIVE or COMPENSATING item outside nested Flows has a deadline of `startedAt` plus the Step's timeout for that action. The compensation timeout defaults to the invoke timeout, and both default to the engine's Step timeout.

Tasks are durable and keyed, so scheduling an identical task leaves it unchanged. Delivery consumes the task in the same transaction as the events it produces, rechecks current state, and applies work that is due. When the Step cannot dispatch locally, the delivery rolls back and the scheduler retries it.

## Nested Flows

Sources: [flow-start.go](../engine/internal/engine/flow-start.go), [flow-stop.go](../engine/internal/engine/flow-stop.go), [flow-usage.go](../engine/internal/engine/flow-usage.go).

```text
START_CHILD_FLOW(step, item):
    childID := deterministic ID from the parent flow ID, step ID, and work token
    childPlan := the precomputed child plan with each work input as a one-value init
    IF childPlan lacks a required input: FAIL_WORK(item, the missing inputs) and RETURN
    BEGIN_PLAN(childID, childPlan, inherited metadata plus the parent flow, step, and token)

COMPLETE_PARENT_WORK(child):
    IF child has no parent: RETURN
    usage := sum of the usage every child work item reported
    IF the parent item no longer accepts a result: REPORT_USAGE(parent item, usage)
    ELSE IF child COMPLETED with every child attribute the parent step's outputs map by name:
        COMPLETE_WORK(parent item, first recorded value of each child attribute, usage)
    ELSE: FAIL_WORK(parent item, all missing mapped outputs in name order or child error, usage)

REPORT_USAGE(item, usage):
    IF item still accepts a result or already has this usage: RETURN
    EMIT child_usage_updated(item, usage)
    IF item's flow is terminal and has a parent:
        REPORT_USAGE(its parent item, sum of its flow's usage)
```

Parent work start and child creation commit together, as do child outcome and parent settlement. The child Flow controls when its parent item completes.

Usage rolls up level by level, since a Flow Step's Work Item already holds its child's total. A settlement that carries usage in a terminal Flow, and a child settling a parent item, also report upward, so usage that arrives after a child's outcome still reaches every ancestor. For each usage dimension a Flow or Metric sums the recorded decimal values of all its Work Items and rounds once. A recorded total stops at the largest finite magnitude.

A Flow Step gets its health from the Steps in its current catalog preview, leaving out Steps behind a closed gate. `UpdateStepHealth` rejects direct reports for Flow Steps. The periodic refresh publishes each node's result for subscribers. `GetStepHealth` recomputes Flow health recursively from the latest child reports across nodes. Dispatch uses the saved child plan, whose Space and Feed snapshots may differ from the preview, and each handler in that plan checks local availability when its work is due.

## Flow completion and deactivation

Source: [flow-stop.go](../engine/internal/engine/flow-stop.go).

```text
FAIL_ABANDONED_WORK():
    FOR each step, skipping nonterminal steps while flow is nonterminal:
        FOR each PENDING or NOT_COMPLETED work item of step:
            EMIT work_failed("execution no longer active")
        IF step is ACTIVE and an item failed above: CHECK_STEP_COMPLETION(step)

CHECK_TERMINAL():
    FAIL_ABANDONED_WORK()
    IF flow is terminal: RETURN
    IF ACTIVE_GOALS() is a goal set whose goals are each excluded as satisfied,
        COMPLETED, or SKIPPED, AND every planned step is terminal:
            EMIT flow_completed(the goals' retained outputs, plus the first value of each
                output of a goal excluded as satisfied)
            MAYBE_DEACTIVATE()
    ELSE IF FLOW_FAILED():
        EMIT flow_failed(FAILURE_REASON())
        FOR each PENDING step: EMIT step_skipped("flow failed")
        MAYBE_DEACTIVATE()

FAILURE_REASON():
    step := in the last goal set to have a goal fail, the first goal that failed
    IF no goal FAILED: RETURN "flow failed"
    REPEAT:
        IF step did not fail for an unavailable required input: RETURN step and its error
        FOR each unsatisfiable required input of step:
            ALL:   blocker := first terminal provider that did not succeed
                       or did not supply a value
            other: blocker := last terminal provider
            IF there is no such provider: RETURN step and its error
        blocker := earliest blocker found, by completion.Seq
        IF blocker is not FAILED: RETURN step and its error
        step := blocker

MAYBE_DEACTIVATE():
    IF flow is not terminal or already deactivated: RETURN
    FAIL_ABANDONED_WORK()
    COMPENSATE_FLOW()
    COMPLETE_PARENT_WORK(this flow)
    IF any work item is PENDING, ACTIVE, COMP_PENDING, or COMPENSATING: RETURN
    IF any SUCCEEDED item still requires compensation: RETURN
    IF COMPLETE_PARENT_WORK deactivated the parent, and with it this flow: RETURN
    IF this flow has a parent that has not deactivated, and the parent item is not
        FAILED, COMPENSATED, or COMP_FAILED: RETURN
    EMIT flow_deactivated
    FOLD_SETTLED_FEEDS()
    FOR each ancestor step, from the parent step up, through the first flow still to deactivate:
        FOLD_FLOW_STEP_METRICS(ancestor step)
    FOR each child flow: MAYBE_DEACTIVATE(child)
```

A failed Flow reports the failure that ended its last chance to succeed. A Step that only lost a required input passes the blame to the provider that failed. When that provider completed or was skipped without supplying the input, the Step itself is reported. So is a Step that failed with an error of its own.

A terminal Flow has an outcome. A Flow deactivates once all work and compensation have settled and any parent has released it from rollback. A successful child therefore stays retained until its parent deactivates or settles its item. Each Flow rolls back only its own Steps, so a parent that fails later leaves a completed child's retained work in effect.

## Feeds

Sources: [feed-fold.go](../engine/internal/engine/feed-fold.go), [feed-metric.go](../engine/internal/engine/feed-metric.go), [feeds.go](../engine/internal/engine/feeds.go).

A Feed folds settled values of its Attributes, from every Flow, into one catalog-wide value. Any Step that outputs or measures one of them contributes, limited to a Space's Steps when the Feed names one. Steps read a Feed through a `feed` Attribute. A Feed must exist before a Step can read it, and stays registered while a Step reads it. A Space stays registered while a Feed or Flow Step names it.

The value is keyed by the Feed ID and a hash of its Seed, Fold, Attributes, and Space. A definition change starts a new value at the Seed, while Flows planned under the old definition keep folding into the old one. Each Flow tree reads the snapshot its plan captured, and folds under the Space membership it was planned with.

```text
FOLD_FEEDS(step, values):
    FOR each Feed in the plan with step as a source, in ID order:
        matched := values named by the Feed's attributes, or CONTINUE if none
        result := evaluate the fold once with feed bound to its current value or seed,
            and all matched values bound by name
        IF evaluation failed: EMIT feed_fold_failed(matched, error)
        ELSE IF the value changed: EMIT feed_folded(result)

FOLD_COMPLETED_FEEDS(step, outputs, metrics):
    IF step is a nested flow:
        IF step has no compensator: FOLD_FEEDS(step, outputs)
        FOLD_FLOW_STEP_METRICS(step)
    ELSE IF step has a compensator: FOLD_FEEDS(step, metrics)
    ELSE: FOLD_FEEDS(step, outputs with metrics)

FOLD_SETTLED_FEEDS():
    FOR each COMPLETED step with a compensator:
        FOLD_FEEDS(step, COLLECT_STEP_OUTPUTS over its SUCCEEDED and COMP_FAILED items)

FOLD_FLOW_STEP_METRICS(step):
    IF step is COMPLETED or FAILED and every flow beneath it has deactivated:
        FOLD_FEEDS(step, STEP_METRICS(step, its outcome))

DELIVER_METRICS(step, outcome):
    metrics := STEP_METRICS(step, outcome)
    FOR each value in RETAINED(step, metrics): EMIT attribute_set(step, name, value)
    IF step is a nested flow that FAILED: FOLD_FLOW_STEP_METRICS(step)
    ELSE: FOLD_FEEDS(step, metrics)

STEP_METRICS(step, outcome):
    measured :=
        succeeded: whether the step completed
        skipped:   whether a predicate or match gate skipped the step
        elapsed:   milliseconds from step_started to the step's end, or 0 when skipped
        work:
            items, failed: counts of work items
            attempts: total starts, retries included, with average, min, and max
                over the work items that started
            usage: the sum by name, when any item reported usage
    FOR each metric attribute: evaluate its selector over measured
        bind {step: step ID, value: result}, omitting the attribute on error
```

Folds are permanent. A Feed folds accepted outputs independently of downstream use. Standard and memoized Steps fold outputs at completion. Completed Steps with compensated handling fold outputs at deactivation for work that remains in effect, including work whose compensation failed. A failed Fold preserves the current value and the Flow continues. Contributions apply in commit order, which can differ from Step completion order, so a Fold suits Feeds best when its result is independent of that order.

A Metric Attribute is a producer like an output, and its Selector is an Argyll Expression. Outputs come from completed Steps, while Metrics come from completed Steps, Steps whose work failed, and Steps a Predicate or Match gate skipped at runtime. A Step can therefore handle another's failure or skip by reading its Metrics. A nested-flow Step folds its Metrics once, as soon as it has finished and every Flow beneath it has deactivated, since any descendant can still report usage after the Step settles. A Step that started no child Flow meets that condition when it settles.

## Compensation

Sources: [work-compensate.go](../engine/internal/engine/work-compensate.go), [goals.go](../engine/pkg/policy/goals.go).

Compensation applies to Steps that declare a compensator, including those in child Flows. A failed Step compensates its own succeeded work. A failed Flow rolls back every Step. Other Flows roll back unused work outside their retained Goals, such as a late optional provider, a losing `first` or `last` candidate, or partial results discarded at expiry. Once a Goal set fails, Steps outside the reach of every remaining fallback set unwind while the fallback runs.

```text
FLOW_ROLLS_BACK(step):
    IF flow FAILED: RETURN TRUE
    roots := KEPT_GOALS()
    IF this is a child flow:
        add the producers of the child values its parent step's outputs read
            // An output selector reads the first value of every child attribute
    add skipped steps in GOAL_SCOPE(roots) to roots
    RETURN step is not reached from roots through USED_PROVIDERS

USED_PROVIDERS(step):
    IF step is PENDING, or an evaluation below fails:
        RETURN every planned provider of its inputs
    IF a required match skipped step: RETURN producers of the values at its unsatisfied inputs
    IF step never started and its predicate did not skip it: RETURN none
    evaluate each required and optional input as of the step's start, or its completion
        when skipped, using only values and outcomes up to that sequence:
            a fallback: none
            otherwise:  producers of the values RESOLVE_VALUE used

COMPENSATE_FLOW():
    IF any item is COMP_PENDING or COMPENSATING: RETURN
    running := steps that FLOW_ROLLS_BACK with an ACTIVE work item,
        or that are ACTIVE in a nonterminal flow
    pending := other steps that FLOW_ROLLS_BACK with SUCCEEDED work and a compensator
    FOR each pending step with no direct or transitive consumer in pending or running:
        START_STEP_COMPENSATIONS(step)

START_STEP_COMPENSATIONS(step):
    IF step has no compensator: RETURN
    FOR each SUCCEEDED work item: START_COMPENSATION(step, item)

START_COMPENSATION(step, item):
    args := attributes marked compensated, with inputs from the item's frozen inputs
        and outputs from its raw outputs, under their handler argument names
    EMIT comp_started(token, hash of a fresh callback secret for async HTTP)
    schedule the attempt deadline
    AFTER_COMMIT invoke the compensator with args

SETTLE_COMPENSATION(step, token, success or permanent error):
    IF item is not COMP_PENDING or COMPENSATING: RETURN
    EMIT comp_succeeded or comp_failed
    COMPENSATE_FLOW()
    MAYBE_DEACTIVATE()

RETRY_COMPENSATION(step, token, error):
    IF item is not COMPENSATING: RETURN
    IF retries remain:
        EMIT comp_retry_scheduled(token, retryCount + 1, at, error)
        schedule the compensation retry task at at
    ELSE: SETTLE_COMPENSATION(step, token, error)

ON_COMPENSATION_RETRY(step, token):
    IF flow is missing or item is not COMP_PENDING: RETURN
    IF nextRetryAt > tx.now: re-arm at nextRetryAt and RETURN
    IF step cannot dispatch locally: ask the scheduler to retry
    ELSE: START_COMPENSATION(step, item)
```

Rollback runs from consumers toward providers, one settled wave at a time, so a provider waits for all downstream work and compensation, including active siblings of a failed item.

Use is derived from existing events as of each consumer's own position. Event sequence fixes the choice when timestamps are equal. Values that decided a Match or Predicate skip in the kept Goals' scope remain used even when a later Step discards that branch. `ADVANCE_FLOW` starts ready consumers before it compensates, which releases losing providers in the same advance.

## Startup and recovery

Sources: [engine-start.go](../engine/internal/engine/engine-start.go), [recover.go](../engine/internal/engine/recover.go), [reconcile.go](../engine/internal/engine/reconcile.go).

At startup the engine resumes from the health this node last published, publishes Script health from its empty counts, starts the scheduler, and schedules `RECOVER_FLOW` for every root and child Flow that has not deactivated. A committed `dispatch_deferred` event schedules the same recovery after the local dispatch backoff, so a node able to run the Step picks it up.

```text
RECOVER_FLOW(flowID):
    TRANSACT:
        IF flow is absent or deactivated: RETURN
        validate parent metadata
        FOR each step with a compensator:
            re-arm COMP_PENDING items at MAX(tx.now, nextRetryAt)
            IF it has SUCCEEDED items:
                IF FLOW_ROLLS_BACK(step): COMPENSATE_FLOW()
                ELSE IF step is FAILED: SETTLE_STEP(step)
        restore the deadline task of every in-flight attempt
        FOR each ACTIVE step with no work items: CONTINUE_STEP_WORK(step)
        IF flow is terminal: MAYBE_DEACTIVATE() and RETURN
        schedule immediate dispatch for each ACTIVE step with due work and capacity
        schedule a retry for each PENDING work item, at nextRetryAt or immediately
        ADVANCE_FLOW()
```

Replay rebuilds arrival history, frozen inputs, work state, and completions. Recovery derives anchors and windows from those facts, restores outstanding wakeups, and resumes the same algorithm.
