import uuid
from collections.abc import Callable
from typing import Any

import pytest

from ai.backend.client import request
from ai.backend.client.exceptions import BackendAPIError
from ai.backend.client.request import Request
from ai.backend.client.session import AsyncSession

# module-level marker
pytestmark = pytest.mark.integration


async def test_auth() -> None:
    random_msg = uuid.uuid4().hex
    async with AsyncSession():
        request = Request("GET", "/auth")
        request.set_json({
            "echo": random_msg,
        })
        async with request.fetch() as resp:
            assert resp.status == 200
            data = await resp.json()
            assert data["authorized"] == "yes"
            assert data["echo"] == random_msg


async def test_auth_missing_signature(monkeypatch: Any) -> None:
    random_msg = uuid.uuid4().hex
    async with AsyncSession():
        rqst = Request("GET", "/auth")
        rqst.set_json({"echo": random_msg})
        # let it bypass actual signing
        noop_sign: Callable[..., tuple[dict[str, Any], None]] = lambda *args, **kwargs: ({}, None)
        monkeypatch.setattr(request, "generate_signature", noop_sign)
        with pytest.raises(BackendAPIError) as e:
            async with rqst.fetch():
                pass
        assert e.value.status == 401


async def test_auth_malformed() -> None:
    async with AsyncSession():
        request = Request("GET", "/auth")
        request.set_content(
            b"<this is not json>",
            content_type="application/json",
        )
        with pytest.raises(BackendAPIError) as e:
            async with request.fetch():
                pass
        assert e.value.status == 400


async def test_auth_missing_body() -> None:
    async with AsyncSession():
        request = Request("GET", "/auth")
        with pytest.raises(BackendAPIError) as e:
            async with request.fetch():
                pass
        assert e.value.status == 400


async def test_async_auth() -> None:
    random_msg = uuid.uuid4().hex
    async with AsyncSession():
        request = Request("GET", "/auth")
        request.set_json({
            "echo": random_msg,
        })
        async with request.fetch() as resp:
            assert resp.status == 200
            data = await resp.json()
            assert data["authorized"] == "yes"
            assert data["echo"] == random_msg
