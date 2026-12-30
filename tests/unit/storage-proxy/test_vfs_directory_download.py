"""Downloading a VFS directory leaves no temporary tar file behind."""

from __future__ import annotations

import errno
import io
import tarfile
import tempfile
from pathlib import Path

import pytest

from ai.backend.storage.storages.vfs_storage import VFSDirectoryDownloadServerStreamReader


@pytest.fixture
def temp_dir(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    temp_dir = tmp_path / "temp"
    temp_dir.mkdir()
    monkeypatch.setattr(tempfile, "tempdir", str(temp_dir))
    return temp_dir


@pytest.fixture
def reader(tmp_path: Path) -> VFSDirectoryDownloadServerStreamReader:
    model_dir = tmp_path / "model"
    model_dir.mkdir()
    (model_dir / "config.json").write_bytes(b"{}")
    return VFSDirectoryDownloadServerStreamReader(model_dir, chunk_size=1024)


async def test_downloaded_directory(
    reader: VFSDirectoryDownloadServerStreamReader, temp_dir: Path
) -> None:
    content = b"".join([chunk async for chunk in reader.read()])

    with tarfile.open(fileobj=io.BytesIO(content)) as tar:
        assert tar.getnames() == [".", "./config.json"]
    assert list(temp_dir.iterdir()) == []


async def test_tar_creation_failure(
    reader: VFSDirectoryDownloadServerStreamReader,
    temp_dir: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    def fail(*args: object, **kwargs: object) -> None:
        raise OSError(errno.ENOSPC, "No space left on device")

    monkeypatch.setattr(tarfile.TarFile, "add", fail)

    with pytest.raises(OSError, match="No space left on device"):
        await anext(reader.read())

    assert list(temp_dir.iterdir()) == []
