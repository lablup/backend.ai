from __future__ import annotations

from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from dataclasses import dataclass
from typing import Any
from unittest.mock import AsyncMock, MagicMock, patch

import aiohttp
import pytest
from yarl import URL

from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.config.unified import VolumesConfig


@dataclass
class StorageScenario:
    manager: StorageSessionManager
    failures: dict[str, Exception]


@pytest.fixture
async def alive_and_dead_proxies() -> AsyncIterator[StorageScenario]:
    config = VolumesConfig.model_validate({
        "proxies": {
            name: {
                "client_api": "http://client:6021",
                "manager_api": f"http://{name}:6022",
                "secret": "test-secret",
                "ssl_verify": False,
            }
            for name in ("alive", "dead")
        },
    })
    failures: dict[str, Exception] = {}
    response = MagicMock(spec=aiohttp.ClientResponse)
    response.status = 200
    response.read = AsyncMock(return_value=b'{"volumes": [{"name": "vol"}]}')

    @asynccontextmanager
    async def send(method: str, url: URL, **kwargs: Any) -> AsyncIterator[MagicMock]:
        if str(url.origin()) in failures:
            raise failures[str(url.origin())]
        yield response

    session = MagicMock(spec=aiohttp.ClientSession)
    session.close = AsyncMock()
    session.request = MagicMock(side_effect=send)
    with (
        patch("ai.backend.manager.clients.storage_proxy.session_manager.aiohttp.TCPConnector"),
        patch(
            "ai.backend.manager.clients.storage_proxy.session_manager.aiohttp.ClientSession",
            return_value=session,
        ),
    ):
        manager = StorageSessionManager(config)
        try:
            yield StorageScenario(manager, failures)
        finally:
            await manager.aclose()


class TestGetAllVolumes:
    @pytest.mark.parametrize(
        "transport_error",
        [aiohttp.ClientConnectionError(), TimeoutError()],
        ids=["connection-error", "timeout"],
    )
    async def test_an_unreachable_proxy_is_left_out_and_the_others_are_listed(
        self,
        alive_and_dead_proxies: StorageScenario,
        transport_error: Exception,
    ) -> None:
        alive_and_dead_proxies.failures["http://dead:6022"] = transport_error

        volumes = await alive_and_dead_proxies.manager.get_all_volumes()

        assert [(proxy_name, volume["name"]) for proxy_name, volume in volumes] == [
            ("alive", "vol")
        ]
