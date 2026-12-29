"""User writes: creating a user in full, and updating one, within one transaction.

Only the user domain writes a user, so the primitives sit here: the general v2
write ops plus these, and a repository handed the general ops never sees them.

Setting the user's projects is its own method — the projects are stated again on every
update, so joining them is not part of becoming a user. Creation calls it inside the
same transaction.
"""

from __future__ import annotations

import re
from collections.abc import Collection
from dataclasses import dataclass
from re import Pattern
from typing import ClassVar, cast
from uuid import UUID

import sqlalchemy as sa
from sqlalchemy.sql.expression import bindparam

from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.global_entity import GlobalEntityName
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.user import UserID
from ai.backend.manager.data.keypair.types import KeyPairData, KeyPairSecrets
from ai.backend.manager.data.permission.global_entity import global_entity_id
from ai.backend.manager.data.project.types import ProjectData
from ai.backend.manager.data.user.types import UserData
from ai.backend.manager.errors.resource import DomainNotFound
from ai.backend.manager.errors.user import (
    UserModificationBadRequest,
    UserModificationFailure,
    UserNotFound,
)
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.keypair.creators import DefaultKeypairCreator
from ai.backend.manager.models.keypair.row import keypairs
from ai.backend.manager.models.project.creators import ProjectCreator
from ai.backend.manager.models.project.row import ProjectRow, ProjectType
from ai.backend.manager.models.resource_policy.row import UserResourcePolicyRow
from ai.backend.manager.models.user.creators import UserCreator
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus, users
from ai.backend.manager.models.user.updaters import UserUpdater
from ai.backend.manager.models.virtual_entity.queries import user_scope_membership_query
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.ops.v2.resource_policy.write import (
    V2ResourcePolicyWriteOps,
)
from ai.backend.manager.repositories.ops.v2.roster.write import V2RosterWriteOps


@dataclass
class FullUserCreator:
    """The user to create and what its default keypair is made of. The domain it is
    created in is the user spec's own, and the keypair's active and admin flags are
    read off the user that was written rather than guessed from the spec."""

    user: UserCreator
    keypair_secrets: KeyPairSecrets
    keypair_resource_policy: str
    keypair_rate_limit: int | None = None


@dataclass
class FullUserCreatorResult:
    """A fully provisioned user, the keypair it authorizes with, and its personal project."""

    user: UserData
    keypair: KeyPairData
    personal_project: ProjectData


class V2UserWriteOps(V2RosterWriteOps, V2ResourcePolicyWriteOps):
    """The roster write ops plus provisioning and updating a user."""

    # groups.name is a slug of at most 64 characters; the tail is reserved for the
    # collision suffix a personal project's name may need.
    _NON_SLUG_CHARS: ClassVar[Pattern[str]] = re.compile(r"[^\w.-]")
    _SLUG_SEPARATOR_RUN: ClassVar[Pattern[str]] = re.compile(r"[._-]{2,}")
    _SLUG_EDGE_CHARS: ClassVar[str] = "._-"
    _PROJECT_NAME_BASE_LIMIT: ClassVar[int] = 60
    _PROJECT_NAME_SUFFIX_LIMIT: ClassVar[int] = 1000

    async def user_exists(self, email: str, username: str) -> bool:
        """Whether an account already holds either name."""
        return (
            await self._sess.scalar(
                sa.select(
                    sa.exists().where(sa.or_(UserRow.email == email, UserRow.username == username))
                )
            )
        ) or False

    async def create_user(self, creation: FullUserCreator) -> FullUserCreatorResult:
        """Provision a user: the row, its virtual entity, the domain that owns and
        governs it, the roles its scope's, its domain's and the public scope's presets
        call for, the keypair it authorizes with, and the personal project it alone
        belongs to."""
        domain_id = creation.user.domain_id
        # The user is created in its domain, so the domain has to be in the graph
        # first: one created before the graph, or by a data migration, has no node yet.
        await self._provision([domain_id])
        # Writes the user's place on the domain's roster too: the domain is the scope
        # the spec is created in, so it owns and governs the user.
        user = await self.create_role_managed_entity(creation.user)
        user_id = UserID(user.id)
        await self._grant_auto_assign_roles(
            [user_id, domain_id, global_entity_id(GlobalEntityName.PUBLIC)], user_id
        )
        keypair = await self._create_default_keypair(user, creation)
        personal_project = await self._create_personal_project(user_id, user.username, domain_id)
        await self.restate_user_resource_policy_share(user_id)
        await self.restate_keypair_resource_policy_share(user_id)
        return FullUserCreatorResult(user=user, keypair=keypair, personal_project=personal_project)

    async def update_user(self, updater: UserUpdater) -> UserData:
        """Validate and write the user's columns, and bring its keypairs in line with a
        changed role. The projects and the policy shares are the caller's to write."""
        user_id = updater.user_id
        to_update = updater.build_values()

        # Get current user data for validation (by UUID)
        current_user = await self._current_user_row(user_id)
        await self._refuse_unwritable_user(updater)

        # Check if new username is already taken by another user
        new_username = updater.username.optional_value()
        if new_username and new_username != current_user.username:
            username_exists = await self._check_username_exists_for_other_user(
                username=new_username, exclude_email=current_user.email
            )
            if username_exists:
                raise UserModificationBadRequest(
                    f"Username '{new_username}' is already taken by another user."
                )

        # Check if new domain_name exists
        new_domain_name = updater.domain_name.optional_value()
        if new_domain_name and new_domain_name != current_user.domain_name:
            domain_exists = await self._check_domain_exists(new_domain_name)
            if not domain_exists:
                raise UserModificationBadRequest(f"Domain '{new_domain_name}' does not exist.")

        # Check if new resource_policy exists
        new_resource_policy = updater.resource_policy.optional_value()
        if new_resource_policy and new_resource_policy != current_user.resource_policy:
            policy_exists = await self._check_resource_policy_exists(new_resource_policy)
            if not policy_exists:
                raise UserModificationBadRequest(
                    f"Resource policy '{new_resource_policy}' does not exist."
                )

        # Update user
        if updater.password.optional_value():
            to_update["password_changed_at"] = sa.func.now()
        status = updater.status.optional_value()
        if status is not None and status != current_user.status:
            to_update["status_info"] = "admin-requested"
        update_query = (
            sa
            .update(users)
            .where(users.c.uuid == user_id, *[g.condition() for g in updater.guard_checks()])
            .values(to_update)
            .returning(users)
        )
        result = await self._sess.execute(update_query)
        updated_user = result.first()
        if not updated_user:
            await self._refuse_unwritable_user(updater)
            raise UserModificationFailure("Failed to update user")

        # Handle role changes
        prev_role = current_user.role
        role = updater.role.optional_value()
        if role is not None and role != prev_role:
            await self._sync_keypair_roles(updated_user.uuid, role)
        return UserData.from_row(updated_user)

    async def _refuse_unwritable_user(self, updater: UserUpdater) -> None:
        """Raise the first guard of ``updater`` the user's current row fails."""
        guards = updater.guard_checks()
        stmt = sa.select(*[g.condition().label(f"guard_{i}") for i, g in enumerate(guards)]).where(
            users.c.uuid == updater.user_id
        )
        row = (await self._sess.execute(stmt)).mappings().first()
        if row is None:
            return
        for i, guard in enumerate(guards):
            if not row[f"guard_{i}"]:
                raise guard.error

    async def _check_domain_exists(self, domain_name: str) -> bool:
        query = sa.select(DomainRow.name).where(DomainRow.name == domain_name)
        result = await self._sess.scalar(query)
        return result is not None

    async def _check_resource_policy_exists(self, policy_name: str) -> bool:
        """Check if the resource policy exists."""
        query = sa.select(UserResourcePolicyRow.name).where(
            UserResourcePolicyRow.name == policy_name
        )
        result = await self._sess.scalar(query)
        return result is not None

    async def _check_username_exists_for_other_user(
        self, *, username: str, exclude_email: str
    ) -> bool:
        """Check if the username is already taken by another user."""
        query = sa.select(UserRow.uuid).where(
            sa.and_(UserRow.username == username, UserRow.email != exclude_email)
        )
        result = await self._sess.scalar(query)
        return result is not None

    async def _current_user_row(self, user_uuid: UUID) -> UserRow:
        """The user as it stands before the write. A Core-level select, so the row is a
        read-only snapshot the update does not change."""
        result = await self._sess.execute(sa.select(users).where(users.c.uuid == user_uuid))
        res = result.first()
        if res is None:
            raise UserNotFound(f"User with UUID {user_uuid} not found.")
        return cast(UserRow, res)

    async def _sync_keypair_roles(self, user_uuid: UUID, new_role: UserRole) -> None:
        """Bring the user's keypairs in line with their new role."""
        result = await self._sess.execute(
            sa
            .select(
                keypairs.c.user,
                keypairs.c.is_active,
                keypairs.c.is_admin,
                keypairs.c.access_key,
            )
            .select_from(keypairs)
            .where(keypairs.c.user == user_uuid)
            .order_by(sa.desc(keypairs.c.is_admin))
            .order_by(sa.desc(keypairs.c.is_active))
        )

        if new_role in [UserRole.SUPERADMIN, UserRole.ADMIN]:
            # User becomes admin - set first keypair as active admin
            kp = result.first()
            if kp is None:
                return
            kp_data = {}
            if not kp.is_admin:
                kp_data["is_admin"] = True
            if not kp.is_active:
                kp_data["is_active"] = True
            if kp_data:
                await self._sess.execute(
                    sa.update(keypairs).values(kp_data).where(keypairs.c.user == user_uuid)
                )
        else:
            # User becomes non-admin - update keypairs accordingly
            rows = result.fetchall()
            kp_updates = []
            for idx, row in enumerate(rows):
                kp_data = {
                    "b_access_key": row.access_key,
                    "is_admin": row.is_admin,
                    "is_active": row.is_active,
                }
                if idx == 0:
                    kp_data["is_admin"] = False
                    kp_updates.append(kp_data)
                    continue
                if row.is_admin and row.is_active:
                    kp_data["is_active"] = False
                    kp_updates.append(kp_data)

            if kp_updates:
                await self._sess.execute(
                    sa
                    .update(keypairs)
                    .values({
                        "is_admin": bindparam("is_admin"),
                        "is_active": bindparam("is_active"),
                    })
                    .where(keypairs.c.access_key == bindparam("b_access_key")),
                    kp_updates,
                )

    async def _create_default_keypair(
        self, user: UserData, creation: FullUserCreator
    ) -> KeyPairData:
        """Write the keypair the user authorizes with. Its flags mirror the user as it
        was written — the row's own defaults may have answered for the spec."""
        return await self.create_field(
            UserID(user.id),
            DefaultKeypairCreator(
                secrets=creation.keypair_secrets,
                is_active=user.status == UserStatus.ACTIVE,
                is_admin=user.role in (UserRole.SUPERADMIN, UserRole.ADMIN),
                resource_policy=creation.keypair_resource_policy,
                rate_limit=creation.keypair_rate_limit,
            ),
        )

    async def join_projects(
        self,
        user_id: UserID,
        domain_id: DomainID,
        project_ids: Collection[ProjectID],
    ) -> None:
        """Put the user on each project's roster — the domain's model-store projects
        joined on top, ``project_ids`` narrowed to projects that exist in the domain,
        and personal projects left out."""
        domain_name = await self._domain_name(domain_id)
        target = await self._member_project_ids(domain_name, project_ids)
        target |= await self._model_store_project_ids(domain_name)
        for project_id in sorted(target, key=str):
            await self._join(project_id, user_id)

    async def replace_user_projects(
        self,
        user_id: UserID,
        domain_name: str,
        project_ids: Collection[ProjectID],
    ) -> None:
        """Set the user's projects to ``project_ids``, refusing a request that drops a
        model-store project the user is on.

        Only the projects entering or leaving the set are touched, so an unchanged
        membership keeps its rows. Personal projects stand outside: none is joined and
        the user's own is never left. Leaving takes the project's roles back.
        """
        target = await self._member_project_ids(domain_name, project_ids)
        joined = await self._joined_project_ids(user_id)
        leaving = sorted(joined - target, key=str)
        await self._refuse_model_store_leaves(leaving)
        for project_id in leaving:
            await self._leave(project_id, user_id)
        for project_id in sorted(target - joined, key=str):
            await self._join(project_id, user_id)

    async def _create_personal_project(
        self, user_id: UserID, username: str, domain_id: DomainID
    ) -> ProjectData:
        """Create the user's personal project in its domain and put the user on the
        roster as its only member. The project is created in the domain, so the domain's
        roles reach it the way they reach every other project.

        Joins through the primitive rather than :meth:`join_member`, which refuses a
        personal project: the owner is the one member such a project ever takes."""
        domain_name = await self._domain_name(domain_id)
        project = await self.create_role_managed_entity(
            ProjectCreator.personal(
                name=await self._personal_project_name(domain_name, username, user_id),
                domain_id=domain_id,
                domain_name=domain_name,
                user_id=user_id,
            )
        )
        await self._join_as_owner(ProjectID(project.id), user_id)
        await self.restate_project_resource_policy_share(ProjectID(project.id))
        return project

    async def _domain_name(self, domain_id: DomainID) -> str:
        """The name of the domain the user was created in. The user row's own
        ``domain_name`` is filled by the database and is not loaded yet at this point."""
        name = await self._sess.scalar(sa.select(DomainRow.name).where(DomainRow.id == domain_id))
        if name is None:
            raise DomainNotFound(f"Domain '{domain_id}' does not exist.")
        return name

    async def _personal_project_name(self, domain_name: str, username: str, user_id: UserID) -> str:
        """The username as a slug, given a numeric suffix when the domain already holds
        a project of that name. Falls back to the user id, which no name can collide
        with, when the username slugifies to nothing or every suffix is taken."""
        base = self._slugify(username) or str(user_id)
        taken = set(
            (
                await self._sess.scalars(
                    sa.select(ProjectRow.name).where(
                        ProjectRow.domain_name == domain_name,
                        sa.or_(
                            ProjectRow.name == base,
                            ProjectRow.name.like(f"{self._escape_like(base)}-%", escape="\\"),
                        ),
                    )
                )
            ).all()
        )
        if base not in taken:
            return base
        for suffix in range(2, self._PROJECT_NAME_SUFFIX_LIMIT):
            candidate = f"{base}-{suffix}"
            if candidate not in taken:
                return candidate
        return str(user_id)

    def _slugify(self, value: str) -> str:
        """``value`` reduced to what the project name column accepts: every other
        character becomes a hyphen, runs of separators collapse, and the edges are
        trimmed. Empty when nothing survives."""
        slug = self._SLUG_SEPARATOR_RUN.sub("-", self._NON_SLUG_CHARS.sub("-", value))
        slug = slug.strip(self._SLUG_EDGE_CHARS)[: self._PROJECT_NAME_BASE_LIMIT]
        return slug.rstrip(self._SLUG_EDGE_CHARS)

    def _escape_like(self, value: str) -> str:
        """``value`` as a literal LIKE prefix; a slug may carry an underscore."""
        return value.replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_")

    async def _member_project_ids(
        self,
        domain_name: str,
        project_ids: Collection[ProjectID],
    ) -> set[ProjectID]:
        """``project_ids`` narrowed to the domain's real projects. A personal project is
        never among them: it takes no member beyond the user it was created with."""
        stmt = sa.select(ProjectRow.id).where(
            ProjectRow.domain_name == domain_name,
            ProjectRow.type != ProjectType.PERSONAL,
            ProjectRow.id.in_(project_ids),
        )
        return {ProjectID(row) for row in (await self._sess.scalars(stmt)).all()}

    async def _model_store_project_ids(self, domain_name: str) -> set[ProjectID]:
        """The domain's model-store projects, whose roster holds every user of it."""
        stmt = sa.select(ProjectRow.id).where(
            ProjectRow.domain_name == domain_name,
            ProjectRow.type == ProjectType.MODEL_STORE,
        )
        return {ProjectID(row) for row in (await self._sess.scalars(stmt)).all()}

    async def _refuse_model_store_leaves(self, project_ids: Collection[ProjectID]) -> None:
        """Refuse the write when any project being left is a model-store one. Answering
        ``ok`` to a request that keeps the membership would leave the caller no way to
        tell what happened."""
        for project_id in project_ids:
            await self._refuse_model_store_leave(project_id)

    async def _joined_project_ids(self, user_id: UserID) -> set[ProjectID]:
        """The projects the user is on the roster of, personal ones left out."""
        stmt = user_scope_membership_query(ProjectEntityType(), user_id).where(
            VirtualEntityRow.entity_id.not_in(
                sa.select(ProjectRow.id).where(ProjectRow.type == ProjectType.PERSONAL)
            )
        )
        return {ProjectID(row.scope_id) for row in (await self._sess.execute(stmt)).all()}
