"""Database source implementation for deployment repository."""

import logging
import uuid
from collections import Counter, defaultdict
from collections.abc import AsyncGenerator, Collection, Mapping, Sequence
from contextlib import asynccontextmanager as actxmgr
from dataclasses import dataclass, replace
from datetime import datetime
from decimal import Decimal
from typing import Any, cast

import sqlalchemy as sa
from sqlalchemy.engine import CursorResult
from sqlalchemy.ext.asyncio import AsyncConnection as SAConnection
from sqlalchemy.ext.asyncio import AsyncSession as SASession
from sqlalchemy.ext.asyncio import async_sessionmaker
from sqlalchemy.orm import aliased, contains_eager

from ai.backend.common.config import ModelHealthCheck
from ai.backend.common.data.endpoint.types import EndpointLifecycle
from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_preset import DeploymentPresetID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.kernel import KernelID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.prometheus_query_preset import PrometheusQueryPresetID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.entity.resource_group import ResourceGroupID, ResourceGroupName
from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.session_group import SessionGroupID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.filter_specs import (
    StringMatchSpec,
    UUIDEqualMatchSpec,
    UUIDInMatchSpec,
)
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    PresetTarget,
    PresetValueType,
)
from ai.backend.common.errors.prometheus import PrometheusQueryPresetNotFound
from ai.backend.common.exception import UnreachableError
from ai.backend.common.types import (
    AccessKey,
    AgentId,
    KernelId,
    SessionId,
    SlotName,
    VFolderMountPolicy,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.data.agent.types import AgentStatus
from ai.backend.manager.data.deployment.creator import DeploymentPolicyConfig
from ai.backend.manager.data.deployment.route_error import ReplicaWaitData, RouteErrorData
from ai.backend.manager.data.deployment.scale import (
    AutoScalingRule,
    AutoScalingRuleCreator,
    ModelDeploymentAutoScalingRuleCreator,
)
from ai.backend.manager.data.deployment.scale_modifier import (
    AutoScalingRuleModifier,
    ModelDeploymentAutoScalingRuleModifier,
)
from ai.backend.manager.data.deployment.types import (
    AccessTokenRevocationTarget,
    AccessTokenSearchResult,
    DeploymentHandlerCategory,
    DeploymentHandlerOptions,
    DeploymentInfo,
    DeploymentInfoSearchResult,
    DeploymentInfoWithAutoScalingRules,
    DeploymentLastHistory,
    DeploymentLifecycleSubStep,
    DeploymentOptions,
    DeploymentPolicyData,
    DeploymentPolicyUpsertResult,
    DeploymentRevisionReadBundle,
    DeploymentWithHistory,
    LegacyRevisionCreateReadBundle,
    ModelDeploymentAccessTokenData,
    ModelDeploymentAutoScalingRuleData,
    ModelDeploymentData,
    ModelRevisionData,
    ReplicaGroupLifecycle,
    ReplicaGroupScalingStatus,
    ResourceGroupCleanupConfig,
    RevisionSearchResult,
    RouteData,
    RouteHandlerCategory,
    RouteHealthStatus,
    RouteInfo,
    RouteSearchResult,
    RouteStatus,
)
from ai.backend.manager.data.deployment_revision_preset.types import ResourceSlotEntryData
from ai.backend.manager.data.image.types import ImageIdentifier, ImageStatus
from ai.backend.manager.data.model_serving.types import AppProxyRouteEntry, RoutingData
from ai.backend.manager.data.resource.types import ResourceGroupProxyTarget
from ai.backend.manager.data.session.creation import (
    ContainerUserContext,
    DeploymentContext,
    ImageContext,
    ResolvedPresetValues,
    UserContext,
)
from ai.backend.manager.data.session.options import AgentSelectionPolicy
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.data.vfolder.types import VFolderLocation
from ai.backend.manager.defs import DEFAULT_ROLE
from ai.backend.manager.errors.deployment import (
    DeploymentHasNoTargetRevision,
    DeploymentRevisionNotFound,
    NoActiveKeypairForDeployment,
    UserNotFoundInDeployment,
)
from ai.backend.manager.errors.image import ImageNotFound
from ai.backend.manager.errors.repository import UniqueConstraintViolationError
from ai.backend.manager.errors.resource import (
    DomainNotFound,
    ProjectNotFound,
    ResourceGroupNotFound,
    RuntimeVariantNotFound,
)
from ai.backend.manager.errors.service import (
    AutoScalingRuleNotFound,
    DeploymentPolicyNotFound,
    EndpointNotFound,
    EndpointTokenNotFound,
    NoUpdatesToApply,
)
from ai.backend.manager.errors.storage import VFolderNotFound
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.deployment_designated_agent.row import (
    DeploymentDesignatedAgentRow,
)
from ai.backend.manager.models.deployment_policy.creators import DeploymentPolicyCreator
from ai.backend.manager.models.deployment_policy.purgers import DeploymentPolicyPurger
from ai.backend.manager.models.deployment_policy.row import DeploymentPolicyRow
from ai.backend.manager.models.deployment_policy.scopes import DeploymentPolicyTarget
from ai.backend.manager.models.deployment_policy.searchable_fields import (
    DeploymentPolicySearchableFields,
)
from ai.backend.manager.models.deployment_policy.searchers import DeploymentPolicySearcher
from ai.backend.manager.models.deployment_policy.upserters import DeploymentPolicyUpserter
from ai.backend.manager.models.deployment_revision.creators import DeploymentRevisionCreator
from ai.backend.manager.models.deployment_revision.row import DeploymentRevisionRow
from ai.backend.manager.models.deployment_revision.scopes import DeploymentRevisionTarget
from ai.backend.manager.models.deployment_revision.searchable_fields import (
    ModelRevisionSearchableFields,
)
from ai.backend.manager.models.deployment_revision.searchers import ModelRevisionSearcher
from ai.backend.manager.models.deployment_revision_preset.row import (
    DeploymentRevisionPresetRow,
)
from ai.backend.manager.models.deployment_revision_preset.searchable_fields import (
    DeploymentPresetSearchableFields,
)
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.creators import DeploymentCreator
from ai.backend.manager.models.endpoint.purgers import DeploymentPurger
from ai.backend.manager.models.endpoint.row import (
    EndpointAutoScalingRuleRow,
    EndpointRow,
    EndpointTokenRow,
)
from ai.backend.manager.models.endpoint.searchable_fields import (
    AutoScalingRuleSearchableFields,
    DeploymentAccessTokenSearchableFields,
    DeploymentSearchableFields,
)
from ai.backend.manager.models.endpoint.searchers import (
    DeploymentAccessTokenSearcher,
    DeploymentIDSearcher,
    DeploymentInfoSearcher,
)
from ai.backend.manager.models.endpoint.updaters import (
    DeploymentRolloutClearUpdater,
    DeploymentUpdater,
    EndpointLifecycleBatchUpdater,
    EndpointReplicaGroupUpdater,
)
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.image.searchers import ReferenceImageSearcher
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.kernel.scopes import SessionKernelTarget
from ai.backend.manager.models.kernel.searchable_fields import KernelSearchableFields
from ai.backend.manager.models.kernel.searchers import KernelSearcher
from ai.backend.manager.models.keypair.row import keypairs
from ai.backend.manager.models.project.row import ProjectRow, groups
from ai.backend.manager.models.prometheus_query_preset.row import PrometheusQueryPresetRow
from ai.backend.manager.models.replica_group.creators import ReplicaGroupCreator
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.replica_group.updaters import ReplicaGroupRevisionSwapUpdater
from ai.backend.manager.models.resource_group.row import ResourceGroupRow, resource_groups
from ai.backend.manager.models.resource_slot.row import (
    DeploymentRevisionResourceSlotRow,
    PresetResourceSlotRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.resource_slot.searchers import RevisionResourceSlotSearcher
from ai.backend.manager.models.routing.creators import ReplicaCreator
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.routing.searchable_fields import ReplicaSearchableFields
from ai.backend.manager.models.routing.searchers import RouteDataSearcher, RouteInfoSearcher
from ai.backend.manager.models.routing.updaters import ReplicaBatchUpdater, ReplicaUpdater
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.runtime_variant.searchable_fields import (
    RuntimeVariantSearchableFields,
)
from ai.backend.manager.models.runtime_variant_preset.row import RuntimeVariantPresetRow
from ai.backend.manager.models.scheduling_history.row import (
    DeploymentHistoryRow,
    RouteHistoryRow,
)
from ai.backend.manager.models.scheduling_history.searchable_fields import (
    RouteHistorySearchableFields,
)
from ai.backend.manager.models.scheduling_history.updaters import (
    DeploymentHistoryAttemptUpdater,
)
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session.searchable_fields import SessionSearchableFields
from ai.backend.manager.models.session.searchers import SessionSearcher
from ai.backend.manager.models.session_group.creators import SessionGroupCreator
from ai.backend.manager.models.session_group.row import SessionGroupRow
from ai.backend.manager.models.specs.creator import FieldToCreate
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.models.specs.searcher import GlobalSearcher, ScopedSearcher, SearcherResult
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow, VFolderUserMountPolicyRow
from ai.backend.manager.repositories.deployment.types.endpoint import (
    DeploymentHistoryToCreate,
    RouteHistoryToCreate,
    RouteServiceDiscoveryInfo,
    RouteSessionInfo,
    RouteSessionKernelInfo,
)
from ai.backend.manager.repositories.ops.v2.read import V2ReadOps
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.ops.v2.reconciler.write import ReconcileTransition
from ai.backend.manager.repositories.vfolder.mount_policy import MountPolicyInputs
from ai.backend.manager.types import OptionalState
from ai.backend.manager.utils import query_userinfo_from_session


@dataclass
class EndpointWithRoutesRawData:
    """Internal data structure for endpoint with routes from database."""

    endpoint_row: EndpointRow
    route_rows: list[RoutingRow]


@dataclass(frozen=True)
class _DeploymentUserResolution:
    """Pairs a deployment user with the active keypair chosen for it."""

    user: UserRow
    access_key: AccessKey


log = StructuredLogger(logging.getLogger(__name__))

# How many times a revision create re-picks its number after losing the race for it.
_REVISION_NUMBER_ATTEMPTS = 3


def _project_preset_slots(
    preset_row: DeploymentRevisionPresetRow | None,
    slot_entries: list[tuple[str, Decimal]],
) -> list[ResourceSlotEntryData] | None:
    if preset_row is None:
        return None
    return [
        ResourceSlotEntryData(resource_type=name, quantity=str(qty)) for name, qty in slot_entries
    ]


class DeploymentDBSource:
    """Database source for deployment-related operations."""

    _db: ExtendedAsyncSAEngine
    _reconcile_ops: ReconcileOpsProvider
    _storage_manager: StorageSessionManager

    def __init__(
        self,
        db: ExtendedAsyncSAEngine,
        reconcile_ops_provider: ReconcileOpsProvider,
        storage_manager: StorageSessionManager,
    ) -> None:
        self._db = db
        self._reconcile_ops = reconcile_ops_provider
        self._storage_manager = storage_manager

    @actxmgr
    async def _begin_readonly_read_committed(self) -> AsyncGenerator[SAConnection]:
        """
        Begin a read-only connection with READ COMMITTED isolation level.
        """
        async with self._db.connect() as conn:
            # Set isolation level to READ COMMITTED
            conn_with_isolation = await conn.execution_options(
                isolation_level="READ COMMITTED",
                postgresql_readonly=True,
            )
            async with conn_with_isolation.begin():
                yield conn_with_isolation

    @actxmgr
    async def _begin_readonly_session_read_committed(self) -> AsyncGenerator[SASession]:
        """
        Begin a read-only session with READ COMMITTED isolation level.
        """
        async with self._db.connect() as conn:
            # Set isolation level to READ COMMITTED and readonly mode
            conn_with_isolation = await conn.execution_options(
                isolation_level="READ COMMITTED",
                postgresql_readonly=True,
            )
            async with conn_with_isolation.begin():
                # Configure session factory with the connection
                sess_factory = async_sessionmaker(
                    bind=conn_with_isolation,
                    expire_on_commit=False,
                )
                session = sess_factory()
                yield session

    @actxmgr
    async def _begin_session_read_committed(self) -> AsyncGenerator[SASession]:
        """
        Begin a read-write session with READ COMMITTED isolation level.
        """
        async with self._db.connect() as conn:
            # Set isolation level to READ COMMITTED
            conn_with_isolation = await conn.execution_options(isolation_level="READ COMMITTED")
            async with conn_with_isolation.begin():
                # Configure session factory with the connection
                sess_factory = async_sessionmaker(
                    bind=conn_with_isolation,
                    expire_on_commit=False,
                )
                session = sess_factory()
                yield session
                await session.commit()

    # Endpoint operations

    async def create_endpoint(
        self,
        creator: DeploymentCreator,
        policy_config: DeploymentPolicyConfig | None = None,
    ) -> DeploymentInfo:
        """Create a new endpoint in the database and return DeploymentInfo.

        Args:
            creator: Creator of the deployment row
            policy_config: Optional deployment policy configuration

        Returns:
            DeploymentInfo for the created endpoint
        """
        async with self._begin_readonly_session_read_committed() as read_sess:
            await self._check_group_exists(
                read_sess, creator.metadata.domain, creator.metadata.project_id
            )
        if policy_config is not None:
            policy_creator = DeploymentPolicyCreator(
                strategy=policy_config.strategy,
                strategy_spec=policy_config.strategy_spec,
            )
        else:
            policy_creator = DeploymentPolicyCreator.build_default()
        async with self._reconcile_ops.write_ops() as w:
            deployment = await w.create_entity(creator)
            deployment_id = DeploymentID(deployment.id)
            await w.create_field(deployment_id, policy_creator)

            # Every replica group owns a session group (1:1) carrying the
            # placement policy of its replicas.
            primary_session_group = await w.create_entity(
                SessionGroupCreator.for_replica_group(
                    project_id=ProjectID(deployment.metadata.project),
                    owner_user_id=UserID(deployment.metadata.session_owner),
                )
            )

            # Every deployment owns a primary replica group that holds its
            # revision pointers and per-revision desired replica counts. The
            # revision pointers start empty; the first rollout populates them
            # via ``activate_revision`` / the deployment swap.
            primary_replica_group = await w.create_field(
                deployment_id,
                ReplicaGroupCreator.for_primary(
                    session_group_id=primary_session_group.id,
                    rollout=policy_creator.strategy_spec.to_rollout_spec(),
                    desired_current_replica_count=deployment.replica.replica_count,
                ),
            )
            await w.update_data(
                EndpointReplicaGroupUpdater(
                    deployment_id=deployment_id,
                    primary_replica_group_id=OptionalState.update(primary_replica_group.id),
                )
            )

        async with self._reconcile_ops.read_ops() as r:
            return await self._get_deployment_info(r, deployment_id)

    async def _check_group_exists(
        self,
        db_sess: SASession,
        domain_name: str,
        group_id: uuid.UUID,
    ) -> None:
        query = (
            sa
            .select(groups.c.id)
            .where(
                sa.and_(
                    groups.c.domain_name == domain_name,
                    groups.c.id == group_id,
                )
            )
            .limit(1)
        )

        result = await db_sess.execute(query)
        if result.first() is None:
            raise ProjectNotFound(f"Project {group_id} not found in domain {domain_name}")

    async def _search_deployment_infos(
        self, r: V2ReadOps, conditions: list[QueryCondition]
    ) -> list[DeploymentInfo]:
        """The deployments matching ``conditions``, with their revisions and policy."""
        result = await r.search_in_global(
            DeploymentInfoSearcher(pagination=NoPagination(), conditions=conditions)
        )
        return await self._attach_revisions_and_policy(r, result.items)

    async def _get_deployment_info(
        self, r: V2ReadOps, deployment_id: DeploymentID
    ) -> DeploymentInfo:
        """The deployment ``deployment_id``, with its revisions and policy."""
        infos = await self._search_deployment_infos(
            r,
            [
                DeploymentSearchableFields.own.entity_id.filter.equals(
                    UUIDEqualMatchSpec(value=deployment_id, negated=False)
                )
            ],
        )
        if not infos:
            raise EndpointNotFound(f"Endpoint {deployment_id} not found")
        return infos[0]

    async def _attach_revisions_and_policy(
        self, r: V2ReadOps, infos: Sequence[DeploymentInfo]
    ) -> list[DeploymentInfo]:
        """Fill the current and deploying revisions and the policy of ``infos``.

        A revision whose row is missing leaves its id ``None``.
        """
        revisions = await self._read_revisions(r, infos)
        policies = await self._read_policies(r, [info.id for info in infos])
        attached: list[DeploymentInfo] = []
        for info in infos:
            current = None
            if info.current_revision_id is not None:
                current = revisions.get(info.current_revision_id)
            deploying = None
            if info.deploying_revision_id is not None:
                deploying = revisions.get(info.deploying_revision_id)
            attached.append(
                info.with_revisions_and_policy(
                    current_revision_id=current.id if current is not None else None,
                    deploying_revision_id=deploying.id if deploying is not None else None,
                    current_revision=current,
                    deploying_revision=deploying,
                    policy=policies.get(info.id),
                )
            )
        return attached

    async def _read_revisions(
        self, r: V2ReadOps, infos: Sequence[DeploymentInfo]
    ) -> dict[DeploymentRevisionID, ModelRevisionData]:
        """The current and deploying revisions of ``infos``, by their id."""
        scopes: list[DeploymentRevisionTarget] = []
        revision_ids: list[DeploymentRevisionID] = []
        for info in infos:
            scopes.append(DeploymentRevisionTarget(deployment_id=info.id))
            if info.current_revision_id is not None:
                revision_ids.append(info.current_revision_id)
            if info.deploying_revision_id is not None:
                revision_ids.append(info.deploying_revision_id)
        if not revision_ids:
            return {}
        result = await r.search_with_scopes(
            scopes,
            ModelRevisionSearcher(
                pagination=NoPagination(),
                conditions=[
                    ModelRevisionSearchableFields.own.field_id.filter.in_(
                        UUIDInMatchSpec(values=revision_ids, negated=False)
                    )
                ],
            ),
        )
        revisions: dict[DeploymentRevisionID, ModelRevisionData] = {}
        for revision in result.items:
            revisions[revision.id] = revision
        return revisions

    async def _read_policies(
        self, r: V2ReadOps, deployment_ids: Sequence[DeploymentID]
    ) -> dict[DeploymentID, DeploymentPolicyData]:
        """The policy of each deployment that has one, by the deployment id."""
        if not deployment_ids:
            return {}
        scopes: list[DeploymentPolicyTarget] = []
        for deployment_id in deployment_ids:
            scopes.append(DeploymentPolicyTarget(deployment_id=deployment_id))
        result = await r.search_with_scopes(
            scopes, DeploymentPolicySearcher(pagination=NoPagination())
        )
        policies: dict[DeploymentID, DeploymentPolicyData] = {}
        for policy in result.items:
            policies[DeploymentID(policy.endpoint)] = policy
        return policies

    async def get_image_id(self, image: ImageIdentifier) -> ImageID:
        """The live image the canonical names for the architecture, or that carries it as an
        alias."""
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(
                ReferenceImageSearcher(image.canonical, image.architecture, [ImageStatus.ALIVE])
            )
        if not result.items:
            raise ImageNotFound(
                f"Unknown image reference: {image.canonical} ({image.architecture})"
            )
        return result.items[0].id

    async def get_endpoint(
        self,
        endpoint_id: DeploymentID,
    ) -> DeploymentInfo:
        """Get endpoint by ID with its revisions and policy.

        Raises:
            EndpointNotFound: If the endpoint does not exist
        """
        async with self._reconcile_ops.read_ops() as r:
            return await self._get_deployment_info(r, endpoint_id)

    async def get_legacy_endpoint(
        self,
        endpoint_id: DeploymentID,
    ) -> DeploymentInfo:
        """Get endpoint by ID with its revisions and policy, for the REST v1 surface.

        Raises:
            EndpointNotFound: If the endpoint does not exist
        """
        async with self._reconcile_ops.read_ops() as r:
            return await self._get_deployment_info(r, endpoint_id)

    async def get_deployments_by_ids(
        self,
        deployment_ids: set[DeploymentID],
    ) -> list[DeploymentInfo]:
        """Get deployments by their IDs."""
        if not deployment_ids:
            return []

        deployment_fields = DeploymentSearchableFields.own
        async with self._reconcile_ops.read_ops() as r:
            return await self._search_deployment_infos(
                r,
                [
                    deployment_fields.entity_id.filter.in_(
                        UUIDInMatchSpec(values=list(deployment_ids), negated=False)
                    ),
                    deployment_fields.lifecycle_stage.filter.in_(EndpointLifecycle.active_states()),
                ],
            )

    async def get_resource_group_default_deployment_options(
        self, resource_group_name: ResourceGroupName
    ) -> DeploymentOptions:
        """Return the resource group's ``default_deployment_options``.

        The service / controller snapshot-copies this onto the newly
        created deployment so later resource-group changes don't
        retroactively affect running deployments.
        """
        async with self._begin_readonly_session_read_committed() as db_sess:
            stmt = sa.select(ResourceGroupRow.default_deployment_options).where(
                ResourceGroupRow.name == resource_group_name
            )
            result = await db_sess.execute(stmt)
            row = result.scalar_one_or_none()
            if row is None:
                raise ResourceGroupNotFound(f"Resource group {resource_group_name!r} not found")
            return row

    async def get_resource_group_cleanup_configs(
        self, resource_group_names: Sequence[str]
    ) -> dict[str, ResourceGroupCleanupConfig]:
        """
        Get route cleanup target statuses configuration for scaling groups.

        Args:
            scaling_group_names: List of scaling group names to query

        Returns:
            Mapping of scaling group name to ScalingGroupCleanupConfig
        """
        if not resource_group_names:
            return {}

        async with self._db.begin_readonly_session_read_committed() as db_sess:
            stmt = sa.select(ResourceGroupRow.name, ResourceGroupRow.scheduler_opts).where(
                ResourceGroupRow.name.in_(resource_group_names)
            )
            result = await db_sess.execute(stmt)

            cleanup_configs: dict[str, ResourceGroupCleanupConfig] = {}
            for row in result:
                cleanup_configs[row.name] = ResourceGroupCleanupConfig(
                    resource_group_name=row.name,
                    cleanup_target_statuses=[
                        RouteHealthStatus(status.value)
                        for status in row.scheduler_opts.route_cleanup_target_statuses
                    ],
                )

            return cleanup_configs

    async def search_deployments_with_last_history(
        self,
        *,
        searcher: DeploymentInfoSearcher,
        category: DeploymentHandlerCategory,
    ) -> list[DeploymentWithHistory]:
        """Search deployments via ``searcher`` and attach the last history
        row in ``category`` to each result.

        Returns :class:`DeploymentWithHistory` where ``last_history`` is
        the most recent ``deployment_history`` entry whose
        ``handler_category`` matches, or ``None`` if no such row exists.
        The coordinator is responsible for comparing
        ``last_history.phase`` against the current handler name when it
        needs to decide whether to carry attempts forward.
        """
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
            deployments = await self._attach_revisions_and_policy(r, result.items)
        if not deployments:
            return []
        async with self._begin_readonly_session_read_committed() as db_sess:
            history_map = await self._get_last_deployment_histories_by_category(
                db_sess, [info.id for info in deployments], category=category
            )
        results: list[DeploymentWithHistory] = []
        for info in deployments:
            history_row = history_map.get(info.id)
            last_history: DeploymentLastHistory | None = None
            if history_row is not None:
                last_history = DeploymentLastHistory(
                    id=history_row.id,
                    phase=history_row.phase,
                    attempts=history_row.attempts,
                    started_at=history_row.created_at,
                    error_code=history_row.error_code,
                    to_status=history_row.to_status,
                )
            results.append(DeploymentWithHistory(deployment_info=info, last_history=last_history))
        return results

    async def update_endpoint_lifecycle(
        self,
        endpoint_id: DeploymentID,
        lifecycle: EndpointLifecycle,
    ) -> bool:
        """Update endpoint lifecycle status.

        Transitioning to ``DESTROYING`` also wipes any access tokens
        bound to the endpoint in the same transaction, so a destroyed
        deployment cannot be re-authenticated against once the routes
        are torn down.
        """
        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .update(EndpointRow)
                .where(EndpointRow.id == endpoint_id)
                .values(EndpointRow.lifecycle_values(lifecycle))
            )
            result = await db_sess.execute(query)
            updated = cast(CursorResult[Any], result).rowcount > 0
            if updated and lifecycle == EndpointLifecycle.DESTROYING:
                await db_sess.execute(
                    sa.delete(EndpointTokenRow).where(EndpointTokenRow.endpoint == endpoint_id)
                )
            return updated

    async def get_modified_endpoint(
        self,
        endpoint_id: DeploymentID,
        updater: DeploymentUpdater,
    ) -> DeploymentInfo:
        """Get modified endpoint without applying changes.

        Args:
            endpoint_id: ID of the endpoint to modify
            updater: Updater carrying the partial updates

        Returns:
            DeploymentInfo: Modified deployment information

        Raises:
            EndpointNotFound: If the endpoint does not exist
        """
        async with self._reconcile_ops.read_ops() as r:
            loaded = await self._get_deployment_info(r, endpoint_id)
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(EndpointRow).where(EndpointRow.id == endpoint_id)
            result = await db_sess.execute(query)
            existing_row: EndpointRow | None = result.scalar_one_or_none()

            if not existing_row:
                raise EndpointNotFound(f"Endpoint {endpoint_id} not found")

            # Apply the values to the loaded row without writing them.
            for column, value in updater.build_values().items():
                setattr(existing_row, column, value)
            return existing_row.to_bare_deployment_info().with_revisions_and_policy(
                current_revision_id=loaded.current_revision_id,
                deploying_revision_id=loaded.deploying_revision_id,
                current_revision=loaded.current_revision,
                deploying_revision=loaded.deploying_revision,
                policy=loaded.policy,
            )

    async def update_endpoint_with_spec(
        self,
        updater: DeploymentUpdater,
    ) -> DeploymentInfo:
        """Update endpoint using an update spec.

        Args:
            updater: Update spec carrying the endpoint id

        Returns:
            DeploymentInfo: Updated deployment information

        Raises:
            EndpointNotFound: If the endpoint does not exist
        """
        async with self._reconcile_ops.write_ops() as w:
            result = await w.update_data(updater)
        if result is None:
            raise EndpointNotFound(f"Endpoint {updater.deployment_id} not found")
        async with self._reconcile_ops.read_ops() as r:
            return await self._get_deployment_info(r, updater.deployment_id)

    async def update_endpoint_lifecycle_bulk(
        self,
        endpoint_ids: list[DeploymentID],
        prevoius_statuses: list[EndpointLifecycle],
        new_status: EndpointLifecycle,
    ) -> None:
        """Update lifecycle status for multiple endpoints."""
        if not endpoint_ids:
            return

        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .update(EndpointRow)
                .where(
                    sa.and_(
                        EndpointRow.id.in_(endpoint_ids),
                        EndpointRow.lifecycle_stage.in_(prevoius_statuses),
                    )
                )
                .values(EndpointRow.lifecycle_values(new_status))
            )
            await db_sess.execute(query)

    async def update_endpoint_lifecycle_bulk_with_history(
        self,
        batch_updaters: Sequence[EndpointLifecycleBatchUpdater],
        *,
        new_histories: Sequence[DeploymentHistoryToCreate],
        merge_history_ids: Sequence[uuid.UUID],
    ) -> int:
        """Update lifecycle status and record history in same transaction.

        The caller (coordinator) is responsible for deciding which new
        history specs should merge onto an existing row (by passing
        ``merge_history_ids``) versus insert a fresh row. This method
        is a pure writer — no re-query of prior history happens inside.

        Args:
            batch_updaters: Batch update specs for endpoint-status updates.
            new_histories: History rows to INSERT, each under its deployment.
            merge_history_ids: Existing history-row ids whose
                ``attempts`` should be incremented.

        Returns:
            Total number of endpoint rows updated.
        """
        if not batch_updaters:
            return 0

        async with self._reconcile_ops.write_ops() as w:
            total_updated = 0
            # 1. Execute all status updates
            for batch_updater in batch_updaters:
                updated = await w.batch_update_in_global(batch_updater)
                total_updated += len(updated)

            # 2. Count the transitions that recur onto an existing row
            if merge_history_ids:
                await w.batch_update_in_global(
                    DeploymentHistoryAttemptUpdater(history_ids=merge_history_ids)
                )

            # 3. Record the rest as new rows
            if new_histories:
                await w.atomic_create_fields([
                    FieldToCreate(owner_id=history.deployment_id, creator=history.creator)
                    for history in new_histories
                ])

            return total_updated

    async def _get_last_deployment_histories_by_category(
        self,
        db_sess: SASession,
        deployment_ids: Sequence[DeploymentID],
        *,
        category: DeploymentHandlerCategory,
    ) -> dict[DeploymentID, DeploymentHistoryRow]:
        """Return the most recent history row in ``category`` for each
        deployment id."""
        if not deployment_ids:
            return {}

        query = (
            sa
            .select(DeploymentHistoryRow)
            .where(
                DeploymentHistoryRow.deployment_id.in_(deployment_ids),
                DeploymentHistoryRow.handler_category == category,
            )
            .distinct(DeploymentHistoryRow.deployment_id)
            .order_by(
                DeploymentHistoryRow.deployment_id,
                DeploymentHistoryRow.created_at.desc(),
            )
        )
        result = await db_sess.execute(query)
        rows = result.scalars().all()
        return {DeploymentID(row.deployment_id): row for row in rows}

    async def get_db_now(self) -> datetime:
        """Get current database server time."""
        async with self._begin_readonly_session_read_committed() as db_sess:
            result = await db_sess.execute(sa.select(sa.func.now()))
            return result.scalar_one()

    async def delete_endpoint_with_routes(
        self,
        endpoint_id: DeploymentID,
    ) -> bool:
        """Delete an endpoint; its routes and policy cascade with it."""
        async with self._reconcile_ops.write_ops() as w:
            return await w.purge_entity(DeploymentPurger(deployment_id=endpoint_id)) is not None

    # AutoScalingRule operations

    async def create_autoscaling_rule(
        self,
        endpoint_id: DeploymentID,
        creator: AutoScalingRuleCreator,
    ) -> AutoScalingRule:
        """Create a new autoscaling rule for an endpoint."""
        async with self._begin_session_read_committed() as db_sess:
            # First get the endpoint to ensure it exists
            query = sa.select(EndpointRow).where(EndpointRow.id == endpoint_id)
            result = await db_sess.execute(query)
            endpoint = result.scalar_one_or_none()
            if not endpoint:
                raise EndpointNotFound(f"Endpoint {endpoint_id} not found")

            row = EndpointAutoScalingRuleRow(
                endpoint=endpoint_id,
                metric_source=creator.condition.metric_source,
                metric_name=creator.condition.metric_name,
                min_threshold=creator.condition.scale_down_threshold,
                max_threshold=creator.condition.scale_up_threshold,
                step_size=creator.action.step_size,
                cooldown_seconds=creator.action.cooldown_seconds,
                min_replicas=creator.action.min_replicas,
                max_replicas=creator.action.max_replicas,
                prometheus_query_preset_id=creator.condition.prometheus_query_preset_id,
            )
            db_sess.add(row)
            await db_sess.flush()
            return row.to_autoscaling_rule()

    async def list_autoscaling_rules(
        self,
        endpoint_id: DeploymentID,
    ) -> list[AutoScalingRule]:
        """List all autoscaling rules for an endpoint."""
        async with self._begin_readonly_session_read_committed() as db_sess:
            # First get the endpoint to ensure it exists
            query = sa.select(EndpointRow).where(EndpointRow.id == endpoint_id)
            result = await db_sess.execute(query)
            endpoint = result.scalar_one_or_none()
            if not endpoint:
                raise EndpointNotFound(f"Endpoint {endpoint_id} not found")
            rules_query = sa.select(EndpointAutoScalingRuleRow).where(
                EndpointAutoScalingRuleRow.endpoint == endpoint_id
            )
            rules_result = await db_sess.execute(rules_query)
            rows = rules_result.scalars().all()
            return [row.to_autoscaling_rule() for row in rows]

    async def update_autoscaling_rule(
        self,
        rule_id: uuid.UUID,
        modifier: AutoScalingRuleModifier,
    ) -> AutoScalingRule:
        """Update an existing autoscaling rule."""
        updates = modifier.fields_to_update()

        if not updates:
            raise NoUpdatesToApply(f"No updates to apply for autoscaling rule {rule_id}")

        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .update(EndpointAutoScalingRuleRow)
                .where(EndpointAutoScalingRuleRow.id == rule_id)
                .values(**updates)
                .returning(EndpointAutoScalingRuleRow)
            )
            result = await db_sess.execute(query)
            updated_row: EndpointAutoScalingRuleRow | None = result.scalar_one_or_none()

            if not updated_row:
                raise AutoScalingRuleNotFound(f"Autoscaling rule {rule_id} not found")
            return updated_row.to_autoscaling_rule()

    async def delete_autoscaling_rule(
        self,
        rule_id: uuid.UUID,
    ) -> bool:
        """Delete an autoscaling rule."""
        async with self._begin_session_read_committed() as db_sess:
            query = sa.delete(EndpointAutoScalingRuleRow).where(
                EndpointAutoScalingRuleRow.id == rule_id
            )
            result = await db_sess.execute(query)
            return cast(CursorResult[Any], result).rowcount > 0

    async def bulk_delete_autoscaling_rules(
        self,
        rule_ids: list[uuid.UUID],
    ) -> list[uuid.UUID]:
        """Delete multiple autoscaling rules and return the IDs that were actually deleted."""
        if not rule_ids:
            return []
        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .delete(EndpointAutoScalingRuleRow)
                .where(EndpointAutoScalingRuleRow.id.in_(rule_ids))
                .returning(EndpointAutoScalingRuleRow.id)
            )
            result = await db_sess.execute(query)
            return [row[0] for row in result.fetchall()]

    # New Model Deployment Auto-scaling Rule methods (using new types)

    async def _ensure_prometheus_query_preset_exists(
        self, db_sess: SASession, preset_id: PrometheusQueryPresetID
    ) -> None:
        query = sa.select(PrometheusQueryPresetRow.id).where(
            PrometheusQueryPresetRow.id == preset_id
        )
        if await db_sess.scalar(query) is None:
            raise PrometheusQueryPresetNotFound(f"Prometheus query preset {preset_id} not found")

    async def create_model_deployment_autoscaling_rule(
        self,
        creator: ModelDeploymentAutoScalingRuleCreator,
    ) -> ModelDeploymentAutoScalingRuleData:
        """Create a new autoscaling rule using ModelDeployment types."""
        async with self._begin_session_read_committed() as db_sess:
            # First get the endpoint to ensure it exists
            query = sa.select(EndpointRow).where(EndpointRow.id == creator.model_deployment_id)
            result = await db_sess.execute(query)
            endpoint = result.scalar_one_or_none()
            if not endpoint:
                raise EndpointNotFound(f"Endpoint {creator.model_deployment_id} not found")
            if creator.prometheus_query_preset_id is not None:
                await self._ensure_prometheus_query_preset_exists(
                    db_sess, PrometheusQueryPresetID(creator.prometheus_query_preset_id)
                )

            row = EndpointAutoScalingRuleRow(
                endpoint=creator.model_deployment_id,
                metric_source=creator.metric_source,
                metric_name=creator.metric_name,
                min_threshold=creator.min_threshold,
                max_threshold=creator.max_threshold,
                step_size=creator.step_size,
                cooldown_seconds=creator.time_window,
                min_replicas=creator.min_replicas,
                max_replicas=creator.max_replicas,
                prometheus_query_preset_id=creator.prometheus_query_preset_id,
            )
            db_sess.add(row)
            await db_sess.flush()
            return AutoScalingRuleSearchableFields.own.to_data(row)

    async def update_model_deployment_autoscaling_rule(
        self,
        rule_id: uuid.UUID,
        modifier: ModelDeploymentAutoScalingRuleModifier,
    ) -> ModelDeploymentAutoScalingRuleData:
        """Update an autoscaling rule using ModelDeployment types."""
        async with self._begin_session_read_committed() as db_sess:
            query = sa.select(EndpointAutoScalingRuleRow).where(
                EndpointAutoScalingRuleRow.id == rule_id
            )
            result = await db_sess.execute(query)
            row = result.scalar_one_or_none()

            if not row:
                raise AutoScalingRuleNotFound(f"Autoscaling rule {rule_id} not found")
            prometheus_query_preset_id = modifier.prometheus_query_preset_id.optional_value()
            if prometheus_query_preset_id is not None:
                await self._ensure_prometheus_query_preset_exists(
                    db_sess, PrometheusQueryPresetID(prometheus_query_preset_id)
                )

            for column_name, value in modifier.fields_to_update().items():
                setattr(row, column_name, value)
            await db_sess.flush()
            return AutoScalingRuleSearchableFields.own.to_data(row)

    async def list_model_deployment_autoscaling_rules(
        self,
        endpoint_id: DeploymentID,
    ) -> list[ModelDeploymentAutoScalingRuleData]:
        """List all autoscaling rules for an endpoint using ModelDeployment types."""
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(EndpointAutoScalingRuleRow).where(
                EndpointAutoScalingRuleRow.endpoint == endpoint_id
            )
            result = await db_sess.execute(query)
            rows = result.scalars().all()
            return [AutoScalingRuleSearchableFields.own.to_data(row) for row in rows]

    async def get_model_deployment_autoscaling_rule(
        self,
        rule_id: uuid.UUID,
    ) -> ModelDeploymentAutoScalingRuleData:
        """Get a single autoscaling rule by ID using ModelDeployment types."""
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(EndpointAutoScalingRuleRow).where(
                EndpointAutoScalingRuleRow.id == rule_id
            )
            result = await db_sess.execute(query)
            row = result.scalar_one_or_none()
            if not row:
                raise AutoScalingRuleNotFound(f"Autoscaling rule {rule_id} not found")
            return AutoScalingRuleSearchableFields.own.to_data(row)

    # Route operations

    async def create_route(
        self,
        deployment_id: DeploymentID,
        creator: ReplicaCreator,
    ) -> uuid.UUID:
        """Create a new route using the provided creator.

        The creator is built at the upper layer (service/action) and injected here.
        This method only executes the creator.
        """
        async with self._reconcile_ops.write_ops() as w:
            route = await w.create_field(deployment_id, creator)
            return route.id

    async def get_routes_by_endpoint(
        self,
        endpoint_id: DeploymentID,
    ) -> list[RouteData]:
        """Get all routes for an endpoint."""
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(RoutingRow).where(RoutingRow.endpoint == endpoint_id)
            result = await db_sess.execute(query)
            rows = result.scalars().all()

            return [
                RouteData(
                    route_id=row.id,
                    deployment_id=row.endpoint,
                    session_id=SessionId(row.session) if row.session else None,
                    status=row.status,
                    health_status=row.health_status,
                    traffic_ratio=row.traffic_ratio,
                    created_at=row.created_at,
                    revision_id=DeploymentRevisionID(row.revision),
                    traffic_status=row.traffic_status,
                    health_check=row.health_check,
                    termination_grace_period=row.termination_grace_period,
                    replica_host=row.replica_host,
                    replica_port=row.replica_port,
                    updated_at=row.updated_at,
                    sub_status=row.sub_status,
                    error_data=row.error_data or {},
                )
                for row in rows
            ]

    async def update_route(
        self,
        updater: ReplicaUpdater,
    ) -> bool:
        """Update a route using the provided update spec.

        The spec is built at the upper layer (service/action) and injected here.
        This method only executes it.
        """
        async with self._reconcile_ops.write_ops() as w:
            return await w.update_data(updater) is not None

    async def update_route_status(
        self,
        route_id: uuid.UUID,
        status: RouteStatus,
        error_data: dict[str, Any] | None = None,
    ) -> bool:
        """Update route status."""
        async with self._begin_session_read_committed() as db_sess:
            values: dict[str, Any] = {"status": status}
            if error_data is not None:
                values["error_data"] = error_data

            query = sa.update(RoutingRow).where(RoutingRow.id == route_id).values(**values)
            result = await db_sess.execute(query)
            return cast(CursorResult[Any], result).rowcount > 0

    async def update_route_traffic_ratio(
        self,
        route_id: uuid.UUID,
        traffic_ratio: float,
    ) -> bool:
        """Update route traffic ratio."""
        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .update(RoutingRow)
                .where(RoutingRow.id == route_id)
                .values(traffic_ratio=traffic_ratio)
            )
            result = await db_sess.execute(query)
            return cast(CursorResult[Any], result).rowcount > 0

    async def delete_route(
        self,
        route_id: uuid.UUID,
    ) -> bool:
        """Delete a route."""
        async with self._begin_session_read_committed() as db_sess:
            query = sa.delete(RoutingRow).where(RoutingRow.id == route_id)
            result = await db_sess.execute(query)
            return cast(CursorResult[Any], result).rowcount > 0

    async def search_routes(
        self,
        searcher: RouteInfoSearcher,
    ) -> RouteSearchResult:
        """Search routes with pagination and filtering."""
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
        return RouteSearchResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def get_route(
        self,
        route_id: uuid.UUID,
    ) -> RouteInfo | None:
        """Get a route by ID.

        Args:
            route_id: ID of the route (replica)

        Returns:
            RouteInfo if found, None otherwise
        """
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(RoutingRow).where(RoutingRow.id == route_id)
            result = await db_sess.execute(query)
            row = result.scalar_one_or_none()
            if row is None:
                return None
            return ReplicaSearchableFields.own.to_route_info(row)

    async def search_legacy_endpoints(
        self,
        searcher: DeploymentInfoSearcher,
    ) -> DeploymentInfoSearchResult:
        """Search endpoints (legacy, full: includes the current/deploying
        revision rows). DO NOT USE in new code — the REST v1 surface needs the
        embedded revision; the v2 surface reads through ``DeploymentSearcher``.
        """
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
            items = await self._attach_revisions_and_policy(r, result.items)
        return DeploymentInfoSearchResult(
            items=items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def scoped_search_deployments(
        self, scoped: ScopedSearcher[EndpointRow, ModelDeploymentData]
    ) -> SearcherResult[ModelDeploymentData]:
        """A page of the deployments the scopes reach, each with its policy."""
        async with self._reconcile_ops.read_ops() as r:
            result = await r.scoped_search(scoped)
            return await self._attach_policies(r, result)

    async def global_search_deployments(
        self, global_searcher: GlobalSearcher[EndpointRow, ModelDeploymentData]
    ) -> SearcherResult[ModelDeploymentData]:
        """A page of every deployment, each with its policy."""
        async with self._reconcile_ops.read_ops() as r:
            result = await r.global_search(global_searcher)
            return await self._attach_policies(r, result)

    async def _attach_policies(
        self, r: V2ReadOps, result: SearcherResult[ModelDeploymentData]
    ) -> SearcherResult[ModelDeploymentData]:
        """``result`` with the policy of each deployment that has one."""
        policies = await self._read_policies(r, [item.id for item in result.items])
        items = [replace(item, policy=policies.get(item.id)) for item in result.items]
        return replace(result, items=items)

    async def get_endpoint_id_by_session(
        self,
        session_id: uuid.UUID,
    ) -> uuid.UUID | None:
        """
        Get endpoint ID associated with a session.

        Args:
            session_id: ID of the session

        Returns:
            Endpoint ID if found, None otherwise
        """
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(RoutingRow.endpoint).where(RoutingRow.session == session_id)
            result = await db_sess.execute(query)
            return result.scalar_one_or_none()

    async def fetch_route_service_discovery_info(
        self,
        route_ids: set[ReplicaID],
    ) -> list[RouteServiceDiscoveryInfo]:
        """Fetch service discovery information for routes.

        Joins routes with kernels and endpoints to get all necessary information
        for service discovery registration (kernel host/port, endpoint name, etc).

        Args:
            route_ids: Set of route IDs to fetch information for

        Returns:
            List of RouteServiceDiscoveryInfo containing kernel host/port and endpoint details
        """
        if not route_ids:
            return []

        async with self._begin_readonly_session_read_committed() as db_sess:
            # Join route -> session -> kernel -> endpoint to get all needed info
            query = (
                sa
                .select(
                    RoutingRow.id.label("route_id"),
                    RoutingRow.endpoint.label("endpoint_id"),
                    EndpointRow.name.label("endpoint_name"),
                    RuntimeVariantRow.name.label("runtime_variant"),
                    EndpointRow.session_owner.label("session_owner"),
                    EndpointRow.project.label("project"),
                    RoutingRow.session.label("session_id"),
                    KernelRow.id.label("kernel_id"),
                    KernelRow.kernel_host,
                    KernelRow.service_ports,
                )
                .select_from(RoutingRow)
                .join(EndpointRow, RoutingRow.endpoint == EndpointRow.id)
                .join(
                    ReplicaGroupRow,
                    EndpointRow.primary_replica_group_id == ReplicaGroupRow.id,
                )
                .join(
                    DeploymentRevisionRow,
                    ReplicaGroupRow.current_revision_id == DeploymentRevisionRow.id,
                )
                .join(
                    RuntimeVariantRow,
                    DeploymentRevisionRow.runtime_variant_id == RuntimeVariantRow.id,
                )
                .join(
                    KernelRow,
                    sa.and_(
                        KernelRow.session_id == RoutingRow.session,
                        KernelRow.cluster_role == "main",
                    ),
                )
                .where(RoutingRow.id.in_(route_ids))
            )

            result = await db_sess.execute(query)
            rows = result.all()

            # Process results
            discovery_infos: list[RouteServiceDiscoveryInfo] = []
            for row in rows:
                # Extract inference port from service_ports
                inference_port: int | None = None
                if row.service_ports:
                    for port_info in row.service_ports:
                        if port_info.get("is_inference", False):
                            host_ports = port_info.get("host_ports", [])
                            if host_ports:
                                inference_port = host_ports[0]
                            break

                if not inference_port:
                    # Skip routes without inference port
                    continue

                discovery_infos.append(
                    RouteServiceDiscoveryInfo(
                        route_id=row.route_id,
                        deployment_id=row.endpoint_id,
                        endpoint_name=row.endpoint_name,
                        runtime_variant=row.runtime_variant,
                        kernel_host=row.kernel_host,
                        kernel_port=inference_port,
                        session_owner=row.session_owner,
                        project=row.project,
                        session_id=SessionID(row.session_id),
                        kernel_id=KernelID(row.kernel_id),
                    )
                )

            return discovery_infos

    async def _fetch_endpoint_and_routes(
        self,
        db_sess: SASession,
        endpoint_id: DeploymentID,
    ) -> EndpointWithRoutesRawData | None:
        """Fetch endpoint and routes from database."""
        # Fetch endpoint
        endpoint_query = sa.select(EndpointRow).where(EndpointRow.id == endpoint_id)
        endpoint_result = await db_sess.execute(endpoint_query)
        endpoint_row = endpoint_result.scalar_one_or_none()

        if not endpoint_row:
            return None

        # Fetch routes for this endpoint
        routes_query = sa.select(RoutingRow).where(RoutingRow.endpoint == endpoint_id)
        routes_result = await db_sess.execute(routes_query)
        route_rows = routes_result.scalars().all()

        return EndpointWithRoutesRawData(
            endpoint_row=endpoint_row,
            route_rows=list(route_rows),
        )

    # Additional methods for DeploymentExecutor

    async def get_endpoints_with_autoscaling_rules(
        self,
    ) -> list[DeploymentInfoWithAutoScalingRules]:
        """Get endpoints that have autoscaling rules."""
        async with self._begin_readonly_session_read_committed() as db_sess:
            # Fetch endpoints that have autoscaling rules
            query = (
                sa
                .select(EndpointRow.id)
                .where(EndpointRow.lifecycle_stage.in_(EndpointLifecycle.need_scaling_states()))
                .join(
                    EndpointAutoScalingRuleRow,
                    EndpointRow.id == EndpointAutoScalingRuleRow.endpoint,
                )
                .distinct()
            )
            endpoint_ids: list[DeploymentID] = list(await db_sess.scalars(query))
            if not endpoint_ids:
                return []
            # Fetch all rules for these endpoints
            rules_query = sa.select(EndpointAutoScalingRuleRow).where(
                EndpointAutoScalingRuleRow.endpoint.in_(endpoint_ids)
            )
            rules_result = await db_sess.execute(rules_query)
            rule_rows: Sequence[EndpointAutoScalingRuleRow] = rules_result.scalars().all()

            # Group rules by endpoint
            rules_by_endpoint: dict[uuid.UUID, list[AutoScalingRule]] = {}
            for rule_row in rule_rows:
                if rule_row.endpoint not in rules_by_endpoint:
                    rules_by_endpoint[rule_row.endpoint] = []
                rules_by_endpoint[rule_row.endpoint].append(rule_row.to_autoscaling_rule())

        async with self._reconcile_ops.read_ops() as r:
            deployment_infos = await self._search_deployment_infos(
                r,
                [
                    DeploymentSearchableFields.own.entity_id.filter.in_(
                        UUIDInMatchSpec(values=endpoint_ids, negated=False)
                    )
                ],
            )
        result = []
        for deployment_info in deployment_infos:
            rules = rules_by_endpoint.get(deployment_info.id, [])
            result.append(
                DeploymentInfoWithAutoScalingRules(
                    deployment_info=deployment_info,
                    rules=rules,
                )
            )
        return result

    async def batch_update_desired_replicas(
        self,
        updates: dict[uuid.UUID, int],
    ) -> None:
        """Batch update desired replicas for multiple endpoints."""
        if not updates:
            return

        async with self._begin_session_read_committed() as db_sess:
            for endpoint_id, desired_replicas in updates.items():
                query = (
                    sa
                    .update(EndpointRow)
                    .where(
                        sa.and_(
                            EndpointRow.id == endpoint_id,
                            EndpointRow.lifecycle_stage.in_(EndpointLifecycle.active_states()),
                        )
                    )
                    .values(desired_replicas=desired_replicas)
                )
                await db_sess.execute(query)

    async def update_autoscaling_rule_triggered(
        self,
        rule_id: uuid.UUID,
        triggered_at: datetime,
    ) -> bool:
        """Update the last triggered time for an autoscaling rule."""
        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .update(EndpointAutoScalingRuleRow)
                .where(EndpointAutoScalingRuleRow.id == rule_id)
                .values(last_triggered_at=triggered_at)
            )
            result = await db_sess.execute(query)
            return cast(CursorResult[Any], result).rowcount > 0

    async def fetch_kernels_by_session_ids(
        self,
        session_ids: list[SessionId],
    ) -> list[tuple[KernelId, SessionId]]:
        """Fetch kernel IDs and their session IDs for given sessions.

        Args:
            session_ids: List of session IDs

        Returns:
            List of (kernel_id, session_id) tuples
        """
        if not session_ids:
            return []

        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(
                KernelRow.id,
                KernelRow.session_id,
            ).where(KernelRow.session_id.in_(session_ids))

            result = await db_sess.execute(query)
            return [(KernelId(row[0]), SessionId(row[1])) for row in result]

    async def _resolve_group_id(
        self,
        db_sess: SASession,
        domain_name: str,
        group_name: str,
    ) -> uuid.UUID | None:
        """Private method to resolve group ID."""
        query = sa.select(ProjectRow.id).where(
            sa.and_(
                ProjectRow.domain_name == domain_name,
                ProjectRow.name == group_name,
            )
        )
        result = await db_sess.execute(query)
        return result.scalar_one_or_none()

    async def get_vfolder_by_id(
        self,
        vfolder_id: uuid.UUID,
    ) -> VFolderLocation:
        """Get vfolder location information by ID.

        Args:
            vfolder_id: ID of the vfolder

        Returns:
            VFolderLocation if found, None otherwise
        """
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(VFolderRow).where(VFolderRow.id == vfolder_id)
            result = await db_sess.execute(query)
            row: VFolderRow | None = result.scalar_one_or_none()
            if row is None:
                raise VFolderNotFound(f"VFolder {vfolder_id} not found")
            return VFolderLocation(
                id=row.id,
                quota_scope_id=row.quota_scope_id,
                host=row.host,
                ownership_type=row.ownership_type,
                usage_mode=row.usage_mode,
            )

    async def fetch_resource_group_proxy_targets(
        self,
        resource_group: set[str],
    ) -> Mapping[str, ResourceGroupProxyTarget | None]:
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = (
                sa
                .select(
                    resource_groups.c.name,
                    resource_groups.c.wsproxy_addr,
                    resource_groups.c.wsproxy_api_token,
                )
                .select_from(resource_groups)
                .where(resource_groups.c.name.in_(resource_group))
            )
            result = await db_sess.execute(query)
            rows = result.all()
            if not rows:
                raise ResourceGroupNotFound(
                    f"Scaling group proxy target not found for groups: {resource_group}"
                )
            resource_group_targets: defaultdict[str, ResourceGroupProxyTarget | None] = defaultdict(
                lambda: None
            )
            for row in rows:
                if row.wsproxy_addr is None or row.wsproxy_api_token is None:
                    continue
                resource_group_targets[row.name] = ResourceGroupProxyTarget(
                    addr=row.wsproxy_addr,
                    api_token=row.wsproxy_api_token,
                )
            return resource_group_targets

    async def fetch_auto_scaling_rules_by_deployment_ids(
        self,
        deployment_ids: set[DeploymentID],
    ) -> Mapping[DeploymentID, list[AutoScalingRule]]:
        """Fetch autoscaling rules for given deployment IDs."""
        if not deployment_ids:
            return {}

        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(EndpointAutoScalingRuleRow).where(
                EndpointAutoScalingRuleRow.endpoint.in_(deployment_ids)
            )
            result = await db_sess.execute(query)
            rows: Sequence[EndpointAutoScalingRuleRow] = result.scalars().all()

            rules_by_deployment: defaultdict[DeploymentID, list[AutoScalingRule]] = defaultdict(
                list
            )
            for row in rows:
                rules_by_deployment[row.endpoint].append(row.to_autoscaling_rule())

            return rules_by_deployment

    async def fetch_active_routes_by_deployment_ids(
        self,
        deployment_ids: set[DeploymentID],
    ) -> Mapping[DeploymentID, list[RouteInfo]]:
        """Fetch routes for given deployment IDs."""
        if not deployment_ids:
            return {}

        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(RoutingRow).where(
                sa.and_(
                    RoutingRow.endpoint.in_(deployment_ids),
                    RoutingRow.status.in_(RouteStatus.active_route_statuses()),
                )
            )
            result = await db_sess.execute(query)
            rows: Sequence[RoutingRow] = result.scalars().all()
            routes_by_deployment: defaultdict[DeploymentID, list[RouteInfo]] = defaultdict(list)
            for row in rows:
                routes_by_deployment[row.endpoint].append(
                    ReplicaSearchableFields.own.to_route_info(row)
                )
            return routes_by_deployment

    # Route operations

    async def search_route_datas(
        self,
        *,
        searcher: RouteDataSearcher,
    ) -> list[RouteData]:
        """Search routes.

        The caller composes ``searcher`` with every filter that applies
        (lifecycle / health / traffic_status / endpoint id set, etc.).
        Pagination is part of the searcher — pass ``NoPagination`` for
        unbounded scans.
        """
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
        return list(result.items)

    async def search_route_datas_with_last_history(
        self,
        *,
        searcher: RouteDataSearcher,
        category: RouteHandlerCategory,
    ) -> list[RouteData]:
        """Search routes and attach the last history row per ``category``.

        Mirrors :meth:`search_deployments_with_last_history` for the route layer.
        ``last_transition_at`` on each :class:`RouteData` is the ``created_at``
        of the most recent history record matching the given category, or
        ``None`` if no history exists yet.
        """
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
        routes = result.items
        if not routes:
            return []
        async with self._begin_readonly_session_read_committed() as db_sess:
            history_map = await self._get_last_route_histories_by_category(
                db_sess, [route.route_id for route in routes], category=category
            )
        return [
            replace(
                route,
                last_transition_at=history_map[route.route_id].created_at
                if route.route_id in history_map
                else None,
            )
            for route in routes
        ]

    async def update_route_status_bulk(
        self,
        route_ids: set[uuid.UUID],
        previous_statuses: list[RouteStatus],
        new_status: RouteStatus,
    ) -> None:
        """Update status for multiple routes.

        Args:
            route_ids: IDs of routes to update
            previous_statuses: Current statuses to validate against
            new_status: New status to set
        """
        if not route_ids:
            return

        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .update(RoutingRow)
                .where(
                    sa.and_(
                        RoutingRow.id.in_(route_ids),
                        RoutingRow.status.in_(previous_statuses),
                    )
                )
                .values(status=new_status)
            )
            await db_sess.execute(query)

    async def update_route_status_bulk_with_history(
        self,
        batch_updaters: Sequence[ReplicaBatchUpdater],
        histories: Sequence[RouteHistoryToCreate],
    ) -> int:
        """Update route status and record history in same transaction.

        A repeated transition is counted onto the replica's latest history row
        instead of inserting another; the transition write reads that row within
        this transaction.

        Args:
            batch_updaters: Batch update specs for status updates
            histories: The transition of each replica, under its deployment

        Returns:
            Total number of rows updated
        """
        if not batch_updaters:
            return 0

        async with self._reconcile_ops.write_ops() as w:
            total_updated = 0
            for batch_updater in batch_updaters:
                updated = await w.batch_update_in_global(batch_updater)
                total_updated += len(updated)

            await w.apply_transitions([
                ReconcileTransition(
                    owner_id=history.deployment_id,
                    history_creator=history.creator,
                    match_conditions=[
                        RouteHistorySearchableFields.own.route_id.filter.equals(
                            UUIDEqualMatchSpec(value=history.creator.route_id, negated=False)
                        )
                    ],
                )
                for history in histories
            ])
            return total_updated

    async def record_route_waits(
        self,
        waits: Mapping[ReplicaID, ReplicaWaitData | None],
    ) -> int:
        """Record why each provisioning route waits to be placed; None clears the wait.

        Replaces the route's ``error_data``: a provisioning route holds no failure.
        """
        if not waits:
            return 0
        async with self._reconcile_ops.write_ops() as w:
            total_updated = 0
            for route_id, wait in waits.items():
                updated = await w.batch_update_in_global(
                    ReplicaBatchUpdater(
                        replica_ids=[route_id],
                        error_data=OptionalState.update(RouteErrorData(wait=wait)),
                    )
                )
                total_updated += len(updated)
            return total_updated

    async def _get_last_route_histories_by_category(
        self,
        db_sess: SASession,
        route_ids: list[ReplicaID],
        category: RouteHandlerCategory,
    ) -> dict[ReplicaID, RouteHistoryRow]:
        """Get last history records per route filtered by handler category."""
        if not route_ids:
            return {}

        query = (
            sa
            .select(RouteHistoryRow)
            .where(
                RouteHistoryRow.route_id.in_(route_ids),
                RouteHistoryRow.category == category,
            )
            .distinct(RouteHistoryRow.route_id)
            .order_by(
                RouteHistoryRow.route_id,
                RouteHistoryRow.created_at.desc(),
            )
        )
        result = await db_sess.execute(query)
        rows = result.scalars().all()
        return {row.route_id: row for row in rows}

    async def mark_terminating_route_status_bulk(
        self,
        route_ids: set[uuid.UUID],
    ) -> None:
        """
        Mark routes as TERMINATING.

        Args:
            route_ids: IDs of routes to update
            previous_statuses: Current statuses to validate against
            new_status: New status to set
        """
        if not route_ids:
            return
        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .update(RoutingRow)
                .where(
                    RoutingRow.id.in_(route_ids),
                )
                .values(status=RouteStatus.TERMINATING)
            )
            await db_sess.execute(query)

    async def update_desired_replicas_bulk(
        self,
        replica_updates: Mapping[uuid.UUID, int],
    ) -> None:
        """Batch update desired replicas for multiple endpoints."""
        if not replica_updates:
            return

        async with self._begin_session_read_committed() as db_sess:
            for endpoint_id, desired_replicas in replica_updates.items():
                query = (
                    sa
                    .update(EndpointRow)
                    .where(
                        sa.and_(
                            EndpointRow.id == endpoint_id,
                            EndpointRow.lifecycle_stage.in_(EndpointLifecycle.active_states()),
                        )
                    )
                    .values(desired_replicas=desired_replicas)
                )
                await db_sess.execute(query)

    async def update_endpoint_url(
        self,
        endpoint_id: DeploymentID,
        url: str,
    ) -> None:
        """Update a single endpoint's registered URL.

        Args:
            endpoint_id: Endpoint UUID
            url: The registered endpoint URL
        """
        async with self._begin_session_read_committed() as db_sess:
            query = sa.update(EndpointRow).where(EndpointRow.id == endpoint_id).values(url=url)
            await db_sess.execute(query)

    async def update_route_sessions(
        self,
        route_session_ids: Mapping[uuid.UUID, SessionId],
    ) -> None:
        """Update session IDs for multiple routes.

        Args:
            route_session_ids: Mapping of route IDs to new session IDs
        """
        if not route_session_ids:
            return

        async with self._begin_session_read_committed() as db_sess:
            for route_id, session_id in route_session_ids.items():
                query = (
                    sa
                    .update(RoutingRow)
                    .where(sa.and_(RoutingRow.id == route_id, RoutingRow.session.is_(None)))
                    .values(session=session_id)
                )
                await db_sess.execute(query)
                # Mirror the binding onto the session: point replica_id at the
                # route it now serves. Self-guarding via EXISTS so it only fires
                # when this route is actually bound to this session (never a route
                # serving another), and `replica_id IS NULL` keeps first-bind-wins
                # to match the migration backfill.
                await db_sess.execute(
                    sa
                    .update(SessionRow)
                    .where(
                        sa.and_(
                            SessionRow.id == session_id,
                            SessionRow.replica_id.is_(None),
                            sa.exists().where(
                                sa.and_(
                                    RoutingRow.id == route_id,
                                    RoutingRow.session == session_id,
                                )
                            ),
                        )
                    )
                    .values(replica_id=route_id)
                )

    async def fetch_kernel_connection_info(
        self,
        session_ids: list[SessionId],
    ) -> dict[SessionId, tuple[str, int]]:
        """Fetch kernel_host and inference port for sessions."""
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(
                KernelRow.session_id,
                KernelRow.kernel_host,
                KernelRow.service_ports,
            ).where(
                KernelRow.session_id.in_(session_ids),
                KernelRow.cluster_role == "main",
            )
            result = await db_sess.execute(query)
            info: dict[SessionId, tuple[str, int]] = {}
            for row in result:
                if not row.kernel_host or not row.service_ports:
                    continue
                for sp in row.service_ports:
                    if sp.get("is_inference"):
                        host_ports = sp.get("host_ports", [])
                        if host_ports:
                            info[SessionId(row.session_id)] = (row.kernel_host, host_ports[0])
                        break
            return info

    async def update_route_replica_info(
        self,
        updates: dict[ReplicaID, RouteSessionKernelInfo],
    ) -> None:
        """Update replica_host and replica_port for routes."""
        async with self._begin_session_read_committed() as db_sess:
            for route_id, kernel in updates.items():
                query = (
                    sa
                    .update(RoutingRow)
                    .where(RoutingRow.id == route_id)
                    .values(replica_host=kernel.replica_host, replica_port=kernel.replica_port)
                )
                await db_sess.execute(query)

    async def fetch_health_check_configs_by_revision_ids(
        self,
        revision_ids: set[DeploymentRevisionID],
    ) -> dict[DeploymentRevisionID, ModelHealthCheck | None]:
        """Fetch health check configurations for revisions.

        Reads only the ``model_definition`` column — variant-specific
        health check defaults are already baked into that column at
        revision-creation time, so no runtime dispatch by variant name
        and no other row fields are needed. SET NULL state on
        ``image`` / ``model`` does not affect this lookup.

        Returns:
            Mapping of revision_id to ModelHealthCheck (None if the
            revision has no model_definition or no health_check inside).
        """
        if not revision_ids:
            return {}

        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(
                DeploymentRevisionRow.id,
                DeploymentRevisionRow.model_definition,
            ).where(DeploymentRevisionRow.id.in_(revision_ids))
            result = await db_sess.execute(query)
            configs: dict[DeploymentRevisionID, ModelHealthCheck | None] = {}
            for revision_id, model_definition in result.all():
                configs[DeploymentRevisionID(revision_id)] = (
                    model_definition.health_check_config() if model_definition is not None else None
                )
            return configs

    async def delete_routes_by_route_ids(
        self,
        route_ids: set[uuid.UUID],
    ) -> None:
        """Delete multiple routes by their IDs.

        Args:
            route_ids: Set of route IDs to delete
        """
        if not route_ids:
            return

        async with self._begin_session_read_committed() as db_sess:
            query = sa.delete(RoutingRow).where(
                sa.and_(
                    RoutingRow.id.in_(route_ids),
                    RoutingRow.status == RouteStatus.TERMINATING,
                )
            )
            await db_sess.execute(query)

    async def _resolve_user_and_active_access_key(
        self,
        db_sess: SASession,
        user_uuid: uuid.UUID,
    ) -> _DeploymentUserResolution:
        # The default keypair, else the earliest active one. The marker is backfilled
        # only from the former main_access_key and can be absent.
        active_stmt = (
            sa
            .select(UserRow, keypairs.c.access_key)
            .select_from(sa.join(UserRow, keypairs, UserRow.uuid == keypairs.c.user))
            .where(UserRow.uuid == user_uuid)
            .where(keypairs.c.is_active.is_(True))
            .order_by(
                keypairs.c.is_default.desc(),
                keypairs.c.created_at.asc(),
                keypairs.c.access_key.asc(),
            )
            .limit(1)
        )
        row = (await db_sess.execute(active_stmt)).first()
        if row is not None:
            return _DeploymentUserResolution(
                user=row.UserRow,
                access_key=AccessKey(row.access_key),
            )
        # No active keypair — distinguish a missing user from an inactive-only user.
        user_row = (
            await db_sess.execute(sa.select(UserRow).where(UserRow.uuid == user_uuid))
        ).scalar_one_or_none()
        if user_row is None:
            raise UserNotFoundInDeployment(f"{user_uuid} not found")
        raise NoActiveKeypairForDeployment(f"{user_uuid} has no active keypair")

    async def _resolve_deployment_scope_ids(
        self,
        db_sess: SASession,
        deployment_info: DeploymentInfo,
    ) -> tuple[DomainID, ResourceGroupID]:
        domain_id = await db_sess.scalar(
            sa.select(DomainRow.id).where(DomainRow.name == deployment_info.metadata.domain)
        )
        if domain_id is None:
            raise DomainNotFound(deployment_info.metadata.domain)

        resource_group_id = await db_sess.scalar(
            sa.select(ResourceGroupRow.id).where(
                ResourceGroupRow.name == deployment_info.metadata.resource_group
            )
        )
        if resource_group_id is None:
            raise ResourceGroupNotFound(
                f"Resource group {deployment_info.metadata.resource_group!r} not found"
            )

        return DomainID(domain_id), ResourceGroupID(resource_group_id)

    async def fetch_deployment_context(
        self,
        deployment_info: DeploymentInfo,
        revision_id: DeploymentRevisionID,
    ) -> DeploymentContext:
        """Fetch all context data needed for session creation from deployment info.

        Args:
            deployment_info: Deployment information
            revision_id: Revision to use for image resolution.

        Returns:
            DeploymentContext: Context data needed for session creation
        """
        async with self._begin_readonly_session_read_committed() as db_sess:
            # Fetch created user info
            created = await self._resolve_user_and_active_access_key(
                db_sess,
                deployment_info.metadata.created_user,
            )

            # Fetch session owner info if different
            if deployment_info.metadata.session_owner != deployment_info.metadata.created_user:
                session_owner_resolution = await self._resolve_user_and_active_access_key(
                    db_sess,
                    deployment_info.metadata.session_owner,
                )
            else:
                session_owner_resolution = created

            # Use query_userinfo_from_session to get group_id and resource_policy
            # This also validates domain, group access permissions
            user_info = await query_userinfo_from_session(
                db_sess,
                created.user.uuid,
                created.access_key,
                created.user.role or UserRole.USER,
                created.user.domain_name or deployment_info.metadata.domain,
                None,  # No keypair_resource_policy
                deployment_info.metadata.domain,
                deployment_info.metadata.project,
                query_on_behalf_of=session_owner_resolution.access_key
                if session_owner_resolution.user.uuid != created.user.uuid
                else None,
            )
            group_id = user_info.group_id
            resource_policy = user_info.resource_policy

            domain_id, resource_group_id = await self._resolve_deployment_scope_ids(
                db_sess, deployment_info
            )

            revision_row = await db_sess.get(DeploymentRevisionRow, revision_id)
            if revision_row is None or revision_row.image is None:
                raise DeploymentHasNoTargetRevision(
                    f"Revision {revision_id} not found or has no image"
                )
            image_row = await db_sess.get(ImageRow, revision_row.image)
            if image_row is None:
                raise ImageNotFound(
                    f"Image {revision_row.image} of revision {revision_id} not found"
                )

            # Resolve runtime variant preset values from revision
            resolved_presets: ResolvedPresetValues | None = None
            if revision_row.preset_values:
                preset_ids = [pv.preset_id for pv in revision_row.preset_values]
                vp_stmt = sa.select(RuntimeVariantPresetRow).where(
                    RuntimeVariantPresetRow.id.in_(preset_ids)
                )
                vp_rows = (await db_sess.execute(vp_stmt)).scalars().all()
                vp_map = {row.id: row for row in vp_rows}
                resolved_environ: dict[str, str] = {}
                resolved_args: list[str] = []
                for pv in revision_row.preset_values:
                    vp = vp_map.get(pv.preset_id)
                    if vp is None:
                        continue
                    if vp.preset_target == PresetTarget.ENV:
                        resolved_environ[vp.key] = pv.value
                    elif vp.preset_target == PresetTarget.ARGS:
                        if vp.value_type == PresetValueType.FLAG:
                            if (pv.value or "").strip().lower() in ("true", "1"):
                                resolved_args.append(vp.key)
                        else:
                            resolved_args.append(vp.key)
                            resolved_args.append(pv.value)
                resolved_presets = ResolvedPresetValues(
                    environ=resolved_environ, args=resolved_args
                )

            # Build DeploymentContext
            session_owner_user = session_owner_resolution.user
            return DeploymentContext(
                created_user=UserContext(
                    uuid=created.user.uuid,
                    access_key=created.access_key,
                    role=str(created.user.role),
                    sudo_session_enabled=created.user.sudo_session_enabled or False,
                ),
                session_owner=UserContext(
                    uuid=session_owner_user.uuid,
                    access_key=session_owner_resolution.access_key,
                    role=str(session_owner_user.role),
                    sudo_session_enabled=session_owner_user.sudo_session_enabled or False,
                ),
                container_user=ContainerUserContext(
                    uid=session_owner_user.container_uid,
                    main_gid=session_owner_user.container_main_gid,
                    supplementary_gids=session_owner_user.container_gids or [],
                ),
                domain_id=domain_id,
                group_id=group_id,
                resource_group_id=resource_group_id,
                resource_policy=dict(resource_policy),
                image=ImageContext(
                    ref=image_row.image_ref,
                    labels=image_row.labels or {},
                ),
                resolved_presets=resolved_presets,
            )

    async def fetch_session_statuses_by_route_ids(
        self,
        route_ids: set[ReplicaID],
    ) -> Mapping[ReplicaID, SessionStatus | None]:
        """Fetch session statuses for multiple routes.

        Args:
            route_ids: Set of route IDs to fetch session statuses for

        Returns:
            Mapping of route_id to SessionStatus (None if no session)
        """
        if not route_ids:
            return {}

        async with self._begin_readonly_session_read_committed() as db_sess:
            # One LEFT JOIN reads the route and its session together.
            query = (
                sa
                .select(
                    RoutingRow.id,
                    SessionRow.status,
                )
                .select_from(RoutingRow)
                .outerjoin(SessionRow, RoutingRow.session == SessionRow.id)
                .where(RoutingRow.id.in_(route_ids))
            )

            result = await db_sess.execute(query)
            rows = result.all()

            status_map: dict[ReplicaID, SessionStatus | None] = {}
            for route_id, session_status in rows:
                status_map[ReplicaID(route_id)] = session_status

            return status_map

    async def fetch_route_session_group_ids(
        self,
        route_ids: set[ReplicaID],
    ) -> Mapping[ReplicaID, SessionGroupID]:
        """Resolve the SessionGroup each route inherits from its replica group.

        A replica group always owns exactly one SessionGroup, so the join
        yields at most one row per route. Routes whose ``replica_group_id``
        is NULL are absent from the mapping.
        """
        if not route_ids:
            return {}

        async with self._begin_readonly_session_read_committed() as db_sess:
            query = (
                sa
                .select(RoutingRow.id, ReplicaGroupRow.session_group_id)
                .select_from(RoutingRow)
                .join(ReplicaGroupRow, RoutingRow.replica_group_id == ReplicaGroupRow.id)
                .where(RoutingRow.id.in_(route_ids))
            )
            result = await db_sess.execute(query)
            return {
                ReplicaID(route_id): SessionGroupID(session_group_id)
                for route_id, session_group_id in result.all()
            }

    async def fetch_route_session_kernel_infos(
        self,
        route_ids: set[ReplicaID],
    ) -> Mapping[ReplicaID, RouteSessionInfo | None]:
        """Fetch session status and kernel connection info for multiple routes.

        Args:
            route_ids: Set of route IDs to fetch information for

        Returns:
            Mapping of route_id to RouteSessionInfo:
            - None → route has no session linked
            - RouteSessionInfo(status=TERMINAL, kernel=None) → session terminated
            - RouteSessionInfo(status=RUNNING, kernel=RouteSessionKernelInfo(host, port)) → ready
            - RouteSessionInfo(status=PREPARING, kernel=None) → not yet running
        """
        if not route_ids:
            return {}

        async with self._begin_readonly_session_read_committed() as db_sess:
            query = (
                sa
                .select(
                    RoutingRow.id,
                    SessionRow.status,
                    KernelRow.kernel_host,
                    KernelRow.service_ports,
                )
                .select_from(RoutingRow)
                .outerjoin(SessionRow, RoutingRow.session == SessionRow.id)
                .outerjoin(
                    KernelRow,
                    sa.and_(
                        KernelRow.session_id == RoutingRow.session,
                        KernelRow.cluster_role == "main",
                    ),
                )
                .where(RoutingRow.id.in_(route_ids))
            )

            result = await db_sess.execute(query)
            rows = result.all()

            info_map: dict[ReplicaID, RouteSessionInfo | None] = {}
            for row in rows:
                route_id = ReplicaID(row.id)
                if row.status is None:
                    info_map[route_id] = None
                    continue

                kernel: RouteSessionKernelInfo | None = None
                if row.kernel_host and row.service_ports:
                    inference_port: int | None = None
                    for port_info in row.service_ports:
                        if port_info.get("is_inference", False):
                            host_ports = port_info.get("host_ports", [])
                            if host_ports:
                                inference_port = host_ports[0]
                            break
                    if inference_port is not None:
                        kernel = RouteSessionKernelInfo(
                            replica_host=row.kernel_host,
                            replica_port=inference_port,
                        )

                info_map[route_id] = RouteSessionInfo(
                    status=row.status,
                    kernel=kernel,
                )

            return info_map

    async def fetch_route_connection_infos(
        self,
        *,
        route_searcher: RouteInfoSearcher,
    ) -> Mapping[uuid.UUID, list[AppProxyRouteEntry]]:
        """Resolve routing-table entries grouped by endpoint id.

        The caller composes ``route_searcher`` with every filter that
        applies (lifecycle / health / traffic_status / endpoint id set,
        etc.) — db_source does not impose defaults and does not take a
        separate ``endpoint_ids`` argument. The returned mapping only
        contains endpoints that actually have at least one matching
        route; the caller treats a missing key as "no traffic-receiving
        routes for this endpoint" itself.

        Reads the routes, then the sessions they name, then the main kernel of each
        session whose network address is stable. Sessions that are not
        RUNNING/CREATING are skipped because their kernel host:port is not stable.
        """
        result_map: dict[uuid.UUID, list[AppProxyRouteEntry]] = {}

        async with self._reconcile_ops.read_ops() as r:
            routes = (await r.search_in_global(route_searcher)).items
            session_ids = [route.session_id for route in routes if route.session_id is not None]
            if not session_ids:
                return result_map
            # Only sessions whose kernel network address is stable contribute
            # to the routing table; the rest will fall in on the next sync
            # cycle once they reach RUNNING.
            live_sessions = (
                await r.search_in_global(
                    SessionSearcher(
                        pagination=NoPagination(),
                        conditions=[
                            SessionSearchableFields.own.id.filter.in_(
                                UUIDInMatchSpec(values=list(session_ids), negated=False)
                            ),
                            SessionSearchableFields.own.status.filter.in_([
                                SessionStatus.RUNNING,
                                SessionStatus.CREATING,
                            ]),
                        ],
                    )
                )
            ).items
            live_session_ids = {session.id for session in live_sessions}
            route_by_session: dict[SessionId, RouteInfo] = {
                route.session_id: route
                for route in routes
                if route.session_id is not None and route.session_id in live_session_ids
            }
            if not route_by_session:
                return result_map
            main_kernels = (
                await r.search_with_scopes(
                    [
                        SessionKernelTarget(session_id=SessionID(session_id))
                        for session_id in route_by_session
                    ],
                    KernelSearcher(
                        pagination=NoPagination(),
                        conditions=[
                            KernelSearchableFields.own.cluster_role.filter.equals(
                                StringMatchSpec(
                                    value=DEFAULT_ROLE, case_insensitive=False, negated=False
                                )
                            )
                        ],
                    ),
                )
            ).items

        for kernel in main_kernels:
            session_id = SessionId(uuid.UUID(kernel.session.session_id))
            route = route_by_session.get(session_id)
            service_ports = kernel.network.service_ports
            kernel_host = kernel.network.kernel_host
            if route is None or service_ports is None or not kernel_host:
                continue
            # First inference port wins (legacy single-inference-port
            # contract preserved during the row-method removal).
            inference_port = next(
                (p for p in service_ports if p.get("is_inference")),
                None,
            )
            if inference_port is None or not inference_port.get("host_ports"):
                continue
            entry = AppProxyRouteEntry(
                session_id=session_id,
                route_id=route.route_id,
                kernel_host=kernel_host,
                kernel_port=inference_port["host_ports"][0],
            )
            result_map.setdefault(uuid.UUID(str(route.deployment_id)), []).append(entry)

        return result_map

    async def search_deployment_ids(self, *, searcher: DeploymentIDSearcher) -> list[DeploymentID]:
        """Search deployment ids.

        The caller composes filter predicates from the deployment's searchable fields,
        so every call site shows the actual selection criteria (e.g. the
        ``active`` lifecycle filter used by the route sync loop) instead
        of hiding it behind a named method.
        """
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
        return list(result.items)

    async def get_endpoint_health_check_config(
        self,
        endpoint_id: DeploymentID,
    ) -> ModelHealthCheck | None:
        """Read the endpoint's active-revision health-check config.

        Returns exactly what is persisted on the active revision's
        ``model_definition`` — the merge result from variant baseline,
        preset, yaml, and user overrides. The active revision falls back to
        the deploying revision while the initial rollout has not completed,
        so AppProxy picks up the health-check config of the spec being
        deployed. No vfolder re-reads at runtime.
        """
        async with self._begin_readonly_session_read_committed() as db_sess:
            endpoint = await db_sess.get(EndpointRow, endpoint_id)
            if endpoint is None:
                raise EndpointNotFound(str(endpoint_id))
            current_revision_ids = sa.select(ReplicaGroupRow.current_revision_id).where(
                ReplicaGroupRow.id == endpoint.primary_replica_group_id
            )
            # The current revision wins; the deploying one stands in until it is set.
            model_definition = await db_sess.scalar(
                sa
                .select(DeploymentRevisionRow.model_definition)
                .where(
                    DeploymentRevisionRow.id.in_(current_revision_ids)
                    | (DeploymentRevisionRow.id == endpoint.deploying_revision_id)
                )
                .order_by(sa.case((DeploymentRevisionRow.id.in_(current_revision_ids), 0), else_=1))
                .limit(1)
            )
            if model_definition is None:
                return None
            return model_definition.health_check_config()

    async def vfolder_mount_policy_inputs(
        self, user_id: UserID, vfolder_ids: Sequence[VFolderUUID]
    ) -> dict[VFolderUUID, MountPolicyInputs]:
        """Each named vfolder's owner and default mount level, with the user's own
        policy row over it. A missing id is absent from the mapping."""
        if not vfolder_ids:
            return {}
        async with self._db.begin_readonly_session_read_committed() as db_sess:
            rows = (
                await db_sess.execute(
                    sa
                    .select(
                        VFolderRow.id,
                        VFolderRow.user,
                        VFolderRow.default_mount_permission,
                        VFolderUserMountPolicyRow.permission,
                    )
                    .select_from(VFolderRow)
                    .outerjoin(
                        VFolderUserMountPolicyRow,
                        sa.and_(
                            VFolderUserMountPolicyRow.vfolder_id == VFolderRow.id,
                            VFolderUserMountPolicyRow.user_id == user_id,
                        ),
                    )
                    .where(VFolderRow.id.in_(list(vfolder_ids)))
                )
            ).all()
            return {
                VFolderUUID(row.id): MountPolicyInputs(
                    owner_user_id=row.user,
                    default_mount_permission=VFolderMountPolicy(row.default_mount_permission),
                    user_policy=VFolderMountPolicy(row.permission)
                    if row.permission is not None
                    else None,
                )
                for row in rows
            }

    async def get_default_architecture_from_resource_group(
        self, resource_group_name: str
    ) -> str | None:
        """Most common architecture among live agents in the scaling group.

        Used as the lowest-priority fallback when a legacy request supplies
        only the image canonical without an explicit architecture. Returns
        ``None`` when no live agents are attached.
        """
        async with self._db.begin_readonly_session_read_committed() as session:
            result = await session.execute(
                sa.select(AgentRow.architecture).where(
                    sa.and_(
                        AgentRow.scaling_group == resource_group_name,
                        AgentRow.status == AgentStatus.ALIVE,
                        AgentRow.schedulable == sa.true(),
                    )
                )
            )
            architectures = [row.architecture for row in result]
            if not architectures:
                return None
            most_common, _ = Counter(architectures).most_common(1)[0]
            return cast(str, most_common)

    async def load_legacy_model_service_deployment_read_bundle(
        self,
        runtime_variant_id: RuntimeVariantID,
        preset_id: DeploymentPresetID | None,
    ) -> LegacyRevisionCreateReadBundle:
        async with self._db.begin_readonly_session_read_committed() as session:
            variant_row = await self._fetch_runtime_variant_by_id(session, runtime_variant_id)
            preset_row, preset_slots = await self._fetch_preset_with_slots(session, preset_id)
            return LegacyRevisionCreateReadBundle(
                variant=RuntimeVariantSearchableFields.own.to_data(variant_row),
                preset=(
                    DeploymentPresetSearchableFields.own.to_data(preset_row)
                    if preset_row is not None
                    else None
                ),
                preset_resource_slots=_project_preset_slots(preset_row, preset_slots),
            )

    async def load_deployment_revision_read_bundle(
        self,
        runtime_variant_id: RuntimeVariantID,
        preset_id: DeploymentPresetID | None,
    ) -> DeploymentRevisionReadBundle:
        async with self._db.begin_readonly_session_read_committed() as session:
            variant_row = await self._fetch_runtime_variant_by_id(session, runtime_variant_id)
            preset_row, preset_slots = await self._fetch_preset_with_slots(session, preset_id)
            return DeploymentRevisionReadBundle(
                variant=RuntimeVariantSearchableFields.own.to_data(variant_row),
                preset=(
                    DeploymentPresetSearchableFields.own.to_data(preset_row)
                    if preset_row is not None
                    else None
                ),
                preset_resource_slots=_project_preset_slots(preset_row, preset_slots),
            )

    async def fetch_revision_required_slot_names(self) -> Collection[SlotName]:
        """Return the globally required resource slot names"""
        async with self._db.begin_readonly_session_read_committed() as session:
            stmt = sa.select(ResourceSlotTypeRow.slot_name).where(
                ResourceSlotTypeRow.required.is_(True)
            )
            rows = (await session.execute(stmt)).scalars().all()
        return frozenset(SlotName(slot_name) for slot_name in rows)

    @staticmethod
    async def _fetch_runtime_variant_by_id(
        session: SASession, variant_id: RuntimeVariantID
    ) -> RuntimeVariantRow:
        row = (
            await session.execute(
                sa.select(RuntimeVariantRow).where(RuntimeVariantRow.id == variant_id)
            )
        ).scalar_one_or_none()
        if row is None:
            raise RuntimeVariantNotFound()
        return row

    @staticmethod
    async def _fetch_preset_with_slots(
        session: SASession, preset_id: DeploymentPresetID | None
    ) -> tuple[DeploymentRevisionPresetRow | None, list[tuple[str, Decimal]]]:
        if preset_id is None:
            return None, []
        preset_row = (
            await session.execute(
                sa.select(DeploymentRevisionPresetRow).where(
                    DeploymentRevisionPresetRow.id == preset_id
                )
            )
        ).scalar_one_or_none()
        if preset_row is None:
            return None, []
        slot_rows = (
            (
                await session.execute(
                    sa.select(PresetResourceSlotRow).where(
                        PresetResourceSlotRow.preset_id == preset_id
                    )
                )
            )
            .scalars()
            .all()
        )
        return preset_row, [(r.slot_name, r.quantity) for r in slot_rows]

    @staticmethod
    async def _fetch_latest_revision_row(
        session: SASession, endpoint_id: DeploymentID
    ) -> DeploymentRevisionRow:
        latest_revision_id = (
            sa
            .select(DeploymentRevisionRow.id)
            .where(DeploymentRevisionRow.endpoint == endpoint_id)
            .order_by(DeploymentRevisionRow.revision_number.desc())
            .limit(1)
            .scalar_subquery()
        )
        row = (
            (
                await session.execute(
                    sa
                    .select(DeploymentRevisionRow)
                    .where(DeploymentRevisionRow.id == latest_revision_id)
                    .outerjoin(
                        DeploymentRevisionResourceSlotRow,
                        DeploymentRevisionResourceSlotRow.revision_id == DeploymentRevisionRow.id,
                    )
                    .options(contains_eager(DeploymentRevisionRow.resource_slot_rows))
                )
            )
            .unique()
            .scalar_one_or_none()
        )
        if row is None:
            raise DeploymentRevisionNotFound(f"No revisions exist for endpoint {endpoint_id}")
        return row

    # Deployment Revision Methods

    async def get_latest_revision_number(
        self,
        endpoint_id: DeploymentID,
    ) -> int | None:
        """Get the latest revision number for an endpoint.

        Returns None if no revisions exist for the endpoint.
        Service layer should call this to calculate next revision_number.
        """
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(sa.func.max(DeploymentRevisionRow.revision_number)).where(
                DeploymentRevisionRow.endpoint == endpoint_id
            )
            result = await db_sess.execute(query)
            return result.scalar()

    async def create_revision(
        self,
        deployment_id: DeploymentID,
        creator: DeploymentRevisionCreator,
    ) -> ModelRevisionData:
        """Create a new deployment revision for an endpoint.

        The Creator must contain a spec with revision_number already set.
        Service layer should calculate revision_number using get_latest_revision_number()
        before calling this method.

        If a unique constraint violation occurs, the caller should retry.

        TODO: Implement revision history pruning (similar to K8s revisionHistoryLimit).
        After creating a new revision, old revisions beyond the limit should be deleted.
        This requires adding a `revision_history_limit` column to EndpointRow.
        """
        async with self._reconcile_ops.write_ops() as w:
            return await w.create_field(deployment_id, creator)

    async def create_revision_with_next_number(
        self,
        creator: DeploymentRevisionCreator,
        endpoint_id: DeploymentID,
    ) -> ModelRevisionData:
        """Create the next revision of a deployment.

        The number is computed inside the INSERT, so no read precedes it. Two
        concurrent creates can pick the same number; the unique constraint rejects
        the loser and the insert is retried.

        TODO: Implement revision history pruning (similar to K8s revisionHistoryLimit).
        """
        for remaining_attempts in reversed(range(_REVISION_NUMBER_ATTEMPTS)):
            try:
                async with self._reconcile_ops.write_ops() as w:
                    return await w.create_field(endpoint_id, creator)
            except UniqueConstraintViolationError:
                if remaining_attempts == 0:
                    raise
        raise UnreachableError("the revision create loop always returns or raises")

    async def get_revision(
        self,
        revision_id: DeploymentRevisionID,
    ) -> ModelRevisionData:
        """Get a deployment revision by ID.

        Raises:
            DeploymentRevisionNotFound: If the revision does not exist.
        """
        async with self._db.begin_readonly_session_read_committed() as db_sess:
            query = sa.select(DeploymentRevisionRow).where(DeploymentRevisionRow.id == revision_id)
            result = await db_sess.execute(query)
            row = result.scalar_one_or_none()
            if row is None:
                raise DeploymentRevisionNotFound(f"Deployment revision {revision_id} not found")
            return ModelRevisionSearchableFields.own.to_data(row)

    async def get_revision_by_route_id(
        self,
        route_id: uuid.UUID,
    ) -> ModelRevisionData:
        """Get a deployment revision by route (replica) ID.

        Args:
            route_id: ID of the route (replica)

        Raises:
            RouteNotFound: If the route does not exist.
            DeploymentRevisionNotFound: If the route has no revision linked.
        """
        async with self._db.begin_readonly_session() as db_sess:
            route_query = sa.select(RoutingRow.revision).where(RoutingRow.id == route_id)
            result = await db_sess.execute(route_query)
            revision_id = result.scalar_one_or_none()
            if revision_id is None:
                raise DeploymentRevisionNotFound(f"Route {route_id} has no revision linked")

            revision_query = sa.select(DeploymentRevisionRow).where(
                DeploymentRevisionRow.id == revision_id
            )
            revision_result = await db_sess.execute(revision_query)
            row = revision_result.scalar_one_or_none()
            if row is None:
                raise DeploymentRevisionNotFound(f"Deployment revision {revision_id} not found")
            return ModelRevisionSearchableFields.own.to_data(row)

    async def get_current_revision(
        self,
        endpoint_id: DeploymentID,
    ) -> ModelRevisionData:
        """Get the current revision of a deployment.

        Args:
            endpoint_id: ID of the deployment endpoint

        Raises:
            EndpointNotFound: If the endpoint does not exist.
            DeploymentRevisionNotFound: If the endpoint has no current revision.
        """
        async with self._db.begin_readonly_session() as db_sess:
            # Current revision lives on the primary replica group.
            endpoint_query = (
                sa
                .select(ReplicaGroupRow.current_revision_id)
                .select_from(EndpointRow)
                .join(
                    ReplicaGroupRow,
                    EndpointRow.primary_replica_group_id == ReplicaGroupRow.id,
                )
                .where(EndpointRow.id == endpoint_id)
            )
            result = await db_sess.execute(endpoint_query)
            current_revision_id = result.scalar_one_or_none()
            if current_revision_id is None:
                raise DeploymentRevisionNotFound(f"Endpoint {endpoint_id} has no current revision")

            revision_query = sa.select(DeploymentRevisionRow).where(
                DeploymentRevisionRow.id == current_revision_id
            )
            revision_result = await db_sess.execute(revision_query)
            row = revision_result.scalar_one_or_none()
            if row is None:
                raise DeploymentRevisionNotFound(
                    f"Deployment revision {current_revision_id} not found"
                )
            return ModelRevisionSearchableFields.own.to_data(row)

    async def get_latest_revision(
        self,
        endpoint_id: DeploymentID,
    ) -> ModelRevisionData:
        """Get the latest revision (highest ``revision_number``) of a deployment.

        Unlike :meth:`get_current_revision`, this does not consult the primary
        group's ``current_revision_id``: it returns the most recently created
        revision for the endpoint regardless of activation state.

        Args:
            endpoint_id: ID of the deployment endpoint

        Raises:
            DeploymentRevisionNotFound: If no revisions exist for the endpoint.
        """
        async with self._db.begin_readonly_session() as db_sess:
            row = await self._fetch_latest_revision_row(db_sess, DeploymentID(endpoint_id))
            return ModelRevisionSearchableFields.own.to_data(row)

    async def search_revisions(
        self,
        searcher: ModelRevisionSearcher,
    ) -> RevisionSearchResult:
        """Search deployment revisions with pagination and filtering."""
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
        return RevisionSearchResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def update_endpoint(
        self,
        updater: DeploymentUpdater,
    ) -> DeploymentInfo:
        """Update an endpoint using the provided update spec.

        Returns:
            DeploymentInfo: The updated endpoint information.

        Raises:
            EndpointNotFound: If the endpoint does not exist.
        """
        async with self._reconcile_ops.write_ops() as w:
            result = await w.update_data(updater)
        if result is None:
            raise EndpointNotFound(f"Endpoint {updater.deployment_id} not found")
        async with self._reconcile_ops.read_ops() as r:
            return await self._get_deployment_info(r, updater.deployment_id)

    async def replace_deployment_options(
        self,
        deployment_id: DeploymentID,
        handler_options: DeploymentHandlerOptions,
        agent_selection_policy: AgentSelectionPolicy | None,
    ) -> DeploymentOptions:
        """Replace the ``endpoints.options`` JSONB column for a deployment
        and return the stored value (``UPDATE ... RETURNING``).

        The column is typed as :class:`PydanticColumn` so the domain model
        is persisted verbatim. This is a full-replace except the agent
        selection policy, which a ``None`` keeps as stored.

        Raises:
            EndpointNotFound: If the endpoint does not exist.
        """
        async with self._begin_session_read_committed() as db_sess:
            if agent_selection_policy is None:
                stored_options = await db_sess.scalar(
                    sa
                    .select(EndpointRow.options)
                    .where(EndpointRow.id == deployment_id)
                    .with_for_update()
                )
                if stored_options is None:
                    raise EndpointNotFound(f"Endpoint {deployment_id} not found")
                agent_selection_policy = stored_options.agent_selection_policy
            stmt = (
                sa
                .update(EndpointRow)
                .where(EndpointRow.id == deployment_id)
                .values(
                    options=DeploymentOptions(
                        handler_options=handler_options,
                        agent_selection_policy=agent_selection_policy,
                    )
                )
                .returning(EndpointRow.options)
            )
            result = await db_sess.execute(stmt)
            row = result.first()
            if row is None:
                raise EndpointNotFound(f"Endpoint {deployment_id} not found")
            stored: DeploymentOptions = row[0]
            return stored

    async def set_designated_agents(
        self,
        deployment_id: DeploymentID,
        agent_uuids: set[AgentUUID],
    ) -> None:
        """Make ``agent_uuids`` the agents the deployment designates.

        Locks the deployment row so concurrent writes run one after another.
        """
        async with self._begin_session_read_committed() as db_sess:
            locked = await db_sess.scalar(
                sa.select(EndpointRow.id).where(EndpointRow.id == deployment_id).with_for_update()
            )
            if locked is None:
                raise EndpointNotFound(f"Endpoint {deployment_id} not found")
            await db_sess.execute(
                sa.delete(DeploymentDesignatedAgentRow).where(
                    DeploymentDesignatedAgentRow.endpoint_id == deployment_id
                )
            )
            if agent_uuids:
                await db_sess.execute(
                    sa.insert(DeploymentDesignatedAgentRow),
                    [
                        {"endpoint_id": deployment_id, "agent_uuid": agent_uuid}
                        for agent_uuid in agent_uuids
                    ],
                )

    async def fetch_designated_agent_ids_by_deployment_ids(
        self,
        deployment_ids: set[DeploymentID],
    ) -> Mapping[DeploymentID, list[AgentId]]:
        """Fetch the agent ids each deployment designates, ordered by agent id.

        A deployment with none maps to ``[]``.
        """
        if not deployment_ids:
            return {}

        async with self._begin_readonly_session_read_committed() as db_sess:
            query = (
                sa
                .select(DeploymentDesignatedAgentRow.endpoint_id, AgentRow.id)
                .join(AgentRow, AgentRow.uuid == DeploymentDesignatedAgentRow.agent_uuid)
                .where(DeploymentDesignatedAgentRow.endpoint_id.in_(deployment_ids))
                .order_by(AgentRow.id)
            )
            result = await db_sess.execute(query)
            agent_ids_by_deployment: dict[DeploymentID, list[AgentId]] = {
                deployment_id: [] for deployment_id in deployment_ids
            }
            for endpoint_id, agent_id in result:
                agent_ids_by_deployment[endpoint_id].append(agent_id)
            return agent_ids_by_deployment

    async def activate_revision(
        self,
        endpoint_id: DeploymentID,
        revision_id: DeploymentRevisionID,
    ) -> tuple[DeploymentRevisionID | None, bool]:
        """Record the deploy intent and transition lifecycle to DEPLOYING.

        Writes ``endpoints.deploying_revision_id`` (the deploy intent) and
        moves the endpoint into ``DEPLOYING`` /
        ``DEPLOYING_INITIALIZING``. Overrides any previous deploy intent
        unconditionally; leftover routes from the previous rollout are
        picked up by ``RouteEvictionHandler``'s orphan-revision branch.

        Does not touch the replica groups or ``target_replica_group_id``;
        the INITIALIZING handler owns the subsequent group/route work.

        Returns:
            Tuple of (previous_current_revision_id, updated).
            ``updated=False`` means the endpoint row was not found.
        """
        async with self._begin_session_read_committed() as db_sess:
            # The previous current revision (returned to the caller) lives on
            # the primary replica group.
            previous_current_revision_id = (
                await db_sess.execute(
                    sa
                    .select(ReplicaGroupRow.current_revision_id)
                    .select_from(EndpointRow)
                    .join(
                        ReplicaGroupRow,
                        EndpointRow.primary_replica_group_id == ReplicaGroupRow.id,
                    )
                    .where(EndpointRow.id == endpoint_id)
                )
            ).scalar_one_or_none()

            result = await db_sess.execute(
                sa
                .update(EndpointRow)
                .where(EndpointRow.id == endpoint_id)
                .values(
                    deploying_revision_id=revision_id,
                    lifecycle_stage=EndpointLifecycle.DEPLOYING,
                    sub_step=DeploymentLifecycleSubStep.DEPLOYING_INITIALIZING,
                )
            )
            updated = cast(CursorResult[Any], result).rowcount > 0
            return previous_current_revision_id, updated

    async def prune_old_revisions(
        self,
        endpoint_id: DeploymentID,
        revision_history_limit: int,
    ) -> int:
        """Delete old revisions exceeding the history limit.

        Preserves:
        - The revision referenced by ``current_revision``
        - The revision referenced by ``deploying_revision``

        Revisions are ordered by revision_number descending; the newest
        ``revision_history_limit`` revisions are kept (plus the two
        protected revisions above).

        Returns the number of deleted revisions.
        """
        async with self._begin_session_read_committed() as db_sess:
            # Fetch protected revision IDs: the primary group's current
            # revision and the target group's deploying revision.
            primary_group = aliased(ReplicaGroupRow)
            target_group = aliased(ReplicaGroupRow)
            endpoint_query = (
                sa
                .select(
                    primary_group.current_revision_id,
                    target_group.target_revision_id,
                )
                .select_from(EndpointRow)
                .outerjoin(
                    primary_group,
                    EndpointRow.primary_replica_group_id == primary_group.id,
                )
                .outerjoin(
                    target_group,
                    EndpointRow.target_replica_group_id == target_group.id,
                )
                .where(EndpointRow.id == endpoint_id)
            )
            ep_result = await db_sess.execute(endpoint_query)
            ep_row = ep_result.one_or_none()
            if ep_row is None:
                return 0

            protected_ids: set[uuid.UUID] = set()
            if ep_row[0] is not None:
                protected_ids.add(ep_row[0])
            if ep_row[1] is not None:
                protected_ids.add(ep_row[1])

            # Find revisions to keep (newest N by revision_number)
            keep_query = (
                sa
                .select(DeploymentRevisionRow.id)
                .where(DeploymentRevisionRow.endpoint == endpoint_id)
                .order_by(DeploymentRevisionRow.revision_number.desc())
                .limit(revision_history_limit)
            )
            keep_result = await db_sess.execute(keep_query)
            keep_ids = {row[0] for row in keep_result.all()}

            # Union: keep the newest N + the protected revisions
            keep_ids |= protected_ids

            # Delete everything else
            delete_query = (
                sa
                .delete(DeploymentRevisionRow)
                .where(
                    DeploymentRevisionRow.endpoint == endpoint_id,
                    DeploymentRevisionRow.id.notin_(keep_ids),
                )
                .returning(DeploymentRevisionRow.id)
            )
            delete_result = await db_sess.execute(delete_query)
            deleted_count = len(delete_result.all())
            if deleted_count > 0:
                log.debug(
                    "old deployment revisions pruned",
                    deployment_id=endpoint_id,
                    deleted_count=deleted_count,
                    revision_history_limit=revision_history_limit,
                )
            return deleted_count

    async def upsert_deployment_policy(
        self,
        deployment_id: DeploymentID,
        upserter: DeploymentPolicyUpserter,
    ) -> DeploymentPolicyUpsertResult:
        """Create or update a deployment policy using ON CONFLICT."""
        async with self._reconcile_ops.write_ops() as w:
            data = await w.upsert_field_entity(deployment_id, upserter)
            return DeploymentPolicyUpsertResult(
                data=data,
                created=data.created_at == data.updated_at,
            )

    async def get_deployment_policy(
        self,
        endpoint_id: DeploymentID,
    ) -> DeploymentPolicyData:
        """Get the deployment policy for an endpoint.

        Raises:
            DeploymentPolicyNotFound: If no policy exists for the endpoint.
        """
        async with self._db.begin_readonly_session_read_committed() as db_sess:
            query = sa.select(DeploymentPolicyRow).where(
                DeploymentPolicyRow.endpoint == endpoint_id
            )
            result = await db_sess.execute(query)
            row = result.scalar_one_or_none()
            if row is None:
                raise DeploymentPolicyNotFound(
                    f"Deployment policy for endpoint {endpoint_id} not found"
                )
            return DeploymentPolicySearchableFields.own.to_data(row)

    async def delete_deployment_policy(
        self,
        purger: DeploymentPolicyPurger,
    ) -> DeploymentPolicyData | None:
        """Delete the deployment policy the spec names.

        Returns:
            The deleted policy, or None if no policy existed.
        """
        async with self._reconcile_ops.write_ops() as w:
            return await w.purge_field_entity(purger)

    # ========== Additional Search Operations ==========

    async def get_access_token(
        self,
        token_id: uuid.UUID,
    ) -> ModelDeploymentAccessTokenData:
        """Get a single access token by ID."""
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = sa.select(EndpointTokenRow).where(EndpointTokenRow.id == token_id)
            result = await db_sess.execute(query)
            row = result.scalar_one_or_none()
            if not row:
                raise EndpointTokenNotFound(f"Access token {token_id} not found")
            return ModelDeploymentAccessTokenData(
                id=row.id,
                token=row.token,
                expires_at=row.expires_at,
                created_at=row.created_at,
            )

    async def get_access_token_revocation_targets(
        self,
        token_ids: list[uuid.UUID],
    ) -> list[AccessTokenRevocationTarget]:
        """Get each existing access token with its deployment's resource group."""
        if not token_ids:
            return []
        async with self._begin_readonly_session_read_committed() as db_sess:
            query = (
                sa
                .select(EndpointTokenRow.token, EndpointRow.resource_group)
                .join(EndpointRow, EndpointTokenRow.endpoint == EndpointRow.id)
                .where(EndpointTokenRow.id.in_(token_ids))
            )
            result = await db_sess.execute(query)
            return [
                AccessTokenRevocationTarget(token=row.token, resource_group=row.resource_group)
                for row in result.all()
            ]

    async def delete_access_token(
        self,
        token_id: uuid.UUID,
    ) -> bool:
        """Delete an access token."""
        async with self._begin_session_read_committed() as db_sess:
            query = sa.delete(EndpointTokenRow).where(EndpointTokenRow.id == token_id)
            result = await db_sess.execute(query)
            return cast(CursorResult[Any], result).rowcount > 0

    async def bulk_delete_access_tokens(
        self,
        token_ids: list[uuid.UUID],
    ) -> list[ModelDeploymentAccessTokenData]:
        """Delete multiple access tokens and return the ones that were actually deleted."""
        if not token_ids:
            return []
        async with self._begin_session_read_committed() as db_sess:
            query = (
                sa
                .delete(EndpointTokenRow)
                .where(EndpointTokenRow.id.in_(token_ids))
                .returning(EndpointTokenRow)
            )
            result = await db_sess.execute(query)
            return [
                DeploymentAccessTokenSearchableFields.own.to_data(row)
                for row in result.scalars().all()
            ]

    async def search_access_tokens(
        self,
        searcher: DeploymentAccessTokenSearcher,
    ) -> AccessTokenSearchResult:
        """Search access tokens with pagination and filtering."""
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
        return AccessTokenSearchResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    # -------------------------------------------------------------------------
    # Strategy Mutation Methods
    # -------------------------------------------------------------------------

    async def apply_strategy_mutations(
        self,
        rollout: Sequence[FieldToCreate[DeploymentID, RoutingRow, RoutingData]],
        drain: ReplicaBatchUpdater | None,
        completed_ids: set[DeploymentID],
    ) -> int:
        """Apply route mutations from a strategy evaluation cycle in a single transaction.

        Sub-step transitions are handled exclusively by the coordinator
        via ``EndpointLifecycleBatchUpdater``.

        Returns:
            Number of deployments whose revision was swapped.
        """
        async with self._reconcile_ops.write_ops() as w:
            if rollout:
                await w.atomic_create_fields(rollout)
            if drain is not None:
                await w.batch_update_in_global(drain)
            if not completed_ids:
                return 0
            # Roll each completed deployment's primary group forward and clear the
            # rollout pointer it no longer needs.
            swapped = await w.batch_update_in_global(
                ReplicaGroupRevisionSwapUpdater(deployment_ids=completed_ids)
            )
            await w.batch_update_in_global(
                DeploymentRolloutClearUpdater(deployment_ids=list(completed_ids))
            )
            return len(swapped)

    async def retire_replica_groups_on_destroy(
        self,
        deployment_ids: set[DeploymentID],
    ) -> None:
        """Drain the deployments' replica groups and clear their deploying-revision pointer atomically.

        Marking the live (non-DRAINED) groups DRAINING with zeroed desired counts stops the
        reconcile from provisioning replicas for the destroyed endpoint; the group draining
        reconcile then retires them to DRAINED. The owning session groups take the destroy
        moment as their retention boundary, so the sweep still collects them when the
        replica group rows are purged before the drain reaches DRAINED. Done in one
        transaction so the destroy cleanup cannot leave a group requesting replicas while
        its endpoint is gone.
        """
        if not deployment_ids:
            return
        async with self._begin_session_read_committed() as db_sess:
            await db_sess.execute(
                sa
                .update(ReplicaGroupRow)
                .where(ReplicaGroupRow.deployment_id.in_(deployment_ids))
                .where(ReplicaGroupRow.lifecycle != ReplicaGroupLifecycle.DRAINED)
                .values(
                    lifecycle=ReplicaGroupLifecycle.DRAINING,
                    desired_current_replica_count=0,
                    desired_target_replica_count=0,
                    scaling_status=ReplicaGroupScalingStatus.SCALING,
                )
            )
            await db_sess.execute(
                sa
                .update(SessionGroupRow)
                .where(
                    SessionGroupRow.id.in_(
                        sa.select(ReplicaGroupRow.session_group_id).where(
                            ReplicaGroupRow.deployment_id.in_(deployment_ids)
                        )
                    ),
                    SessionGroupRow.deleted_at.is_(None),
                )
                .values(deleted_at=sa.func.now())
            )
            await db_sess.execute(
                sa
                .update(EndpointRow)
                .where(EndpointRow.id.in_(deployment_ids))
                .values(
                    deploying_revision_id=None,
                    target_replica_group_id=None,
                    sub_step=None,
                )
            )

    async def clear_deploying_revision(
        self,
        deployment_ids: set[DeploymentID],
    ) -> None:
        """Clear deploying_revision and sub_step for rolled-back deployments.

        This is called explicitly by ``DeployingRollingBackHandler`` after
        rollback completes, NOT automatically by apply_strategy_mutations.
        """
        if not deployment_ids:
            return
        async with self._begin_session_read_committed() as db_sess:
            # Drop the rollout target on each primary group, then clear the
            # deployment's deploy intent, rollout pointer, and sub-step.
            primary_group_ids = sa.select(EndpointRow.primary_replica_group_id).where(
                EndpointRow.id.in_(deployment_ids)
            )
            await db_sess.execute(
                sa
                .update(ReplicaGroupRow)
                .where(ReplicaGroupRow.id.in_(primary_group_ids))
                .values(target_revision_id=None)
            )
            await db_sess.execute(
                sa
                .update(EndpointRow)
                .where(EndpointRow.id.in_(deployment_ids))
                .values(
                    deploying_revision_id=None,
                    target_replica_group_id=None,
                    sub_step=None,
                )
            )

    async def search_revision_resource_slots(
        self,
        searcher: RevisionResourceSlotSearcher,
    ) -> tuple[list[tuple[str, Decimal]], int, bool, bool]:
        """Search resource slots allocated to a deployment revision.

        Returns (items, total_count, has_next_page, has_previous_page).
        Each item is a (slot_name, quantity) tuple.
        """
        async with self._reconcile_ops.read_ops() as r:
            result = await r.search_in_global(searcher)
        items: list[tuple[str, Decimal]] = [
            (slot.slot_name, slot.quantity) for slot in result.items
        ]
        return items, result.total_count, result.has_next_page, result.has_previous_page
