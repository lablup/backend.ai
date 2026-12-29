"""DB-backed tests for ReplicaGroupRepository search/update."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from datetime import UTC, datetime, timedelta
from unittest.mock import MagicMock

import pytest
import sqlalchemy as sa
import sqlalchemy.exc
from sqlalchemy.ext.asyncio import AsyncSession as SASession

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.data.endpoint.types import EndpointLifecycle
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.project import ProjectEntityType
from ai.backend.common.data.entity.replica_group import ReplicaGroupID
from ai.backend.common.data.entity.session_group import SessionGroupID
from ai.backend.common.data.entity.user import UserEntityType
from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.common.schema.deployment import (
    IntOrPercent,
    ReplicaGroupRolloutSpec,
    TargetGroupSpec,
)
from ai.backend.common.types import BinarySize, ResourceSlot
from ai.backend.manager.data.deployment.types import (
    ReplicaGroupData,
    ReplicaGroupHandlerCategory,
    ReplicaGroupLifecycle,
    ReplicaGroupScalingStatus,
    RouteHealthStatus,
    RouteStatus,
    RouteSubStatus,
    RouteTrafficStatus,
)
from ai.backend.manager.data.session.types import SchedulingResult
from ai.backend.manager.data.session_group.types import (
    SessionGroupPlacementDirection,
    SessionGroupPlacementEnforcement,
)
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.entity_label.row import EntityLabelRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.replica_group.searchable_fields import (
    ReplicaGroupSearchableFields,
)
from ai.backend.manager.models.replica_group.updaters import (
    ReplicaGroupDeployUpdater,
    ReplicaGroupLifecycleUpdater,
    ReplicaGroupScalingUpdater,
)
from ai.backend.manager.models.replica_group_history.creators import (
    ReplicaGroupHistoryCreator,
)
from ai.backend.manager.models.replica_group_history.row import ReplicaGroupHistoryRow
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session_group.row import SessionGroupRow
from ai.backend.manager.models.specs.updater import GuardedDataUpdater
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
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.ops.v2.replica_group.provider import ReplicaGroupOpsProvider
from ai.backend.manager.repositories.replica_group.repository import ReplicaGroupRepository
from ai.backend.manager.repositories.replica_group.types import (
    GroupRolloutSetup,
    GroupRouteDrainInstruction,
    ReplicaGroupLifecycleReconcileApply,
    ReplicaGroupReconcileTransition,
    ReplicaGroupScalingReconcileApply,
)
from ai.backend.manager.types import OptionalState
from ai.backend.manager.views.replica_group import (
    ReplicaGroupAutoscaleReconcileView,
    ReplicaGroupServingView,
)
from ai.backend.testutils.db import with_tables


def _running_route(
    endpoint_row: EndpointRow,
    group_id: ReplicaGroupID,
    revision_id: DeploymentRevisionID,
    *,
    route_id: uuid.UUID,
    health_status: RouteHealthStatus,
    created_at: datetime,
) -> RoutingRow:
    return RoutingRow(
        id=route_id,
        endpoint=endpoint_row.id,
        session=None,
        session_owner=endpoint_row.session_owner,
        domain=endpoint_row.domain,
        project=endpoint_row.project,
        traffic_ratio=1.0,
        revision=revision_id,
        replica_group_id=group_id,
        status=RouteStatus.RUNNING,
        traffic_status=RouteTrafficStatus.ACTIVE,
        health_status=health_status,
        created_at=created_at,
    )


def _provisioning_route(
    endpoint_row: EndpointRow,
    group_id: ReplicaGroupID,
    revision_id: DeploymentRevisionID,
    *,
    route_id: uuid.UUID,
    created_at: datetime,
) -> RoutingRow:
    return RoutingRow(
        id=route_id,
        endpoint=endpoint_row.id,
        session=None,
        session_owner=endpoint_row.session_owner,
        domain=endpoint_row.domain,
        project=endpoint_row.project,
        traffic_ratio=1.0,
        revision=revision_id,
        replica_group_id=group_id,
        status=RouteStatus.PROVISIONING,
        traffic_status=RouteTrafficStatus.INACTIVE,
        health_status=RouteHealthStatus.NOT_CHECKED,
        created_at=created_at,
    )


async def _create_session_group(db_sess: SASession, deployment_id: DeploymentID) -> SessionGroupID:
    """Create the placement group a replica group owns, as ``create_endpoint`` does."""
    endpoint = (
        await db_sess.execute(sa.select(EndpointRow).where(EndpointRow.id == deployment_id))
    ).scalar_one()
    domain_id = (
        await db_sess.execute(sa.select(DomainRow.id).where(DomainRow.name == endpoint.domain))
    ).scalar_one()
    row = SessionGroupRow(
        domain_id=domain_id,
        project_id=endpoint.project,
        owner_user_id=endpoint.session_owner,
        placement_direction=SessionGroupPlacementDirection.SPREAD,
        placement_enforcement=SessionGroupPlacementEnforcement.PREFERRED,
    )
    db_sess.add(row)
    await db_sess.flush()
    return row.id


def _password_info(password: str) -> PasswordInfo:
    return PasswordInfo(
        password=password,
        algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
        rounds=100_000,
        salt_size=32,
    )


@pytest.fixture
async def db_with_cleanup(
    database_connection: ExtendedAsyncSAEngine,
) -> AsyncGenerator[ExtendedAsyncSAEngine]:
    async with with_tables(
        database_connection,
        [
            VirtualEntityRow,
            EntityMembershipRow,
            EntityMembershipCapRow,
            EntityMembershipFieldRow,
            ScopeBindingRow,
            EntityLabelRow,
            DomainRow,
            ResourceGroupRow,
            ResourcePresetRow,
            UserResourcePolicyRow,
            ProjectResourcePolicyRow,
            KeyPairResourcePolicyRow,
            RoleRow,
            UserRoleRow,
            UserRow,
            ProjectRow,
            EndpointRow,
            SessionGroupRow,
            ReplicaGroupRow,
            ReplicaGroupHistoryRow,
            SessionRow,
            RoutingRow,
        ],
    ):
        yield database_connection


@pytest.fixture
async def test_endpoint_id(
    db_with_cleanup: ExtendedAsyncSAEngine,
) -> DeploymentID:
    domain_id = DomainID(uuid.uuid4())
    domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
    sgroup_name = f"test-sgroup-{uuid.uuid4().hex[:8]}"
    user_policy_name = f"test-user-policy-{uuid.uuid4().hex[:8]}"
    project_policy_name = f"test-proj-policy-{uuid.uuid4().hex[:8]}"
    user_uuid = uuid.uuid4()
    group_id = uuid.uuid4()
    endpoint_id = DeploymentID(uuid.uuid4())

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
        db_sess.add(
            ResourceGroupRow(
                name=sgroup_name,
                description="Test scaling group",
                is_active=True,
                driver="static",
                driver_opts={},
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
            )
        )
        db_sess.add(
            UserResourcePolicyRow(
                name=user_policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                max_session_count_per_model_session=5,
                max_customized_image_count=3,
            )
        )
        db_sess.add(
            ProjectResourcePolicyRow(
                name=project_policy_name,
                max_vfolder_count=10,
                max_quota_scope_size=int(BinarySize.from_str("100GiB")),
                max_network_count=5,
            )
        )
        await db_sess.flush()
        db_sess.add(
            UserRow(
                uuid=user_uuid,
                username=f"testuser-{user_uuid.hex[:8]}",
                email=f"test-{user_uuid.hex[:8]}@example.com",
                password=_password_info("test_password"),
                need_password_change=False,
                status=UserStatus.ACTIVE,
                status_info="active",
                domain_name=domain_name,
                role=UserRole.USER,
                resource_policy=user_policy_name,
                domain_id=domain_id,
            )
        )
        db_sess.add(
            ProjectRow(
                id=group_id,
                name=f"test-group-{uuid.uuid4().hex[:8]}",
                domain_name=domain_name,
                resource_policy=project_policy_name,
            )
        )
        await db_sess.flush()
        # A session group joins its project and its owner, which must be in the
        # graph first.
        db_sess.add(VirtualEntityRow(entity_type=ProjectEntityType(), entity_id=group_id))
        db_sess.add(VirtualEntityRow(entity_type=UserEntityType(), entity_id=user_uuid))
        await db_sess.flush()
        db_sess.add(
            EndpointRow(
                id=endpoint_id,
                name=f"test-endpoint-{uuid.uuid4().hex[:8]}",
                created_user=user_uuid,
                session_owner=user_uuid,
                domain=domain_name,
                project=group_id,
                resource_group=sgroup_name,
                desired_replicas=1,
                url=f"http://test-{uuid.uuid4().hex[:8]}.example.com",
                open_to_public=False,
                lifecycle_stage=EndpointLifecycle.CREATED,
            )
        )
        await db_sess.commit()

    return endpoint_id


@pytest.fixture
def replica_group_repository(
    db_with_cleanup: ExtendedAsyncSAEngine,
) -> ReplicaGroupRepository:
    return ReplicaGroupRepository(ReplicaGroupOpsProvider(db_with_cleanup))


class TestReplicaGroupRepository:
    @pytest.fixture
    async def two_group_ids(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_endpoint_id: DeploymentID,
    ) -> tuple[ReplicaGroupID, ReplicaGroupID]:
        first = ReplicaGroupID(uuid.uuid4())
        second = ReplicaGroupID(uuid.uuid4())
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                    id=first,
                    deployment_id=test_endpoint_id,
                    desired_current_replica_count=1,
                    desired_target_replica_count=0,
                    lifecycle=ReplicaGroupLifecycle.ROLLING,
                    scaling_status=ReplicaGroupScalingStatus.SCALING,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                    id=second,
                    deployment_id=test_endpoint_id,
                    desired_current_replica_count=2,
                    desired_target_replica_count=0,
                    lifecycle=ReplicaGroupLifecycle.STABLE,
                    scaling_status=ReplicaGroupScalingStatus.STABLE,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            await db_sess.commit()
        return first, second

    async def test_setup_target_groups_gives_a_fresh_group_its_placement_group(
        self,
        replica_group_repository: ReplicaGroupRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_endpoint_id: DeploymentID,
    ) -> None:
        setup = GroupRolloutSetup(
            deployment_id=test_endpoint_id,
            target_revision_id=DeploymentRevisionID(uuid.uuid4()),
            spec=TargetGroupSpec(
                use_primary_group=False,
                rollout=ReplicaGroupRolloutSpec(
                    max_surge=IntOrPercent(count=1),
                    max_unavailable=IntOrPercent(count=0),
                ),
            ),
            desired_target_replica_count=2,
        )

        updated = await replica_group_repository.setup_target_groups([setup])

        assert updated == {test_endpoint_id}
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            session_group = (
                await db_sess.execute(
                    sa
                    .select(SessionGroupRow)
                    .join(
                        ReplicaGroupRow,
                        ReplicaGroupRow.session_group_id == SessionGroupRow.id,
                    )
                    .where(ReplicaGroupRow.deployment_id == test_endpoint_id)
                )
            ).scalar_one()

        assert session_group.placement_direction is SessionGroupPlacementDirection.SPREAD
        assert session_group.placement_enforcement is SessionGroupPlacementEnforcement.PREFERRED

    async def test_setup_target_groups_refreshes_the_reused_primary_group_rollout(
        self,
        replica_group_repository: ReplicaGroupRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_endpoint_id: DeploymentID,
    ) -> None:
        primary_group_id = ReplicaGroupID(uuid.uuid4())
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                    id=primary_group_id,
                    deployment_id=test_endpoint_id,
                    desired_current_replica_count=1,
                    desired_target_replica_count=0,
                    lifecycle=ReplicaGroupLifecycle.STABLE,
                    scaling_status=ReplicaGroupScalingStatus.STABLE,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            await db_sess.flush()
            await db_sess.execute(
                sa
                .update(EndpointRow)
                .where(EndpointRow.id == test_endpoint_id)
                .values(primary_replica_group_id=primary_group_id)
            )
        target_revision_id = DeploymentRevisionID(uuid.uuid4())
        upserted_rollout = ReplicaGroupRolloutSpec(
            max_surge=IntOrPercent(count=0),
            max_unavailable=IntOrPercent(count=1),
        )
        setup = GroupRolloutSetup(
            deployment_id=test_endpoint_id,
            target_revision_id=target_revision_id,
            spec=TargetGroupSpec(use_primary_group=True, rollout=upserted_rollout),
            desired_target_replica_count=1,
        )

        updated = await replica_group_repository.setup_target_groups([setup])

        assert updated == {test_endpoint_id}
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            groups = (
                (
                    await db_sess.execute(
                        sa.select(ReplicaGroupRow).where(
                            ReplicaGroupRow.deployment_id == test_endpoint_id
                        )
                    )
                )
                .scalars()
                .all()
            )
        assert [group.id for group in groups] == [primary_group_id]
        assert groups[0].rollout == upserted_rollout
        assert groups[0].target_revision_id == target_revision_id
        assert groups[0].lifecycle is ReplicaGroupLifecycle.ROLLING

    async def test_search_deploy_scheduling_views_filters_by_lifecycle(
        self,
        replica_group_repository: ReplicaGroupRepository,
        two_group_ids: tuple[ReplicaGroupID, ReplicaGroupID],
    ) -> None:
        rolling_group_id, _ = two_group_ids
        conditions = [
            ReplicaGroupSearchableFields.own.lifecycle.filter.in_([ReplicaGroupLifecycle.ROLLING])
        ]

        result = await replica_group_repository.search_deploy_scheduling_views(conditions)

        assert len(result) == 1
        assert result[0].group_id == rolling_group_id
        assert result[0].lifecycle is ReplicaGroupLifecycle.ROLLING

    async def test_search_scaling_scheduling_views_filters_by_scaling_status(
        self,
        replica_group_repository: ReplicaGroupRepository,
        two_group_ids: tuple[ReplicaGroupID, ReplicaGroupID],
    ) -> None:
        resource_group_id, _ = two_group_ids
        conditions = [
            ReplicaGroupSearchableFields.own.scaling_status.filter.in_([
                ReplicaGroupScalingStatus.SCALING
            ])
        ]

        result = await replica_group_repository.search_scaling_scheduling_views(conditions)

        assert len(result) == 1
        assert result[0].group_id == resource_group_id
        assert result[0].desired_current_replica_count == 1
        assert result[0].scaling_status is ReplicaGroupScalingStatus.SCALING

    async def test_apply_writes_applies_per_id_deploy_values(
        self,
        replica_group_repository: ReplicaGroupRepository,
        two_group_ids: tuple[ReplicaGroupID, ReplicaGroupID],
    ) -> None:
        first_id, second_id = two_group_ids
        updaters: list[GuardedDataUpdater[ReplicaGroupRow, ReplicaGroupData]] = [
            ReplicaGroupDeployUpdater(
                replica_group_id=first_id,
                lifecycle=OptionalState.update(ReplicaGroupLifecycle.DRAINING),
            ),
            ReplicaGroupDeployUpdater(
                replica_group_id=second_id,
                lifecycle=OptionalState.update(ReplicaGroupLifecycle.DRAINED),
            ),
        ]

        result = await replica_group_repository.apply_writes(
            group_updaters=updaters, endpoint_updaters=[]
        )

        assert result.updated_group_ids == {first_id, second_id}

        conditions = [
            ReplicaGroupSearchableFields.own.field_id.filter.in_(
                UUIDInMatchSpec(values=[first_id, second_id], negated=False)
            )
        ]
        groups = await replica_group_repository.search_deploy_scheduling_views(conditions)
        lifecycle_by_id = {group.group_id: group.lifecycle for group in groups}
        assert lifecycle_by_id[first_id] is ReplicaGroupLifecycle.DRAINING
        assert lifecycle_by_id[second_id] is ReplicaGroupLifecycle.DRAINED

    async def test_fetch_autoscale_reconcile_views_counts_live_and_serving_routes(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        group_id = ReplicaGroupID(uuid.uuid4())
        current_revision_id = DeploymentRevisionID(uuid.uuid4())
        other_revision_id = DeploymentRevisionID(uuid.uuid4())
        route_specs = [
            (current_revision_id, RouteStatus.RUNNING, RouteTrafficStatus.ACTIVE),
            (current_revision_id, RouteStatus.RUNNING, RouteTrafficStatus.ACTIVE),
            (current_revision_id, RouteStatus.PROVISIONING, RouteTrafficStatus.INACTIVE),
            (current_revision_id, RouteStatus.RUNNING, RouteTrafficStatus.INACTIVE),
            (current_revision_id, RouteStatus.TERMINATED, RouteTrafficStatus.INACTIVE),
            (other_revision_id, RouteStatus.RUNNING, RouteTrafficStatus.ACTIVE),
        ]
        async with db_with_cleanup.begin_session() as db_sess:
            endpoint_row = (
                await db_sess.execute(
                    sa.select(EndpointRow).where(EndpointRow.id == test_endpoint_id)
                )
            ).scalar_one()
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                    id=group_id,
                    deployment_id=test_endpoint_id,
                    current_revision_id=current_revision_id,
                    desired_current_replica_count=3,
                    desired_target_replica_count=0,
                    lifecycle=ReplicaGroupLifecycle.STABLE,
                    scaling_status=ReplicaGroupScalingStatus.STABLE,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            for revision_id, route_status, route_traffic_status in route_specs:
                db_sess.add(
                    RoutingRow(
                        id=uuid.uuid4(),
                        endpoint=test_endpoint_id,
                        session=None,
                        session_owner=endpoint_row.session_owner,
                        domain=endpoint_row.domain,
                        project=endpoint_row.project,
                        traffic_ratio=1.0,
                        revision=revision_id,
                        replica_group_id=group_id,
                        status=route_status,
                        traffic_status=route_traffic_status,
                    )
                )
            await db_sess.commit()

        conditions = [
            ReplicaGroupSearchableFields.own.field_id.filter.in_(
                UUIDInMatchSpec(values=[group_id], negated=False)
            )
        ]
        fetch = await replica_group_repository.fetch_autoscale_reconcile_views(
            conditions, ReplicaGroupHandlerCategory.LIFECYCLE
        )

        assert len(fetch.views) == 1
        view = fetch.views[0]
        assert view.group_id == group_id
        assert view.desired_current_replica_count == 3
        assert view.deployment_desired_replica_count == 1
        # live = PROVISIONING or (RUNNING & ACTIVE); RUNNING+INACTIVE and TERMINATED are
        # excluded, and so are routes of revisions other than the group's current one.
        assert view.current_live_replica_count == 3
        assert view.current_serving_replica_count == 2

    async def test_search_serving_views_counts_the_serving_routes_of_each_revision(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        group_id = ReplicaGroupID(uuid.uuid4())
        current_revision_id = DeploymentRevisionID(uuid.uuid4())
        target_revision_id = DeploymentRevisionID(uuid.uuid4())
        created_at = datetime.now(UTC)
        async with db_with_cleanup.begin_session() as db_sess:
            endpoint_row = (
                await db_sess.execute(
                    sa.select(EndpointRow).where(EndpointRow.id == test_endpoint_id)
                )
            ).scalar_one()
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                    id=group_id,
                    deployment_id=test_endpoint_id,
                    current_revision_id=current_revision_id,
                    target_revision_id=target_revision_id,
                    desired_current_replica_count=1,
                    desired_target_replica_count=3,
                    lifecycle=ReplicaGroupLifecycle.ROLLING,
                    scaling_status=ReplicaGroupScalingStatus.SCALING,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            for revision_id in (current_revision_id, target_revision_id, target_revision_id):
                db_sess.add(
                    _running_route(
                        endpoint_row,
                        group_id,
                        revision_id,
                        route_id=uuid.uuid4(),
                        health_status=RouteHealthStatus.HEALTHY,
                        created_at=created_at,
                    )
                )
            db_sess.add(
                _provisioning_route(
                    endpoint_row,
                    group_id,
                    target_revision_id,
                    route_id=uuid.uuid4(),
                    created_at=created_at,
                )
            )
            await db_sess.commit()

        views = await replica_group_repository.search_serving_views([
            ReplicaGroupSearchableFields.own.field_id.filter.in_(
                UUIDInMatchSpec(values=[group_id], negated=False)
            )
        ])

        assert views == [
            ReplicaGroupServingView(
                group_id=group_id,
                deployment_id=test_endpoint_id,
                current_revision_id=current_revision_id,
                target_revision_id=target_revision_id,
                current_serving_replica_count=1,
                # The route still provisioning is live, not serving.
                target_serving_replica_count=2,
            )
        ]

    async def test_search_serving_views_counts_zero_for_a_revision_the_group_does_not_hold(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        # An initial rollout holds only a target revision, a converged group only a current one.
        rolling_group_id = ReplicaGroupID(uuid.uuid4())
        converged_group_id = ReplicaGroupID(uuid.uuid4())
        rolling_revision_id = DeploymentRevisionID(uuid.uuid4())
        converged_revision_id = DeploymentRevisionID(uuid.uuid4())
        unheld_revision_id = DeploymentRevisionID(uuid.uuid4())
        created_at = datetime.now(UTC)
        async with db_with_cleanup.begin_session() as db_sess:
            endpoint_row = (
                await db_sess.execute(
                    sa.select(EndpointRow).where(EndpointRow.id == test_endpoint_id)
                )
            ).scalar_one()
            for group_id, current_revision_id, target_revision_id, lifecycle in (
                (rolling_group_id, None, rolling_revision_id, ReplicaGroupLifecycle.ROLLING),
                (converged_group_id, converged_revision_id, None, ReplicaGroupLifecycle.STABLE),
            ):
                db_sess.add(
                    ReplicaGroupRow(
                        session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                        id=group_id,
                        deployment_id=test_endpoint_id,
                        current_revision_id=current_revision_id,
                        target_revision_id=target_revision_id,
                        desired_current_replica_count=2,
                        desired_target_replica_count=0,
                        lifecycle=lifecycle,
                        scaling_status=ReplicaGroupScalingStatus.SCALING,
                        rollout=ReplicaGroupRolloutSpec(
                            max_surge=IntOrPercent(count=1),
                            max_unavailable=IntOrPercent(count=0),
                        ),
                    )
                )
            for group_id, revision_id in (
                (rolling_group_id, rolling_revision_id),
                (converged_group_id, converged_revision_id),
                (converged_group_id, converged_revision_id),
                (rolling_group_id, unheld_revision_id),
                (converged_group_id, unheld_revision_id),
            ):
                db_sess.add(
                    _running_route(
                        endpoint_row,
                        group_id,
                        revision_id,
                        route_id=uuid.uuid4(),
                        health_status=RouteHealthStatus.HEALTHY,
                        created_at=created_at,
                    )
                )
            await db_sess.commit()

        views = await replica_group_repository.search_serving_views([
            ReplicaGroupSearchableFields.own.field_id.filter.in_(
                UUIDInMatchSpec(values=[rolling_group_id, converged_group_id], negated=False)
            )
        ])

        assert {view.group_id: view for view in views} == {
            rolling_group_id: ReplicaGroupServingView(
                group_id=rolling_group_id,
                deployment_id=test_endpoint_id,
                current_revision_id=None,
                target_revision_id=rolling_revision_id,
                current_serving_replica_count=0,
                target_serving_replica_count=1,
            ),
            converged_group_id: ReplicaGroupServingView(
                group_id=converged_group_id,
                deployment_id=test_endpoint_id,
                current_revision_id=converged_revision_id,
                target_revision_id=None,
                current_serving_replica_count=2,
                target_serving_replica_count=0,
            ),
        }

    async def test_apply_writes_applies_per_id_scaling_values(
        self,
        replica_group_repository: ReplicaGroupRepository,
        two_group_ids: tuple[ReplicaGroupID, ReplicaGroupID],
    ) -> None:
        first_id, second_id = two_group_ids
        updaters: list[GuardedDataUpdater[ReplicaGroupRow, ReplicaGroupData]] = [
            ReplicaGroupScalingUpdater(
                replica_group_id=first_id,
                desired_current_replica_count=OptionalState.update(5),
            ),
            ReplicaGroupScalingUpdater(
                replica_group_id=second_id,
                desired_current_replica_count=OptionalState.update(7),
            ),
        ]

        result = await replica_group_repository.apply_writes(
            group_updaters=updaters, endpoint_updaters=[]
        )

        assert result.updated_group_ids == {first_id, second_id}

        conditions = [
            ReplicaGroupSearchableFields.own.field_id.filter.in_(
                UUIDInMatchSpec(values=[first_id, second_id], negated=False)
            )
        ]
        groups = await replica_group_repository.search_scaling_scheduling_views(conditions)
        count_by_id = {group.group_id: group.desired_current_replica_count for group in groups}
        assert count_by_id[first_id] == 5
        assert count_by_id[second_id] == 7

    async def test_apply_scaling_reconcile_drains_least_healthy_routes_first(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        group_id = ReplicaGroupID(uuid.uuid4())
        revision_id = DeploymentRevisionID(uuid.uuid4())
        base = datetime(2026, 1, 1, tzinfo=UTC)
        healthy_old_id = uuid.uuid4()
        healthy_new_id = uuid.uuid4()
        unhealthy_id = uuid.uuid4()
        degraded_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            endpoint_row = (
                await db_sess.execute(
                    sa.select(EndpointRow).where(EndpointRow.id == test_endpoint_id)
                )
            ).scalar_one()
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                    id=group_id,
                    deployment_id=test_endpoint_id,
                    current_revision_id=revision_id,
                    desired_current_replica_count=2,
                    desired_target_replica_count=0,
                    lifecycle=ReplicaGroupLifecycle.STABLE,
                    scaling_status=ReplicaGroupScalingStatus.SCALING,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            # Oldest routes are HEALTHY; newer routes are UNHEALTHY/DEGRADED.
            # Priority must win over created_at, so the unhealthy ones drain first.
            db_sess.add(
                _running_route(
                    endpoint_row,
                    group_id,
                    revision_id,
                    route_id=healthy_old_id,
                    health_status=RouteHealthStatus.HEALTHY,
                    created_at=base,
                )
            )
            db_sess.add(
                _running_route(
                    endpoint_row,
                    group_id,
                    revision_id,
                    route_id=unhealthy_id,
                    health_status=RouteHealthStatus.UNHEALTHY,
                    created_at=base + timedelta(minutes=1),
                )
            )
            db_sess.add(
                _running_route(
                    endpoint_row,
                    group_id,
                    revision_id,
                    route_id=degraded_id,
                    health_status=RouteHealthStatus.DEGRADED,
                    created_at=base + timedelta(minutes=2),
                )
            )
            db_sess.add(
                _running_route(
                    endpoint_row,
                    group_id,
                    revision_id,
                    route_id=healthy_new_id,
                    health_status=RouteHealthStatus.HEALTHY,
                    created_at=base + timedelta(minutes=3),
                )
            )
            await db_sess.commit()

        await replica_group_repository.apply_scaling_reconcile(
            ReplicaGroupScalingReconcileApply(
                drain_instructions=[
                    GroupRouteDrainInstruction(
                        replica_group_id=group_id,
                        revision_id=revision_id,
                        count=2,
                    )
                ],
            )
        )

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            rows = (
                await db_sess.execute(
                    sa.select(RoutingRow.id, RoutingRow.status, RoutingRow.sub_status).where(
                        RoutingRow.replica_group_id == group_id
                    )
                )
            ).all()
        status_by_id = {row.id: row.status for row in rows}
        sub_status_by_id = {row.id: row.sub_status for row in rows}
        assert status_by_id[unhealthy_id] is RouteStatus.TERMINATING
        assert status_by_id[degraded_id] is RouteStatus.TERMINATING
        assert sub_status_by_id[unhealthy_id] is RouteSubStatus.DRAINING
        assert sub_status_by_id[degraded_id] is RouteSubStatus.DRAINING
        assert status_by_id[healthy_old_id] is RouteStatus.RUNNING
        assert status_by_id[healthy_new_id] is RouteStatus.RUNNING

    async def test_apply_scaling_reconcile_breaks_ties_by_oldest_first(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        group_id = ReplicaGroupID(uuid.uuid4())
        revision_id = DeploymentRevisionID(uuid.uuid4())
        base = datetime(2026, 1, 1, tzinfo=UTC)
        oldest_id = uuid.uuid4()
        middle_id = uuid.uuid4()
        newest_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            endpoint_row = (
                await db_sess.execute(
                    sa.select(EndpointRow).where(EndpointRow.id == test_endpoint_id)
                )
            ).scalar_one()
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                    id=group_id,
                    deployment_id=test_endpoint_id,
                    current_revision_id=revision_id,
                    desired_current_replica_count=1,
                    desired_target_replica_count=0,
                    lifecycle=ReplicaGroupLifecycle.STABLE,
                    scaling_status=ReplicaGroupScalingStatus.SCALING,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            # All equally healthy -> created_at ascending decides: oldest drains first.
            for route_id, offset in (
                (oldest_id, 0),
                (middle_id, 1),
                (newest_id, 2),
            ):
                db_sess.add(
                    _running_route(
                        endpoint_row,
                        group_id,
                        revision_id,
                        route_id=route_id,
                        health_status=RouteHealthStatus.HEALTHY,
                        created_at=base + timedelta(minutes=offset),
                    )
                )
            await db_sess.commit()

        await replica_group_repository.apply_scaling_reconcile(
            ReplicaGroupScalingReconcileApply(
                drain_instructions=[
                    GroupRouteDrainInstruction(
                        replica_group_id=group_id,
                        revision_id=revision_id,
                        count=2,
                    )
                ],
            )
        )

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            rows = (
                await db_sess.execute(
                    sa.select(RoutingRow.id, RoutingRow.status).where(
                        RoutingRow.replica_group_id == group_id
                    )
                )
            ).all()
        status_by_id = {row.id: row.status for row in rows}
        assert status_by_id[oldest_id] is RouteStatus.TERMINATING
        assert status_by_id[middle_id] is RouteStatus.TERMINATING
        assert status_by_id[newest_id] is RouteStatus.RUNNING

    async def test_apply_scaling_reconcile_drains_not_yet_serving_routes_first(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        group_id = ReplicaGroupID(uuid.uuid4())
        revision_id = DeploymentRevisionID(uuid.uuid4())
        base = datetime(2026, 1, 1, tzinfo=UTC)
        provisioning_old_id = uuid.uuid4()
        provisioning_new_id = uuid.uuid4()
        running_healthy_id = uuid.uuid4()
        running_unhealthy_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            endpoint_row = (
                await db_sess.execute(
                    sa.select(EndpointRow).where(EndpointRow.id == test_endpoint_id)
                )
            ).scalar_one()
            db_sess.add(
                ReplicaGroupRow(
                    session_group_id=await _create_session_group(db_sess, test_endpoint_id),
                    id=group_id,
                    deployment_id=test_endpoint_id,
                    current_revision_id=revision_id,
                    desired_current_replica_count=2,
                    desired_target_replica_count=0,
                    lifecycle=ReplicaGroupLifecycle.STABLE,
                    scaling_status=ReplicaGroupScalingStatus.SCALING,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            # Not-yet-serving PROVISIONING routes must drain before serving RUNNING ones,
            # even an UNHEALTHY RUNNING route, since they are not receiving traffic yet.
            db_sess.add(
                _provisioning_route(
                    endpoint_row,
                    group_id,
                    revision_id,
                    route_id=provisioning_old_id,
                    created_at=base,
                )
            )
            db_sess.add(
                _running_route(
                    endpoint_row,
                    group_id,
                    revision_id,
                    route_id=running_healthy_id,
                    health_status=RouteHealthStatus.HEALTHY,
                    created_at=base + timedelta(minutes=1),
                )
            )
            db_sess.add(
                _provisioning_route(
                    endpoint_row,
                    group_id,
                    revision_id,
                    route_id=provisioning_new_id,
                    created_at=base + timedelta(minutes=2),
                )
            )
            db_sess.add(
                _running_route(
                    endpoint_row,
                    group_id,
                    revision_id,
                    route_id=running_unhealthy_id,
                    health_status=RouteHealthStatus.UNHEALTHY,
                    created_at=base + timedelta(minutes=3),
                )
            )
            await db_sess.commit()

        await replica_group_repository.apply_scaling_reconcile(
            ReplicaGroupScalingReconcileApply(
                drain_instructions=[
                    GroupRouteDrainInstruction(
                        replica_group_id=group_id,
                        revision_id=revision_id,
                        count=2,
                    )
                ],
            )
        )

        async with db_with_cleanup.begin_readonly_session() as db_sess:
            rows = (
                await db_sess.execute(
                    sa.select(RoutingRow.id, RoutingRow.status).where(
                        RoutingRow.replica_group_id == group_id
                    )
                )
            ).all()
        status_by_id = {row.id: row.status for row in rows}
        assert status_by_id[provisioning_old_id] is RouteStatus.TERMINATING
        assert status_by_id[provisioning_new_id] is RouteStatus.TERMINATING
        assert status_by_id[running_healthy_id] is RouteStatus.RUNNING
        assert status_by_id[running_unhealthy_id] is RouteStatus.RUNNING


class TestApplyLifecycleReconcileSessionGroupBoundary:
    """A replica group reaching DRAINED fixes its session group's retention boundary
    in the same transaction; the first stamp stands."""

    async def _add_draining_group(
        self,
        db: ExtendedAsyncSAEngine,
        endpoint_id: DeploymentID,
        *,
        deleted_at: datetime | None = None,
    ) -> tuple[ReplicaGroupID, SessionGroupID]:
        group_id = ReplicaGroupID(uuid.uuid4())
        async with db.begin_session() as db_sess:
            session_group_id = await _create_session_group(db_sess, endpoint_id)
            if deleted_at is not None:
                await db_sess.execute(
                    sa
                    .update(SessionGroupRow)
                    .where(SessionGroupRow.id == session_group_id)
                    .values(deleted_at=deleted_at)
                )
            db_sess.add(
                ReplicaGroupRow(
                    id=group_id,
                    deployment_id=endpoint_id,
                    session_group_id=session_group_id,
                    lifecycle=ReplicaGroupLifecycle.DRAINING,
                    scaling_status=ReplicaGroupScalingStatus.SCALING,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            await db_sess.commit()
        return group_id, session_group_id

    async def _add_live_group(
        self,
        db: ExtendedAsyncSAEngine,
        endpoint_id: DeploymentID,
        session_group_id: SessionGroupID,
    ) -> ReplicaGroupID:
        group_id = ReplicaGroupID(uuid.uuid4())
        async with db.begin_session() as db_sess:
            db_sess.add(
                ReplicaGroupRow(
                    id=group_id,
                    deployment_id=endpoint_id,
                    session_group_id=session_group_id,
                    lifecycle=ReplicaGroupLifecycle.STABLE,
                    scaling_status=ReplicaGroupScalingStatus.STABLE,
                    rollout=ReplicaGroupRolloutSpec(
                        max_surge=IntOrPercent(count=1),
                        max_unavailable=IntOrPercent(count=0),
                    ),
                )
            )
            await db_sess.commit()
        return group_id

    def _drained_apply(
        self,
        endpoint_id: DeploymentID,
        group_id: ReplicaGroupID,
    ) -> ReplicaGroupLifecycleReconcileApply:
        return ReplicaGroupLifecycleReconcileApply(
            transitions=[
                ReplicaGroupReconcileTransition(
                    deployment_id=endpoint_id,
                    history_creator=ReplicaGroupHistoryCreator(
                        replica_group_id=group_id,
                        category=ReplicaGroupHandlerCategory.LIFECYCLE,
                        phase="draining",
                        result=SchedulingResult.SUCCESS,
                        message="",
                        from_status=ReplicaGroupLifecycle.DRAINING.value,
                        to_status=ReplicaGroupLifecycle.DRAINED.value,
                    ),
                    status_updater=ReplicaGroupLifecycleUpdater(
                        replica_group_id=group_id,
                        lifecycle=OptionalState.update(ReplicaGroupLifecycle.DRAINED),
                    ),
                )
            ],
            terminal_group_ids=[group_id],
        )

    async def _deleted_at(
        self, db: ExtendedAsyncSAEngine, session_group_id: SessionGroupID
    ) -> datetime | None:
        async with db.begin_readonly_session() as db_sess:
            return await db_sess.scalar(
                sa.select(SessionGroupRow.deleted_at).where(SessionGroupRow.id == session_group_id)
            )

    async def test_drained_group_stamps_its_session_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        group_id, session_group_id = await self._add_draining_group(
            db_with_cleanup, test_endpoint_id
        )

        await replica_group_repository.apply_lifecycle_reconcile(
            self._drained_apply(test_endpoint_id, group_id)
        )

        assert await self._deleted_at(db_with_cleanup, session_group_id) is not None

    async def test_live_replica_group_holding_the_same_session_group_keeps_no_boundary(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        group_id, session_group_id = await self._add_draining_group(
            db_with_cleanup, test_endpoint_id
        )
        await self._add_live_group(db_with_cleanup, test_endpoint_id, session_group_id)

        await replica_group_repository.apply_lifecycle_reconcile(
            self._drained_apply(test_endpoint_id, group_id)
        )

        assert await self._deleted_at(db_with_cleanup, session_group_id) is None

    async def test_existing_boundary_is_kept(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        first_stamp = datetime(2026, 1, 1, tzinfo=UTC)
        group_id, session_group_id = await self._add_draining_group(
            db_with_cleanup, test_endpoint_id, deleted_at=first_stamp
        )

        await replica_group_repository.apply_lifecycle_reconcile(
            self._drained_apply(test_endpoint_id, group_id)
        )

        assert await self._deleted_at(db_with_cleanup, session_group_id) == first_stamp

    async def test_group_not_drained_keeps_no_boundary(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
    ) -> None:
        group_id, session_group_id = await self._add_draining_group(
            db_with_cleanup, test_endpoint_id
        )

        await replica_group_repository.apply_lifecycle_reconcile(
            ReplicaGroupLifecycleReconcileApply(
                transitions=[
                    ReplicaGroupReconcileTransition(
                        deployment_id=test_endpoint_id,
                        history_creator=ReplicaGroupHistoryCreator(
                            replica_group_id=group_id,
                            category=ReplicaGroupHandlerCategory.LIFECYCLE,
                            phase="draining",
                            result=SchedulingResult.NEED_RETRY,
                            message="",
                            from_status=ReplicaGroupLifecycle.DRAINING.value,
                        ),
                        status_updater=ReplicaGroupLifecycleUpdater(
                            replica_group_id=group_id,
                            lifecycle=OptionalState.update(ReplicaGroupLifecycle.DRAINING),
                        ),
                    )
                ],
            )
        )

        assert await self._deleted_at(db_with_cleanup, session_group_id) is None


def _autoscale_apply(
    endpoint_id: DeploymentID,
    group_ids: list[ReplicaGroupID],
    from_lifecycle: ReplicaGroupLifecycle,
    desired_count: int = 5,
) -> ReplicaGroupLifecycleReconcileApply:
    """An autoscale write per group, decided while each group had ``from_lifecycle``."""
    return ReplicaGroupLifecycleReconcileApply(
        transitions=[
            ReplicaGroupReconcileTransition(
                deployment_id=endpoint_id,
                history_creator=ReplicaGroupHistoryCreator(
                    replica_group_id=group_id,
                    category=ReplicaGroupHandlerCategory.LIFECYCLE,
                    phase="autoscale",
                    result=SchedulingResult.SUCCESS,
                    message="",
                    from_status=from_lifecycle.value,
                ),
                status_updater=ReplicaGroupLifecycleUpdater(
                    replica_group_id=group_id,
                    desired_current_replica_count=OptionalState.update(desired_count),
                    from_lifecycle=from_lifecycle,
                ),
            )
            for group_id in group_ids
        ],
        terminal_group_ids=[],
    )


async def _add_group(
    db: ExtendedAsyncSAEngine,
    endpoint_id: DeploymentID,
    lifecycle: ReplicaGroupLifecycle,
) -> ReplicaGroupID:
    group_id = ReplicaGroupID(uuid.uuid4())
    async with db.begin_session() as db_sess:
        db_sess.add(
            ReplicaGroupRow(
                id=group_id,
                deployment_id=endpoint_id,
                session_group_id=await _create_session_group(db_sess, endpoint_id),
                desired_current_replica_count=2,
                desired_target_replica_count=0,
                lifecycle=lifecycle,
                scaling_status=ReplicaGroupScalingStatus.STABLE,
                rollout=ReplicaGroupRolloutSpec(
                    max_surge=IntOrPercent(count=1),
                    max_unavailable=IntOrPercent(count=0),
                ),
            )
        )
        await db_sess.commit()
    return group_id


async def _view(
    repository: ReplicaGroupRepository, group_id: ReplicaGroupID
) -> ReplicaGroupAutoscaleReconcileView:
    fetch = await repository.fetch_autoscale_reconcile_views(
        [], ReplicaGroupHandlerCategory.LIFECYCLE
    )
    return next(view for view in fetch.views if view.group_id == group_id)


class TestAutoscaleRaceWithDestroy:
    """A destroy that lands between the autoscale fetch and apply must stand."""

    @pytest.fixture
    def deployment_repository(self, db_with_cleanup: ExtendedAsyncSAEngine) -> DeploymentRepository:
        return DeploymentRepository(
            db=db_with_cleanup,
            reconcile_ops_provider=ReconcileOpsProvider(db_with_cleanup),
            storage_manager=MagicMock(),
            valkey_stat=MagicMock(),
            valkey_live=MagicMock(),
            valkey_schedule=MagicMock(),
            permission_check=MagicMock(),
        )

    @pytest.fixture
    async def stable_group_id(
        self, db_with_cleanup: ExtendedAsyncSAEngine, test_endpoint_id: DeploymentID
    ) -> ReplicaGroupID:
        return await _add_group(db_with_cleanup, test_endpoint_id, ReplicaGroupLifecycle.STABLE)

    @pytest.fixture
    async def drained_group_id(
        self, db_with_cleanup: ExtendedAsyncSAEngine, test_endpoint_id: DeploymentID
    ) -> ReplicaGroupID:
        """A group the destroy leaves alone."""
        return await _add_group(db_with_cleanup, test_endpoint_id, ReplicaGroupLifecycle.DRAINED)

    @pytest.fixture(params=[EndpointLifecycle.DESTROYING, EndpointLifecycle.DESTROYED])
    async def destroyed_deployment_group_id(
        self,
        request: pytest.FixtureRequest,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_endpoint_id: DeploymentID,
        stable_group_id: ReplicaGroupID,
    ) -> ReplicaGroupID:
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(EndpointRow)
                .where(EndpointRow.id == test_endpoint_id)
                .values(lifecycle_stage=request.param)
            )
            await db_sess.commit()
        return stable_group_id

    async def test_destroy_between_fetch_and_apply_stands(
        self,
        replica_group_repository: ReplicaGroupRepository,
        deployment_repository: DeploymentRepository,
        test_endpoint_id: DeploymentID,
        stable_group_id: ReplicaGroupID,
    ) -> None:
        await _view(replica_group_repository, stable_group_id)

        await deployment_repository.retire_replica_groups_on_destroy({test_endpoint_id})
        await replica_group_repository.apply_lifecycle_reconcile(
            _autoscale_apply(test_endpoint_id, [stable_group_id], ReplicaGroupLifecycle.STABLE)
        )

        view = await _view(replica_group_repository, stable_group_id)
        assert view.lifecycle is ReplicaGroupLifecycle.DRAINING
        assert view.desired_current_replica_count == 0
        assert view.last_history is None

    async def test_guard_failure_does_not_block_the_rest_of_the_batch(
        self,
        replica_group_repository: ReplicaGroupRepository,
        deployment_repository: DeploymentRepository,
        test_endpoint_id: DeploymentID,
        stable_group_id: ReplicaGroupID,
        drained_group_id: ReplicaGroupID,
    ) -> None:
        await deployment_repository.retire_replica_groups_on_destroy({test_endpoint_id})
        raced = _autoscale_apply(test_endpoint_id, [stable_group_id], ReplicaGroupLifecycle.STABLE)
        unraced = _autoscale_apply(
            test_endpoint_id, [drained_group_id], ReplicaGroupLifecycle.DRAINED
        )

        await replica_group_repository.apply_lifecycle_reconcile(
            ReplicaGroupLifecycleReconcileApply(
                transitions=[*raced.transitions, *unraced.transitions],
                terminal_group_ids=[],
            )
        )

        raced_view = await _view(replica_group_repository, stable_group_id)
        unraced_view = await _view(replica_group_repository, drained_group_id)
        assert raced_view.desired_current_replica_count == 0
        assert raced_view.last_history is None
        assert unraced_view.desired_current_replica_count == 5
        assert unraced_view.last_history is not None

    async def test_deleted_group_does_not_block_the_rest_of_the_batch(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
        stable_group_id: ReplicaGroupID,
        drained_group_id: ReplicaGroupID,
    ) -> None:
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa.delete(ReplicaGroupRow).where(ReplicaGroupRow.id == stable_group_id)
            )
            await db_sess.commit()
        gone = _autoscale_apply(test_endpoint_id, [stable_group_id], ReplicaGroupLifecycle.STABLE)
        alive = _autoscale_apply(
            test_endpoint_id, [drained_group_id], ReplicaGroupLifecycle.DRAINED
        )

        await replica_group_repository.apply_lifecycle_reconcile(
            ReplicaGroupLifecycleReconcileApply(
                transitions=[*gone.transitions, *alive.transitions],
                terminal_group_ids=[],
            )
        )

        view = await _view(replica_group_repository, drained_group_id)
        assert view.desired_current_replica_count == 5
        assert view.last_history is not None

    async def test_database_error_rolls_the_whole_batch_back(
        self,
        replica_group_repository: ReplicaGroupRepository,
        test_endpoint_id: DeploymentID,
        stable_group_id: ReplicaGroupID,
        drained_group_id: ReplicaGroupID,
    ) -> None:
        good = _autoscale_apply(test_endpoint_id, [stable_group_id], ReplicaGroupLifecycle.STABLE)
        # Beyond the integer column's range: the database refuses the write.
        bad = _autoscale_apply(
            test_endpoint_id, [drained_group_id], ReplicaGroupLifecycle.DRAINED, 2**40
        )

        with pytest.raises(sa.exc.DBAPIError):
            await replica_group_repository.apply_lifecycle_reconcile(
                ReplicaGroupLifecycleReconcileApply(
                    transitions=[*good.transitions, *bad.transitions],
                    terminal_group_ids=[],
                )
            )

        view = await _view(replica_group_repository, stable_group_id)
        assert view.desired_current_replica_count == 2
        assert view.last_history is None

    async def test_autoscale_fetch_skips_groups_of_a_destroyed_deployment(
        self,
        replica_group_repository: ReplicaGroupRepository,
        destroyed_deployment_group_id: ReplicaGroupID,
    ) -> None:
        fetch = await replica_group_repository.fetch_autoscale_reconcile_views(
            [], ReplicaGroupHandlerCategory.LIFECYCLE
        )

        assert fetch.views == []
