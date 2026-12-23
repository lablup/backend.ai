"""Container registry nodes carry the credentials in `extra` only for a superadmin."""

from __future__ import annotations

from collections.abc import Iterator
from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.contexts.user import with_user
from ai.backend.common.data.user.types import UserData, UserRole
from ai.backend.common.dto.manager.v2.container_registry.request import (
    AdminSearchContainerRegistriesInput,
)
from ai.backend.manager.api.adapters.container_registry.adapter import ContainerRegistryAdapter
from ai.backend.manager.data.container_registry.types import ContainerRegistryData
from ai.backend.manager.defs import SECRET_KEY_PLACEHOLDER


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
    def registry(self, stored_extra: dict[str, Any]) -> ContainerRegistryData:
        return ContainerRegistryData(
            id=uuid4(),
            url="https://registry.test.local",
            registry_name="registry.test.local",
            type=ContainerRegistryType.DOCKER,
            project="test",
            username=None,
            password=None,
            ssl_verify=True,
            is_global=True,
            extra=stored_extra,
        )

    @pytest.fixture
    def adapter(self, registry: ContainerRegistryData) -> ContainerRegistryAdapter:
        processors = MagicMock()
        processors.container_registry.search_container_registries.wait_for_complete = AsyncMock(
            return_value=MagicMock(
                data=[registry], total_count=1, has_next_page=False, has_previous_page=False
            )
        )
        return ContainerRegistryAdapter(processors)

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
        )
        with with_user(user):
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
        self,
        adapter: ContainerRegistryAdapter,
        registry: ContainerRegistryData,
        expected_extra: dict[str, Any],
    ) -> None:
        nodes = await adapter.batch_load_by_ids([registry.id])

        assert [node.extra for node in nodes if node is not None] == [expected_extra]

    async def test_admin_search_reveals_the_credentials_only_to_a_superadmin(
        self, adapter: ContainerRegistryAdapter, expected_extra: dict[str, Any]
    ) -> None:
        payload = await adapter.admin_search(AdminSearchContainerRegistriesInput())

        assert [node.extra for node in payload.items] == [expected_extra]
