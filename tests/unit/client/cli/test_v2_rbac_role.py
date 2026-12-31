from __future__ import annotations

import json
from collections.abc import Iterator
from unittest.mock import AsyncMock, MagicMock, patch
from uuid import UUID, uuid4

import pytest
from click.testing import CliRunner

from ai.backend.client.cli.v2.rbac.role import add_permission, remove_permission
from ai.backend.common.dto.manager.v2.rbac.request import (
    BulkAddRolePermissionsInput,
    BulkRemoveRolePermissionsInput,
    CreatePermissionInput,
)
from ai.backend.common.dto.manager.v2.rbac.response import (
    BulkAddRolePermissionsPayload,
    BulkRemoveRolePermissionsPayload,
)


@pytest.fixture
def rbac_client() -> Iterator[MagicMock]:
    client = MagicMock()
    client.bulk_add_role_permissions = AsyncMock(return_value=BulkAddRolePermissionsPayload())
    client.bulk_remove_role_permissions = AsyncMock(return_value=BulkRemoveRolePermissionsPayload())
    registry = MagicMock(rbac=client, close=AsyncMock())
    with (
        patch("ai.backend.client.cli.v2.rbac.role.load_v2_config"),
        patch(
            "ai.backend.client.cli.v2.rbac.role.create_v2_registry",
            AsyncMock(return_value=registry),
        ),
    ):
        yield client


@pytest.fixture
def role_id() -> UUID:
    return uuid4()


@pytest.fixture
def valid_entries() -> list[dict[str, str]]:
    return [
        {
            "scope_type": "domain",
            "scope_id": "default",
            "entity_type": "session",
            "operation": "read",
        },
        {
            "scope_type": "domain",
            "scope_id": "default",
            "entity_type": "vfolder",
            "operation": "create",
        },
    ]


@pytest.fixture
def entries_without_operation() -> list[dict[str, str]]:
    return [{"scope_type": "domain", "scope_id": "default", "entity_type": "session"}]


@pytest.fixture
def permission_ids() -> list[UUID]:
    return [uuid4(), uuid4()]


class TestAddPermission:
    def test_adds_each_entry_to_the_role(
        self, rbac_client: MagicMock, role_id: UUID, valid_entries: list[dict[str, str]]
    ) -> None:
        result = CliRunner().invoke(
            add_permission, [str(role_id), "--json", json.dumps(valid_entries)]
        )

        assert result.exit_code == 0, result.output
        rbac_client.bulk_add_role_permissions.assert_awaited_once_with(
            BulkAddRolePermissionsInput(
                permissions=[
                    CreatePermissionInput.model_validate({**entry, "role_id": role_id})
                    for entry in valid_entries
                ]
            )
        )

    def test_reports_a_missing_operation_without_a_request(
        self,
        rbac_client: MagicMock,
        role_id: UUID,
        entries_without_operation: list[dict[str, str]],
    ) -> None:
        result = CliRunner().invoke(
            add_permission, [str(role_id), "--json", json.dumps(entries_without_operation)]
        )

        assert result.exit_code == 1
        assert "permissions.0.operation: " in result.output
        rbac_client.bulk_add_role_permissions.assert_not_awaited()


class TestRemovePermission:
    def test_removes_the_given_permission_ids(
        self, rbac_client: MagicMock, permission_ids: list[UUID]
    ) -> None:
        result = CliRunner().invoke(remove_permission, [str(pid) for pid in permission_ids])

        assert result.exit_code == 0, result.output
        rbac_client.bulk_remove_role_permissions.assert_awaited_once_with(
            BulkRemoveRolePermissionsInput(permission_ids=permission_ids)
        )
