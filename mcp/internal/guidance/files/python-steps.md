# Argyll Python SDK Step Patterns

Imports:
- from argyll import Client, StepContext

Hosted sync HTTP Step:
client.new_step().with_name("Greeting") \
    .required("name") \
    .output("greeting") \
    .start(handle_greeting)

Sync Step backed by an existing HTTP GET endpoint:
client.new_step().with_name("Lookup User") \
    .required("user_id") \
    .output("user") \
    .with_method("GET") \
    .with_endpoint("https://api.example.com/users/{user_id}") \
    .register()

Async Step:
- Add with_async_invoke().
- In the handler, create AsyncContext from the webhook URL in ctx.metadata, which is populated from the Argyll-Webhook-URL header, start background work, and call success or fail.
- Return {} immediately from the handler.
- For continued delivery on transient errors, call `async_ctx.success(outputs, retry_until_delivered=True)` in the background worker. Catch `ResultRejectedError` before `WebhookError`. Undo rejected work idempotently. For other delivery errors, keep the completed work, save its original outputs, and log the work token for reconciliation. Keep the callback URL secret.
