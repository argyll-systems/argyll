# Argyll MCP

This MCP server exposes both the Argyll runtime surface and an OpenAPI-driven design surface. It supports Step management, Flow visibility and control, Execution Plan previews, health inspection, engine state, and tools for analyzing external REST/JSON services into planner-oriented Step registrations.

## Tools

- `analyze_openapi_contract` - extract neutral REST contract facts from an OpenAPI spec for LLM-driven Argyll registration design.
- `analyze_service_spec` - analyze one external REST/JSON service spec and summarize the operations it exposes.
- `analyze_service_landscape` - analyze multiple service specs together and describe cross-service planning links and missing Attributes.
- `generate_step_impl` - generate Go SDK or Python HTTP registration code preserving the supplied Step. It does not implement service endpoints; use `sdk_step_template` for a separate handler scaffold.
- `diff_proposed_steps` - compare proposed Step registrations with the live catalog without applying them, and classify each as create, update, or skip.
- `apply_proposed_steps` - apply the required creates and updates for a proposed Step set. Use `skip_updates: true` to register new Steps only. Operations are sequential, not atomic: errors include applied, skipped, failed, and pending operations. A failed request can have committed; read the catalog before retrying. Readback verifies Mappings, Matches, and Metric Selectors, not runtime behavior.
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
- `/openapi/ingestion` - OpenAPI ingestion guidance. Ingestion means turning operations from external OpenAPI services into Argyll Step registrations.

## Prompts

- `implement_step` - guide an agent through implementing a Step with the Go or Python SDK.
- `ingest_openapi_services` - guide an agent through ingesting OpenAPI services: analyzing contracts, authoring registrations, verifying saved registrations, and previewing a plan.

## LLM Workflow Example

An LLM can use this MCP to analyze external service specs, author planner-oriented Argyll Step registrations, preview the resulting plans, and surface any remaining Mapping gaps for the user to resolve.

`analyze_openapi_contract` includes an `argyll_capabilities` block describing declarative Step features the LLM can rely on. This includes `required.mapping`, `optional.mapping`, `output.mapping`, and `match`. The tool reports neutral contract facts. The LLM uses those facts to author Argyll Step definitions with role-specific configuration for field names, transformations, and matches.

The same capability block also advertises endpoint arguments. Argyll replaces `{name}` placeholders in HTTP Step endpoints with runtime args, so OpenAPI path and query parameters are represented as endpoint placeholders such as `/customers/{customerId}?type={type}`.

Example user request to the LLM:

> We have a customer service and an order service. Analyze both OpenAPI specs, figure out what Argyll Steps we should register, apply the non-redundant registrations, and preview whether Argyll can plan an order Flow from the initial customer email and items.

The analysis tools accept `existing_steps` as an object keyed by Step ID, such as `{"lookup":{"name":"Look up customer"}}`.

One reasonable tool sequence is:

1. `analyze_service_landscape` Input: both service specs plus any existing registered Steps. Output: discovered relationships and missing Attributes.
2. `analyze_openapi_contract` Input: each OpenAPI spec. Output: neutral service facts and Argyll capability guidance.
3. LLM-authored Step definitions: consistent Attributes used by the planner, role-specific Mappings, and required Matches where the service contract and business flow justify them.
4. `diff_proposed_steps` Input: the authored Steps. Output: create/update/skip decisions against the live catalog.
5. `apply_proposed_steps` Input: the authored Steps. Output: applied registrations plus verification after reading them back.
6. `preview_plan` Input: likely Goal Steps and initial attrs. Output: whether Argyll can now build the expected plan.
7. `generate_step_impl` Input: a proposed Step. Output: registration code retaining the supplied definition and notes identifying the service implementation work still required.

Example LLM instruction:

```text
Use the Argyll MCP to analyze these two OpenAPI specs. First run analyze_service_landscape to understand the cross-service graph. Then use analyze_openapi_contract for each spec, author Argyll step definitions used by the planner from the contract facts, compare and apply the required steps, and preview a plan for creating an order from customer_email + items. Explain which steps came directly from the OpenAPI docs and identify any remaining missing attributes.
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
