"""A HuggingFace download continues after an interruption, or fails without corrupting the file."""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator
from unittest.mock import AsyncMock, MagicMock

import aiohttp
import pytest
from aiohttp import web
from aiohttp.test_utils import TestServer

from ai.backend.storage.errors import ArtifactImportError
from ai.backend.storage.services.artifacts.huggingface import HuggingFaceFileDownloadStreamReader

CONTENT = bytes(range(64))
CHANGED_CONTENT = bytes(reversed(range(64)))
MAX_RETRIES = 8

# In place of an HTTP status: the connection is closed without a response
DISCONNECT = 0


class FlakyFileServer:
    """Serves one file. The first download stops halfway, then `outage` answers the next requests."""

    content: bytes
    etag: str
    supports_ranges: bool
    cut_first_download: bool
    changes_after_cut: bool
    outage: list[int]
    download_count: int
    first_chunk_received: asyncio.Event

    def __init__(self) -> None:
        self.content = CONTENT
        self.etag = '"v1"'
        self.supports_ranges = True
        self.cut_first_download = True
        self.changes_after_cut = False
        self.outage = []
        self.download_count = 0
        self.first_chunk_received = asyncio.Event()

    async def handle(self, request: web.Request) -> web.StreamResponse:
        headers = {"ETag": self.etag}
        if self.supports_ranges:
            headers["Accept-Ranges"] = "bytes"

        is_first_probe = request.method == "HEAD" and self.download_count == 0
        if request.method == "GET":
            self.download_count += 1
            if self.cut_first_download and self.download_count == 1:
                return await self._send_half(request, headers)
        if self.outage and not is_first_probe:
            status = self.outage.pop(0)
            if status != DISCONNECT:
                return web.Response(status=status)
            if request.transport is not None:
                request.transport.close()
            return web.Response()

        if request.method == "HEAD":
            return web.Response(headers={**headers, "Content-Length": str(len(self.content))})
        if self.supports_ranges and (start := request.http_range.start):
            return web.Response(status=206, body=self.content[start:], headers=headers)
        return web.Response(body=self.content, headers=headers)

    async def _send_half(self, request: web.Request, headers: dict[str, str]) -> web.StreamResponse:
        response = web.StreamResponse(
            headers={**headers, "Content-Length": str(len(self.content))},
        )
        await response.prepare(request)
        await response.write(self.content[: len(self.content) // 2])
        await self.first_chunk_received.wait()
        if self.changes_after_cut:
            self.content = CHANGED_CONTENT
            self.etag = '"v2"'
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

    @pytest.mark.parametrize(
        "outage",
        [[], [DISCONNECT] * 4, [503] * 4],
        ids=["back-at-once", "unreachable-for-a-while", "5xx-for-a-while"],
    )
    async def test_resumes_after_interruption(
        self,
        reader: HuggingFaceFileDownloadStreamReader,
        file_server: FlakyFileServer,
        outage: list[int],
    ) -> None:
        file_server.outage = outage

        assert await self._download(reader, file_server) == CONTENT

    async def test_retries_download_refused_with_server_error(
        self, reader: HuggingFaceFileDownloadStreamReader, file_server: FlakyFileServer
    ) -> None:
        file_server.cut_first_download = False
        file_server.outage = [503]

        assert await self._download(reader, file_server) == CONTENT

    async def test_does_not_retry_client_error(
        self, reader: HuggingFaceFileDownloadStreamReader, file_server: FlakyFileServer
    ) -> None:
        file_server.cut_first_download = False
        file_server.outage = [404]

        with pytest.raises(aiohttp.ClientResponseError):
            await self._download(reader, file_server)

        assert file_server.download_count == 1

    async def test_gives_up_after_max_retries(
        self, reader: HuggingFaceFileDownloadStreamReader, file_server: FlakyFileServer
    ) -> None:
        file_server.outage = [503] * 100

        with pytest.raises(aiohttp.ClientPayloadError, match="Exceeded retries"):
            await self._download(reader, file_server)

        assert len(file_server.outage) == 100 - MAX_RETRIES

    async def test_fails_when_server_does_not_support_ranges(
        self, reader: HuggingFaceFileDownloadStreamReader, file_server: FlakyFileServer
    ) -> None:
        file_server.supports_ranges = False

        with pytest.raises(ArtifactImportError):
            await self._download(reader, file_server)

    async def test_fails_when_file_changed_during_interruption(
        self, reader: HuggingFaceFileDownloadStreamReader, file_server: FlakyFileServer
    ) -> None:
        file_server.changes_after_cut = True

        with pytest.raises(ArtifactImportError):
            await self._download(reader, file_server)
