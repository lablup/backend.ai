"""
Tests for query_userinfo() and query_userinfo_from_session() in manager/utils.py.

These functions validate user/domain/group ownership when creating sessions.
They raise BackendAIError subclasses for invalid parameters (previously ValueError → 500).
"""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from dataclasses import dataclass
from uuid import UUID

import pytest
import sqlalchemy as sa

from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.project import ProjectEntityType
from ai.backend.common.data.entity.user import UserEntityType
from ai.backend.common.types import AccessKey, ResourceSlot
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.errors.auth import AccessKeyNotFound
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
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.user.row import UserRole, UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.entity_membership_cap import (
    EntityMembershipCapRow,
)
from ai.backend.manager.models.virtual_entity.entity_membership_field import (
    EntityMembershipFieldRow,
)
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.secret.types import SecretValue
from ai.backend.manager.utils import query_userinfo, query_userinfo_from_session
from ai.backend.testutils.db import TableOrORM, with_tables

ALL_ROWS: list[TableOrORM] = [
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
    VirtualEntityRow,
    EntityMembershipRow,
    EntityMembershipCapRow,
    EntityMembershipFieldRow,
    ScopeBindingRow,
    EntityLabelRow,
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
    KernelRow,
    ReplicaGroupRow,
    RoutingRow,
    ResourcePresetRow,
]


@dataclass
class SeedData:
    domain_name: str
    domain_id: DomainID
    group_id: UUID
    group_name: str
    user_uuid: UUID
    access_key: AccessKey
    kp_policy_name: str
    user_policy_name: str
    proj_policy_name: str


@dataclass
class ExtraUserData:
    user_uuid: UUID
    access_key: AccessKey


@dataclass
class OtherKeypairData:
    access_key: AccessKey
    resource_policy_name: str


async def _add_keypair(db: ExtendedAsyncSAEngine, user_uuid: UUID) -> OtherKeypairData:
    """Give the user another keypair, under a resource policy of its own."""
    access_key = AccessKey(f"AK{uuid.uuid4().hex[:16]}")
    policy_name = f"kp-policy-{uuid.uuid4().hex[:8]}"
    async with db.begin_session() as sess:
        sess.add(
            KeyPairResourcePolicyRow(
                name=policy_name,
                max_concurrent_sessions=5,
                max_concurrent_sftp_sessions=1,
                max_containers_per_session=5,
                idle_timeout=600,
            )
        )
        await sess.flush()
        sess.add(
            KeyPairRow(
                access_key=access_key,
                secret_key=SecretValue("secret"),
                user=user_uuid,
                is_active=True,
                resource_policy=policy_name,
            )
        )
        await sess.commit()
    return OtherKeypairData(access_key=access_key, resource_policy_name=policy_name)


@pytest.fixture
async def seed_user_other_keypair(db: ExtendedAsyncSAEngine, seed: SeedData) -> OtherKeypairData:
    return await _add_keypair(db, seed.user_uuid)


@pytest.fixture
async def another_user(db: ExtendedAsyncSAEngine, seed: SeedData) -> ExtraUserData:
    """A regular user in the same domain as seed."""
    other_uuid = uuid.uuid4()
    async with db.begin_session() as sess:
        sess.add(
            UserRow(
                uuid=other_uuid,
                username=f"other-{uuid.uuid4().hex[:8]}",
                email=f"other-{uuid.uuid4().hex[:8]}@test.io",
                domain_name=seed.domain_name,
                role=UserRole.USER,
                resource_policy=seed.user_policy_name,
                domain_id=seed.domain_id,
            )
        )
        await sess.commit()
    keypair = await _add_keypair(db, other_uuid)
    return ExtraUserData(user_uuid=other_uuid, access_key=keypair.access_key)


@pytest.fixture
async def superadmin(db: ExtendedAsyncSAEngine, seed: SeedData) -> AsyncGenerator[ExtraUserData]:
    """A superadmin in the same domain as seed."""
    admin_uuid = uuid.uuid4()
    admin_ak = AccessKey(f"AK{uuid.uuid4().hex[:16]}")
    async with db.begin_session() as sess:
        admin_email = f"admin-{uuid.uuid4().hex[:8]}@test.io"
        sess.add(
            UserRow(
                uuid=admin_uuid,
                username=f"admin-{uuid.uuid4().hex[:8]}",
                email=admin_email,
                domain_name=seed.domain_name,
                role=UserRole.SUPERADMIN,
                resource_policy=seed.user_policy_name,
                domain_id=seed.domain_id,
            )
        )
        await sess.flush()
        sess.add(
            KeyPairRow(
                access_key=admin_ak,
                secret_key=SecretValue("secret"),
                user=admin_uuid,
                is_active=True,
                resource_policy=seed.kp_policy_name,
            )
        )
        await sess.commit()
    yield ExtraUserData(user_uuid=admin_uuid, access_key=admin_ak)


@dataclass
class OtherDomainProject:
    domain_name: str
    project_id: UUID
    project_name: str


@pytest.fixture
async def other_domain_project(
    db: ExtendedAsyncSAEngine, seed: SeedData
) -> AsyncGenerator[OtherDomainProject]:
    """A project of another domain that neither the seed user nor the superadmin belongs to."""
    domain_name = f"other-domain-{uuid.uuid4().hex[:8]}"
    project = OtherDomainProject(
        domain_name=domain_name,
        project_id=uuid.uuid4(),
        project_name=f"other-project-{uuid.uuid4().hex[:8]}",
    )
    async with db.begin_session() as sess:
        sess.add(
            DomainRow(
                id=DomainID(uuid.uuid4()),
                name=domain_name,
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                allowed_docker_registries=[],
            )
        )
        await sess.flush()
        sess.add(
            ProjectRow(
                id=project.project_id,
                name=project.project_name,
                domain_name=domain_name,
                is_active=True,
                total_resource_slots=ResourceSlot(),
                resource_policy=seed.proj_policy_name,
            )
        )
        await sess.commit()
    yield project


# ---------------------------------------------------------------------------
# TestQueryUserinfo — SAConnection path
# ---------------------------------------------------------------------------


class TestQueryUserinfo:
    """Tests for query_userinfo() using SAConnection."""

    @pytest.fixture
    async def db(
        self, database_connection: ExtendedAsyncSAEngine
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(database_connection, ALL_ROWS):
            yield database_connection

    @pytest.fixture
    async def seed(self, db: ExtendedAsyncSAEngine) -> AsyncGenerator[SeedData]:
        """Create a normal user who is a member of a group."""
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
        domain_id = DomainID(uuid.uuid4())
        group_id = uuid.uuid4()
        group_name = f"test-group-{uuid.uuid4().hex[:8]}"
        user_uuid = uuid.uuid4()
        access_key = AccessKey(f"AK{uuid.uuid4().hex[:16]}")
        kp_policy = f"kp-policy-{uuid.uuid4().hex[:8]}"
        user_policy = f"user-policy-{uuid.uuid4().hex[:8]}"
        proj_policy = f"proj-policy-{uuid.uuid4().hex[:8]}"

        async with db.begin_session() as sess:
            sess.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                )
            )
            sess.add(
                UserResourcePolicyRow(
                    name=user_policy,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=10,
                )
            )
            sess.add(
                ProjectResourcePolicyRow(
                    name=proj_policy,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_network_count=10,
                )
            )
            sess.add(
                KeyPairResourcePolicyRow(
                    name=kp_policy,
                    max_concurrent_sessions=10,
                    max_concurrent_sftp_sessions=2,
                    max_containers_per_session=10,
                    idle_timeout=3600,
                )
            )
            await sess.flush()
            user_email = f"test-{uuid.uuid4().hex[:8]}@test.io"
            sess.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"user-{uuid.uuid4().hex[:8]}",
                    email=user_email,
                    domain_name=domain_name,
                    role=UserRole.USER,
                    resource_policy=user_policy,
                    domain_id=domain_id,
                )
            )
            await sess.flush()
            sess.add(
                KeyPairRow(
                    access_key=access_key,
                    secret_key=SecretValue("secret"),
                    user=user_uuid,
                    is_active=True,
                    resource_policy=kp_policy,
                )
            )
            sess.add(
                ProjectRow(
                    id=group_id,
                    name=group_name,
                    domain_name=domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    resource_policy=proj_policy,
                )
            )
            await sess.flush()
            # Membership read model: the project's virtual entity with the user
            # enrolled in it.
            project_ve_id = uuid.uuid4()
            user_ve_id = uuid.uuid4()
            sess.add_all([
                VirtualEntityRow(
                    id=project_ve_id,
                    entity_type=ProjectEntityType(),
                    entity_id=group_id,
                ),
                VirtualEntityRow(
                    id=user_ve_id,
                    entity_type=UserEntityType(),
                    entity_id=user_uuid,
                ),
            ])
            await sess.flush()
            sess.add_all([
                EntityMembershipRow(
                    virtual_entity_id=project_ve_id,
                    member_entity_id=user_ve_id,
                ),
                ScopeBindingRow(
                    virtual_entity_id=project_ve_id,
                    scope_entity_id=project_ve_id,
                ),
            ])
            await sess.commit()

        yield SeedData(
            domain_name=domain_name,
            domain_id=domain_id,
            group_id=group_id,
            group_name=group_name,
            user_uuid=user_uuid,
            access_key=access_key,
            kp_policy_name=kp_policy,
            user_policy_name=user_policy,
            proj_policy_name=proj_policy,
        )

    @pytest.fixture
    async def non_member_group(
        self, db: ExtendedAsyncSAEngine, seed: SeedData
    ) -> AsyncGenerator[str]:
        """A group in the same domain that the seed user is NOT a member of."""
        name = f"other-group-{uuid.uuid4().hex[:8]}"
        async with db.begin_session() as sess:
            sess.add(
                ProjectRow(
                    id=uuid.uuid4(),
                    name=name,
                    domain_name=seed.domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    resource_policy=seed.proj_policy_name,
                )
            )
            await sess.commit()
        yield name

    @pytest.fixture
    async def inactive_domain_user(
        self, db: ExtendedAsyncSAEngine, seed: SeedData
    ) -> AsyncGenerator[ExtraUserData]:
        """A user belonging to an inactive domain."""
        domain = f"inactive-{uuid.uuid4().hex[:8]}"
        domain_id = DomainID(uuid.uuid4())
        user_uuid = uuid.uuid4()
        ak = AccessKey(f"AK{uuid.uuid4().hex[:16]}")
        user_policy = f"inactive-up-{uuid.uuid4().hex[:8]}"

        async with db.begin_session() as sess:
            sess.add(
                DomainRow(
                    id=domain_id,
                    name=domain,
                    is_active=False,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                )
            )
            sess.add(
                UserResourcePolicyRow(
                    name=user_policy,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=10,
                )
            )
            await sess.flush()
            user_email = f"inactive-{uuid.uuid4().hex[:8]}@test.io"
            sess.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"inactive-{uuid.uuid4().hex[:8]}",
                    email=user_email,
                    domain_name=domain,
                    role=UserRole.USER,
                    resource_policy=user_policy,
                    domain_id=domain_id,
                )
            )
            await sess.flush()
            sess.add(
                KeyPairRow(
                    access_key=ak,
                    secret_key=SecretValue("secret"),
                    user=user_uuid,
                    is_active=True,
                    resource_policy=seed.kp_policy_name,
                )
            )
            await sess.commit()
        yield ExtraUserData(user_uuid=user_uuid, access_key=ak)

    # -- success cases --

    async def test_success_with_group_name(self, db: ExtendedAsyncSAEngine, seed: SeedData) -> None:
        async with db.begin() as conn:
            result = await query_userinfo(
                conn,
                seed.user_uuid,
                seed.access_key,
                UserRole.USER,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                seed.group_name,
            )
        assert result.owner_uuid == seed.user_uuid
        assert result.group_id == seed.group_id
        assert result.owner_role == UserRole.USER

    async def test_success_with_group_id(self, db: ExtendedAsyncSAEngine, seed: SeedData) -> None:
        async with db.begin() as conn:
            result = await query_userinfo(
                conn,
                seed.user_uuid,
                seed.access_key,
                UserRole.USER,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                seed.group_id,
            )
        assert result.group_id == seed.group_id

    async def test_superadmin_delegation_resolves_group(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
    ) -> None:
        """Superadmin creating session on behalf of user uses owner's role for group resolution."""
        async with db.begin() as conn:
            result = await query_userinfo(
                conn,
                superadmin.user_uuid,
                superadmin.access_key,
                UserRole.SUPERADMIN,
                seed.domain_name,
                None,
                seed.domain_name,
                seed.group_name,
                query_on_behalf_of=seed.access_key,
            )
        assert result.owner_uuid == seed.user_uuid
        assert result.group_id == seed.group_id

    async def test_own_other_keypair_resolves_as_own_session(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        seed_user_other_keypair: OtherKeypairData,
    ) -> None:
        """A regular user naming their own other keypair is not a delegation."""
        async with db.begin() as conn:
            result = await query_userinfo(
                conn,
                seed.user_uuid,
                seed.access_key,
                UserRole.USER,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                seed.group_name,
                query_on_behalf_of=seed_user_other_keypair.access_key,
            )
        assert result.owner_uuid == seed.user_uuid
        assert result.group_id == seed.group_id
        assert result.owner_role == UserRole.USER
        assert result.resource_policy["name"] == seed_user_other_keypair.resource_policy_name

    async def test_superadmin_own_session_by_project_id_without_membership(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        async with db.begin() as conn:
            result = await query_userinfo(
                conn,
                superadmin.user_uuid,
                superadmin.access_key,
                UserRole.SUPERADMIN,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                other_domain_project.project_id,
            )
        assert result.owner_uuid == superadmin.user_uuid
        assert result.group_id == other_domain_project.project_id
        assert result.domain_name == other_domain_project.domain_name

    async def test_superadmin_own_session_by_project_name_in_requested_domain(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        async with db.begin() as conn:
            result = await query_userinfo(
                conn,
                superadmin.user_uuid,
                superadmin.access_key,
                UserRole.SUPERADMIN,
                seed.domain_name,
                {"some": "policy"},
                other_domain_project.domain_name,
                other_domain_project.project_name,
            )
        assert result.group_id == other_domain_project.project_id
        assert result.domain_name == other_domain_project.domain_name

    async def test_superadmin_project_id_in_an_inactive_domain_is_rejected(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        async with db.begin_session() as sess:
            await sess.execute(
                sa.update(DomainRow)
                .where(DomainRow.name == other_domain_project.domain_name)
                .values(is_active=False)
            )
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    superadmin.user_uuid,
                    superadmin.access_key,
                    UserRole.SUPERADMIN,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    other_domain_project.project_id,
                )

    async def test_superadmin_project_name_outside_requested_domain_is_rejected(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    superadmin.user_uuid,
                    superadmin.access_key,
                    UserRole.SUPERADMIN,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    other_domain_project.project_name,
                )

    async def test_superadmin_own_other_keypair_by_project_id_without_membership(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        admin_other_keypair = await _add_keypair(db, superadmin.user_uuid)
        async with db.begin() as conn:
            result = await query_userinfo(
                conn,
                superadmin.user_uuid,
                superadmin.access_key,
                UserRole.SUPERADMIN,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                other_domain_project.project_id,
                query_on_behalf_of=admin_other_keypair.access_key,
            )
        assert result.owner_uuid == superadmin.user_uuid
        assert result.group_id == other_domain_project.project_id

    async def test_superadmin_delegating_to_user_requires_owner_membership(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    superadmin.user_uuid,
                    superadmin.access_key,
                    UserRole.SUPERADMIN,
                    seed.domain_name,
                    None,
                    seed.domain_name,
                    other_domain_project.project_id,
                    query_on_behalf_of=seed.access_key,
                )

    async def test_user_non_member_project_id_is_rejected(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    other_domain_project.project_id,
                )

    async def test_user_result_domain_is_owner_domain(
        self, db: ExtendedAsyncSAEngine, seed: SeedData
    ) -> None:
        async with db.begin() as conn:
            result = await query_userinfo(
                conn,
                seed.user_uuid,
                seed.access_key,
                UserRole.USER,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                seed.group_name,
            )
        assert result.domain_name == seed.domain_name

    async def test_regular_user_naming_another_users_keypair_is_rejected(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        another_user: ExtraUserData,
    ) -> None:
        with pytest.raises(RuntimeError, match="Only admins"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    seed.group_name,
                    query_on_behalf_of=another_user.access_key,
                )

    # -- error cases --

    async def test_invalid_group_raises_bad_request(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    "nonexistent-group",
                )

    async def test_non_member_group_raises_bad_request(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        non_member_group: str,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    non_member_group,
                )

    async def test_inactive_domain_raises_bad_request(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        inactive_domain_user: ExtraUserData,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid or inactive domain"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    inactive_domain_user.user_uuid,
                    inactive_domain_user.access_key,
                    UserRole.USER,
                    "inactive",  # will match the user's own domain
                    {"some": "policy"},
                    "inactive",
                    seed.group_name,
                )

    async def test_unknown_access_key_raises_not_found(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
    ) -> None:
        with pytest.raises(AccessKeyNotFound):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    None,
                    seed.domain_name,
                    seed.group_name,
                    query_on_behalf_of=AccessKey("BOGUS_KEY"),
                )

    async def test_domain_mismatch_raises_bad_request(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="domain"):
            async with db.begin() as conn:
                await query_userinfo(
                    conn,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    "wrong-domain",
                    seed.group_name,
                )


# ---------------------------------------------------------------------------
# TestQueryUserinfoFromSession — SASession path
# ---------------------------------------------------------------------------


class TestQueryUserinfoFromSession:
    """Tests for query_userinfo_from_session() using SASession."""

    @pytest.fixture
    async def db(
        self, database_connection: ExtendedAsyncSAEngine
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(database_connection, ALL_ROWS):
            yield database_connection

    @pytest.fixture
    async def seed(self, db: ExtendedAsyncSAEngine) -> AsyncGenerator[SeedData]:
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
        domain_id = DomainID(uuid.uuid4())
        group_id = uuid.uuid4()
        group_name = f"test-group-{uuid.uuid4().hex[:8]}"
        user_uuid = uuid.uuid4()
        access_key = AccessKey(f"AK{uuid.uuid4().hex[:16]}")
        kp_policy = f"kp-policy-{uuid.uuid4().hex[:8]}"
        user_policy = f"user-policy-{uuid.uuid4().hex[:8]}"
        proj_policy = f"proj-policy-{uuid.uuid4().hex[:8]}"

        async with db.begin_session() as sess:
            sess.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                )
            )
            sess.add(
                UserResourcePolicyRow(
                    name=user_policy,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=10,
                )
            )
            sess.add(
                ProjectResourcePolicyRow(
                    name=proj_policy,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_network_count=10,
                )
            )
            sess.add(
                KeyPairResourcePolicyRow(
                    name=kp_policy,
                    max_concurrent_sessions=10,
                    max_concurrent_sftp_sessions=2,
                    max_containers_per_session=10,
                    idle_timeout=3600,
                )
            )
            await sess.flush()
            user_email = f"test-{uuid.uuid4().hex[:8]}@test.io"
            sess.add(
                UserRow(
                    uuid=user_uuid,
                    username=f"user-{uuid.uuid4().hex[:8]}",
                    email=user_email,
                    domain_name=domain_name,
                    role=UserRole.USER,
                    resource_policy=user_policy,
                    domain_id=domain_id,
                )
            )
            await sess.flush()
            sess.add(
                KeyPairRow(
                    access_key=access_key,
                    secret_key=SecretValue("secret"),
                    user=user_uuid,
                    is_active=True,
                    resource_policy=kp_policy,
                )
            )
            sess.add(
                ProjectRow(
                    id=group_id,
                    name=group_name,
                    domain_name=domain_name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    resource_policy=proj_policy,
                )
            )
            await sess.flush()
            # Membership read model: the project's virtual entity with the user
            # enrolled in it.
            project_ve_id = uuid.uuid4()
            user_ve_id = uuid.uuid4()
            sess.add_all([
                VirtualEntityRow(
                    id=project_ve_id,
                    entity_type=ProjectEntityType(),
                    entity_id=group_id,
                ),
                VirtualEntityRow(
                    id=user_ve_id,
                    entity_type=UserEntityType(),
                    entity_id=user_uuid,
                ),
            ])
            await sess.flush()
            sess.add_all([
                EntityMembershipRow(
                    virtual_entity_id=project_ve_id,
                    member_entity_id=user_ve_id,
                ),
                ScopeBindingRow(
                    virtual_entity_id=project_ve_id,
                    scope_entity_id=project_ve_id,
                ),
            ])
            await sess.commit()

        yield SeedData(
            domain_name=domain_name,
            domain_id=domain_id,
            group_id=group_id,
            group_name=group_name,
            user_uuid=user_uuid,
            access_key=access_key,
            kp_policy_name=kp_policy,
            user_policy_name=user_policy,
            proj_policy_name=proj_policy,
        )

    async def test_success(self, db: ExtendedAsyncSAEngine, seed: SeedData) -> None:
        async with db.begin_session() as sess:
            result = await query_userinfo_from_session(
                sess,
                seed.user_uuid,
                seed.access_key,
                UserRole.USER,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                seed.group_name,
            )
        assert result.owner_uuid == seed.user_uuid
        assert result.group_id == seed.group_id

    async def test_own_other_keypair_resolves_as_own_session(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        seed_user_other_keypair: OtherKeypairData,
    ) -> None:
        """A regular user naming their own other keypair is not a delegation."""
        async with db.begin_session() as sess:
            result = await query_userinfo_from_session(
                sess,
                seed.user_uuid,
                seed.access_key,
                UserRole.USER,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                seed.group_name,
                query_on_behalf_of=seed_user_other_keypair.access_key,
            )
        assert result.owner_uuid == seed.user_uuid
        assert result.group_id == seed.group_id
        assert result.resource_policy["name"] == seed_user_other_keypair.resource_policy_name

    async def test_regular_user_naming_another_users_keypair_is_rejected(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        another_user: ExtraUserData,
    ) -> None:
        with pytest.raises(RuntimeError, match="Only admins"):
            async with db.begin_session() as sess:
                await query_userinfo_from_session(
                    sess,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    seed.group_name,
                    query_on_behalf_of=another_user.access_key,
                )

    async def test_invalid_group_raises_bad_request(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin_session() as sess:
                await query_userinfo_from_session(
                    sess,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    "nonexistent-group",
                )

    async def test_unknown_access_key_raises_not_found(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
    ) -> None:
        with pytest.raises(AccessKeyNotFound):
            async with db.begin_session() as sess:
                await query_userinfo_from_session(
                    sess,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    None,
                    seed.domain_name,
                    seed.group_name,
                    query_on_behalf_of=AccessKey("BOGUS_KEY"),
                )

    async def test_domain_mismatch_raises_bad_request(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="domain"):
            async with db.begin_session() as sess:
                await query_userinfo_from_session(
                    sess,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    "wrong-domain",
                    seed.group_name,
                )

    async def test_superadmin_own_session_by_project_id_without_membership(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        async with db.begin_session() as sess:
            result = await query_userinfo_from_session(
                sess,
                superadmin.user_uuid,
                superadmin.access_key,
                UserRole.SUPERADMIN,
                seed.domain_name,
                {"some": "policy"},
                seed.domain_name,
                other_domain_project.project_id,
            )
        assert result.group_id == other_domain_project.project_id
        assert result.domain_name == other_domain_project.domain_name

    async def test_user_non_member_project_id_is_rejected(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin_session() as sess:
                await query_userinfo_from_session(
                    sess,
                    seed.user_uuid,
                    seed.access_key,
                    UserRole.USER,
                    seed.domain_name,
                    {"some": "policy"},
                    seed.domain_name,
                    other_domain_project.project_id,
                )

    async def test_superadmin_delegating_to_user_requires_owner_membership(
        self,
        db: ExtendedAsyncSAEngine,
        seed: SeedData,
        superadmin: ExtraUserData,
        other_domain_project: OtherDomainProject,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="Invalid group"):
            async with db.begin_session() as sess:
                await query_userinfo_from_session(
                    sess,
                    superadmin.user_uuid,
                    superadmin.access_key,
                    UserRole.SUPERADMIN,
                    seed.domain_name,
                    None,
                    seed.domain_name,
                    other_domain_project.project_id,
                    query_on_behalf_of=seed.access_key,
                )
