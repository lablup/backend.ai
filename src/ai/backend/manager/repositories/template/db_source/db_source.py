from __future__ import annotations

import uuid
from collections.abc import Collection, Iterable, Mapping
from datetime import UTC, datetime
from typing import TYPE_CHECKING, Any

import sqlalchemy as sa
from sqlalchemy.ext.asyncio import AsyncConnection as SAConnection

from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.session_template import SessionTemplateID
from ai.backend.common.data.entity.types import EntityIdentifier
from ai.backend.common.data.entity.user import UserID
from ai.backend.manager.data.session_template.types import TemplateType
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.errors.common import GenericForbidden
from ai.backend.manager.models.domain.row import domains
from ai.backend.manager.models.keypair.row import keypairs
from ai.backend.manager.models.project.row import groups
from ai.backend.manager.models.session_template.creators import SessionTemplateCreator
from ai.backend.manager.models.session_template.row import SessionTemplateRow
from ai.backend.manager.models.user.row import UserRole, users
from ai.backend.manager.models.virtual_entity.queries import (
    user_scope_membership_exists,
    user_scope_membership_query,
)
from ai.backend.manager.repositories.ops.v2.share.provider import ShareOpsProvider
from ai.backend.manager.utils import check_if_requester_is_eligible_to_act_as_target_user

if TYPE_CHECKING:
    from ai.backend.manager.models.utils import ExtendedAsyncSAEngine


class TemplateDBSource:
    """Database source for session/cluster template operations."""

    _db: ExtendedAsyncSAEngine
    _ops: ShareOpsProvider

    def __init__(self, db: ExtendedAsyncSAEngine, ops_provider: ShareOpsProvider) -> None:
        self._db = db
        self._ops = ops_provider

    # --- Owner resolution ---

    async def resolve_owner(
        self,
        requester_uuid: uuid.UUID,
        requester_access_key: str,
        requester_role: UserRole,
        requester_domain: str,
        requesting_domain: str,
        requesting_project_id: ProjectID,
        owner_access_key: str | None = None,
    ) -> tuple[uuid.UUID, ProjectID]:
        """Resolve owner UUID for template operations against a pre-resolved project.

        The caller is responsible for resolving the project name to ``requesting_project_id``
        (e.g. via ``ProjectRepository.project_id_by_name_in_domain``); this method handles
        on-behalf-of access-key delegation, domain validation, and role-based authorization.
        """
        async with self._db.begin_readonly() as conn:
            if owner_access_key is not None and owner_access_key != requester_access_key:
                query = (
                    sa
                    .select(keypairs.c.user, users.c.role, users.c.domain_name)
                    .select_from(sa.join(keypairs, users, keypairs.c.user == users.c.uuid))
                    .where(keypairs.c.access_key == owner_access_key)
                )
                result = await conn.execute(query)
                row = result.first()
                if row is None:
                    raise InvalidAPIParameters("Unknown owner access key")
                owner_domain = row.domain_name
                owner_uuid = row.user
                owner_role = row.role
                self._check_delegation(requester_role, requester_domain, owner_role, owner_domain)
            else:
                owner_domain = requester_domain
                owner_uuid = requester_uuid
                owner_role = requester_role

            await self._check_owner_in_project(
                conn, owner_uuid, owner_role, owner_domain, requesting_domain, requesting_project_id
            )

        return owner_uuid, requesting_project_id

    async def check_item_owners(
        self,
        requester_uuid: UserID,
        requester_role: UserRole,
        requester_domain: str,
        requesting_domain: str,
        owners: Collection[tuple[UserID, ProjectID]],
    ) -> None:
        """Check each (user, project) named by a template item with the rules of
        ``resolve_owner``, and that the project is in ``requesting_domain``."""
        async with self._db.begin_readonly() as conn:
            for owner_uuid, project_id in owners:
                owner = (
                    await conn.execute(
                        sa.select(users.c.role, users.c.domain_name).where(
                            users.c.uuid == owner_uuid
                        )
                    )
                ).first()
                if owner is None:
                    raise InvalidAPIParameters("Unknown owner user")
                if owner_uuid != requester_uuid:
                    self._check_delegation(
                        requester_role, requester_domain, owner.role, owner.domain_name
                    )
                project_domain = await conn.scalar(
                    sa.select(groups.c.domain_name).where(groups.c.id == project_id)
                )
                if project_domain != requesting_domain:
                    raise GenericForbidden("The project of a template must be in its domain.")
                await self._check_owner_in_project(
                    conn, owner_uuid, owner.role, owner.domain_name, requesting_domain, project_id
                )

    def _check_delegation(
        self,
        requester_role: UserRole,
        requester_domain: str,
        owner_role: UserRole,
        owner_domain: str,
    ) -> None:
        try:
            check_if_requester_is_eligible_to_act_as_target_user(
                requester_role,
                requester_domain,
                owner_role,
                owner_domain,
            )
        except RuntimeError as e:
            raise GenericForbidden(str(e)) from e

    async def _check_owner_in_project(
        self,
        conn: SAConnection,
        owner_uuid: uuid.UUID,
        owner_role: UserRole,
        owner_domain: str,
        requesting_domain: str,
        project_id: ProjectID,
    ) -> None:
        """Check that the owner can own a template in the project. The caller checks that
        the project is in ``requesting_domain``."""
        # Validate domain is active
        query = (
            sa
            .select(domains.c.name)
            .select_from(domains)
            .where((domains.c.name == owner_domain) & domains.c.is_active)
        )
        qresult = await conn.execute(query)
        if qresult.scalar() is None:
            raise InvalidAPIParameters("Invalid domain")

        if owner_role == UserRole.SUPERADMIN:
            return
        if owner_role == UserRole.ADMIN:
            if requesting_domain != owner_domain:
                raise InvalidAPIParameters("You can only set the domain to the owner's domain.")
            return
        if requesting_domain != owner_domain:
            raise InvalidAPIParameters("You can only set the domain to your domain.")
        membership_query = sa.select(
            user_scope_membership_exists(ProjectEntityType(), project_id, owner_uuid)
        )
        if not await conn.scalar(membership_query):
            raise InvalidAPIParameters("Invalid group")

    # --- Task template operations ---

    async def create_task_templates(
        self,
        domain_name: str,
        items: list[dict[str, Any]],
    ) -> list[dict[str, str]]:
        """Create one or more task templates. Each item must have: id, user_uuid, group_id, name, template."""
        creators = [
            SessionTemplateCreator(
                template_id=SessionTemplateID(uuid.UUID(item["id"])),
                template_type=TemplateType.TASK,
                domain_name=domain_name,
                user_uuid=UserID(item["user_uuid"]),
                group_id=self._project_id(item["group_id"]),
                name=item["name"],
                template=item["template"],
                created_at=datetime.now(UTC),
            )
            for item in items
        ]
        async with self._ops.write_ops() as w:
            await w.atomic_create_entities(creators)
        return [{"id": item["id"], "user": str(item["user_uuid"])} for item in items]

    def _project_id(self, group_id: uuid.UUID | None) -> ProjectID | None:
        return ProjectID(group_id) if group_id is not None else None

    def _owning_scopes(
        self, user_uuid: uuid.UUID, group_id: uuid.UUID | None
    ) -> list[EntityIdentifier]:
        """The scopes a template with this owner and project is created in."""
        scopes: list[EntityIdentifier] = [UserID(user_uuid)]
        if group_id is not None:
            scopes.append(ProjectID(group_id))
        return scopes

    async def list_task_templates(self, user_uuid: uuid.UUID) -> list[dict[str, Any]]:
        """List all active task templates with user/group info."""
        async with self._db.begin_readonly() as conn:
            j = sa.join(
                SessionTemplateRow,
                users,
                SessionTemplateRow.user_uuid == users.c.uuid,
                isouter=True,
            ).join(groups, SessionTemplateRow.group_id == groups.c.id, isouter=True)
            q = (
                sa
                .select(SessionTemplateRow.__table__, users.c.email, groups.c.name)
                .set_label_style(sa.LABEL_STYLE_TABLENAME_PLUS_COL)
                .select_from(j)
                .where(
                    (SessionTemplateRow.is_active) & (SessionTemplateRow.type == TemplateType.TASK),
                )
            )
            result = await conn.execute(q)
            entries: list[dict[str, Any]] = []
            for row in result.fetchall():
                is_owner = row.session_templates_user_uuid == user_uuid
                entries.append({
                    "name": row.session_templates_name,
                    "id": row.session_templates_id,
                    "created_at": row.session_templates_created_at,
                    "is_owner": is_owner,
                    "user": (
                        str(row.session_templates_user_uuid)
                        if row.session_templates_user_uuid
                        else None
                    ),
                    "group": (
                        str(row.session_templates_group_id)
                        if row.session_templates_group_id
                        else None
                    ),
                    "user_email": row.users_email,
                    "group_name": row.groups_name,
                    "domain_name": None,
                    "type": row.session_templates_type,
                    "template": row.session_templates_template,
                })
            return entries

    async def get_task_template(self, template_id: str) -> dict[str, Any] | None:
        """Get a single active task template by ID."""
        async with self._db.begin_readonly() as conn:
            q = (
                sa
                .select(
                    SessionTemplateRow.template,
                    SessionTemplateRow.name,
                    SessionTemplateRow.user_uuid,
                    SessionTemplateRow.group_id,
                )
                .select_from(SessionTemplateRow)
                .where(
                    (SessionTemplateRow.id == template_id)
                    & (SessionTemplateRow.is_active)
                    & (SessionTemplateRow.type == TemplateType.TASK),
                )
            )
            result = await conn.execute(q)
            row = result.first()
            if row is None:
                return None
            return {
                "template": row.template,
                "name": row.name,
                "user_uuid": row.user_uuid,
                "group_id": row.group_id,
            }

    async def task_template_exists(self, template_id: str) -> bool:
        """Check if an active task template exists."""
        async with self._db.begin_readonly() as conn:
            q = (
                sa
                .select(SessionTemplateRow.id)
                .select_from(SessionTemplateRow)
                .where(
                    (SessionTemplateRow.id == template_id)
                    & (SessionTemplateRow.is_active)
                    & (SessionTemplateRow.type == TemplateType.TASK),
                )
            )
            result = await conn.scalar(q)
            return result is not None

    async def update_task_template(
        self,
        template_id: str,
        group_id: uuid.UUID,
        user_uuid: uuid.UUID,
        name: str,
        template_data: Mapping[str, Any],
    ) -> int:
        """Update a task template; a changed owner or project moves it there. Returns rowcount."""
        async with self._db.begin() as conn:
            previous = (
                await conn.execute(
                    sa.select(SessionTemplateRow.user_uuid, SessionTemplateRow.group_id).where(
                        SessionTemplateRow.id == template_id
                    )
                )
            ).first()
            q = (
                sa
                .update(SessionTemplateRow)
                .values({
                    "group_id": group_id,
                    "user_uuid": user_uuid,
                    "name": name,
                    "template": template_data,
                })
                .where(SessionTemplateRow.id == template_id)
            )
            result = await conn.execute(q)
            rowcount = result.rowcount
        if previous is None:
            return rowcount
        from_scopes = self._owning_scopes(previous.user_uuid, previous.group_id)
        to_scopes = self._owning_scopes(user_uuid, group_id)
        if set(from_scopes) != set(to_scopes):
            async with self._ops.write_ops() as w:
                await w.transfer(from_scopes, to_scopes, SessionTemplateID(uuid.UUID(template_id)))
        return rowcount

    # --- Cluster template operations ---

    async def create_cluster_template(
        self,
        domain_name: str,
        group_id: uuid.UUID,
        user_uuid: uuid.UUID,
        name: str,
        template_data: Mapping[str, Any],
    ) -> str:
        """Create a cluster template. Returns template ID."""
        template_id = uuid.uuid4()
        async with self._ops.write_ops() as w:
            await w.create_entity(
                SessionTemplateCreator(
                    template_id=SessionTemplateID(template_id),
                    template_type=TemplateType.CLUSTER,
                    domain_name=domain_name,
                    user_uuid=UserID(user_uuid),
                    group_id=self._project_id(group_id),
                    name=name,
                    template=template_data,
                    created_at=datetime.now(UTC),
                )
            )
        return template_id.hex

    async def list_cluster_templates_all(self, user_uuid: uuid.UUID) -> list[dict[str, Any]]:
        """List all active cluster templates (superadmin + all mode)."""
        async with self._db.begin_readonly() as conn:
            j = sa.join(
                SessionTemplateRow,
                users,
                SessionTemplateRow.user_uuid == users.c.uuid,
                isouter=True,
            ).join(groups, SessionTemplateRow.group_id == groups.c.id, isouter=True)
            q = (
                sa
                .select(SessionTemplateRow.__table__, users.c.email, groups.c.name)
                .set_label_style(sa.LABEL_STYLE_TABLENAME_PLUS_COL)
                .select_from(j)
                .where(
                    (SessionTemplateRow.is_active)
                    & (SessionTemplateRow.type == TemplateType.CLUSTER),
                )
            )
            result = await conn.execute(q)
            entries: list[dict[str, Any]] = []
            for row in result:
                is_owner = row.session_templates_user_uuid == user_uuid
                entries.append({
                    "name": row.session_templates_name,
                    "id": row.session_templates_id,
                    "created_at": row.session_templates_created_at,
                    "is_owner": is_owner,
                    "user": (
                        str(row.session_templates_user_uuid)
                        if row.session_templates_user_uuid
                        else None
                    ),
                    "group": (
                        str(row.session_templates_group_id)
                        if row.session_templates_group_id
                        else None
                    ),
                    "user_email": row.users_email,
                    "group_name": row.groups_name,
                })
            return entries

    async def list_accessible_templates(
        self,
        template_type: TemplateType,
        user_uuid: uuid.UUID,
        user_role: UserRole,
        domain_name: str,
        allowed_types: Iterable[str],
        group_id_filter: uuid.UUID | None = None,
    ) -> list[dict[str, Any]]:
        """The templates of ``template_type`` the user may see: their own, and those of
        the projects they are in (every project of the domain for an admin)."""
        extra_conds = None
        if group_id_filter is not None:
            extra_conds = SessionTemplateRow.group_id == group_id_filter

        entries: list[dict[str, Any]] = []
        async with self._db.begin_readonly() as conn:
            if "user" in allowed_types:
                j = sa.join(SessionTemplateRow, users, SessionTemplateRow.user_uuid == users.c.uuid)
                query = (
                    sa
                    .select(
                        SessionTemplateRow.name,
                        SessionTemplateRow.id,
                        SessionTemplateRow.created_at,
                        SessionTemplateRow.user_uuid,
                        SessionTemplateRow.group_id,
                        SessionTemplateRow.type,
                        SessionTemplateRow.template,
                        users.c.email,
                    )
                    .select_from(j)
                    .where(
                        (SessionTemplateRow.user_uuid == user_uuid)
                        & SessionTemplateRow.is_active
                        & (SessionTemplateRow.type == template_type),
                    )
                )
                if extra_conds is not None:
                    query = query.where(extra_conds)
                result = await conn.execute(query)
                for row in result:
                    entries.append({
                        "name": row.name,
                        "id": row.id,
                        "created_at": row.created_at,
                        "is_owner": True,
                        "user": str(row.user_uuid) if row.user_uuid else None,
                        "group": str(row.group_id) if row.group_id else None,
                        "user_email": row.email,
                        "group_name": None,
                        "type": row.type,
                        "template": row.template,
                    })

            if "group" in allowed_types:
                if user_role == UserRole.ADMIN:
                    grp_query = (
                        sa
                        .select(groups.c.id)
                        .select_from(groups)
                        .where(groups.c.domain_name == domain_name)
                    )
                    result = await conn.execute(grp_query)
                    group_ids = [g.id for g in result.fetchall()]
                else:
                    result = await conn.execute(
                        user_scope_membership_query(ProjectEntityType(), user_uuid)
                    )
                    group_ids = [g.scope_id for g in result.fetchall()]

                j3 = sa.join(SessionTemplateRow, groups, SessionTemplateRow.group_id == groups.c.id)
                grp_tmpl_query = (
                    sa
                    .select(
                        SessionTemplateRow.name,
                        SessionTemplateRow.id,
                        SessionTemplateRow.created_at,
                        SessionTemplateRow.user_uuid,
                        SessionTemplateRow.group_id,
                        SessionTemplateRow.type,
                        SessionTemplateRow.template,
                        groups.c.name,
                    )
                    .set_label_style(sa.LABEL_STYLE_TABLENAME_PLUS_COL)
                    .select_from(j3)
                    .where(
                        SessionTemplateRow.group_id.in_(group_ids)
                        & SessionTemplateRow.is_active
                        & (SessionTemplateRow.type == template_type),
                    )
                )
                if extra_conds is not None:
                    grp_tmpl_query = grp_tmpl_query.where(extra_conds)
                if "user" in allowed_types:
                    grp_tmpl_query = grp_tmpl_query.where(SessionTemplateRow.user_uuid != user_uuid)
                result = await conn.execute(grp_tmpl_query)
                is_owner = user_role == UserRole.ADMIN
                for row in result:
                    entries.append({
                        "name": row.session_templates_name,
                        "id": row.session_templates_id,
                        "created_at": row.session_templates_created_at,
                        "is_owner": is_owner,
                        "user": (
                            str(row.session_templates_user_uuid)
                            if row.session_templates_user_uuid
                            else None
                        ),
                        "group": (
                            str(row.session_templates_group_id)
                            if row.session_templates_group_id
                            else None
                        ),
                        "user_email": None,
                        "group_name": row.groups_name,
                        "type": row.session_templates_type,
                        "template": row.session_templates_template,
                    })
        return entries

    async def get_cluster_template(self, template_id: str) -> dict[str, Any] | None:
        """Get a single active cluster template by ID. Returns template dict or None."""
        async with self._db.begin_readonly() as conn:
            q = (
                sa
                .select(SessionTemplateRow.template)
                .select_from(SessionTemplateRow)
                .where(
                    (SessionTemplateRow.id == template_id)
                    & (SessionTemplateRow.is_active)
                    & (SessionTemplateRow.type == TemplateType.CLUSTER),
                )
            )
            template = await conn.scalar(q)
            if template is None:
                return None
            if isinstance(template, dict):
                return template
            return dict(template)

    async def cluster_template_exists(self, template_id: str) -> bool:
        """Check if an active cluster template exists."""
        async with self._db.begin_readonly() as conn:
            q = (
                sa
                .select(SessionTemplateRow.id)
                .select_from(SessionTemplateRow)
                .where(
                    (SessionTemplateRow.id == template_id)
                    & (SessionTemplateRow.is_active)
                    & (SessionTemplateRow.type == TemplateType.CLUSTER),
                )
            )
            result = await conn.scalar(q)
            return result is not None

    async def update_cluster_template(
        self,
        template_id: str,
        template_data: Mapping[str, Any],
        name: str,
    ) -> int:
        """Update a cluster template. Returns rowcount."""
        async with self._db.begin() as conn:
            q = (
                sa
                .update(SessionTemplateRow)
                .values(template=template_data, name=name)
                .where(SessionTemplateRow.id == template_id)
            )
            result = await conn.execute(q)
            return result.rowcount

    # --- Shared operations ---

    async def soft_delete_template(self, template_id: str, template_type: TemplateType) -> int:
        """Soft-delete a template by setting is_active=False. Returns rowcount."""
        async with self._db.begin() as conn:
            q = (
                sa
                .update(SessionTemplateRow)
                .values(is_active=False)
                .where(
                    (SessionTemplateRow.id == template_id)
                    & (SessionTemplateRow.type == template_type),
                )
            )
            result = await conn.execute(q)
            return result.rowcount
