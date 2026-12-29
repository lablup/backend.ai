"""REST v2 handler for the role preset domain."""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import TYPE_CHECKING, Final

from ai.backend.common.api_handlers import APIResponse, BodyParam, PathParam
from ai.backend.common.dto.manager.v2.role_permission_preset.request import (
    BulkAddRolePermissionPresetsInput,
    BulkRemoveRolePermissionPresetsInput,
    SearchRolePermissionPresetsInput,
)
from ai.backend.common.dto.manager.v2.role_preset.request import (
    BulkDeleteRolePresetsInput,
    BulkPurgeRolePresetsInput,
    BulkRestoreRolePresetsInput,
    CreateRolePresetInput,
    PartialBulkDeleteRolePresetsInput,
    PartialBulkPurgeRolePresetsInput,
    PartialBulkRestoreRolePresetsInput,
    PartialBulkUpdateRolePresetsInput,
    SearchRolePresetsInput,
    UpdateRolePresetBody,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.api.rest.v2.path_params import RolePresetIdPathParam

if TYPE_CHECKING:
    from ai.backend.manager.api.adapters.role_preset.adapter import RolePresetAdapter

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class V2RolePresetHandler:
    """REST v2 handler for role preset operations.

    Delete is a soft-delete (sets ``deleted_at``); Restore clears it;
    Purge performs the hard delete and cascades to permission entries.
    """

    def __init__(self, *, adapter: RolePresetAdapter) -> None:
        self._adapter = adapter

    async def create(
        self,
        body: BodyParam[CreateRolePresetInput],
    ) -> APIResponse:
        """Create a new role preset."""
        result = await self._adapter.create(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.CREATED, response_model=result)

    async def search(
        self,
        body: BodyParam[SearchRolePresetsInput],
    ) -> APIResponse:
        """Search role presets (superadmin only)."""
        result = await self._adapter.search(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def get(
        self,
        path: PathParam[RolePresetIdPathParam],
    ) -> APIResponse:
        """Get a single role preset by ID."""
        result = await self._adapter.get(path.parsed.role_preset_id)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def update(
        self,
        path: PathParam[RolePresetIdPathParam],
        body: BodyParam[UpdateRolePresetBody],
    ) -> APIResponse:
        """Update a role preset's metadata. ``deleted_at`` cannot be mutated here."""
        result = await self._adapter.update(path.parsed.role_preset_id, body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def delete(
        self,
        path: PathParam[RolePresetIdPathParam],
    ) -> APIResponse:
        """Soft-delete a role preset."""
        result = await self._adapter.delete(path.parsed.role_preset_id)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def restore(
        self,
        path: PathParam[RolePresetIdPathParam],
    ) -> APIResponse:
        """Restore a soft-deleted role preset."""
        result = await self._adapter.restore(path.parsed.role_preset_id)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def purge(
        self,
        path: PathParam[RolePresetIdPathParam],
    ) -> APIResponse:
        """Purge a role preset, cascading to its permission entries."""
        result = await self._adapter.purge(path.parsed.role_preset_id)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def partial_bulk_update(
        self,
        body: BodyParam[PartialBulkUpdateRolePresetsInput],
    ) -> APIResponse:
        """Update several role presets, answering for each one."""
        result = await self._adapter.partial_bulk_update(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def partial_bulk_delete(
        self,
        body: BodyParam[PartialBulkDeleteRolePresetsInput],
    ) -> APIResponse:
        """Soft-delete several role presets, answering for each one."""
        result = await self._adapter.partial_bulk_delete(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def partial_bulk_restore(
        self,
        body: BodyParam[PartialBulkRestoreRolePresetsInput],
    ) -> APIResponse:
        """Restore several soft-deleted role presets, answering for each one."""
        result = await self._adapter.partial_bulk_restore(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def partial_bulk_purge(
        self,
        body: BodyParam[PartialBulkPurgeRolePresetsInput],
    ) -> APIResponse:
        """Purge several role presets, answering for each one."""
        result = await self._adapter.partial_bulk_purge(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def bulk_delete(
        self,
        body: BodyParam[BulkDeleteRolePresetsInput],
    ) -> APIResponse:
        """Deprecated. Use `POST /v2/role-presets/partial-bulk-delete`."""
        result = await self._adapter.bulk_delete(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def bulk_restore(
        self,
        body: BodyParam[BulkRestoreRolePresetsInput],
    ) -> APIResponse:
        """Deprecated. Use `POST /v2/role-presets/partial-bulk-restore`."""
        result = await self._adapter.bulk_restore(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def bulk_purge(
        self,
        body: BodyParam[BulkPurgeRolePresetsInput],
    ) -> APIResponse:
        """Deprecated. Use `POST /v2/role-presets/partial-bulk-purge`."""
        result = await self._adapter.bulk_purge(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def search_permissions(
        self,
        path: PathParam[RolePresetIdPathParam],
        body: BodyParam[SearchRolePermissionPresetsInput],
    ) -> APIResponse:
        """Search the permission entries belonging to a single role preset."""
        result = await self._adapter.search_permission_presets(
            path.parsed.role_preset_id,
            body.parsed,
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def add_permissions(
        self,
        path: PathParam[RolePresetIdPathParam],
        body: BodyParam[BulkAddRolePermissionPresetsInput],
    ) -> APIResponse:
        """Bulk-add permission entries to an existing role preset."""
        result = await self._adapter.bulk_add_permissions(
            path.parsed.role_preset_id,
            body.parsed,
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def remove_permissions(
        self,
        body: BodyParam[BulkRemoveRolePermissionPresetsInput],
    ) -> APIResponse:
        """Bulk-remove permission entries by their row IDs."""
        result = await self._adapter.bulk_remove_permissions(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)
