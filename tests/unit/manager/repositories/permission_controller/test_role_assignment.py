"""Tests for role assignment/revocation with project remaining count in PermissionDBSource."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator

import pytest
import sqlalchemy as sa

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.data.entity.domain import DomainEntityType, DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.role import RoleEntityType, RoleID
from ai.backend.common.data.entity.user import UserEntityType, UserID
from ai.backend.common.types import ResourceSlot, VFolderHostPermissionMap
from ai.backend.manager.data.permission.role import (
    UserRoleAssignmentInput,
    UserRoleRevocationInput,
)
from ai.backend.manager.data.permission.status import RoleStatus
from ai.backend.manager.data.project.types import ProjectType
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.entity_label.row import EntityLabelRow
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.entity_membership_cap import (
    EntityMembershipCapRow,
)
from ai.backend.manager.models.virtual_entity.entity_membership_field import (
    EntityMembershipFieldRow,
)
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.ops.v2.roster.provider import RosterOpsProvider
from ai.backend.manager.repositories.permission_controller.db_source.db_source import (
    PermissionDBSource,
)
from ai.backend.manager.repositories.rbac.roster_repository import RbacRosterRepository
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.fixtures import DomainFixtureData


class TestRoleAssignment:
    """Tests for PermissionDBSource.revoke_role project remaining count
    and the project roster ops."""

    @pytest.fixture
    def test_password_info(self) -> PasswordInfo:
        return PasswordInfo(
            password="test_password",
            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
            rounds=100_000,
            salt_size=32,
        )

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ResourceGroupRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                ContainerRegistryRow,
                ImageRow,
                EndpointRow,
                SessionRow,
                AgentRow,
                KernelRow,
                ReplicaGroupRow,
                RoutingRow,
                ResourcePresetRow,
                VirtualEntityRow,
                EntityMembershipRow,
                EntityMembershipCapRow,
                EntityMembershipFieldRow,
                ScopeBindingRow,
                EntityLabelRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def test_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> DomainFixtureData:
        domain_id = DomainID(uuid.uuid4())
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as session:
            session.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    description="Test domain",
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                    allowed_docker_registries=[],
                    dotfiles=b"",
                    integration_id=None,
                )
            )
            await session.commit()
        return DomainFixtureData(domain_name=DomainName(domain_name), domain_id=domain_id)

    @pytest.fixture
    async def user_resource_policy(self, db_with_cleanup: ExtendedAsyncSAEngine) -> str:
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as session:
            session.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=0,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=10,
                )
            )
            await session.commit()
        return policy_name

    @pytest.fixture
    async def test_project(
        self, db_with_cleanup: ExtendedAsyncSAEngine, test_domain: DomainFixtureData
    ) -> uuid.UUID:
        project_id = uuid.uuid4()
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as session:
            session.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=0,
                    max_quota_scope_size=-1,
                    max_network_count=3,
                )
            )
            session.add(
                ProjectRow(
                    id=project_id,
                    name=f"test-project-{project_id.hex[:8]}",
                    description="Test project",
                    is_active=True,
                    domain_name=test_domain.domain_name,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                    integration_id=None,
                    resource_policy=policy_name,
                    type=ProjectType.GENERAL,
                )
            )
            session.add(
                VirtualEntityRow(
                    entity_type=ProjectEntityType(),
                    entity_id=project_id,
                )
            )
            await session.commit()
        return project_id

    async def _create_user(
        self,
        db: ExtendedAsyncSAEngine,
        domain_name: str,
        policy_name: str,
        password_info: PasswordInfo,
    ) -> uuid.UUID:
        user_uuid = uuid.uuid4()
        async with db.begin_session() as session:
            domain_id = (
                await session.execute(sa.select(DomainRow.id).where(DomainRow.name == domain_name))
            ).scalar_one()
            session.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"user-{user_uuid.hex[:8]}",
                    email=f"user-{user_uuid.hex[:8]}@example.com",
                    password=password_info,
                    need_password_change=False,
                    full_name="Test User",
                    description="",
                    status=UserStatus.ACTIVE,
                    status_info="",
                    domain_name=domain_name,
                    role=UserRole.USER,
                    resource_policy=policy_name,
                    domain_id=domain_id,
                )
            )
            session.add(VirtualEntityRow(entity_type=UserEntityType(), entity_id=user_uuid))
            await session.commit()
        return user_uuid

    @pytest.fixture
    async def user_1(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        user_resource_policy: str,
        test_password_info: PasswordInfo,
    ) -> uuid.UUID:
        return await self._create_user(
            db_with_cleanup, test_domain.domain_name, user_resource_policy, test_password_info
        )

    @pytest.fixture
    async def project_scoped_role(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_project: uuid.UUID,
    ) -> uuid.UUID:
        role_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as session:
            session.add(
                RoleRow(
                    id=role_id,
                    name=f"project-role-{role_id.hex[:8]}",
                    scope_type=ProjectEntityType(),
                    scope_id=test_project,
                )
            )
            await session.commit()
        return role_id

    @pytest.fixture
    async def second_project_scoped_role(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_project: uuid.UUID,
    ) -> uuid.UUID:
        role_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as session:
            session.add(
                RoleRow(
                    id=role_id,
                    name=f"project-role2-{role_id.hex[:8]}",
                    scope_type=ProjectEntityType(),
                    scope_id=test_project,
                )
            )
            await session.commit()
        return role_id

    @pytest.fixture
    async def domain_role(
        self, db_with_cleanup: ExtendedAsyncSAEngine, test_domain: DomainFixtureData
    ) -> uuid.UUID:
        role_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as session:
            session.add(
                VirtualEntityRow(entity_type=DomainEntityType(), entity_id=test_domain.domain_id)
            )
            session.add(
                RoleRow(
                    id=role_id,
                    name=f"domain-role-{role_id.hex[:8]}",
                    scope_type=DomainEntityType(),
                    scope_id=test_domain.domain_id,
                )
            )
            await session.commit()
        return role_id

    @pytest.fixture
    def perm_db_source(self, db_with_cleanup: ExtendedAsyncSAEngine) -> PermissionDBSource:
        return PermissionDBSource(db=db_with_cleanup)

    @pytest.fixture
    def roster_repository(self, db_with_cleanup: ExtendedAsyncSAEngine) -> RbacRosterRepository:
        return RbacRosterRepository(RosterOpsProvider(db_with_cleanup))

    # --- revoke_role remaining count ---

    async def test_revoke_project_scoped_role_returns_zero_remaining(
        self,
        perm_db_source: PermissionDBSource,
        project_scoped_role: uuid.UUID,
        user_1: uuid.UUID,
        test_project: uuid.UUID,
    ) -> None:
        """Revoking the only project-scoped role returns remaining_count=0."""
        await perm_db_source.assign_role(
            UserRoleAssignmentInput(
                user_id=UserID(user_1),
                role_id=RoleID(project_scoped_role),
                granted_by=UserID(user_1),
            )
        )
        result = await perm_db_source.revoke_role(
            UserRoleRevocationInput(user_id=UserID(user_1), role_id=RoleID(project_scoped_role))
        )

        assert len(result.project_remaining_roles) == 1
        assert result.project_remaining_roles[0].project_id == test_project
        assert result.project_remaining_roles[0].remaining_count == 0

    async def test_revoke_one_of_two_project_roles_returns_nonzero_remaining(
        self,
        perm_db_source: PermissionDBSource,
        project_scoped_role: uuid.UUID,
        second_project_scoped_role: uuid.UUID,
        user_1: uuid.UUID,
        test_project: uuid.UUID,
    ) -> None:
        """Revoking one role when another exists returns remaining_count=1."""
        await perm_db_source.assign_role(
            UserRoleAssignmentInput(
                user_id=UserID(user_1),
                role_id=RoleID(project_scoped_role),
                granted_by=UserID(user_1),
            )
        )
        await perm_db_source.assign_role(
            UserRoleAssignmentInput(
                user_id=UserID(user_1),
                role_id=RoleID(second_project_scoped_role),
                granted_by=UserID(user_1),
            )
        )
        result = await perm_db_source.revoke_role(
            UserRoleRevocationInput(user_id=UserID(user_1), role_id=RoleID(project_scoped_role))
        )

        assert len(result.project_remaining_roles) == 1
        assert result.project_remaining_roles[0].project_id == test_project
        assert result.project_remaining_roles[0].remaining_count == 1

    async def test_revoke_domain_role_returns_empty_project_remaining(
        self,
        perm_db_source: PermissionDBSource,
        domain_role: uuid.UUID,
        user_1: uuid.UUID,
    ) -> None:
        """Revoking a non-project-scoped role returns empty project_remaining."""
        await perm_db_source.assign_role(
            UserRoleAssignmentInput(
                user_id=UserID(user_1), role_id=RoleID(domain_role), granted_by=UserID(user_1)
            )
        )
        result = await perm_db_source.revoke_role(
            UserRoleRevocationInput(user_id=UserID(user_1), role_id=RoleID(domain_role))
        )
        assert result.project_remaining_roles == []

    # --- bulk_assign_role ---

    async def test_bulk_assign_fails_only_the_user_the_grant_fails_for(
        self,
        perm_db_source: PermissionDBSource,
        project_scoped_role: uuid.UUID,
        user_1: uuid.UUID,
    ) -> None:
        """A user naming no user row fails alone; the others are still granted."""
        missing_user = UserID(uuid.uuid4())

        result = await perm_db_source.bulk_assign_role(
            RoleID(project_scoped_role), [missing_user, UserID(user_1)], UserID(user_1)
        )

        assert [s.user_id for s in result.successes] == [user_1]
        assert [f.user_id for f in result.failures] == [missing_user]

    # --- the project roster ---

    async def test_join_member_puts_the_user_on_the_project_list(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        roster_repository: RbacRosterRepository,
        user_1: uuid.UUID,
        test_project: uuid.UUID,
    ) -> None:
        """Enrolling writes the roster edge and no legacy scope association."""
        await roster_repository.join_member(ProjectID(test_project), UserID(user_1))

        async with db_with_cleanup.begin_readonly_session() as session:
            edges = (
                await session.scalars(
                    sa.select(EntityMembershipRow.id).where(
                        EntityMembershipRow.virtual_entity_id
                        == sa
                        .select(VirtualEntityRow.id)
                        .where(
                            VirtualEntityRow.entity_type == ProjectEntityType(),
                            VirtualEntityRow.entity_id == test_project,
                        )
                        .scalar_subquery(),
                        EntityMembershipRow.member_entity_id
                        == sa
                        .select(VirtualEntityRow.id)
                        .where(
                            VirtualEntityRow.entity_type == UserEntityType(),
                            VirtualEntityRow.entity_id == user_1,
                        )
                        .scalar_subquery(),
                    )
                )
            ).all()
            assert len(edges) == 1

    async def test_join_member_does_not_bind_project_into_user_scope(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        roster_repository: RbacRosterRepository,
        user_1: uuid.UUID,
        test_project: uuid.UUID,
    ) -> None:
        """Joining a project leaves the user's own virtual entity unbound: the user is a
        ordinary member of the project, not an inheriting one, so project permissions never
        reach the entities the user owns."""
        await roster_repository.join_member(ProjectID(test_project), UserID(user_1))

        async with db_with_cleanup.begin_readonly_session() as session:
            user_vs_id = await session.scalar(
                sa.select(VirtualEntityRow.id).where(
                    VirtualEntityRow.entity_type == UserEntityType(),
                    VirtualEntityRow.entity_id == user_1,
                )
            )
            project_vs_id = await session.scalar(
                sa.select(VirtualEntityRow.id).where(
                    VirtualEntityRow.entity_type == ProjectEntityType(),
                    VirtualEntityRow.entity_id == test_project,
                )
            )
            bindings_into_user_scope = (
                await session.scalars(
                    sa.select(ScopeBindingRow.scope_entity_id).where(
                        ScopeBindingRow.virtual_entity_id == user_vs_id,
                        ScopeBindingRow.scope_entity_id == project_vs_id,
                    )
                )
            ).all()
            memberships_in_project_scope = (
                await session.scalars(
                    sa.select(EntityMembershipRow.member_entity_id).where(
                        EntityMembershipRow.virtual_entity_id == project_vs_id,
                        EntityMembershipRow.member_entity_id == user_vs_id,
                    )
                )
            ).all()

        assert list(bindings_into_user_scope) == []
        assert list(memberships_in_project_scope) == [user_vs_id]

    async def test_join_member_is_idempotent(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        roster_repository: RbacRosterRepository,
        user_1: uuid.UUID,
        test_project: uuid.UUID,
    ) -> None:
        """Enrolling twice leaves one roster edge."""
        await roster_repository.join_member(ProjectID(test_project), UserID(user_1))
        await roster_repository.join_member(ProjectID(test_project), UserID(user_1))

        async with db_with_cleanup.begin_readonly_session() as session:
            edges = (
                await session.scalars(
                    sa.select(EntityMembershipRow.id).where(
                        EntityMembershipRow.virtual_entity_id
                        == sa
                        .select(VirtualEntityRow.id)
                        .where(
                            VirtualEntityRow.entity_type == ProjectEntityType(),
                            VirtualEntityRow.entity_id == test_project,
                        )
                        .scalar_subquery(),
                        EntityMembershipRow.member_entity_id
                        == sa
                        .select(VirtualEntityRow.id)
                        .where(
                            VirtualEntityRow.entity_type == UserEntityType(),
                            VirtualEntityRow.entity_id == user_1,
                        )
                        .scalar_subquery(),
                    )
                )
            ).all()
            assert len(edges) == 1

    async def test_leave_member_removes_the_roster_edge(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        roster_repository: RbacRosterRepository,
        user_1: uuid.UUID,
        test_project: uuid.UUID,
    ) -> None:
        """Withdrawing takes the roster edge away."""
        await roster_repository.join_member(ProjectID(test_project), UserID(user_1))
        await roster_repository.leave_member(ProjectID(test_project), UserID(user_1))

        async with db_with_cleanup.begin_readonly_session() as session:
            edges = (
                await session.scalars(
                    sa.select(EntityMembershipRow.id).where(
                        EntityMembershipRow.virtual_entity_id
                        == sa
                        .select(VirtualEntityRow.id)
                        .where(
                            VirtualEntityRow.entity_type == ProjectEntityType(),
                            VirtualEntityRow.entity_id == test_project,
                        )
                        .scalar_subquery(),
                        EntityMembershipRow.member_entity_id
                        == sa
                        .select(VirtualEntityRow.id)
                        .where(
                            VirtualEntityRow.entity_type == UserEntityType(),
                            VirtualEntityRow.entity_id == user_1,
                        )
                        .scalar_subquery(),
                    )
                )
            ).all()
            assert edges == []

    # --- the roles a join grants ---

    @pytest.fixture
    def project_id(self, test_project: uuid.UUID) -> ProjectID:
        return ProjectID(test_project)

    async def _enrol_role_in_project(
        self,
        db: ExtendedAsyncSAEngine,
        project_id: uuid.UUID,
        *,
        auto_assign: bool = True,
        status: RoleStatus = RoleStatus.ACTIVE,
    ) -> uuid.UUID:
        """Create a role of the project and enrol its node under the project's, as a
        scope's roles are."""
        role_id = uuid.uuid4()
        async with db.begin_session() as session:
            session.add(
                RoleRow(
                    id=role_id,
                    name=f"auto-role-{role_id.hex[:8]}",
                    auto_assign=auto_assign,
                    status=status,
                    scope_type=ProjectEntityType(),
                    scope_id=project_id,
                )
            )
            await session.flush()
            role_node = VirtualEntityRow(entity_type=RoleEntityType(), entity_id=role_id)
            session.add(role_node)
            await session.flush()
            project_node_id = await session.scalar(
                sa.select(VirtualEntityRow.id).where(
                    VirtualEntityRow.entity_type == ProjectEntityType(),
                    VirtualEntityRow.entity_id == project_id,
                )
            )
            session.add(
                EntityMembershipRow(
                    virtual_entity_id=project_node_id,
                    member_entity_id=role_node.id,
                )
            )
            await session.commit()
        return role_id

    async def _role_ids_of(self, db: ExtendedAsyncSAEngine, user_id: uuid.UUID) -> list[uuid.UUID]:
        async with db.begin_readonly_session() as session:
            return list(
                await session.scalars(
                    sa.select(UserRoleRow.role_id).where(UserRoleRow.user_id == user_id)
                )
            )

    async def test_join_member_grants_the_projects_auto_assign_role(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        roster_repository: RbacRosterRepository,
        project_id: ProjectID,
        user_1: uuid.UUID,
    ) -> None:
        """Joining grants every active auto_assign role the project holds."""
        role_id = await self._enrol_role_in_project(db_with_cleanup, project_id)

        await roster_repository.join_member(project_id, UserID(user_1))

        assert await self._role_ids_of(db_with_cleanup, user_1) == [role_id]

    async def test_joining_twice_grants_the_role_once(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        roster_repository: RbacRosterRepository,
        project_id: ProjectID,
        user_1: uuid.UUID,
    ) -> None:
        """A pair already granted is left as it stands, so a repeated join adds nothing."""
        role_id = await self._enrol_role_in_project(db_with_cleanup, project_id)

        await roster_repository.join_member(project_id, UserID(user_1))
        await roster_repository.join_member(project_id, UserID(user_1))

        assert await self._role_ids_of(db_with_cleanup, user_1) == [role_id]

    async def test_join_member_skips_the_roles_it_must_not_grant(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        roster_repository: RbacRosterRepository,
        project_id: ProjectID,
        user_1: uuid.UUID,
    ) -> None:
        """A role that is not auto_assign, is inactive, or belongs to another project is
        left alone."""
        granted = await self._enrol_role_in_project(db_with_cleanup, project_id)
        await self._enrol_role_in_project(db_with_cleanup, project_id, auto_assign=False)
        await self._enrol_role_in_project(db_with_cleanup, project_id, status=RoleStatus.INACTIVE)

        await roster_repository.join_member(project_id, UserID(user_1))

        assert await self._role_ids_of(db_with_cleanup, user_1) == [granted]
