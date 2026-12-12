"""A replica read carries its last transition time from the route history, and
``record_route_waits`` writes and clears the wait in ``error_data``."""

from __future__ import annotations

import uuid
from collections.abc import AsyncIterator
from dataclasses import dataclass
from datetime import UTC, datetime
from unittest.mock import AsyncMock
from uuid import UUID

import pytest

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.data.endpoint.types import EndpointLifecycle
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.common.types import ResourceSlot
from ai.backend.manager.data.deployment.route_error import (
    ReplicaMissingResourceData,
    ReplicaWaitData,
    RouteErrorData,
)
from ai.backend.manager.data.deployment.types import (
    ModelReplicaData,
    RouteHandlerCategory,
    RouteHealthStatus,
    RouteStatus,
    RouteSubStatus,
    RouteTrafficStatus,
)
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
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow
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
from ai.backend.manager.models.routing.queriers import (
    BulkModelReplicaQuerier,
    ModelReplicaQuerier,
)
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.routing.searchable_fields import ReplicaSearchableFields
from ai.backend.manager.models.routing.searchers import ModelReplicaSearcher
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.scheduling_history.row import RouteHistoryRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.testutils.db import TableOrORM, with_tables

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
    ContainerRegistryRow,
    ImageRow,
    VFolderRow,
    DeploymentPolicyRow,
    DeploymentAutoScalingPolicyRow,
    RuntimeVariantRow,
    DeploymentRevisionPresetRow,
    DeploymentRevisionRow,
    SessionRow,
    AgentRow,
    KernelRow,
    EndpointRow,
    ResourcePresetRow,
    ReplicaGroupRow,
    RoutingRow,
    RouteHistoryRow,
]

_CREATED_AT = datetime(2026, 12, 1, 9, 0, tzinfo=UTC)
_STARTED_AT = datetime(2026, 12, 1, 9, 1, tzinfo=UTC)
_WARMING_UP_AT = datetime(2026, 12, 1, 9, 2, tzinfo=UTC)
_HEALTH_CHECKED_AT = datetime(2026, 12, 1, 9, 3, tzinfo=UTC)


@dataclass(frozen=True)
class _Place:
    """The rows every route of the test sits in."""

    domain_name: str
    domain_id: DomainID
    resource_group: str
    resource_group_id: UUID
    user_id: UUID
    project_id: UUID
    endpoint_id: DeploymentID


@dataclass(frozen=True)
class _Seeded:
    warming_up_route_id: ReplicaID
    new_route_id: ReplicaID


@pytest.fixture
async def db_with_cleanup(
    database_connection: ExtendedAsyncSAEngine,
) -> AsyncIterator[ExtendedAsyncSAEngine]:
    async with with_tables(database_connection, _REQUIRED_TABLES):
        yield database_connection


@pytest.fixture
async def place(db_with_cleanup: ExtendedAsyncSAEngine) -> _Place:
    suffix = uuid.uuid4().hex[:8]
    domain_id = DomainID(uuid.uuid4())
    domain_name = f"d-{suffix}"
    resource_group = f"sg-{suffix}"
    resource_group_id = uuid.uuid4()
    user_id = uuid.uuid4()
    project_id = uuid.uuid4()
    endpoint_id = DeploymentID(uuid.uuid4())
    async with db_with_cleanup.begin_session() as db_sess:
        db_sess.add(DomainRow(id=domain_id, name=domain_name, total_resource_slots=ResourceSlot()))
        db_sess.add(
            ResourceGroupRow(
                id=resource_group_id,
                name=resource_group,
                driver="static",
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
            )
        )
        db_sess.add(
            UserResourcePolicyRow(
                name=f"up-{suffix}",
                max_vfolder_count=0,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=10,
            )
        )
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
            UserRow(
                uuid=user_id,
                email=f"{suffix}@test.com",
                username=f"u-{suffix}",
                password=PasswordInfo(
                    password="x",
                    algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                    rounds=1,
                    salt_size=16,
                ),
                domain_name=domain_name,
                resource_policy=f"up-{suffix}",
                role=UserRole.USER,
                status=UserStatus.ACTIVE,
                domain_id=domain_id,
            )
        )
        db_sess.add(
            ProjectRow(
                id=project_id,
                name=f"g-{suffix}",
                domain_name=domain_name,
                total_resource_slots=ResourceSlot(),
                resource_policy=f"pp-{suffix}",
            )
        )
        await db_sess.flush()
        db_sess.add(
            EndpointRow(
                id=endpoint_id,
                name=f"ep-{suffix}",
                created_user=user_id,
                session_owner=user_id,
                domain=domain_name,
                project=project_id,
                resource_group=resource_group,
                lifecycle_stage=EndpointLifecycle.CREATED,
                replicas=2,
            )
        )
    return _Place(
        domain_name=domain_name,
        domain_id=domain_id,
        resource_group=resource_group,
        resource_group_id=resource_group_id,
        user_id=user_id,
        project_id=project_id,
        endpoint_id=endpoint_id,
    )


def _route(place: _Place, route_id: ReplicaID, sub_status: RouteSubStatus) -> RoutingRow:
    return RoutingRow(
        id=route_id,
        endpoint=place.endpoint_id,
        session=None,
        session_owner=place.user_id,
        domain=place.domain_name,
        project=place.project_id,
        status=RouteStatus.PROVISIONING,
        sub_status=sub_status,
        health_status=RouteHealthStatus.NOT_CHECKED,
        traffic_status=RouteTrafficStatus.INACTIVE,
        traffic_ratio=1.0,
        revision=uuid.uuid4(),
        created_at=_CREATED_AT,
    )


def _history(
    place: _Place,
    route_id: ReplicaID,
    *,
    created_at: datetime,
    from_status: RouteStatus,
    to_status: RouteStatus,
    from_sub_status: RouteSubStatus | None,
    to_sub_status: RouteSubStatus | None,
) -> RouteHistoryRow:
    return RouteHistoryRow(
        route_id=route_id,
        deployment_id=place.endpoint_id,
        category=RouteHandlerCategory.LIFECYCLE,
        phase=f"phase-{created_at.minute}",
        from_status=from_status.value,
        to_status=to_status.value,
        from_sub_status=from_sub_status.value if from_sub_status else None,
        to_sub_status=to_sub_status.value if to_sub_status else None,
        result="SUCCESS",
        message="",
        attempts=1,
        created_at=created_at,
        updated_at=created_at,
    )


@pytest.fixture
async def seeded(db_with_cleanup: ExtendedAsyncSAEngine, place: _Place) -> _Seeded:
    """A warming-up route with two transitions and a later row that changed no status, and
    a new route with no history."""
    warming_up_route = ReplicaID(uuid.uuid4())
    new_route = ReplicaID(uuid.uuid4())
    async with db_with_cleanup.begin_session() as db_sess:
        db_sess.add(_route(place, warming_up_route, RouteSubStatus.WARMING_UP))
        db_sess.add(_route(place, new_route, RouteSubStatus.PENDING))
        await db_sess.flush()
        db_sess.add(
            _history(
                place,
                warming_up_route,
                created_at=_STARTED_AT,
                from_status=RouteStatus.PROVISIONING,
                to_status=RouteStatus.PROVISIONING,
                from_sub_status=RouteSubStatus.PENDING,
                to_sub_status=RouteSubStatus.STARTING,
            )
        )
        db_sess.add(
            _history(
                place,
                warming_up_route,
                created_at=_WARMING_UP_AT,
                from_status=RouteStatus.PROVISIONING,
                to_status=RouteStatus.PROVISIONING,
                from_sub_status=RouteSubStatus.STARTING,
                to_sub_status=RouteSubStatus.WARMING_UP,
            )
        )
        db_sess.add(
            _history(
                place,
                warming_up_route,
                created_at=_HEALTH_CHECKED_AT,
                from_status=RouteStatus.PROVISIONING,
                to_status=RouteStatus.PROVISIONING,
                from_sub_status=RouteSubStatus.WARMING_UP,
                to_sub_status=RouteSubStatus.WARMING_UP,
            )
        )
    return _Seeded(warming_up_route_id=warming_up_route, new_route_id=new_route)


@pytest.fixture
def ops_provider(db_with_cleanup: ExtendedAsyncSAEngine) -> ReconcileOpsProvider:
    return ReconcileOpsProvider(db_with_cleanup)


@pytest.fixture
def deployment_repository(
    db_with_cleanup: ExtendedAsyncSAEngine, ops_provider: ReconcileOpsProvider
) -> DeploymentRepository:
    return DeploymentRepository(
        db=db_with_cleanup,
        reconcile_ops_provider=ops_provider,
        storage_manager=AsyncMock(),
        valkey_stat=AsyncMock(),
        valkey_live=AsyncMock(),
        valkey_schedule=AsyncMock(),
        permission_check=AsyncMock(),
    )


async def _search_replicas(
    ops_provider: ReconcileOpsProvider, place: _Place
) -> dict[UUID, ModelReplicaData]:
    async with ops_provider.read_ops() as r:
        result = await r.search_in_global(
            ModelReplicaSearcher(
                pagination=NoPagination(),
                conditions=[
                    ReplicaSearchableFields.own.deployment_id.filter.in_(
                        UUIDInMatchSpec(values=[place.endpoint_id], negated=False)
                    )
                ],
            )
        )
    return {replica.id: replica for replica in result.items}


class TestReplicaLastTransitionAt:
    async def test_search_reads_the_last_status_change(
        self, ops_provider: ReconcileOpsProvider, place: _Place, seeded: _Seeded
    ) -> None:
        """A history row that changed neither status nor sub-status is not a transition."""
        replicas = await _search_replicas(ops_provider, place)

        warming_up = replicas[seeded.warming_up_route_id]
        assert warming_up.sub_status == RouteSubStatus.WARMING_UP
        assert warming_up.last_transition_at == _WARMING_UP_AT

    async def test_search_reads_creation_time_without_history(
        self, ops_provider: ReconcileOpsProvider, place: _Place, seeded: _Seeded
    ) -> None:
        replicas = await _search_replicas(ops_provider, place)

        assert replicas[seeded.new_route_id].last_transition_at == _CREATED_AT

    async def test_get_by_id_reads_the_last_status_change(
        self, ops_provider: ReconcileOpsProvider, seeded: _Seeded
    ) -> None:
        async with ops_provider.read_ops() as r:
            replica = await r.query_field_data(
                ModelReplicaQuerier(replica_id=seeded.warming_up_route_id)
            )

        assert replica is not None
        assert replica.last_transition_at == _WARMING_UP_AT

    async def test_bulk_get_reads_the_last_status_change(
        self, ops_provider: ReconcileOpsProvider, seeded: _Seeded
    ) -> None:
        async with ops_provider.read_ops() as r:
            replicas = await r.query_bulk_field_data(
                BulkModelReplicaQuerier(),
                [seeded.warming_up_route_id, seeded.new_route_id],
            )

        assert replicas[seeded.warming_up_route_id].last_transition_at == _WARMING_UP_AT
        assert replicas[seeded.new_route_id].last_transition_at == _CREATED_AT


class TestRecordRouteWaits:
    async def test_records_wait_on_the_named_route(
        self,
        deployment_repository: DeploymentRepository,
        ops_provider: ReconcileOpsProvider,
        place: _Place,
        seeded: _Seeded,
    ) -> None:
        wait = ReplicaWaitData(
            reason="No agent has enough resources",
            missing_resources=[
                ReplicaMissingResourceData(slot_name="cuda.shares", requested="2", available="1")
            ],
        )

        await deployment_repository.record_route_waits({seeded.new_route_id: wait})

        replicas = await _search_replicas(ops_provider, place)
        assert replicas[seeded.new_route_id].error == RouteErrorData(wait=wait)
        assert replicas[seeded.warming_up_route_id].error == RouteErrorData()

    async def test_none_clears_the_wait(
        self,
        deployment_repository: DeploymentRepository,
        ops_provider: ReconcileOpsProvider,
        place: _Place,
        seeded: _Seeded,
    ) -> None:
        await deployment_repository.record_route_waits({
            seeded.new_route_id: ReplicaWaitData(reason="waiting")
        })

        await deployment_repository.record_route_waits({seeded.new_route_id: None})

        replicas = await _search_replicas(ops_provider, place)
        assert replicas[seeded.new_route_id].error == RouteErrorData()
