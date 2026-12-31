"""Importing a revision again leaves only the files the remote Reservoir has."""

from __future__ import annotations

from collections.abc import AsyncIterator, Sequence
from pathlib import Path
from unittest.mock import AsyncMock, MagicMock, patch

import pytest

from ai.backend.common.artifact_storage import AbstractStorage
from ai.backend.common.data.storage.registries.types import FileObjectData, ModelTarget
from ai.backend.common.data.storage.types import ArtifactStorageImportStep
from ai.backend.common.dto.storage.response import VFSFileInfo, VFSListFilesResponse
from ai.backend.storage.config.unified import (
    ObjectStorageConfig,
    ReservoirConfig,
    VFSStorageConfig,
)
from ai.backend.storage.data.storage.types import ImportStepContext, StorageTarget
from ai.backend.storage.services.artifacts.reservoir import ReservoirDownloadStep
from ai.backend.storage.storages.object_storage import ObjectStorage
from ai.backend.storage.storages.storage_pool import StoragePool
from ai.backend.storage.storages.vfs_storage import VFSStorage

CONTENT = b"new"
REMOTE_FILES = ["org/m/v1/config.json", "org/m/v1/weights/new.bin"]


async def _stream_content(storage_name: str, filepath: str) -> AsyncIterator[bytes]:
    yield CONTENT


async def _stream_failure(storage_name: str, filepath: str) -> AsyncIterator[bytes]:
    raise ConnectionError
    yield


@pytest.fixture
def remote() -> MagicMock:
    files = [
        VFSFileInfo(
            name=Path(path).name, type="file", size=len(CONTENT), modified=0, created=0, path=path
        )
        for path in REMOTE_FILES
    ]
    return MagicMock(
        list_vfs_files=AsyncMock(return_value=VFSListFilesResponse(files=files)),
        download_vfs_file_streaming=_stream_content,
    )


@pytest.fixture
def vfs_storage(tmp_path: Path) -> VFSStorage:
    """Holds an earlier import of v1, another revision and another model."""
    for path in [
        "org/m/v1/config.json",
        "org/m/v1/weights/old.bin",
        "org/m/v1.1/old.bin",
        "org/other/v1/old.bin",
    ]:
        file = tmp_path / path
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_bytes(b"old")
    return VFSStorage("local", VFSStorageConfig(base_path=tmp_path))


def _step(storage: AbstractStorage, remote: MagicMock) -> ReservoirDownloadStep:
    return ReservoirDownloadStep(
        registry_configs={"reservoir": ReservoirConfig(endpoint="http://r", storage_name="remote")},
        download_storage=storage,
        manager_client_pool=MagicMock(get_or_create=MagicMock(return_value=remote)),
        redis_client=AsyncMock(),
    )


def _context(storage: AbstractStorage, storage_prefix: str | None = None) -> ImportStepContext:
    target = StorageTarget.from_storage_name("local")
    return ImportStepContext(
        model=ModelTarget(model_id="org/m", revision="v1"),
        registry_name="reservoir",
        storage_pool=StoragePool({"local": storage}),
        storage_step_mappings={
            ArtifactStorageImportStep.DOWNLOAD: target,
            ArtifactStorageImportStep.ARCHIVE: target,
        },
        step_metadata={},
        custom_storage_prefix=storage_prefix,
    )


def _files(base_path: Path) -> list[str]:
    return sorted(str(p.relative_to(base_path)) for p in base_path.rglob("*") if p.is_file())


async def test_vfs_file_gone_from_the_remote_is_deleted(
    tmp_path: Path, vfs_storage: VFSStorage, remote: MagicMock
) -> None:
    await _step(vfs_storage, remote).execute(_context(vfs_storage), None)

    assert _files(tmp_path) == sorted([*REMOTE_FILES, "org/m/v1.1/old.bin", "org/other/v1/old.bin"])


async def test_vfs_files_are_kept_when_the_download_fails(
    tmp_path: Path, vfs_storage: VFSStorage, remote: MagicMock
) -> None:
    remote.download_vfs_file_streaming = _stream_failure

    with pytest.raises(ConnectionError):
        await _step(vfs_storage, remote).execute(_context(vfs_storage), None)

    assert "org/m/v1/weights/old.bin" in _files(tmp_path)


async def test_vfs_files_under_a_custom_prefix_are_kept(
    tmp_path: Path, vfs_storage: VFSStorage, remote: MagicMock
) -> None:
    await _step(vfs_storage, remote).execute(_context(vfs_storage, "org/m/v1"), None)

    assert "org/m/v1/weights/old.bin" in _files(tmp_path)


@pytest.mark.parametrize(
    ("storage_prefix", "expected"), [(None, ["org/m/v1/weights/old.bin"]), ("org/m/v1", [])]
)
async def test_object_gone_from_the_remote_is_deleted(
    remote: MagicMock, storage_prefix: str | None, expected: Sequence[str]
) -> None:
    storage = ObjectStorage(
        "local",
        ObjectStorageConfig(
            endpoint="http://s3",
            region="region",
            access_key="access",
            secret_key="secret",
            buckets=["bucket"],
        ),
    )
    copied = [
        (FileObjectData(path=key, size=1, type="file", download_url=""), key)
        for key in REMOTE_FILES
    ]
    step = _step(storage, remote)

    with (
        patch.object(step, "_stream_bucket_to_bucket", AsyncMock(return_value=(copied, 2))),
        patch.object(
            storage,
            "list_objects_with_prefix",
            AsyncMock(return_value=[*REMOTE_FILES, "org/m/v1/weights/old.bin"]),
        ),
        patch.object(storage, "delete_file", AsyncMock()) as delete_file,
    ):
        await step.execute(_context(storage, storage_prefix), None)

    assert [call.args[0] for call in delete_file.await_args_list] == expected
