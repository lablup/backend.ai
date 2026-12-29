"""Fixtures for scaling group service-direct integration tests.

These tests use real database connections because the scaling group has no REST
API v2 endpoints (only legacy GraphQL), so they cannot be tested via the client
SDK and cannot be placed in tests/component/.

This conftest overrides the guard fixtures in tests/unit/manager/services/conftest.py
to allow real database access in this specific subdirectory only.
"""

from __future__ import annotations

import secrets
import uuid
from collections.abc import AsyncIterator
from dataclasses import dataclass
from typing import Any
from unittest.mock import AsyncMock

import pytest
import sqlalchemy as sa
from sqlalchemy import text

from ai.backend.common.data.entity.domain import DomainEntityType, DomainID, DomainName
from ai.backend.common.data.entity.user import UserEntityType
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.types import DefaultForUnspecified, ResourceSlot, VFolderHostPermissionMap
from ai.backend.manager.data.permission.global_entity import GlobalEntityIDCache
from ai.backend.manager.data.user.types import UserStatus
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
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.permission.permission import PermissionRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.role_permission_preset.row import (
    RolePermissionPresetRow,
)
from ai.backend.manager.models.rbac_models.role_preset.row import RolePresetRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.resource_group.row import (
    ResourceGroupForDomainRow,
    ResourceGroupForKeypairsRow,
    ResourceGroupForProjectRow,
    ResourceGroupRow,
)
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.user.row import UserRow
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
from ai.backend.manager.repositories.db.engine import create_async_engine
from ai.backend.manager.repositories.global_entity.loader import GlobalEntityIDLoader
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.repositories.ops.v2.relation.provider import RelationOpsProvider
from ai.backend.manager.repositories.rbac.relation_repository import RbacRelationRepository
from ai.backend.manager.repositories.resource_group.repository import ResourceGroupRepository
from ai.backend.manager.secret.types import SecretValue
from ai.backend.manager.services.resource_group.service import ResourceGroupService
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.db_global import with_global_entities
from ai.backend.testutils.fixtures import DomainFixtureData


@dataclass
class KeypairFixtureData:
    access_key: str
    secret_key: str


@dataclass
class UserFixtureData:
    user_uuid: uuid.UUID
    keypair: KeypairFixtureData
    email: str


# ---------------------------------------------------------------------------
# Override guard fixtures from tests/unit/manager/services/conftest.py
# ---------------------------------------------------------------------------


@pytest.fixture
async def database_engine(test_database_url: str) -> AsyncIterator[ExtendedAsyncSAEngine]:
    """Real database engine for scaling group integration tests.

    Overrides the guard fixture in tests/unit/manager/services/conftest.py to
    allow real DB access for scaling group service-direct tests that cannot be
    tested via the client SDK.
    """
    engine = create_async_engine(
        test_database_url,
        pool_size=8,
        pool_pre_ping=False,
        max_overflow=64,
    )

    yield engine

    await engine.dispose()


@pytest.fixture
async def database_fixture(
    database_engine: ExtendedAsyncSAEngine,
) -> AsyncIterator[None]:
    """Create all tables needed by scaling group tests, truncate on teardown.

    Overrides the guard fixture in tests/unit/manager/services/conftest.py.

    The purge and RBAC scope paths issue whole-entity SELECTs (batch purgers,
    virtual-entity writes), so the real rows are created instead of minimal stub
    tables, mirroring the repository-level test fixture.
    """
    async with database_engine.begin() as conn:
        await conn.execute(text('CREATE EXTENSION IF NOT EXISTS "uuid-ossp"'))

    async with with_tables(
        database_engine,
        [
            # FK dependency order: parents before children
            DomainRow,
            ResourceGroupRow,
            RoleRow,
            UserRoleRow,
            PermissionRow,
            RolePresetRow,
            RolePermissionPresetRow,
            VirtualEntityRow,
            EntityMembershipRow,
            EntityMembershipCapRow,
            EntityMembershipFieldRow,
            ScopeBindingRow,
            EntityLabelRow,
            ResourceGroupForDomainRow,
            ResourceGroupForProjectRow,
            UserResourcePolicyRow,
            ProjectResourcePolicyRow,
            KeyPairResourcePolicyRow,
            UserRow,
            EntityShareRow,
            KeyPairRow,
            ResourceGroupForKeypairsRow,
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
            KernelRow,
            ReplicaGroupRow,
            RoutingRow,
            ResourcePresetRow,
        ],
    ):
        async with with_global_entities(database_engine):
            await GlobalEntityIDLoader(database_engine).load()
            try:
                yield
            finally:
                GlobalEntityIDCache.clear()


# ---------------------------------------------------------------------------
# Service / repository fixtures (moved from tests/component/resource_group/conftest.py)
# ---------------------------------------------------------------------------


@pytest.fixture
def rbac_relation_repository(database_engine: ExtendedAsyncSAEngine) -> RbacRelationRepository:
    """The relation writes the resource group's associations go through."""
    return RbacRelationRepository(RelationOpsProvider(database_engine))


@pytest.fixture
def resource_group_repository(database_engine: ExtendedAsyncSAEngine) -> ResourceGroupRepository:
    """Direct repository instance for association existence checks."""
    return ResourceGroupRepository(database_engine, V2DBOpsProvider(database_engine))


@pytest.fixture
def resource_group_service(database_engine: ExtendedAsyncSAEngine) -> ResourceGroupService:
    return ResourceGroupService(
        ResourceGroupRepository(database_engine, V2DBOpsProvider(database_engine)),
        AsyncMock(),
    )


# ---------------------------------------------------------------------------
# Seed-data fixtures (lightweight versions of component conftest fixtures)
# ---------------------------------------------------------------------------


@pytest.fixture
async def resource_policy_fixture(
    database_engine: ExtendedAsyncSAEngine,
    database_fixture: None,
) -> AsyncIterator[str]:
    """Insert keypair and user resource policies; yield shared policy name."""
    policy_name = f"policy-{secrets.token_hex(6)}"
    async with database_engine.begin() as conn:
        await conn.execute(
            sa.insert(KeyPairResourcePolicyRow.__table__).values(
                name=policy_name,
                default_for_unspecified=DefaultForUnspecified.UNLIMITED,
                total_resource_slots=ResourceSlot(),
                max_session_lifetime=0,
                max_concurrent_sessions=5,
                max_containers_per_session=1,
                idle_timeout=3600,
                allowed_vfolder_hosts=VFolderHostPermissionMap(),
            )
        )
        await conn.execute(
            sa.insert(UserResourcePolicyRow.__table__).values(
                name=policy_name,
                max_vfolder_count=0,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=3,
            )
        )
    yield policy_name
    # Cleanup handled by database_fixture TRUNCATE CASCADE


@pytest.fixture
async def domain_fixture(
    database_engine: ExtendedAsyncSAEngine,
    database_fixture: None,
) -> DomainFixtureData:
    """Insert a test domain and yield its identifiers."""
    async with database_engine.begin() as conn:
        result = await conn.execute(
            sa
            .insert(DomainRow.__table__)
            .values(
                name=f"domain-{secrets.token_hex(6)}",
                description="Test domain",
                is_active=True,
                total_resource_slots=ResourceSlot({}),
                allowed_vfolder_hosts=VFolderHostPermissionMap({}),
                allowed_docker_registries=[],
                dotfiles=b"",
                integration_id=None,
            )
            .returning(DomainRow.__table__.c.id, DomainRow.__table__.c.name)
        )
        row = result.one()
        await conn.execute(
            sa.insert(VirtualEntityRow.__table__).values(
                entity_type=DomainEntityType(), entity_id=row.id
            )
        )
    return DomainFixtureData(domain_name=DomainName(row.name), domain_id=DomainID(row.id))
    # Cleanup handled by database_fixture TRUNCATE CASCADE


@pytest.fixture
async def admin_user_fixture(
    database_engine: ExtendedAsyncSAEngine,
    domain_fixture: DomainFixtureData,
    resource_policy_fixture: str,
) -> AsyncIterator[Any]:
    """Insert an admin user and keypair; yield UserFixtureData."""
    unique_id = secrets.token_hex(4)
    email = f"admin-{unique_id}@test.local"
    user_uuid = uuid.uuid4()
    access_key = f"AKTEST{secrets.token_hex(7).upper()}"
    secret_key = secrets.token_hex(20)

    async with database_engine.begin() as conn:
        await conn.execute(
            sa.insert(UserRow.__table__).values(
                uuid=str(user_uuid),
                username=f"admin-{unique_id}",
                email=email,
                need_password_change=False,
                status=UserStatus.ACTIVE,
                domain_name=domain_fixture.domain_name,
                resource_policy=resource_policy_fixture,
                role=UserRole.SUPERADMIN,
                domain_id=sa
                .select(DomainRow.id)
                .where(DomainRow.name == domain_fixture.domain_name)
                .scalar_subquery(),
            )
        )
        await conn.execute(
            sa.insert(VirtualEntityRow.__table__).values(
                entity_type=UserEntityType(),
                entity_id=str(user_uuid),
            )
        )
        await conn.execute(
            sa.insert(KeyPairRow.__table__).values(
                access_key=access_key,
                secret_key=SecretValue(secret_key),
                is_active=True,
                resource_policy=resource_policy_fixture,
                rate_limit=30000,
                num_queries=0,
                is_admin=True,
                user=str(user_uuid),
            )
        )
    yield UserFixtureData(
        user_uuid=user_uuid,
        keypair=KeypairFixtureData(access_key=access_key, secret_key=secret_key),
        email=email,
    )
    # Cleanup handled by database_fixture TRUNCATE CASCADE


@pytest.fixture
async def regular_user_fixture(
    database_engine: ExtendedAsyncSAEngine,
    domain_fixture: DomainFixtureData,
    resource_policy_fixture: str,
) -> AsyncIterator[Any]:
    """Insert a regular user and keypair; yield UserFixtureData."""
    unique_id = secrets.token_hex(4)
    email = f"user-{unique_id}@test.local"
    user_uuid = uuid.uuid4()
    access_key = f"AKTEST{secrets.token_hex(7).upper()}"
    secret_key = secrets.token_hex(20)

    async with database_engine.begin() as conn:
        await conn.execute(
            sa.insert(UserRow.__table__).values(
                uuid=str(user_uuid),
                username=f"user-{unique_id}",
                email=email,
                need_password_change=False,
                status=UserStatus.ACTIVE,
                domain_name=domain_fixture.domain_name,
                resource_policy=resource_policy_fixture,
                role=UserRole.USER,
                domain_id=sa
                .select(DomainRow.id)
                .where(DomainRow.name == domain_fixture.domain_name)
                .scalar_subquery(),
            )
        )
        await conn.execute(
            sa.insert(VirtualEntityRow.__table__).values(
                entity_type=UserEntityType(),
                entity_id=str(user_uuid),
            )
        )
        await conn.execute(
            sa.insert(KeyPairRow.__table__).values(
                access_key=access_key,
                secret_key=SecretValue(secret_key),
                is_active=True,
                resource_policy=resource_policy_fixture,
                rate_limit=30000,
                num_queries=0,
                is_admin=False,
                user=str(user_uuid),
            )
        )
    yield UserFixtureData(
        user_uuid=user_uuid,
        keypair=KeypairFixtureData(access_key=access_key, secret_key=secret_key),
        email=email,
    )
    # Cleanup handled by database_fixture TRUNCATE CASCADE
