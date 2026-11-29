"""Register and unregister responses carry the namespace id, not the storage id."""

from __future__ import annotations

from typing import Any, cast
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.data.entity.storage_namespace import StorageNamespaceID
from ai.backend.common.dto.manager.v2.storage_namespace.request import (
    RegisterStorageNamespaceInput,
    UnregisterStorageNamespaceInput,
)
from ai.backend.common.dto.manager.v2.storage_namespace.response import (
    RegisterStorageNamespacePayload,
)
from ai.backend.manager.actions.v2.ops.result import EntityOpsResult
from ai.backend.manager.api.adapters.storage_namespace.adapter import StorageNamespaceAdapter
from ai.backend.manager.api.gql import storage_namespace as gql_storage_namespace
from ai.backend.manager.data.storage_namespace.types import StorageNamespaceData


@pytest.fixture
def namespace() -> StorageNamespaceData:
    return StorageNamespaceData(
        id=StorageNamespaceID(uuid4()),
        storage_id=uuid4(),
        namespace="bucket",
    )


@pytest.fixture
def processors(namespace: StorageNamespaceData) -> MagicMock:
    processors = MagicMock()
    processors.global_register.run = AsyncMock(return_value=EntityOpsResult(data=namespace))
    processors.lookup.run = AsyncMock(return_value=MagicMock(entity_id=lambda: namespace.id))
    processors.unregister.run = AsyncMock(return_value=EntityOpsResult(data=namespace))
    return processors


async def test_register_payload_holds_namespace_id(
    processors: MagicMock, namespace: StorageNamespaceData
) -> None:
    adapter = StorageNamespaceAdapter(processors)

    payload = await adapter.register(
        RegisterStorageNamespaceInput(storage_id=namespace.storage_id, namespace="bucket")
    )

    assert payload.namespace.id == namespace.id
    assert payload.namespace.id != namespace.storage_id


async def test_unregister_payload_holds_namespace_id(
    processors: MagicMock, namespace: StorageNamespaceData
) -> None:
    adapter = StorageNamespaceAdapter(processors)

    payload = await adapter.unregister(
        UnregisterStorageNamespaceInput(storage_id=namespace.storage_id, namespace="bucket")
    )

    assert payload.id == namespace.id
    assert payload.id != namespace.storage_id


async def test_register_mutation_returns_namespace_id(namespace: StorageNamespaceData) -> None:
    info = MagicMock()
    info.context.adapters.storage_namespace.register = AsyncMock(
        return_value=RegisterStorageNamespacePayload(
            namespace=StorageNamespaceAdapter._storage_namespace_data_to_dto(namespace)
        )
    )
    resolver_fn = cast(Any, gql_storage_namespace.register_storage_namespace).base_resolver
    input_data = gql_storage_namespace.RegisterStorageNamespaceInput(
        storage_id=namespace.storage_id, namespace="bucket"
    )

    result = await resolver_fn(input_data, info)

    assert result is not None
    assert result.id == namespace.id
    assert result.id != namespace.storage_id
