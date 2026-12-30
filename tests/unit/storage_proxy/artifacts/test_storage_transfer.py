"""A transfer fails when the files of the source storage cannot be listed."""

from __future__ import annotations

from pathlib import Path
from unittest.mock import AsyncMock, MagicMock, patch

import pytest

from ai.backend.storage.config.unified import ObjectStorageConfig, VFSStorageConfig
from ai.backend.storage.data.storage.types import StorageTarget
from ai.backend.storage.errors import StorageTransferError
from ai.backend.storage.services.artifacts.storage_transfer import StorageTransferManager
from ai.backend.storage.storages.object_storage import ObjectStorage
from ai.backend.storage.storages.storage_pool import StoragePool
from ai.backend.storage.storages.vfs_storage import VFSStorage


@pytest.fixture
def object_storage() -> ObjectStorage:
    return ObjectStorage(
        "object",
        ObjectStorageConfig(
            endpoint="http://s3",
            region="region",
            access_key="access",
            secret_key="secret",
            buckets=["bucket"],
        ),
    )


@pytest.fixture
def transfer_manager(tmp_path: Path, object_storage: ObjectStorage) -> StorageTransferManager:
    return StorageTransferManager(
        StoragePool({
            "object": object_storage,
            "source": VFSStorage("source", VFSStorageConfig(base_path=tmp_path / "source")),
            "dest": VFSStorage("dest", VFSStorageConfig(base_path=tmp_path / "dest")),
        })
    )


async def _transfer(manager: StorageTransferManager, source: str) -> int:
    return await manager.transfer_directory(
        source_storage=StorageTarget.from_storage_name(source),
        dest_storage=StorageTarget.from_storage_name("dest"),
        source_prefix="org/m/v1",
        dest_prefix="org/m/v1",
    )


async def test_object_storage_listing_failure_fails_the_transfer(
    transfer_manager: StorageTransferManager, object_storage: ObjectStorage
) -> None:
    s3_client = MagicMock(
        list_objects_with_prefix=AsyncMock(side_effect=RuntimeError("403 Forbidden"))
    )
    with patch.object(object_storage, "_get_s3_client", return_value=s3_client):
        with pytest.raises(StorageTransferError, match="403 Forbidden"):
            await _transfer(transfer_manager, "object")


async def test_vfs_listing_failure_fails_the_transfer(
    transfer_manager: StorageTransferManager, tmp_path: Path
) -> None:
    # The model directory links out of the storage, so its path cannot be resolved.
    outside = tmp_path / "outside"
    outside.mkdir()
    (outside / "config.json").write_text("{}")
    model_dir = tmp_path / "source" / "org" / "m"
    model_dir.mkdir(parents=True)
    (model_dir / "v1").symlink_to(outside)

    with pytest.raises(StorageTransferError, match="Path traversal not allowed"):
        await _transfer(transfer_manager, "source")
