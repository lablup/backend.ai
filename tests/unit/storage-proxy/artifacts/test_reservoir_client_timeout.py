"""A download from a remote Reservoir is limited by silence, not by how long it takes."""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator

import pytest
from aiohttp import web
from aiohttp.test_utils import TestServer

from ai.backend.storage.client.manager import ManagerHTTPClient, ManagerHTTPClientArgs
from ai.backend.storage.config.unified import ReservoirClientConfig

CHUNK = b"0123456789"
CHUNK_COUNT = 6
INTERVAL = 0.1


async def _send_slowly(request: web.Request) -> web.StreamResponse:
    response = web.StreamResponse()
    await response.prepare(request)
    for _ in range(CHUNK_COUNT):
        await response.write(CHUNK)
        await asyncio.sleep(INTERVAL)
    return response


@pytest.fixture
async def remote_manager() -> AsyncIterator[TestServer]:
    app = web.Application()
    app.router.add_post("/vfs-storages/remote/download", _send_slowly)
    server = TestServer(app)
    async with server:
        yield server


async def _download(server: TestServer, client_config: ReservoirClientConfig) -> bytes:
    client = ManagerHTTPClient(
        ManagerHTTPClientArgs(
            name="remote",
            endpoint=str(server.make_url("")),
            access_key="access",
            secret_key="secret",
            api_version="v9.20250722",
            client_config=client_config,
        )
    )
    try:
        return b"".join([
            chunk async for chunk in client.download_vfs_file_streaming("remote", "big.bin")
        ])
    finally:
        await client.cleanup()


def test_default_limits_only_the_silence() -> None:
    config = ReservoirClientConfig.model_validate({})

    assert config.timeout_total is None
    assert config.timeout_sock_read == 300.0


async def test_download_longer_than_the_read_timeout_succeeds(remote_manager: TestServer) -> None:
    config = ReservoirClientConfig.model_validate({"timeout-sock-read": INTERVAL * 3})

    assert await _download(remote_manager, config) == CHUNK * CHUNK_COUNT


async def test_silent_download_is_given_up(remote_manager: TestServer) -> None:
    config = ReservoirClientConfig.model_validate({"timeout-sock-read": INTERVAL / 2})

    with pytest.raises(TimeoutError):
        await _download(remote_manager, config)
