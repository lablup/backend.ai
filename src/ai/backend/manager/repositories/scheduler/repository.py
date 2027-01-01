"""Repository pattern implementation for schedule operations."""

from __future__ import annotations

import logging
from collections import defaultdict
from collections.abc import Sequence
from datetime import datetime
from functools import partial
from typing import TYPE_CHECKING, Any
from uuid import UUID

import sqlalchemy as sa

if TYPE_CHECKING:
    from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
    from ai.backend.manager.data.session.draft import SessionSpecDraft
    from ai.backend.manager.data.session.spec import SessionSpec

from ai.backend.common.clients.valkey_client.valkey_schedule import ValkeyScheduleClient
from ai.backend.common.clients.valkey_client.valkey_stat.client import ValkeyStatClient
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.network import NetworkID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupID, ResourceGroupName
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.data.vfolder_auto_mount.types import VFolderAutoMountScopeType
from ai.backend.common.events.event_types.kernel.types import (
    KernelCreationInfo,
    KernelLifecycleEventReason,
)
from ai.backend.common.exception import BackendAIError
from ai.backend.common.metrics.metric import DomainType, LayerType
from ai.backend.common.resilience.policies.metrics import MetricArgs, MetricPolicy
from ai.backend.common.resilience.policies.retry import BackoffStrategy, RetryArgs, RetryPolicy
from ai.backend.common.resilience.resilience import Resilience
from ai.backend.common.resource.types import TotalResourceData
from ai.backend.common.types import (
    AccessKey,
    AgentId,
    KernelId,
    PreemptionMode,
    ResourceSlot,
    SessionId,
    VFolderMount,
    VFolderMountOptions,
    VFolderMountRequest,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.data.dotfile.types import DotfileBundle
from ai.backend.manager.data.kernel.types import KernelListResult, KernelStatus
from ai.backend.manager.data.network.types import NetworkData
from ai.backend.manager.data.resource.types import UserEnqueuePolicy
from ai.backend.manager.data.resource_group.types import ResourceGroupData
from ai.backend.manager.data.session.creation import ContainerUserInfo
from ai.backend.manager.data.session.options import SessionClusterSSH
from ai.backend.manager.data.session.types import SessionInfo, SessionStatus
from ai.backend.manager.data.session_group.types import SessionGroupData
from ai.backend.manager.data.vfolder_auto_mount.types import VFolderAutoMountData
from ai.backend.manager.exceptions import ErrorStatusInfo
from ai.backend.manager.models.kernel.searchers import KernelSearcher
from ai.backend.manager.models.scheduling_history.row import SessionSchedulingHistoryRow
from ai.backend.manager.models.scopes import OperationScope
from ai.backend.manager.models.session.searchers import SessionInfoSearcher, SessionSearcher
from ai.backend.manager.models.session.updaters import SessionStatusBatchUpdater
from ai.backend.manager.models.session_group.searchers import SessionGroupSearcher
from ai.backend.manager.models.specs.orders.condition import ConditionOrder
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder_auto_mount.scopes import (
    ProjectVFolderAutoMountTarget,
    UserVFolderAutoMountTarget,
)
from ai.backend.manager.models.vfolder_auto_mount.searchable_fields import (
    VFolderAutoMountSearchableFields,
)
from ai.backend.manager.models.vfolder_auto_mount.searchers import VFolderAutoMountSearcher
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.rbac.permission_check_repository import (
    RbacPermissionCheckRepository,
)
from ai.backend.manager.repositories.scheduler.types.session import SessionHistoryToCreate
from ai.backend.manager.repositories.vfolder.mount import prepare_vfolder_mounts
from ai.backend.manager.secret.pool import KeyProviderPool
from ai.backend.manager.types import UserScope
from ai.backend.manager.views.sokovan.agent import AgentLimit, ResourceGroupResource
from ai.backend.manager.views.sokovan.allocation import SessionAllocation
from ai.backend.manager.views.sokovan.lifecycle import (
    SessionsForPullWithImages,
    SessionWithKernels,
)
from ai.backend.manager.views.sokovan.scheduling import ComputeScheduleData, SchedulingData
from ai.backend.manager.views.sokovan.search import (
    SessionWithKernelsAndUserSearchResult,
    SessionWithKernelsSearchResult,
)
from ai.backend.manager.views.sokovan.session import (
    MarkTerminatingResult,
    SessionStatusTransition,
    SweptSessionInfo,
    TerminatingSessionData,
)
from ai.backend.manager.views.sokovan.session_creation import SessionSpecContext, UserEnqueueInfo
from ai.backend.manager.views.sokovan.snapshot import (
    GlobalScopeSnapshot,
    ResourceGroupScopeSnapshot,
    SystemSnapshot,
)
from ai.backend.manager.views.sokovan.workload import SessionWorkload

from .cache_source.cache_source import ScheduleCacheSource
from .db_source.db_source import ScheduleDBSource

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

scheduler_repository_resilience = Resilience(
    policies=[
        MetricPolicy(
            MetricArgs(domain=DomainType.REPOSITORY, layer=LayerType.SCHEDULER_REPOSITORY)
        ),
        RetryPolicy(
            RetryArgs(
                max_retries=3,
                retry_delay=0.1,
                backoff_strategy=BackoffStrategy.FIXED,
                non_retryable_exceptions=(BackendAIError,),
            )
        ),
    ]
)


class SchedulerRepository:
    """
    Repository that orchestrates between DB and cache sources for scheduling operations.
    """

    _db: ExtendedAsyncSAEngine
    _db_source: ScheduleDBSource
    _cache_source: ScheduleCacheSource
    _valkey_schedule: ValkeyScheduleClient
    _config_provider: ManagerConfigProvider
    _storage_manager: StorageSessionManager
    _permission_check: RbacPermissionCheckRepository

    def __init__(
        self,
        db: ExtendedAsyncSAEngine,
        reconcile_ops_provider: ReconcileOpsProvider,
        valkey_stat: ValkeyStatClient,
        valkey_schedule: ValkeyScheduleClient,
        config_provider: ManagerConfigProvider,
        storage_manager: StorageSessionManager,
        permission_check: RbacPermissionCheckRepository,
        key_provider_pool: KeyProviderPool,
    ) -> None:
        self._db = db
        self._db_source = ScheduleDBSource(db, reconcile_ops_provider, key_provider_pool)
        self._cache_source = ScheduleCacheSource(valkey_stat)
        self._valkey_schedule = valkey_schedule
        self._config_provider = config_provider
        self._storage_manager = storage_manager
        self._permission_check = permission_check

    @scheduler_repository_resilience.apply()
    async def get_scheduling_data(
        self, resource_group_id: ResourceGroupID
    ) -> SchedulingData | None:
        """Assemble the complete read state of one scheduling run.

        Composes the DB-side fetch with the per-agent retry hints (Valkey)
        and the configured agent limit, so the returned snapshot is always
        fully populated; ``None`` when there is nothing to schedule.
        Raises ScalingGroupNotFound if the resource group doesn't exist.
        """
        fetch = await self._db_source.fetch_scheduling_fetch(resource_group_id)
        if fetch is None:
            return None
        failed_sessions_by_agent = await self._fetch_failed_sessions_by_agent(fetch.workloads)
        agent_limit = AgentLimit(max_container_count=await self._get_max_container_count())
        system_snapshot = SystemSnapshot(
            resource_group=ResourceGroupScopeSnapshot(
                resources=ResourceGroupResource(
                    agents=fetch.agents,
                    failed_sessions_by_agent=failed_sessions_by_agent,
                    group_members_by_agent=fetch.session_group_members,
                ),
                session_dependencies=fetch.session_dependencies,
                policy=fetch.policy,
                preemption_candidates=fetch.preemption_candidates,
            ),
            global_scope=GlobalScopeSnapshot(
                occupancy=fetch.occupancy,
                resource_policy=fetch.resource_policy,
                agent_limit=agent_limit,
            ),
            observed_at=fetch.observed_at,
        )
        return SchedulingData(
            resource_group=fetch.resource_group,
            workloads=fetch.workloads,
            system_snapshot=system_snapshot,
        )

    async def _fetch_failed_sessions_by_agent(
        self, workloads: Sequence[SessionWorkload]
    ) -> dict[AgentId, frozenset[SessionId]]:
        """Invert the per-session failed-agent hints (Valkey) into the
        per-agent view the selection trackers consume.

        Uses a single pipelined batch request instead of N round-trips.
        """
        failed_agents_list = await self._valkey_schedule.get_multiple_session_failed_agents([
            workload.meta.session_id for workload in workloads
        ])
        failed_sessions_by_agent: dict[AgentId, set[SessionId]] = defaultdict(set)
        for workload, failed_agents in zip(workloads, failed_agents_list, strict=True):
            for agent_id in failed_agents:
                failed_sessions_by_agent[agent_id].add(workload.meta.session_id)
        return {
            agent_id: frozenset(session_ids)
            for agent_id, session_ids in failed_sessions_by_agent.items()
        }

    @scheduler_repository_resilience.apply()
    async def fetch_compute_schedule_data(
        self,
        resource_group_id: ResourceGroupID,
        image_ids: Sequence[ImageID],
    ) -> ComputeScheduleData:
        """Assemble the read bundle of the fitting check: the spec context
        (mounts unresolved), the group's agents, and the same configured
        agent limit the real scheduling pass enforces.
        """
        fetch = await self._db_source.fetch_compute_schedule_fetch(resource_group_id, image_ids)
        return ComputeScheduleData(
            # Resource-only assembly: the fitting check runs no validators
            # and no user-scoped rules, so the user part carries the
            # scope-less baseline instead of DB reads.
            spec_context=SessionSpecContext(
                resource_group=fetch.resource_group,
                user=UserEnqueueInfo(
                    policy=None,
                    container_user=ContainerUserInfo(),
                    dotfiles=DotfileBundle(),
                    default_bootstrap_script=None,
                    pending_session_count=0,
                    pending_session_resource_slots={},
                    vfolder_mounts_by_role={},
                ),
                global_info=fetch.global_info,
            ),
            resources=ResourceGroupResource(agents=fetch.agents),
            limit=AgentLimit(max_container_count=await self._get_max_container_count()),
            agent_selection_strategy=fetch.agent_selection_strategy,
        )

    @scheduler_repository_resilience.apply()
    async def allocate_sessions(self, allocations: list[SessionAllocation]) -> list[SessionId]:
        """
        Allocate sessions by reserving and assigning their kernels to agents.

        Returns:
            The ids of the sessions that were actually allocated.
        """
        return await self._db_source.allocate_sessions(allocations)

    @scheduler_repository_resilience.apply()
    async def get_pending_timeout_sessions_by_ids(
        self,
        session_ids: list[SessionId],
    ) -> list[SweptSessionInfo]:
        """
        Get sessions that have exceeded their pending timeout from given session IDs.
        Used by SweepSessionsLifecycleHandler for resource group based processing.
        """
        return await self._db_source.get_pending_timeout_sessions_by_ids(session_ids)

    @scheduler_repository_resilience.apply()
    async def mark_sessions_terminating(
        self,
        session_ids: list[SessionId],
        reason: KernelLifecycleEventReason = KernelLifecycleEventReason.USER_REQUESTED,
        *,
        forced: bool = False,
        message: str = "mark_terminating success",
    ) -> MarkTerminatingResult:
        """
        Mark sessions for termination.
        """
        # Delegate to DB source
        return await self._db_source.mark_sessions_terminating(
            session_ids,
            reason,
            forced=forced,
            message=message,
        )

    @scheduler_repository_resilience.apply()
    async def mark_sessions_status(
        self,
        session_ids: list[SessionId],
        to_status: SessionStatus,
        reason: KernelLifecycleEventReason,
    ) -> list[SessionStatusTransition]:
        """
        Move sessions to ``to_status``, skipping the sessions whose current
        status cannot enter it. A move to PENDING re-enqueues the sessions'
        kernels in the same transaction.

        Returns the status changes of the sessions actually transitioned.
        """
        return await self._db_source.mark_sessions_status(session_ids, to_status, reason)

    @scheduler_repository_resilience.apply()
    async def get_resource_group_preemption_mode(
        self, resource_group_id: ResourceGroupID
    ) -> PreemptionMode:
        """Return the preemption mode configured on a resource group."""
        return await self._db_source.get_resource_group_preemption_mode(resource_group_id)

    @scheduler_repository_resilience.apply()
    async def reserve_sessions(self, allocations: list[SessionAllocation]) -> list[SessionId]:
        """Prereserve the sessions backed by a preemption plan."""
        return await self._db_source.reserve_sessions(allocations)

    @scheduler_repository_resilience.apply()
    async def admit_prereserved_kernels(self, session_ids: Sequence[SessionId]) -> list[KernelId]:
        """Admit prereserved kernels that fit now, first reserved first."""
        return await self._db_source.admit_prereserved_kernels(session_ids)

    @scheduler_repository_resilience.apply()
    async def get_all_resource_groups(self) -> list[ResourceGroupID]:
        """Get ids of all defined resource groups."""
        return await self._db_source.get_all_resource_groups()

    @scheduler_repository_resilience.apply()
    async def get_terminating_sessions_by_ids(
        self,
        session_ids: list[SessionId],
    ) -> list[TerminatingSessionData]:
        """
        Get terminating sessions by session IDs.

        This method is used by handlers that need detailed session data
        (TerminatingSessionData) beyond what the coordinator provides (HandlerSessionData).

        :param session_ids: List of session IDs to fetch
        :return: List of TerminatingSessionData objects with kernel details
        """
        return await self._db_source.get_terminating_sessions_by_ids(session_ids)

    async def _get_max_container_count(self) -> int | None:
        """
        Get max container count from configuration.
        """
        raw_value = await self._config_provider.legacy_etcd_config_loader.get_raw(
            "config/agent/max-container-count"
        )
        return int(raw_value) if raw_value else None

    @scheduler_repository_resilience.apply()
    async def enqueue_session_from_spec(
        self,
        spec: SessionSpec,
    ) -> SessionId:
        """Persist a finalized :class:`SessionSpec` as a pending session.

        Thin passthrough to :meth:`ScheduleDBSource.enqueue_session_from_spec`.
        The spec is expected to be the direct output of
        ``SessionSpecPreparer`` + ``SessionSpecValidator`` — everything
        that needs to be resolved against the DB (vfolder mounts,
        dotfiles, image lookups) has already happened upstream.
        """
        return await self._db_source.enqueue_session_from_spec(spec)

    @scheduler_repository_resilience.apply()
    async def fetch_session_spec_context(
        self,
        draft: SessionSpecDraft,
        *,
        resolve_mounts: bool = True,
    ) -> SessionSpecContext:
        """Assemble the complete enqueue context of one draft.

        Composes the DB-side batch fetch with the storage-manager vfolder
        mount resolution, so callers never observe a partially built
        context. Resource-only callers pass ``resolve_mounts=False``.
        """
        fetch = await self._db_source.fetch_session_spec_fetch(draft)
        vfolder_mounts_by_role: dict[str, tuple[VFolderMount, ...]] = {}
        if resolve_mounts:
            vfolder_mounts_by_role = await self._resolve_vfolder_mounts_by_role(
                draft, fetch.user.policy
            )
        return SessionSpecContext(
            resource_group=fetch.resource_group,
            user=fetch.user.to_info(vfolder_mounts_by_role),
            global_info=fetch.global_info,
        )

    async def _resolve_vfolder_mounts_by_role(
        self,
        draft: SessionSpecDraft,
        user_enqueue_policy: UserEnqueuePolicy | None,
    ) -> dict[str, tuple[VFolderMount, ...]]:
        """Resolve each kernel group's vfolder mounts, keyed by ``role``.

        Lives at the repository level because it composes a DB read with
        the storage-manager RPC. Each group's request list resolves to a
        single ``VFolderMount`` tuple that every replica sharing the role
        copies verbatim.
        """
        user_uuid = draft.resource_spec.identity.user_uuid
        domain_name = str(draft.scope.domain_name) if draft.scope.domain_name else None
        project_id = draft.scope.project_id
        kernel_specs = tuple(draft.resource_spec.resource.options.kernel_groups or ())

        vfolder_mounts_by_role: dict[str, tuple[VFolderMount, ...]] = {}
        if domain_name is None or user_uuid is None:
            return vfolder_mounts_by_role

        allowed_vfolder_types = list(
            await self._config_provider.legacy_etcd_config_loader.get_vfolder_types()
        )
        # Only the allowed vfolder hosts of the already-fetched policy matter here.
        resource_policy_dict: dict[str, Any] = {}
        if user_enqueue_policy is not None:
            resource_policy_dict = {
                "allowed_vfolder_hosts": user_enqueue_policy.allowed_vfolder_hosts,
            }

        auto_mount_scopes: list[OperationScope] = [
            UserVFolderAutoMountTarget(user_id=UserID(user_uuid))
        ]
        if project_id is not None:
            auto_mount_scopes.append(ProjectVFolderAutoMountTarget(project_id=project_id))
        auto_mounts = await self._search_live_auto_mounts(auto_mount_scopes)
        async with self._db.begin_readonly_read_committed() as conn:
            owner_role = await conn.scalar(sa.select(UserRow.role).where(UserRow.uuid == user_uuid))
            user_scope_for_mounts = UserScope(
                domain_name=domain_name,
                group_id=project_id if project_id is not None else UUID(int=0),
                user_uuid=user_uuid,
                user_role=(owner_role or UserRole.USER).value,
            )
            for group in kernel_specs:
                per_group_requests: list[VFolderMountRequest] = []
                for entry in group.execution_spec.mounts:
                    per_group_requests.append(
                        VFolderMountRequest(
                            ref=UUID(str(entry.vfolder_id)),
                            dst_path=entry.mount_destination,
                            options=VFolderMountOptions(
                                permission=entry.mount_perm,
                                subpath=entry.subpath,
                            ),
                        )
                    )
                # Always resolve mounts even when the request list is empty:
                # ``prepare_vfolder_mounts`` injects auto-mount vfolders
                # regardless of explicit requests, so skipping here
                # would silently drop them.
                vfolder_mounts_by_role[group.role] = tuple(
                    await prepare_vfolder_mounts(
                        conn,
                        self._storage_manager,
                        allowed_vfolder_types,
                        user_scope_for_mounts,
                        resource_policy_dict,
                        per_group_requests,
                        partial(self._permission_check.held_permissions, UserID(user_uuid)),
                        auto_mounts,
                    )
                )
        return vfolder_mounts_by_role

    async def _search_live_auto_mounts(
        self, scopes: Sequence[OperationScope]
    ) -> list[VFolderAutoMountData]:
        """The auto-mounts in ``scopes`` that are not soft-deleted, a project's first."""
        fields = VFolderAutoMountSearchableFields.own
        return await self._db_source.search_vfolder_auto_mounts(
            scopes,
            VFolderAutoMountSearcher(
                pagination=NoPagination(),
                conditions=[fields.deleted_at.filter.is_null()],
                # Of auto-mounts at one destination, the first is mounted: the project's before
                # the user's, then the one set earlier. Migrated rows share created_at.
                orders=[
                    ConditionOrder(
                        fields.scope_type.filter.equals(VFolderAutoMountScopeType.PROJECT)
                    ).first(),
                    fields.created_at.order.apply(ascending=True),
                    fields.id.order.apply(ascending=True),
                ],
            ),
        )

    @scheduler_repository_resilience.apply()
    async def pick_default_resource_group(
        self,
        *,
        domain_id: DomainID,
        project_id: ProjectID,
        user_id: UserID,
    ) -> ResourceGroupID:
        """Return the first resource group, by name, the owner may schedule on."""
        return await self._db_source.pick_default_resource_group(
            domain_id=domain_id,
            project_id=project_id,
            user_id=user_id,
        )

    @scheduler_repository_resilience.apply()
    async def query_accessible_resource_group_ids(
        self,
        *,
        domain_id: DomainID,
        project_id: ProjectID,
        user_id: UserID,
    ) -> frozenset[ResourceGroupID]:
        """Return the resource-group ids accessible to the given single-project scope.

        Thin passthrough to
        :meth:`ScheduleDBSource.query_accessible_resource_group_ids`; the caller
        performs the accessibility rejection.
        """
        return await self._db_source.query_accessible_resource_group_ids(
            domain_id=domain_id,
            project_id=project_id,
            user_id=user_id,
        )

    @scheduler_repository_resilience.apply()
    async def query_allowed_resource_groups(
        self,
        *,
        domain_id: DomainID,
        project_ids: Sequence[ProjectID],
        user_id: UserID,
    ) -> list[ResourceGroupData]:
        """Return the active resource groups the user may schedule on, in name order."""
        return await self._db_source.query_allowed_resource_groups(
            domain_id=domain_id,
            project_ids=project_ids,
            user_id=user_id,
        )

    @scheduler_repository_resilience.apply()
    async def get_resource_group_id_by_name(self, name: ResourceGroupName) -> ResourceGroupID:
        return await self._db_source.get_resource_group_id_by_name(name)

    @scheduler_repository_resilience.apply()
    async def get_resource_group_name_by_id(
        self, resource_group_id: ResourceGroupID
    ) -> ResourceGroupName:
        return await self._db_source.get_resource_group_name_by_id(resource_group_id)

    @scheduler_repository_resilience.apply()
    async def search_session_groups(self, searcher: SessionGroupSearcher) -> list[SessionGroupData]:
        return await self._db_source.search_session_groups(searcher)

    @scheduler_repository_resilience.apply()
    async def get_domain_id_by_name(self, name: DomainName) -> DomainID:
        return await self._db_source.get_domain_id_by_name(name)

    @scheduler_repository_resilience.apply()
    async def get_project_domain(self, project_id: ProjectID) -> tuple[DomainID, DomainName]:
        return await self._db_source.get_project_domain(project_id)

    @scheduler_repository_resilience.apply()
    async def check_available_image(self, image_id: ImageID, domain: str, user_uuid: UUID) -> None:
        """
        Check if the specified image is available.
        Raises ImageNotFound if the image does not exist.
        """
        await self._db_source.check_available_image(image_id, domain, user_uuid)

    @scheduler_repository_resilience.apply()
    async def update_kernels_to_pulling_for_image(
        self,
        agent_id: AgentId,
        image: str,
        image_ref: str | None = None,
        image_id: UUID | None = None,
    ) -> int:
        """
        Update kernel status from PREPARING to PULLING for the specified image on an agent.

        :param agent_id: The agent ID where kernels should be updated
        :param image: The image name to match kernels
        :param image_ref: Optional image reference
        :param image_id: Optional image UUID; when provided, matches by image_id instead of name
        :return: Number of kernels updated
        """
        return await self._db_source.update_kernels_to_pulling_for_image(
            agent_id, image, image_ref, image_id
        )

    @scheduler_repository_resilience.apply()
    async def update_kernels_to_prepared_for_image(
        self,
        agent_id: AgentId,
        image: str,
        image_ref: str | None = None,
        image_id: UUID | None = None,
    ) -> int:
        """
        Update kernel status to PREPARED for the specified image on an agent.
        Updates kernels in both PULLING and PREPARING states.

        :param agent_id: The agent ID where kernels should be updated
        :param image: The image name to match kernels
        :param image_ref: Optional image reference
        :param image_id: Optional image UUID; when provided, matches by image_id instead of name
        :return: Number of kernels updated
        """
        return await self._db_source.update_kernels_to_prepared_for_image(
            agent_id, image, image_ref, image_id
        )

    @scheduler_repository_resilience.apply()
    async def cancel_kernels_for_failed_image(
        self,
        agent_id: AgentId,
        image: str,
        error_msg: str,
        image_ref: str | None = None,
        image_id: UUID | None = None,
    ) -> list[SessionStatusTransition]:
        """
        Cancel kernels for an image that failed to be available on an agent.
        Also checks and cancels sessions if all their kernels are cancelled.

        :param agent_id: The agent ID where the image is unavailable
        :param image: The image name that failed
        :param error_msg: The error message to include in status
        :param image_ref: Optional image reference
        :param image_id: Optional image UUID; when provided, matches by image_id instead of name
        :return: Status changes of the sessions transitioned to CANCELLED
        """
        affected_session_ids = await self._db_source.cancel_kernels_for_failed_image(
            agent_id, image, error_msg, image_ref, image_id
        )

        # Check if any sessions need to be cancelled
        cancelled: list[SessionStatusTransition] = []
        for session_id in affected_session_ids:
            transition = await self._db_source.check_and_cancel_session_if_needed(session_id)
            if transition is not None:
                cancelled.append(transition)

        return cancelled

    @scheduler_repository_resilience.apply()
    async def check_and_cancel_session_if_needed(
        self, session_id: SessionId
    ) -> SessionStatusTransition | None:
        """
        Check if a session should be cancelled when all its kernels are cancelled.

        :param session_id: The session ID to check
        :return: The status change if the session was cancelled, None otherwise
        """
        return await self._db_source.check_and_cancel_session_if_needed(session_id)

    @scheduler_repository_resilience.apply()
    async def update_kernel_status_pulling(self, kernel_id: UUID, reason: str) -> bool:
        """Update kernel status to PULLING."""
        return await self._db_source.update_kernel_status_pulling(kernel_id, reason)

    @scheduler_repository_resilience.apply()
    async def update_kernel_status_creating(self, kernel_id: UUID, reason: str) -> bool:
        """Update kernel status to CREATING."""
        return await self._db_source.update_kernel_status_creating(kernel_id, reason)

    @scheduler_repository_resilience.apply()
    async def update_kernel_status_running(
        self, kernel_id: UUID, reason: str, creation_info: KernelCreationInfo
    ) -> bool:
        """Update kernel status to RUNNING."""
        return await self._db_source.update_kernel_status_running(kernel_id, reason, creation_info)

    @scheduler_repository_resilience.apply()
    async def update_kernel_status_preparing(self, kernel_id: UUID) -> bool:
        """Update kernel status to PREPARING."""
        return await self._db_source.update_kernel_status_preparing(kernel_id)

    @scheduler_repository_resilience.apply()
    async def update_kernel_status_cancelled(self, kernel_id: UUID, reason: str) -> bool:
        """Update kernel status to CANCELLED."""
        return await self._db_source.update_kernel_status_cancelled(kernel_id, reason)

    @scheduler_repository_resilience.apply()
    async def update_kernel_status_terminated(
        self,
        kernel_id: UUID,
        reason: str,
        exit_code: int | None = None,
        *,
        model_service_error: str | None = None,
    ) -> bool:
        """Update kernel status to TERMINATED."""
        return await self._db_source.update_kernel_status_terminated(
            kernel_id, reason, exit_code, model_service_error=model_service_error
        )

    @scheduler_repository_resilience.apply()
    async def get_agent_ids_for_sessions(
        self, session_ids: list[SessionId]
    ) -> dict[SessionId, list[AgentId]]:
        """Get agent IDs assigned to kernels for the given sessions."""
        return await self._db_source.get_agent_ids_for_sessions(session_ids)

    @scheduler_repository_resilience.apply()
    async def reset_kernels_to_pending_for_sessions(
        self, session_ids: list[SessionId], reason: str
    ) -> int:
        """Reset kernels to PENDING for the given sessions going back to the queue."""
        return await self._db_source.reset_kernels_to_pending_for_sessions(session_ids, reason)

    @scheduler_repository_resilience.apply()
    async def update_kernels_to_creating_for_sessions(
        self, session_ids: list[SessionId], reason: str
    ) -> int:
        """Update kernels to CREATING for the given sessions when session starts creating."""
        return await self._db_source.update_kernels_to_creating_for_sessions(session_ids, reason)

    @scheduler_repository_resilience.apply()
    async def update_kernels_to_terminated(self, kernel_ids: list[str], reason: str) -> int:
        """Update multiple kernels to TERMINATED status."""
        return await self._db_source.update_kernels_to_terminated(kernel_ids, reason)

    @scheduler_repository_resilience.apply()
    async def get_sessions_for_pull(
        self,
        statuses: list[SessionStatus],
        kernel_statuses: list[KernelStatus],
    ) -> SessionsForPullWithImages:
        """
        Get sessions for image pulling with specified statuses.
        Returns SessionsForPullWithImages dataclass.

        :param statuses: Session statuses to filter by (typically SCHEDULED, PREPARING, PULLING)
        :param kernel_statuses: Kernel statuses to filter by (typically PREPARED, PULLING)
        :return: SessionsForPullWithImages object
        """
        return await self._db_source.get_sessions_for_pull(statuses, kernel_statuses)

    @scheduler_repository_resilience.apply()
    async def get_sessions_for_pull_by_ids(
        self,
        session_ids: list[SessionId],
    ) -> SessionsForPullWithImages:
        """
        Get sessions for image pulling by session IDs.

        This method is used by handlers that need additional session data
        (SessionDataForPull and ImageConfigData) beyond what the coordinator
        provides (HandlerSessionData).

        :param session_ids: List of session IDs to fetch
        :return: SessionsForPullWithImages object with sessions and image configs
        """
        return await self._db_source.get_sessions_for_pull_by_ids(session_ids)

    @scheduler_repository_resilience.apply()
    async def mark_session_cancelled(
        self, session_id: SessionId, error_info: ErrorStatusInfo, reason: str = "FAILED_TO_START"
    ) -> None:
        """
        Mark a session as cancelled with error information.
        """
        await self._db_source.mark_session_cancelled(session_id, error_info, reason)

    @scheduler_repository_resilience.apply()
    async def get_session_cluster_ssh(self, session_id: SessionId) -> SessionClusterSSH | None:
        return await self._db_source.get_session_cluster_ssh(session_id)

    @scheduler_repository_resilience.apply()
    async def store_session_cluster_ssh(
        self, session_id: SessionId, cluster_ssh: SessionClusterSSH
    ) -> SessionClusterSSH:
        """Store the cluster SSH setup unless one exists, and return the stored one."""
        return await self._db_source.store_session_cluster_ssh(session_id, cluster_ssh)

    @scheduler_repository_resilience.apply()
    async def update_session_error_info(
        self, session_id: SessionId, error_info: ErrorStatusInfo
    ) -> None:
        """
        Update session's status_data with error information without changing status.
        This is used when a session fails but should be retried later.

        :param session_id: The session ID to update
        :param error_info: Error information to store in status_data
        """
        await self._db_source.update_session_error_info(session_id, error_info)

    @scheduler_repository_resilience.apply()
    async def get_user_concurrency(self, user_id: UserID) -> int:
        """The user's active session count that the scheduler checks against the concurrency limit."""
        return await self._db_source.count_user_active_sessions(user_id)

    @scheduler_repository_resilience.apply()
    async def invalidate_kernel_related_cache(self, access_keys: list[AccessKey]) -> None:
        """
        Invalidate caches related to kernel state changes affecting resource calculations.

        :param access_keys: List of access keys whose related caches should be invalidated
        """
        await self._cache_source.invalidate_kernel_related_cache(access_keys)

    @scheduler_repository_resilience.apply()
    async def get_attached_network(self, network_id: NetworkID) -> NetworkData:
        """
        Fetch the network a session attaches to.

        :param network_id: The ``networks.id`` held by ``sessions.network_id``
        :return: The network, whose ``ref_name`` is the container network name
        """
        return await self._db_source.get_attached_network(network_id)

    @scheduler_repository_resilience.apply()
    async def update_session_network_id(
        self,
        session_id: SessionId,
        network_id: str | None,
    ) -> None:
        """
        Update the network ID associated with a session.
        :param session_id: The session ID to update
        :param network_id: The new network ID to set (or None to clear)
        """
        await self._db_source.update_session_network_id(
            session_id,
            network_id,
        )

    @scheduler_repository_resilience.apply()
    async def get_total_resource_slots(self) -> TotalResourceData:
        """
        Get total resource slots from all agents.
        Uses cache-through pattern: checks cache first, falls back to DB calculation,
        and updates cache.

        :return: TotalResourceData with total used, free, and capable slots
        """
        # Try to get from cache first
        try:
            cached_data = await self._cache_source.get_total_resource_slots()
            if cached_data is not None:
                return cached_data
        except Exception as e:
            log.warning("total resource slots cache read failed", exc_info=e)

        # Cache miss - calculate from DB
        total_resource_data = await self._db_source.calculate_total_resource_slots()

        # Update cache with calculated value
        try:
            await self._cache_source.set_total_resource_slots(total_resource_data)
        except Exception as e:
            log.warning("total resource slots cache update failed", exc_info=e)

        return total_resource_data

    # =========================================================================
    # Handler-specific methods for SessionLifecycleHandler pattern
    # =========================================================================

    @scheduler_repository_resilience.apply()
    async def get_sessions_for_handler(
        self,
        resource_group_id: ResourceGroupID,
        session_statuses: list[SessionStatus],
        kernel_statuses: list[KernelStatus] | None,
    ) -> list[SessionWithKernels]:
        """Get sessions for handler execution based on status filters.

        This method is used by SessionLifecycleHandler implementations.
        The coordinator calls this to query sessions before passing to handlers.

        For SessionPromotionHandler (ALL/ANY/NOT_ANY conditions), use
        get_sessions_for_promotion() instead.

        Uses SessionInfo and KernelInfo types for unified data representation.

        Args:
            resource_group_id: The resource group id to filter by (first parameter for consistency)
            session_statuses: Session statuses to include
            kernel_statuses: Kernel statuses to filter by. If non-None, includes sessions
                           that have at least one kernel in these statuses (simple filtering).
                           If None, includes all sessions regardless of kernel status.

        Returns:
            List of SessionWithKernels containing SessionInfo and KernelInfo objects.
        """
        return await self._db_source.fetch_sessions_for_handler(
            resource_group_id, session_statuses, kernel_statuses
        )

    @scheduler_repository_resilience.apply()
    async def get_kernel_allocated_slots(
        self,
        kernel_ids: Sequence[KernelId],
    ) -> dict[KernelId, ResourceSlot]:
        """Read from ``resource_allocations`` what each kernel was ever allocated."""
        return await self._db_source.get_kernel_allocated_slots(kernel_ids)

    @scheduler_repository_resilience.apply()
    async def search_kernels_for_handler(
        self,
        searcher: KernelSearcher,
    ) -> KernelListResult:
        """Search kernels for kernel handler execution.

        This method is used by KernelLifecycleHandler implementations and the stream
        cleanup event handler.
        """
        return await self._db_source.search_kernels_for_handler(searcher)

    @scheduler_repository_resilience.apply()
    async def update_with_history(
        self,
        updater: SessionStatusBatchUpdater,
        histories: Sequence[SessionHistoryToCreate],
    ) -> list[SessionStatusTransition]:
        """Move the sessions the updater selects and record each transition, in one
        transaction.

        Returns the status change of each session updated, with the status it held before.
        """
        return await self._db_source.update_with_history(updater, histories)

    @scheduler_repository_resilience.apply()
    async def create_scheduling_history(
        self,
        histories: Sequence[SessionHistoryToCreate],
    ) -> None:
        """Record scheduling history for sessions that stay in their current status."""
        await self._db_source.create_scheduling_history(histories)

    # ========================================================================
    # Search methods (BatchQuerier pattern)
    # ========================================================================

    @scheduler_repository_resilience.apply()
    async def search_sessions_with_kernels(
        self,
        searcher: SessionSearcher,
    ) -> SessionWithKernelsSearchResult:
        """Search sessions with kernel data and image configs.

        Returns session data with full kernel details and resolved image configs.
        Use this when kernel binding information is needed (e.g., image pulling).

        Args:
            querier: BatchQuerier containing conditions, orders, and pagination.
                     Use NoPagination for scheduler batch operations.

        Returns:
            SessionWithKernelsSearchResult with sessions, image_configs, and pagination info
        """
        return await self._db_source.search_sessions_with_kernels(searcher)

    @scheduler_repository_resilience.apply()
    async def search_sessions_with_kernels_and_user(
        self,
        searcher: SessionSearcher,
    ) -> SessionWithKernelsAndUserSearchResult:
        """Search sessions with kernel data, user info, and image configs.

        Returns session data with full kernel details, user information, and
        resolved image configs. Use this when starting sessions.

        Args:
            querier: BatchQuerier containing conditions, orders, and pagination.
                     Use NoPagination for scheduler batch operations.

        Returns:
            SessionWithKernelsAndUserSearchResult with sessions, image_configs, and pagination info
        """
        return await self._db_source.search_sessions_with_kernels_and_user(searcher)

    @scheduler_repository_resilience.apply()
    async def search_sessions_with_kernels_for_handler(
        self,
        searcher: SessionInfoSearcher,
    ) -> list[SessionWithKernels]:
        """Search sessions with their kernels using SessionInfo/KernelInfo for handlers.

        This method uses the unified SessionInfo and KernelInfo types,
        providing full session and kernel data for handler execution.

        Args:
            querier: BatchQuerier containing conditions, orders, and pagination.
                     Conditions should target SessionRow columns.

        Returns:
            List of SessionWithKernels containing SessionInfo and KernelInfo objects.
        """
        return await self._db_source.search_sessions_with_kernels_for_handler(searcher)

    @scheduler_repository_resilience.apply()
    async def search_sessions_for_handler(
        self,
        searcher: SessionInfoSearcher,
    ) -> list[SessionInfo]:
        """Search sessions without kernel data for handlers.

        Kernel conditions ride as EXISTS subqueries, so no kernel row is loaded.
        """
        return await self._db_source.search_sessions_for_handler(searcher)

    @scheduler_repository_resilience.apply()
    async def get_last_session_histories(
        self,
        session_ids: list[SessionId],
    ) -> dict[SessionId, SessionSchedulingHistoryRow]:
        """Get last history records for multiple sessions.

        Returns the most recent history record for each session. The caller
        should compare history.phase with the current phase to determine
        if attempts should be used or reset to 0.

        Args:
            session_ids: List of session IDs to fetch history for

        Returns:
            Dict mapping session_id to latest history record
        """
        return await self._db_source.get_last_session_histories(session_ids)

    @scheduler_repository_resilience.apply()
    async def lower_session_priority(
        self,
        session_ids: list[SessionId],
        amount: int,
        min_priority: int,
    ) -> None:
        """Lower the priority of sessions by a specified amount with a floor.

        Used when sessions exceed max scheduling retries (give_up) and need to be
        deprioritized before returning to PENDING for re-scheduling.

        Args:
            session_ids: List of session IDs to update
            amount: Amount to subtract from current priority
            min_priority: Minimum priority floor (priority will not go below this)
        """
        await self._db_source.lower_session_priority(session_ids, amount, min_priority)

    async def get_db_now(self) -> datetime:
        """Get the current timestamp from the database.

        Used for consistent time handling across HA environments
        where server clocks may differ.

        Returns:
            Current database timestamp with timezone
        """
        return await self._db_source.get_db_now()
