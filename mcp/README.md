# Argyll MCP

This MCP server exposes both the Argyll runtime surface and an OpenAPI-driven design surface. It supports Step management, Flow visibility and control, Execution Plan previews, health inspection, engine state, and tools for analyzing external REST/JSON services into planner-oriented Step registrations.

## Tools

- `analyze_openapi_contract` - extract neutral REST contract facts from an OpenAPI spec for LLM-driven Argyll registration design. Its `attributes` list groups the JSON Schemas found for each Attribute name beside the registered Schema, and marks conflicts.
- `analyze_service_spec` - analyze one external REST/JSON service spec and summarize the operations it exposes.
- `analyze_service_landscape` - analyze multiple service specs together and describe cross-service planning links, missing Attributes, and the Schemas each Attribute has across services.
- `generate_step_impl` - generate Go SDK or Python HTTP registration code preserving the supplied Step. It does not implement service endpoints; use `sdk_step_template` for a separate handler scaffold.
- `diff_proposed_steps` - compare proposed Step registrations and Attribute Schemas with the live catalog without applying them, and classify each as create, update, or skip. `untyped_attributes` lists the Attribute names the Steps declare without a Schema.
- `apply_proposed_steps` - apply the required creates and updates for a proposed Step set and its `schemas`, Schemas first. A Schema whose name is declared by registered Steps outside the proposal must list them in `existing_steps`; otherwise the proposal is rejected before any write. Use `skip_updates: true` to register new Steps and Schemas only; changed Steps then count as outside the proposal. Operations are sequential, not atomic: errors include applied, skipped, failed, and pending operations. A failed request can have committed; read the catalog before retrying. Readback verifies Mappings, Matches, and Metric Selectors, not runtime behavior.
- `validate_proposal` - preview the proposed wiring against a copy of the catalog without writes. It accepts `agent` and `gate` together or whole `steps` and new `schemas`.
- `create_agent_step` - create an Agent Step with one or more required inputs and typed outputs. It checks worker capabilities and registers new output Schemas before the Step. Pass `gate` to gate an existing Step on one of the outputs in the same call.
- `create_script_step` - check an Argyll Expressions or Lua script and create a Step with required inputs and typed outputs.
- `create_service_step` - create a Step that calls an existing HTTP endpoint. Use `register_step` for async or compensated services.
- `create_flow_step` - create a Step that runs existing Steps as a child Flow. It checks that the inputs supply the child and that the child produces each output.
- `clone_step` - create a separate registration with a new ID and name and optional changes to tags, description, endpoint, Agent prologue, or Script.
- `gate_step` - add a required input and Match to an existing Step and check the saved input. It preserves the other settings and rejects a conflicting role or Match.
- `connect_steps` - wire an existing consumer to an output, optionally mapping a nested field to the consumer's input.
- `configure_retry` - update the supplied retry settings, preserving the rest of the Step.
- `set_fallback` - append a fallback Goal set to a Flow Step or preview an unsaved Goal chain.
- `find_attribute` - search Attribute names and nested Schema paths and list the Steps producing and consuming them. Each word can match a different part of a path, so `user_name` finds `user_info.name`.
- `assess_impact` - trace potential downstream effects of removing a Step, including other providers, Flow Goals, and Feed consumers.
- `explain_plan` - summarize a plan preview, optionally focusing on a Step's selection, inputs, Match gates, and exclusions.
- `explain_failure` - report recorded Flow, Step, and Work Item errors, retry counts, skips, and unsatisfied dependencies.
- `test_condition` - evaluate a comparison, an Argyll Match, or a saved input Match on sample values.
- `list_steps` - list all registered Steps.
- `register_step` - register a new Step.
- `get_step` - fetch a single Step by ID.
- `update_step` - update a Step by ID.
- `unregister_step` - remove a Step by ID.
- `preview_plan` - preview an Execution Plan from ordered fallback Goal sets and init state. Any Step can be a Goal, including one without outputs.
- `list_flows` - list one page of Flows, newest first.
- `query_flows` - query Flows by status, tags, ID prefix, and pagination, newest first.
- `get_flow` - fetch a single Flow by ID.
- `get_flow_status` - fetch the lightweight status payload for a single Flow.
- `get_flow_events` - fetch a Flow's event history in order.
- `start_flow` - start a new Flow from Goal sets, optional init state, tags, and Space. Without an ID, it generates one from the first Goal set's Step IDs and a hash of the current time.
- `start_plan` - start a new Flow from a supplied Execution Plan, with optional tags. Needs the `planner` role.
- `list_spaces`, `get_space`, `list_space_steps` - read Spaces and the Steps they select.
- `preview_space` - show which Steps a Space would select without saving it.
- `register_space`, `update_space`, `unregister_space` - manage Spaces.
- `list_feeds`, `get_feed` - read Feeds and their current values.
- `register_feed`, `update_feed`, `unregister_feed` - manage Feeds.
- `list_schemas`, `get_schema` - read the Schemas that give Attribute names a type.
- `register_schema`, `update_schema`, `unregister_schema` - manage Schemas. Register a new Attribute’s Schema before its Steps. To type an existing untyped Attribute, pass `register_schema` the IDs of all Steps declaring it across Spaces in `existing_steps`.
- `engine_state` - fetch the current engine state.
- `agent_capabilities` - discover worker-provided models, efforts, and MCP tools before configuring agent Steps.
- `list_step_health` - list health for all Steps.
- `get_step_health` - fetch health for a single Step.
- `sdk_step_template` - return a minimal Go or Python SDK Step template. Use `step_type: "service"`, set `action_mode: "async"` when needed, and set `external: true` when an existing HTTP endpoint implements the Step.

## Resources

- `/engine/api` - full engine OpenAPI schema as YAML.
- `/engine/semantics` - init declarations, Collection Policies, Schemas, Flow settlement, and Feed timing and versions.

- `/sdk/steps` - SDK Step implementation guidance.
- `/sdk/go/steps` - Go SDK Step patterns.
- `/sdk/python/steps` - Python SDK Step patterns.
- `/openapi/ingestion` - OpenAPI ingestion guidance. Ingestion means turning operations from external OpenAPI services into Argyll Step registrations and Attribute Schemas.

## Prompts

- `implement_step` - guide an agent through implementing a Step with the Go or Python SDK.
- `ingest_openapi_services` - guide an agent through ingesting OpenAPI services: analyzing contracts, authoring registrations, verifying saved registrations, and previewing a plan.

## Adding an Agent Step and a Gate

Suppose a Step produces `invoice_text` and orders of $80 or more qualify for free shipping. Preview an Agent that extracts the order subtotal and a gate that runs `charge-shipping` only below $80. Send this to `validate_proposal` with your Space, tags, provider and model.

```json
{
  "space_id": "checkout",
  "agent": {
    "id": "read-subtotal",
    "name": "Read invoice subtotal",
    "tags": ["demo:checkout"],
    "provider": "example-provider",
    "model": "example-model",
    "inputs": ["invoice_text"],
    "outputs": [{"name": "subtotal_usd", "schema": {"type": "number", "minimum": 0}}],
    "prologue": "Extract the merchandise subtotal before tax and shipping from invoice_text. Return it in dollars as subtotal_usd."
  },
  "gate": {
    "id": "charge-shipping",
    "attribute": "subtotal_usd",
    "operator": "<",
    "value": 80
  }
}
```

The preview returns proposed registrations, new Schemas, selected Step IDs and required external inputs. It defaults to the gated Step as the Goal, or all proposed Steps without a gate. Supply `goals` to check another plan. The preview checks Step structure, Script syntax, Attribute cycles, Space selection, Schema conflicts, typed constants, defaults and Match input types. Existing Steps must belong to the selected Space before and after the edit. The planner uses empty init. Only list new inputs in `external_inputs` if callers will supply them. A new external name of two or more words is rejected when an upstream output already has a matching field, as `user_name` matches `user_info.name`. Engine registration still checks expressions against Schemas and validates service configuration. No Agent or service runs during a preview.

To apply the change, call `create_agent_step` with the fields inside `agent` at the top level beside `space_id` and `gate`. Use `gate_step` with the fields inside `gate` when the output already exists. Both tools repeat validation against the current catalog. An Agent Step named after an existing Step plus `gate`, such as `charge-shipping-gate`, is rejected without a `gate`. Writes are sequential. If only the gate write fails, finish with `gate_step`. After any other failure, inspect the catalog before retrying. When editing a full Step registration, put `match` beside `role` on the required Attribute. A `match` nested inside `required` is rejected before any writes.

Pass the provider and model the user chose for the Agent Step. They can be omitted when a single matching choice is available. Agent limits default to 4 turns and 1,024 tokens per turn. Identical Schemas are reused. A conflicting Schema or an existing untyped Attribute requires a different output name. The gate accepts numeric comparisons and equality or inequality on numbers, strings and booleans.

## Focused Tools

The following calls inspect the catalog or evaluate a condition without starting work or changing registrations.

| Tool | Example arguments |
| --- | --- |
| `find_attribute` | `{"query":"email","space_id":"checkout"}` |
| `assess_impact` | `{"id":"user-resolver"}` |
| `explain_plan` | `{"goals":{"steps":["charge-shipping"]},"step_id":"read-subtotal","init":{"order_id":["o-1"]}}` |
| `explain_failure` | `{"id":"checkout-123"}` |
| `test_condition` | `{"id":"charge-shipping","attribute":"subtotal_usd","candidates":[50,79.99,80,90]}` |

A Space limits discovery and impact analysis to its selected Steps. Omit it for a catalog-wide check before removal. Other providers, collection policies and runtime conditions determine which potential dependencies matter. A plan preview reports gates as pending until their inputs are fixed. To test a comparison before saving it, pass `"operator":"<","value":80` or `"condition":{"language":"argyll","source":"value < 80"}` in place of the Step ID and Attribute. The four candidates above yield `[true,true,false,false]`. Individual Matches do not simulate the entire collection policy.

These examples change the catalog. Updates fetch the current registration and replace the whole Step. One MCP server rejects overlapping edits to the same Step through `gate_step`, `connect_steps`, `configure_retry` and `set_fallback`. Coordinate edits through other tools, servers or the engine API.

| Tool | Example arguments |
| --- | --- |
| `connect_steps` | `{"producer_id":"user-resolver","consumer_id":"notify","attribute":"user_info","field":"email","input":"email"}` |
| `configure_retry` | `{"id":"payment","max_retries":3,"backoff_type":"exponential","init_backoff":500,"max_backoff":8000}` |
| `set_fallback` | `{"id":"approval-flow","fallback_steps":["manual-review"]}` |
| `clone_step` | `{"source_id":"notify","id":"notify-sms","name":"Send SMS","endpoint":"https://example.org/sms"}` |
| `create_script_step` | `{"id":"total","name":"Calculate total","inputs":["price","quantity"],"external_inputs":["price","quantity"],"outputs":[{"name":"order_total","schema":{"type":"number"}}],"language":"argyll","source":"{order_total: price * quantity}"}` |
| `create_service_step` | `{"id":"charge-card","name":"Charge card","inputs":["order_total"],"endpoint":"https://example.org/charges","outputs":[{"name":"charge_id","mapping":{"name":"id"},"schema":{"type":"string"}}]}` |
| `create_flow_step` | `{"id":"checkout","name":"Checkout","inputs":["order_total"],"goals":{"steps":["charge-card"]},"outputs":[{"name":"checkout_charge","mapping":{"name":"charge_id"},"schema":{"type":"string"}}]}` |

Connections use the producer's exact output name. All providers of that name in the Space can participate. The optional `input` names the consumer Attribute to replace or add. The Mapping preserves its invocation name. Use `field` for a path of simple object keys relative to the output. The tool rejects paths through scalar types and unknown keys on closed objects. Check actual field names with `find_attribute` when the Schema permits extra properties. Existing input roles, defaults and collection policies are preserved. New inputs are required.

Retry delays are milliseconds. Zero restores the engine default and `max_retries: -1` allows unlimited retries. Compensation shares the retry settings. A clone retains its source's outputs, compensation and health settings. Review these when changing endpoints. Script, service and Flow creation use the same Schema registration and external input rules as Agent creation. Service and Flow outputs accept the usual output `mapping`, whose `name` is a response field or child Attribute. A child Flow plans in `child_space_id`, or with its parent's Steps when that is omitted.

Fallbacks apply when a Goal set becomes impossible, including when required Matches skip every Goal in it. A saved Flow Step must supply the required inputs for its child plan, including any fallback. For a one-off plan pass `{"primary_steps":["auto-approve"],"fallback_steps":["manual-review"]}` to `set_fallback` without an ID. It returns the Goal chain and a preview without saving or starting anything.

## LLM Workflow Example

An LLM can use this MCP to analyze external service specs, author planner-oriented Argyll Step registrations, preview the resulting plans, and surface any remaining Mapping gaps for the user to resolve.

`analyze_openapi_contract` includes an `argyll_capabilities` block describing declarative Step features the LLM can rely on. This includes `required.mapping`, `optional.mapping`, `output.mapping`, and `match`. The tool reports neutral contract facts. The LLM uses those facts to author Argyll Step definitions with role-specific configuration for field names, transformations, and matches.

An Attribute name identifies one concept across the catalog, while `service_name` keeps the OpenAPI field name for the Mapping. The analysis tools and the `ingest_openapi_services` prompt accept `attribute_names` to choose how names are decided:

- `auto` (default) keeps a service field name while it is unambiguous, and adds the resource when different resources produce it, such as `customer_id` and `order_id` for two `id` fields. A name that one resource produces and another consumes stays linked, and `ambiguities` asks for confirmation that it means the same value.
- `qualified` adds the resource to each name unless the name already identifies a known resource. For example, `externalId` on `/customers` becomes `customer_external_id`.
- `ask` keeps service field names and lists each ambiguous one under `name_conflict` with suggested names, for the user to resolve before anything is applied.

The last resource in a path names the value, so `id` on both `/orders` and `/customers/{customerId}/orders` becomes `order_id`. Parent resources join the name when the same resource name has different parents, such as `customer_address_id` and `warehouse_address_id`. Known resources come from the supplied specs and from the endpoints of registered Steps.

In every mode, review any remaining `name_conflict` before registering Steps. Separate services can use identical resource paths, and distinct fields such as `customerId` and `customer_id` can normalize to the same name. Analysis retains both fields and their Schemas for review. A Step declares each Attribute in one role, so an output marked `echo` repeats an input and is normally omitted.

The landscape excludes unresolved fields and echoed outputs from dependencies and lists unresolved required inputs in `missing_attributes`. A GET, PUT or DELETE may return the resource's own key under another spelling. A POST returning a key that matches its input needs review because it may allocate a new key. Repeated path and body inputs can share one Attribute when the service names, origins and types agree.

Each operation lists matching registered Steps in `replaces`. The graph uses the new definition and `registered_steps` still shows the catalog entry. Specs that share a declared server describe one service. A loopback server such as `http://localhost:8080` counts only when it is listed first. Any of a spec's declared servers can host its registered Steps. A declared endpoint takes precedence over an inferred base. A matching Step ID and route can establish a base when a spec omits its server, changes API version or gains a deployment prefix. Once the service has registered Steps at a declared server, only a version change can do so. A match on the same route and method can then identify a Step whose ID changed. When a matching ID and route sit at an undeclared host, `ambiguities` asks whether it is the same service and the registered Step stays in the graph. An added deployment prefix also asks for confirmation. Equally strong matches are reported in `ambiguities` and leave the registered Step in the graph.

In `auto`, an existing bare primary key belongs to its resource across the analyzed operations. If several registered resources already produce `id`, review the existing consumers before applying the proposal. When a registered output such as `customer_email` could supply a bare `email` input, the input keeps its name and `ambiguities` names the candidate.

An operation that replaces a registered Step keeps the Attribute names that Step declares, matching each one to its service field through `mapping.name`. A declared `id` follows the primary key rule above. In `ask`, a declared name that differs from the service field becomes the suggested name. In `qualified`, a declared name that only repeats the service field is qualified like any other.

In `auto` and `qualified`, one spelling applies to every operation. While the catalog keeps a declared `customerId`, producers and consumers that would otherwise use `customer_id` use `customerId`, unless `customer_id` is also registered. A declared name mapped to a different service field, such as `customerId` mapped to `buyerId`, applies only to the Steps that declare it.

You can also state the choice in the request, such as "always use fully qualified attribute names" or "ask me about naming conflicts". `analyze_service_landscape` resolves names across all the supplied specs and the registered Steps.

The same capability block also advertises endpoint arguments. Argyll replaces `{name}` placeholders in HTTP Step endpoints with runtime args, so OpenAPI path and query parameters are represented as endpoint placeholders such as `/customers/{customerId}?type={type}`.

Example user request to the LLM:

> We have a customer service and an order service. Analyze both OpenAPI specs, figure out what Argyll Steps we should register, apply the non-redundant registrations, and preview whether Argyll can plan an order Flow from the initial customer email and items.

The analysis tools accept `existing_steps` as an object keyed by Step ID, such as `{"lookup":{"name":"Look up customer"}}`.

One reasonable tool sequence is:

1. `analyze_service_landscape` Input: both service specs plus any existing registered Steps. Output: discovered relationships, missing Attributes, and the Schemas of each Attribute across services.
2. `analyze_openapi_contract` Input: each OpenAPI spec. Output: neutral service facts and Argyll capability guidance.
3. LLM-authored Step definitions and Schemas: consistent Attributes used by the planner, a Schema for each one the contract describes, role-specific Mappings, and required Matches where the service contract and business flow justify them.
4. `diff_proposed_steps` Input: the authored Steps and Schemas. Output: create/update/skip decisions against the live catalog, blocked Schemas, and untyped Attributes.
5. `apply_proposed_steps` Input: the authored Steps and Schemas. Output: applied registrations plus verification of the Steps after reading them back.
6. `preview_plan` Input: likely Goal Steps and initial attrs. Output: whether Argyll can now build the expected plan.
7. `generate_step_impl` Input: a proposed Step. Output: registration code retaining the supplied definition and notes identifying the service implementation work still required.

Example LLM instruction:

```text
Use the Argyll MCP to analyze these two OpenAPI specs. First run analyze_service_landscape to understand the cross-service graph. Then use analyze_openapi_contract for each spec, author Argyll step definitions used by the planner and schemas for their attributes from the contract facts, compare and apply the required steps and schemas, and preview a plan for creating an order from customer_email + items. Explain which steps came directly from the OpenAPI docs and identify any remaining missing attributes.
```

Use the MCP to discover the planner graph, register Steps, and verify the resulting plan. The MCP reports missing Attributes for the user to resolve.

## Run

```bash
make run
```

Override the Argyll URL:

```bash
./dist/argyll-mcp -url "$ARGYLL_URL"
```

Serve Streamable HTTP at `/mcp` instead of stdio:

```bash
./dist/argyll-mcp -url "$ARGYLL_URL" -listen :8071
```

HTTP tools call the engine with the caller's `Authorization` header when present. When the engine requires authentication, callers must supply their own bearer token for tools that access protected routes.

For stdio, configure the service account with `ARGYLL_TOKEN_URL`, `ARGYLL_CLIENT_ID`, and `ARGYLL_CLIENT_SECRET`. The executable renews the service account token before it expires.

## Build

```bash
make build
```

## Example JSON-RPC (stdio framing)

Messages are newline-delimited JSON (one JSON-RPC object per line).

```json
{"jsonrpc":"2.0","id":1,"method":"initialize"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"preview_plan","arguments":{"goals":{"steps":["step-a","step-b"],"else":{"steps":["step-c"]}},"init":{"input":["value"]}}}}
```
