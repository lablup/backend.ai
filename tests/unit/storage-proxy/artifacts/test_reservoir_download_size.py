"""A file received from a remote Reservoir must be as large as the remote reported."""

from __future__ import annotations

from collections.abc import AsyncIterator
from pathlib import Path
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.storage.errors.object import ArtifactImportError
from ai.backend.storage.services.artifacts.reservoir import ReservoirVFSFileDownloader

CONTENT = b"0123456789"


async def _stream_content(storage_name: str, filepath: str) -> AsyncIterator[bytes]:
    yield CONTENT


@pytest.fixture
def downloader() -> ReservoirVFSFileDownloader:
    return ReservoirVFSFileDownloader(
        client=MagicMock(download_vfs_file_streaming=_stream_content),
        storage_name="remote",
        redis_client=AsyncMock(),
        model_id="org/m",
        revision="main",
    )


async def test_complete_file_is_saved(
    tmp_path: Path, downloader: ReservoirVFSFileDownloader
) -> None:
    local_path = tmp_path / "model.bin"

    received = await downloader.download_file("org/m/main/model.bin", local_path, len(CONTENT))

    assert received == len(CONTENT)
    assert local_path.read_bytes() == CONTENT


async def test_incomplete_file_fails_the_download(
    tmp_path: Path, downloader: ReservoirVFSFileDownloader
) -> None:
    with pytest.raises(ArtifactImportError):
        await downloader.download_file(
            "org/m/main/model.bin", tmp_path / "model.bin", len(CONTENT) + 1
        )
