# Development Setup

This guide covers the local development loop for the goal-driven orchestrator, UI, and Step services.

## Docker Compose (recommended)

Copy `.env.example` to `.env`, or add its lines to an existing `.env`, and set `ARGYLL_ADMIN_PASSWORD`. Then start the stack:

```bash
docker compose up
```

Everything is served from http://localhost:8080:

- UI at `/`
- Argyll engine at `/engine`
- Chat service at `/chat`
- Keycloak at `/auth`, with the first admin from `.env`

It also starts:

- Anthropic, Gemini, Amazon Bedrock, and OpenAI Agent workers
- Example Step services

Each service reaches only the services it uses, matching the Kubernetes chart's network policies. The gateway is the entry point, and the example Step services reach the engine through it too.

Docker Compose enables Keycloak authentication by default. Sign in through Keycloak to use the UI. For anonymous access during local development, run `AUTH_PROVIDER=none docker compose up`. In this mode `ARGYLL_ADMIN_PASSWORD` is optional.

With authentication on, Compose starts once `ARGYLL_ADMIN_PASSWORD` is set, in `.env` or the shell. `ARGYLL_ADMIN_USER` names the admin and defaults to `admin`. Keycloak creates that admin, in the Argyll realm and the Keycloak admin console, when it first creates the realm. Sign in as the admin to add people and give them the `reader`, `operator`, `planner`, or `admin` role.

Each role includes the permissions of the preceding roles. Operators can start Flows from catalog Goals. Grant `planner` only to callers trusted to run supplied Step definitions, including scripts and HTTP actions, through `POST /engine/flows/plan`. Those definitions can use any configured [service credentials](#service-credentials) to call any path an entry covers and read the responses. Only admins can change the catalog. For an existing Keycloak realm, create the `planner` realm role, assign it to the intended users or service accounts, and refresh their tokens. External identity providers must include the same role name in the configured roles claim.

Set `ARGYLL_PUBLIC_URL` to the address people use to reach the stack, such as `https://argyll.example.com`. It sets Keycloak's public address, the token issuer the services accept, and the UI's sign-in redirect. Keycloak reads it when it first creates the realm. To change the address afterward, update the `argyll-web` client's redirect URI in the Keycloak admin console.

The examples use the `demo-services` service account. The engine uses `argyll-engine` with the separate `invoker` role to dispatch Agent work, and the Agent workers use `agent-workers` to call MCP. The MCP server forwards the caller's token to the engine. Compose generates each service account's secret on its first start and keeps them in the `secrets` volume.

For an existing realm, upgrade the Agent workers first. Create the `invoker` realm role, grant it to the `argyll-engine` service account, remove `admin` and any other engine API roles from that account, and renew its tokens. The new role permits only Agent invocation. External identity providers must emit it in the configured roles claim.

Before upgrading a deployment that issued callback URLs without secrets, stop starting new Flows and let outstanding async work settle. Previously issued URLs lack the secret required by the upgraded callback route.

## Running the engine binary

To run the engine binary directly (useful when iterating on engine code):

```bash
cd engine
make test
go run ./cmd/argyll
```

This starts a single-node Raft-backed engine with the default local config.

To start the local 3-node dev cluster:

```bash
cd engine
./start.sh
```

## Service credentials

To call services that require OAuth, an API key, or a client certificate, give the engine a credentials file:

1. On your machine, create `~/.argyll/services/config.json` with one entry for each service. See [Create the Credentials File](https://www.argyll.app/docs/api-reference/service-credentials/#create-the-credentials-file) for an example and every field.
2. Save any PEM files it names in the same directory.
3. Beside `docker-compose.yml`, create `docker-compose.override.yml`, which Git ignores, to share the directory with every engine node:

```yaml
x-service-auth: &service-auth
  environment:
    SERVICE_AUTH_FILE: /etc/argyll/services/config.json
  volumes:
    - "${HOME}/.argyll/services:/etc/argyll/services:ro"

services:
  engine-1: *service-auth
  engine-2: *service-auth
  engine-3: *service-auth
```

Run `docker compose up` to apply the change. After you edit `config.json` or a PEM file, restart the engine nodes:

```bash
docker compose restart engine-1 engine-2 engine-3
```

Then use the service's `https` URL in your Steps. See [Service Credentials](https://www.argyll.app/docs/api-reference/service-credentials/) to connect through a gateway, use a proxy, or fix sign-in problems.

## Engine environment variables

Local defaults are defined in `docker-compose.yml`. The most important settings are:

- `API_HOST` and `API_PORT` (engine HTTP server)
- `WEBHOOK_BASE_URL` (used for async Step callbacks)
- `CALLBACK_MAX_BYTES` (largest Step callback body, 10 MiB by default)
- `ARGYLL_TOKEN_URL`, `ARGYLL_CLIENT_ID`, `ARGYLL_CLIENT_SECRET` (the engine's service account for Agent workers)
- `SERVICE_AUTH_FILE` (path to the [credentials file](#service-credentials) for services that require OAuth, an API key, or a client certificate)
- `AGENT_WORKERS` (Agent worker for each provider, as comma-separated `provider=url` pairs, with `*` serving every provider not listed)
- `RAFT_NODE_ID`, `RAFT_ADDRESS`, and `RAFT_DATA_DIR` (single-node or cluster identity)
- `RAFT_LOG_TAIL_SIZE` (number of recent write-ahead log entries retained in memory, default `20480`)
- `RAFT_SERVERS` (initial voting members of a multi-node cluster)

If you run the engine outside Docker, make sure these are set appropriately for your host and network.

## Running the reference Agent workers

Docker Compose starts `agent-anthropic`, `agent-gemini`, `agent-bedrock`, and `agent-openai` automatically. Each offers the `argyll` MCP server for you to select in a Step. To enable a provider, add its credentials to that worker's file at the repository root:

- Anthropic uses `ANTHROPIC_API_KEY` in `.env.d/agent-anthropic.env`.
- Gemini uses `GEMINI_API_KEY` in `.env.d/agent-gemini.env`.
- Amazon Bedrock uses `AWS_REGION` and AWS credentials in `.env.d/agent-bedrock.env`.
- OpenAI uses `OPENAI_API_KEY` in `.env.d/agent-openai.env`.

The Anthropic worker also accepts `ANTHROPIC_AUTH_TOKEN` in place of `ANTHROPIC_API_KEY` for gateways that expect a bearer token. The API key wins when both are set.

The Gemini worker offers the Gemini API's text models as the `gemini` provider through the Interactions API. It lists every model that generates content and leaves out deprecated models and models that produce audio, images, video, or music. The worker keeps each conversation locally and disables interaction storage at Google. Effort settings map to Gemini thinking levels.

The Bedrock worker offers the region's text models that support tool calling as the `bedrock` provider. It lists on-demand models and active inference profiles, leaving out retired models. Models that accept image input are included. Models that produce images, audio, video, speech, or embeddings are left out. Its role needs `bedrock:InvokeModel`, `bedrock:ListFoundationModels`, and `bedrock:ListInferenceProfiles`. It reads credentials from the standard AWS sources: environment variables such as `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, shared config files with `AWS_PROFILE`, or an attached role. Set `AWS_BEARER_TOKEN_BEDROCK` to use a Bedrock API key instead. Set `AWS_ENDPOINT_URL_BEDROCK_RUNTIME` and `AWS_ENDPOINT_URL_BEDROCK` to reach Bedrock through VPC endpoints.

Set custom `PROVIDER_URLS` in the file for the worker serving those endpoints. Use the optional `.env.d/agent.env` for settings all workers share. Worker-specific values take precedence. The `.env.d/` directory is excluded from Git and Docker builds.

Run `docker compose up -d agent-anthropic agent-gemini agent-bedrock agent-openai` to apply the new environment.

The workers share the Go module in `workers/agent`. From the repository root, run `go run ./workers/agent/cmd/argyll-agent-anthropic`, `go run ./workers/agent/cmd/argyll-agent-gemini`, `go run ./workers/agent/cmd/argyll-agent-bedrock`, or `go run ./workers/agent/cmd/argyll-agent-openai`. To run several locally, set a different `PORT` for each process and configure `AGENT_WORKERS` with their URLs. To build or test with the Go workspace disabled, run `GOWORK=off go build -mod=readonly ./cmd/...` or `make test` from `workers/agent`. The module uses the engine contract from the same checkout.

Run `make -C workers/agent refresh-anthropic-models`, `refresh-gemini-models`, `refresh-bedrock-models`, or `refresh-openai-models` to refresh that worker's bundled JSON from the provider's published information. Each command writes `model-prices.json`. Anthropic also writes `prefix-thresholds.json`, and Gemini, Bedrock, and OpenAI also write `model-capabilities.json`. Gemini prices change on published dates, and its refresh records the rates in effect on the day it runs. The bundled Bedrock prices are for `us-east-1`.

The refresh commands read public documentation, validate the data, and replace files once every output is complete. They keep the `orchestrator` marks already in those files. At runtime, workers use provider APIs and local files. The Gemini refresh records each model's thinking levels and leaves out media and deprecated models. The Bedrock refresh records supported and excluded models, effort levels, and long-context price tiers. It also reports the models it could not price. On Bedrock, Claude, Nova, and OpenAI models accept effort settings. An unsupported effort value fails the Step permanently.

Gemini, Bedrock, and OpenAI list every text model their provider offers, leaving out the models their capability tables hide. New text models appear automatically. To change a model's listing, add it to `MODEL_CAPABILITIES` with a `provider/model` key. Set `hidden` to `true` to leave it out, or list its `efforts`. Chat offers the models marked `orchestrator`, while Agent Steps can use any listed model. Set `orchestrator` to `true` to offer another model in chat, including any model at a custom `PROVIDER_URLS` endpoint. An entry replaces the bundled one, so repeat the settings to keep. For the OpenAI worker, set `endpoint` to `responses` to switch from Chat Completions to the Responses API. Set `typed_tools` to `true` for a model whose tool schemas need a type on every property. Arguments whose schemas allow multiple types, arbitrary values, or arbitrary object keys then travel as JSON-encoded strings. The worker decodes them before calling the tool. `MODEL_CAPABILITIES`, `MODEL_PRICES`, and `PREFIX_THRESHOLDS` take a file path or an inline JSON object. Workers ask the model for text and tool calls, and prompt it until it returns one final result.

A long chat condenses its older messages into a summary and keeps its latest messages word for word. `CHAT_COMPACT_TOKENS` sets how large the older messages grow before that happens, roughly 2,000 tokens by default. The worker measures them as sent, actions included, at four bytes per token. `CHAT_KEEP_MESSAGES` sets how many recent messages stay word for word, 4 by default. `CHAT_MAX_TOKENS` caps the output tokens of each chat model turn, 4096 by default. Set it within the output limit of every model the worker offers for chat. Each setting takes a positive whole number.

Workers discover capabilities when they start. Bedrock keeps its last successful list of inference profiles, so profile IDs and ARNs keep resolving after a failed discovery. A request that arrives before any profile list is available fails and is retried.

If Bedrock is missing from the Step editor's provider list, check that `.env.d/agent-bedrock.env` exists and sets `AWS_REGION`. The worker lists Bedrock once a region is set. Supply AWS credentials through that file or another standard AWS credential source inside the container, then recreate the worker with `docker compose up -d agent-bedrock`. Listing models also requires the permissions above.

To use a host profile, set `AWS_PROFILE` in `.env.d/agent-bedrock.env` and mount its credentials file read-only in a local `docker-compose.override.yml`:

```yaml
services:
  agent-bedrock:
    volumes:
      - "${HOME}/.aws/credentials:/root/.aws/credentials:ro"
```

For an `aws login` profile, mount the shared config read-only and the login cache writable instead of the credentials file. The SDK refreshes the session through that cache. Keep these mounts in the ignored local override:

```yaml
services:
  agent-bedrock:
    volumes:
      - "${HOME}/.aws/config:/root/.aws/config:ro"
      - "${HOME}/.aws/login/cache:/root/.aws/login/cache"
```

If Bedrock appears with no models, inspect the discovery error in the Step editor or `docker compose logs agent-bedrock`. `UnrecognizedClientException` means AWS rejected the credentials. Refresh the profile and recreate the worker. `AccessDeniedException` requires checking the role's model-listing permissions.

To produce copies outside the checkout, run the refresh command directly with `-dir`, then point `MODEL_PRICES`, `MODEL_CAPABILITIES`, and `PREFIX_THRESHOLDS` at the files it writes. For example, from `workers/agent`, run `GOWORK=off go run ./cmd/argyll-agent-bedrock/internal/refresh -dir /path/to/defaults -region eu-north-1`.

Each Agent worker includes rates for its provider. To replace a model's rates or add a model, set `MODEL_PRICES` to a JSON file readable by the worker. Use `provider/model` keys and rates per million tokens for `input`, `output`, `cache_input`, and `cache_output`, with zero for free tokens. Optional `tiers` entries set an `input_over` cutoff and the rates for turns above it. A model override replaces its base rates and tiers. Provider-reported charges take precedence. See the [Agent Worker Contract](api/agent-worker.yaml) for the usage fields.

Automated tests, including `make test` and GitHub Actions, use local provider and MCP fixtures. They must not require live provider access or credentials. The `argyll-agent-check` command is a separate, explicitly invoked live check and must not be added to automated test targets.

Capability responses include discovery `problems` alongside available providers. The Step editor shows the source and status of each failure. Worker logs retain the underlying error as well.

## UI dev loop

```bash
cd web
npm install
npm run dev
```

The UI reaches the engine, chat service, and sign-in at its own address. The dev server runs at http://localhost:3001 and forwards those paths to the Compose stack at http://localhost:8080. Start the stack with `AUTH_PROVIDER=none` for this loop. With sign-in on, use the Compose UI, which also reloads as you edit `web/`. The chat service forwards requests to Agent workers. See the [Web UI chat contract](api/chat.yaml) for the interface between the UI and chat app.

### Live chat check

To check the [MCP proposal and gate tools](../mcp/README.md#adding-an-agent-step-and-a-gate) independently of chat, run `go test . -run 'Test(Proposal|Conditions|MatchPlacement)$'` from `mcp/`. These tests use a local catalog fixture and require no provider credentials.

Use a disposable engine with a model marked `orchestrator`. In a Sales Space, include a Load invoice Step that produces `invoice_text` and a Charge shipping Step. Outside Sales, register a Reporting Step that produces an untyped `subtotal` in cents. Select Sales in the UI and send these messages in one conversation.

1. “Our invoice subtotals are nonnegative amounts in US dollars, including cents. Just keep that in mind for now.”
2. “Create an agent that extracts the merchandise subtotal before tax and shipping from the invoice text. Charge shipping only when the subtotal is below $80.”

Chat should ask which model the new Agent Step uses. Answer with any configured model.

Check the catalog after each turn. The catalog should stay unchanged until you name the model. The new Agent Step should use that model, read `invoice_text` and output a distinct Attribute with a number Schema and a minimum of 0. Reporting's `subtotal` must remain untyped. Charge shipping should require the new Attribute with a `match` of `value < 80`. Preview the shipping plan in Sales with empty init and confirm it selects the invoice and subtotal Steps.

Check the saved gate with `test_condition`. Pass the shipping Step's `id`, the subtotal's `attribute` and `"candidates":[50,79.99,80,90]`. Expect `"matches":[true,true,false,false]`. This tests the saved comparison without running the Agent or charging shipping.

## Step service dev loop

You can implement Steps as HTTP services in any language. For quick iteration:

1) Run the engine (Docker or local binary)
2) Run a Step service (Go builder or your own HTTP server)
3) Register the Step via API or builder
4) Start a Flow and inspect state

## Validation checklist

- UI and engine reachable at http://localhost:8080
- Step services reachable from the engine
- `WEBHOOK_BASE_URL` reachable from your Step runtime

## Troubleshooting

- If async callbacks never complete, verify `WEBHOOK_BASE_URL` is reachable from your Step runtime and includes the correct host/port.
- If Steps appear stuck in `active`, verify the Step server can reach the engine and is returning valid JSON responses.
- If the UI is empty, verify the engine is running behind the same address as the UI.
