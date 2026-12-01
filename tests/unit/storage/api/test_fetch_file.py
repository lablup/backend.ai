from __future__ import annotations

from collections.abc import AsyncIterator, Callable
from pathlib import Path, PurePosixPath
from unittest.mock import MagicMock
from uuid import uuid4

import pytest
from aiohttp import web
from aiohttp.test_utils import TestClient, TestServer

from ai.backend.common.types import VFolderID
from ai.backend.storage.api.manager import fetch_file


class _FakeVolume:
    """A volume whose ``read_file`` yields the given chunks, or raises the given error."""

    _chunks: list[bytes]
    _error: OSError | None

    def __init__(self, chunks: list[bytes], error: OSError | None = None) -> None:
        self._chunks = chunks
        self._error = error

    async def read_file(self, vfid: VFolderID, relpath: PurePosixPath) -> AsyncIterator[bytes]:
        if self._error is not None:
            raise self._error
        for chunk in self._chunks:
            yield chunk

    def strip_vfpath(self, vfid: VFolderID, path: Path) -> PurePosixPath:
        return PurePosixPath(path.name)


class TestFetchFile:
    @pytest.fixture
    def client_for(self) -> Callable[[_FakeVolume], TestClient[web.Request, web.Application]]:
        def _client(volume: _FakeVolume) -> TestClient[web.Request, web.Application]:
            app = web.Application()
            ctx = MagicMock()
            ctx.get_volume.return_value.__aenter__.return_value = volume
            app["ctx"] = ctx
            app.router.add_route("POST", "/folder/file/fetch", fetch_file)
            return TestClient(TestServer(app))

        return _client

    @pytest.fixture
    def body(self) -> dict[str, str]:
        return {
            "volume": "volume1",
            "vfid": str(VFolderID(None, uuid4())),
            "relpath": "deployment-config.yaml",
        }

    async def test_an_existing_file_is_sent(
        self,
        client_for: Callable[[_FakeVolume], TestClient[web.Request, web.Application]],
        body: dict[str, str],
    ) -> None:
        async with client_for(_FakeVolume([b"image: ", b"example"])) as client:
            resp = await client.post("/folder/file/fetch", json=body)

            assert resp.status == 200
            assert await resp.read() == b"image: example"

    async def test_a_missing_file_answers_with_an_empty_body(
        self,
        client_for: Callable[[_FakeVolume], TestClient[web.Request, web.Application]],
        body: dict[str, str],
    ) -> None:
        missing = _FakeVolume([], FileNotFoundError(2, "No such file or directory"))
        async with client_for(missing) as client:
            resp = await client.post("/folder/file/fetch", json=body)

            assert resp.status == 200
            assert await resp.read() == b""

    async def test_another_read_failure_answers_with_an_error(
        self,
        client_for: Callable[[_FakeVolume], TestClient[web.Request, web.Application]],
        body: dict[str, str],
    ) -> None:
        denied = _FakeVolume([], PermissionError(13, "Permission denied"))
        async with client_for(denied) as client:
            resp = await client.post("/folder/file/fetch", json=body)

            assert resp.status == 400
            assert (await resp.json())["msg"] == "Permission denied"
