"""The container registry DataLoader path: each registry is answered for."""

from __future__ import annotations

from collections.abc import Iterator
from dataclasses import replace
from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.entity.container_registry import ContainerRegistryID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.user.types import UserData, UserRole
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
from ai.backend.manager.placeholders import SECRET_KEY_PLACEHOLDER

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
            "access_token": "test-access-token",
            "secret_access_token": None,
            "webhook_auth_header": "test-webhook-auth-header",
            "a_key_nobody_listed": {"nested": "test-value"},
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

    @pytest.fixture(
        params=[UserRole.SUPERADMIN, UserRole.MONITOR, UserRole.ADMIN, UserRole.USER],
        ids=["superadmin", "monitor", "domain_admin", "user"],
    )
    def caller_role(self, request: pytest.FixtureRequest) -> Iterator[UserRole]:
        role: UserRole = request.param
        user = UserData(
            user_id=uuid4(),
            is_authorized=True,
            is_admin=role in (UserRole.SUPERADMIN, UserRole.ADMIN),
            is_superadmin=role == UserRole.SUPERADMIN,
            role=role,
            domain_name="default",
            domain_id=DomainID(uuid4()),
        )
        with with_user_context(user):
            yield role

    @pytest.fixture
    def expected_extra(self, caller_role: UserRole, stored_extra: dict[str, Any]) -> dict[str, Any]:
        if caller_role == UserRole.SUPERADMIN:
            return stored_extra
        return {
            "access_key": SECRET_KEY_PLACEHOLDER,
            "secret_access_key": SECRET_KEY_PLACEHOLDER,
            "access_token": SECRET_KEY_PLACEHOLDER,
            "secret_access_token": None,
            "webhook_auth_header": SECRET_KEY_PLACEHOLDER,
            "a_key_nobody_listed": {"nested": "test-value"},
            "region": "us-east-1",
            "api_endpoint": "https://gitlab.test.local",
            "entity_type": "orgs",
        }

    async def test_batch_load_reveals_the_credentials_only_to_a_superadmin(
        self, adapter: ContainerRegistryAdapter, expected_extra: dict[str, Any]
    ) -> None:
        node, _, _ = await adapter.batch_load_by_ids([READABLE, DENIED, ABSENT])

        assert isinstance(node, ContainerRegistryNode)
        assert node.extra == expected_extra

    async def test_scoped_search_reveals_the_credentials_only_to_a_superadmin(
        self, adapter: ContainerRegistryAdapter, expected_extra: dict[str, Any]
    ) -> None:
        payload = await adapter.scoped_search(
            ScopedSearchContainerRegistriesInput(
                scope=ContainerRegistryScope(project=[UUIDScope(value=uuid4())])
            )
        )

        assert [node.extra for node in payload.items] == [expected_extra]

    async def test_admin_search_reveals_the_credentials_only_to_a_superadmin(
        self, adapter: ContainerRegistryAdapter, expected_extra: dict[str, Any]
    ) -> None:
        payload = await adapter.admin_search(AdminSearchContainerRegistriesInput())

        assert [node.extra for node in payload.items] == [expected_extra]
