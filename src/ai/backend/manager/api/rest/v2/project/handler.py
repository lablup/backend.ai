"""REST v2 handler for the project resource."""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import TYPE_CHECKING, Final

from ai.backend.common.api_handlers import APIResponse, BodyParam, PathParam
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.dto.manager.v2.group.request import (
    AdminSearchProjectsInput,
    AssignUsersToProjectInput,
    CreateProjectContainerRegistryRelationsInput,
    CreateProjectInput,
    DeleteProjectInput,
    PartialBulkDeleteProjectsInput,
    PartialBulkRestoreProjectsInput,
    PartialBulkUpdateProjectsInput,
    PurgeProjectContainerRegistryRelationsInput,
    PurgeProjectInput,
    RestoreProjectInput,
    ScopedSearchProjectsInput,
    UnassignUsersFromProjectInput,
    UpdateProjectInput,
)
from ai.backend.common.dto.manager.v2.group.types import ProjectScope
from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.api.rest.v2.path_params import ProjectIdPathParam
from ai.backend.manager.dto.context import UserContext

if TYPE_CHECKING:
    from ai.backend.manager.api.adapters.project.adapter import ProjectAdapter

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class V2ProjectHandler:
    """REST v2 handler for project operations."""

    def __init__(self, *, adapter: ProjectAdapter) -> None:
        self._adapter = adapter

    async def get(
        self,
        path: PathParam[ProjectIdPathParam],
    ) -> APIResponse:
        """Retrieve a single project by UUID."""
        result = await self._adapter.get(path.parsed.project_id)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def admin_search(
        self,
        body: BodyParam[AdminSearchProjectsInput],
    ) -> APIResponse:
        """Search projects with filters, orders, and pagination (superadmin only)."""
        result = await self._adapter.admin_search(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def my_search(
        self,
        user_ctx: UserContext,
        body: BodyParam[AdminSearchProjectsInput],
    ) -> APIResponse:
        """Search the projects the current user is a member of."""
        result = await self._adapter.scoped_search(
            ScopedSearchProjectsInput(
                scope=ProjectScope(user=[UUIDScope(value=user_ctx.user_uuid)]),
                filter=body.parsed.filter,
                order=body.parsed.order,
                first=body.parsed.first,
                after=body.parsed.after,
                last=body.parsed.last,
                before=body.parsed.before,
                limit=body.parsed.limit,
                offset=body.parsed.offset,
            )
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def scoped_search(
        self,
        body: BodyParam[ScopedSearchProjectsInput],
    ) -> APIResponse:
        """Search the projects the named scopes reach, combined with OR."""
        result = await self._adapter.scoped_search(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def admin_create(
        self,
        body: BodyParam[CreateProjectInput],
    ) -> APIResponse:
        """Create a new project (superadmin only)."""
        result = await self._adapter.admin_create(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.CREATED, response_model=result)

    async def update(
        self,
        path: PathParam[ProjectIdPathParam],
        body: BodyParam[UpdateProjectInput],
    ) -> APIResponse:
        """Update a project."""
        result = await self._adapter.update(ProjectID(path.parsed.project_id), body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def delete(
        self,
        path: PathParam[ProjectIdPathParam],
    ) -> APIResponse:
        """Soft-delete a project."""
        result = await self._adapter.delete(ProjectID(path.parsed.project_id))
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def restore(
        self,
        path: PathParam[ProjectIdPathParam],
    ) -> APIResponse:
        """Restore a soft-deleted project."""
        result = await self._adapter.restore(ProjectID(path.parsed.project_id))
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def partial_bulk_update(
        self,
        body: BodyParam[PartialBulkUpdateProjectsInput],
    ) -> APIResponse:
        """Update several projects, answering for each one."""
        result = await self._adapter.partial_bulk_update(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def partial_bulk_delete(
        self,
        body: BodyParam[PartialBulkDeleteProjectsInput],
    ) -> APIResponse:
        """Soft-delete several projects, answering for each one."""
        result = await self._adapter.partial_bulk_delete(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def partial_bulk_restore(
        self,
        body: BodyParam[PartialBulkRestoreProjectsInput],
    ) -> APIResponse:
        """Restore several soft-deleted projects, answering for each one."""
        result = await self._adapter.partial_bulk_restore(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def admin_delete(
        self,
        body: BodyParam[DeleteProjectInput],
    ) -> APIResponse:
        """Deprecated. Use `POST /v2/projects/{project_id}/delete`."""
        result = await self._adapter.delete(ProjectID(body.parsed.group_id))
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def admin_restore(
        self,
        body: BodyParam[RestoreProjectInput],
    ) -> APIResponse:
        """Deprecated. Use `POST /v2/projects/{project_id}/restore`."""
        result = await self._adapter.restore(ProjectID(body.parsed.group_id))
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def admin_purge(
        self,
        body: BodyParam[PurgeProjectInput],
    ) -> APIResponse:
        """Permanently purge a project (superadmin only)."""
        result = await self._adapter.admin_purge(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def assign_users(
        self,
        path: PathParam[ProjectIdPathParam],
        body: BodyParam[AssignUsersToProjectInput],
    ) -> APIResponse:
        """Assign users to a project."""
        result = await self._adapter.assign_users(path.parsed.project_id, body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def unassign_users(
        self,
        path: PathParam[ProjectIdPathParam],
        body: BodyParam[UnassignUsersFromProjectInput],
    ) -> APIResponse:
        """Unassign users from a project."""
        result = await self._adapter.unassign_users(path.parsed.project_id, body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def create_container_registry_relations(
        self,
        body: BodyParam[CreateProjectContainerRegistryRelationsInput],
    ) -> APIResponse:
        """Create relations between projects and container registries."""
        result = await self._adapter.create_container_registry_relations(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def purge_container_registry_relations(
        self,
        body: BodyParam[PurgeProjectContainerRegistryRelationsInput],
    ) -> APIResponse:
        """Purge relations between projects and container registries."""
        result = await self._adapter.purge_container_registry_relations(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)
