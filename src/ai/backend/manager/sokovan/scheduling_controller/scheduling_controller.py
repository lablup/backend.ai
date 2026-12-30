"""Scheduling controller for managing session lifecycle and scheduling operations."""

import logging
from collections.abc import Sequence
from dataclasses import dataclass
from datetime import timedelta
from uuid import uuid4

from ai.backend.common.clients.valkey_client.valkey_schedule import ValkeyScheduleClient
from ai.backend.common.contexts.user import current_user
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.entity.resource_slot import ResourceSlotName
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.events.dispatcher import EventProducer
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.events.event_types.session.broadcast import SchedulingBroadcastEvent
from ai.backend.common.events.types import AbstractBroadcastEvent
from ai.backend.common.exception import InvalidAPIParameters
from ai.backend.common.plugin.hook import ALL_COMPLETED, PASSED
from ai.backend.common.plugin.hook_context import HookPluginContext
from ai.backend.common.types import (
    ArchName,
    PreemptionOrder,
    ResourceSlot,
    ResourceSlotEntry,
    SessionId,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.data.session.compute_schedule import (
    ComputeScheduleKernelResult,
    ComputeScheduleResult,
    UnschedulableReasonHint,
)
from ai.backend.manager.data.session.draft import (
    ResourceSpecDraft,
    SessionSpecDraft,
)
from ai.backend.manager.data.session.spec import (
    SessionScope,
    SessionSpec,
)
from ai.backend.manager.data.session.types import SchedulingResult, SessionStatus
from ai.backend.manager.data.vfolder.types import verify_mount_destination
from ai.backend.manager.defs import START_SESSION_TIMEOUT_SEC
from ai.backend.manager.errors.common import InternalServerError, RejectedByHook
from ai.backend.manager.errors.image import ImageNotFound
from ai.backend.manager.metrics.scheduler import (
    SchedulerOperationMetricObserver,
    SchedulerPhaseMetricObserver,
)
from ai.backend.manager.models.scheduling_history.creators import SessionSchedulingHistoryCreator
from ai.backend.manager.models.session.updaters import StalledCreatingSessionBatchUpdater
from ai.backend.manager.plugin.hook_args import PostEnqueueSessionHookArgs
from ai.backend.manager.plugin.network import NetworkPluginContext
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.repositories.scheduler.types.session import SessionHistoryToCreate
from ai.backend.manager.sokovan.scheduler.hooks.post_transition import (
    PostTransitionHookRegistry,
)
from ai.backend.manager.sokovan.scheduler.provisioner.selectors.selector import (
    AgentSelectionCriteria,
    AgentSelector,
    PlacementPlan,
)
from ai.backend.manager.sokovan.scheduler.provisioner.selectors.tracker import (
    build_agent_trackers,
)
from ai.backend.manager.sokovan.scheduler.provisioner.selectors.types import (
    ResourceRequirements,
)
from ai.backend.manager.sokovan.scheduler.types import ScheduleType
from ai.backend.manager.sokovan.scheduling_controller.preparers.resources.compute_kernel_resources_rule import (
    ComputeKernelResourcesRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.resources.drop_zero_resource_slots_rule import (
    DropZeroResourceSlotsRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.resources.expand_kernel_groups_rule import (
    ExpandKernelGroupsRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.resources.merge_resource_group_defaults_rule import (
    MergeResourceGroupDefaultsRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.session_spec_preparer import (
    SessionSpecPreparer,
    SessionSpecPreparerArgs,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.specs.assign_container_user_mapping_rule import (
    AssignContainerUserMappingRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.specs.assign_network_config_rule import (
    AssignNetworkConfigRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.specs.assign_user_identity_rule import (
    AssignUserIdentityRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.specs.build_internal_data_rule import (
    BuildInternalDataRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.specs.inject_session_environ_rule import (
    InjectSessionEnvironRule,
)
from ai.backend.manager.sokovan.scheduling_controller.preparers.specs.resolve_vfolder_mounts_rule import (
    ResolveVFolderMountsRule,
)
from ai.backend.manager.sokovan.scheduling_controller.types import SessionValidationSpec
from ai.backend.manager.sokovan.scheduling_controller.validators.container_limit_rule import (
    ContainerLimitRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.dotfile_vfolder_conflict_rule import (
    DotfileVFolderConflictRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.image_slot_type_rule import (
    ImageSlotTypeRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.inference_model_folder_rule import (
    InferenceModelFolderRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.mount_name_validation_rule import (
    MountNameValidationRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.pending_session_count_limit_rule import (
    PendingSessionCountLimitRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.pending_session_resource_limit_rule import (
    PendingSessionResourceLimitRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.priority_limit_rule import (
    PriorityLimitRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.requested_slot_type_rule import (
    RequestedSlotTypeRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.required_resource_slot_rule import (
    RequiredResourceSlotRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.resource_limit_rule import (
    ResourceLimitRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.runner_reserved_environ_rule import (
    RunnerReservedEnvironRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.service_port_rule import (
    ServicePortRule,
)
from ai.backend.manager.sokovan.scheduling_controller.validators.session_spec_base import (
    SessionSpecValidator,
)
from ai.backend.manager.views.sokovan.scheduling import ComputeScheduleData
from ai.backend.manager.views.sokovan.session import (
    MarkTerminatingResult,
    SessionStatusTransition,
)
from ai.backend.manager.views.sokovan.session_creation import SessionSpecContext
from ai.backend.manager.views.sokovan.workload import (
    ResourceRequest,
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


@dataclass
class SchedulingControllerArgs:
    """Arguments for initializing SchedulingController."""

    repository: SchedulerRepository
    config_provider: ManagerConfigProvider
    storage_manager: StorageSessionManager
    event_producer: EventProducer
    valkey_schedule: ValkeyScheduleClient
    network_plugin_ctx: NetworkPluginContext
    hook_plugin_ctx: HookPluginContext
    agent_selector: AgentSelector
    post_transition_hooks: PostTransitionHookRegistry


class SchedulingController:
    """Controller for session lifecycle and scheduling operations management."""

    _repository: SchedulerRepository
    _config_provider: ManagerConfigProvider
    _storage_manager: StorageSessionManager
    _event_producer: EventProducer
    _valkey_schedule: ValkeyScheduleClient
    _network_plugin_ctx: NetworkPluginContext

    # Services
    _spec_preparer: SessionSpecPreparer
    _spec_validator: SessionSpecValidator
    _agent_selector: AgentSelector
    _metric_observer: SchedulerPhaseMetricObserver
    _operation_metrics: SchedulerOperationMetricObserver
    _hook_plugin_ctx: HookPluginContext
    _post_transition_hooks: PostTransitionHookRegistry

    def __init__(self, args: SchedulingControllerArgs) -> None:
        """Initialize the scheduling controller with required services."""
        self._repository = args.repository
        self._config_provider = args.config_provider
        self._storage_manager = args.storage_manager
        self._event_producer = args.event_producer
        self._valkey_schedule = args.valkey_schedule
        self._network_plugin_ctx = args.network_plugin_ctx
        self._hook_plugin_ctx = args.hook_plugin_ctx
        self._post_transition_hooks = args.post_transition_hooks

        # Initialize metric observers (singletons)
        self._metric_observer = SchedulerPhaseMetricObserver.instance()
        self._operation_metrics = SchedulerOperationMetricObserver.instance()

        # Draft-based spec preparer. Order matters — RG defaults merge
        # first so the pre-expand rules see the merged baseline; those
        # rules complete each group before expansion so a stored group
        # and its kernels hold the same values; the per-kernel spec
        # rules run after expansion. The resource rules determine
        # resource amounts and run with expansion alone via
        # prepare_resources() for the fitting check.
        self._spec_preparer = SessionSpecPreparer(
            SessionSpecPreparerArgs(
                resource_rules=(
                    MergeResourceGroupDefaultsRule(),
                    ComputeKernelResourcesRule(),
                    DropZeroResourceSlotsRule(),
                ),
                pre_expand_spec_rules=(
                    InjectSessionEnvironRule(),
                    ResolveVFolderMountsRule(),
                ),
                expand_rule=ExpandKernelGroupsRule(),
                spec_rules=(
                    AssignUserIdentityRule(),
                    AssignNetworkConfigRule(),
                    AssignContainerUserMappingRule(),
                    BuildInternalDataRule(),
                ),
            )
        )

        # Draft-based spec validator chain. Runs against the finalized
        # ``SessionSpec`` + ``SessionSpecContext``.
        self._spec_validator = SessionSpecValidator([
            PendingSessionCountLimitRule(),
            PendingSessionResourceLimitRule(),
            PriorityLimitRule(),
            ContainerLimitRule(),
            ImageSlotTypeRule(),
            RequestedSlotTypeRule(),
            RequiredResourceSlotRule(),
            ResourceLimitRule(),
            ServicePortRule(),
            MountNameValidationRule(),
            InferenceModelFolderRule(),
            DotfileVFolderConflictRule(),
            RunnerReservedEnvironRule(),
        ])
        self._agent_selector = args.agent_selector

    async def _verify_resource_group_accessible(self, draft: SessionSpecDraft) -> None:
        """Reject the draft when its target resource group is outside the
        requester's single-project allowlist.

        The scope decision and rejection live in the caller; the repository only
        performs DB reads.
        """
        resource_group_id = draft.scope.resource_group_id
        if resource_group_id is None:
            return
        domain_id = draft.scope.domain_id
        project_id = draft.scope.project_id
        user_uuid = draft.resource_spec.identity.user_uuid
        if user_uuid is None or domain_id is None or project_id is None:
            raise InternalServerError(
                "Unreachable: resource_group_id supplied without identity context",
            )
        accessible_rg_ids = await self._repository.query_accessible_resource_group_ids(
            domain_id=domain_id,
            project_id=project_id,
            user_id=UserID(user_uuid),
        )
        if resource_group_id not in accessible_rg_ids:
            rg_label = draft.scope.resource_group_name or resource_group_id
            raise InvalidAPIParameters(f"Resource group '{rg_label}' is not accessible")

    async def enqueue_session_from_draft(
        self,
        draft: SessionSpecDraft,
    ) -> SessionId:
        """Draft-based session enqueue entry point.

        Only input is the :class:`SessionSpecDraft` — request-envelope
        extras (sudo, model-definition overlay) ride on
        ``draft.resource_spec.internal_data_extras``.

        Flow:

        1. Shared context assembly (DB fetch + vfolder-mount resolution).
        2. Preparer chain → finalized ``SessionSpec``.
        3. ``PRE_ENQUEUE_SESSION`` hook — rejected calls raise.
        4. Validator chain — spec + context.
        5. ``SchedulerRepository.enqueue_session_from_spec`` — writer tx.
        6. Broadcast PENDING, request scheduling, ``POST_ENQUEUE_SESSION``.
        """
        rg_id = draft.scope.resource_group_id

        await self._verify_resource_group_accessible(draft)

        context = await self._build_session_spec_context(draft)
        spec = await self._finalize_session_spec(draft, context)

        await self._dispatch_pre_enqueue_hook()

        with self._metric_observer.measure_phase("scheduling_controller", rg_id, "spec_validation"):
            self._spec_validator.validate(spec, context)

        with self._metric_observer.measure_phase("scheduling_controller", rg_id, "enqueue"):
            session_id = await self._repository.enqueue_session_from_spec(spec)

        await self._notify_session_enqueued(spec, session_id)
        return session_id

    async def _build_session_spec_context(self, draft: SessionSpecDraft) -> SessionSpecContext:
        """Fetch the complete shared context of one enqueue request.

        The repository assembles everything (DB reads plus the
        storage-manager vfolder-mount resolution), so the context only
        ever exists in a complete state.
        """
        rg_id = draft.scope.resource_group_id
        with self._metric_observer.measure_phase("scheduling_controller", rg_id, "spec_context"):
            return await self._repository.fetch_session_spec_context(draft, resolve_mounts=True)

    async def _finalize_session_spec(
        self, draft: SessionSpecDraft, context: SessionSpecContext
    ) -> SessionSpec:
        """Run the preparer chain and promote the draft into a ``SessionSpec``."""
        rg_id = draft.scope.resource_group_id
        with self._metric_observer.measure_phase(
            "scheduling_controller", rg_id, "spec_preparation"
        ):
            resource_spec = await self._spec_preparer.prepare(draft.resource_spec, context)
            scope = SessionScope.model_validate(draft.scope.model_dump(exclude_none=True))
            return SessionSpec(resource_spec=resource_spec, scope=scope)

    async def _dispatch_pre_enqueue_hook(self) -> None:
        """Run the ``PRE_ENQUEUE_SESSION`` hook gate; a rejection raises."""
        hook_result = await self._hook_plugin_ctx.dispatch(
            "PRE_ENQUEUE_SESSION",
            # No handler reads arguments; pass a dataclass from plugin/hook_args.py once one does.
            (),
            return_when=ALL_COMPLETED,
        )
        if hook_result.status != PASSED:
            raise RejectedByHook.from_hook_result(hook_result)

    async def _notify_session_enqueued(self, spec: SessionSpec, session_id: SessionId) -> None:
        """Post-enqueue side effects: broadcast, scheduling request, POST hook."""
        log.trace(
            "session enqueued",
            session_id=session_id,
            session_name=spec.resource_spec.identity.session_name,
        )

        await self._event_producer.broadcast_events_batch([
            SchedulingBroadcastEvent(
                session_id=session_id,
                creation_id=spec.resource_spec.identity.creation_id,
                status_transition=str(SessionStatus.PENDING),
                reason="Session enqueued",
            )
        ])

        try:
            await self.mark_scheduling_needed([ScheduleType.SCHEDULE])
        except Exception as e:
            log.warning("scheduling request failed", session_id=session_id, exc_info=e)
        await self._hook_plugin_ctx.notify(
            "POST_ENQUEUE_SESSION",
            (PostEnqueueSessionHookArgs(session_id=SessionID(session_id)),),
        )

    @staticmethod
    def _build_requirement_items(
        prepared: ResourceSpecDraft,
        context: SessionSpecContext,
    ) -> list[ResourceRequirements]:
        """Parse the prepared resource draft into per-item placement
        requirements, order-aligned with ``prepared.kernel_specs``.

        The fitting check only reasons about resource amounts, so no
        kernel-shaped values are materialized.

        Raises:
            ImageNotFound: If a kernel group references an unknown image.
        """
        items: list[ResourceRequirements] = []
        for kernel_spec in prepared.kernel_specs:
            resource_input = kernel_spec.execution_spec.resource_input
            image_info = (
                context.global_info.image_infos.get(resource_input.image_id)
                if resource_input.image_id is not None
                else None
            )
            if image_info is None:
                raise ImageNotFound(f"Image '{resource_input.image_id}' not found")
            items.append(
                ResourceRequirements(
                    requested_slots=ResourceRequest(
                        slots={
                            ResourceSlotName(k): v
                            for k, v in ResourceSlotEntry.inputs_to_resource_slot(
                                resource_input.resources
                            ).items()
                        }
                    ),
                    required_architecture=ArchName(image_info.architecture),
                    container_count=1,
                )
            )
        return items

    async def _compute_schedule(
        self,
        prepared: ResourceSpecDraft,
        resource_group_id: ResourceGroupID,
        data: ComputeScheduleData,
    ) -> ComputeScheduleResult:
        items = self._build_requirement_items(prepared, data.spec_context)
        failure_hints: dict[int, UnschedulableReasonHint] = {}

        if items:
            cluster_mode = prepared.options.cluster_mode
            if cluster_mode is None:
                raise InternalServerError("cluster_mode unresolved after the defaults merge")
            scheduling_target = prepared.options.scheduling_target
            if scheduling_target.agent_selection_policy is None:
                raise InternalServerError(
                    "agent_selection_policy unresolved after the defaults merge"
                )
            plan = PlacementPlan.from_items(items, cluster_mode)
            criteria = AgentSelectionCriteria(
                # The fitting check has no real session; the id only feeds
                # the failed-agent retry filter, which is a no-op here.
                session_id=SessionId(uuid4()),
                resource_group_id=resource_group_id,
                requirements=plan.requirements(),
                agent_selection_policy=scheduling_target.agent_selection_policy,
                designated_agent_ids=list(scheduling_target.designated_agents) or None,
                # The fitting check has no preemption context
                job_priority=0,
                victim_candidates=None,
                # Group constraints are not applied to the fitting check: it
                # answers "does this fit", and loading the group observations
                # on this path is a separate decision (BEP-1064 open question).
                session_group=None,
            )
            # Trackers are throwaway here: the fitting check only needs the
            # immutable observations, never the committed batch state. The
            # same builder as the real scheduling pass is used; only the
            # retry-failure hints are absent.
            trackers = build_agent_trackers(data.resources)
            # The fitting check consumes resolvable placement failures as
            # computed results; absolute failures (no candidate agents at all,
            # an exclusion filter leaving none) propagate as whole-request
            # errors.
            # The victim-less criteria never enter the preemption path, so
            # the order is only a pool key placeholder here.
            computation = await self._agent_selector.compute_placements(
                data.agent_selection_strategy,
                trackers,
                criteria,
                data.limit,
                PreemptionOrder.OLDEST,
            )
            for failure in computation.failures:
                reason = UnschedulableReasonHint(
                    required_reduction=(
                        tuple(
                            ResourceSlotEntry(
                                resource_type=ResourceSlotName(str(k)),
                                quantity=format(v, "f"),
                            )
                            for k, v in failure.missing_slots.items()
                        )
                        if failure.missing_slots
                        else None
                    ),
                )
                for index in plan.groups[failure.requirement_index].indices:
                    failure_hints[index] = reason

        kernel_result = [
            ComputeScheduleKernelResult(
                requested_slots=tuple(kernel_spec.execution_spec.resource_input.resources),
                requested_architecture=item.required_architecture,
                success=index not in failure_hints,
                reason_hint=failure_hints.get(index),
            )
            for index, (item, kernel_spec) in enumerate(
                zip(items, prepared.kernel_specs, strict=True)
            )
        ]
        return ComputeScheduleResult(kernel_results=kernel_result)

    async def compute_schedule(
        self,
        resource_group_id: ResourceGroupID,
        draft: ResourceSpecDraft,
    ) -> ComputeScheduleResult:
        """Compute whether each kernel of a would-be session fits the target
        resource group's nodes, without provisioning.

        Runs the resource rules (the same instances the enqueue chain
        uses) over a resource-only read bundle, then drives the real
        agent selector against a live snapshot of the group's agents.
        Results correspond positionally to ``draft.options.kernel_groups``.
        """
        image_ids: list[ImageID] = []
        seen_ids: set[ImageID] = set()
        for group in draft.options.kernel_groups or ():
            image_id = group.execution_spec.resource_input.image_id
            if image_id is None or image_id in seen_ids:
                continue
            seen_ids.add(image_id)
            image_ids.append(image_id)
        # An unknown resource group (ResourceGroupNotFound) is a request error,
        # not a per-kernel fitting outcome, so let it propagate to the caller.
        fetched = await self._repository.fetch_compute_schedule_data(resource_group_id, image_ids)
        prepared = await self._spec_preparer.prepare_resources(draft, fetched.spec_context)
        return await self._compute_schedule(prepared, resource_group_id, fetched)

    async def mark_scheduling_needed(self, schedule_types: Sequence[ScheduleType]) -> None:
        """
        Request scheduling operations for the next cycle.

        This is the public interface for requesting scheduling operations.
        The actual scheduling will be handled internally by the coordinator.

        Args:
            schedule_types: Types of scheduling to request
        """
        if not schedule_types:
            return
        await self._valkey_schedule.mark_schedules_needed_batch([st.value for st in schedule_types])
        log.debug("scheduling requested: {}", ", ".join(st.value for st in schedule_types))

    async def mark_sessions_for_termination(
        self,
        session_ids: list[SessionId],
        reason: KernelLifecycleEventReason = KernelLifecycleEventReason.USER_REQUESTED,
        *,
        forced: bool = False,
        message: str = "mark_terminating success",
    ) -> MarkTerminatingResult:
        """
        Mark multiple sessions and their kernels for termination by updating their status to TERMINATING.

        When forced=True, sessions skip TERMINATING and go directly to TERMINATED so the manager
        immediately considers the session done and frees resources.

        Args:
            session_ids: List of session IDs to terminate
            reason: Reason for termination
            forced: If True, skip TERMINATING and set directly to TERMINATED
            message: Optional scheduling-history message for a TERMINATING transition

        Returns:
            MarkTerminatingResult with categorized session statuses
        """
        result = await self._repository.mark_sessions_terminating(
            session_ids,
            reason,
            forced=forced,
            message=message,
        )
        await self._post_transition_hooks.notify(result.transitions)
        if result.has_processed():
            log.trace(
                "sessions marked for termination",
                session_count=result.processed_count(),
                cancelled_count=len(result.cancelled_sessions),
                terminating_count=len(result.terminating_sessions),
                force_terminated_count=len(result.force_terminated_sessions),
            )

            # Broadcast status events for cancelled, terminating, and force-terminated sessions
            broadcast_events: list[AbstractBroadcastEvent] = [
                SchedulingBroadcastEvent(
                    session_id=session_id,
                    creation_id="",
                    status_transition=str(SessionStatus.CANCELLED),
                    reason=reason,
                )
                for session_id in result.cancelled_sessions
            ]
            broadcast_events.extend([
                SchedulingBroadcastEvent(
                    session_id=session_id,
                    creation_id="",
                    status_transition=str(SessionStatus.TERMINATING),
                    reason=reason,
                )
                for session_id in result.terminating_sessions
            ])
            broadcast_events.extend([
                SchedulingBroadcastEvent(
                    session_id=session_id,
                    creation_id="",
                    status_transition=str(SessionStatus.TERMINATED),
                    reason=reason,
                )
                for session_id in result.force_terminated_sessions
            ])
            if broadcast_events:
                await self._event_producer.broadcast_events_batch(broadcast_events)
            # Record metric for termination attempts
            self._operation_metrics.observe_success(
                operation="mark_sessions_terminating",
                count=result.processed_count(),
            )
            # Request termination scheduling for the next cycle
            schedule_types = [ScheduleType.TERMINATE]

            # For force-terminated sessions, store session IDs in Valkey for container cleanup
            if result.force_terminated_sessions:
                await self._valkey_schedule.add_force_terminated_sessions(
                    result.force_terminated_sessions
                )
                schedule_types.append(ScheduleType.CLEANUP_FORCE_TERMINATED)

            await self.mark_scheduling_needed(schedule_types)

        return result

    async def mark_sessions_status(
        self,
        session_ids: list[SessionId],
        to_status: SessionStatus,
        reason: KernelLifecycleEventReason,
    ) -> list[SessionId]:
        """
        Move sessions to ``to_status`` and broadcast the transition.

        Terminal sessions are skipped. Used by the preemption path (BEP-1055):
        RUNNING -> PREEMPTED when a victim is confirmed, and PREEMPTED -> PENDING
        when a reschedule victim is re-enqueued.

        Args:
            session_ids: Sessions to transition
            to_status: Target session status
            reason: Status reason recorded on the transitioned sessions

        Returns:
            IDs of the sessions actually transitioned.
        """
        transitions = await self._repository.mark_sessions_status(session_ids, to_status, reason)
        return await self._announce_transitions(transitions, to_status, reason)

    async def reschedule_stalled_creating_sessions(
        self, session_ids: list[SessionId], phase: str
    ) -> list[SessionId]:
        """
        Move the sessions that have been CREATING longer than the session start
        timeout, with a kernel still not running, to RESCHEDULING.

        Args:
            session_ids: Candidate sessions
            phase: Scheduling history phase to record

        Returns:
            IDs of the sessions actually transitioned.
        """
        if not session_ids:
            return []

        now = await self._repository.get_db_now()
        updater = StalledCreatingSessionBatchUpdater(
            session_ids=session_ids,
            to_status=SessionStatus.RESCHEDULING,
            status_changed_at=now,
            entered_before=now - timedelta(seconds=START_SESSION_TIMEOUT_SEC),
        )
        message = (
            f"kernels not running {START_SESSION_TIMEOUT_SEC:g} seconds "
            "after the session entered CREATING"
        )
        transitions = await self._repository.update_with_history(
            updater,
            [
                SessionHistoryToCreate(
                    session_id=SessionID(session_id),
                    creator=SessionSchedulingHistoryCreator(
                        phase=phase,
                        result=SchedulingResult.EXPIRED,
                        message=message,
                        from_status=SessionStatus.CREATING,
                        to_status=SessionStatus.RESCHEDULING,
                    ),
                )
                for session_id in session_ids
            ],
        )
        return await self._announce_transitions(
            transitions,
            SessionStatus.RESCHEDULING,
            KernelLifecycleEventReason.HANG_TIMEOUT,
        )

    async def _announce_transitions(
        self,
        transitions: list[SessionStatusTransition],
        to_status: SessionStatus,
        reason: KernelLifecycleEventReason,
    ) -> list[SessionId]:
        """Run the post-transition hooks and broadcast the sessions that moved."""
        if not transitions:
            return []
        await self._post_transition_hooks.notify(transitions)
        marked_sessions = [transition.session_id for transition in transitions]

        log.trace(
            "sessions marked with status", session_count=len(marked_sessions), to_status=to_status
        )
        await self._event_producer.broadcast_events_batch([
            SchedulingBroadcastEvent(
                session_id=session_id,
                creation_id="",
                status_transition=str(to_status),
                reason=reason,
            )
            for session_id in marked_sessions
        ])
        self._operation_metrics.observe_success(
            operation="mark_sessions_status",
            count=len(marked_sessions),
        )
        return marked_sessions

    async def validate_session_spec(self, spec: SessionValidationSpec) -> None:
        # TODO: Refactor to use ValidationRule
        alias_destinations = [
            entry.mount_destination
            for entry in spec.mount_entries
            if entry.mount_destination is not None
        ]
        if len(alias_destinations) != len(set(alias_destinations)):
            raise InvalidAPIParameters("Duplicate alias folder name exists.")
        original_refs = {str(entry.vfolder_id) for entry in spec.mount_entries}
        for alias_name in alias_destinations:
            if alias_name.startswith("/home/work/"):
                alias_name = alias_name.replace("/home/work/", "")
            if alias_name == "":
                raise InvalidAPIParameters("Alias name cannot be empty.")
            if not verify_mount_destination(alias_name):
                raise InvalidAPIParameters(str(alias_name) + " is reserved for internal path.")
            if alias_name in original_refs:
                raise InvalidAPIParameters(
                    "Alias name cannot be set to an existing folder name: " + str(alias_name)
                )
        # Validate resource slots
        available_resource_slots = (
            await self._config_provider.legacy_etcd_config_loader.get_resource_slots()
        )
        try:
            ResourceSlot.from_user_input(
                spec.resource_spec.resource_slots, available_resource_slots
            )
        except ValueError as e:
            raise InvalidAPIParameters(f"Invalid resource allocation: {e}") from e
        # Validate Image
        user = current_user()
        if user is None:
            raise InvalidAPIParameters("User context is required for image validation.")
        await self._repository.check_available_image(spec.image_id, user.domain_name, user.user_id)
