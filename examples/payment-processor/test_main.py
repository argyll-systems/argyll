"""Payment reporting and refunds."""

from unittest.mock import patch

import main
import pytest
import requests
import responses

from argyll import (
    AsyncContext,
    Client,
    ResultRejectedError,
    StepContext,
    WebhookError,
)


@pytest.fixture
def payment(monkeypatch):
    token = "payment"
    ctx = StepContext(
        Client().flow("flow"),
        "charge",
        {"webhook_url": "http://localhost/callback", "work_token": token},
    )
    monkeypatch.setattr(main, "payments", {})
    monkeypatch.setattr(main, "refunds", set())
    monkeypatch.setattr(main, "reporting", set())
    monkeypatch.setattr(
        main.threading.Thread, "start", lambda thread: thread.run()
    )
    monkeypatch.setattr(main.time, "sleep", lambda _: None)
    monkeypatch.setattr(main.random, "random", lambda: 0)
    args = {"order": {"id": "order", "grand_total": 37}}
    return ctx, args


@pytest.mark.parametrize("rejected_on_retry", [False, True])
def test_rejected_payment(payment, rejected_on_retry, caplog):
    ctx, args = payment
    with patch.object(AsyncContext, "success") as report:
        if rejected_on_retry:
            report.side_effect = WebhookError(ctx.metadata["webhook_url"])
            main.handle_payment(ctx, args)
            token = ctx.metadata["work_token"]
            payment_id = main.payments[token]["payment_result"]["payment_id"]
            assert "Payment report unresolved. No refund issued." in caplog.text
            assert f"payment_id={payment_id} token={token}" in caplog.text
            assert ctx.metadata["webhook_url"] not in caplog.text
            assert not main.refunds
        report.side_effect = ResultRejectedError("discarded")
        main.handle_payment(ctx, args)
        main.handle_payment(ctx, args)
    assert main.refunds == {ctx.metadata["work_token"]}


@pytest.mark.parametrize("status", [200, 400, 409])
@responses.activate
def test_interrupted_report(monkeypatch, payment, status, caplog):
    ctx, args = payment
    token = ctx.metadata["work_token"]
    url = ctx.metadata["webhook_url"]

    def sleep(_):
        if len(responses.calls) == 1:
            main.handle_payment(ctx, args)
            assert len(responses.calls) == 1
        assert len(responses.calls) <= 5
        if len(responses.calls) < 5:
            assert not main.refunds

    monkeypatch.setattr(main.time, "sleep", sleep)
    for _ in range(4):
        responses.add(responses.POST, url, body=requests.ConnectionError())
    body = (
        {"type": "urn:argyll:problem:result-rejected"} if status == 409 else {}
    )
    responses.add(responses.POST, url, status=status, json=body)
    main.handle_payment(ctx, args)
    assert len(responses.calls) == 5
    assert len({call.request.body for call in responses.calls}) == 1
    assert main.refunds == ({token} if status == 409 else set())
    assert ("Payment report unresolved" in caplog.text) == (status == 400)
    assert not main.reporting
