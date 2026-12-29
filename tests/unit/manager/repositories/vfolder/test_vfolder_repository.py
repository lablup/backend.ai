"""
Tests for VfolderRepository functionality.
Tests the repository layer with real database operations.
"""

from __future__ import annotations

import dataclasses
import uuid
from collections.abc import AsyncGenerator
from pathlib import PurePosixPath
from typing import Literal

import pytest
import sqlalchemy as sa

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.config import DefaultModelDefinition
from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.endpoint.types import EndpointLifecycle
from ai.backend.common.data.entity.container_registry import ContainerRegistryID
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.kernel_group import KernelGroupRole
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.session_group import SessionGroupID
from ai.backend.common.data.entity.user import UserEntityType, UserID
from ai.backend.common.data.entity.vfolder import VFolderEntityType, VFolderUUID
from ai.backend.common.data.user.types import UserData
from ai.backend.common.schema.deployment import IntOrPercent, ReplicaGroupRolloutSpec
from ai.backend.common.types import (
    BinarySize,
    ClusterMode,
    DefaultForUnspecified,
    MountInfoEntry,
    MountPermission,
    ResourceSlot,
    VFolderHostPermission,
    VFolderHostPermissionMap,
    VFolderID,
    VFolderMount,
    VFolderMountPolicy,
    VFolderUsageMode,
)
from ai.backend.manager.data.deployment.types import ReplicaGroupLifecycle
from ai.backend.manager.data.image.types import ImageType
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.permission.types import RoleSource
from ai.backend.manager.data.project.types import ProjectType
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.data.vfolder.types import (
    VFolderOperationStatus,
    VFolderOwnershipType,
)
from ai.backend.manager.defs import DEFAULT_ROLE
from ai.backend.manager.errors.resource import ProjectNotFound
from ai.backend.manager.errors.storage import (
    VFolderAlreadyExists,
    VFolderDeletionNotAllowed,
    VFolderFilterStatusFailed,
    VFolderHasLinkedModelCard,
    VFolderInvalidParameter,
    VFolderNotFound,
)
from ai.backend.manager.errors.user import KeyPairNotFound, UserNotFound
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.deployment_auto_scaling_policy.row import (
    DeploymentAutoScalingPolicyRow,
)
from ai.backend.manager.models.deployment_policy.row import DeploymentPolicyRow
from ai.backend.manager.models.deployment_revision.row import DeploymentRevisionRow
from ai.backend.manager.models.deployment_revision_preset.row import DeploymentRevisionPresetRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.entity_label.row import EntityLabelRow
from ai.backend.manager.models.entity_share.row import EntityShareRow
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.kernel_group.row import KernelGroupRow
from ai.backend.manager.models.kernel_group_vfolder_mount.row import KernelGroupVFolderMountRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.model_card.row import ModelCardRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.entity_field import EntityFieldRow
from ai.backend.manager.models.rbac_models.permission.permission import PermissionRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.models.resource_slot.row import (
    DeploymentRevisionResourceSlotRow,
    ModelCardResourceRequirementRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.user.row import (
    UserRole,
    UserRow,
    UserStatus,
)
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.creators import (
    PersonalVFolderCreator,
    ProjectVFolderCreator,
)
from ai.backend.manager.models.vfolder.row import (
    VFolderRow,
    VFolderUserMountPolicyRow,
)
from ai.backend.manager.models.vfolder.updaters import VFolderSoftDeleteUpdater
from ai.backend.manager.models.vfolder_auto_mount.row import VFolderAutoMountRow
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.entity_membership_cap import (
    EntityMembershipCapRow,
)
from ai.backend.manager.models.virtual_entity.entity_membership_field import (
    EntityMembershipFieldRow,
)
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.ops.v2.share.provider import ShareOpsProvider
from ai.backend.manager.repositories.vfolder.repository import VfolderRepository
from ai.backend.manager.secret.types import SecretValue
from ai.backend.manager.views.user import UserResourceInfo
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.fixtures import DomainFixtureData
from ai.backend.testutils.virtual_entity import VirtualEntitySeeder

type _RevisionState = Literal["current", "deploying", "past"]


@dataclasses.dataclass(frozen=True)
class _CreatedEndpoint:
    endpoint_id: uuid.UUID
    name: str
    revision_id: uuid.UUID


class TestVfolderRepository:
    """Test cases for VfolderRepository"""

    def _make_project_vfolder_creator(
        self,
        *,
        domain_name: str,
        group_id: uuid.UUID,
        user_id: uuid.UUID,
        permission: VFolderMountPolicy = VFolderMountPolicy.READ_ONLY,
        usage_mode: VFolderUsageMode = VFolderUsageMode.MODEL,
        name: str | None = None,
    ) -> ProjectVFolderCreator:
        """Build the insert spec of a project-owned vfolder for testing."""
        return ProjectVFolderCreator(
            name=name or f"test-model-{uuid.uuid4().hex[:8]}",
            quota_scope_id=f"project:{group_id}",
            usage_mode=usage_mode,
            default_mount_permission=permission,
            host="local",
            creator_id=user_id,
            project=ProjectID(group_id),
            cloneable=False,
            status=VFolderOperationStatus.READY,
        )

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables created. TRUNCATE CASCADE handles cleanup."""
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
                VFolderRow,
                EndpointRow,
                DeploymentPolicyRow,
                DeploymentAutoScalingPolicyRow,
                RuntimeVariantRow,
                DeploymentRevisionPresetRow,
                DeploymentRevisionRow,
                SessionRow,
                AgentRow,
                KernelGroupRow,
                KernelRow,
                KernelGroupVFolderMountRow,
                ReplicaGroupRow,
                RoutingRow,
                ResourcePresetRow,
                VFolderUserMountPolicyRow,
                VirtualEntityRow,
                EntityMembershipRow,
                EntityMembershipCapRow,
                EntityMembershipFieldRow,
                ScopeBindingRow,
                EntityLabelRow,
                PermissionRow,
                EntityShareRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def test_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[DomainFixtureData]:
        """Create test domain and return domain name"""
        domain_id = DomainID(uuid.uuid4())
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            domain = DomainRow(
                id=domain_id,
                name=domain_name,
                description="Test domain for vfolder",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                allowed_docker_registries=[],
            )
            db_sess.add(domain)
            await db_sess.flush()

        yield DomainFixtureData(domain_name=DomainName(domain_name), domain_id=domain_id)

    @pytest.fixture
    async def test_user_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        """Create test user resource policy and return policy name"""
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            user_policy = UserResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                max_session_count_per_model_session=5,
                max_customized_image_count=3,
            )
            db_sess.add(user_policy)
            await db_sess.flush()

        yield policy_name

    @pytest.fixture
    async def test_project_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[str]:
        """Create test project resource policy and return policy name"""
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            project_policy = ProjectResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                max_network_count=3,
            )
            db_sess.add(project_policy)
            await db_sess.flush()

        yield policy_name

    @pytest.fixture
    async def test_user(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create test user and return user UUID"""
        user_uuid = uuid.uuid4()

        password_info = PasswordInfo(
            password="dummy",
            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
            rounds=600_000,
            salt_size=32,
        )

        async with db_with_cleanup.begin_session() as db_sess:
            user = UserRow(
                uuid=user_uuid,
                username=f"testuser-{user_uuid.hex[:8]}",
                email=f"test-{user_uuid.hex[:8]}@example.com",
                password=password_info,
                need_password_change=False,
                status=UserStatus.ACTIVE,
                status_info="active",
                domain_name=test_domain.domain_name,
                role=UserRole.USER,
                resource_policy=test_user_resource_policy_name,
                domain_id=test_domain.domain_id,
            )
            db_sess.add(user)
            await db_sess.flush()

            # Create system role for the user
            role_id = uuid.uuid4()
            role = RoleRow(
                id=role_id,
                name=f"user-role-{user_uuid.hex[:8]}",
                source=RoleSource.SYSTEM,
                scope_type=UserEntityType(),
                scope_id=user_uuid,
            )
            db_sess.add(role)
            await db_sess.flush()

            # Map user to the system role
            user_role = UserRoleRow(
                user_id=user_uuid,
                role_id=role_id,
            )
            db_sess.add(user_role)
            await db_sess.flush()

            # Sharing a vfolder enrolls it in the grantee's virtual entity, which the
            # real user-create path provisions.
            db_sess.add(
                VirtualEntityRow(
                    id=uuid.uuid4(),
                    entity_type=UserEntityType(),
                    entity_id=UserID(user_uuid),
                )
            )
            await db_sess.flush()

        yield user_uuid

    @pytest.fixture
    async def test_model_store_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_project_resource_policy_name: str,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create test model-store group and return group UUID"""
        group_uuid = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            group = ProjectRow(
                id=group_uuid,
                name=f"test-model-store-{group_uuid.hex[:8]}",
                domain_name=test_domain.domain_name,
                description="Test model-store group",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                # Creating a folder now checks the host where the row is written.
                allowed_vfolder_hosts={"local": ["create-vfolder"]},
                resource_policy=test_project_resource_policy_name,
                type=ProjectType.MODEL_STORE,
            )
            db_sess.add(group)
            await db_sess.flush()
            # Creating a vfolder enrolls it in the owning project's virtual entity,
            # which the real project-create path provisions.
            db_sess.add(
                VirtualEntityRow(
                    id=uuid.uuid4(),
                    entity_type=ProjectEntityType(),
                    entity_id=ProjectID(group_uuid),
                )
            )
            await db_sess.flush()

        yield group_uuid

    @pytest.fixture
    async def vfolder_repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[VfolderRepository]:
        """Create VfolderRepository instance with database"""
        repo = VfolderRepository(
            db=db_with_cleanup, v2_ops_provider=ShareOpsProvider(db_with_cleanup)
        )
        yield repo

    async def test_model_store_vfolder_permission_is_overridden_to_read_only(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_model_store_group: uuid.UUID,
    ) -> None:
        """Test that model-store vfolder permission is always READ_ONLY.

        The service layer (VFolderService.create) overrides any requested permission
        to READ_ONLY for model-store group type. This test verifies that the repository
        correctly stores the READ_ONLY permission received from the service layer.
        """
        creator = self._make_project_vfolder_creator(
            domain_name=test_domain.domain_name,
            group_id=test_model_store_group,
            user_id=test_user,
            permission=VFolderMountPolicy.READ_ONLY,
            usage_mode=VFolderUsageMode.MODEL,
        )

        creation = await vfolder_repository.create_vfolder_with_permission(creator)

        vfolder_data = creation.vfolder
        assert vfolder_data.name == creator.name
        assert vfolder_data.default_mount_permission == VFolderMountPolicy.READ_ONLY
        assert vfolder_data.usage_mode == VFolderUsageMode.MODEL
        assert vfolder_data.ownership_type == VFolderOwnershipType.GROUP
        assert vfolder_data.group == test_model_store_group
        assert vfolder_data.domain_name == test_domain.domain_name

    async def test_a_project_folder_maker_gets_a_read_write_row(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_model_store_group: uuid.UUID,
        test_user: uuid.UUID,
    ) -> None:
        creator = self._make_project_vfolder_creator(
            domain_name=test_domain.domain_name, group_id=test_model_store_group, user_id=test_user
        )

        creation = await vfolder_repository.create_vfolder_with_permission(creator)

        policies = await vfolder_repository.list_user_mount_policies(creation.vfolder.id)
        assert [(p.user_id, p.permission) for p in policies] == [
            (test_user, VFolderMountPolicy.READ_WRITE)
        ]

    async def test_setting_a_user_mount_policy_replaces_what_stood(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_model_store_group: uuid.UUID,
        test_user: uuid.UUID,
    ) -> None:
        creator = self._make_project_vfolder_creator(
            domain_name=test_domain.domain_name, group_id=test_model_store_group, user_id=test_user
        )
        creation = await vfolder_repository.create_vfolder_with_permission(creator)
        folder_id = creation.vfolder.id

        await vfolder_repository.set_user_mount_policy(
            folder_id, UserID(test_user), VFolderMountPolicy.NONE
        )

        held = await vfolder_repository.user_mount_policies_of(UserID(test_user), [folder_id])
        assert held == {folder_id: VFolderMountPolicy.NONE}
        assert len(await vfolder_repository.list_user_mount_policies(folder_id)) == 1

    async def test_unsetting_a_user_mount_policy(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_model_store_group: uuid.UUID,
        test_user: uuid.UUID,
    ) -> None:
        creator = self._make_project_vfolder_creator(
            domain_name=test_domain.domain_name, group_id=test_model_store_group, user_id=test_user
        )
        creation = await vfolder_repository.create_vfolder_with_permission(creator)
        folder_id = creation.vfolder.id

        assert await vfolder_repository.unset_user_mount_policy(folder_id, UserID(test_user))
        assert not await vfolder_repository.unset_user_mount_policy(folder_id, UserID(test_user))

        assert await vfolder_repository.user_mount_policies_of(UserID(test_user), [folder_id]) == {}

    async def test_a_name_already_standing_in_the_project_is_refused(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_model_store_group: uuid.UUID,
    ) -> None:
        """The project holds a name once, which the database itself answers."""
        creator = self._make_project_vfolder_creator(
            domain_name=test_domain.domain_name,
            group_id=test_model_store_group,
            user_id=test_user,
        )
        await vfolder_repository.create_vfolder_with_permission(creator)

        with pytest.raises(VFolderAlreadyExists):
            await vfolder_repository.create_vfolder_with_permission(
                self._make_project_vfolder_creator(
                    domain_name=test_domain.domain_name,
                    group_id=test_model_store_group,
                    user_id=test_user,
                    name=creator.name,
                )
            )

    async def test_naming_a_personal_project_makes_a_project_folder_there(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_resource_policy_name: str,
    ) -> None:
        """A personal project carries no hosts; the user's keypair policy answers."""
        personal_project = await _add_project(
            db_with_cleanup, test_domain, test_project_resource_policy_name, ProjectType.PERSONAL
        )
        await _add_default_keypair_allowing_create(db_with_cleanup, test_user)

        creation = await vfolder_repository.create_vfolder_with_permission(
            self._make_project_vfolder_creator(
                domain_name=test_domain.domain_name,
                group_id=personal_project,
                user_id=test_user,
            )
        )

        assert creation.vfolder.ownership_type == VFolderOwnershipType.GROUP
        assert creation.vfolder.group == personal_project

    async def test_the_owners_allowance_refuses_the_folder_over_it(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_resource_policy_name: str,
        test_model_store_group: uuid.UUID,
    ) -> None:
        """The allowance is the project's own policy, read in the insert's transaction."""
        await _set_project_folder_allowance(db_with_cleanup, test_project_resource_policy_name, 2)
        for _ in range(2):
            await vfolder_repository.create_vfolder_with_permission(
                self._make_project_vfolder_creator(
                    domain_name=test_domain.domain_name,
                    group_id=test_model_store_group,
                    user_id=test_user,
                )
            )

        with pytest.raises(VFolderInvalidParameter):
            await vfolder_repository.create_vfolder_with_permission(
                self._make_project_vfolder_creator(
                    domain_name=test_domain.domain_name,
                    group_id=test_model_store_group,
                    user_id=test_user,
                )
            )

    async def test_no_allowance_lets_the_folder_through(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_resource_policy_name: str,
        test_model_store_group: uuid.UUID,
    ) -> None:
        """Zero states no limit, which is what an unset policy means."""
        await _set_project_folder_allowance(db_with_cleanup, test_project_resource_policy_name, 0)
        for _ in range(3):
            await vfolder_repository.create_vfolder_with_permission(
                self._make_project_vfolder_creator(
                    domain_name=test_domain.domain_name,
                    group_id=test_model_store_group,
                    user_id=test_user,
                )
            )

    def test_a_personal_folder_made_without_a_level_defaults_to_none(self) -> None:
        owner = uuid.uuid4()
        row = PersonalVFolderCreator(
            name="personal",
            quota_scope_id=f"user:{owner}",
            host="local",
            creator_id=owner,
            user=UserID(owner),
        ).build_row()

        assert row.default_mount_permission == VFolderMountPolicy.NONE
        assert row.ownership_type == VFolderOwnershipType.GROUP
        assert row.user == owner

    async def test_a_project_folder_made_without_a_level_defaults_to_read_write(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_resource_policy_name: str,
    ) -> None:
        project = await _add_project(
            db_with_cleanup, test_domain, test_project_resource_policy_name, ProjectType.GENERAL
        )
        creator = dataclasses.replace(
            self._make_project_vfolder_creator(
                domain_name=test_domain.domain_name,
                group_id=project,
                user_id=test_user,
                usage_mode=VFolderUsageMode.GENERAL,
            ),
            default_mount_permission=None,
        )

        creation = await vfolder_repository.create_vfolder_with_permission(creator)

        assert creation.vfolder.default_mount_permission == VFolderMountPolicy.READ_WRITE

    async def test_a_model_store_folder_made_without_a_level_defaults_to_read_only(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_model_store_group: uuid.UUID,
    ) -> None:
        creator = dataclasses.replace(
            self._make_project_vfolder_creator(
                domain_name=test_domain.domain_name,
                group_id=test_model_store_group,
                user_id=test_user,
            ),
            default_mount_permission=None,
        )

        creation = await vfolder_repository.create_vfolder_with_permission(creator)

        assert creation.vfolder.default_mount_permission == VFolderMountPolicy.READ_ONLY

    async def test_a_named_level_becomes_the_default(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_resource_policy_name: str,
    ) -> None:
        project = await _add_project(
            db_with_cleanup, test_domain, test_project_resource_policy_name, ProjectType.GENERAL
        )

        creation = await vfolder_repository.create_vfolder_with_permission(
            self._make_project_vfolder_creator(
                domain_name=test_domain.domain_name,
                group_id=project,
                user_id=test_user,
                usage_mode=VFolderUsageMode.GENERAL,
                permission=VFolderMountPolicy.READ_ONLY,
            )
        )

        assert creation.vfolder.default_mount_permission == VFolderMountPolicy.READ_ONLY


async def _add_project(
    db: ExtendedAsyncSAEngine,
    domain: DomainFixtureData,
    policy_name: str,
    project_type: ProjectType,
) -> uuid.UUID:
    """A project with the virtual entity the real project-create path provisions."""
    project_id = uuid.uuid4()
    async with db.begin_session() as session:
        session.add(
            ProjectRow(
                id=project_id,
                name=f"project-{project_id.hex[:8]}",
                domain_name=domain.domain_name,
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={"local": ["create-vfolder"]},
                resource_policy=policy_name,
                type=project_type,
            )
        )
        await session.flush()
        session.add(
            VirtualEntityRow(
                id=uuid.uuid4(),
                entity_type=ProjectEntityType(),
                entity_id=ProjectID(project_id),
            )
        )
    return project_id


async def _add_default_keypair_allowing_create(
    db: ExtendedAsyncSAEngine, user_id: uuid.UUID
) -> None:
    """A default keypair whose policy allows creating folders on ``local``."""
    policy_name = f"test-kp-policy-{uuid.uuid4().hex[:8]}"
    async with db.begin_session() as session:
        session.add(
            KeyPairResourcePolicyRow(
                name=policy_name,
                default_for_unspecified=DefaultForUnspecified.LIMITED,
                total_resource_slots=ResourceSlot(),
                max_session_lifetime=0,
                max_concurrent_sessions=10,
                max_concurrent_sftp_sessions=1,
                max_containers_per_session=1,
                idle_timeout=0,
                allowed_vfolder_hosts=VFolderHostPermissionMap({
                    "local": {VFolderHostPermission.CREATE},
                }),
            )
        )
        await session.flush()
        session.add(
            KeyPairRow(
                user=user_id,
                access_key=f"DK{user_id.hex[:14]}",
                secret_key=SecretValue("test-secret"),
                is_active=True,
                is_admin=False,
                is_default=True,
                resource_policy=policy_name,
                rate_limit=1000,
            )
        )


async def _set_project_folder_allowance(
    db: ExtendedAsyncSAEngine, policy_name: str, allowance: int
) -> None:
    async with db.begin_session() as session:
        await session.execute(
            sa
            .update(ProjectResourcePolicyRow)
            .where(ProjectResourcePolicyRow.name == policy_name)
            .values(max_vfolder_count=allowance)
        )


class TestVfolderRepositoryAllowedVfolderHosts:
    """Tests for VfolderRepository.get_allowed_vfolder_hosts() method"""

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables created."""
        async with with_tables(
            database_connection,
            [
                DomainRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                VirtualEntityRow,
                EntityMembershipRow,
                ScopeBindingRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def test_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> DomainFixtureData:
        """Create test domain."""
        domain_id = DomainID(uuid.uuid4())
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            domain = DomainRow(
                id=domain_id,
                name=domain_name,
                description="Test domain",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                allowed_docker_registries=[],
            )
            db_sess.add(domain)
            await db_sess.flush()

        return DomainFixtureData(domain_name=DomainName(domain_name), domain_id=domain_id)

    @pytest.fixture
    async def test_user_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        """Create test user resource policy."""
        policy_name = f"test-user-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            policy = UserResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                max_session_count_per_model_session=5,
                max_customized_image_count=3,
            )
            db_sess.add(policy)
            await db_sess.flush()

        return policy_name

    @pytest.fixture
    async def test_project_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        """Create test project resource policy."""
        policy_name = f"test-project-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            policy = ProjectResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                max_network_count=3,
            )
            db_sess.add(policy)
            await db_sess.flush()

        return policy_name

    @pytest.fixture
    async def test_user(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user_resource_policy_name: str,
    ) -> uuid.UUID:
        """Create test user."""
        user_uuid = uuid.uuid4()

        password_info = PasswordInfo(
            password="dummy",
            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
            rounds=600_000,
            salt_size=32,
        )

        async with db_with_cleanup.begin_session() as db_sess:
            user = UserRow(
                uuid=user_uuid,
                username=f"testuser-{user_uuid.hex[:8]}",
                email=f"test-{user_uuid.hex[:8]}@example.com",
                password=password_info,
                need_password_change=False,
                status=UserStatus.ACTIVE,
                status_info="active",
                domain_name=test_domain.domain_name,
                role=UserRole.USER,
                resource_policy=test_user_resource_policy_name,
                domain_id=test_domain.domain_id,
            )
            db_sess.add(user)
            await db_sess.flush()

        return user_uuid

    @pytest.fixture
    async def test_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_project_resource_policy_name: str,
    ) -> uuid.UUID:
        """Create a group with allowed_vfolder_hosts set."""
        group_uuid = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            group = ProjectRow(
                id=group_uuid,
                name=f"test-group-{group_uuid.hex[:8]}",
                domain_name=test_domain.domain_name,
                description="Test group with vfolder hosts",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={
                    "local": ["create-vfolder", "mount-in-session"],
                },
                resource_policy=test_project_resource_policy_name,
                type=ProjectType.GENERAL,
            )
            db_sess.add(group)
            await db_sess.flush()

        return group_uuid

    @pytest.fixture
    async def vfolder_repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> VfolderRepository:
        """Create VfolderRepository instance."""
        return VfolderRepository(
            db=db_with_cleanup, v2_ops_provider=ShareOpsProvider(db_with_cleanup)
        )

    async def test_get_allowed_vfolder_hosts_returns_vfolder_host_permission_map(
        self,
        vfolder_repository: VfolderRepository,
        test_user: uuid.UUID,
        test_group: uuid.UUID,
    ) -> None:
        """Test that get_allowed_vfolder_hosts returns VFolderHostPermissionMap type."""
        result = await vfolder_repository.get_allowed_vfolder_hosts(
            user_uuid=test_user,
            group_uuid=test_group,
        )

        assert isinstance(result, VFolderHostPermissionMap)

    async def test_get_allowed_vfolder_hosts_answers_a_general_project_with_its_own_hosts(
        self,
        vfolder_repository: VfolderRepository,
        user_with_default_keypair: uuid.UUID,
        test_group: uuid.UUID,
    ) -> None:
        """The user's keypair policy does not answer for a general project."""
        result = await vfolder_repository.get_allowed_vfolder_hosts(
            user_uuid=user_with_default_keypair,
            group_uuid=test_group,
        )

        assert result == VFolderHostPermissionMap({
            "local": {
                VFolderHostPermission.CREATE,
                VFolderHostPermission.MOUNT_IN_SESSION,
            },
        })

    @pytest.fixture
    async def project_without_hosts_in_a_domain_granting_create(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_project_resource_policy_name: str,
    ) -> uuid.UUID:
        domain_name = f"granting-domain-{uuid.uuid4().hex[:8]}"
        project_uuid = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=DomainID(uuid.uuid4()),
                    name=domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={"nfs": ["create-vfolder"]},
                    allowed_docker_registries=[],
                )
            )
            await db_sess.flush()
            db_sess.add(
                ProjectRow(
                    id=project_uuid,
                    name=f"model-store-{project_uuid.hex[:8]}",
                    domain_name=domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    resource_policy=test_project_resource_policy_name,
                    type=ProjectType.MODEL_STORE,
                )
            )
            await db_sess.flush()
        return project_uuid

    async def test_get_allowed_vfolder_hosts_unions_a_general_project_with_its_domain(
        self,
        vfolder_repository: VfolderRepository,
        test_user: uuid.UUID,
        project_without_hosts_in_a_domain_granting_create: uuid.UUID,
    ) -> None:
        result = await vfolder_repository.get_allowed_vfolder_hosts(
            user_uuid=test_user,
            group_uuid=project_without_hosts_in_a_domain_granting_create,
        )

        assert result == VFolderHostPermissionMap({"nfs": {VFolderHostPermission.CREATE}})

    @pytest.fixture
    async def test_personal_project(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_project_resource_policy_name: str,
        test_user: uuid.UUID,
    ) -> uuid.UUID:
        """``test_user``'s personal project, which carries no hosts of its own."""
        project_uuid = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectRow(
                    id=project_uuid,
                    name=f"personal-{project_uuid.hex[:8]}",
                    domain_name=test_domain.domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    resource_policy=test_project_resource_policy_name,
                    type=ProjectType.PERSONAL,
                    creator_id=test_user,
                )
            )
            await db_sess.flush()
        return project_uuid

    async def test_get_allowed_vfolder_hosts_answers_a_personal_project_with_the_keypair_policy(
        self,
        vfolder_repository: VfolderRepository,
        user_with_default_keypair: uuid.UUID,
        test_personal_project: uuid.UUID,
    ) -> None:
        """A personal project carries no hosts; the user's default keypair policy answers."""
        result = await vfolder_repository.get_allowed_vfolder_hosts(
            user_uuid=user_with_default_keypair,
            group_uuid=test_personal_project,
        )

        assert result == VFolderHostPermissionMap({
            "local:volume1": {
                VFolderHostPermission.CREATE,
                VFolderHostPermission.MODIFY,
            },
        })

    @pytest.fixture
    async def keypair_policy_with_hosts(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        """KeyPair resource policy with non-empty allowed_vfolder_hosts."""
        policy_name = f"test-kp-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            policy = KeyPairResourcePolicyRow(
                name=policy_name,
                default_for_unspecified=DefaultForUnspecified.LIMITED,
                total_resource_slots=ResourceSlot(),
                max_session_lifetime=0,
                max_concurrent_sessions=10,
                max_concurrent_sftp_sessions=1,
                max_containers_per_session=1,
                idle_timeout=0,
                allowed_vfolder_hosts=VFolderHostPermissionMap({
                    "local:volume1": {
                        VFolderHostPermission.CREATE,
                        VFolderHostPermission.MODIFY,
                    },
                }),
            )
            db_sess.add(policy)
            await db_sess.flush()
        return policy_name

    @pytest.fixture
    async def user_with_active_keypair(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user: uuid.UUID,
        keypair_policy_with_hosts: str,
    ) -> uuid.UUID:
        """Bind an active keypair (pointing to keypair_policy_with_hosts) to ``test_user``."""
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairRow(
                    user=test_user,
                    access_key=f"AK{test_user.hex[:14]}",
                    secret_key=SecretValue("test-secret"),
                    is_active=True,
                    is_admin=False,
                    resource_policy=keypair_policy_with_hosts,
                    rate_limit=1000,
                )
            )
            await db_sess.flush()
        return test_user

    # -- default keypair policy --

    @pytest.fixture
    async def user_with_default_keypair(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user: uuid.UUID,
        keypair_policy_with_hosts: str,
    ) -> uuid.UUID:
        """Bind a default keypair (pointing to keypair_policy_with_hosts) to ``test_user``."""
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairRow(
                    user=test_user,
                    access_key=f"DK{test_user.hex[:14]}",
                    secret_key=SecretValue("test-secret"),
                    is_active=True,
                    is_admin=False,
                    is_default=True,
                    resource_policy=keypair_policy_with_hosts,
                    rate_limit=1000,
                )
            )
            await db_sess.flush()
        return test_user

    async def test_get_allowed_vfolder_hosts_reads_the_default_keypair_policy(
        self,
        vfolder_repository: VfolderRepository,
        user_with_default_keypair: uuid.UUID,
    ) -> None:
        """Without a group, the hosts come from the default keypair's resource policy."""
        result = await vfolder_repository.get_allowed_vfolder_hosts(
            user_uuid=user_with_default_keypair,
            group_uuid=None,
        )

        assert result["local:volume1"] == {
            VFolderHostPermission.CREATE,
            VFolderHostPermission.MODIFY,
        }

    @pytest.fixture
    async def user_with_default_keypair_on_empty_policy(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user: uuid.UUID,
    ) -> uuid.UUID:
        """Bind a default keypair whose resource policy allows no host at all."""
        policy_name = f"test-kp-empty-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                KeyPairResourcePolicyRow(
                    name=policy_name,
                    default_for_unspecified=DefaultForUnspecified.LIMITED,
                    total_resource_slots=ResourceSlot(),
                    max_session_lifetime=0,
                    max_concurrent_sessions=10,
                    max_concurrent_sftp_sessions=1,
                    max_containers_per_session=1,
                    idle_timeout=0,
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                )
            )
            await db_sess.flush()
            db_sess.add(
                KeyPairRow(
                    user=test_user,
                    access_key=f"EK{test_user.hex[:14]}",
                    secret_key=SecretValue("test-secret"),
                    is_active=True,
                    is_admin=False,
                    is_default=True,
                    resource_policy=policy_name,
                    rate_limit=1000,
                )
            )
            await db_sess.flush()
        return test_user

    async def test_get_allowed_vfolder_hosts_accepts_a_policy_allowing_no_host(
        self,
        vfolder_repository: VfolderRepository,
        user_with_default_keypair_on_empty_policy: uuid.UUID,
    ) -> None:
        """A default keypair whose policy allows no host returns an empty map, not an error."""
        result = await vfolder_repository.get_allowed_vfolder_hosts(
            user_uuid=user_with_default_keypair_on_empty_policy,
            group_uuid=None,
        )

        assert result == VFolderHostPermissionMap()

    @pytest.fixture
    async def user_on_an_empty_keypair_policy_in_a_domain_granting_create(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        user_with_default_keypair_on_empty_policy: uuid.UUID,
    ) -> uuid.UUID:
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(DomainRow)
                .where(DomainRow.name == test_domain.domain_name)
                .values(allowed_vfolder_hosts={"nfs": ["create-vfolder"]})
            )
        return user_with_default_keypair_on_empty_policy

    async def test_get_allowed_vfolder_hosts_unions_a_personal_folder_with_its_domain(
        self,
        vfolder_repository: VfolderRepository,
        user_on_an_empty_keypair_policy_in_a_domain_granting_create: uuid.UUID,
    ) -> None:
        result = await vfolder_repository.get_allowed_vfolder_hosts(
            user_uuid=user_on_an_empty_keypair_policy_in_a_domain_granting_create,
            group_uuid=None,
        )

        assert result == VFolderHostPermissionMap({"nfs": {VFolderHostPermission.CREATE}})

    @pytest.fixture
    async def user_on_an_empty_keypair_policy_in_a_project_granting_create(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_project_resource_policy_name: str,
        user_with_default_keypair_on_empty_policy: uuid.UUID,
    ) -> uuid.UUID:
        project_uuid = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectRow(
                    id=project_uuid,
                    name=f"team-{project_uuid.hex[:8]}",
                    domain_name=test_domain.domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={"nfs": ["create-vfolder"]},
                    resource_policy=test_project_resource_policy_name,
                    type=ProjectType.GENERAL,
                )
            )
            await db_sess.flush()
            await VirtualEntitySeeder().enroll_user_in_project(
                db_sess, project_uuid, user_with_default_keypair_on_empty_policy
            )
        return user_with_default_keypair_on_empty_policy

    async def test_get_allowed_vfolder_hosts_unions_a_personal_folder_with_the_users_projects(
        self,
        vfolder_repository: VfolderRepository,
        user_on_an_empty_keypair_policy_in_a_project_granting_create: uuid.UUID,
    ) -> None:
        result = await vfolder_repository.get_allowed_vfolder_hosts(
            user_uuid=user_on_an_empty_keypair_policy_in_a_project_granting_create,
            group_uuid=None,
        )

        assert result == VFolderHostPermissionMap({"nfs": {VFolderHostPermission.CREATE}})

    async def test_get_allowed_vfolder_hosts_ignores_a_non_default_keypair(
        self,
        vfolder_repository: VfolderRepository,
        user_with_active_keypair: uuid.UUID,
    ) -> None:
        """A keypair that is not the default one does not supply the policy."""
        with pytest.raises(KeyPairNotFound):
            await vfolder_repository.get_allowed_vfolder_hosts(
                user_uuid=user_with_active_keypair,
                group_uuid=None,
            )

    async def test_get_allowed_vfolder_hosts_user_not_found(
        self,
        vfolder_repository: VfolderRepository,
    ) -> None:
        """Unknown user UUID raises UserNotFound rather than KeyPairNotFound."""
        with pytest.raises(UserNotFound):
            await vfolder_repository.get_allowed_vfolder_hosts(
                user_uuid=uuid.uuid4(),
                group_uuid=None,
            )

    async def test_get_user_storage_host_permissions_unions_the_default_keypair_policy(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        user_with_default_keypair: uuid.UUID,
    ) -> None:
        """The default keypair's hosts join the domain and group hosts."""
        result = await vfolder_repository.get_user_storage_host_permissions(
            user_uuid=user_with_default_keypair,
            domain_name=test_domain.domain_name,
        )

        assert result["local:volume1"] == {
            VFolderHostPermission.CREATE,
            VFolderHostPermission.MODIFY,
        }

    async def test_get_user_storage_host_permissions_without_a_default_keypair(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
    ) -> None:
        """A user with no default keypair contributes no keypair hosts, and does not raise."""
        result = await vfolder_repository.get_user_storage_host_permissions(
            user_uuid=test_user,
            domain_name=test_domain.domain_name,
        )

        assert result == VFolderHostPermissionMap()


class TestVfolderRepositoryPurge:
    """Tests for VfolderRepository.purge_vfolder() method"""

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables created."""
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
                VFolderRow,
                # Endpoint / session tables — required by the purge in-use guards
                # (get_sessions_by_mounted_folder + active-endpoint reference check).
                EndpointRow,
                DeploymentPolicyRow,
                DeploymentAutoScalingPolicyRow,
                RuntimeVariantRow,
                DeploymentRevisionPresetRow,
                DeploymentRevisionRow,
                SessionRow,
                AgentRow,
                KernelGroupRow,
                KernelRow,
                KernelGroupVFolderMountRow,
                ReplicaGroupRow,
                RoutingRow,
                ModelCardRow,
                EntityFieldRow,
                PermissionRow,
                EntityShareRow,
                VirtualEntityRow,
                VFolderAutoMountRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def test_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> DomainFixtureData:
        """Create test domain."""
        domain_id = DomainID(uuid.uuid4())
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            domain = DomainRow(
                id=domain_id,
                name=domain_name,
                description="Test domain",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                allowed_docker_registries=[],
            )
            db_sess.add(domain)
            await db_sess.flush()

        return DomainFixtureData(domain_name=DomainName(domain_name), domain_id=domain_id)

    @pytest.fixture
    async def test_user_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        """Create test user resource policy."""
        policy_name = f"test-user-policy-{uuid.uuid4().hex[:8]}"

        async with db_with_cleanup.begin_session() as db_sess:
            policy = UserResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                max_session_count_per_model_session=5,
                max_customized_image_count=3,
            )
            db_sess.add(policy)
            await db_sess.flush()

        return policy_name

    @pytest.fixture
    async def test_user(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user_resource_policy_name: str,
    ) -> uuid.UUID:
        """Create test user."""
        user_uuid = uuid.uuid4()

        password_info = PasswordInfo(
            password="dummy",
            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
            rounds=600_000,
            salt_size=32,
        )

        async with db_with_cleanup.begin_session() as db_sess:
            user = UserRow(
                uuid=user_uuid,
                username=f"testuser-{user_uuid.hex[:8]}",
                email=f"test-{user_uuid.hex[:8]}@example.com",
                password=password_info,
                need_password_change=False,
                status=UserStatus.ACTIVE,
                status_info="active",
                domain_name=test_domain.domain_name,
                role=UserRole.USER,
                resource_policy=test_user_resource_policy_name,
                domain_id=test_domain.domain_id,
            )
            db_sess.add(user)
            await db_sess.flush()

        return user_uuid

    @pytest.fixture
    async def vfolder_repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> VfolderRepository:
        """Create VfolderRepository instance."""
        return VfolderRepository(
            db=db_with_cleanup, v2_ops_provider=ShareOpsProvider(db_with_cleanup)
        )

    async def _create_vfolder_in_db(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        vfolder_id: uuid.UUID,
        domain_name: str,
        user_id: uuid.UUID,
        status: VFolderOperationStatus,
    ) -> None:
        """Helper to create a vfolder directly in DB."""
        async with db.begin_session() as db_sess:
            vfolder = VFolderRow(
                id=vfolder_id,
                name=f"test-vfolder-{vfolder_id.hex[:8]}",
                host="local:volume1",
                domain_name=domain_name,
                quota_scope_id=f"user:{user_id}",
                usage_mode=VFolderUsageMode.GENERAL,
                default_mount_permission=VFolderMountPolicy.READ_WRITE,
                max_files=0,
                max_size=None,
                num_files=0,
                cur_size=0,
                unmanaged_path=None,
                ownership_type=VFolderOwnershipType.USER,
                user=user_id,
                group=None,
                cloneable=False,
                status=status,
            )
            db_sess.add(vfolder)
            db_sess.add(VirtualEntityRow(entity_type=VFolderEntityType(), entity_id=vfolder_id))
            await db_sess.flush()

    async def _vfolder_exists(self, db: ExtendedAsyncSAEngine, vfolder_id: uuid.UUID) -> bool:
        """Check if vfolder exists in DB."""
        async with db.begin_readonly_session() as session:
            query = sa.select(VFolderRow.id).where(VFolderRow.id == vfolder_id)
            result = await session.execute(query)
            return result.scalar_one_or_none() is not None

    @pytest.fixture
    async def vfolder_in_db(
        self,
        request: pytest.FixtureRequest,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
    ) -> uuid.UUID:
        """Create a vfolder with the given status in DB."""
        status: VFolderOperationStatus = request.param
        vfolder_id = uuid.uuid4()
        await self._create_vfolder_in_db(
            db_with_cleanup,
            vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            user_id=test_user,
            status=status,
        )
        return vfolder_id

    @pytest.mark.parametrize(
        "vfolder_in_db",
        [
            VFolderOperationStatus.DELETE_COMPLETE,
            VFolderOperationStatus.DELETE_PENDING,
        ],
        ids=["delete_complete", "delete_pending"],
        indirect=True,
    )
    async def test_purge_vfolder_success(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        vfolder_in_db: uuid.UUID,
    ) -> None:
        """Test successful purge of vfolder with purgable status."""
        vfolder_id = vfolder_in_db

        # Verify vfolder exists before purge
        assert await self._vfolder_exists(db_with_cleanup, vfolder_id)

        result = await vfolder_repository.purge_vfolder(VFolderUUID(vfolder_id))

        assert result.id == vfolder_id

        # Verify vfolder is deleted from DB
        assert not await self._vfolder_exists(db_with_cleanup, vfolder_id)

    async def test_purge_vfolder_not_found(
        self,
        vfolder_repository: VfolderRepository,
    ) -> None:
        """Test purge fails when vfolder doesn't exist."""
        non_existent_id = uuid.uuid4()
        with pytest.raises(VFolderNotFound):
            await vfolder_repository.purge_vfolder(VFolderUUID(non_existent_id))

    @pytest.mark.parametrize(
        "vfolder_in_db",
        [
            VFolderOperationStatus.READY,
            VFolderOperationStatus.PERFORMING,
            VFolderOperationStatus.CLONING,
            VFolderOperationStatus.MOUNTED,
            VFolderOperationStatus.DELETE_ONGOING,
            VFolderOperationStatus.DELETE_ERROR,
        ],
        ids=["ready", "performing", "cloning", "mounted", "delete_ongoing", "delete_error"],
        indirect=True,
    )
    async def test_purge_vfolder_invalid_status(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        vfolder_in_db: uuid.UUID,
    ) -> None:
        """Test purge fails when vfolder has non-purgable status."""
        vfolder_id = vfolder_in_db

        with pytest.raises(VFolderFilterStatusFailed):
            await vfolder_repository.purge_vfolder(VFolderUUID(vfolder_id))

        # Verify vfolder still exists in DB (not deleted)
        assert await self._vfolder_exists(db_with_cleanup, vfolder_id)

    @pytest.fixture
    async def test_project_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        policy_name = f"test-project-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                    max_network_count=3,
                )
            )
            await db_sess.flush()
        return policy_name

    @pytest.fixture
    async def test_project_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_project_resource_policy_name: str,
    ) -> uuid.UUID:
        project_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectRow(
                    id=project_id,
                    name=f"test-project-{project_id.hex[:8]}",
                    domain_name=test_domain.domain_name,
                    is_active=True,
                    type=ProjectType.GENERAL,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    resource_policy=test_project_resource_policy_name,
                )
            )
            await db_sess.flush()
        return project_id

    @pytest.fixture
    async def linked_model_card_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_in_db: uuid.UUID,
        test_domain: DomainFixtureData,
        test_project_id: uuid.UUID,
        test_user: uuid.UUID,
    ) -> uuid.UUID:
        """Create a ModelCardRow that references ``vfolder_in_db``.

        The FK on ``model_cards.vfolder`` is ``ondelete='RESTRICT'``, so the
        presence of this row is what triggers the integrity violation under
        test.
        """
        card_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ModelCardRow(
                    id=card_id,
                    name=f"mc-{card_id.hex[:8]}",
                    vfolder=vfolder_in_db,
                    domain=test_domain.domain_name,
                    project=test_project_id,
                    creator=test_user,
                )
            )
            await db_sess.flush()
        return card_id

    @pytest.mark.parametrize(
        "vfolder_in_db",
        [VFolderOperationStatus.DELETE_PENDING],
        ids=["delete_pending"],
        indirect=True,
    )
    async def test_purge_vfolder_with_linked_model_card_raises(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        vfolder_in_db: uuid.UUID,
        linked_model_card_id: uuid.UUID,
    ) -> None:
        """The ``ondelete='RESTRICT'`` FK on ``model_cards.vfolder`` blocks the
        underlying DELETE; the repository must surface that as a domain-level
        ``VFolderHasLinkedModelCard`` (translated from the parsed integrity
        error by SQLSTATE + constraint name) without leaking the raw
        ``IntegrityError`` to callers, and without modifying either row.
        """
        vfolder_id = vfolder_in_db

        with pytest.raises(VFolderHasLinkedModelCard):
            await vfolder_repository.purge_vfolder(VFolderUUID(vfolder_id))

        assert await self._vfolder_exists(db_with_cleanup, vfolder_id)
        async with db_with_cleanup.begin_readonly_session() as session:
            assert (
                await session.execute(
                    sa.select(ModelCardRow.id).where(ModelCardRow.id == linked_model_card_id)
                )
            ).scalar_one_or_none() is not None


class TestVfolderRepositoryDeleteForever:
    """Tests for VfolderRepository.delete_vfolders_forever() with cascade_model_card."""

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
                VFolderRow,
                ResourceSlotTypeRow,
                # Endpoint / session tables — required by the purge in-use guards
                # (get_sessions_by_mounted_folder + active-endpoint reference check).
                EndpointRow,
                DeploymentPolicyRow,
                DeploymentAutoScalingPolicyRow,
                RuntimeVariantRow,
                DeploymentRevisionPresetRow,
                DeploymentRevisionRow,
                DeploymentRevisionResourceSlotRow,
                SessionRow,
                AgentRow,
                KernelGroupRow,
                KernelRow,
                KernelGroupVFolderMountRow,
                ReplicaGroupRow,
                RoutingRow,
                ModelCardRow,
                ModelCardResourceRequirementRow,
                EntityFieldRow,
                EntityShareRow,
                PermissionRow,
                VirtualEntityRow,
                EntityMembershipRow,
                VFolderAutoMountRow,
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
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    description="Test domain",
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                )
            )
            await db_sess.flush()
        return DomainFixtureData(domain_name=DomainName(domain_name), domain_id=domain_id)

    @pytest.fixture
    async def test_user_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        policy_name = f"test-user-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                    max_session_count_per_model_session=5,
                    max_customized_image_count=3,
                )
            )
            await db_sess.flush()
        return policy_name

    @pytest.fixture
    async def test_user(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user_resource_policy_name: str,
    ) -> uuid.UUID:
        user_uuid = uuid.uuid4()
        password_info = PasswordInfo(
            password="dummy",
            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
            rounds=600_000,
            salt_size=32,
        )
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"testuser-{user_uuid.hex[:8]}",
                    email=f"test-{user_uuid.hex[:8]}@example.com",
                    password=password_info,
                    need_password_change=False,
                    status=UserStatus.ACTIVE,
                    status_info="active",
                    domain_name=test_domain.domain_name,
                    role=UserRole.USER,
                    resource_policy=test_user_resource_policy_name,
                    domain_id=test_domain.domain_id,
                )
            )
            await db_sess.flush()
        return user_uuid

    @pytest.fixture
    async def test_project_resource_policy_name(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        policy_name = f"test-project-policy-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                    max_network_count=3,
                )
            )
            await db_sess.flush()
        return policy_name

    @pytest.fixture
    async def test_project_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_project_resource_policy_name: str,
    ) -> uuid.UUID:
        project_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectRow(
                    id=project_id,
                    name=f"test-project-{project_id.hex[:8]}",
                    domain_name=test_domain.domain_name,
                    is_active=True,
                    type=ProjectType.GENERAL,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    resource_policy=test_project_resource_policy_name,
                )
            )
            await db_sess.flush()
        return project_id

    @pytest.fixture
    async def vfolder_repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> VfolderRepository:
        return VfolderRepository(
            db=db_with_cleanup, v2_ops_provider=ShareOpsProvider(db_with_cleanup)
        )

    async def _create_vfolder(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        domain_name: str,
        user_id: uuid.UUID,
        status: VFolderOperationStatus = VFolderOperationStatus.DELETE_PENDING,
    ) -> uuid.UUID:
        vfolder_id = uuid.uuid4()
        async with db.begin_session() as db_sess:
            db_sess.add(
                VFolderRow(
                    id=vfolder_id,
                    name=f"test-vfolder-{vfolder_id.hex[:8]}",
                    host="local:volume1",
                    domain_name=domain_name,
                    quota_scope_id=f"user:{user_id}",
                    usage_mode=VFolderUsageMode.GENERAL,
                    default_mount_permission=VFolderMountPolicy.READ_WRITE,
                    max_files=0,
                    max_size=None,
                    num_files=0,
                    cur_size=0,
                    unmanaged_path=None,
                    ownership_type=VFolderOwnershipType.USER,
                    user=user_id,
                    group=None,
                    cloneable=False,
                    status=status,
                )
            )
            await db_sess.flush()
        return vfolder_id

    async def _create_model_card(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        vfolder_id: uuid.UUID,
        domain_name: str,
        project_id: uuid.UUID,
        creator_id: uuid.UUID,
    ) -> uuid.UUID:
        card_id = uuid.uuid4()
        async with db.begin_session() as db_sess:
            db_sess.add(
                ModelCardRow(
                    id=card_id,
                    name=f"mc-{card_id.hex[:8]}",
                    vfolder=vfolder_id,
                    domain=domain_name,
                    project=project_id,
                    creator=creator_id,
                )
            )
            await db_sess.flush()
        return card_id

    async def _vfolder_status(
        self,
        db: ExtendedAsyncSAEngine,
        vfolder_id: uuid.UUID,
    ) -> VFolderOperationStatus | None:
        async with db.begin_readonly_session() as session:
            return (
                await session.execute(
                    sa.select(VFolderRow.status).where(VFolderRow.id == vfolder_id)
                )
            ).scalar_one_or_none()

    async def _model_card_exists(
        self,
        db: ExtendedAsyncSAEngine,
        card_id: uuid.UUID,
    ) -> bool:
        async with db.begin_readonly_session() as session:
            row = (
                await session.execute(sa.select(ModelCardRow.id).where(ModelCardRow.id == card_id))
            ).scalar_one_or_none()
            return row is not None

    async def test_no_linked_card_succeeds(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert len(result.succeeded) == 1
        assert result.succeeded[0].id == vfolder_id
        assert result.failures == []
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id)
            == VFolderOperationStatus.DELETE_ONGOING
        )

    async def test_linked_card_without_cascade_returns_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_project_id: uuid.UUID,
        test_user: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        card_id = await self._create_model_card(
            db_with_cleanup,
            vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            creator_id=test_user,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.succeeded == []
        assert len(result.failures) == 1
        assert result.failures[0].vfolder_id == vfolder_id
        assert isinstance(result.failures[0].exception, VFolderHasLinkedModelCard)
        # vfolder + card both untouched
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id)
            == VFolderOperationStatus.DELETE_PENDING
        )
        assert await self._model_card_exists(db_with_cleanup, card_id)

    async def test_linked_card_with_cascade_succeeds_and_removes_card(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_project_id: uuid.UUID,
        test_user: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        card_id = await self._create_model_card(
            db_with_cleanup,
            vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            creator_id=test_user,
        )

        result = await vfolder_repository.delete_vfolders_forever(
            [vfolder_id], cascade_model_card=True
        )

        assert len(result.succeeded) == 1
        assert result.succeeded[0].id == vfolder_id
        assert result.failures == []
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id)
            == VFolderOperationStatus.DELETE_ONGOING
        )
        assert not await self._model_card_exists(db_with_cleanup, card_id)

    async def test_mixed_batch_partitions_results(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_project_id: uuid.UUID,
        test_user: uuid.UUID,
    ) -> None:
        plain_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        carded_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        card_id = await self._create_model_card(
            db_with_cleanup,
            vfolder_id=carded_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            creator_id=test_user,
        )

        result = await vfolder_repository.delete_vfolders_forever([plain_id, carded_id])

        assert [d.id for d in result.succeeded] == [plain_id]
        assert len(result.failures) == 1
        assert result.failures[0].vfolder_id == carded_id
        assert (
            await self._vfolder_status(db_with_cleanup, plain_id)
            == VFolderOperationStatus.DELETE_ONGOING
        )
        assert (
            await self._vfolder_status(db_with_cleanup, carded_id)
            == VFolderOperationStatus.DELETE_PENDING
        )
        assert await self._model_card_exists(db_with_cleanup, card_id)

    # ------------------------------------------------------------------
    # In-use guards: purgable-status precondition, live-session mount,
    # active-endpoint reference, and the force bypass for all three.
    # ------------------------------------------------------------------

    @pytest.fixture
    async def test_scaling_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> tuple[uuid.UUID, str]:
        sgroup_name = f"test-sgroup-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            sgroup = ResourceGroupRow(
                name=sgroup_name,
                description="Test scaling group",
                is_active=True,
                driver="static",
                driver_opts={},
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
            )
            db_sess.add(sgroup)
            await db_sess.flush()
            sgroup_id = sgroup.id
        return sgroup_id, sgroup_name

    @pytest.fixture
    async def test_image_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> uuid.UUID:
        registry_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ContainerRegistryRow(
                    id=ContainerRegistryID(registry_id),
                    url="https://docker.io",
                    registry_name=f"reg-{uuid.uuid4().hex[:8]}",
                    type=ContainerRegistryType.DOCKER,
                )
            )
            await db_sess.flush()
            image = ImageRow(
                name="test-image:latest",
                project=str(uuid.uuid4()),
                image="test-image",
                registry="docker.io",
                registry_id=registry_id,
                architecture="x86_64",
                is_local=False,
                config_digest="sha256:abc123",
                size_bytes=1000000,
                type=ImageType.COMPUTE,
                labels={},
            )
            db_sess.add(image)
            await db_sess.flush()
            return image.id

    @pytest.fixture
    async def test_runtime_variant_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> uuid.UUID:
        async with db_with_cleanup.begin_session() as db_sess:
            variant = RuntimeVariantRow(
                name=f"test-variant-{uuid.uuid4().hex[:8]}",
                description="Test runtime variant",
                default_model_definition=DefaultModelDefinition(),
            )
            db_sess.add(variant)
            await db_sess.flush()
            return variant.id

    async def _domain_id(
        self,
        db: ExtendedAsyncSAEngine,
        domain_name: str,
    ) -> DomainID:
        async with db.begin_readonly_session() as session:
            return (
                await session.execute(sa.select(DomainRow.id).where(DomainRow.name == domain_name))
            ).scalar_one()

    async def _create_live_session_mounting(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        vfolder_id: uuid.UUID,
        quota_scope_id: str,
        domain_name: str,
        domain_id: DomainID,
        group_id: uuid.UUID,
        user_id: uuid.UUID,
        sgroup_id: uuid.UUID,
        sgroup_name: str,
    ) -> uuid.UUID:
        session_id = uuid.uuid4()
        mount = VFolderMount(
            name="mnt",
            vfid=VFolderID(quota_scope_id, vfolder_id),
            vfsubpath=PurePosixPath("."),
            host_path=PurePosixPath("/vfroot/local/mnt"),
            kernel_path=PurePosixPath("/home/work/mnt"),
            mount_perm=MountPermission.READ_WRITE,
            usage_mode=VFolderUsageMode.GENERAL,
        )
        async with db.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    cluster_size=1,
                    domain_name=domain_name,
                    domain_id=domain_id,
                    resource_group_id=sgroup_id,
                    scaling_group_name=sgroup_name,
                    group_id=group_id,
                    user_uuid=user_id,
                    status=SessionStatus.RUNNING,
                    vfolder_mounts=[mount],
                )
            )
            await db_sess.flush()
        return session_id

    async def _create_endpoint_with_model(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        model_vfolder_id: uuid.UUID | None,
        domain_name: str,
        project_id: uuid.UUID,
        user_id: uuid.UUID,
        sgroup_name: str,
        image_id: uuid.UUID,
        runtime_variant_id: uuid.UUID,
        lifecycle: EndpointLifecycle,
        extra_mount_vfolder_ids: list[uuid.UUID] | None = None,
        revision_state: _RevisionState = "current",
        replica_group_lifecycle: ReplicaGroupLifecycle = ReplicaGroupLifecycle.STABLE,
    ) -> _CreatedEndpoint:
        extra_mounts = [
            MountInfoEntry(vfolder_id=VFolderUUID(vfid)) for vfid in (extra_mount_vfolder_ids or [])
        ]
        async with db.begin_session() as db_sess:
            endpoint = EndpointRow(
                name=f"ep-{uuid.uuid4().hex[:8]}",
                created_user=user_id,
                session_owner=user_id,
                replicas=1,
                domain=domain_name,
                project=project_id,
                resource_group=sgroup_name,
                url=f"https://{uuid.uuid4().hex[:8]}.example.com",
                lifecycle_stage=lifecycle,
            )
            db_sess.add(endpoint)
            await db_sess.flush()
            revision = DeploymentRevisionRow(
                endpoint=endpoint.id,
                revision_number=1,
                image=image_id,
                model=model_vfolder_id,
                model_mount_destination="/models",
                resource_group=sgroup_name,
                resource_opts={},
                cluster_mode=ClusterMode.SINGLE_NODE.name,
                cluster_size=1,
                runtime_variant_id=runtime_variant_id,
                environ={},
                extra_mounts=extra_mounts,
            )
            db_sess.add(revision)
            await db_sess.flush()
            match revision_state:
                case "current":
                    group = ReplicaGroupRow(
                        id=uuid.uuid4(),
                        deployment_id=endpoint.id,
                        session_group_id=SessionGroupID(uuid.uuid4()),
                        current_revision_id=revision.id,
                        lifecycle=replica_group_lifecycle,
                        rollout=ReplicaGroupRolloutSpec(
                            max_surge=IntOrPercent(count=1),
                            max_unavailable=IntOrPercent(count=0),
                        ),
                    )
                    db_sess.add(group)
                    await db_sess.flush()
                    endpoint.primary_replica_group_id = group.id
                case "deploying":
                    endpoint.deploying_revision_id = revision.id
                case "past":
                    pass
            await db_sess.flush()
            return _CreatedEndpoint(
                endpoint_id=endpoint.id, name=endpoint.name, revision_id=revision.id
            )

    async def _create_kernel_mounting(
        self,
        db: ExtendedAsyncSAEngine,
        *,
        vfolder_id: uuid.UUID,
        quota_scope_id: str,
        domain_name: str,
        domain_id: DomainID,
        group_id: uuid.UUID,
        user_id: uuid.UUID,
        sgroup_id: uuid.UUID,
        sgroup_name: str,
        kernel_status: KernelStatus = KernelStatus.RUNNING,
    ) -> uuid.UUID:
        # A kernel mounts the vfolder while its parent session does NOT,
        # isolating the kernel-level mount guard from the session-level one.
        session_id = uuid.uuid4()
        kernel_id = uuid.uuid4()
        async with db.begin_session() as db_sess:
            db_sess.add(
                SessionRow(
                    id=session_id,
                    cluster_size=1,
                    domain_name=domain_name,
                    domain_id=domain_id,
                    resource_group_id=sgroup_id,
                    scaling_group_name=sgroup_name,
                    group_id=group_id,
                    user_uuid=user_id,
                    status=SessionStatus.RUNNING,
                    vfolder_mounts=[],
                )
            )
            await db_sess.flush()
            group = KernelGroupRow(session_id=session_id, role=KernelGroupRole(DEFAULT_ROLE))
            db_sess.add(group)
            await db_sess.flush()
            db_sess.add(
                KernelGroupVFolderMountRow(
                    kernel_group_id=group.id,
                    vfolder_id=vfolder_id,
                    vfsubpath=".",
                    mount_destination="/home/work/mnt",
                    mount_perm=MountPermission.READ_WRITE,
                )
            )
            db_sess.add(
                KernelRow(
                    id=kernel_id,
                    session_id=session_id,
                    kernel_group_id=group.id,
                    domain_name=domain_name,
                    group_id=group_id,
                    user_uuid=user_id,
                    scaling_group=sgroup_name,
                    resource_group_id=sgroup_id,
                    cluster_role=DEFAULT_ROLE,
                    status=kernel_status,
                    repl_in_port=0,
                    repl_out_port=0,
                    stdin_port=0,
                    stdout_port=0,
                )
            )
            await db_sess.flush()
        return kernel_id

    async def test_non_purgable_status_returns_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup,
            domain_name=test_domain.domain_name,
            user_id=test_user,
            status=VFolderOperationStatus.READY,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.succeeded == []
        assert len(result.failures) == 1
        assert isinstance(result.failures[0].exception, VFolderFilterStatusFailed)
        # Storage-status untouched: still READY.
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id) == VFolderOperationStatus.READY
        )

    async def test_force_purges_non_purgable_status(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup,
            domain_name=test_domain.domain_name,
            user_id=test_user,
            status=VFolderOperationStatus.READY,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id], force=True)

        assert result.failures == []
        assert [d.id for d in result.succeeded] == [vfolder_id]
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id)
            == VFolderOperationStatus.DELETE_ONGOING
        )

    async def test_mounted_by_live_session_returns_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        sgroup_id, sgroup_name = test_scaling_group
        await self._create_live_session_mounting(
            db_with_cleanup,
            vfolder_id=vfolder_id,
            quota_scope_id=f"user:{test_user}",
            domain_name=test_domain.domain_name,
            domain_id=await self._domain_id(db_with_cleanup, test_domain.domain_name),
            group_id=test_project_id,
            user_id=test_user,
            sgroup_id=sgroup_id,
            sgroup_name=sgroup_name,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.succeeded == []
        assert len(result.failures) == 1
        assert isinstance(result.failures[0].exception, VFolderDeletionNotAllowed)
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id)
            == VFolderOperationStatus.DELETE_PENDING
        )

    async def test_force_purges_mounted_vfolder(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        sgroup_id, sgroup_name = test_scaling_group
        await self._create_live_session_mounting(
            db_with_cleanup,
            vfolder_id=vfolder_id,
            quota_scope_id=f"user:{test_user}",
            domain_name=test_domain.domain_name,
            domain_id=await self._domain_id(db_with_cleanup, test_domain.domain_name),
            group_id=test_project_id,
            user_id=test_user,
            sgroup_id=sgroup_id,
            sgroup_name=sgroup_name,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id], force=True)

        assert result.failures == []
        assert [d.id for d in result.succeeded] == [vfolder_id]

    async def test_active_endpoint_reference_returns_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.succeeded == []
        assert len(result.failures) == 1
        assert isinstance(result.failures[0].exception, VFolderDeletionNotAllowed)
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id)
            == VFolderOperationStatus.DELETE_PENDING
        )

    async def test_destroyed_endpoint_reference_succeeds(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        # A destroyed endpoint no longer mounts the model — must not block purge.
        await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.DESTROYED,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.failures == []
        assert [d.id for d in result.succeeded] == [vfolder_id]

    async def test_force_purges_endpoint_referenced_vfolder(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id], force=True)

        assert result.failures == []
        assert [d.id for d in result.succeeded] == [vfolder_id]

    async def test_active_endpoint_extra_mount_returns_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        # vfolder referenced as an EXTRA mount (not the model) of an active endpoint.
        await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=None,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
            extra_mount_vfolder_ids=[vfolder_id],
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.succeeded == []
        assert len(result.failures) == 1
        assert isinstance(result.failures[0].exception, VFolderDeletionNotAllowed)
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id)
            == VFolderOperationStatus.DELETE_PENDING
        )

    @pytest.mark.parametrize("as_extra_mount", [False, True], ids=["model", "extra_mount"])
    async def test_past_revision_reference_succeeds(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
        as_extra_mount: bool,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=None if as_extra_mount else vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
            extra_mount_vfolder_ids=[vfolder_id] if as_extra_mount else None,
            revision_state="past",
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.failures == []
        assert [d.id for d in result.succeeded] == [vfolder_id]

    async def test_deploying_revision_reference_returns_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        endpoint = await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
            revision_state="deploying",
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.succeeded == []
        assert len(result.failures) == 1
        assert isinstance(result.failures[0].exception, VFolderDeletionNotAllowed)
        assert f"revision #1 (id: {endpoint.revision_id}, deploying)" in str(
            result.failures[0].exception
        )

    async def test_revision_of_drained_replica_group_succeeds(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
            replica_group_lifecycle=ReplicaGroupLifecycle.DRAINED,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.failures == []
        assert [d.id for d in result.succeeded] == [vfolder_id]

    async def test_in_use_error_names_deployment_and_revision(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        endpoint = await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        message = str(result.failures[0].exception)
        assert f"deployment '{endpoint.name}' (id: {endpoint.endpoint_id}" in message
        assert f"project: {test_project_id}" in message
        assert f"revision #1 (id: {endpoint.revision_id}, current)" in message

    async def test_in_use_error_shows_own_deployment_to_owner(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        endpoint = await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
        )
        owner = UserData(
            user_id=test_user,
            is_authorized=True,
            is_admin=False,
            is_superadmin=False,
            role=UserRole.USER,
            domain_name=test_domain.domain_name,
            domain_id=test_domain.domain_id,
        )

        with with_user_context(owner):
            result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        message = str(result.failures[0].exception)
        assert f"deployment '{endpoint.name}'" in message
        assert "you cannot see" not in message

    async def test_in_use_error_counts_deployment_the_viewer_cannot_see(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        endpoint = await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
        )
        stranger = UserData(
            user_id=uuid.uuid4(),
            is_authorized=True,
            is_admin=False,
            is_superadmin=False,
            role=UserRole.USER,
            domain_name=test_domain.domain_name,
            domain_id=test_domain.domain_id,
        )

        with with_user_context(stranger):
            result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        message = str(result.failures[0].exception)
        assert endpoint.name not in message
        assert "1 more you cannot see" in message

    async def test_purge_vfolder_in_use_error_names_deployment_and_revision(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        endpoint = await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
        )

        with pytest.raises(VFolderDeletionNotAllowed) as exc_info:
            await vfolder_repository.purge_vfolder(VFolderUUID(vfolder_id))

        assert f"revision #1 (id: {endpoint.revision_id}, current)" in str(exc_info.value)
        assert await self._vfolder_status(db_with_cleanup, vfolder_id) is not None

    async def test_purge_vfolder_with_past_revision_reference_succeeds(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
        test_image_id: uuid.UUID,
        test_runtime_variant_id: uuid.UUID,
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        _sgroup_id, sgroup_name = test_scaling_group
        await self._create_endpoint_with_model(
            db_with_cleanup,
            model_vfolder_id=vfolder_id,
            domain_name=test_domain.domain_name,
            project_id=test_project_id,
            user_id=test_user,
            sgroup_name=sgroup_name,
            image_id=test_image_id,
            runtime_variant_id=test_runtime_variant_id,
            lifecycle=EndpointLifecycle.READY,
            revision_state="past",
        )

        purged = await vfolder_repository.purge_vfolder(VFolderUUID(vfolder_id))

        assert purged.id == vfolder_id
        assert await self._vfolder_status(db_with_cleanup, vfolder_id) is None

    async def test_mounted_by_live_kernel_returns_failure(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        sgroup_id, sgroup_name = test_scaling_group
        await self._create_kernel_mounting(
            db_with_cleanup,
            vfolder_id=vfolder_id,
            quota_scope_id=f"user:{test_user}",
            domain_name=test_domain.domain_name,
            domain_id=await self._domain_id(db_with_cleanup, test_domain.domain_name),
            group_id=test_project_id,
            user_id=test_user,
            sgroup_id=sgroup_id,
            sgroup_name=sgroup_name,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.succeeded == []
        assert len(result.failures) == 1
        assert isinstance(result.failures[0].exception, VFolderDeletionNotAllowed)
        assert (
            await self._vfolder_status(db_with_cleanup, vfolder_id)
            == VFolderOperationStatus.DELETE_PENDING
        )

    async def test_mounted_by_errored_kernel_succeeds(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_project_id: uuid.UUID,
        test_scaling_group: tuple[uuid.UUID, str],
    ) -> None:
        vfolder_id = await self._create_vfolder(
            db_with_cleanup, domain_name=test_domain.domain_name, user_id=test_user
        )
        sgroup_id, sgroup_name = test_scaling_group
        await self._create_kernel_mounting(
            db_with_cleanup,
            vfolder_id=vfolder_id,
            quota_scope_id=f"user:{test_user}",
            domain_name=test_domain.domain_name,
            domain_id=await self._domain_id(db_with_cleanup, test_domain.domain_name),
            group_id=test_project_id,
            user_id=test_user,
            sgroup_id=sgroup_id,
            sgroup_name=sgroup_name,
            kernel_status=KernelStatus.ERROR,
        )

        result = await vfolder_repository.delete_vfolders_forever([vfolder_id])

        assert result.failures == []
        assert [d.id for d in result.succeeded] == [vfolder_id]


class TestVFolderRepositoryTrashAndRestore:
    """Tests for trash_vfolder() and restore_vfolders_from_trash()."""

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
                UserRow,
                KeyPairRow,
                ProjectRow,
                VFolderRow,
                ContainerRegistryRow,
                ImageRow,
                SessionRow,
                AgentRow,
                KernelRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def vfolder_repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> VfolderRepository:
        return VfolderRepository(
            db=db_with_cleanup, v2_ops_provider=ShareOpsProvider(db_with_cleanup)
        )

    @pytest.fixture
    async def ready_vfolder(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> uuid.UUID:
        """Create a READY vfolder in DB and return its ID."""
        domain_id = DomainID(uuid.uuid4())
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
        user_uuid = uuid.uuid4()
        policy_name = f"test-policy-{uuid.uuid4().hex[:8]}"
        vfolder_id = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    description="test",
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                )
            )
            db_sess.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                    max_session_count_per_model_session=5,
                    max_customized_image_count=3,
                )
            )
            await db_sess.flush()
            password_info = PasswordInfo(
                password="dummy",
                algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                rounds=600_000,
                salt_size=32,
            )
            db_sess.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"u-{user_uuid.hex[:8]}",
                    email=f"u-{user_uuid.hex[:8]}@test.local",
                    password=password_info,
                    need_password_change=False,
                    status=UserStatus.ACTIVE,
                    status_info="active",
                    domain_name=domain_name,
                    role=UserRole.USER,
                    resource_policy=policy_name,
                    domain_id=domain_id,
                )
            )
            await db_sess.flush()
            db_sess.add(
                VFolderRow(
                    id=vfolder_id,
                    name=f"test-vf-{vfolder_id.hex[:8]}",
                    host="local:volume1",
                    domain_name=domain_name,
                    quota_scope_id=f"user:{user_uuid}",
                    usage_mode=VFolderUsageMode.GENERAL,
                    default_mount_permission=VFolderMountPolicy.READ_WRITE,
                    max_files=0,
                    max_size=None,
                    num_files=0,
                    cur_size=0,
                    creator=f"u-{user_uuid.hex[:8]}@test.local",
                    unmanaged_path=None,
                    ownership_type=VFolderOwnershipType.USER,
                    user=user_uuid,
                    group=None,
                    cloneable=False,
                    status=VFolderOperationStatus.READY,
                )
            )
            await db_sess.flush()

        return vfolder_id

    # -- trash_vfolder --

    async def test_trash_vfolder_sets_delete_pending(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        ready_vfolder: uuid.UUID,
    ) -> None:
        updater = VFolderSoftDeleteUpdater(vfolder_id=VFolderUUID(ready_vfolder))
        result = await vfolder_repository.trash_vfolder(updater)

        assert result.id == ready_vfolder
        assert result.status == VFolderOperationStatus.DELETE_PENDING

    async def test_trash_vfolder_not_found(
        self,
        vfolder_repository: VfolderRepository,
    ) -> None:
        updater = VFolderSoftDeleteUpdater(vfolder_id=VFolderUUID(uuid.uuid4()))
        with pytest.raises(VFolderNotFound):
            await vfolder_repository.trash_vfolder(updater)

    # -- restore_vfolders_from_trash --

    async def test_restore_sets_ready(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        vfolder_repository: VfolderRepository,
        ready_vfolder: uuid.UUID,
    ) -> None:
        """Trash then restore -> status back to READY."""
        # First trash it
        updater = VFolderSoftDeleteUpdater(vfolder_id=VFolderUUID(ready_vfolder))
        trashed = await vfolder_repository.trash_vfolder(updater)
        assert trashed.status == VFolderOperationStatus.DELETE_PENDING

        # Now restore
        restored = await vfolder_repository.restore_vfolders_from_trash([ready_vfolder])
        assert len(restored) == 1
        assert restored[0].id == ready_vfolder
        assert restored[0].status == VFolderOperationStatus.READY

    async def test_restore_nonexistent_returns_empty(
        self,
        vfolder_repository: VfolderRepository,
    ) -> None:
        result = await vfolder_repository.restore_vfolders_from_trash([uuid.uuid4()])
        assert result == []


class TestVfolderRepositoryResourcePolicyReads:
    """The resource policy values the vfolder repository reads for a user or a project."""

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                VirtualEntityRow,
                EntityMembershipRow,
            ],
        ):
            yield database_connection

    async def _add_domain(self, db: ExtendedAsyncSAEngine) -> DomainFixtureData:
        domain = DomainFixtureData(
            domain_name=DomainName(f"test-domain-{uuid.uuid4().hex[:8]}"),
            domain_id=DomainID(uuid.uuid4()),
        )
        async with db.begin_session() as db_sess:
            db_sess.add(
                DomainRow(
                    id=domain.domain_id,
                    name=domain.domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                )
            )
        return domain

    @pytest.fixture
    async def test_domain(self, db_with_cleanup: ExtendedAsyncSAEngine) -> DomainFixtureData:
        return await self._add_domain(db_with_cleanup)

    @pytest.fixture
    async def other_domain(self, db_with_cleanup: ExtendedAsyncSAEngine) -> DomainFixtureData:
        return await self._add_domain(db_with_cleanup)

    @pytest.fixture
    async def test_user(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
    ) -> uuid.UUID:
        """A user under a policy allowing 7 folders and 3 GiB, running as uid 2000."""
        user_uuid = uuid.uuid4()
        policy_name = f"test-user-policy-{user_uuid.hex[:8]}"
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=7,
                    max_quota_scope_size=BinarySize.finite_from_str("3GiB"),
                    max_session_count_per_model_session=5,
                    max_customized_image_count=3,
                )
            )
            await db_sess.flush()
            db_sess.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"testuser-{user_uuid.hex[:8]}",
                    email=f"test-{user_uuid.hex[:8]}@example.com",
                    need_password_change=False,
                    status=UserStatus.ACTIVE,
                    domain_name=test_domain.domain_name,
                    domain_id=test_domain.domain_id,
                    role=UserRole.USER,
                    resource_policy=policy_name,
                    container_uid=2000,
                )
            )
        return user_uuid

    @pytest.fixture
    async def test_project(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
    ) -> ProjectRow:
        """A project under a policy allowing 4 folders and 2 GiB."""
        project_id = uuid.uuid4()
        policy_name = f"test-project-policy-{project_id.hex[:8]}"
        project = ProjectRow(
            id=project_id,
            name=f"test-project-{project_id.hex[:8]}",
            domain_name=test_domain.domain_name,
            is_active=True,
            total_resource_slots=ResourceSlot(),
            allowed_vfolder_hosts={},
            resource_policy=policy_name,
            type=ProjectType.MODEL_STORE,
        )
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=4,
                    max_quota_scope_size=BinarySize.finite_from_str("2GiB"),
                    max_network_count=3,
                )
            )
            await db_sess.flush()
            db_sess.add(project)
        return project

    @pytest.fixture
    def vfolder_repository(self, db_with_cleanup: ExtendedAsyncSAEngine) -> VfolderRepository:
        return VfolderRepository(
            db=db_with_cleanup, v2_ops_provider=ShareOpsProvider(db_with_cleanup)
        )

    async def test_a_project_reads_its_policy_max_vfolder_count(
        self,
        vfolder_repository: VfolderRepository,
        test_user: uuid.UUID,
        test_project: ProjectRow,
    ) -> None:
        count = await vfolder_repository.get_max_vfolder_count(test_user, test_project.id)

        assert count == 4

    async def test_a_user_reads_its_policy_max_vfolder_count(
        self,
        vfolder_repository: VfolderRepository,
        test_user: uuid.UUID,
    ) -> None:
        count = await vfolder_repository.get_max_vfolder_count(test_user, None)

        assert count == 7

    async def test_an_unknown_project_is_refused(
        self,
        vfolder_repository: VfolderRepository,
        test_user: uuid.UUID,
    ) -> None:
        with pytest.raises(ProjectNotFound):
            await vfolder_repository.get_max_vfolder_count(test_user, uuid.uuid4())

    async def test_an_unknown_user_is_refused(
        self,
        vfolder_repository: VfolderRepository,
    ) -> None:
        with pytest.raises(UserNotFound):
            await vfolder_repository.get_max_vfolder_count(uuid.uuid4(), None)

    @pytest.mark.parametrize("by_name", [True, False], ids=["by_name", "by_id"])
    async def test_project_resource_info_carries_its_policy_and_type(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
        test_project: ProjectRow,
        by_name: bool,
    ) -> None:
        reference: str | uuid.UUID = test_project.name if by_name else test_project.id

        info = await vfolder_repository.get_group_resource_info(reference, test_domain.domain_name)

        assert info is not None
        assert info.project_id == test_project.id
        assert info.max_vfolder_count == 4
        assert info.max_quota_scope_size == BinarySize.finite_from_str("2GiB")
        assert info.project_type == ProjectType.MODEL_STORE

    async def test_an_unknown_project_has_no_resource_info(
        self,
        vfolder_repository: VfolderRepository,
        test_domain: DomainFixtureData,
    ) -> None:
        info = await vfolder_repository.get_group_resource_info(
            uuid.uuid4(), test_domain.domain_name
        )

        assert info is None

    async def test_a_project_under_another_domain_has_no_resource_info(
        self,
        vfolder_repository: VfolderRepository,
        test_project: ProjectRow,
        other_domain: DomainFixtureData,
    ) -> None:
        info = await vfolder_repository.get_group_resource_info(
            test_project.id, other_domain.domain_name
        )

        assert info is None

    async def test_user_resource_info_carries_its_policy_and_container_uid(
        self,
        vfolder_repository: VfolderRepository,
        test_user: uuid.UUID,
    ) -> None:
        info = await vfolder_repository.get_user_resource_info(test_user)

        assert info == UserResourceInfo(
            max_quota_scope_size=BinarySize.finite_from_str("3GiB"),
            container_uid=2000,
        )

    async def test_an_unknown_user_has_no_resource_info(
        self,
        vfolder_repository: VfolderRepository,
    ) -> None:
        info = await vfolder_repository.get_user_resource_info(uuid.uuid4())

        assert info is None
