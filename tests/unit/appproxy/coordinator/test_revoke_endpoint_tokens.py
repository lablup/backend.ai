"""``/v2/endpoints/bulk/tokens/revoke`` marks inference tokens revoked until they expire."""

from __future__ import annotations

import time
from http import HTTPStatus
from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import jwt
import pytest
from aiohttp import web

from ai.backend.appproxy.common.utils import revoked_token_key
from ai.backend.appproxy.coordinator.api.endpoint import revoke_endpoint_tokens
from ai.backend.appproxy.coordinator.server import exception_middleware

_API_SECRET = "appproxy-api-secret"
_JWT_SECRET = "a" * 32


class TestRevokeEndpointTokens:
    @pytest.fixture
    def store_live_data(self) -> AsyncMock:
        return AsyncMock()

    @pytest.fixture
    async def client(self, aiohttp_client: Any, store_live_data: AsyncMock) -> Any:
        app = web.Application(middlewares=[exception_middleware])
        root_ctx = MagicMock()
        root_ctx.local_config.secrets.api_secret = _API_SECRET
        root_ctx.local_config.secrets.jwt_secret = _JWT_SECRET
        root_ctx.valkey_live.store_live_data = store_live_data
        app["_root.context"] = root_ctx
        app.router.add_post("/v2/endpoints/bulk/tokens/revoke", revoke_endpoint_tokens)
        return await aiohttp_client(app)

    @pytest.fixture
    def live_token(self) -> str:
        claims = {"id": str(uuid4()), "jti": str(uuid4()), "exp": int(time.time()) + 600}
        return jwt.encode(claims, _JWT_SECRET, algorithm="HS256")

    @pytest.fixture
    def expired_token(self) -> str:
        claims = {"id": str(uuid4()), "jti": str(uuid4()), "exp": int(time.time()) - 60}
        return jwt.encode(claims, _JWT_SECRET, algorithm="HS256")

    async def _revoke(self, client: Any, tokens: list[str]) -> Any:
        return await client.post(
            "/v2/endpoints/bulk/tokens/revoke",
            json={"tokens": tokens},
            headers={"X-BackendAI-Token": _API_SECRET},
        )

    async def test_live_token_is_marked_until_it_expires(
        self, client: Any, store_live_data: AsyncMock, live_token: str
    ) -> None:
        resp = await self._revoke(client, [live_token])

        assert resp.status == HTTPStatus.OK
        claims = jwt.decode(live_token, _JWT_SECRET, algorithms=["HS256"])
        (store_call,) = store_live_data.await_args_list
        key, _ = store_call.args
        assert key == revoked_token_key(claims)
        # Kept 5 minutes past exp, for a worker whose clock lags behind.
        assert 600 + 300 - 2 <= store_call.kwargs["ex"] <= 600 + 300

    async def test_token_without_jti_is_marked_by_its_claims(
        self, client: Any, store_live_data: AsyncMock
    ) -> None:
        claims = {"id": str(uuid4()), "exp": int(time.time()) + 600}
        legacy_token = jwt.encode(claims, _JWT_SECRET, algorithm="HS256")

        resp = await self._revoke(client, [legacy_token])

        assert resp.status == HTTPStatus.OK
        (store_call,) = store_live_data.await_args_list
        key, _ = store_call.args
        assert key == revoked_token_key(claims)

    async def test_expired_token_is_skipped(
        self, client: Any, store_live_data: AsyncMock, expired_token: str
    ) -> None:
        resp = await self._revoke(client, [expired_token])

        assert resp.status == HTTPStatus.OK
        store_live_data.assert_not_awaited()

    async def test_token_signed_with_another_secret_is_skipped(
        self, client: Any, store_live_data: AsyncMock
    ) -> None:
        forged = jwt.encode(
            {"jti": str(uuid4()), "exp": int(time.time()) + 600}, "b" * 32, algorithm="HS256"
        )

        resp = await self._revoke(client, [forged])

        assert resp.status == HTTPStatus.OK
        store_live_data.assert_not_awaited()
