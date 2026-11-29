from __future__ import annotations

import uuid
from collections.abc import Callable
from typing import Any, cast
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.dto.manager.v2.huggingface_registry.response import (
    AdminSearchHuggingFaceRegistriesPayload,
    HuggingFaceRegistryNode,
)
from ai.backend.common.dto.manager.v2.object_storage.response import (
    AdminSearchObjectStoragesPayload,
    ObjectStorageNode,
)
from ai.backend.common.dto.manager.v2.reservoir_registry.response import (
    AdminSearchReservoirRegistriesPayload,
    ReservoirRegistryNode,
)
from ai.backend.common.dto.manager.v2.vfs_storage.response import (
    AdminSearchVFSStoragesPayload,
    VFSStorageNode,
)
from ai.backend.manager.api.gql import (
    huggingface_registry,
    object_storage,
    reservoir_registry,
    vfs_storage,
)

TOTAL = 25
PAGE = 10


def _object_storage() -> ObjectStorageNode:
    node_id = uuid.uuid4()
    return ObjectStorageNode(
        id=node_id,
        entity_id=node_id,
        name="s",
        host="h",
        access_key="a",
        secret_key="s",
        endpoint="e",
    )


def _huggingface() -> HuggingFaceRegistryNode:
    node_id = uuid.uuid4()
    return HuggingFaceRegistryNode(id=node_id, entity_id=node_id, name="r", url="u")


def _reservoir() -> ReservoirRegistryNode:
    node_id = uuid.uuid4()
    return ReservoirRegistryNode(
        id=node_id,
        entity_id=node_id,
        name="r",
        endpoint="e",
        access_key="a",
        secret_key="s",
        api_version="v",
    )


def _vfs() -> VFSStorageNode:
    node_id = uuid.uuid4()
    return VFSStorageNode(id=node_id, entity_id=node_id, name="v", host="h", base_path="/")


class TestListPageInfo:
    @pytest.mark.parametrize(
        ("module", "adapter", "method", "payload_cls", "make_node", "field"),
        [
            pytest.param(
                object_storage,
                "object_storage",
                "admin_search",
                AdminSearchObjectStoragesPayload,
                _object_storage,
                "object_storages",
                id="object_storage",
            ),
            pytest.param(
                huggingface_registry,
                "huggingface_registry",
                "search",
                AdminSearchHuggingFaceRegistriesPayload,
                _huggingface,
                "huggingface_registries",
                id="huggingface_registry",
            ),
            pytest.param(
                reservoir_registry,
                "reservoir_registry",
                "search",
                AdminSearchReservoirRegistriesPayload,
                _reservoir,
                "reservoir_registries",
                id="reservoir_registry",
            ),
            pytest.param(
                vfs_storage,
                "vfs_storage",
                "search",
                AdminSearchVFSStoragesPayload,
                _vfs,
                "vfs_storages",
                id="vfs_storage",
            ),
        ],
    )
    async def test_first_page_of_25_reports_next_page_and_total_count(
        self,
        module: Any,
        adapter: str,
        method: str,
        payload_cls: Any,
        make_node: Callable[[], Any],
        field: str,
    ) -> None:
        info = MagicMock()
        setattr(
            getattr(info.context.adapters, adapter),
            method,
            AsyncMock(
                return_value=payload_cls(
                    items=[make_node() for _ in range(PAGE)],
                    total_count=TOTAL,
                    has_next_page=True,
                    has_previous_page=False,
                )
            ),
        )

        result = await cast(Any, getattr(module, field)).base_resolver(info, limit=PAGE)

        assert len(result.edges) == PAGE
        assert result.page_info.has_next_page is True
        assert result.page_info.has_previous_page is False
        assert result.count == TOTAL


class TestVFSStoragesLimit:
    async def test_limit_one_returns_one_row(self) -> None:
        info = MagicMock()
        search = AsyncMock(
            return_value=AdminSearchVFSStoragesPayload(
                items=[_vfs()], total_count=3, has_next_page=True, has_previous_page=False
            )
        )
        info.context.adapters.vfs_storage.search = search

        result = await cast(Any, vfs_storage.vfs_storages).base_resolver(info, limit=1)

        assert search.await_args_list[0].args[0].limit == 1
        assert len(result.edges) == 1
        assert result.count == 3

    async def test_no_page_arguments_return_every_row(self) -> None:
        info = MagicMock()
        info.context.adapters.vfs_storage.list_all = AsyncMock(
            return_value=[_vfs() for _ in range(TOTAL)]
        )
        info.context.adapters.vfs_storage.search = AsyncMock()

        result = await cast(Any, vfs_storage.vfs_storages).base_resolver(info)

        info.context.adapters.vfs_storage.search.assert_not_awaited()
        assert len(result.edges) == TOTAL
        assert result.page_info.has_next_page is False
        assert result.count == TOTAL
