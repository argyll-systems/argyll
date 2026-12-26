# Argyll SDK Step Implementation Guidance

Use this guidance when implementing Argyll steps with the SDKs.

Core model:
- A step declares required inputs, optional inputs with defaults, outputs, type, and optional tags, predicates, memoization, retry/work config, and HTTP config.
- Service steps need an HTTP endpoint. Invocation and compensation each select sync or async mode independently. The default is sync and the default invocation method is POST.
- Supported configured HTTP methods are GET, POST, PUT, and DELETE.
- Invocation endpoint placeholders such as /users/{user_id} must name required inputs. Compensation endpoint placeholders must name compensated Attributes.
- Step HTTP endpoints receive input args directly and return output args directly. Error responses should use HTTP status codes and Problem Details.

SDK-hosted HTTP steps:
- Use Go Start(handler) or Python start(handler) when the SDK should register the step and run the step HTTP server.
- SDK-hosted servers handle POST step invocations.
- Use WithAsyncInvoke or with_async_invoke for async steps. The handler returns immediately and completes through the webhook/AsyncContext.
- On a rejected success, the reporting service must undo the work idempotently using the work token, even when a compensator is registered. For direct HTTP callbacks, require both HTTP 409 and problem type `urn:argyll:problem:result-rejected` to identify rejection.
- In Go, check `errors.Is(err, argyll.ErrResultRejected)` before `argyll.ErrWebhookError`. On any other error, retain the result. Redeliver after connection failures and HTTP 408, 429, or 5xx, and investigate other failures. The SDK retries transport failures and HTTP 503 up to three times after the first attempt.
- In Python, catch `ResultRejectedError` before `WebhookError`. Use `async_ctx.success(outputs, retry_until_delivered=True)` in a background worker to keep retrying lost connections, HTTP 408, 429, and 5xx with delays capped at 30 seconds. On any other `WebhookError`, retain the result and investigate. By default, the SDK retries lost connections and HTTP 503 up to three times.
- If the response is interrupted, keep the completed work in place and retry the same callback with the original outputs. Log the work token for reconciliation and keep the callback URL secret. Persist pending reports securely if retries must survive restarts.

Service steps backed by existing HTTP endpoints:
- Use Register/register with WithEndpoint/with_endpoint when another service already implements the HTTP endpoint.
- Use WithMethod/with_method for existing GET, PUT, or DELETE endpoints. POST can be omitted because it is the default.
- For `sdk_step_template`, use `step_type: "service"`, set `action_mode: "async"` for async invocation, and set `external: true` to generate this registration form.

Script and flow steps:
- Use WithScript/with_script plus Register/register for script steps.
- Use WithFlowGoals/with_flow_goals plus Register/register for sub-flow steps.
- Use WithFlowSpace/with_flow_space to restrict a child flow to a Space.
