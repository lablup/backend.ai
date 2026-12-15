from __future__ import annotations

import enum
import uuid
from abc import ABCMeta, abstractmethod
from collections.abc import Callable, Container, Iterable, Mapping, Sequence
from dataclasses import dataclass, field
from typing import Any, Self, TypeVar, cast, override

import sqlalchemy as sa
from sqlalchemy.ext.asyncio import AsyncSession
from sqlalchemy.orm import load_only

from ai.backend.common.data.entity.project import ProjectEntityType
from ai.backend.manager.data.permission.permission_defs import BasePermission
from ai.backend.manager.models.rbac.context import ClientContext
from ai.backend.manager.models.rbac.exceptions import InvalidScope, ScopeTypeMismatch

__all__: Sequence[str] = (
    "AbstractPermissionContext",
    "AbstractPermissionContextBuilder",
    "DomainScope",
    "ImageRegistry",
    "ProjectScope",
    "StorageHost",
    "UserScope",
)


PermissionType = TypeVar("PermissionType", bound=BasePermission)


class PredefinedRole(enum.StrEnum):
    OWNER = enum.auto()
    ADMIN = enum.auto()
    MONITOR = enum.auto()
    # Privileged member is a user who is part of a specific scope
    # and has read(or some additional permissions) to objects that the scope has.
    # e.g. Project member
    PRIVILEGED_MEMBER = enum.auto()
    # Member is a user who is part of a specific scope
    # and has NO PERMISSION to objects that the scope has.
    # e.g. Domain member
    MEMBER = enum.auto()


_EMPTY_FSET: frozenset[Any] = frozenset()


async def get_predefined_roles_in_scope(
    ctx: ClientContext,
    scope: ScopeType,
    db_session: AsyncSession | None = None,
) -> frozenset[PredefinedRole]:
    from ai.backend.manager.models.user.row import UserRole

    async def _calculate_role(db_session: AsyncSession) -> frozenset[PredefinedRole]:
        match ctx.user_role:
            case UserRole.SUPERADMIN:
                return await _calculate_role_in_scope_for_suadmin(ctx, db_session, scope)
            case UserRole.MONITOR:
                return await _calculate_role_in_scope_for_monitor(ctx, db_session, scope)
            case UserRole.ADMIN:
                return await _calculate_role_in_scope_for_admin(ctx, db_session, scope)
            case UserRole.USER:
                return await _calculate_role_in_scope_for_user(ctx, db_session, scope)

    if db_session is None:
        async with ctx.db.begin_readonly_session() as _db_session:
            return await _calculate_role(_db_session)
    else:
        return await _calculate_role(db_session)


async def get_predefined_roles_in_project_scopes(
    ctx: ClientContext,
    project_ids: Iterable[uuid.UUID],
    db_session: AsyncSession,
) -> dict[uuid.UUID, frozenset[PredefinedRole]]:
    """`get_predefined_roles_in_scope` for many `ProjectScope`s in one query.
    A project that does not exist is left out of the result."""
    from ai.backend.manager.models.project.row import ProjectRow
    from ai.backend.manager.models.virtual_entity.queries import user_scope_membership_exists

    stmt = sa.select(
        ProjectRow.id,
        ProjectRow.domain_name,
        user_scope_membership_exists(ProjectEntityType(), ProjectRow.id, ctx.user_id),
    ).where(ProjectRow.id.in_(list(project_ids)))
    return {
        project_id: _roles_in_project(ctx, domain_name, bool(is_member))
        for project_id, domain_name, is_member in await db_session.execute(stmt)
    }


def _roles_in_project(
    ctx: ClientContext, project_domain_name: str, is_member: bool
) -> frozenset[PredefinedRole]:
    """The `ProjectScope` cases of the `_calculate_role_in_scope_for_*` functions."""
    from ai.backend.manager.models.user.row import UserRole

    match ctx.user_role:
        case UserRole.SUPERADMIN:
            return frozenset([PredefinedRole.OWNER if is_member else PredefinedRole.ADMIN])
        case UserRole.MONITOR:
            if project_domain_name != ctx.domain_name:
                return _EMPTY_FSET
            if is_member:
                return frozenset([PredefinedRole.ADMIN, PredefinedRole.PRIVILEGED_MEMBER])
            return frozenset([PredefinedRole.ADMIN])
        case UserRole.ADMIN:
            if project_domain_name != ctx.domain_name:
                return _EMPTY_FSET
            return frozenset([PredefinedRole.OWNER if is_member else PredefinedRole.ADMIN])
        case UserRole.USER:
            return frozenset([PredefinedRole.PRIVILEGED_MEMBER]) if is_member else _EMPTY_FSET


async def _calculate_role_in_scope_for_suadmin(
    ctx: ClientContext, db_session: AsyncSession, scope: ScopeType
) -> frozenset[PredefinedRole]:
    from ai.backend.manager.models.domain.row import DomainRow
    from ai.backend.manager.models.project.row import ProjectRow
    from ai.backend.manager.models.user.row import UserRow
    from ai.backend.manager.models.virtual_entity.queries import user_scope_membership_exists

    match scope:
        case SystemScope():
            return frozenset([PredefinedRole.ADMIN])
        case DomainScope(domain_name):
            stmt = (
                sa.select(DomainRow)
                .where(DomainRow.name == domain_name)
                .options(load_only(DomainRow.name))
            )
            domain_row = cast(DomainRow | None, await db_session.scalar(stmt))
            if domain_row is not None:
                return frozenset([PredefinedRole.ADMIN])
            return _EMPTY_FSET
        case ProjectScope(project_id):
            project_stmt = sa.select(
                user_scope_membership_exists(ProjectEntityType(), ProjectRow.id, ctx.user_id)
            ).where(ProjectRow.id == project_id)
            project_row = (await db_session.execute(project_stmt)).first()
            if project_row is None:
                return _EMPTY_FSET
            (is_member,) = project_row
            if is_member:
                return frozenset([PredefinedRole.OWNER])
            return frozenset([PredefinedRole.ADMIN])
        case UserScope(user_id):
            if ctx.user_id == user_id:
                return frozenset([PredefinedRole.OWNER])
            user_stmt = (
                sa.select(UserRow).where(UserRow.uuid == user_id).options(load_only(UserRow.uuid))
            )
            user_row = cast(UserRow | None, await db_session.scalar(user_stmt))
            if user_row is not None:
                return frozenset([PredefinedRole.ADMIN])
            return _EMPTY_FSET


async def _calculate_role_in_scope_for_monitor(
    ctx: ClientContext, db_session: AsyncSession, scope: ScopeType
) -> frozenset[PredefinedRole]:
    from ai.backend.manager.models.domain.row import DomainRow
    from ai.backend.manager.models.project.row import ProjectRow
    from ai.backend.manager.models.user.row import UserRow
    from ai.backend.manager.models.virtual_entity.queries import user_scope_membership_exists

    match scope:
        case SystemScope():
            return frozenset([PredefinedRole.MONITOR])
        case DomainScope(domain_name):
            stmt = (
                sa.select(DomainRow)
                .where(DomainRow.name == domain_name)
                .options(load_only(DomainRow.name))
            )
            domain_row = cast(DomainRow | None, await db_session.scalar(stmt))
            if domain_row is not None:
                return frozenset([PredefinedRole.MONITOR])
            return _EMPTY_FSET
        case ProjectScope(project_id):
            project_stmt = sa.select(
                ProjectRow.domain_name,
                user_scope_membership_exists(ProjectEntityType(), ProjectRow.id, ctx.user_id),
            ).where(ProjectRow.id == project_id)
            project_row = (await db_session.execute(project_stmt)).first()
            if project_row is None:
                return _EMPTY_FSET
            project_domain_name, is_member = project_row
            if project_domain_name != ctx.domain_name:
                return _EMPTY_FSET
            if is_member:
                return frozenset([PredefinedRole.ADMIN, PredefinedRole.PRIVILEGED_MEMBER])
            return frozenset([PredefinedRole.ADMIN])
        case UserScope(user_id):
            if ctx.user_id == user_id:
                return frozenset([PredefinedRole.OWNER])
            user_stmt = (
                sa.select(UserRow).where(UserRow.uuid == user_id).options(load_only(UserRow.uuid))
            )
            user_row = cast(UserRow | None, await db_session.scalar(user_stmt))
            if user_row is not None:
                return frozenset([PredefinedRole.MONITOR])
            return _EMPTY_FSET


async def _calculate_role_in_scope_for_admin(
    ctx: ClientContext, db_session: AsyncSession, scope: ScopeType
) -> frozenset[PredefinedRole]:
    from ai.backend.manager.models.project.row import ProjectRow
    from ai.backend.manager.models.user.row import UserRow
    from ai.backend.manager.models.virtual_entity.queries import user_scope_membership_exists

    match scope:
        case SystemScope():
            return frozenset([PredefinedRole.ADMIN])
        case DomainScope(domain_name):
            if ctx.domain_name == domain_name:
                return frozenset([PredefinedRole.ADMIN])
            return _EMPTY_FSET
        case ProjectScope(project_id):
            project_stmt = sa.select(
                ProjectRow.domain_name,
                user_scope_membership_exists(ProjectEntityType(), ProjectRow.id, ctx.user_id),
            ).where(ProjectRow.id == project_id)
            project_row = (await db_session.execute(project_stmt)).first()
            if project_row is None:
                return _EMPTY_FSET
            project_domain_name, is_member = project_row
            if project_domain_name != ctx.domain_name:
                return _EMPTY_FSET
            if is_member:
                return frozenset([PredefinedRole.OWNER])
            return frozenset([PredefinedRole.ADMIN])
        case UserScope(user_id, domain_name):
            if ctx.user_id == user_id:
                return frozenset([PredefinedRole.OWNER])
            if domain_name is not None:
                _domain_name = domain_name
            else:
                user_stmt = (
                    sa.select(UserRow)
                    .where(UserRow.uuid == user_id)
                    .options(load_only(UserRow.domain_name))
                )
                user_row = cast(UserRow | None, await db_session.scalar(user_stmt))
                if user_row is None:
                    return _EMPTY_FSET
                _domain_name = user_row.domain_name
            if _domain_name == ctx.domain_name:
                return frozenset([PredefinedRole.ADMIN])
            return _EMPTY_FSET


async def _calculate_role_in_scope_for_user(
    ctx: ClientContext, db_session: AsyncSession, scope: ScopeType
) -> frozenset[PredefinedRole]:
    from ai.backend.manager.models.virtual_entity.queries import user_scope_membership_exists

    match scope:
        case SystemScope():
            return frozenset([PredefinedRole.MEMBER])
        case DomainScope(domain_name):
            if ctx.domain_name == domain_name:
                return frozenset([PredefinedRole.MEMBER])
            return _EMPTY_FSET
        case ProjectScope(project_id):
            stmt = sa.select(
                user_scope_membership_exists(ProjectEntityType(), project_id, ctx.user_id)
            )
            if await db_session.scalar(stmt):
                return frozenset([PredefinedRole.PRIVILEGED_MEMBER])
            return _EMPTY_FSET
        case UserScope(user_id):
            if ctx.user_id == user_id:
                return frozenset([PredefinedRole.OWNER])
            return _EMPTY_FSET


class BaseScope(metaclass=ABCMeta):
    @abstractmethod
    @override
    def __str__(self) -> str:
        pass

    @abstractmethod
    def serialize(self) -> str:
        pass

    @classmethod
    @abstractmethod
    def deserialize(cls, val: str) -> Self:
        pass


@dataclass(frozen=True)
class SystemScope(BaseScope):
    @override
    def __str__(self) -> str:
        return "system scope()"

    @override
    def serialize(self) -> str:
        return "system:"

    @classmethod
    @override
    def deserialize(cls, val: str) -> Self:
        type_, _, _ = val.partition(":")
        if type_ != "system":
            raise ScopeTypeMismatch
        return cls()


@dataclass(frozen=True)
class DomainScope(BaseScope):
    domain_name: str

    @override
    def __str__(self) -> str:
        return f"Domain(name: {self.domain_name})"

    @override
    def serialize(self) -> str:
        return f"domain:{self.domain_name}"

    @classmethod
    @override
    def deserialize(cls, val: str) -> Self:
        type_, _, domain_name = val.partition(":")
        if type_ != "domain":
            raise ScopeTypeMismatch
        return cls(domain_name)


@dataclass(frozen=True)
class ProjectScope(BaseScope):
    project_id: uuid.UUID
    domain_name: str | None = None

    @override
    def __str__(self) -> str:
        return f"Project(id: {self.project_id}, domain: {self.domain_name}])"

    @override
    def serialize(self) -> str:
        if self.domain_name is not None:
            return f"project:{self.project_id}:{self.domain_name}"
        return f"project:{self.project_id}"

    @classmethod
    @override
    def deserialize(cls, val: str) -> Self:
        type_, _, values = val.partition(":")
        if type_ != "project":
            raise ScopeTypeMismatch
        raw_project_id, _, domain_name = values.partition(":")
        if domain_name:
            return cls(uuid.UUID(raw_project_id), domain_name)
        return cls(uuid.UUID(raw_project_id))


@dataclass(frozen=True)
class UserScope(BaseScope):
    user_id: uuid.UUID
    domain_name: str | None = None

    @override
    def __str__(self) -> str:
        return f"User(id: {self.user_id}, domain: {self.domain_name})"

    @override
    def serialize(self) -> str:
        if self.domain_name is not None:
            return f"user:{self.user_id}:{self.domain_name}"
        return f"user:{self.user_id}"

    @classmethod
    @override
    def deserialize(cls, val: str) -> Self:
        type_, _, values = val.partition(":")
        if type_ != "user":
            raise ScopeTypeMismatch
        raw_user_id, _, domain_name = values.partition(":")
        if domain_name:
            return cls(uuid.UUID(raw_user_id), domain_name)
        return cls(uuid.UUID(raw_user_id))


type ScopeType = SystemScope | DomainScope | ProjectScope | UserScope


def deserialize_scope(val: str) -> ScopeType:
    """
    Deserialize a string value in the format '<SCOPE_TYPE>:<SCOPE_ID>'.

    This function takes a string input representing a scope and deserializes it into `Scope` object
    containing the scope type, scope ID (if applicable), and an optional additional scope ID.

    The input should adhere to one of the following formats:
    1. '<SCOPE_TYPE>' (for system scope)
    2. '<SCOPE_TYPE>:<SCOPE_ID>'

    Scope types and their corresponding ID formats:
    - system: No ID (covers the whole system)
    - domain: String ID
    - project: UUID
    - user: UUID

    Args:
        value (str): The input string to deserialize, in one of the specified formats.

    Returns:
        One of [SystemScope, DomainScope, ProjectScope, UserScope] object.

    Raises:
        rbac.exceptions.InvalidScope:
            If the input string does not conform to the expected formats or if the scope type is invalid.
        ValueError:
            If the scope ID format doesn't match the expected type for the given scope.

    Examples:
        >>> deserialize_scope("system")
        SystemScope()
        >>> deserialize_scope("domain:default")
        DomainScope("default")
        >>> deserialize_scope("project:123e4567-e89b-12d3-a456-426614174000")
        ProjectScope(UUID('123e4567-e89b-12d3-a456-426614174000'))
        >>> deserialize_scope("user:123e4567-e89b-12d3-a456-426614174000")
        UserScope(UUID('123e4567-e89b-12d3-a456-426614174000'))
    """
    for scope in (SystemScope, DomainScope, ProjectScope, UserScope):
        try:
            return scope.deserialize(val)
        except ScopeTypeMismatch:
            continue
    raise InvalidScope(f"Invalid scope (s: {scope})")


# Extra scope is to address some scopes that contain specific object types
# such as registries for images, scaling groups for agents, storage hosts for vfolders etc.
class ExtraScope:
    pass


@dataclass(frozen=True)
class StorageHost(ExtraScope):
    name: str


@dataclass(frozen=True)
class ImageRegistry(ExtraScope):
    name: str


@dataclass(frozen=True)
class ResourceGroup(ExtraScope):
    name: str


@dataclass(frozen=True)
class ContainerRegistryScope(ExtraScope):
    registry_id: uuid.UUID

    @override
    def __str__(self) -> str:
        return f"container_registry:{self.registry_id!s}"

    @override
    def __repr__(self) -> str:
        return self.__str__()

    @classmethod
    def parse(cls, raw: str) -> ContainerRegistryScope:
        _scope_type, _, registry_id = raw.partition(":")
        return cls(uuid.UUID(registry_id))


ObjectType = TypeVar("ObjectType")
ObjectIDType = TypeVar("ObjectIDType")


@dataclass
class AbstractPermissionContext[PermissionType, ObjectType, ObjectIDType](metaclass=ABCMeta):
    """
    Define permissions under given User, Project or Domain scopes.
    Each field of this class represents a mapping of ["accessible scope id", "permissions under the scope"].
    For example, `project` field has a mapping of ["accessible project id", "permissions under the project"].
    {
        "PROJECT_A_ID": {"READ", "WRITE", "DELETE"}
        "PROJECT_B_ID": {"READ"}
    }

    `additional` and `overriding` fields have a mapping of ["object id", "permissions applied to the object"].
    `additional` field is used to add permissions to specific objects. It can be used for admins.
    `overriding` field is used to address exceptional cases such as permission overriding or cover other scopes(scaling groups or storage hosts etc).
    """

    user_id_to_permission_map: Mapping[uuid.UUID, frozenset[PermissionType]] = field(
        default_factory=dict
    )
    project_id_to_permission_map: Mapping[uuid.UUID, frozenset[PermissionType]] = field(
        default_factory=dict
    )
    domain_name_to_permission_map: Mapping[str, frozenset[PermissionType]] = field(
        default_factory=dict
    )

    object_id_to_additional_permission_map: Mapping[ObjectIDType, frozenset[PermissionType]] = (
        field(default_factory=dict)
    )
    object_id_to_overriding_permission_map: Mapping[ObjectIDType, frozenset[PermissionType]] = (
        field(default_factory=dict)
    )

    def filter_by_permission(self, permission_to_include: PermissionType) -> None:
        self.user_id_to_permission_map = {
            uid: permissions
            for uid, permissions in self.user_id_to_permission_map.items()
            if permission_to_include in permissions
        }
        self.project_id_to_permission_map = {
            pid: permissions
            for pid, permissions in self.project_id_to_permission_map.items()
            if permission_to_include in permissions
        }
        self.domain_name_to_permission_map = {
            dname: permissions
            for dname, permissions in self.domain_name_to_permission_map.items()
            if permission_to_include in permissions
        }
        self.object_id_to_additional_permission_map = {
            obj_id: permissions
            for obj_id, permissions in self.object_id_to_additional_permission_map.items()
            if permission_to_include in permissions
        }
        self.object_id_to_overriding_permission_map = {
            obj_id: permissions
            for obj_id, permissions in self.object_id_to_overriding_permission_map.items()
            if permission_to_include in permissions
        }

    def merge(self, trgt: Self) -> None:
        def _merge_map(
            src: Mapping[Any, frozenset[PermissionType]],
            trgt: Mapping[Any, frozenset[PermissionType]],
        ) -> dict[Any, frozenset[PermissionType]]:
            val = {}
            for key in {*src.keys(), *trgt.keys()}:
                val[key] = src.get(key, frozenset()) | trgt.get(key, frozenset())
            return val

        self.user_id_to_permission_map = _merge_map(
            self.user_id_to_permission_map, trgt.user_id_to_permission_map
        )
        self.project_id_to_permission_map = _merge_map(
            self.project_id_to_permission_map, trgt.project_id_to_permission_map
        )
        self.domain_name_to_permission_map = _merge_map(
            self.domain_name_to_permission_map, trgt.domain_name_to_permission_map
        )
        self.object_id_to_additional_permission_map = _merge_map(
            self.object_id_to_additional_permission_map, trgt.object_id_to_additional_permission_map
        )
        self.object_id_to_overriding_permission_map = _merge_map(
            self.object_id_to_overriding_permission_map, trgt.object_id_to_overriding_permission_map
        )

    def __add__(self, other: Self) -> Self:
        self.merge(other)
        return self

    @abstractmethod
    async def build_query(self) -> sa.sql.Select[Any] | None:
        pass

    @abstractmethod
    async def calculate_final_permission(self, rbac_obj: ObjectType) -> frozenset[PermissionType]:
        """
        Calculate the final permissions applied to the given object based on the fields in this class.
        """
        pass


class AbstractPermissionContextBuilder[
    PermissionType: BasePermission,
    PermissionContextType: AbstractPermissionContext[Any, Any, Any],
](metaclass=ABCMeta):
    @abstractmethod
    async def calculate_permission(
        self,
        ctx: ClientContext,
        target_scope: ScopeType,
    ) -> frozenset[PermissionType]:
        pass

    @classmethod
    async def _calculate_permission_by_predefined_roles(
        cls,
        roles: Iterable[PredefinedRole],
    ) -> frozenset[PermissionType]:
        result: frozenset[PermissionType] = frozenset()
        for role in roles:
            result |= await cls._calculate_permission_by_role(role)
        return result

    @classmethod
    async def _calculate_permission_by_role(
        cls,
        role: PredefinedRole,
    ) -> frozenset[PermissionType]:
        # This forces to implement a get_permission() method for each Built-in role.
        match role:
            case PredefinedRole.OWNER:
                return await cls._permission_for_owner()
            case PredefinedRole.ADMIN:
                return await cls._permission_for_admin()
            case PredefinedRole.MONITOR:
                return await cls._permission_for_monitor()
            case PredefinedRole.PRIVILEGED_MEMBER:
                return await cls._permission_for_privileged_member()
            case PredefinedRole.MEMBER:
                return await cls._permission_for_member()

    async def build(
        self,
        ctx: ClientContext,
        target_scope: ScopeType,
        requested_permission: PermissionType,
    ) -> PermissionContextType:
        permission_ctx: PermissionContextType
        match target_scope:
            case SystemScope():
                permission_ctx = await self.build_ctx_in_system_scope(ctx)
            case DomainScope():
                permission_ctx = await self.build_ctx_in_domain_scope(ctx, target_scope)
            case ProjectScope():
                permission_ctx = await self.build_ctx_in_project_scope(ctx, target_scope)
            case UserScope():
                permission_ctx = await self.build_ctx_in_user_scope(ctx, target_scope)
        permission_ctx.filter_by_permission(requested_permission)
        return permission_ctx

    @abstractmethod
    async def build_ctx_in_system_scope(self, ctx: ClientContext) -> PermissionContextType:
        pass

    @abstractmethod
    async def build_ctx_in_domain_scope(
        self,
        ctx: ClientContext,
        scope: DomainScope,
    ) -> PermissionContextType:
        pass

    @abstractmethod
    async def build_ctx_in_project_scope(
        self, ctx: ClientContext, scope: ProjectScope
    ) -> PermissionContextType:
        pass

    @abstractmethod
    async def build_ctx_in_user_scope(
        self, ctx: ClientContext, scope: UserScope
    ) -> PermissionContextType:
        pass

    @classmethod
    @abstractmethod
    async def _permission_for_owner(
        cls,
    ) -> frozenset[PermissionType]:
        pass

    @classmethod
    @abstractmethod
    async def _permission_for_admin(
        cls,
    ) -> frozenset[PermissionType]:
        pass

    @classmethod
    @abstractmethod
    async def _permission_for_monitor(
        cls,
    ) -> frozenset[PermissionType]:
        pass

    @classmethod
    @abstractmethod
    async def _permission_for_privileged_member(
        cls,
    ) -> frozenset[PermissionType]:
        pass

    @classmethod
    @abstractmethod
    async def _permission_for_member(
        cls,
    ) -> frozenset[PermissionType]:
        pass


class RBACModel[PermissionType: BasePermission]:
    @property
    @abstractmethod
    def permissions(self) -> Container[PermissionType]:
        pass


T_RBACModel = TypeVar("T_RBACModel", bound=RBACModel[Any])
T_PropertyReturn = TypeVar("T_PropertyReturn")


def required_permission[PermissionType: BasePermission](
    permission: PermissionType,
) -> Callable[
    [Callable[[T_RBACModel], T_PropertyReturn]], Callable[[T_RBACModel], T_PropertyReturn | None]
]:
    def wrapper(
        property_func: Callable[[T_RBACModel], T_PropertyReturn],
    ) -> Callable[[T_RBACModel], T_PropertyReturn | None]:
        def wrapped(self: T_RBACModel) -> T_PropertyReturn | None:
            if permission in self.permissions:
                return property_func(self)
            return None

        return wrapped

    return wrapper
