# Engine semantics

Read `/engine/api` for the full registration contract. Use `agent_capabilities` before choosing an agent provider, model, effort, or MCP tool configuration. Availability comes from the engine's workers; do not invent supported models or tools.

## Wiring Steps

First find the information a Step needs. `find_attribute` locates Attributes and nested fields and lists the Steps that produce them.

Then create the Step with the tool for its type:

- `create_agent_step` for judgment or unstructured text. Ask the user which provider and model to use unless they named one.
- `create_script_step` for deterministic calculations.
- `create_service_step` to call an existing HTTP endpoint.
- `create_flow_step` to run existing Steps as a child Flow.
- `clone_step` to copy an existing Step.

These tools check the wiring before writing. All but `clone_step` take a name and schema for each output and register new Schemas. List an input in `external_inputs` only when the caller is meant to provide it.

To run an existing Step only when an output passes a comparison, use `gate_step`. If a new Agent Step produces that output, pass the comparison as `gate` to `create_agent_step` instead. Try sample values with `test_condition`.

To preview an Agent Step and its gate without writing, call `validate_proposal` with the creation fields under `agent`, the comparison under `gate`, and `space_id` at the top level.

To change an existing Step, use `connect_steps` to wire an input to another Step's output, `configure_retry` for retry settings, and `set_fallback` for a Flow Step's alternative Goals. Before removing a Step, check `assess_impact`.

To explain behavior, use `explain_plan` for why a Step is or isn't selected and `explain_failure` for what went wrong in a Flow.

The planner works backwards from Goal Steps. An input connects to upstream outputs by exact Attribute name. A required input with no provider needs an external value in `init`. Before adding one, inspect existing outputs and their Schemas (`list_schemas` or `get_schema`). When an existing output contains the information in a nested field, consume that Attribute and read the field in the Step. A Mapping can rename or transform an input for invocation while keeping its upstream Attribute name.

Schemas apply across all Spaces. Before `register_step`, `update_step` or `apply_proposed_steps`, check `list_schemas` and use `list_steps` across the whole catalog to find every producer and consumer of proposed Attribute names, including untyped ones. Reuse compatible Schemas. If a name means something different elsewhere, choose a distinct name and use it consistently in the new wiring. If compatibility is unclear, resolve the business meaning before changing a shared contract. Leave existing Schemas and unrelated untyped Attributes alone unless the user asks to change them.

An Attribute name identifies one concept across the catalog. When a service field name such as `id` or `status` is ambiguous there, qualify the Attribute with its resource, as in `order_id`, and keep the service field name in the Mapping's `name`.

For a new Attribute choose a name unused anywhere in `list_steps`. Pass its Schema in `schemas` beside the Steps in `apply_proposed_steps`, or call `register_schema` without `existing_steps` and wait for success before registering its Steps. If the name is taken, choose a fresh domain-specific name and use it throughout the new wiring. Supply `existing_steps` only when the user specifically asks to type an existing Attribute, after reviewing all the Steps that declare it.

Decide where each rule applies. A Schema describes what makes a single Attribute value valid wherever it is used. Encode the agreed structure and constraints that JSON Schema can express. Preserve meaning such as units and conventions in descriptions. Leave unspecified details open. Examples illustrate possible values without defining the full set.

Keep rules about how to derive a value in the Step that produces it. Conditions on when a consumer should act belong to that consumer. A value can be valid even when it causes a Step to skip.

A Space selects Steps by metadata. Check its Selector against both providers and consumers. For tag-based membership, give new Steps the matching tags. With `qbe`, satisfy every tag in one alternative. A Schema describes a value and supplies no data.

To gate a Step on one Attribute, put `match` beside the input's `role`. Use a Feed input, or a required input with `collect` set to `first`, `last`, `all`, or `some`, for a gate. A Match evaluates each candidate as `value` before collection. On an optional or `any` input it only filters candidates. Use a Step-level `predicate` for conditions combining inputs or filtering individual Work Items after expansion.

## Initial values and collection

`init` maps Attribute names to arrays of values. A present key declares the resolved values for that name, freezes them for this Flow, and prunes its providers even if a provider is included for other outputs. An absent key permits providers and optional fallback. `[]` explicitly declares zero values; it is not equivalent to omission or a request for a default.

Required `first`, `last`, and `some` need a value and can fail with empty init. `all` and `any` accept explicitly empty init; `for_each` then creates zero Work Items. `all` needs a value from every provider. Once its providers all finish, `some` collects one or more matching values and `any` collects zero or more, resolving to an empty array when there are none. Express any other count as a `predicate` such as `length(signals) >= 3`. Under the other policies, a required Match Predicate with no matching candidates can skip the Step. A `match` evaluation error on any input fails the Step. Optional collection falls back to its configured JSON default, or omits the input without one, when its Collection Policy cannot be fulfilled. An optional `all` or `any` with explicit empty init resolves to an empty array.

`preview_plan` reports selected Steps, the plan's `init`, and its external required input names; a required name that `init` does not declare is still missing. It evaluates `match` scripts against values already fixed when it plans, which are init values and captured Feed values. It runs no other scripts, does not prove service availability, and does not guarantee runtime collection and matching will succeed. `start_plan` runs a supplied plan as it stands, so the Flow uses that plan's Steps, init, and captured Feed values. A preview runs when its init declares every required name. Goals name Steps, not Attributes. The `else` chain supplies fallback Goal sets when an earlier set becomes impossible.

## Schemas

An Attribute name accepts any JSON value until `register_schema` gives it a Schema, a JSON Schema 2020-12 document that `update_schema` replaces. Registration checks the const values and optional defaults of Steps that declare the name, with `all`, `some`, and `any` defaults as arrays of conforming values. It also checks how their Argyll Expressions read the typed values, so a Predicate, `match` script, or input Selector that reads a typed value in a way that always fails is rejected, and so is a Script Step result that conflicts with an output's Schema. A Schema change that breaks a registered Step is rejected. Each plan records the Schemas of the names its Steps declare, so a running Flow keeps the Schemas it started with. Runtime values pass through as they arrive. Agent Steps see their typed inputs and outputs, and the Agent worker sends mismatched `finish` outputs back to the model to correct.

## Flow outcome and settlement

`get_flow_status` and `query_flows` report `active` until the Flow deactivates, then `completed` or `failed`. `get_flow` reports the outcome as soon as the Flow turns terminal, while work, child Flows, or compensation may still be settling; `deactivated_at` is set once settlement finishes. `query_flows` lists root Flows only.

Even a successful Flow compensates Steps outside the retained Goals when no remaining consumer can use their work and none used it. Examples include a late optional provider, discarded partial results, and losers of a `first` or `last` collection. This applies transitively, downstream first. A value that decided a Match or Predicate skip within the retained Goals' dependencies counts as used, as does the first child value exported by a parent Flow Step. Include a Step in every Goal set that needs its effect regardless of its outputs.

Direct parent outputs retain the first child value under the mapped or declared name. An output Selector receives the full map of first child values, so all of those values count as used.

## Feeds and Metrics

A plan captures, when it is created, the value of every Feed that a Step reachable from its Goals reads, and its child plans share that capture. Each Flow, including a child Flow, reads those values, so later Feed Folds do not change its inputs. A `match` on a Feed Attribute tests the captured value: when it fails, the Step is skipped, and the plan leaves out the providers of the Step's other inputs. A Step whose required or Feed `match` already fails against init values or a captured Feed value is never chosen as a provider, and `preview_plan` reports it as blocked. An optional `match` only filters the candidates the Step receives and never blocks it. Feed sources and Space membership are fixed by the plan. Changing a Feed's Seed, Fold, Attributes, or Space starts a new version at its Seed; already planned Flows continue folding into the old version.

Ordinary outputs fold when their Step completes. Outputs of compensatable Steps fold at Flow deactivation, retaining only uncompensated work. Metrics can fold earlier at Step completion, failure, or predicate/match skip; nested-flow Metrics wait for all children to deactivate. A Feed watching both outputs and Metrics can therefore receive separate contributions. Fold order follows transaction commits, not Step completion order. A failed Fold leaves the Feed unchanged and does not fail the Flow.
