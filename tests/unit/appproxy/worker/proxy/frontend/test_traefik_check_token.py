"""The Traefik Go plugin asks the worker over its Unix socket whether an inference token may pass."""

from __future__ import annotations

import time
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import jwt
import pytest
from aiohttp import web
from aiohttp.test_utils import make_mocked_request
from multidict import CIMultiDict

from ai.backend.appproxy.worker.proxy.frontend.traefik import TraefikFrontend

_JWT_SECRET = "a" * 32
_CIRCUIT_ID = UUID("d0e6f60c-f375-4454-b4d3-e8ee202fa372")


@pytest.fixture
def exists() -> AsyncMock:
    return AsyncMock(return_value=0)


@pytest.fixture
def frontend(exists: AsyncMock) -> TraefikFrontend:
    root_context = MagicMock()
    root_context.local_config.secrets.jwt_secret = _JWT_SECRET
    root_context.local_config.proxy_worker.max_header_field_size = 8190
    root_context.valkey_live.exists = exists
    return TraefikFrontend(root_context)


def _token(circuit_id: UUID) -> str:
    claims = {"id": str(circuit_id), "jti": str(uuid4()), "exp": int(time.time()) + 600}
    return jwt.encode(claims, _JWT_SECRET, algorithm="HS256")


def _check_request(auth_header: str | None) -> web.Request:
    headers = CIMultiDict({"Authorization": auth_header} if auth_header else {})
    return make_mocked_request(
        "HEAD",
        f"/{_CIRCUIT_ID}/check-token",
        headers=headers,
        match_info={"circuit_id": str(_CIRCUIT_ID)},
    )


class TestCheckToken:
    async def test_token_not_revoked_passes(self, frontend: TraefikFrontend) -> None:
        resp = await frontend.check_token(_check_request(f"Bearer {_token(_CIRCUIT_ID)}"))

        assert resp.status == 204

    async def test_revoked_token_is_refused(
        self, frontend: TraefikFrontend, exists: AsyncMock
    ) -> None:
        exists.return_value = 1

        resp = await frontend.check_token(_check_request(f"Bearer {_token(_CIRCUIT_ID)}"))

        assert resp.status == 401

    @pytest.mark.parametrize(
        "auth_header",
        [None, "Basic abc", "Bearer not-a-jwt", f"Bearer {_token(uuid4())}"],
        ids=["missing", "other method", "invalid", "another circuit"],
    )
    async def test_token_failing_verification_is_refused(
        self, frontend: TraefikFrontend, exists: AsyncMock, auth_header: str | None
    ) -> None:
        resp = await frontend.check_token(_check_request(auth_header))

        assert resp.status == 401
        exists.assert_not_awaited()
