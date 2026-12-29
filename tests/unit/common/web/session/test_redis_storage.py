from __future__ import annotations

import json
from collections.abc import AsyncIterator
from typing import Any, override
from unittest.mock import MagicMock

import pytest
from aiohttp import web
from aiohttp.test_utils import make_mocked_request

from ai.backend.common.clients.valkey_client.client import (
    AbstractValkeyClient,
    create_valkey_client,
)
from ai.backend.common.clients.valkey_client.valkey_session.client import ValkeySessionClient
from ai.backend.common.typed_validators import HostPortPair as HostPortPairModel
from ai.backend.common.types import ValkeyTarget
from ai.backend.common.web.session import get_time
from ai.backend.common.web.session.redis_storage import RedisStorage

COOKIE_NAME = "AIOHTTP_SESSION"


def _stored_data() -> dict[str, Any]:
    now = get_time()
    return {
        "created": now,
        "expiration_dt": now + 3600,
        "session": {"authenticated": True, "token": {"type": "keypair"}},
    }


class _ChangedAfterReadSessionClient(ValkeySessionClient):
    """Writes another value right after each read, as a concurrent write landing in between."""

    @override
    async def get_session_data(self, session_key: str) -> bytes | None:
        data = await super().get_session_data(session_key)
        await self.set_session_data(session_key, "{}", 60)
        return data


@pytest.fixture
async def raw_client(
    redis_container: tuple[str, HostPortPairModel],
) -> AsyncIterator[AbstractValkeyClient]:
    client = create_valkey_client(
        valkey_target=ValkeyTarget(addr=redis_container[1].address),
        db_id=0,
        human_readable_name="test.session",
    )
    await client.connect()
    try:
        yield client
    finally:
        await client.disconnect()


@pytest.fixture
def session_client(raw_client: AbstractValkeyClient) -> ValkeySessionClient:
    return ValkeySessionClient(raw_client)


class TestUpdateSession:
    @pytest.fixture
    def storage(self, session_client: ValkeySessionClient) -> RedisStorage:
        return RedisStorage(session_client, cookie_name=COOKIE_NAME, max_age=3600)

    @pytest.fixture
    def storage_key(self, test_case_ns: str) -> str:
        return f"{COOKIE_NAME}_{test_case_ns}"

    @pytest.fixture
    def request_with_session_id(self, test_case_ns: str) -> web.Request:
        app = web.Application()
        app["config"] = MagicMock(session=MagicMock(login_session_extension_sec=None))
        return make_mocked_request(
            "GET", "/", headers={"X-BackendAI-SessionID": test_case_ns}, app=app
        )

    async def test_the_values_are_set_on_the_stored_session(
        self,
        storage: RedisStorage,
        session_client: ValkeySessionClient,
        storage_key: str,
        request_with_session_id: web.Request,
    ) -> None:
        await session_client.set_session_data(storage_key, json.dumps(_stored_data()), 60)

        await storage.update_session(
            request_with_session_id, web.Response(), {"api_endpoints": {"app1": "http://manager"}}
        )

        stored = await session_client.get_session_data(storage_key)
        assert stored is not None
        assert json.loads(stored)["session"] == {
            "authenticated": True,
            "token": {"type": "keypair"},
            "api_endpoints": {"app1": "http://manager"},
        }

    async def test_an_empty_session_is_not_written(
        self,
        storage: RedisStorage,
        session_client: ValkeySessionClient,
        storage_key: str,
        request_with_session_id: web.Request,
    ) -> None:
        await session_client.set_session_data(storage_key, "{}", 60)

        await storage.update_session(
            request_with_session_id, web.Response(), {"api_endpoints": {"app1": "http://manager"}}
        )

        assert await session_client.get_session_data(storage_key) == b"{}"

    async def test_a_change_between_the_read_and_the_write_is_kept(
        self,
        raw_client: AbstractValkeyClient,
        session_client: ValkeySessionClient,
        storage_key: str,
        request_with_session_id: web.Request,
    ) -> None:
        await session_client.set_session_data(storage_key, json.dumps(_stored_data()), 60)
        storage = RedisStorage(
            _ChangedAfterReadSessionClient(raw_client), cookie_name=COOKIE_NAME, max_age=3600
        )

        await storage.update_session(
            request_with_session_id, web.Response(), {"api_endpoints": {"app1": "http://manager"}}
        )

        assert await session_client.get_session_data(storage_key) == b"{}"
