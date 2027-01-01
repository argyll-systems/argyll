Use the Argyll MCP output below to ingest custom REST services into Argyll. Ingestion means turning external service operations into Argyll Step registrations that the planner can use.

Your responsibility is to infer the business flow represented by the operations, existing Steps, names, descriptions, schemas, examples, enum values, and request/response shapes.

Start with `analyze_openapi_contract` to extract neutral OpenAPI facts, then use those facts to author Step registrations and the catalog Schemas of the Attributes they declare.

## Step JSON schema

Read the `/engine/api` MCP resource for registration schemas and `/engine/semantics` for planning and settlement behavior. The definitions that matter most for ingestion are `StepRegistration`, `AttributeSpec`, `RequiredConfig`, `OptionalConfig`, `OutputConfig`, `MappingConfig`, `ScriptConfig`, and `HttpConfig`.

Registration structure:

- Every Step must have a nonempty, unique, canonical `id`. Diff and apply reject the entire proposal before writing if any ID is missing, duplicated, or would change under engine ID sanitization.
- Valid `type` values: `service`, `script`, `flow`, `agent`.
- The `http` object nests the call under `invoke`, which uses the key `endpoint`.
- Both `http.invoke` and `http.compensate` accept `mode: sync` or `mode: async`. Each defaults to sync independently.
- If the service exposes a health check endpoint, set `http.health` to that URL. The engine uses it to track Step availability, and always polls it with `GET`.
- If the service can undo the call, set `handling: "compensated"` and add `http.compensate` with its own `endpoint` and optional `method`. The engine rejects either one without the other. The compensation call receives only the Attributes marked `"compensated": true`, and its endpoint placeholders must name those Attributes.

```json
{
  "id": "my-step",
  "name": "My Step",
  "type": "service",
  "handling": "compensated",
  "http": {
    "invoke": {
      "endpoint": "http://host/path",
      "method": "POST",
      "mode": "sync"
    },
    "compensate": {
      "endpoint": "http://host/path/{id}",
      "method": "DELETE",
      "mode": "async"
    },
    "health": "http://host/health"
  },
  "attributes": {
    "id": { "role": "required", "compensated": true }
  }
}
```

## Attribute spec

`attributes` is a JSON **object** keyed by Attribute name. Valid roles: `required`, `optional`, `const`, `meta`, `feed`, `output`, `metric`. An `optional` input may set `optional.default`, a JSON literal the Step uses when no value arrives. A plan's `required` lists only unresolved `required` inputs.

Mapping configuration nests **inside a sub-object keyed by the role name** on the Attribute. `match` sits directly on a `required`, `optional`, or `feed` Attribute. Both `mapping` and `match` are objects:

- `mapping` → `{ "name": "service_field_name" }` (or add a `"selector"` `ScriptConfig` for a transform)
- `match` → `{ "language": "argyll", "source": "value == \"email\"" }` - a `ScriptConfig` object
- Mappings, Predicates, Matches, Metric Selectors, Feed Folds, and Space Selectors use `argyll`, the language identifier for Argyll Expressions. Script Steps accept `argyll` or `lua`. Predicates receive named Step inputs. Matches and Selectors receive `value`. Predicates must return a boolean

The spec's own example (from `StepRegistration.attributes`):

```yaml
input_text:
  role: required
user_email:
  role: required
  required:
    mapping:
      name: email          # renames planner attr → service field
user_data:
  role: output
  output:
    mapping:
      selector:
        language: argyll
        source: "user_data.user"
```

For service outputs `{"user": {"id": "u-123", "name": "Ada"}}`, this Output Mapping stores `{"id": "u-123", "name": "Ada"}` as `user_data`. Output Mappings receive the complete outputs object under the output Attribute's name.

For an input conversion, an Attribute `price_dollars` with value `12.5` can use `mapping: {name: amount, selector: {language: argyll, source: "amount * 100"}}` to send `amount: 1250` to the service. Input Mappings receive the individual value under the mapped parameter name.

In JSON, an Attribute with both a Match discriminator and a field rename looks like:

```json
"channel": {
  "role": "required",
  "match": { "language": "argyll", "source": "value == \"email\"" },
  "required": {
    "mapping": { "name": "service_channel_field" }
  }
}
```

Omit a role sub-object only when it would be empty. A `feed` sub-object always carries its `id`, and `collect`, `for_each`, and `default` settings also live in the role sub-object.

## Mapping and match guidance

An Attribute name identifies one business concept across the whole catalog. A qualified name adds the resource the value belongs to, such as `customer_id` and `order_id` for two service fields named `id`. The OpenAPI field name stays in `mapping.name`:

```json
"order_id": {
  "role": "output",
  "output": { "mapping": { "name": "id" } }
}
```

The user decides how names are chosen. Pass their choice as `attribute_names` to every analysis tool:

- `auto` keeps a service field name, even a bare `id`, while it is unambiguous, and qualifies it when different resources produce it. Merge names the analysis separated when the business meaning is the same. A name that one resource produces and another consumes stays linked, and `ambiguities` asks you to confirm that it means the same value. Settle each of those before authoring Steps, and use distinct names when the meanings differ.
- `qualified` qualifies every name. Names that already identify a known resource, such as `customer_id` when the contracts or the catalog include `/customers`, stay as they are. Use it when the user wants names that are always unique, for example "always use fully qualified names". Keep the qualified names when authoring Steps.
- `ask` keeps the service field names and reports each ambiguous one in the `name_conflict` of its `attributes` entry, with suggested names and the operations they suit. Use it when the user wants to resolve conflicts personally. Show the user every conflict with its suggestions, and wait for their answers before calling `apply_proposed_steps`.

Choice given with this prompt: "{{attribute_names}}". When that is blank, follow what the user says in their request, and use `auto` when they say nothing about naming. In every mode, a remaining `name_conflict` needs the user's decision.

The last resource in a path names the value, so `id` on both `/orders` and `/customers/{customerId}/orders` becomes `order_id`. Parent resources join the name when the same resource name has different parents, such as `customer_address_id` and `warehouse_address_id`.

If separate services use the same resource path and field, confirm whether they mean the same thing. When multiple service fields normalize to one name, inspect each original `service_name` and assign distinct Attributes with Mappings. Repeated inputs in different locations can share an Attribute when their service field names, origins and types agree. When a path uses `customerId` and the body uses `id`, check whether they need distinct values and preserve both wire names. An output marked `echo` returns the same field as an input, or the resource's own key, such as `id` returned by `GET /customers/{customerId}`. For a POST that can allocate a new key, resolve the input and output separately. Review any Schema `conflict` between the two sides. Each Step can declare only one role per Attribute, so keep the input and omit the echoed output. When the service returns a new value in that field, give the output a distinct name. The landscape excludes unresolved fields from dependencies and lists unresolved required inputs in `missing_attributes`. Recheck these dependencies after resolving names.

In `auto`, preserve an existing bare primary key across operations for its resource. If several registered resources produce that key, review each existing consumer before applying changes. When a producer takes an established qualified name in `auto`, check that its consumers use the same name. For example, a customer service returning `email` can supply both `email` and `customerEmail` inputs through the Attribute `customer_email`. When `ambiguities` says that a registered Attribute may supply a field, use that name only after confirming that it means the same value. Review any Schema conflicts on that shared Attribute. For a collection such as `orders`, use the whole array when the receiving Step expects the collection.

`replaces` lists the registered Steps that an operation matches, by endpoint or by Step ID. Verify the service and route before reusing an ID, especially when several specs share a gateway. Check `ambiguities` for ties and IDs already used at another endpoint. When it asks whether a registered Step belongs to the same service, ask the user before reusing the ID, because applying a Step under that ID overwrites the registered one. If the operation replaces a Step, author it under the registered ID so that applying it updates that Step, and keep the Attribute names it reports, which come from the registered Mappings. When you choose a different ID, the registered Step stays in the catalog as a second provider until it is unregistered, so ask the user whether to remove it.

Each input and output carries the Attribute `name` beside the OpenAPI `service_name`, so add a Mapping wherever the two differ. Analyze related specs together with `analyze_service_landscape`, which resolves names across all of them.

If two service-specific fields represent the same business value, choose one planner Attribute name for the Flow and keep each service field name in the `mapping.name` for that Step Attribute.

If the planner Attribute and service field name are the same, omit Mapping and use the default pass-through.

Use `required.mapping` or `optional.mapping` for service input renames. Use `output.mapping` only when an output field must be renamed or extracted from a JSON path.

The MCP may report enum values as schema facts. Do not treat every narrowed enum as a required Match. Use the operation names, descriptions, shapes, enum values, and surrounding business flow to decide whether an Attribute is a true discriminator.

When a true discriminator exists, put a `match` on the required Attribute to make otherwise similar operations mutually exclusive. For a `match`, Argyll evaluates the candidate Attribute value as `value` and requires a boolean result.

Use these generic Argyll Expressions patterns:

- Scalar value equals a discriminator: `value == "some-value"`
- Object field equals a discriminator: `value?.field_name == "some-value"`
- Multiple acceptable scalar values: `value in ["a", "b"]`
- Multiple required object conditions: `value?.kind == "a" && value?.region == "b"`

Only create the Match on the Attribute that carries the discriminator. Do not add required Matches to every enum-bearing input.

Keep each Step's required inputs minimal. A Step should declare only the values that endpoint actually needs, plus discriminator Attributes needed for planning.

Treat missing inputs as graph diagnostics. Do not invent bridge Steps or synthetic services to hide missing business Mappings.

## Attribute Schemas

Give every Attribute the Steps declare a catalog Schema when the contract describes its value. Each input and output may carry a `json_schema`: a self-contained JSON Schema 2020-12 document for its value, with the components it references under `$defs`. The `attributes` list groups those documents by extracted name:

- `candidates` holds each distinct JSON Schema and the operations that use it. Documents that differ only in annotations, such as descriptions, count as one.
- `registered` is the Schema the catalog already holds for the name.
- `conflict` marks a name whose candidates differ from each other or from the registered Schema.

A matching Schema does not prove a matching meaning, so confirm that every operation listed for a name uses the same concept. Carry each Schema over to the planner Attribute name you choose:

- Attribute carrying the service value unchanged: propose its candidate.
- Attribute reshaped by a Selector: derive the Schema from the planner value. An input Selector takes that value in, and an output Selector returns it.
- Input with `collect` set to `all`, `some`, or `any`, or with `for_each`: describe one upstream value, not the collected array.
- Conflict between operations: when the values mean the same thing, propose one Schema that fits them all or align them through Mappings. When they differ in meaning, use distinct names.
- Name with a registered Schema: reuse it when compatible, and leave it out of the proposal. Otherwise choose a distinct name.

Pass the Schemas to `diff_proposed_steps` and `apply_proposed_steps` beside the Steps, as `"schemas": [{"name": "order_id", "schema": {"type": "string"}}]`. Apply registers the Schemas first. A name declared by a registered Step outside the proposal is `blocked`: follow the catalog-wide checks in `/engine/semantics`, and choose a distinct name unless the user asked to change that Attribute's type. With `skip_updates`, the changed Steps keep their registered definitions, so they count as outside the proposal. Use `register_schema` to type an Attribute separately from a Step proposal.

## Workflow

Before applying registrations, inspect the contract operations, existing Steps, and existing Schemas. Author refined Argyll Step definitions and the Schemas of their Attributes, then use diff/apply tools and preview a plan.

Review the diff before applying it. Confirm that the user has settled every `name_conflict`, and resolve every `blocked` Schema. For each name in `untyped_attributes`, add a Schema when the contract describes the value, and otherwise report it to the user as untyped.

Do not apply the raw OpenAPI extraction when service field names appear in required Attributes used by the planner. First produce refined Argyll Step definitions with consistent planner Attributes, role-specific `mapping`, and any inferred `match` discriminators.

After applying registrations, inspect the `verification` block returned by `apply_proposed_steps`. If it reports missing or changed `mapping` or `match` paths, treat the registration as semantically failed even if the engine accepted the request.

After verification of the saved registration passes, use `preview_plan` with representative Goal Step IDs (not Attribute names). The `goals` field takes a chain of fallback Goal sets of Step IDs, such as `{"steps": ["step-a", "step-b"], "else": {"steps": ["step-c"]}}`. If service-specific request fields appear as missing initial inputs, refine the Step Attributes and Mappings before running the Flow.

{{payload}}
