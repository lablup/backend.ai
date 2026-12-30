"""Factory functions for creating scheduler components and coordinator handlers."""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass
from typing import TYPE_CHECKING

from ai.backend.common.clients.valkey_client.valkey_schedule import ValkeyScheduleClient
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.manager.clients.agent.pool import AgentClientPool
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.plugin.network import NetworkPluginContext
from ai.backend.manager.repositories.fair_share.repository import FairShareRepository
from ai.backend.manager.repositories.resource_usage_history.repository import (
    ResourceUsageHistoryRepository,
)
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.repositories.system_session_environ.repository import (
    SystemSessionEnvironRepository,
)
from ai.backend.manager.sokovan.scheduler.hooks.post_transition import (
    PostTransitionHookRegistry,
)
from ai.backend.manager.sokovan.scheduler.types import ScheduleType

if TYPE_CHECKING:
    from ai.backend.manager.sokovan.scheduling_controller.scheduling_controller import (
        SchedulingController,
    )

from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import KernelMatchType, SessionStatus
from ai.backend.manager.sokovan.scheduler.fair_share.aggregator import FairShareAggregator
from ai.backend.manager.sokovan.scheduler.fair_share.calculator import FairShareFactorCalculator
from ai.backend.manager.sokovan.scheduler.handlers.base import SessionLifecycleHandler
from ai.backend.manager.sokovan.scheduler.handlers.cleanup.base import CleanupHandler
from ai.backend.manager.sokovan.scheduler.handlers.cleanup.force_terminated import (
    CleanupForceTerminatedHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.kernel.base import KernelLifecycleHandler
from ai.backend.manager.sokovan.scheduler.handlers.kernel.sweep_stale_kernels import (
    SweepStaleKernelsKernelHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.check_precondition import (
    CheckPreconditionLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.deprioritize_sessions import (
    DeprioritizeSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.preempt_sessions import (
    PreemptSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.release_reserved_sessions import (
    ReleaseReservedSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.reschedule_sessions import (
    RescheduleSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.reschedule_stalled_creating_sessions import (
    RescheduleStalledCreatingSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.schedule_sessions import (
    ScheduleSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.start_sessions import (
    StartSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.terminate_sessions import (
    TerminateSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.maintenance.sweep_sessions import (
    SweepSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.observer.base import KernelObserver
from ai.backend.manager.sokovan.scheduler.handlers.observer.fair_share import FairShareObserver
from ai.backend.manager.sokovan.scheduler.launcher.launcher import (
    SessionLauncher,
    SessionLauncherArgs,
)
from ai.backend.manager.sokovan.scheduler.provisioner.provisioner import (
    SessionProvisioner,
    SessionProvisionerArgs,
)
from ai.backend.manager.sokovan.scheduler.provisioner.selectors.selector import AgentSelector
from ai.backend.manager.sokovan.scheduler.provisioner.sequencers.fifo import FIFOSequencer
from ai.backend.manager.sokovan.scheduler.provisioner.validators.dependencies import (
    DependenciesValidator,
)
from ai.backend.manager.sokovan.scheduler.provisioner.validators.reserved_batch import (
    ReservedBatchSessionValidator,
)
from ai.backend.manager.sokovan.scheduler.provisioner.validators.resource_policy import (
    ResourcePolicyValidator,
)
from ai.backend.manager.sokovan.scheduler.provisioner.validators.validator import (
    SchedulingValidator,
)
from ai.backend.manager.sokovan.scheduler.scheduler import (
    SchedulerComponents,
    create_scheduler_components,
)
from ai.backend.manager.sokovan.scheduler.terminator.terminator import (
    SessionTerminator,
    SessionTerminatorArgs,
)
from ai.backend.manager.views.sokovan.result import PromotionSpec


def create_default_scheduler_components(
    scheduler_repository: SchedulerRepository,
    fair_share_repository: FairShareRepository,
    system_session_environ_repository: SystemSessionEnvironRepository,
    config_provider: ManagerConfigProvider,
    agent_client_pool: AgentClientPool,
    network_plugin_ctx: NetworkPluginContext,
    valkey_schedule: ValkeyScheduleClient,
    agent_selector: AgentSelector,
    post_transition_hooks: PostTransitionHookRegistry,
) -> SchedulerComponents:
    """
    Create scheduler components with default configuration.

    Args:
        scheduler_repository: The repository for accessing system data
        fair_share_repository: The fair share repository for sequencing
        system_session_environ_repository: The repository for the environ rows the launcher injects
        config_provider: The manager configuration provider
        agent_client_pool: Pool for managing agent clients
        network_plugin_ctx: Network plugin context for network management
        valkey_schedule: Valkey client for scheduling operations
        agent_selector: Agent selector shared with the scheduling controller
        post_transition_hooks: Post-transition hooks shared with the scheduling controller

    Returns:
        A configured SchedulerComponents instance
    """
    # Create provisioner components
    sequencer = FIFOSequencer()
    validator = SchedulingValidator([
        DependenciesValidator(),
        ReservedBatchSessionValidator(),
        ResourcePolicyValidator(),
    ])

    # Create provisioner
    provisioner = SessionProvisioner(
        SessionProvisionerArgs(
            validator=validator,
            default_sequencer=sequencer,
            agent_selector=agent_selector,
            repository=scheduler_repository,
            fair_share_repository=fair_share_repository,
            config_provider=config_provider,
            valkey_schedule=valkey_schedule,
        )
    )

    # Create launcher
    launcher = SessionLauncher(
        SessionLauncherArgs(
            scheduler_repository=scheduler_repository,
            system_session_environ_repository=system_session_environ_repository,
            agent_client_pool=agent_client_pool,
            network_plugin_ctx=network_plugin_ctx,
            config_provider=config_provider,
            valkey_schedule=valkey_schedule,
        )
    )

    # Create terminator
    terminator = SessionTerminator(
        SessionTerminatorArgs(
            repository=scheduler_repository,
            agent_client_pool=agent_client_pool,
            valkey_schedule=valkey_schedule,
        )
    )

    return create_scheduler_components(
        provisioner=provisioner,
        launcher=launcher,
        terminator=terminator,
        repository=scheduler_repository,
        config_provider=config_provider,
        agent_client_pool=agent_client_pool,
        network_plugin_ctx=network_plugin_ctx,
        post_transition_hooks=post_transition_hooks,
    )


# =============================================================================
# Coordinator Handlers
# =============================================================================


@dataclass
class CoordinatorHandlers:
    """Container for all handlers and specs injected into Coordinator.

    This dataclass decouples the Coordinator from handler creation logic,
    allowing handlers to be created externally and injected.
    """

    lifecycle_handlers: Mapping[ScheduleType, SessionLifecycleHandler]
    promotion_specs: Mapping[ScheduleType, PromotionSpec]
    kernel_handlers: Mapping[ScheduleType, KernelLifecycleHandler]
    kernel_observers: Mapping[ScheduleType, KernelObserver]
    cleanup_handlers: Mapping[ScheduleType, CleanupHandler]


@dataclass
class CoordinatorHandlersArgs:
    """Arguments for creating CoordinatorHandlers."""

    provisioner: SessionProvisioner
    launcher: SessionLauncher
    terminator: SessionTerminator
    scheduler_repository: SchedulerRepository
    valkey_schedule: ValkeyScheduleClient
    scheduling_controller: SchedulingController
    fair_share_aggregator: FairShareAggregator
    fair_share_calculator: FairShareFactorCalculator
    resource_usage_repository: ResourceUsageHistoryRepository
    fair_share_repository: FairShareRepository


def create_coordinator_handlers(args: CoordinatorHandlersArgs) -> CoordinatorHandlers:
    """Create all handlers and specs for the Coordinator.

    This factory function centralizes handler creation, decoupling the
    Coordinator from the details of handler instantiation.
    """
    lifecycle_handlers = _create_lifecycle_handlers(args)
    promotion_specs = _create_promotion_specs()
    kernel_handlers = _create_kernel_handlers(args)
    kernel_observers = _create_kernel_observers(args)
    cleanup_handlers = _create_cleanup_handlers(args)

    return CoordinatorHandlers(
        lifecycle_handlers=lifecycle_handlers,
        promotion_specs=promotion_specs,
        kernel_handlers=kernel_handlers,
        kernel_observers=kernel_observers,
        cleanup_handlers=cleanup_handlers,
    )


def _create_lifecycle_handlers(
    args: CoordinatorHandlersArgs,
) -> Mapping[ScheduleType, SessionLifecycleHandler]:
    """Create lifecycle handlers mapping."""
    return {
        ScheduleType.SCHEDULE: ScheduleSessionsLifecycleHandler(
            args.provisioner,
            args.scheduler_repository,
            args.scheduling_controller,
        ),
        ScheduleType.DEPRIORITIZE: DeprioritizeSessionsLifecycleHandler(
            args.scheduler_repository,
        ),
        ScheduleType.CHECK_PRECONDITION: CheckPreconditionLifecycleHandler(
            args.launcher,
            args.scheduler_repository,
        ),
        ScheduleType.START: StartSessionsLifecycleHandler(
            args.launcher,
            args.scheduler_repository,
        ),
        ScheduleType.TERMINATE: TerminateSessionsLifecycleHandler(
            args.terminator,
            args.scheduler_repository,
        ),
        ScheduleType.RELEASE_RESERVED: ReleaseReservedSessionsLifecycleHandler(
            args.scheduler_repository,
        ),
        ScheduleType.PREEMPTED: PreemptSessionsLifecycleHandler(
            args.scheduler_repository,
            args.scheduling_controller,
        ),
        ScheduleType.RESCHEDULING: RescheduleSessionsLifecycleHandler(
            args.terminator,
            args.scheduler_repository,
            args.scheduling_controller,
        ),
        ScheduleType.CHECK_CREATING_TIMEOUT: RescheduleStalledCreatingSessionsLifecycleHandler(
            args.scheduling_controller,
        ),
        ScheduleType.SWEEP: SweepSessionsLifecycleHandler(
            args.scheduler_repository,
        ),
    }


def _create_promotion_specs() -> Mapping[ScheduleType, PromotionSpec]:
    """Create promotion specs mapping.

    Kernel matching semantics:
    - NOT_ANY: None of the kernels should be in these statuses (used for "no longer in X" checks)
    - ANY: At least one kernel should be in these statuses (used for early detection)
    - ALL: All kernels must be in these statuses (used for completion checks)
    """
    return {
        # Promote to PREPARED when no kernel is in pre-prepared states.
        # Includes SCHEDULED to handle cases where kernels advance to PREPARED
        # while the session status update to PREPARING hasn't happened yet.
        # Promote to SCHEDULED when no kernel still holds an unadmitted
        # reservation (kernel admission is the RELEASE_RESERVED cycle's job)
        ScheduleType.CHECK_RESERVED_PROGRESS: PromotionSpec(
            name="promote-to-scheduled",
            target_statuses=[SessionStatus.RESERVED],
            target_kernel_statuses=[KernelStatus.RESERVED],
            kernel_match_type=KernelMatchType.NOT_ANY,
            success_status=SessionStatus.SCHEDULED,
            reason=KernelLifecycleEventReason.TRIGGERED_BY_SCHEDULER,
        ),
        ScheduleType.CHECK_PULLING_PROGRESS: PromotionSpec(
            name="promote-to-prepared",
            target_statuses=[
                SessionStatus.SCHEDULED,
                SessionStatus.PREPARING,
                SessionStatus.PULLING,
            ],
            target_kernel_statuses=list(KernelStatus.pre_prepared_statuses()),
            kernel_match_type=KernelMatchType.NOT_ANY,
            success_status=SessionStatus.PREPARED,
            reason=KernelLifecycleEventReason.TRIGGERED_BY_SCHEDULER,
        ),
        # Promote to RUNNING when every kernel is past the pre-running states and none has
        # ended (detect-termination takes a session with an ended kernel).
        ScheduleType.CHECK_CREATING_PROGRESS: PromotionSpec(
            name="promote-to-running",
            # PREPARED: the kernels ran before a start attempt recorded its result.
            target_statuses=[SessionStatus.CREATING, SessionStatus.PREPARED],
            target_kernel_statuses=[
                *KernelStatus.pre_running_statuses(),
                KernelStatus.TERMINATED,
                KernelStatus.CANCELLED,
            ],
            kernel_match_type=KernelMatchType.NOT_ANY,
            success_status=SessionStatus.RUNNING,
            reason=KernelLifecycleEventReason.TRIGGERED_BY_SCHEDULER,
        ),
        # Promote to TERMINATED when all kernels are in terminal states
        ScheduleType.CHECK_TERMINATING_PROGRESS: PromotionSpec(
            name="promote-to-terminated",
            target_statuses=[SessionStatus.TERMINATING],
            target_kernel_statuses=list(KernelStatus.terminal_statuses()),
            kernel_match_type=KernelMatchType.ALL,
            success_status=SessionStatus.TERMINATED,
            reason=KernelLifecycleEventReason.TRIGGERED_BY_SCHEDULER,
        ),
        # Detect abnormal termination when ANY kernel is TERMINATED or CANCELLED
        # Covers all active session states where kernels can be terminated
        ScheduleType.DETECT_KERNEL_TERMINATION: PromotionSpec(
            name="detect-termination",
            target_statuses=[
                SessionStatus.PENDING,
                SessionStatus.SCHEDULED,
                SessionStatus.PREPARING,
                SessionStatus.PULLING,
                SessionStatus.PREPARED,
                SessionStatus.CREATING,
                SessionStatus.RUNNING,
                SessionStatus.DEPRIORITIZING,
            ],
            target_kernel_statuses=[KernelStatus.TERMINATED, KernelStatus.CANCELLED],
            kernel_match_type=KernelMatchType.ANY,
            success_status=SessionStatus.TERMINATING,
            reason=KernelLifecycleEventReason.ABNORMAL_TERMINATION,
        ),
    }


def _create_kernel_handlers(
    args: CoordinatorHandlersArgs,
) -> Mapping[ScheduleType, KernelLifecycleHandler]:
    """Create kernel handlers mapping."""
    return {
        ScheduleType.SWEEP_STALE_KERNELS: SweepStaleKernelsKernelHandler(
            args.terminator,
        ),
    }


def _create_kernel_observers(
    args: CoordinatorHandlersArgs,
) -> Mapping[ScheduleType, KernelObserver]:
    """Create kernel observers mapping.

    Observers are read-only operations that collect data without changing
    kernel state. Used for fair share usage tracking, metrics, etc.
    """
    return {
        ScheduleType.OBSERVE_FAIR_SHARE: FairShareObserver(
            aggregator=args.fair_share_aggregator,
            calculator=args.fair_share_calculator,
            resource_usage_repository=args.resource_usage_repository,
            fair_share_repository=args.fair_share_repository,
            scheduler_repository=args.scheduler_repository,
        ),
    }


def _create_cleanup_handlers(
    args: CoordinatorHandlersArgs,
) -> Mapping[ScheduleType, CleanupHandler]:
    """Create cleanup handlers mapping.

    Cleanup handlers read work items from Valkey and perform cleanup operations.
    Unlike lifecycle handlers, they do not rely on DB session status queries.
    """
    return {
        ScheduleType.CLEANUP_FORCE_TERMINATED: CleanupForceTerminatedHandler(
            terminator=args.terminator,
            repository=args.scheduler_repository,
            valkey_schedule=args.valkey_schedule,
        ),
    }
