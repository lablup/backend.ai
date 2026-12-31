"""A HuggingFace download continues after an interruption."""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator
from unittest.mock import AsyncMock, MagicMock

import aiohttp
import pytest
from aiohttp import web
from aiohttp.test_utils import TestServer

from ai.backend.storage.services.artifacts import huggingface
from ai.backend.storage.services.artifacts.huggingface import HuggingFaceFileDownloadStreamReader

CONTENT = bytes(range(64))
MAX_RETRIES = 8


class FlakyFileServer:
    """Serves one file. The first download stops halfway, then `outage` requests are disconnected."""

    outage: int
    download_count: int
    first_chunk_received: asyncio.Event

    def __init__(self) -> None:
        self.outage = 0
        self.download_count = 0
        self.first_chunk_received = asyncio.Event()

    async def handle(self, request: web.Request) -> web.StreamResponse:
        headers = {"ETag": '"v1"', "Accept-Ranges": "bytes"}
        is_first_probe = request.method == "HEAD" and self.download_count == 0
        if request.method == "GET":
            self.download_count += 1
            if self.download_count == 1:
                return await self._send_half(request, headers)
        if self.outage and not is_first_probe:
            self.outage -= 1
            if request.transport is not None:
                request.transport.close()
            return web.Response()

        if request.method == "HEAD":
            return web.Response(headers={**headers, "Content-Length": str(len(CONTENT))})
        start = request.http_range.start or 0
        return web.Response(status=206, body=CONTENT[start:], headers=headers)

    async def _send_half(self, request: web.Request, headers: dict[str, str]) -> web.StreamResponse:
        response = web.StreamResponse(
            headers={**headers, "Content-Length": str(len(CONTENT))},
        )
        await response.prepare(request)
        await response.write(CONTENT[: len(CONTENT) // 2])
        await self.first_chunk_received.wait()
        if request.transport is not None:
            request.transport.close()
        return response


class TestHuggingFaceDownloadRetry:
    @pytest.fixture(autouse=True)
    def short_backoff(self, monkeypatch: pytest.MonkeyPatch) -> None:
        sleep = asyncio.sleep

        async def _sleep(delay: float) -> None:
            await sleep(delay / 1000)

        monkeypatch.setattr(asyncio, "sleep", _sleep)

    @pytest.fixture
    def file_server(self) -> FlakyFileServer:
        return FlakyFileServer()

    @pytest.fixture
    async def reader(
        self, file_server: FlakyFileServer
    ) -> AsyncIterator[HuggingFaceFileDownloadStreamReader]:
        app = web.Application()
        app.router.add_route("*", "/file", file_server.handle)
        redis_client = MagicMock()
        redis_client.update_file_progress = AsyncMock()
        async with TestServer(app) as server:
            yield HuggingFaceFileDownloadStreamReader(
                url=str(server.make_url("/file")),
                chunk_size=8,
                max_retries=MAX_RETRIES,
                content_type=None,
                redis_client=redis_client,
                model_id="org/m",
                revision="main",
                file_path="file",
            )

    async def _download(
        self, reader: HuggingFaceFileDownloadStreamReader, file_server: FlakyFileServer
    ) -> bytes:
        content = b""
        async for chunk in reader.read():
            content += chunk
            file_server.first_chunk_received.set()
        return content

    @pytest.mark.parametrize("outage", [0, 4], ids=["back-at-once", "unreachable-for-a-while"])
    async def test_resumes_after_interruption(
        self,
        reader: HuggingFaceFileDownloadStreamReader,
        file_server: FlakyFileServer,
        outage: int,
    ) -> None:
        file_server.outage = outage

        assert await self._download(reader, file_server) == CONTENT

    async def test_resumes_after_the_connection_goes_silent(
        self,
        reader: HuggingFaceFileDownloadStreamReader,
        file_server: FlakyFileServer,
        monkeypatch: pytest.MonkeyPatch,
    ) -> None:
        monkeypatch.setattr(huggingface, "_DOWNLOAD_SOCK_READ_TIMEOUT", 0.1)

        try:
            async with asyncio.timeout(5):
                # The server holds the first download open until `first_chunk_received` is set.
                content = b"".join([chunk async for chunk in reader.read()])
        finally:
            file_server.first_chunk_received.set()

        assert content == CONTENT
        assert file_server.download_count == 2

    async def test_gives_up_after_max_retries(
        self, reader: HuggingFaceFileDownloadStreamReader, file_server: FlakyFileServer
    ) -> None:
        file_server.outage = 100

        with pytest.raises(aiohttp.ClientPayloadError, match="Exceeded retries"):
            await self._download(reader, file_server)
