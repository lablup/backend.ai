from __future__ import annotations

import secrets
import uuid
from collections.abc import AsyncIterator

import pytest
import sqlalchemy as sa
import sqlalchemy.orm
from sqlalchemy.ext.asyncio import AsyncConnection
from sqlalchemy.ext.asyncio.engine import AsyncEngine as SAEngine

from ai.backend.client.v2.exceptions import ConflictError, NotFoundError
from ai.backend.client.v2.registry import BackendAIClientRegistry
from ai.backend.common.data.entity.project import ProjectEntityType
from ai.backend.common.data.entity.role import RoleEntityType
from ai.backend.common.data.entity.user import UserEntityType
from ai.backend.common.data.entity.virtual_entity import VirtualEntityID
from ai.backend.common.data.permission.id import EntityMembershipID
from ai.backend.common.dto.manager.user import (
    CreateUserRequest,
    CreateUserResponse,
    DeleteUserRequest,
    DeleteUserResponse,
    GetUserResponse,
    PurgeUserRequest,
    UserStatus,
)
from ai.backend.manager.data.permission.status import RoleStatus
from ai.backend.manager.models.keypair.row import KeyPairRow, keypairs
from ai.backend.manager.models.project.row import ProjectRow, ProjectType
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.user.row import users
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.testutils.fixtures import DomainFixtureData

from .conftest import UserFactory


def _node_id(entity_type: str, entity_id: uuid.UUID) -> sa.ScalarSelect[VirtualEntityID]:
    """The virtual entity node of an entity, as a scalar subquery."""
    return (
        sa
        .select(VirtualEntityRow.id)
        .where(
            VirtualEntityRow.entity_type == entity_type,
            VirtualEntityRow.entity_id == entity_id,
        )
        .scalar_subquery()
    )


def _membership_query(
    scope_type: str, scope_id: uuid.UUID, member_type: str, member_id: uuid.UUID
) -> sa.Select[tuple[EntityMembershipID]]:
    """The edge listing the member in the scope's virtual entity."""
    return sa.select(EntityMembershipRow.id).where(
        EntityMembershipRow.virtual_entity_id == _node_id(scope_type, scope_id),
        EntityMembershipRow.member_entity_id == _node_id(member_type, member_id),
    )


class TestUserCreateCrud:
    """Tests for user create CRUD operations (component-level)."""

    async def test_s1_create_with_required_fields_only(
        self,
        user_factory: UserFactory,
        db_engine: SAEngine,
    ) -> None:
        """S-1: Superadmin creates user with required fields → HTTP 201, ACTIVE status, keypair auto-created."""
        result = await user_factory()

        assert isinstance(result, CreateUserResponse)
        assert result.user.status == UserStatus.ACTIVE
        assert result.user.id is not None

        # Verify keypair auto-created in DB
        async with db_engine.begin() as conn:
            row = await conn.execute(
                sa.select(keypairs.c.user, keypairs.c.is_active).where(
                    keypairs.c.user == str(result.user.id)
                )
            )
            kp = row.fetchone()
        assert kp is not None, "Keypair should be auto-created for new user"
        assert kp.is_active is True

    async def test_s6_create_marks_the_default_keypair_as_main(
        self,
        user_factory: UserFactory,
        db_engine: SAEngine,
    ) -> None:
        """S-6: Exactly the auto-created keypair is marked as the user's main one."""
        result = await user_factory()

        async with db_engine.begin() as conn:
            marked = (
                await conn.execute(
                    sa.select(KeyPairRow.access_key).where(
                        (KeyPairRow.user == str(result.user.id)) & KeyPairRow.is_default
                    )
                )
            ).scalars()
            owned = (
                await conn.execute(
                    sa.select(KeyPairRow.access_key).where(KeyPairRow.user == str(result.user.id))
                )
            ).scalars()
        assert marked.all() == owned.all()

    async def test_s3_create_with_group_ids(
        self,
        user_factory: UserFactory,
        group_fixture: uuid.UUID,
        db_engine: SAEngine,
    ) -> None:
        """S-3: User created with group_ids → the group's virtual entity lists the user."""
        result = await user_factory(group_ids=[str(group_fixture)])

        async with db_engine.begin() as conn:
            membership = (
                await conn.execute(
                    _membership_query(
                        ProjectEntityType(), group_fixture, UserEntityType(), result.user.id
                    )
                )
            ).fetchone()
        assert membership is not None, "User should be on the given group's roster"

    async def test_s7_create_makes_a_personal_project_with_the_user_alone(
        self,
        user_factory: UserFactory,
        domain_fixture: DomainFixtureData,
        db_engine: SAEngine,
    ) -> None:
        """S-7: Creating a user through the REST path creates its personal project,
        named after the username, with that user as its only member."""
        result = await user_factory()

        async with db_engine.begin() as conn:
            project_id = await conn.scalar(
                sa.select(ProjectRow.id).where(
                    ProjectRow.domain_name == domain_fixture.domain_name,
                    ProjectRow.type == ProjectType.PERSONAL,
                    ProjectRow.name == result.user.username,
                )
            )
            assert project_id is not None, "A personal project should be created"
            member = sa.orm.aliased(VirtualEntityRow, name="member_node")
            member_ids = (
                await conn.scalars(
                    sa
                    .select(member.entity_id)
                    .join(EntityMembershipRow, EntityMembershipRow.member_entity_id == member.id)
                    .where(
                        EntityMembershipRow.virtual_entity_id
                        == _node_id(ProjectEntityType(), project_id),
                        member.entity_type == UserEntityType(),
                    )
                )
            ).all()
            creator_id = await conn.scalar(
                sa.select(ProjectRow.creator_id).where(ProjectRow.id == project_id)
            )
        assert list(member_ids) == [result.user.id]
        assert creator_id == result.user.id

    async def test_s8_purging_the_user_leaves_its_personal_project_dangling(
        self,
        admin_registry: BackendAIClientRegistry,
        domain_fixture: DomainFixtureData,
        resource_policy_fixture: str,
        db_engine: SAEngine,
    ) -> None:
        """S-8: What the personal project holds outlives the account. The project stays
        with no creator, which is what marks it for the retention sweep."""
        unique = secrets.token_hex(4)
        created = await admin_registry.user.create(
            CreateUserRequest(
                email=f"purge-personal-{unique}@test.local",
                username=f"purge-personal-{unique}",
                password="test-password-1234",
                domain_name=domain_fixture.domain_name,
                resource_policy=resource_policy_fixture,
                status=UserStatus.ACTIVE,
            )
        )
        async with db_engine.begin() as conn:
            project_id = await conn.scalar(
                sa.select(ProjectRow.id).where(
                    ProjectRow.name == f"purge-personal-{unique}",
                    ProjectRow.type == ProjectType.PERSONAL,
                    ProjectRow.creator_id == str(created.user.id),
                )
            )
        assert project_id is not None

        await admin_registry.user.purge(PurgeUserRequest(user_id=created.user.id))

        async with db_engine.begin() as conn:
            row = (
                await conn.execute(
                    sa.select(ProjectRow.creator_id).where(ProjectRow.id == project_id)
                )
            ).first()
        assert row is not None, "The personal project should outlive its user"
        assert row.creator_id is None, "Its creator should be cleared"

    async def test_s4_create_with_status_inactive(
        self,
        user_factory: UserFactory,
        db_engine: SAEngine,
    ) -> None:
        """S-4: User created with status=INACTIVE → verify user status and keypair is_active=False."""
        result = await user_factory(status=UserStatus.INACTIVE)

        assert result.user.status == UserStatus.INACTIVE

        # Verify all keypairs are inactive
        async with db_engine.begin() as conn:
            row = await conn.execute(
                sa.select(keypairs.c.is_active).where(keypairs.c.user == str(result.user.id))
            )
            kp_actives = row.scalars().all()
        assert len(kp_actives) > 0, "Keypair should exist even for INACTIVE user"
        assert all(not active for active in kp_actives), (
            "All keypairs should be inactive when user status is INACTIVE"
        )

    async def test_s5_create_with_container_uid_gid(
        self,
        user_factory: UserFactory,
    ) -> None:
        """S-5: User created with container_uid/gid → verify container fields in response."""
        result = await user_factory(
            container_uid=1001,
            container_main_gid=2001,
            container_gids=[2001, 2002],
        )

        assert result.user.container_uid == 1001
        assert result.user.container_main_gid == 2001
        assert result.user.container_gids == [2001, 2002]

    async def test_f_biz_1_duplicate_email_raises_conflict(
        self,
        user_factory: UserFactory,
        domain_fixture: DomainFixtureData,
        resource_policy_fixture: str,
        admin_registry: BackendAIClientRegistry,
    ) -> None:
        """F-BIZ-1: Duplicate email → ConflictError."""
        existing = await user_factory()

        with pytest.raises(ConflictError):
            await admin_registry.user.create(
                CreateUserRequest(
                    email=existing.user.email,
                    username="another-username-xyz",
                    password="test-password-1234",
                    domain_name=domain_fixture.domain_name,
                    resource_policy=resource_policy_fixture,
                )
            )

    async def test_f_biz_2_nonexistent_domain_raises_error(
        self,
        resource_policy_fixture: str,
        admin_registry: BackendAIClientRegistry,
    ) -> None:
        """F-BIZ-2: Non-existent domain → NotFoundError (404)."""
        with pytest.raises(NotFoundError):
            await admin_registry.user.create(
                CreateUserRequest(
                    email="no-domain@test.local",
                    username="no-domain-user",
                    password="test-password-1234",
                    domain_name="nonexistent-domain-xyz",
                    resource_policy=resource_policy_fixture,
                )
            )

    async def test_f_biz_3_nonexistent_resource_policy_raises_error(
        self,
        domain_fixture: DomainFixtureData,
        admin_registry: BackendAIClientRegistry,
    ) -> None:
        """F-BIZ-3: Non-existent resource_policy → ConflictError (409, FK violation)."""
        with pytest.raises(ConflictError):
            await admin_registry.user.create(
                CreateUserRequest(
                    email="no-policy@test.local",
                    username="no-policy-user",
                    password="test-password-1234",
                    domain_name=domain_fixture.domain_name,
                    resource_policy="nonexistent-policy-xyz",
                )
            )


class TestUserGetCrud:
    """Tests for user get CRUD operations (component-level)."""

    async def test_s1_admin_gets_user_by_uuid(
        self,
        admin_registry: BackendAIClientRegistry,
        target_user: CreateUserResponse,
    ) -> None:
        """S-1: Admin gets user by UUID → all fields returned correctly."""
        result = await admin_registry.user.get(target_user.user.id)

        assert isinstance(result, GetUserResponse)
        assert result.user.id == target_user.user.id
        assert result.user.email == target_user.user.email
        assert result.user.username == target_user.user.username
        assert result.user.status == target_user.user.status
        assert result.user.resource_policy == target_user.user.resource_policy

    async def test_s2_get_inactive_user(
        self,
        admin_registry: BackendAIClientRegistry,
        user_factory: UserFactory,
    ) -> None:
        """S-2: Get INACTIVE user → returns user with status INACTIVE."""
        created = await user_factory(status=UserStatus.INACTIVE)

        result = await admin_registry.user.get(created.user.id)

        assert result.user.status == UserStatus.INACTIVE

    async def test_s3_get_soft_deleted_user(
        self,
        admin_registry: BackendAIClientRegistry,
        user_factory: UserFactory,
    ) -> None:
        """S-3: Get DELETED (soft-deleted) user → returns user with status DELETED."""
        created = await user_factory()
        await admin_registry.user.delete(DeleteUserRequest(user_id=created.user.id))

        result = await admin_registry.user.get(created.user.id)

        assert result.user.status == UserStatus.DELETED

    async def test_s5_get_user_with_container_settings(
        self,
        admin_registry: BackendAIClientRegistry,
        user_factory: UserFactory,
    ) -> None:
        """S-5: Get user with container UID/GID settings → container fields present."""
        created = await user_factory(
            container_uid=1234,
            container_main_gid=5678,
            container_gids=[5678, 5679],
        )

        result = await admin_registry.user.get(created.user.id)

        assert result.user.container_uid == 1234
        assert result.user.container_main_gid == 5678
        assert result.user.container_gids == [5678, 5679]

    async def test_f_biz_1_get_nonexistent_uuid_raises_not_found(
        self,
        admin_registry: BackendAIClientRegistry,
    ) -> None:
        """F-BIZ-1: Get non-existent UUID → NotFoundError."""
        with pytest.raises(NotFoundError):
            await admin_registry.user.get(uuid.uuid4())


class TestUserDeleteCrud:
    """Tests for user delete CRUD operations (component-level)."""

    async def test_s1_soft_delete_active_user(
        self,
        admin_registry: BackendAIClientRegistry,
        user_factory: UserFactory,
        db_engine: SAEngine,
    ) -> None:
        """S-1: Admin soft deletes ACTIVE user → success=True, DB status=DELETED, keypairs untouched."""
        created = await user_factory()

        result = await admin_registry.user.delete(DeleteUserRequest(user_id=created.user.id))

        assert isinstance(result, DeleteUserResponse)
        assert result.success is True

        # Verify DB status is DELETED
        async with db_engine.begin() as conn:
            user_row = await conn.execute(
                sa.select(users.c.status).where(users.c.uuid == str(created.user.id))
            )
            user_status = user_row.scalar()
            assert user_status == UserStatus.DELETED

            # Keypairs stay active: the auth status gate keeps a deleted user out,
            # so restore does not have to re-activate them.
            kp_row = await conn.execute(
                sa.select(keypairs.c.is_active).where(keypairs.c.user == str(created.user.id))
            )
            kp_actives = kp_row.scalars().all()
            assert len(kp_actives) > 0, "Should have at least one keypair"
            assert all(kp_actives), "Keypairs should stay active after soft delete"

    async def test_s2_soft_delete_inactive_user(
        self,
        admin_registry: BackendAIClientRegistry,
        user_factory: UserFactory,
        db_engine: SAEngine,
    ) -> None:
        """S-2: Admin soft deletes INACTIVE user → success=True, DB status=DELETED."""
        created = await user_factory(status=UserStatus.INACTIVE)

        result = await admin_registry.user.delete(DeleteUserRequest(user_id=created.user.id))

        assert result.success is True

        async with db_engine.begin() as conn:
            user_row = await conn.execute(
                sa.select(users.c.status).where(users.c.uuid == str(created.user.id))
            )
            user_status = user_row.scalar()
            assert user_status == UserStatus.DELETED

    async def test_s3_soft_delete_then_get(
        self,
        admin_registry: BackendAIClientRegistry,
        user_factory: UserFactory,
    ) -> None:
        """S-3: Soft delete then re-get → user visible with status DELETED."""
        created = await user_factory()
        await admin_registry.user.delete(DeleteUserRequest(user_id=created.user.id))

        result = await admin_registry.user.get(created.user.id)

        assert result.user.status == UserStatus.DELETED

    async def test_f_biz_1_delete_nonexistent_uuid_raises_not_found(
        self,
        admin_registry: BackendAIClientRegistry,
    ) -> None:
        """F-BIZ-1: Delete non-existent UUID → NotFoundError."""
        with pytest.raises(NotFoundError):
            await admin_registry.user.delete(DeleteUserRequest(user_id=uuid.uuid4()))

    async def test_f_biz_2_delete_already_deleted_user(
        self,
        admin_registry: BackendAIClientRegistry,
        user_factory: UserFactory,
    ) -> None:
        """F-BIZ-2: Delete already DELETED user → idempotent success."""
        created = await user_factory()
        await admin_registry.user.delete(DeleteUserRequest(user_id=created.user.id))

        # Second delete on already-deleted user is idempotent (UPDATE without status filter)
        result = await admin_registry.user.delete(DeleteUserRequest(user_id=created.user.id))
        assert result.success is True


class TestUserCreateAutoAssignRoles:
    """A new user receives the auto_assign roles of its initial scopes."""

    async def _create_auto_assign_role_for_project(
        self, conn: AsyncConnection, project_id: uuid.UUID, name: str
    ) -> uuid.UUID:
        """Insert an active auto_assign role bound to the given project scope."""
        role_id = uuid.uuid4()
        await conn.execute(
            sa.insert(RoleRow.__table__).values(
                id=role_id,
                name=name,
                status=RoleStatus.ACTIVE,
                auto_assign=True,
                scope_type=ProjectEntityType(),
                scope_id=project_id,
            )
        )
        role_node_id = uuid.uuid4()
        await conn.execute(
            sa.insert(VirtualEntityRow.__table__).values(
                id=role_node_id,
                entity_type=RoleEntityType(),
                entity_id=role_id,
            )
        )
        await conn.execute(
            sa.insert(EntityMembershipRow.__table__).values(
                virtual_entity_id=_node_id(ProjectEntityType(), project_id),
                member_entity_id=role_node_id,
                capped=False,
            )
        )
        return role_id

    async def _delete_role(self, conn: AsyncConnection, role_id: uuid.UUID) -> None:
        """Remove a role together with its user mappings and scope binding."""
        await conn.execute(
            UserRoleRow.__table__.delete().where(UserRoleRow.__table__.c.role_id == role_id)
        )
        await conn.execute(
            VirtualEntityRow.__table__.delete().where(
                VirtualEntityRow.__table__.c.entity_type == RoleEntityType(),
                VirtualEntityRow.__table__.c.entity_id == role_id,
            )
        )
        await conn.execute(RoleRow.__table__.delete().where(RoleRow.__table__.c.id == role_id))

    @pytest.fixture()
    async def project_auto_assign_role(
        self,
        db_engine: SAEngine,
        group_fixture: uuid.UUID,
    ) -> AsyncIterator[uuid.UUID]:
        """An active auto_assign role bound to the test project (group) scope."""
        async with db_engine.begin() as conn:
            role_id = await self._create_auto_assign_role_for_project(
                conn, group_fixture, f"auto-project-{secrets.token_hex(4)}"
            )
        yield role_id
        async with db_engine.begin() as conn:
            await self._delete_role(conn, role_id)

    @pytest.fixture()
    async def model_store_project(
        self,
        db_engine: SAEngine,
        domain_fixture: DomainFixtureData,
        resource_policy_fixture: str,
    ) -> AsyncIterator[uuid.UUID]:
        """A model-store project in the test domain (new users auto-join it)."""
        project_id = uuid.uuid4()
        async with db_engine.begin() as conn:
            await conn.execute(
                sa.insert(ProjectRow.__table__).values(
                    id=project_id,
                    name=f"model-store-{secrets.token_hex(4)}",
                    description="Model Store",
                    is_active=True,
                    domain_name=domain_fixture.domain_name,
                    resource_policy=resource_policy_fixture,
                    type=ProjectType.MODEL_STORE,
                )
            )
            virtual_entity_id = uuid.uuid4()
            await conn.execute(
                sa.insert(VirtualEntityRow.__table__).values(
                    id=virtual_entity_id,
                    entity_type=ProjectEntityType(),
                    entity_id=project_id,
                )
            )
            await conn.execute(
                sa.insert(EntityMembershipRow.__table__).values(
                    virtual_entity_id=virtual_entity_id,
                    member_entity_id=virtual_entity_id,
                    capped=False,
                )
            )
            await conn.execute(
                sa.insert(ScopeBindingRow.__table__).values(
                    virtual_entity_id=virtual_entity_id,
                    scope_entity_id=virtual_entity_id,
                    permission_cap=None,
                )
            )
        yield project_id
        async with db_engine.begin() as conn:
            await conn.execute(
                VirtualEntityRow.__table__.delete().where(
                    VirtualEntityRow.__table__.c.entity_type == ProjectEntityType(),
                    VirtualEntityRow.__table__.c.entity_id == project_id,
                )
            )
            await conn.execute(
                ProjectRow.__table__.delete().where(ProjectRow.__table__.c.id == project_id)
            )

    @pytest.fixture()
    async def model_store_auto_assign_role(
        self,
        db_engine: SAEngine,
        model_store_project: uuid.UUID,
    ) -> AsyncIterator[uuid.UUID]:
        """An active auto_assign role bound to the model-store project scope."""
        async with db_engine.begin() as conn:
            role_id = await self._create_auto_assign_role_for_project(
                conn, model_store_project, f"auto-modelstore-{secrets.token_hex(4)}"
            )
        yield role_id
        async with db_engine.begin() as conn:
            await self._delete_role(conn, role_id)

    async def test_create_grants_project_scope_auto_assign_role(
        self,
        user_factory: UserFactory,
        group_fixture: uuid.UUID,
        project_auto_assign_role: uuid.UUID,
        db_engine: SAEngine,
    ) -> None:
        """User created into a project is a scope member and gets its auto_assign role."""
        result = await user_factory(group_ids=[str(group_fixture)])

        async with db_engine.begin() as conn:
            membership = (
                await conn.execute(
                    _membership_query(
                        ProjectEntityType(), group_fixture, UserEntityType(), result.user.id
                    )
                )
            ).fetchone()
            role_mapping = (
                await conn.execute(
                    sa.select(UserRoleRow).where(
                        UserRoleRow.user_id == result.user.id,
                        UserRoleRow.role_id == project_auto_assign_role,
                    )
                )
            ).fetchone()

        assert membership is not None, "User should be a member of the project scope"
        assert role_mapping is not None, "User should be mapped to the project's auto_assign role"

    async def test_create_grants_model_store_auto_assign_role(
        self,
        user_factory: UserFactory,
        model_store_project: uuid.UUID,
        model_store_auto_assign_role: uuid.UUID,
        db_engine: SAEngine,
    ) -> None:
        """A new user auto-joins the domain's model-store project and gets its auto_assign role."""
        result = await user_factory()

        async with db_engine.begin() as conn:
            membership = (
                await conn.execute(
                    _membership_query(
                        ProjectEntityType(), model_store_project, UserEntityType(), result.user.id
                    )
                )
            ).fetchone()
            role_mapping = (
                await conn.execute(
                    sa.select(UserRoleRow).where(
                        UserRoleRow.user_id == result.user.id,
                        UserRoleRow.role_id == model_store_auto_assign_role,
                    )
                )
            ).fetchone()

        assert membership is not None, "User should be a member of the model-store project scope"
        assert role_mapping is not None, (
            "User should be mapped to the model-store's auto_assign role"
        )
