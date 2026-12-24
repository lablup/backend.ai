from __future__ import annotations

import logging
import uuid
from collections.abc import Mapping
from typing import Any, Final

from ai.backend.common.contexts.user import current_user
from ai.backend.common.exception import ErrorOperation, UnreachableError
from ai.backend.common.identifier.project import ProjectID
from ai.backend.common.identifier.user import UserID
from ai.backend.common.json import load_json
from ai.backend.logging.utils import BraceStyleAdapter
from ai.backend.manager.errors.common import GenericForbidden
from ai.backend.manager.errors.permission import NotEnoughPermission
from ai.backend.manager.errors.resource import (
    DBOperationFailed,
    InvalidSessionTemplateOwner,
    ProjectNotFound,
    TaskTemplateNotFound,
)
from ai.backend.manager.errors.user import UserNotFound
from ai.backend.manager.models.session_template import (
    TemplateType,
    check_cluster_template,
    check_task_template,
)
from ai.backend.manager.models.user import UserRole
from ai.backend.manager.repositories.template.repository import TemplateRepository
from ai.backend.manager.utils import check_if_requester_is_eligible_to_act_as_target_user

from .actions.create_cluster_template import (
    CreateClusterTemplateAction,
    CreateClusterTemplateActionResult,
)
from .actions.create_task_template import (
    CreatedTaskTemplateItem,
    CreateTaskTemplateAction,
    CreateTaskTemplateActionResult,
)
from .actions.delete_cluster_template import (
    DeleteClusterTemplateAction,
    DeleteClusterTemplateActionResult,
)
from .actions.delete_task_template import (
    DeleteTaskTemplateAction,
    DeleteTaskTemplateActionResult,
)
from .actions.get_cluster_template import (
    GetClusterTemplateAction,
    GetClusterTemplateActionResult,
)
from .actions.get_task_template import (
    GetTaskTemplateAction,
    GetTaskTemplateActionResult,
)
from .actions.list_cluster_templates import (
    ListClusterTemplatesAction,
    ListClusterTemplatesActionResult,
)
from .actions.list_task_templates import (
    ListTaskTemplatesAction,
    ListTaskTemplatesActionResult,
)
from .actions.update_cluster_template import (
    UpdateClusterTemplateAction,
    UpdateClusterTemplateActionResult,
)
from .actions.update_task_template import (
    UpdateTaskTemplateAction,
    UpdateTaskTemplateActionResult,
)

log: Final = BraceStyleAdapter(logging.getLogger(__spec__.name))


class TemplateService:
    _repository: TemplateRepository

    def __init__(self, *, repository: TemplateRepository) -> None:
        self._repository = repository

    # --- Task template operations ---

    async def _check_template_owners(
        self,
        action: CreateTaskTemplateAction | UpdateTaskTemplateAction,
        default_user_id: UserID,
        default_project_id: ProjectID,
    ) -> None:
        """Check each distinct owner the items name, before anything is written."""
        operation = ErrorOperation(action.operation_type())
        named_owners = {
            (item.user_uuid or default_user_id, item.group_id or default_project_id)
            for item in action.items
            if item.user_uuid is not None or item.group_id is not None
        }
        for user_id, project_id in named_owners:
            owner = await self._repository.get_template_owner(user_id, project_id)
            if owner is None:
                raise UserNotFound(str(user_id))
            if user_id != action.requester_uuid:
                try:
                    check_if_requester_is_eligible_to_act_as_target_user(
                        action.requester_role,
                        action.requester_domain,
                        owner.role,
                        owner.domain_name,
                    )
                except RuntimeError as e:
                    raise GenericForbidden(str(e)) from e
            if owner.project_domain is None:
                raise ProjectNotFound(str(project_id))
            if owner.project_domain != action.domain_name:
                raise GenericForbidden("The project of a template must be in its domain.")
            if not owner.is_domain_active:
                raise InvalidSessionTemplateOwner(
                    "The owner of a template must be in an active domain.", operation=operation
                )
            if owner.role == UserRole.SUPERADMIN:
                continue
            if owner.domain_name != action.domain_name:
                raise InvalidSessionTemplateOwner(
                    "The owner of a template must be in its domain.", operation=operation
                )
            if owner.role != UserRole.ADMIN and not owner.is_project_member:
                raise InvalidSessionTemplateOwner(
                    "The owner of a template must be in its project.", operation=operation
                )

    async def create_task_template(
        self, action: CreateTaskTemplateAction
    ) -> CreateTaskTemplateActionResult:
        """Validate and create one or more task templates."""
        # Authorize owner against the pre-resolved project
        default_user_uuid, default_group_id = await self._repository.resolve_owner(
            requester_uuid=action.requester_uuid,
            requester_access_key=action.requester_access_key,
            requester_role=action.requester_role,
            requester_domain=action.requester_domain,
            requesting_domain=action.domain_name,
            requesting_project_id=action.requesting_project,
            owner_access_key=action.owner_access_key,
        )
        await self._check_template_owners(action, UserID(default_user_uuid), default_group_id)

        items: list[dict[str, Any]] = []
        for item_input in action.items:
            template_data = check_task_template(item_input.template)
            template_id = uuid.uuid4().hex
            name = (
                item_input.name
                if item_input.name is not None
                else template_data["metadata"]["name"]
            )
            group_id = item_input.group_id if item_input.group_id is not None else default_group_id
            user_uuid = (
                item_input.user_uuid if item_input.user_uuid is not None else default_user_uuid
            )
            items.append({
                "id": template_id,
                "user_uuid": user_uuid,
                "group_id": group_id,
                "name": name,
                "template": template_data,
            })

        results = await self._repository.create_task_templates(action.domain_name, items)
        return CreateTaskTemplateActionResult(
            created=[CreatedTaskTemplateItem(id=r["id"], user=r["user"]) for r in results]
        )

    async def list_task_templates(
        self, action: ListTaskTemplatesAction
    ) -> ListTaskTemplatesActionResult:
        """List the task templates the requester may see."""
        if action.is_superadmin and action.list_all:
            entries = await self._repository.list_task_templates_all(action.user_uuid)
        else:
            entries = await self._repository.list_accessible_templates(
                TemplateType.TASK,
                action.user_uuid,
                action.user_role,
                action.domain_name,
                allowed_types=["user", "group"],
                group_id_filter=action.group_id_filter,
            )
        return ListTaskTemplatesActionResult(entries=entries)

    @staticmethod
    def _check_task_template_access(
        row: Mapping[str, Any],
        requester_uuid: uuid.UUID,
        requester_role: UserRole,
        requester_domain: str,
    ) -> None:
        """Pass the owner, an admin of the template's domain and a superadmin."""
        match requester_role:
            case UserRole.SUPERADMIN:
                return
            case UserRole.ADMIN if row["domain_name"] == requester_domain:
                return
            case _ if row["user_uuid"] == requester_uuid:
                return
        raise NotEnoughPermission(f"User {requester_uuid} may not access this session template")

    async def get_task_template(self, action: GetTaskTemplateAction) -> GetTaskTemplateActionResult:
        """Get a single task template by ID."""
        row = await self._repository.get_task_template(action.template_id)
        if row is None:
            raise TaskTemplateNotFound
        self._check_task_template_access(
            row, action.requester_uuid, action.requester_role, action.requester_domain
        )
        raw_template = row["template"]
        template: dict[str, Any] = (
            raw_template if isinstance(raw_template, dict) else dict(load_json(raw_template))
        )
        return GetTaskTemplateActionResult(
            template=template,
            name=row["name"],
            user_uuid=row["user_uuid"],
            group_id=row["group_id"],
        )

    async def update_task_template(
        self, action: UpdateTaskTemplateAction
    ) -> UpdateTaskTemplateActionResult:
        """Validate and update an existing task template."""
        row = await self._repository.get_task_template(action.template_id)
        if row is None:
            raise TaskTemplateNotFound
        self._check_task_template_access(
            row, action.requester_uuid, action.requester_role, action.requester_domain
        )

        # Authorize owner against the pre-resolved project
        default_user_uuid, default_group_id = await self._repository.resolve_owner(
            requester_uuid=action.requester_uuid,
            requester_access_key=action.requester_access_key,
            requester_role=action.requester_role,
            requester_domain=action.requester_domain,
            requesting_domain=action.domain_name,
            requesting_project_id=action.requesting_project,
            owner_access_key=action.owner_access_key,
        )
        await self._check_template_owners(action, UserID(default_user_uuid), default_group_id)

        for item_input in action.items:
            template_data = check_task_template(item_input.template)
            name = (
                item_input.name
                if item_input.name is not None
                else template_data["metadata"]["name"]
            )
            group_id = item_input.group_id if item_input.group_id is not None else default_group_id
            user_uuid = (
                item_input.user_uuid if item_input.user_uuid is not None else default_user_uuid
            )
            rowcount = await self._repository.update_task_template(
                action.template_id, group_id, user_uuid, name, template_data
            )
            if rowcount != 1:
                raise DBOperationFailed(f"Failed to update session template: {action.template_id}")
        return UpdateTaskTemplateActionResult()

    async def delete_task_template(
        self, action: DeleteTaskTemplateAction
    ) -> DeleteTaskTemplateActionResult:
        """Soft-delete a task template."""
        row = await self._repository.get_task_template(action.template_id)
        if row is None:
            raise TaskTemplateNotFound
        self._check_task_template_access(
            row, action.requester_uuid, action.requester_role, action.requester_domain
        )
        rowcount = await self._repository.soft_delete_template(
            action.template_id, TemplateType.TASK
        )
        if rowcount != 1:
            raise DBOperationFailed(f"Failed to delete session template: {action.template_id}")
        return DeleteTaskTemplateActionResult()

    # --- Cluster template operations ---

    async def create_cluster_template(
        self, action: CreateClusterTemplateAction
    ) -> CreateClusterTemplateActionResult:
        """Validate and create a cluster template."""
        # Authorize owner against the pre-resolved project
        owner_uuid, group_id = await self._repository.resolve_owner(
            requester_uuid=action.requester_uuid,
            requester_access_key=action.requester_access_key,
            requester_role=action.requester_role,
            requester_domain=action.requester_domain,
            requesting_domain=action.domain_name,
            requesting_project_id=action.requesting_project,
            owner_access_key=action.owner_access_key,
        )

        template_data = check_cluster_template(action.template_data)
        name = template_data["metadata"]["name"]
        template_id = await self._repository.create_cluster_template(
            action.domain_name,
            group_id,
            owner_uuid,
            name,
            template_data,
        )
        return CreateClusterTemplateActionResult(id=template_id, user=owner_uuid.hex)

    async def list_cluster_templates(
        self, action: ListClusterTemplatesAction
    ) -> ListClusterTemplatesActionResult:
        """List cluster templates with visibility control."""
        if action.is_superadmin and action.list_all:
            entries = await self._repository.list_cluster_templates_all(action.user_uuid)
        else:
            entries = await self._repository.list_accessible_templates(
                TemplateType.CLUSTER,
                action.user_uuid,
                action.user_role,
                action.domain_name,
                allowed_types=["user", "group"],
                group_id_filter=action.group_id_filter,
            )
        return ListClusterTemplatesActionResult(entries=entries)

    def _check_cluster_template_access(self, cluster_template: Mapping[str, Any]) -> None:
        """Pass the owner, an admin of the template's domain and a superadmin."""
        requester = current_user()
        if requester is None:
            raise UnreachableError("User context is not available")
        requester_may_access = (
            requester.is_superadmin
            or (
                requester.role == UserRole.ADMIN
                and requester.domain_name == cluster_template["domain_name"]
            )
            or requester.user_id == cluster_template["user_uuid"]
        )
        if not requester_may_access:
            raise NotEnoughPermission(
                f"User {requester.user_id} may not access this cluster template"
            )

    async def get_cluster_template(
        self, action: GetClusterTemplateAction
    ) -> GetClusterTemplateActionResult:
        """Get a single cluster template by ID."""
        cluster_template = await self._repository.get_cluster_template(action.template_id)
        if cluster_template is None:
            raise TaskTemplateNotFound
        self._check_cluster_template_access(cluster_template)
        return GetClusterTemplateActionResult(template=cluster_template["template"])

    async def update_cluster_template(
        self, action: UpdateClusterTemplateAction
    ) -> UpdateClusterTemplateActionResult:
        """Validate and update an existing cluster template."""
        cluster_template = await self._repository.get_cluster_template(action.template_id)
        if cluster_template is None:
            raise TaskTemplateNotFound
        self._check_cluster_template_access(cluster_template)
        template_data = check_cluster_template(action.template_data)
        name = template_data["metadata"]["name"]
        rowcount = await self._repository.update_cluster_template(
            action.template_id, template_data, name
        )
        if rowcount != 1:
            raise DBOperationFailed(f"Failed to update cluster template: {action.template_id}")
        return UpdateClusterTemplateActionResult()

    async def delete_cluster_template(
        self, action: DeleteClusterTemplateAction
    ) -> DeleteClusterTemplateActionResult:
        """Soft-delete a cluster template."""
        cluster_template = await self._repository.get_cluster_template(action.template_id)
        if cluster_template is None:
            raise TaskTemplateNotFound
        self._check_cluster_template_access(cluster_template)
        rowcount = await self._repository.soft_delete_template(
            action.template_id, TemplateType.CLUSTER
        )
        if rowcount != 1:
            raise DBOperationFailed(f"Failed to delete cluster template: {action.template_id}")
        return DeleteClusterTemplateActionResult()
