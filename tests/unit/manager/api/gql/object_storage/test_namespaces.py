from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.dto.manager.v2.object_storage.response import ObjectStorageNode
from ai.backend.common.dto.manager.v2.storage_namespace.response import StorageNamespaceNode
from ai.backend.manager.api.gql.object_storage import ObjectStorage


class TestObjectStorageNamespaces:
    @pytest.fixture
    def storage(self) -> ObjectStorage:
        storage_id = uuid.uuid4()
        return ObjectStorage.from_pydantic(
            ObjectStorageNode(
                id=storage_id,
                entity_id=storage_id,
                name="storage",
                host="host",
                access_key="access",
                secret_key="secret",
                endpoint="https://storage.example.com",
                region="region",
            )
        )

    @pytest.fixture
    def info_with_one_namespace(self, storage: ObjectStorage) -> MagicMock:
        namespace_id = uuid.uuid4()
        info = MagicMock()
        info.context.adapters.storage_namespace.get_namespaces = AsyncMock(
            return_value=[
                StorageNamespaceNode(
                    id=namespace_id,
                    entity_id=namespace_id,
                    storage_id=uuid.UUID(storage.id),
                    namespace="bucket",
                )
            ]
        )
        return info

    async def test_the_namespaces_are_read_without_page_arguments(
        self, storage: ObjectStorage, info_with_one_namespace: MagicMock
    ) -> None:
        connection = await storage.namespaces(info=info_with_one_namespace)

        assert connection is not None
        assert [edge.node.namespace for edge in connection.edges] == ["bucket"]
