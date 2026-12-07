"""The bits a user effectively holds, read through the permission ops."""

from __future__ import annotations

from collections.abc import Collection, Mapping, Sequence

from ai.backend.common.data.entity.domain import DomainName
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.types import EntityIdentifier, EntityType
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.permission.types import Permission
from ai.backend.common.data.user.types import UserRole
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.data.permission.project_access import ProjectAccess
from ai.backend.manager.data.permission.virtual_entity import (
    GovernCheckKey,
    OwnCheckKey,
    PermissionCheckResult,
)
from ai.backend.manager.models.domain.lookups import DomainNameLookup
from ai.backend.manager.models.domain.queriers import DomainQuerier
from ai.backend.manager.models.project.queriers import ProjectQuerier
from ai.backend.manager.repositories.ops.v2.permission.provider import PermissionOpsProvider

__all__ = ("RbacPermissionCheckRepository",)


class RbacPermissionCheckRepository:
    """What the action gates ask before a run: own for an entity, govern for a scope.

    With enforcement off every key holds every bit.
    """

    _ops: PermissionOpsProvider
    _config_provider: ManagerConfigProvider

    def __init__(
        self,
        ops_provider: PermissionOpsProvider,
        config_provider: ManagerConfigProvider,
    ) -> None:
        self._ops = ops_provider
        self._config_provider = config_provider

    async def owned_permissions(
        self, keys: Collection[OwnCheckKey]
    ) -> Mapping[OwnCheckKey, Permission]:
        if not self._enforced():
            return dict.fromkeys(keys, Permission.full())
        async with self._ops.read_ops() as r:
            return await r.owned_permissions(keys)

    async def governed_permissions(
        self, keys: Collection[GovernCheckKey]
    ) -> Mapping[GovernCheckKey, Permission]:
        if not self._enforced():
            return dict.fromkeys(keys, Permission.full())
        async with self._ops.read_ops() as r:
            return await r.governed_permissions(keys)

    async def checked_permissions(
        self,
        govern_keys: Sequence[GovernCheckKey],
        own_keys: Sequence[OwnCheckKey],
    ) -> PermissionCheckResult:
        """Both checks of one run, answered in a single read session."""
        if not self._enforced():
            return PermissionCheckResult(
                governed=dict.fromkeys(govern_keys, Permission.full()),
                owned=dict.fromkeys(own_keys, Permission.full()),
            )
        async with self._ops.read_ops() as r:
            return PermissionCheckResult(
                governed=await r.governed_permissions(govern_keys),
                owned=await r.owned_permissions(own_keys),
            )

    async def held_permissions(
        self, user_id: UserID, entity_ids: Sequence[EntityIdentifier]
    ) -> Mapping[EntityIdentifier, Permission]:
        """The bits one user holds on each entity, keyed by the entity."""
        keys = [OwnCheckKey(user_id=user_id, entity=entity_id) for entity_id in entity_ids]
        owned = await self.owned_permissions(keys)
        return {key.entity: owned.get(key, Permission.NONE) for key in keys}

    async def project_access(
        self,
        user_id: UserID,
        user_role: UserRole,
        project_id: ProjectID,
        entity_type: EntityType,
        permission: Permission,
    ) -> ProjectAccess | None:
        """The domain a user works in when acting on ``entity_type`` in a project.

        ``None`` when the project or its domain is missing or inactive, or when the user
        holds no ``permission`` on ``entity_type`` at the project. A superadmin holds
        every permission, as at the action gates.
        """
        async with self._ops.read_ops() as r:
            project = await r.query_data(ProjectQuerier(project_id=project_id))
            if project is None or not project.is_active:
                return None
            domain_name = DomainName(project.domain_name)
            domain_id = await r.lookup_entity_id(DomainNameLookup(name=domain_name))
            if domain_id is None:
                return None
            domain = await r.query_data(DomainQuerier(domain_id=domain_id))
            if domain is None or not domain.is_active:
                return None
            if user_role != UserRole.SUPERADMIN and self._enforced():
                key = GovernCheckKey(user_id=user_id, scope=project_id, entity_type=entity_type)
                held = (await r.governed_permissions([key])).get(key, Permission.NONE)
                if not held.covers(permission):
                    return None
        return ProjectAccess(project_id=project_id, domain_id=domain_id, domain_name=domain_name)

    def _enforced(self) -> bool:
        return self._config_provider.config.manager.rbac.enforcement_enabled
