"""The container registry DataLoader path: each registry is answered for."""

from __future__ import annotations

from dataclasses import replace
from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.data.entity.container_registry import ContainerRegistryID
from ai.backend.common.dto.manager.v2.container_registry.request import (
    AdminSearchContainerRegistriesInput,
    ScopedSearchContainerRegistriesInput,
)
from ai.backend.common.dto.manager.v2.container_registry.response import ContainerRegistryNode
from ai.backend.common.dto.manager.v2.container_registry.types import ContainerRegistryScope
from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
from ai.backend.manager.actions.v2.bulk.result import PartialBulkEntityResult, PartialBulkResult
from ai.backend.manager.api.adapters.container_registry.adapter import ContainerRegistryAdapter
from ai.backend.manager.data.container_registry.types import ContainerRegistryData
from ai.backend.manager.errors.common import GenericForbidden

READABLE = ContainerRegistryID(uuid4())
DENIED = ContainerRegistryID(uuid4())
ABSENT = ContainerRegistryID(uuid4())


@pytest.fixture
def readable() -> ContainerRegistryData:
    return ContainerRegistryData(
        id=READABLE,
        url="https://registry.test.local",
        registry_name="registry.test.local",
        type=ContainerRegistryType.DOCKER,
        project="test",
        username=None,
        password=None,
        ssl_verify=True,
        is_global=True,
        extra=None,
    )


@pytest.fixture
def denial() -> GenericForbidden:
    return GenericForbidden("no read on this registry")


@pytest.fixture
def processors(readable: ContainerRegistryData, denial: GenericForbidden) -> MagicMock:
    processors = MagicMock()
    processors.bulk_get.run = AsyncMock(
        return_value=PartialBulkResult(
            items=[
                PartialBulkEntityResult[ContainerRegistryData].succeeded(READABLE, readable),
                PartialBulkEntityResult[ContainerRegistryData].denied(DENIED, denial),
                PartialBulkEntityResult[ContainerRegistryData].nothing(ABSENT),
            ]
        )
    )
    return processors


@pytest.fixture
def adapter(processors: MagicMock) -> ContainerRegistryAdapter:
    return ContainerRegistryAdapter(processors, MagicMock())


async def test_batch_load_answers_per_id(
    adapter: ContainerRegistryAdapter,
    denial: GenericForbidden,
) -> None:
    node, refused, missing = await adapter.batch_load_by_ids([READABLE, DENIED, ABSENT])

    assert node is not None and not isinstance(node, Exception)
    assert node.id == READABLE
    assert refused is denial
    assert missing is None


async def test_no_ids_read_nothing(
    adapter: ContainerRegistryAdapter, processors: MagicMock
) -> None:
    assert await adapter.batch_load_by_ids([]) == []
    processors.bulk_get.run.assert_not_awaited()


class TestExtraCredentials:
    """`extra` holds registry credentials beside plain settings."""

    @pytest.fixture
    def stored_extra(self) -> dict[str, Any]:
        return {
            "access_key": "test-access-key",
            "secret_access_key": "test-secret-access-key",
            "webhook_auth_header": "test-webhook-auth-header",
            "a_key_nobody_listed": "test-value",
            "region": "us-east-1",
            "api_endpoint": "https://gitlab.test.local",
            "entity_type": "orgs",
        }

    @pytest.fixture
    def readable(
        self, readable: ContainerRegistryData, stored_extra: dict[str, Any]
    ) -> ContainerRegistryData:
        return replace(readable, extra=stored_extra)

    @pytest.fixture
    def processors(self, processors: MagicMock, readable: ContainerRegistryData) -> MagicMock:
        page = MagicMock(
            items=[readable], total_count=1, has_next_page=False, has_previous_page=False
        )
        processors.scoped_search_container_registries.run = AsyncMock(return_value=page)
        processors.search_container_registries.run = AsyncMock(return_value=page)
        return processors

    @pytest.fixture
    def safe_extra(self) -> dict[str, Any]:
        return {
            "region": "us-east-1",
            "api_endpoint": "https://gitlab.test.local",
            "entity_type": "orgs",
        }

    async def test_batch_load_returns_only_the_keys_known_to_be_safe(
        self, adapter: ContainerRegistryAdapter, safe_extra: dict[str, Any]
    ) -> None:
        node, _, _ = await adapter.batch_load_by_ids([READABLE, DENIED, ABSENT])

        assert isinstance(node, ContainerRegistryNode)
        assert node.extra == safe_extra

    async def test_scoped_search_returns_only_the_keys_known_to_be_safe(
        self, adapter: ContainerRegistryAdapter, safe_extra: dict[str, Any]
    ) -> None:
        payload = await adapter.scoped_search(
            ScopedSearchContainerRegistriesInput(
                scope=ContainerRegistryScope(project=[UUIDScope(value=uuid4())])
            )
        )

        assert [node.extra for node in payload.items] == [safe_extra]

    async def test_superadmin_search_returns_the_stored_extra(
        self, adapter: ContainerRegistryAdapter, stored_extra: dict[str, Any]
    ) -> None:
        """An update replaces `extra` whole, so a superadmin has to read what is stored."""
        payload = await adapter.admin_search(AdminSearchContainerRegistriesInput())

        assert [node.extra for node in payload.items] == [stored_extra]
