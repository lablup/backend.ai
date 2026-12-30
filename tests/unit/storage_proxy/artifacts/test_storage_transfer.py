"""A transfer fails when the files of the source object storage cannot be listed."""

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
        ObjectStorageConfig.model_validate({
            "endpoint": "http://s3",
            "region": "region",
            "access_key": "access",
            "secret_key": "secret",
            "buckets": ["bucket"],
        }),
    )


@pytest.fixture
def transfer_manager(tmp_path: Path, object_storage: ObjectStorage) -> StorageTransferManager:
    return StorageTransferManager(
        StoragePool({
            "object": object_storage,
            "dest": VFSStorage("dest", VFSStorageConfig.model_validate({"base_path": tmp_path})),
        })
    )


async def test_object_storage_listing_failure_fails_the_transfer(
    transfer_manager: StorageTransferManager, object_storage: ObjectStorage
) -> None:
    s3_client = MagicMock(
        list_objects_with_prefix=AsyncMock(side_effect=RuntimeError("403 Forbidden"))
    )
    with patch.object(object_storage, "_get_s3_client", return_value=s3_client):
        with pytest.raises(StorageTransferError, match="403 Forbidden"):
            await transfer_manager.transfer_directory(
                source_storage=StorageTarget.from_storage_name("object"),
                dest_storage=StorageTarget.from_storage_name("dest"),
                source_prefix="org/m/v1",
                dest_prefix="org/m/v1",
            )
