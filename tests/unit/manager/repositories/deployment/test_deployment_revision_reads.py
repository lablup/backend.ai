"""The revisions and the policy a deployment read fills in.

A revision whose row is missing leaves its id ``None``.
"""

from __future__ import annotations

import uuid
from collections.abc import AsyncIterator
from dataclasses import dataclass
from unittest.mock import AsyncMock

import pytest

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.config import DefaultModelDefinition
from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.data.endpoint.types import EndpointLifecycle
from ai.backend.common.data.entity.container_registry import ContainerRegistryID
from ai.backend.common.data.entity.deployment import DeploymentEntityType, DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.entity.replica_group import ReplicaGroupID
from ai.backend.common.data.entity.session_group import SessionGroupID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.filter_specs import UUIDEqualMatchSpec
from ai.backend.common.data.model_deployment.types import DeploymentStrategy, RouteStatus
from ai.backend.common.schema.deployment import IntOrPercent, ReplicaGroupRolloutSpec
from ai.backend.common.types import AutoScalingMetricSource, ClusterMode, ResourceSlot
from ai.backend.manager.data.deployment.types import DeploymentHandlerCategory, DeploymentInfo
from ai.backend.manager.data.image.types import ImageType
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.deployment_auto_scaling_policy.row import (
    DeploymentAutoScalingPolicyRow,
)
from ai.backend.manager.models.deployment_policy.row import DeploymentPolicyRow
from ai.backend.manager.models.deployment_revision.row import DeploymentRevisionRow
from ai.backend.manager.models.deployment_revision_preset.row import DeploymentRevisionPresetRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.row import EndpointAutoScalingRuleRow, EndpointRow
from ai.backend.manager.models.endpoint.scopes import ProjectDeploymentTarget
from ai.backend.manager.models.endpoint.searchable_fields import DeploymentSearchableFields
from ai.backend.manager.models.endpoint.searchers import DeploymentInfoSearcher, DeploymentSearcher
from ai.backend.manager.models.endpoint.updaters import DeploymentUpdater
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.prometheus_query_preset.row import PrometheusQueryPresetRow
from ai.backend.manager.models.prometheus_query_preset_category.row import (
    PrometheusQueryPresetCategoryRow,
)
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
from ai.backend.manager.models.resource_slot.row import (
    DeploymentRevisionResourceSlotRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.scheduling_history.row import DeploymentHistoryRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.models.specs.searcher import GlobalSearcher, ScopedSearcher
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.types import OptionalState
from ai.backend.testutils.db import TableOrORM, with_tables
from ai.backend.testutils.fixtures import DomainFixtureData
from ai.backend.testutils.virtual_entity import VirtualEntitySeeder

_REQUIRED_TABLES: list[TableOrORM] = [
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
    SessionRow,
    ContainerRegistryRow,
    ImageRow,
    ResourceSlotTypeRow,
    VFolderRow,
    DeploymentPolicyRow,
    DeploymentAutoScalingPolicyRow,
    RuntimeVariantRow,
    DeploymentRevisionPresetRow,
    DeploymentRevisionRow,
    DeploymentRevisionResourceSlotRow,
    EndpointRow,
    ReplicaGroupRow,
    PrometheusQueryPresetCategoryRow,
    PrometheusQueryPresetRow,
    EndpointAutoScalingRuleRow,
    DeploymentHistoryRow,
    RoutingRow,
    VirtualEntityRow,
    EntityMembershipRow,
    ScopeBindingRow,
]


@dataclass(frozen=True)
class SeededDeployment:
    endpoint_id: DeploymentID
    current_revision_id: DeploymentRevisionID
    deploying_revision_id: DeploymentRevisionID


@dataclass(frozen=True)
class DeploymentSeeder:
    db: ExtendedAsyncSAEngine
    domain_name: DomainName
    resource_group: str
    user_id: uuid.UUID
    project_id: uuid.UUID
    image_id: ImageID
    runtime_variant_id: uuid.UUID

    async def seed(self, *, deploying_revision_exists: bool) -> SeededDeployment:
        """An endpoint whose primary group serves one revision while another deploys.

        With ``deploying_revision_exists=False`` the deploying id names no revision row.
        """
        endpoint_id = DeploymentID(uuid.uuid4())
        group_id = ReplicaGroupID(uuid.uuid4())
        current_id = DeploymentRevisionID(uuid.uuid4())
        deploying_id = DeploymentRevisionID(uuid.uuid4())
        async with self.db.begin_session() as db_sess:
            endpoint = EndpointRow(
                id=endpoint_id,
                name=f"ep-{uuid.uuid4().hex[:8]}",
                created_user=self.user_id,
                session_owner=self.user_id,
                domain=self.domain_name,
                project=self.project_id,
                resource_group=self.resource_group,
                url="http://test.example.com",
                open_to_public=False,
                lifecycle_stage=EndpointLifecycle.READY,
                deploying_revision_id=deploying_id,
            )
            db_sess.add(endpoint)
            await db_sess.flush()
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=SessionGroupID(uuid.uuid4()),
                    id=group_id,
                    deployment_id=endpoint_id,
                    current_revision_id=current_id,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            endpoint.primary_replica_group_id = group_id
            db_sess.add(
                DeploymentPolicyRow(endpoint=endpoint_id, strategy=DeploymentStrategy.ROLLING)
            )
            revision_ids = [current_id, deploying_id] if deploying_revision_exists else [current_id]
            for number, revision_id in enumerate(revision_ids, start=1):
                db_sess.add(
                    DeploymentRevisionRow(
                        id=revision_id,
                        endpoint=endpoint_id,
                        revision_number=number,
                        image=self.image_id,
                        model=None,
                        model_mount_destination="/models",
                        resource_group=self.resource_group,
                        resource_opts={},
                        cluster_mode=ClusterMode.SINGLE_NODE.name,
                        cluster_size=1,
                        runtime_variant_id=self.runtime_variant_id,
                        environ={},
                        extra_mounts=[],
                    )
                )
        return SeededDeployment(
            endpoint_id=endpoint_id,
            current_revision_id=current_id,
            deploying_revision_id=deploying_id,
        )

    async def seed_replicas(self, endpoint_id: DeploymentID, count: int) -> list[uuid.UUID]:
        """``count`` route rows serving ``endpoint_id``; their ids, in insertion order."""
        replica_ids = [ReplicaID(uuid.uuid4()) for _ in range(count)]
        async with self.db.begin_session() as db_sess:
            for replica_id in replica_ids:
                db_sess.add(
                    RoutingRow(
                        id=replica_id,
                        endpoint=endpoint_id,
                        session_owner=UserID(self.user_id),
                        domain=self.domain_name,
                        project=ProjectID(self.project_id),
                        traffic_ratio=1.0,
                        revision=DeploymentRevisionID(uuid.uuid4()),
                    )
                )
        return list(replica_ids)


@pytest.fixture
async def db_with_cleanup(
    database_connection: ExtendedAsyncSAEngine,
) -> AsyncIterator[ExtendedAsyncSAEngine]:
    async with with_tables(database_connection, _REQUIRED_TABLES):
        yield database_connection


@pytest.fixture
async def domain_fixture(db_with_cleanup: ExtendedAsyncSAEngine) -> DomainFixtureData:
    domain_id = DomainID(uuid.uuid4())
    name = f"d-{uuid.uuid4().hex[:8]}"
    async with db_with_cleanup.begin_session() as db_sess:
        db_sess.add(DomainRow(id=domain_id, name=name, total_resource_slots=ResourceSlot()))
    return DomainFixtureData(domain_name=DomainName(name), domain_id=domain_id)


@pytest.fixture
async def resource_group_name(db_with_cleanup: ExtendedAsyncSAEngine) -> str:
    name = f"sg-{uuid.uuid4().hex[:8]}"
    async with db_with_cleanup.begin_session() as db_sess:
        db_sess.add(
            ResourceGroupRow(
                name=name,
                driver="static",
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
            )
        )
    return name


@pytest.fixture
async def user_id(
    db_with_cleanup: ExtendedAsyncSAEngine,
    domain_fixture: DomainFixtureData,
) -> uuid.UUID:
    suffix = uuid.uuid4().hex[:8]
    user_uuid = uuid.uuid4()
    async with db_with_cleanup.begin_session() as db_sess:
        db_sess.add(
            UserResourcePolicyRow(
                name=f"up-{suffix}",
                max_vfolder_count=0,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=10,
            )
        )
        await db_sess.flush()
        db_sess.add(
            UserRow(
                uuid=user_uuid,
                email=f"{suffix}@test.com",
                username=f"u-{suffix}",
                password=PasswordInfo(
                    password="x",
                    algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                    rounds=1,
                    salt_size=16,
                ),
                domain_id=domain_fixture.domain_id,
                domain_name=domain_fixture.domain_name,
                resource_policy=f"up-{suffix}",
                role=UserRole.USER,
                status=UserStatus.ACTIVE,
            )
        )
    return user_uuid


@pytest.fixture
async def project_id(
    db_with_cleanup: ExtendedAsyncSAEngine,
    domain_fixture: DomainFixtureData,
) -> uuid.UUID:
    suffix = uuid.uuid4().hex[:8]
    project_uuid = uuid.uuid4()
    async with db_with_cleanup.begin_session() as db_sess:
        db_sess.add(
            ProjectResourcePolicyRow(
                name=f"pp-{suffix}",
                max_vfolder_count=0,
                max_quota_scope_size=-1,
                max_network_count=3,
            )
        )
        await db_sess.flush()
        db_sess.add(
            ProjectRow(
                id=project_uuid,
                name=f"g-{suffix}",
                domain_name=domain_fixture.domain_name,
                total_resource_slots=ResourceSlot(),
                resource_policy=f"pp-{suffix}",
            )
        )
    return project_uuid


@pytest.fixture
async def image_id(db_with_cleanup: ExtendedAsyncSAEngine) -> ImageID:
    suffix = uuid.uuid4().hex[:8]
    registry_uuid = uuid.uuid4()
    img_uuid = ImageID(uuid.uuid4())
    async with db_with_cleanup.begin_session() as db_sess:
        db_sess.add(
            ContainerRegistryRow(
                id=ContainerRegistryID(registry_uuid),
                url="https://test-registry.example.com",
                registry_name=f"reg-{suffix}",
                type=ContainerRegistryType.DOCKER,
                project=None,
                is_global=True,
            )
        )
        await db_sess.flush()
        image = ImageRow(
            name=f"reg-{suffix}/img:latest",
            project=None,
            architecture="x86_64",
            registry_id=registry_uuid,
            is_local=False,
            registry=f"reg-{suffix}",
            image="img",
            tag="latest",
            config_digest="sha256:" + "a" * 64,
            size_bytes=1_000_000,
            type=ImageType.COMPUTE,
            accelerators=None,
            labels={},
            resources={"cpu": {"min": "1"}, "mem": {"min": "1073741824"}},
        )
        image.id = img_uuid
        db_sess.add(image)
    return img_uuid


@pytest.fixture
async def runtime_variant_id(db_with_cleanup: ExtendedAsyncSAEngine) -> uuid.UUID:
    rv_uuid = uuid.uuid4()
    async with db_with_cleanup.begin_session() as db_sess:
        db_sess.add(
            RuntimeVariantRow(
                id=rv_uuid,
                name=f"rv-{uuid.uuid4().hex[:8]}",
                description="test",
                default_model_definition=DefaultModelDefinition(),
            )
        )
    return rv_uuid


@pytest.fixture
def seeder(
    db_with_cleanup: ExtendedAsyncSAEngine,
    domain_fixture: DomainFixtureData,
    resource_group_name: str,
    user_id: uuid.UUID,
    project_id: uuid.UUID,
    image_id: ImageID,
    runtime_variant_id: uuid.UUID,
) -> DeploymentSeeder:
    return DeploymentSeeder(
        db=db_with_cleanup,
        domain_name=domain_fixture.domain_name,
        resource_group=resource_group_name,
        user_id=user_id,
        project_id=project_id,
        image_id=image_id,
        runtime_variant_id=runtime_variant_id,
    )


@pytest.fixture
def deployment_repository(db_with_cleanup: ExtendedAsyncSAEngine) -> DeploymentRepository:
    return DeploymentRepository(
        db=db_with_cleanup,
        reconcile_ops_provider=ReconcileOpsProvider(db_with_cleanup),
        storage_manager=AsyncMock(),
        valkey_stat=AsyncMock(),
        valkey_live=AsyncMock(),
        valkey_schedule=AsyncMock(),
        permission_check=AsyncMock(),
    )


class TestSearchLegacyEndpoints:
    async def _search(
        self, repository: DeploymentRepository, endpoint_id: DeploymentID
    ) -> DeploymentInfo:
        result = await repository.search_legacy_endpoints(
            DeploymentInfoSearcher(
                pagination=NoPagination(),
                conditions=[
                    DeploymentSearchableFields.own.entity_id.filter.equals(
                        UUIDEqualMatchSpec(value=endpoint_id, negated=False)
                    )
                ],
            )
        )
        (info,) = result.items
        return info

    async def test_fills_the_revisions_and_the_policy(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)

        info = await self._search(deployment_repository, seeded.endpoint_id)

        assert info.current_revision is not None
        assert info.current_revision.id == seeded.current_revision_id
        assert info.deploying_revision is not None
        assert info.deploying_revision.id == seeded.deploying_revision_id
        assert info.policy is not None
        assert info.policy.strategy == DeploymentStrategy.ROLLING

    async def test_drops_the_id_of_a_missing_revision(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=False)

        info = await self._search(deployment_repository, seeded.endpoint_id)

        assert info.deploying_revision_id is None
        assert info.deploying_revision is None

    async def test_fills_the_replica_ids(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)
        replica_ids = await seeder.seed_replicas(seeded.endpoint_id, count=3)

        info = await self._search(deployment_repository, seeded.endpoint_id)

        assert set(info.replica_ids or []) == set(replica_ids)

    async def test_excludes_a_terminated_route(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)
        replica_ids = await seeder.seed_replicas(seeded.endpoint_id, count=2)
        terminated_id = ReplicaID(uuid.uuid4())
        async with seeder.db.begin_session() as db_sess:
            db_sess.add(
                RoutingRow(
                    id=terminated_id,
                    endpoint=seeded.endpoint_id,
                    session_owner=UserID(seeder.user_id),
                    domain=seeder.domain_name,
                    project=ProjectID(seeder.project_id),
                    traffic_ratio=1.0,
                    revision=DeploymentRevisionID(uuid.uuid4()),
                    status=RouteStatus.TERMINATED,
                )
            )

        info = await self._search(deployment_repository, seeded.endpoint_id)

        assert set(info.replica_ids or []) == set(replica_ids)


class TestScopedSearchDeployments:
    @pytest.fixture
    async def seeded_in_project(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        seeder: DeploymentSeeder,
        project_id: uuid.UUID,
    ) -> SeededDeployment:
        """A seeded deployment created in the project, as the project scope reads it."""
        seeded = await seeder.seed(deploying_revision_exists=True)
        async with db_with_cleanup.begin_session() as db_sess:
            await VirtualEntitySeeder().create_in(
                db_sess,
                DeploymentEntityType(),
                seeded.endpoint_id,
                [(ProjectEntityType(), project_id)],
            )
        return seeded

    async def test_fills_the_policy(
        self,
        deployment_repository: DeploymentRepository,
        seeded_in_project: SeededDeployment,
        project_id: uuid.UUID,
    ) -> None:
        seeded = seeded_in_project

        result = await deployment_repository.scoped_search_deployments(
            ScopedSearcher(
                scopes=[ProjectDeploymentTarget(project_id=ProjectID(project_id))],
                used_by=[],
                searcher=DeploymentSearcher(pagination=NoPagination()),
            )
        )

        (item,) = result.items
        assert item.id == seeded.endpoint_id
        assert item.policy is not None
        assert item.policy.strategy == DeploymentStrategy.ROLLING

    async def test_fills_the_replica_ids(
        self,
        deployment_repository: DeploymentRepository,
        seeded_in_project: SeededDeployment,
        seeder: DeploymentSeeder,
        project_id: uuid.UUID,
    ) -> None:
        seeded = seeded_in_project
        replica_ids = await seeder.seed_replicas(seeded.endpoint_id, count=2)

        result = await deployment_repository.scoped_search_deployments(
            ScopedSearcher(
                scopes=[ProjectDeploymentTarget(project_id=ProjectID(project_id))],
                used_by=[],
                searcher=DeploymentSearcher(pagination=NoPagination()),
            )
        )

        (item,) = result.items
        assert set(item.replica_state.replica_ids) == set(replica_ids)


class TestGlobalSearchDeployments:
    async def test_fills_the_policy(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)

        result = await deployment_repository.global_search_deployments(
            GlobalSearcher(used_by=[], searcher=DeploymentSearcher(pagination=NoPagination()))
        )

        (item,) = result.items
        assert item.id == seeded.endpoint_id
        assert item.policy is not None
        assert item.policy.strategy == DeploymentStrategy.ROLLING

    async def test_fills_the_replica_ids(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)
        replica_ids = await seeder.seed_replicas(seeded.endpoint_id, count=2)

        result = await deployment_repository.global_search_deployments(
            GlobalSearcher(used_by=[], searcher=DeploymentSearcher(pagination=NoPagination()))
        )

        (item,) = result.items
        assert set(item.replica_state.replica_ids) == set(replica_ids)


class TestSearchDeploymentsWithLastHistory:
    async def test_fills_the_revisions_and_the_policy(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)

        (deployment,) = await deployment_repository.search_deployments_with_last_history(
            searcher=DeploymentInfoSearcher(
                pagination=NoPagination(),
                conditions=[
                    DeploymentSearchableFields.own.entity_id.filter.equals(
                        UUIDEqualMatchSpec(value=seeded.endpoint_id, negated=False)
                    )
                ],
            ),
            category=DeploymentHandlerCategory.LIFECYCLE,
        )

        info = deployment.deployment_info
        assert info.current_revision is not None
        assert info.current_revision.id == seeded.current_revision_id
        assert info.deploying_revision is not None
        assert info.deploying_revision.id == seeded.deploying_revision_id
        assert info.policy is not None
        assert info.policy.strategy == DeploymentStrategy.ROLLING


class TestGetDeploymentsByIds:
    async def test_fills_the_revisions_and_the_policy(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)

        (info,) = await deployment_repository.get_deployments_by_ids({seeded.endpoint_id})

        assert info.current_revision is not None
        assert info.current_revision.id == seeded.current_revision_id
        assert info.deploying_revision is not None
        assert info.deploying_revision.id == seeded.deploying_revision_id
        assert info.policy is not None
        assert info.policy.strategy == DeploymentStrategy.ROLLING

    async def test_drops_the_id_of_a_missing_revision(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=False)

        (info,) = await deployment_repository.get_deployments_by_ids({seeded.endpoint_id})

        assert info.deploying_revision_id is None
        assert info.deploying_revision is None

    async def test_fills_each_deployment_with_its_own_revisions_and_policy(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        first = await seeder.seed(deploying_revision_exists=True)
        second = await seeder.seed(deploying_revision_exists=True)

        infos = await deployment_repository.get_deployments_by_ids({
            first.endpoint_id,
            second.endpoint_id,
        })

        infos_by_id = {info.id: info for info in infos}
        assert set(infos_by_id) == {first.endpoint_id, second.endpoint_id}
        for seeded in (first, second):
            info = infos_by_id[seeded.endpoint_id]
            assert info.current_revision is not None
            assert info.current_revision.id == seeded.current_revision_id
            assert info.deploying_revision is not None
            assert info.deploying_revision.id == seeded.deploying_revision_id
            assert info.policy is not None
            assert info.policy.endpoint == seeded.endpoint_id


class TestGetEndpointInfo:
    async def test_fills_the_revisions_and_the_policy(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)

        info = await deployment_repository.get_endpoint_info(seeded.endpoint_id)

        assert info.current_revision is not None
        assert info.current_revision.id == seeded.current_revision_id
        assert info.deploying_revision is not None
        assert info.deploying_revision.id == seeded.deploying_revision_id
        assert info.policy is not None
        assert info.policy.strategy == DeploymentStrategy.ROLLING

    async def test_fills_the_replica_ids(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)
        replica_ids = await seeder.seed_replicas(seeded.endpoint_id, count=3)

        info = await deployment_repository.get_endpoint_info(seeded.endpoint_id)

        assert set(info.replica_ids or []) == set(replica_ids)


class TestGetModifiedEndpoint:
    async def test_applies_the_update_and_fills_the_revisions_and_the_policy(
        self, deployment_repository: DeploymentRepository, seeder: DeploymentSeeder
    ) -> None:
        seeded = await seeder.seed(deploying_revision_exists=True)

        info = await deployment_repository.get_modified_endpoint(
            seeded.endpoint_id,
            DeploymentUpdater(
                deployment_id=seeded.endpoint_id, name=OptionalState.update("renamed")
            ),
        )

        assert info.metadata.name == "renamed"
        assert info.current_revision is not None
        assert info.current_revision.id == seeded.current_revision_id
        assert info.deploying_revision is not None
        assert info.deploying_revision.id == seeded.deploying_revision_id
        assert info.policy is not None


class TestGetEndpointsWithAutoscalingRules:
    @pytest.fixture
    async def deployment_with_a_rule(
        self, db_with_cleanup: ExtendedAsyncSAEngine, seeder: DeploymentSeeder
    ) -> SeededDeployment:
        seeded = await seeder.seed(deploying_revision_exists=True)
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                EndpointAutoScalingRuleRow(
                    endpoint=seeded.endpoint_id,
                    metric_source=AutoScalingMetricSource.KERNEL,
                    metric_name="cpu_util",
                    step_size=1,
                    cooldown_seconds=300,
                )
            )
        return seeded

    async def test_fills_the_revisions_and_the_policy(
        self,
        deployment_repository: DeploymentRepository,
        deployment_with_a_rule: SeededDeployment,
    ) -> None:
        (item,) = await deployment_repository.get_endpoints_with_autoscaling_rules()

        assert item.deployment_info.current_revision is not None
        assert (
            item.deployment_info.current_revision.id == deployment_with_a_rule.current_revision_id
        )
        assert item.deployment_info.deploying_revision is not None
        assert (
            item.deployment_info.deploying_revision.id
            == deployment_with_a_rule.deploying_revision_id
        )
        assert item.deployment_info.policy is not None
