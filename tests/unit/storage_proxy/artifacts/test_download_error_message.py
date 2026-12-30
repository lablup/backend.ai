"""The download progress keeps the reason why a file failed to download."""

from __future__ import annotations

from collections.abc import AsyncIterator, Awaitable, Callable
from pathlib import Path
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import aiohttp
import pytest

from ai.backend.storage.services.artifacts.huggingface import HuggingFaceFileDownloadStreamReader
from ai.backend.storage.services.artifacts.reservoir import (
    BucketCopyOptions,
    ReservoirS3FileDownloadStreamReader,
    ReservoirVFSFileDownloader,
)

FILE_SIZE = 3


@pytest.fixture
def redis_client() -> MagicMock:
    client = MagicMock()
    client.update_file_progress = AsyncMock()
    return client


def _last_progress(redis_client: MagicMock) -> dict[str, Any]:
    """The value left in Valkey, which each update overwrites."""
    kwargs = redis_client.update_file_progress.await_args.kwargs
    return {key: kwargs.get(key) for key in ("current_bytes", "success", "error_message")}


async def _chunks(content: bytes, error: Exception | None) -> AsyncIterator[bytes]:
    yield content
    if error is not None:
        raise error


async def _download_from_s3(
    redis_client: MagicMock, _dir: Path, content: bytes, error: Exception | None
) -> None:
    s3_client = MagicMock()
    s3_client.download_stream.return_value.read = lambda: _chunks(content, error)
    reader = ReservoirS3FileDownloadStreamReader(
        src_s3_client=s3_client,
        key="a.bin",
        size=FILE_SIZE,
        options=BucketCopyOptions(concurrency=1, progress_log_interval_bytes=0),
        download_chunk_size=1,
        content_type=None,
        redis_client=redis_client,
        model_id="org/m",
        revision="main",
    )
    async for _ in reader.read():
        pass


async def _download_from_vfs(
    redis_client: MagicMock, dir: Path, content: bytes, error: Exception | None
) -> None:
    manager_client = MagicMock()
    manager_client.download_vfs_file_streaming = lambda *_: _chunks(content, error)
    downloader = ReservoirVFSFileDownloader(
        client=manager_client,
        storage_name="vfs",
        redis_client=redis_client,
        model_id="org/m",
        revision="main",
    )
    await downloader.download_file("a.bin", dir / "a.bin", FILE_SIZE)


type Download = Callable[[MagicMock, Path, bytes, Exception | None], Awaitable[None]]


@pytest.mark.parametrize("download", [_download_from_s3, _download_from_vfs], ids=["s3", "vfs"])
@pytest.mark.parametrize(
    ("content", "error", "message"),
    [
        (b"a", RuntimeError("connection closed"), "connection closed"),
        (b"a", TimeoutError(), "TimeoutError()"),
        (b"abc", RuntimeError("connection closed"), "connection closed"),
    ],
    ids=["partial", "empty-message", "after-all-bytes"],
)
async def test_failed_reservoir_download_keeps_the_error_message(
    redis_client: MagicMock,
    tmp_path: Path,
    download: Download,
    content: bytes,
    error: Exception,
    message: str,
) -> None:
    with pytest.raises(type(error)):
        await download(redis_client, tmp_path, content, error)

    assert _last_progress(redis_client) == {
        "current_bytes": len(content),
        "success": False,
        "error_message": message,
    }


@pytest.mark.parametrize("download", [_download_from_s3, _download_from_vfs], ids=["s3", "vfs"])
async def test_completed_reservoir_download_has_no_error_message(
    redis_client: MagicMock, tmp_path: Path, download: Download
) -> None:
    await download(redis_client, tmp_path, b"abc", None)

    assert _last_progress(redis_client) == {
        "current_bytes": FILE_SIZE,
        "success": True,
        "error_message": None,
    }


async def test_failed_huggingface_download_keeps_the_error_message(
    redis_client: MagicMock, monkeypatch: pytest.MonkeyPatch
) -> None:
    reader = HuggingFaceFileDownloadStreamReader(
        url="http://mirror/a.bin",
        chunk_size=1,
        max_retries=0,
        content_type=None,
        redis_client=redis_client,
        model_id="org/m",
        revision="main",
        file_path="a.bin",
        token=None,
    )
    monkeypatch.setattr(
        reader,
        "_probe_head",
        AsyncMock(return_value=MagicMock(total=FILE_SIZE, etag=None, accept_ranges=False)),
    )
    monkeypatch.setattr(
        aiohttp.ClientSession,
        "get",
        MagicMock(side_effect=aiohttp.ClientPayloadError("connection closed")),
    )

    with pytest.raises(aiohttp.ClientPayloadError):
        async for _ in reader.read():
            pass

    assert _last_progress(redis_client) == {
        "current_bytes": 0,
        "success": False,
        "error_message": "Exceeded retries while downloading http://mirror/a.bin at offset=0",
    }
