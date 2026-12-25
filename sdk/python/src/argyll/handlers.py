"""Step execution context and server setup."""

import json
import os
import time
import traceback
from dataclasses import dataclass, field, replace
from http import HTTPStatus
from typing import TYPE_CHECKING, Any, Callable, Optional

import requests
from flask import Flask, jsonify, request

from ._validation import _mapped_name
from .errors import HTTPError, ResultRejectedError, WebhookError
from .types import (
    ActionMode,
    Args,
    AttributeRole,
    Metadata,
    ProblemDetails,
    Step,
    StepID,
)

if TYPE_CHECKING:
    from .builder import StepBuilder
    from .client import Client, FlowClient

_INITIAL_WEBHOOK_BACKOFF = 1
_MAX_WEBHOOK_RETRIES = 3
_LOST_CONNECTION = (
    requests.ConnectionError,
    requests.Timeout,
    requests.exceptions.ChunkedEncodingError,
)


@dataclass(frozen=True)
class StepContext:
    """Context provided to step handlers."""

    client: "FlowClient"
    step_id: StepID
    metadata: Metadata
    _compensate: Optional[Callable[[Args], None]] = field(
        default=None, repr=False, compare=False
    )


@dataclass(frozen=True)
class AsyncContext:
    """Context for async step execution with webhook support."""

    context: StepContext
    webhook_url: str

    @property
    def client(self) -> "FlowClient":
        """Get flow client."""
        return self.context.client

    @property
    def step_id(self) -> StepID:
        """Get step ID."""
        return self.context.step_id

    @property
    def metadata(self) -> Metadata:
        """Get metadata."""
        return self.context.metadata

    @property
    def flow_id(self) -> str:
        """Get flow ID."""
        return self.context.client.flow_id

    def success(self, outputs: Args) -> None:
        """Mark async step as successful.

        If the engine rejects the outputs, runs the step's compensate handler
        and raises ResultRejectedError.
        """
        try:
            self._send_webhook(outputs)
        except ResultRejectedError:
            if self.context._compensate is not None:
                self.context._compensate(outputs)
            raise

    def fail(self, error: str) -> None:
        """Mark async step as failed."""
        problem = ProblemDetails(status=422, detail=error)
        self._send_webhook(
            problem.to_dict(), content_type="application/problem+json"
        )

    def complete(self, outputs: Args) -> None:
        """Complete async step with output arguments."""
        self.success(outputs)

    def _send_webhook(
        self, body: Args, content_type: str = "application/json"
    ) -> None:
        """Send webhook to engine."""
        try:
            resp = self._post_webhook(body, content_type)
            resp.raise_for_status()
            status = resp.status_code
            if not HTTPStatus.OK <= status < HTTPStatus.MULTIPLE_CHOICES:
                raise WebhookError(f"Failed to send webhook: status {status}")
        except requests.RequestException as e:
            # The URL carries the callback secret, so neither it nor an
            # exception quoting it goes into the error
            response_status = (
                e.response.status_code if e.response is not None else None
            )
            detail = (
                f"status {response_status}"
                if response_status
                else type(e).__name__
            )
            error = (
                ResultRejectedError
                if response_status == HTTPStatus.CONFLICT
                else WebhookError
            )
            raise error(f"Failed to send webhook: {detail}") from None

    def _post_webhook(self, body: Args, content_type: str) -> requests.Response:
        """Post to the webhook, retrying lost connections and 503 responses."""
        attempt = 0
        while True:
            try:
                resp = requests.post(
                    self.webhook_url,
                    json=body,
                    headers={"Content-Type": content_type},
                    timeout=30,
                    allow_redirects=False,
                )
                if (
                    resp.status_code != HTTPStatus.SERVICE_UNAVAILABLE
                    or attempt == _MAX_WEBHOOK_RETRIES
                ):
                    return resp
            except _LOST_CONNECTION:
                if attempt == _MAX_WEBHOOK_RETRIES:
                    raise
            time.sleep(_INITIAL_WEBHOOK_BACKOFF * 2**attempt)
            attempt += 1


InvokeHandler = Callable[[StepContext, Args], Args]
CompensateHandler = Callable[[StepContext, Args], None]


def create_step_server(
    client: "Client",
    builder: "StepBuilder",
    invoke_handler: InvokeHandler,
    compensate_handler: Optional[CompensateHandler] = None,
) -> None:
    """Create and start Flask server for step execution."""
    port_str = os.getenv("STEP_PORT", "8081")
    port = int(port_str)
    hostname = os.getenv("STEP_HOSTNAME", "localhost")

    step_id = builder._id
    endpoint = f"http://{hostname}:{port}/{step_id}"
    health_endpoint = f"http://{hostname}:{port}/health"

    builder = builder.with_endpoint(endpoint).with_health_check(health_endpoint)

    compensate = builder._http.compensate if builder._http else None
    if compensate_handler is not None and not (
        compensate and compensate.endpoint
    ):
        compensate_url = f"http://{hostname}:{port}/{step_id}/compensate"
        builder = builder.with_compensate(compensate_url)

    step = builder.build()
    client.register_step(step)

    app = Flask(__name__)

    @app.route("/health", methods=["GET"])
    def health() -> Any:
        return jsonify({"status": "healthy", "service": step_id})

    @app.route(f"/{step_id}", methods=["POST"])
    def invoke_step() -> Any:
        try:
            arguments = request.get_json()
            if arguments is None:
                return _problem_response(400, "Invalid JSON")

            metadata = _metadata_from_headers()

            flow_id = metadata.get("flow_id", "")
            flow_client = client.flow(flow_id)

            ctx = StepContext(
                client=flow_client, step_id=step_id, metadata=metadata
            )
            if (
                compensate_handler is not None
                and step.http
                and step.http.compensate
                and step.http.compensate.mode == ActionMode.SYNC
            ):
                ctx = _with_compensate(ctx, step, compensate_handler, arguments)

            outputs = _invoke_with_recovery(ctx, invoke_handler, arguments)

            return jsonify(outputs)

        except HTTPError as e:
            return _problem_response(e.status_code, str(e))
        except Exception:
            tb = traceback.format_exc()
            print(f"Unhandled step server error: {tb}")
            return jsonify({"error": "Internal server error"}), 500

    if compensate_handler is not None:
        _ch = compensate_handler

        @app.route(f"/{step_id}/compensate", methods=["POST"])
        def compensate_step() -> Any:
            try:
                body = request.get_json()
                if body is None:
                    return _problem_response(400, "Invalid JSON")

                metadata = _metadata_from_headers()
                flow_id = metadata.get("flow_id", "")
                flow_client = client.flow(flow_id)

                ctx = StepContext(
                    client=flow_client,
                    step_id=step_id,
                    metadata=metadata,
                )

                _ch(ctx, body)
                return "", 204

            except HTTPError as e:
                return _problem_response(e.status_code, str(e))
            except Exception:
                tb = traceback.format_exc()
                print(f"Unhandled compensate handler error: {tb}")
                return _problem_response(500, "Internal server error")

    print(f"Starting step server: {step_id}")
    print(f"  Endpoint: {endpoint}")
    print(f"  Health: {health_endpoint}")

    app.run(host="0.0.0.0", port=port)


def _with_compensate(
    ctx: StepContext, step: Step, handler: CompensateHandler, args: Args
) -> StepContext:
    """Let an async success the engine rejects run the compensate handler."""
    inputs = _compensated_args(step, args, output=False)
    metadata = {k: v for k, v in ctx.metadata.items() if k != "webhook_url"}
    comp_ctx = replace(ctx, metadata=metadata)

    def compensate(outputs: Args) -> None:
        decoded = json.loads(json.dumps(outputs))
        selected = _compensated_args(step, decoded, output=True)
        handler(comp_ctx, {**inputs, **selected})

    return replace(ctx, _compensate=compensate)


def _compensated_args(step: Step, args: Args, output: bool) -> Args:
    """Select compensated arguments under their invocation names."""
    names = [
        _mapped_name(name, spec)
        for name, spec in step.attributes.items()
        if spec.compensated
        and spec.role != AttributeRole.META
        and (spec.role == AttributeRole.OUTPUT) == output
    ]
    return {name: args[name] for name in names if name in args}


def _invoke_with_recovery(
    ctx: StepContext, handler: InvokeHandler, args: Args
) -> Args:
    """Invoke the handler with error recovery."""
    try:
        return handler(ctx, args)
    except HTTPError:
        raise
    except Exception as e:
        tb = traceback.format_exc()
        print(f"Step handler error: {tb}")
        raise HTTPError(500, f"Step handler panicked: {e}") from e


def _metadata_from_headers() -> Metadata:
    """Build Argyll metadata from request headers."""
    metadata = {}
    header_map = {
        "Argyll-Flow-ID": "flow_id",
        "Argyll-Step-ID": "step_id",
        "Argyll-Work-Token": "work_token",
        "Argyll-Webhook-URL": "webhook_url",
    }
    for header, key in header_map.items():
        value = request.headers.get(header)
        if value:
            metadata[key] = value
    return metadata


def _problem_response(status: int, detail: str) -> Any:
    """Return an RFC 9457 problem response."""
    problem = ProblemDetails(status=status, detail=detail)
    resp = jsonify(problem.to_dict())
    resp.status_code = status
    resp.content_type = "application/problem+json"
    return resp
