from dataclasses import dataclass

from ai.backend.common.clients.valkey_client.valkey_container_log.client import (
    ValkeyContainerLogClient,
)
from ai.backend.common.clients.valkey_client.valkey_live.client import ValkeyLiveClient
from ai.backend.common.clients.valkey_client.valkey_stat.client import ValkeyStatClient
from ai.backend.common.clients.valkey_client.valkey_stream.client import ValkeyStreamClient
from ai.backend.common.etcd import AsyncEtcd
from ai.backend.common.events.dispatcher import (
    CoalescingOptions,
    EventDispatcher,
    EventProducer,
)
from ai.backend.common.events.event_types.agent.anycast import (
    AgentErrorEvent,
    AgentHeartbeatEvent,
    AgentImagesRemoveEvent,
    AgentInstalledImagesRemoveEvent,
    AgentStartedEvent,
    AgentTerminatedEvent,
    DoAgentResourceCheckEvent,
)
from ai.backend.common.events.event_types.artifact.anycast import (
    ModelImportDoneEvent,
    ModelMetadataFetchDoneEvent,
    ModelVerifyingEvent,
)
from ai.backend.common.events.event_types.artifact_registry.anycast import (
    DoScanReservoirRegistryEvent,
)
from ai.backend.common.events.event_types.bgtask.broadcast import (
    BgtaskCancelledEvent,
    BgtaskDoneEvent,
    BgtaskFailedEvent,
    BgtaskPartialSuccessEvent,
    BgtaskUpdatedEvent,
)
from ai.backend.common.events.event_types.idle.anycast import DoIdleCheckEvent
from ai.backend.common.events.event_types.image.anycast import (
    ImagePullFailedEvent,
    ImagePullFinishedEvent,
    ImagePullStartedEvent,
)
from ai.backend.common.events.event_types.kernel.anycast import (
    DoSyncKernelLogsEvent,
    KernelCancelledAnycastEvent,
    KernelCreatingAnycastEvent,
    KernelPreparingAnycastEvent,
    KernelPullingAnycastEvent,
    KernelStartedAnycastEvent,
    KernelTerminatedAnycastEvent,
    KernelTerminatingAnycastEvent,
)
from ai.backend.common.events.event_types.kernel.broadcast import (
    KernelCancelledBroadcastEvent,
    KernelCreatingBroadcastEvent,
    KernelPreparingBroadcastEvent,
    KernelPullingBroadcastEvent,
    KernelStartedBroadcastEvent,
    KernelTerminatedBroadcastEvent,
    KernelTerminatingBroadcastEvent,
)
from ai.backend.common.events.event_types.notification.anycast import (
    NotificationTriggeredEvent,
)
from ai.backend.common.events.event_types.schedule.anycast import (
    DoDeploymentLifecycleEvent,
    DoDeploymentLifecycleIfNeededEvent,
    DoReconcileProcessEvent,
    DoReconcileProcessIfNeededEvent,
    DoRouteLifecycleEvent,
    DoRouteLifecycleIfNeededEvent,
    DoSokovanProcessIfNeededEvent,
    DoSokovanProcessScheduleEvent,
)
from ai.backend.common.events.event_types.schedule.broadcast import (
    ReplicaStatusChangedBroadcastEvent,
)
from ai.backend.common.events.event_types.service_discovery.anycast import (
    DoSweepStaleServicesEvent,
    ServiceDeregisteredEvent,
    ServiceRegisteredEvent,
)
from ai.backend.common.events.event_types.session.anycast import (
    DoTerminateSessionEvent,
    ExecutionCancelledAnycastEvent,
    ExecutionFinishedAnycastEvent,
    ExecutionStartedAnycastEvent,
    ExecutionTimeoutAnycastEvent,
    SessionCancelledAnycastEvent,
    SessionCheckingPrecondAnycastEvent,
    SessionEnqueuedAnycastEvent,
    SessionFailureAnycastEvent,
    SessionStartedAnycastEvent,
    SessionSuccessAnycastEvent,
    SessionTerminatedAnycastEvent,
    SessionTerminatingAnycastEvent,
)
from ai.backend.common.events.event_types.session.broadcast import (
    SchedulingBroadcastEvent,
    SessionCancelledBroadcastEvent,
    SessionEnqueuedBroadcastEvent,
    SessionFailureBroadcastEvent,
    SessionSuccessBroadcastEvent,
    SessionTerminatedBroadcastEvent,
    SessionTerminatingBroadcastEvent,
)
from ai.backend.common.events.event_types.storage_status.anycast import (
    StorageStatusReportEvent,
)
from ai.backend.common.events.event_types.vfolder.anycast import (
    VFolderCloneFailureEvent,
    VFolderCloneSuccessEvent,
    VFolderDeletionFailureEvent,
    VFolderDeletionSuccessEvent,
)
from ai.backend.common.events.hub.hub import EventHub
from ai.backend.common.plugin.event import EventDispatcherPluginContext
from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.event_dispatcher.handlers.artifact import ArtifactEventHandler
from ai.backend.manager.event_dispatcher.handlers.artifact_registry import (
    ArtifactRegistryEventHandler,
)
from ai.backend.manager.event_dispatcher.handlers.propagator import PropagatorEventHandler
from ai.backend.manager.event_dispatcher.handlers.schedule import ScheduleEventHandler
from ai.backend.manager.idle import IdleCheckerHost
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.registry import AgentRegistry
from ai.backend.manager.repositories.repositories import Repositories
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.services.artifact.service import ArtifactService
from ai.backend.manager.services.notification.service import NotificationService
from ai.backend.manager.sokovan.deployment.coordinator import DeploymentCoordinator
from ai.backend.manager.sokovan.deployment.route.coordinator import RouteCoordinator
from ai.backend.manager.sokovan.reconciler.coordinator import ReconcilerCoordinator
from ai.backend.manager.sokovan.scheduler.coordinator import ScheduleCoordinator
from ai.backend.manager.sokovan.scheduling_controller.scheduling_controller import (
    SchedulingController,
)

from .handlers.agent import AgentEventHandler
from .handlers.idle_check import IdleCheckEventHandler
from .handlers.image import ImageEventHandler
from .handlers.kernel import KernelEventHandler
from .handlers.notification import NotificationEventHandler
from .handlers.service_catalog import ServiceCatalogEventHandler
from .handlers.session import SessionEventHandler
from .handlers.storage_status import StorageStatusEventHandler
from .handlers.stream_cleanup import StreamCleanupEventHandler
from .handlers.vfolder import VFolderEventHandler
from .reporters import EventLogger


@dataclass
class DispatcherArgs:
    valkey_container_log: ValkeyContainerLogClient
    valkey_live: ValkeyLiveClient
    valkey_stat: ValkeyStatClient
    valkey_stream: ValkeyStreamClient
    schedule_coordinator: ScheduleCoordinator
    scheduling_controller: SchedulingController
    deployment_coordinator: DeploymentCoordinator
    route_coordinator: RouteCoordinator
    reconciler_coordinator: ReconcilerCoordinator
    scheduler_repository: SchedulerRepository
    event_hub: EventHub
    agent_registry: AgentRegistry
    db: ExtendedAsyncSAEngine
    etcd: AsyncEtcd
    idle_checker_host: IdleCheckerHost
    event_dispatcher_plugin_ctx: EventDispatcherPluginContext
    repositories: Repositories
    notification_service: NotificationService
    artifact_service: ArtifactService
    storage_manager: StorageSessionManager
    config_provider: ManagerConfigProvider
    event_producer: EventProducer


class Dispatchers:
    _db: ExtendedAsyncSAEngine
    _propagator_handler: PropagatorEventHandler
    _agent_event_handler: AgentEventHandler
    _image_event_handler: ImageEventHandler
    _kernel_event_handler: KernelEventHandler
    _schedule_event_handler: ScheduleEventHandler
    _session_event_handler: SessionEventHandler
    _vfolder_event_handler: VFolderEventHandler
    _idle_check_event_handler: IdleCheckEventHandler
    _notification_event_handler: NotificationEventHandler
    _artifact_event_handler: ArtifactEventHandler
    _artifact_registry_event_handler: ArtifactRegistryEventHandler
    _service_catalog_event_handler: ServiceCatalogEventHandler
    _storage_status_event_handler: StorageStatusEventHandler
    stream_cleanup_handler: StreamCleanupEventHandler

    def __init__(self, args: DispatcherArgs) -> None:
        """
        Initialize the Dispatchers with the given arguments.
        """
        self._db = args.db
        self._propagator_handler = PropagatorEventHandler(args.event_hub)
        self._agent_event_handler = AgentEventHandler(
            args.agent_registry,
            args.db,
            args.event_dispatcher_plugin_ctx,
            args.repositories.agent.repository,
            args.event_producer,
        )
        self._image_event_handler = ImageEventHandler(
            args.agent_registry,
            args.db,
            args.schedule_coordinator,
        )

        self._kernel_event_handler = KernelEventHandler(
            args.valkey_container_log,
            args.valkey_stat,
            args.valkey_stream,
            args.agent_registry,
            args.db,
            args.schedule_coordinator,
        )
        self._schedule_event_handler = ScheduleEventHandler(
            args.schedule_coordinator,
            args.scheduling_controller,
            args.deployment_coordinator,
            args.route_coordinator,
            args.reconciler_coordinator,
            args.event_hub,
        )
        self._session_event_handler = SessionEventHandler(
            args.agent_registry,
            args.db,
            args.repositories.session.repository,
            args.event_dispatcher_plugin_ctx,
            args.scheduling_controller,
            args.valkey_live,
        )
        self._vfolder_event_handler = VFolderEventHandler(args.db)
        self._idle_check_event_handler = IdleCheckEventHandler(args.idle_checker_host)
        self._notification_event_handler = NotificationEventHandler(args.notification_service)
        self._artifact_event_handler = ArtifactEventHandler(
            args.repositories.artifact.repository,
            args.repositories.huggingface_registry.repository,
            args.repositories.reservoir_registry.repository,
            args.config_provider,
            args.event_producer,
        )
        self._artifact_registry_event_handler = ArtifactRegistryEventHandler(
            args.artifact_service,
            args.repositories.artifact.repository,
            args.repositories.artifact_registry.repository,
            args.repositories.reservoir_registry.repository,
            args.repositories.object_storage.repository,
            args.repositories.vfs_storage.repository,
            args.storage_manager,
            args.config_provider,
        )
        self._service_catalog_event_handler = ServiceCatalogEventHandler(
            args.db, args.repositories.service_catalog.repository
        )
        self._storage_status_event_handler = StorageStatusEventHandler(
            args.repositories.storage_status.repository
        )
        self.stream_cleanup_handler = StreamCleanupEventHandler(args.scheduler_repository)

    def dispatch(self, event_dispatcher: EventDispatcher) -> None:
        """
        Dispatch events to the appropriate dispatcher.
        """
        self._dispatch_bgtask_events(event_dispatcher)
        self._dispatch_agent_events(event_dispatcher)
        self._dispatch_image_events(event_dispatcher)
        self._dispatch_kernel_events(event_dispatcher)
        self._dispatch_schedule_events(event_dispatcher)
        self._dispatch_session_events(event_dispatcher)
        self._dispatch_vfolder_events(event_dispatcher)
        self._dispatch_idle_check_events(event_dispatcher)
        self._dispatch_notification_events(event_dispatcher)
        self._dispatch_artifact_events(event_dispatcher)
        self._dispatch_artifact_registry_events(event_dispatcher)
        self._dispatch_service_catalog_events(event_dispatcher)
        self._dispatch_storage_status_events(event_dispatcher)
        self._dispatch_session_broadcast_propagation(event_dispatcher)
        self._dispatch_stream_cleanup_events(event_dispatcher)

    def _dispatch_bgtask_events(
        self,
        event_dispatcher: EventDispatcher,
    ) -> None:
        """
        Register event dispatchers for background task events.
        """
        event_dispatcher.subscribe(
            BgtaskUpdatedEvent, None, self._propagator_handler.propagate_event
        )
        event_dispatcher.subscribe(BgtaskDoneEvent, None, self._propagator_handler.propagate_event)
        event_dispatcher.subscribe(
            BgtaskPartialSuccessEvent,
            None,
            self._propagator_handler.propagate_event,
        )
        event_dispatcher.subscribe(
            BgtaskCancelledEvent, None, self._propagator_handler.propagate_event
        )
        event_dispatcher.subscribe(
            BgtaskFailedEvent, None, self._propagator_handler.propagate_event
        )

    def _dispatch_agent_events(
        self,
        event_dispatcher: EventDispatcher,
    ) -> None:
        # action-trigerring events
        event_dispatcher.consume(
            DoAgentResourceCheckEvent, None, self._agent_event_handler.handle_check_agent_resource
        )
        # heartbeat events
        event_dispatcher.consume(
            AgentHeartbeatEvent, None, self._agent_event_handler.handle_agent_heartbeat
        )
        evd = event_dispatcher.with_reporters([EventLogger(self._db)])
        evd.consume(AgentStartedEvent, None, self._agent_event_handler.handle_agent_started)
        evd.consume(AgentTerminatedEvent, None, self._agent_event_handler.handle_agent_terminated)
        evd.consume(
            AgentImagesRemoveEvent, None, self._agent_event_handler.handle_agent_images_remove
        )
        evd.consume(
            AgentInstalledImagesRemoveEvent,
            None,
            self._agent_event_handler.handle_agent_installed_images_remove,
        )
        evd.consume(
            AgentErrorEvent,
            None,
            self._agent_event_handler.handle_agent_error,
            name="agent.error",
        )

    def _dispatch_image_events(self, event_dispatcher: EventDispatcher) -> None:
        evd = event_dispatcher.with_reporters([EventLogger(self._db)])
        evd.consume(
            ImagePullStartedEvent,
            None,
            self._image_event_handler.handle_image_pull_started,
            name="api.session.ipullst",
        )
        evd.consume(
            ImagePullFinishedEvent,
            None,
            self._image_event_handler.handle_image_pull_finished,
            name="api.session.ipullfin",
        )
        evd.consume(
            ImagePullFailedEvent,
            None,
            self._image_event_handler.handle_image_pull_failed,
            name="api.session.ipullfail",
        )

    def _dispatch_kernel_events(self, event_dispatcher: EventDispatcher) -> None:
        # action-trigerring events
        event_dispatcher.consume(
            DoSyncKernelLogsEvent,
            None,
            self._kernel_event_handler.handle_kernel_log,
            name="api.session.syncklog",
        )

        evd = event_dispatcher.with_reporters([EventLogger(self._db)])
        evd.consume(
            KernelPreparingAnycastEvent,
            None,
            self._kernel_event_handler.handle_kernel_preparing,
            name="api.session.kprep",
        )
        evd.consume(
            KernelPullingAnycastEvent,
            None,
            self._kernel_event_handler.handle_kernel_pulling,
            name="api.session.kpull",
        )
        evd.consume(
            KernelCreatingAnycastEvent,
            None,
            self._kernel_event_handler.handle_kernel_creating,
            name="api.session.kcreat",
        )
        evd.consume(
            KernelStartedAnycastEvent,
            None,
            self._kernel_event_handler.handle_kernel_started,
            name="api.session.kstart",
        )
        evd.consume(
            KernelCancelledAnycastEvent,
            None,
            self._kernel_event_handler.handle_kernel_cancelled,
            name="api.session.kstart",
        )
        evd.consume(
            KernelTerminatingAnycastEvent,
            None,
            self._kernel_event_handler.handle_kernel_terminating,
            name="api.session.kterming",
        )
        evd.consume(
            KernelTerminatedAnycastEvent,
            None,
            self._kernel_event_handler.handle_kernel_terminated,
            name="api.session.kterm",
        )

    def _dispatch_schedule_events(self, event_dispatcher: EventDispatcher) -> None:
        coalescing_opts: CoalescingOptions = {
            "max_wait": 0.5,
            "max_batch_size": 32,
        }
        event_dispatcher.consume(
            SessionEnqueuedAnycastEvent,
            None,
            self._schedule_event_handler.handle_session_enqueued,
            coalescing_opts,
            name="dispatcher.schedule/enqueue",
        )
        event_dispatcher.consume(
            SessionTerminatedAnycastEvent,
            None,
            self._schedule_event_handler.handle_session_terminated,
            coalescing_opts,
            name="dispatcher.term",
        )
        event_dispatcher.consume(
            AgentStartedEvent,
            None,
            self._schedule_event_handler.handle_agent_started,
            name="dispatcher.schedule",
        )
        # Sokovan scheduler events
        event_dispatcher.consume(
            DoSokovanProcessIfNeededEvent,
            None,
            self._schedule_event_handler.handle_do_sokovan_process_if_needed,
            name="sokovan.process_if_needed",
        )
        event_dispatcher.consume(
            DoSokovanProcessScheduleEvent,
            None,
            self._schedule_event_handler.handle_do_sokovan_process_schedule,
            name="sokovan.process_schedule",
        )
        # Subscribe to SchedulingBroadcastEvent to propagate individual events
        event_dispatcher.subscribe(
            SchedulingBroadcastEvent,
            None,
            self._schedule_event_handler.handle_scheduling_broadcast,
        )
        event_dispatcher.subscribe(
            ReplicaStatusChangedBroadcastEvent,
            None,
            self._propagator_handler.propagate_event,
        )
        # Deployment lifecycle events
        event_dispatcher.consume(
            DoDeploymentLifecycleIfNeededEvent,
            None,
            self._schedule_event_handler.handle_do_deployment_lifecycle_if_needed,
            name="deployment.lifecycle_if_needed",
        )
        event_dispatcher.consume(
            DoDeploymentLifecycleEvent,
            None,
            self._schedule_event_handler.handle_do_deployment_lifecycle,
            name="deployment.lifecycle",
        )
        # Route lifecycle events
        event_dispatcher.consume(
            DoRouteLifecycleIfNeededEvent,
            None,
            self._schedule_event_handler.handle_do_route_lifecycle_if_needed,
            name="route.lifecycle_if_needed",
        )
        event_dispatcher.consume(
            DoRouteLifecycleEvent,
            None,
            self._schedule_event_handler.handle_do_route_lifecycle,
            name="route.lifecycle",
        )
        # Generic reconcile events (reconcile_type routes to the registered stage)
        event_dispatcher.consume(
            DoReconcileProcessIfNeededEvent,
            None,
            self._schedule_event_handler.handle_do_reconcile_if_needed,
            name="reconcile.process_if_needed",
        )
        event_dispatcher.consume(
            DoReconcileProcessEvent,
            None,
            self._schedule_event_handler.handle_do_reconcile,
            name="reconcile.process",
        )

    def _dispatch_session_events(self, event_dispatcher: EventDispatcher) -> None:
        # action-trigerring events
        event_dispatcher.consume(
            DoTerminateSessionEvent,
            None,
            self._session_event_handler.handle_destroy_session,
            name="api.session.doterm",
        )

        evd = event_dispatcher.with_reporters([EventLogger(self._db)])
        evd.consume(
            SessionStartedAnycastEvent,
            None,
            self._session_event_handler.handle_session_started,
            name="api.session.sstart",
        )
        evd.consume(
            SessionCancelledAnycastEvent,
            None,
            self._session_event_handler.handle_session_cancelled,
            name="api.session.scancel",
        )
        evd.consume(
            SessionTerminatingAnycastEvent,
            None,
            self._session_event_handler.handle_session_terminating,
            name="api.session.sterming",
        )
        evd.consume(
            SessionTerminatedAnycastEvent,
            None,
            self._session_event_handler.handle_session_terminated,
            name="api.session.sterm",
        )
        evd.consume(
            SessionEnqueuedAnycastEvent, None, self._session_event_handler.invoke_session_callback
        )
        evd.consume(
            SessionCheckingPrecondAnycastEvent,
            None,
            self._session_event_handler.invoke_session_callback,
        )
        evd.consume(
            SessionSuccessAnycastEvent, None, self._session_event_handler.handle_batch_result
        )
        evd.consume(
            SessionFailureAnycastEvent, None, self._session_event_handler.handle_batch_result
        )
        evd.consume(
            ExecutionStartedAnycastEvent,
            None,
            self._session_event_handler.handle_execution_started,
            name="session_execution.started",
        )
        evd.consume(
            ExecutionFinishedAnycastEvent,
            None,
            self._session_event_handler.handle_execution_ended,
            name="session_execution.finished",
        )
        evd.consume(
            ExecutionTimeoutAnycastEvent,
            None,
            self._session_event_handler.handle_execution_ended,
            name="session_execution.timeout",
        )
        evd.consume(
            ExecutionCancelledAnycastEvent,
            None,
            self._session_event_handler.handle_execution_ended,
            name="session_execution.cancelled",
        )

    def _dispatch_vfolder_events(self, event_dispatcher: EventDispatcher) -> None:
        evd = event_dispatcher.with_reporters([EventLogger(self._db)])
        evd.consume(
            VFolderDeletionSuccessEvent,
            None,
            self._vfolder_event_handler.handle_vfolder_deletion_success,
        )
        evd.consume(
            VFolderDeletionFailureEvent,
            None,
            self._vfolder_event_handler.handle_vfolder_deletion_failure,
        )
        evd.consume(
            VFolderCloneSuccessEvent,
            None,
            self._vfolder_event_handler.handle_vfolder_clone_success,
        )
        evd.consume(
            VFolderCloneFailureEvent,
            None,
            self._vfolder_event_handler.handle_vfolder_clone_failure,
        )

    def _dispatch_artifact_events(self, event_dispatcher: EventDispatcher) -> None:
        evd = event_dispatcher.with_reporters([EventLogger(self._db)])
        evd.consume(
            ModelMetadataFetchDoneEvent,
            None,
            self._artifact_event_handler.handle_model_metadata_fetch_done,
        )
        evd.consume(
            ModelVerifyingEvent,
            None,
            self._artifact_event_handler.handle_model_verifying,
        )
        evd.consume(
            ModelImportDoneEvent,
            None,
            self._artifact_event_handler.handle_model_import_done,
        )

    def _dispatch_artifact_registry_events(self, event_dispatcher: EventDispatcher) -> None:
        evd = event_dispatcher.with_reporters([EventLogger(self._db)])
        evd.consume(
            DoScanReservoirRegistryEvent,
            None,
            self._artifact_registry_event_handler.handle_artifact_registry_scan,
        )

    def _dispatch_idle_check_events(
        self,
        event_dispatcher: EventDispatcher,
    ) -> None:
        event_dispatcher.consume(
            DoIdleCheckEvent,
            None,
            self._idle_check_event_handler.handle_do_idle_check,
            name="idle_check",
        )

    def _dispatch_notification_events(
        self,
        event_dispatcher: EventDispatcher,
    ) -> None:
        event_dispatcher.consume(
            NotificationTriggeredEvent,
            None,
            self._notification_event_handler.handle_notification_triggered,
            name="notification.triggered",
        )

    def _dispatch_service_catalog_events(
        self,
        event_dispatcher: EventDispatcher,
    ) -> None:
        event_dispatcher.consume(
            ServiceRegisteredEvent,
            None,
            self._service_catalog_event_handler.handle_registered,
            name="service-catalog.registered",
        )
        event_dispatcher.consume(
            ServiceDeregisteredEvent,
            None,
            self._service_catalog_event_handler.handle_deregistered,
            name="service-catalog.deregistered",
        )
        event_dispatcher.consume(
            DoSweepStaleServicesEvent,
            None,
            self._service_catalog_event_handler.handle_sweep_stale_services,
            name="service-catalog.sweep",
        )

    def _dispatch_storage_status_events(
        self,
        event_dispatcher: EventDispatcher,
    ) -> None:
        event_dispatcher.consume(
            StorageStatusReportEvent,
            None,
            self._storage_status_event_handler.handle_reported,
            name="storage-status.reported",
        )

    def _dispatch_session_broadcast_propagation(
        self,
        event_dispatcher: EventDispatcher,
    ) -> None:
        """Subscribe to session/kernel broadcast events and propagate them via EventHub.

        Previously these subscriptions lived in the events API module
        (``events_app_ctx``).  Moving them here keeps ``event_dispatcher``
        usage inside the ``event_dispatcher`` package.
        """
        handler = self._propagator_handler.propagate_event
        event_dispatcher.subscribe(SessionEnqueuedBroadcastEvent, None, handler)
        event_dispatcher.subscribe(KernelPreparingBroadcastEvent, None, handler)
        event_dispatcher.subscribe(KernelPullingBroadcastEvent, None, handler)
        event_dispatcher.subscribe(KernelCreatingBroadcastEvent, None, handler)
        event_dispatcher.subscribe(KernelStartedBroadcastEvent, None, handler)
        event_dispatcher.subscribe(KernelTerminatingBroadcastEvent, None, handler)
        event_dispatcher.subscribe(KernelTerminatedBroadcastEvent, None, handler)
        event_dispatcher.subscribe(KernelCancelledBroadcastEvent, None, handler)
        event_dispatcher.subscribe(SessionTerminatingBroadcastEvent, None, handler)
        event_dispatcher.subscribe(SessionTerminatedBroadcastEvent, None, handler)
        event_dispatcher.subscribe(SessionCancelledBroadcastEvent, None, handler)
        event_dispatcher.subscribe(SessionSuccessBroadcastEvent, None, handler)
        event_dispatcher.subscribe(SessionFailureBroadcastEvent, None, handler)

    def _dispatch_stream_cleanup_events(
        self,
        event_dispatcher: EventDispatcher,
    ) -> None:
        """Subscribe to KernelTerminatingBroadcastEvent for stream cleanup.

        Previously this subscription lived in the stream API module
        (``stream_app_ctx``).  Moving it here keeps ``event_dispatcher``
        usage inside the ``event_dispatcher`` package.
        """
        event_dispatcher.subscribe(
            KernelTerminatingBroadcastEvent,
            None,
            self.stream_cleanup_handler.handle_kernel_terminating_broadcast,
        )
