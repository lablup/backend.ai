from __future__ import annotations

import hashlib
import json
import time
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import jwt
import pytest
from aiohttp import web
from aiohttp.test_utils import make_mocked_request
from multidict import CIMultiDict

from ai.backend.appproxy.common.errors import InvalidCredentials
from ai.backend.appproxy.worker.proxy.frontend.http.port import PortFrontend
from ai.backend.appproxy.worker.types import Circuit, InferenceAppInfo

_JWT_SECRET = "a" * 32
_CIRCUIT_ID = UUID("d0e6f60c-f375-4454-b4d3-e8ee202fa372")


@pytest.fixture
def exists() -> AsyncMock:
    return AsyncMock(return_value=0)


@pytest.fixture
def frontend(exists: AsyncMock) -> PortFrontend:
    root_context = MagicMock()
    root_context.local_config.secrets.jwt_secret = _JWT_SECRET
    root_context.valkey_live.exists = exists
    return PortFrontend(root_context=root_context)


@pytest.fixture
def inference_backend() -> MagicMock:
    circuit = MagicMock(spec=Circuit)
    circuit.open_to_public = False
    circuit.id = _CIRCUIT_ID
    circuit.app_info = MagicMock(spec=InferenceAppInfo)
    return MagicMock(circuit=circuit)


def _request_with(token: str) -> web.Request:
    return make_mocked_request(
        "POST", "/", headers=CIMultiDict({"Authorization": f"Bearer {token}"})
    )


def _token(*, jti: str | None) -> str:
    claims: dict[str, str | int] = {"id": str(_CIRCUIT_ID), "exp": int(time.time()) + 600}
    if jti is not None:
        claims["jti"] = jti
    return jwt.encode(claims, _JWT_SECRET, algorithm="HS256")


class TestInferenceTokenRevocation:
    async def test_token_not_revoked_passes(
        self, frontend: PortFrontend, inference_backend: MagicMock, exists: AsyncMock
    ) -> None:
        jti = str(uuid4())

        await frontend.ensure_credential(
            _request_with(_token(jti=jti)), MagicMock(), inference_backend
        )

        exists.assert_awaited_once_with([f"appproxy:token:revoked:{jti}"])

    async def test_revoked_token_is_rejected(
        self, frontend: PortFrontend, inference_backend: MagicMock, exists: AsyncMock
    ) -> None:
        exists.return_value = 1

        with pytest.raises(InvalidCredentials, match="E20015"):
            await frontend.ensure_credential(
                _request_with(_token(jti=str(uuid4()))), MagicMock(), inference_backend
            )

    async def test_token_without_jti_is_checked_by_its_claims(
        self, frontend: PortFrontend, inference_backend: MagicMock, exists: AsyncMock
    ) -> None:
        token = _token(jti=None)

        await frontend.ensure_credential(_request_with(token), MagicMock(), inference_backend)

        claims = jwt.decode(token, _JWT_SECRET, algorithms=["HS256"])
        digest = hashlib.sha256(
            json.dumps(claims, sort_keys=True, separators=(",", ":")).encode()
        ).hexdigest()
        exists.assert_awaited_once_with([f"appproxy:token:revoked:{digest}"])

    async def test_revoked_token_without_jti_is_rejected_in_another_encoding(
        self, frontend: PortFrontend, inference_backend: MagicMock, exists: AsyncMock
    ) -> None:
        token = _token(jti=None)
        await frontend.ensure_credential(_request_with(token), MagicMock(), inference_backend)
        (revoked_key,) = exists.await_args_list[0].args[0]
        exists.side_effect = lambda keys: int(revoked_key in keys)

        with pytest.raises(InvalidCredentials, match="E20015"):
            await frontend.ensure_credential(
                _request_with(token + "="), MagicMock(), inference_backend
            )
