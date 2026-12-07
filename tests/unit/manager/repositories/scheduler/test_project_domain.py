"""``ScheduleDBSource.get_project_domain`` reads the domain of a project against a real database."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator

import pytest

from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.types import ResourceSlot
from ai.backend.manager.data.secret.types import KeyProviderType
from ai.backend.manager.errors.resource import ProjectNotFound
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
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.scheduler.db_source.db_source import ScheduleDBSource
from ai.backend.manager.secret.pool import KeyProviderPool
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


@pytest.fixture
async def db_with_cleanup(
    database_connection: ExtendedAsyncSAEngine,
) -> AsyncGenerator[ExtendedAsyncSAEngine]:
    async with with_tables(database_connection, ALL_ROWS):
        yield database_connection


@pytest.fixture
def db_source(db_with_cleanup: ExtendedAsyncSAEngine) -> ScheduleDBSource:
    return ScheduleDBSource(
        db_with_cleanup,
        ReconcileOpsProvider(db_with_cleanup),
        KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
    )


@pytest.fixture
async def project_in_domain(
    db_with_cleanup: ExtendedAsyncSAEngine,
) -> tuple[ProjectID, DomainID, DomainName]:
    """A project of a domain, and a second domain the project is not in."""
    domain_id = DomainID(uuid.uuid4())
    domain_name = DomainName(f"project-domain-{uuid.uuid4().hex[:8]}")
    policy_name = f"proj-policy-{uuid.uuid4().hex[:8]}"
    project_id = ProjectID(uuid.uuid4())
    async with db_with_cleanup.begin_session() as sess:
        for name in (domain_name, f"other-domain-{uuid.uuid4().hex[:8]}"):
            sess.add(
                DomainRow(
                    id=domain_id if name == domain_name else DomainID(uuid.uuid4()),
                    name=name,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                )
            )
        sess.add(
            ProjectResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=-1,
                max_network_count=10,
            )
        )
        await sess.flush()
        sess.add(
            ProjectRow(
                id=project_id,
                name=f"project-{uuid.uuid4().hex[:8]}",
                domain_name=domain_name,
                is_active=True,
                total_resource_slots=ResourceSlot(),
                resource_policy=policy_name,
            )
        )
        await sess.commit()
    return project_id, domain_id, domain_name


class TestGetProjectDomain:
    async def test_returns_the_domain_id_and_name_of_the_project(
        self,
        db_source: ScheduleDBSource,
        project_in_domain: tuple[ProjectID, DomainID, DomainName],
    ) -> None:
        project_id, domain_id, domain_name = project_in_domain

        assert await db_source.get_project_domain(project_id) == (domain_id, domain_name)

    async def test_an_unknown_project_is_not_found(self, db_source: ScheduleDBSource) -> None:
        with pytest.raises(ProjectNotFound):
            await db_source.get_project_domain(ProjectID(uuid.uuid4()))
