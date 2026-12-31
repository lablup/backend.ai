"""Importing a revision leaves out revisions whose name starts with the same characters."""

from __future__ import annotations

from collections.abc import AsyncIterator
from pathlib import Path
from typing import Any
from unittest.mock import AsyncMock, MagicMock, patch

import pytest

from ai.backend.common.data.storage.registries.types import ModelTarget
from ai.backend.common.data.storage.types import ArtifactStorageImportStep
from ai.backend.storage.client.s3 import S3Client
from ai.backend.storage.config.unified import (
    ObjectStorageConfig,
    ReservoirConfig,
    VFSStorageConfig,
)
from ai.backend.storage.data.storage.types import ImportStepContext, StorageTarget
from ai.backend.storage.services.artifacts.reservoir import ReservoirDownloadStep
from ai.backend.storage.services.artifacts.storage_transfer import StorageTransferManager
from ai.backend.storage.storages.object_storage import ObjectStorage
from ai.backend.storage.storages.storage_pool import StoragePool
from ai.backend.storage.storages.vfs_storage import VFSStorage

OBJECT_KEYS = [
    "org/m/v1/config.json",
    "org/m/v1/weights/model.bin",
    "org/m/v1.1/config.json",
    "org/m/v10/config.json",
]
V1_KEYS = ["org/m/v1/config.json", "org/m/v1/weights/model.bin"]


class FakeS3:
    """Lists the keys that start with the prefix, as ListObjectsV2 does."""

    async def __aenter__(self) -> FakeS3:
        return self

    async def __aexit__(self, *exc_info: object) -> None:
        return None

    def get_paginator(self, operation: str) -> FakeS3:
        assert operation == "list_objects_v2"
        return self

    async def paginate(self, *, Bucket: str, Prefix: str = "") -> AsyncIterator[dict[str, Any]]:
        yield {"Contents": [{"Key": k, "Size": 10} for k in OBJECT_KEYS if k.startswith(Prefix)]}


@pytest.fixture
def s3_client() -> S3Client:
    client = S3Client(
        bucket_name="bucket",
        endpoint_url="http://s3",
        region_name="region",
        aws_access_key_id="access",
        aws_secret_access_key="secret",
    )
    client.session = MagicMock()
    client.session.client = MagicMock(side_effect=lambda *args, **kwargs: FakeS3())
    return client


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


async def test_transfer_from_object_storage_copies_only_the_revision(
    tmp_path: Path, s3_client: S3Client, object_storage: ObjectStorage
) -> None:
    pool = StoragePool({
        "object": object_storage,
        "vfs": VFSStorage("vfs", VFSStorageConfig(base_path=tmp_path)),
    })
    manager = StorageTransferManager(pool)

    with (
        patch.object(object_storage, "_get_s3_client", return_value=s3_client),
        patch.object(manager, "transfer_file", AsyncMock()) as transfer_file,
    ):
        count = await manager.transfer_directory(
            source_storage=StorageTarget.from_storage_name("object"),
            dest_storage=StorageTarget.from_storage_name("vfs"),
            source_prefix="org/m/v1",
            dest_prefix="org/m/v1",
        )

    assert count == len(V1_KEYS)
    assert sorted(call.args[2:] for call in transfer_file.await_args_list) == [
        (key, key) for key in V1_KEYS
    ]


async def test_reservoir_download_copies_only_the_revision(
    s3_client: S3Client, object_storage: ObjectStorage
) -> None:
    pool = StoragePool({"object": object_storage})
    target = StorageTarget.from_storage_name("object")
    registry_configs = {"reservoir": ReservoirConfig(endpoint="http://s3")}
    step = ReservoirDownloadStep(
        registry_configs=registry_configs,
        download_storage=object_storage,
        manager_client_pool=MagicMock(),
        redis_client=AsyncMock(),
    )
    context = ImportStepContext(
        model=ModelTarget(model_id="org/m", revision="v1"),
        registry_name="reservoir",
        storage_pool=pool,
        storage_step_mappings={
            ArtifactStorageImportStep.DOWNLOAD: target,
            ArtifactStorageImportStep.ARCHIVE: target,
        },
        step_metadata={},
    )
    destination = MagicMock(upload_stream=AsyncMock())

    with (
        patch("ai.backend.storage.services.artifacts.reservoir.S3Client", return_value=s3_client),
        patch.object(step, "_get_s3_client", return_value=(destination, "bucket")),
        patch.object(s3_client, "get_object_meta", AsyncMock()),
        patch.object(object_storage, "list_objects_with_prefix", AsyncMock(return_value=V1_KEYS)),
    ):
        result = await step.execute(context, None)

    assert [key for _, key in result.downloaded_files] == V1_KEYS
    assert result.total_bytes == 10 * len(V1_KEYS)
    assert sorted(call.args[1] for call in destination.upload_stream.await_args_list) == V1_KEYS
