from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.dto.manager.v2.object_storage.response import ObjectStorageNode
from ai.backend.manager.api.gql.data_loader.data_loaders import DataLoaders


class TestObjectStorageLoader:
    @pytest.fixture
    def storage_id(self) -> uuid.UUID:
        return uuid.uuid4()

    @pytest.fixture
    def adapters(self, storage_id: uuid.UUID, region: str | None) -> MagicMock:
        node = ObjectStorageNode(
            id=storage_id,
            name="minio",
            host="local",
            access_key="access",
            secret_key="secret",
            endpoint="http://127.0.0.1:9000",
            region=region,
        )
        adapters = MagicMock()
        adapters.object_storage.batch_load_by_ids = AsyncMock(return_value=[node])
        return adapters

    @pytest.mark.parametrize(("region", "expected"), [("us-east-1", "us-east-1"), (None, "")])
    async def test_region(self, adapters: MagicMock, storage_id: uuid.UUID, expected: str) -> None:
        """``ObjectStorage.region`` is non-null in the schema but nullable in the DB"""
        loader = DataLoaders(adapters).object_storage_loader

        storage = await loader.load(storage_id)

        assert storage is not None
        assert storage.region == expected
