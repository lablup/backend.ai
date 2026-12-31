"""A Reservoir model imported to a vfolder is written at the root of the vfolder."""

from __future__ import annotations

from collections.abc import AsyncIterator
from pathlib import Path, PurePosixPath
from unittest.mock import AsyncMock, MagicMock, patch
from uuid import uuid4

import pytest

from ai.backend.common.data.storage.registries.types import FileObjectData, ModelTarget
from ai.backend.common.data.storage.types import ArtifactStorageImportStep
from ai.backend.common.types import QuotaScopeID, QuotaScopeType, VFolderID
from ai.backend.storage.client.s3 import S3Client
from ai.backend.storage.config.unified import ReservoirConfig
from ai.backend.storage.data.storage.types import ImportStepContext, StorageTarget
from ai.backend.storage.errors import ArtifactStorageEmptyError
from ai.backend.storage.services.artifacts.reservoir import ReservoirDownloadStep
from ai.backend.storage.storages.storage_pool import StoragePool
from ai.backend.storage.storages.vfolder_storage import VFolderStorage

REMOTE_FILES = {
    "org/m/v1/config.json": b"{}",
    "org/m/v1/weights/model.bin": b"weights",
    "org/m/v1/empty.txt": b"",
}
FOLDER_FILES = {"config.json": b"{}", "weights/model.bin": b"weights", "empty.txt": b""}


@pytest.fixture
def folder_path(tmp_path: Path) -> Path:
    path = tmp_path / "folder"
    path.mkdir()
    return path


@pytest.fixture
def vfolder_storage(folder_path: Path) -> VFolderStorage:
    def sanitize_vfpath(vfolder_id: VFolderID, relpath: PurePosixPath) -> Path:
        return folder_path / relpath

    vfolder_id = VFolderID(QuotaScopeID(QuotaScopeType.USER, uuid4()), uuid4())
    volume = MagicMock(sanitize_vfpath=sanitize_vfpath)
    return VFolderStorage(name="vfolder_storage", volume=volume, vfolder_id=vfolder_id)


@pytest.fixture
def import_context(vfolder_storage: VFolderStorage) -> ImportStepContext:
    target = StorageTarget.from_storage(vfolder_storage)
    return ImportStepContext(
        model=ModelTarget(model_id="org/m", revision="v1"),
        registry_name="reservoir",
        storage_pool=StoragePool({}),
        storage_step_mappings=dict.fromkeys(ArtifactStorageImportStep, target),
        step_metadata={},
        custom_storage_prefix="/",
    )


@pytest.fixture
def manager_client() -> MagicMock:
    async def download(storage_name: str, filepath: str) -> AsyncIterator[bytes]:
        yield REMOTE_FILES[filepath]

    files = [
        FileObjectData(path=path, size=len(content), type="file", download_url="")
        for path, content in REMOTE_FILES.items()
    ]
    return MagicMock(
        list_vfs_files=AsyncMock(return_value=MagicMock(files=files)),
        download_vfs_file_streaming=download,
    )


@pytest.fixture
def s3_client() -> MagicMock:
    def download_stream(key: str, chunk_size: int) -> MagicMock:
        async def read() -> AsyncIterator[bytes]:
            yield REMOTE_FILES[key]

        return MagicMock(read=read)

    return MagicMock(spec=S3Client, download_stream=download_stream)


def _download_step(
    storage: VFolderStorage, manager_client: MagicMock, source_bucket: str | None
) -> ReservoirDownloadStep:
    return ReservoirDownloadStep(
        registry_configs={"reservoir": ReservoirConfig(endpoint="http://s3", storage_name="vfs")},
        download_storage=storage,
        manager_client_pool=MagicMock(get_or_create=MagicMock(return_value=manager_client)),
        redis_client=AsyncMock(),
        source_bucket=source_bucket,
    )


def _files_in(path: Path) -> dict[str, bytes]:
    return {
        str(file.relative_to(path)): file.read_bytes() for file in path.rglob("*") if file.is_file()
    }


async def test_import_from_vfs_storage(
    folder_path: Path,
    vfolder_storage: VFolderStorage,
    import_context: ImportStepContext,
    manager_client: MagicMock,
) -> None:
    step = _download_step(vfolder_storage, manager_client, source_bucket=None)

    result = await step.execute(import_context, None)

    manager_client.list_vfs_files.assert_awaited_once_with(storage_name="vfs", directory="org/m/v1")
    assert _files_in(folder_path) == FOLDER_FILES
    assert result.total_bytes == sum(map(len, REMOTE_FILES.values()))


async def test_import_from_object_storage(
    folder_path: Path,
    vfolder_storage: VFolderStorage,
    import_context: ImportStepContext,
    manager_client: MagicMock,
    s3_client: MagicMock,
) -> None:
    step = _download_step(vfolder_storage, manager_client, source_bucket="remote-bucket")
    sizes = {key: len(content) for key, content in REMOTE_FILES.items()}
    listing = AsyncMock(return_value=(list(sizes), sizes, sum(sizes.values())))

    with (
        patch(
            "ai.backend.storage.services.artifacts.reservoir.S3Client", return_value=s3_client
        ) as s3_client_class,
        patch.object(step, "_list_all_keys_and_sizes", listing),
    ):
        result = await step.execute(import_context, None)

    assert s3_client_class.call_args.kwargs["bucket_name"] == "remote-bucket"
    listing.assert_awaited_once_with(s3_client=s3_client, prefix="org/m/v1/")
    assert _files_in(folder_path) == FOLDER_FILES
    assert result.total_bytes == sum(sizes.values())


async def test_import_from_object_storage_without_the_model_fails(
    vfolder_storage: VFolderStorage,
    import_context: ImportStepContext,
    manager_client: MagicMock,
) -> None:
    step = _download_step(vfolder_storage, manager_client, source_bucket="remote-bucket")

    with (
        patch.object(step, "_list_all_keys_and_sizes", AsyncMock(return_value=([], {}, 0))),
        pytest.raises(ArtifactStorageEmptyError),
    ):
        await step.execute(import_context, None)
