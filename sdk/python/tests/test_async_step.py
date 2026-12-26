"""Async example delivery."""

import threading
import time
from pathlib import Path
from unittest.mock import patch

import pytest
import requests
import responses

from argyll import AsyncContext, Client, StepContext


@pytest.mark.parametrize("status", [200, 400, 409])
@responses.activate
def test_report_success(monkeypatch, status):
    monkeypatch.syspath_prepend(Path(__file__).parents[1] / "examples")
    from async_step import handle_async_task

    url = "http://localhost/callback"
    ctx = StepContext(Client().flow("flow"), "task", {"webhook_url": url})
    monkeypatch.setattr(threading.Thread, "start", lambda thread: thread.run())
    delays = []

    def sleep(delay):
        assert len(responses.calls) < 8
        delays.append(delay)

    monkeypatch.setattr(time, "sleep", sleep)
    responses.add(responses.POST, url, body=requests.Timeout())
    for transient in [408, 429, 500, 502, 503, 504]:
        responses.add(responses.POST, url, status=transient)
    body = (
        {"type": "urn:argyll:problem:result-rejected"} if status == 409 else {}
    )
    responses.add(responses.POST, url, status=status, json=body)

    with patch.object(AsyncContext, "fail") as fail:
        handle_async_task(ctx, {"duration": 0})
        fail.assert_not_called()

    assert delays == [0, 1, 2, 4, 8, 16, 30, 30]
    assert len(responses.calls) == 8
    assert len({call.request.body for call in responses.calls}) == 1
