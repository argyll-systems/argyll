# Argyll Go SDK Step Patterns

Imports:
- github.com/argyll-systems/argyll/engine/pkg/api
- github.com/argyll-systems/argyll/sdk/go

Hosted sync HTTP step:
client.NewStep().WithName("Greeting").
    Required("name").
    Output("greeting").
    Start(handler)

Sync step backed by an existing HTTP GET endpoint:
client.NewStep().WithName("Lookup User").
    Required("user_id").
    Output("user").
    WithMethod("GET").
    WithEndpoint("https://api.example.com/users/{user_id}").
    Register(ctx)

Async step:
- Add WithAsyncInvoke().
- In the handler, create argyll.NewAsyncContext(ctx), start background work, and call Success or Fail.
- Return api.Args{} immediately from the handler.
- Check `errors.Is(err, argyll.ErrResultRejected)` before `argyll.ErrWebhookError`. Undo rejected work idempotently. On any other error, keep the completed work and its original outputs. Redeliver after connection failures and HTTP 408, 429, or 5xx, and investigate other failures. Log the work token and keep the callback URL secret.
