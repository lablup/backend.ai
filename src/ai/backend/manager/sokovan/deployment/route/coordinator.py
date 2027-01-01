"""Route coordinator for managing route lifecycle."""

from __future__ import annotations

import logging
from collections.abc import Mapping
from contextlib import AsyncExitStack
from dataclasses import dataclass, replace
from datetime import datetime
from uuid import UUID

from ai.backend.common.clients.http_client.client_pool import ClientPool
from ai.backend.common.clients.valkey_client.valkey_schedule import ValkeyScheduleClient
from ai.backend.common.events.dispatcher import EventProducer
from ai.backend.common.events.event_types.schedule.anycast import (
    DoRouteLifecycleEvent,
    DoRouteLifecycleIfNeededEvent,
)
from ai.backend.common.leader.tasks import EventTaskSpec
from ai.backend.common.service_discovery import ServiceDiscovery
from ai.backend.logging.structured import StructuredLogger, with_log_context
from ai.backend.manager.clients.appproxy.client import AppProxyClientPool
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.data.deployment.route_error import ReplicaFailureData, RouteErrorData
from ai.backend.manager.data.deployment.types import (
    RouteHealthStatus,
    RouteStatus,
    RouteSubStatus,
)
from ai.backend.manager.data.session.types import SchedulingResult
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.condition_utils import combine_conditions_and, combine_conditions_or
from ai.backend.manager.models.routing.searchable_fields import ReplicaSearchableFields
from ai.backend.manager.models.routing.searchers import RouteDataSearcher
from ai.backend.manager.models.routing.updaters import ReplicaBatchUpdater
from ai.backend.manager.models.scheduling_history.creators import RouteHistoryCreator
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.deployment.types.endpoint import RouteHistoryToCreate
from ai.backend.manager.sokovan.deployment.route.executor import RouteExecutor
from ai.backend.manager.sokovan.deployment.route.handlers.appproxy_sync import (
    AppProxySyncRouteHandler,
)
from ai.backend.manager.sokovan.deployment.route.handlers.base import RouteHandler
from ai.backend.manager.sokovan.deployment.route.handlers.draining import DrainingRouteHandler
from ai.backend.manager.sokovan.deployment.route.handlers.health_check import (
    HealthCheckRouteHandler,
)
from ai.backend.manager.sokovan.deployment.route.handlers.observer.base import RouteObserver
from ai.backend.manager.sokovan.deployment.route.handlers.observer.health_check import (
    RouteHealthObserver,
)
from ai.backend.manager.sokovan.deployment.route.handlers.probe_target_sync import (
    ReplicaProbeTargetSyncHandler,
)
from ai.backend.manager.sokovan.deployment.route.handlers.provisioning import (
    ProvisioningRouteHandler,
)
from ai.backend.manager.sokovan.deployment.route.handlers.route_eviction import RouteEvictionHandler
from ai.backend.manager.sokovan.deployment.route.handlers.running import RunningRouteHandler
from ai.backend.manager.sokovan.deployment.route.handlers.service_discovery_sync import (
    ServiceDiscoverySyncHandler,
)
from ai.backend.manager.sokovan.deployment.route.handlers.starting import StartingRouteHandler
from ai.backend.manager.sokovan.deployment.route.handlers.terminating import TerminatingRouteHandler
from ai.backend.manager.sokovan.deployment.route.handlers.warming_up import WarmingUpRouteHandler
from ai.backend.manager.sokovan.deployment.route.recorder.context import RouteRecorderContext
from ai.backend.manager.sokovan.deployment.route.types import (
    RouteExecutionError,
    RouteExecutionResult,
    RouteLifecycleType,
)
from ai.backend.manager.sokovan.recorder.types import ExecutionRecord
from ai.backend.manager.sokovan.recorder.utils import extract_sub_steps_for_entity
from ai.backend.manager.sokovan.scheduling_controller.scheduling_controller import (
    SchedulingController,
)
from ai.backend.manager.types import DistributedLockFactory, OptionalState, TriState

log = StructuredLogger(logging.getLogger(__name__))


@dataclass
class RouteTaskSpec:
    """Specification for a route lifecycle periodic task."""

    lifecycle_type: RouteLifecycleType
    short_interval: float | None = None  # None means no short-cycle task
    long_interval: float = 60.0
    initial_delay: float = 30.0

    def create_if_needed_event(self) -> DoRouteLifecycleIfNeededEvent:
        """Create event for checking if processing is needed."""
        return DoRouteLifecycleIfNeededEvent(lifecycle_type=self.lifecycle_type.value)

    def create_process_event(self) -> DoRouteLifecycleEvent:
        """Create event for forced processing."""
        return DoRouteLifecycleEvent(lifecycle_type=self.lifecycle_type.value)

    @property
    def short_task_name(self) -> str:
        """Name for the short-cycle task."""
        return f"route_process_if_needed_{self.lifecycle_type.value}"

    @property
    def long_task_name(self) -> str:
        """Name for the long-cycle task."""
        return f"route_process_{self.lifecycle_type.value}"


class RouteCoordinator:
    """Coordinates route-related operations."""

    _valkey_schedule: ValkeyScheduleClient
    _deployment_repository: DeploymentRepository
    _route_handlers: Mapping[RouteLifecycleType, RouteHandler]
    _lock_factory: DistributedLockFactory
    _config_provider: ManagerConfigProvider
    _event_producer: EventProducer

    def __init__(
        self,
        valkey_schedule: ValkeyScheduleClient,
        deployment_repository: DeploymentRepository,
        event_producer: EventProducer,
        lock_factory: DistributedLockFactory,
        config_provider: ManagerConfigProvider,
        scheduling_controller: SchedulingController,
        client_pool: ClientPool,
        service_discovery: ServiceDiscovery,
        appproxy_client_pool: AppProxyClientPool,
    ) -> None:
        """Initialize the route coordinator."""
        self._valkey_schedule = valkey_schedule
        self._deployment_repository = deployment_repository
        self._event_producer = event_producer
        self._lock_factory = lock_factory
        self._config_provider = config_provider

        # Create route executor
        executor = RouteExecutor(
            deployment_repo=self._deployment_repository,
            scheduling_controller=scheduling_controller,
            config_provider=self._config_provider,
            client_pool=client_pool,
            valkey_schedule=self._valkey_schedule,
            service_discovery=service_discovery,
            event_producer=self._event_producer,
            appproxy_client_pool=appproxy_client_pool,
        )
        self._route_handlers = self._init_handlers(executor)
        self._route_observers = self._init_observers()

    def _init_observers(self) -> Mapping[RouteLifecycleType, RouteObserver]:
        """Initialize route observers (no state transitions)."""
        return {
            RouteLifecycleType.OBSERVE_HEALTH: RouteHealthObserver(
                deployment_repository=self._deployment_repository,
                valkey_schedule=self._valkey_schedule,
            ),
        }

    def _init_handlers(self, executor: RouteExecutor) -> Mapping[RouteLifecycleType, RouteHandler]:
        """Initialize and return the mapping of route lifecycle types to their handlers."""
        return {
            RouteLifecycleType.PROVISIONING: ProvisioningRouteHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.CHECK_STARTING: StartingRouteHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.CHECK_WARMING_UP: WarmingUpRouteHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.RUNNING: RunningRouteHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.HEALTH_CHECK: HealthCheckRouteHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.ROUTE_EVICTION: RouteEvictionHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.DRAINING: DrainingRouteHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.TERMINATING: TerminatingRouteHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.SERVICE_DISCOVERY_SYNC: ServiceDiscoverySyncHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.APPPROXY_SYNC: AppProxySyncRouteHandler(
                route_executor=executor,
                event_producer=self._event_producer,
            ),
            RouteLifecycleType.PROBE_TARGET_SYNC: ReplicaProbeTargetSyncHandler(
                route_executor=executor,
            ),
        }

    async def process_route_lifecycle(
        self,
        lifecycle_type: RouteLifecycleType,
    ) -> None:
        """Process route lifecycle operation.

        Args:
            lifecycle_type: Type of route lifecycle operation to process
        """
        # Check for observer first (no state transitions)
        observer = self._route_observers.get(lifecycle_type)
        if observer:
            with with_log_context(lifecycle_type=lifecycle_type, handler_name=observer.name()):
                await self._process_observer(observer)
            return

        handler = self._route_handlers.get(lifecycle_type)
        if not handler:
            log.warning("no handler for route lifecycle", lifecycle_type=lifecycle_type)
            return

        with with_log_context(lifecycle_type=lifecycle_type, handler_name=handler.name()):
            await self._run_handler(lifecycle_type, handler)

    async def _run_handler(self, lifecycle_type: RouteLifecycleType, handler: RouteHandler) -> None:
        async with AsyncExitStack() as stack:
            if handler.lock_id is not None:
                lock_lifetime = self._config_provider.config.manager.session_schedule_lock_lifetime
                await stack.enter_async_context(self._lock_factory(handler.lock_id, lock_lifetime))

            # Build filter conditions from handler target statuses
            target = handler.target_statuses()
            fields = ReplicaSearchableFields.own
            conditions: list[QueryCondition] = []
            if target.lifecycle is not None:
                conditions.append(fields.status.filter.in_(target.lifecycle))
            if target.health is not None:
                conditions.append(fields.health_status.filter.in_(target.health))
            if target.traffic is not None:
                conditions.append(fields.traffic_status.filter.in_(target.traffic))
            if target.sub_status is not None:
                conditions.append(fields.sub_status.filter.in_(target.sub_status))
            routes = await self._deployment_repository.search_route_datas_with_last_history(
                searcher=RouteDataSearcher(pagination=NoPagination(), conditions=conditions),
                category=handler.category(),
            )
            if not routes:
                log.trace("no routes to process")
                return

            log.debug("route handler processing", route_count=len(routes))

            # Execute handler with recorder context
            route_ids = [r.route_id for r in routes]
            with RouteRecorderContext.scope(lifecycle_type.value, entity_ids=route_ids) as pool:
                result = await handler.execute(routes)
                all_records = pool.build_all_records()

                # Handle status transitions with history recording
                await self._handle_status_transitions(handler, result, all_records)

            try:
                await handler.post_process(result)
            except Exception:
                log.exception("route handler post-processing failed")

    async def _process_observer(self, observer: RouteObserver) -> None:
        """Process a route observer (no state transitions).

        Observers collect data (e.g., health check results) without
        changing route status in DB.

        Observed scope:
        - RUNNING routes (any health status) — ongoing health monitoring.
        - PROVISIONING + WARMING_UP routes — initial health probe so the
          warming-up handler has data to transition into RUNNING.
          Without this, warming-up routes have no one writing to Valkey
          and time out after `initial_delay`.
        """
        replica_fields = ReplicaSearchableFields.own
        try:
            routes = await self._deployment_repository.search_route_datas(
                searcher=RouteDataSearcher(
                    pagination=NoPagination(),
                    conditions=[
                        combine_conditions_or([
                            combine_conditions_and([
                                replica_fields.status.filter.in_([RouteStatus.RUNNING]),
                                replica_fields.health_status.filter.in_(list(RouteHealthStatus)),
                            ]),
                            combine_conditions_and([
                                replica_fields.status.filter.in_([RouteStatus.PROVISIONING]),
                                replica_fields.sub_status.filter.in_([RouteSubStatus.WARMING_UP]),
                            ]),
                        ]),
                    ],
                ),
            )
            if not routes:
                return

            result = await observer.observe(routes)
            log.debug("route observer completed", observed_count=result.observed_count)
        except Exception:
            log.exception("route observer failed")

    async def _handle_status_transitions(
        self,
        handler: RouteHandler,
        result: RouteExecutionResult,
        records: Mapping[UUID, ExecutionRecord],
    ) -> None:
        """Handle status transitions with history recording.

        All transitions (success, failure, and stale) are processed in a single
        transaction to ensure atomicity.

        Args:
            handler: The route handler that was executed
            result: The result of the handler execution
            records: Execution records from the recorder context
        """
        handler_name = handler.name()
        handler_category = handler.category()
        transitions = handler.status_transitions()
        target = handler.target_statuses()
        from_status = target.lifecycle[0] if target.lifecycle else None

        # Collect all batch updaters and history specs
        batch_updaters: list[ReplicaBatchUpdater] = []
        all_history_specs: list[RouteHistoryToCreate] = []

        # Handle success transitions
        if transitions.success is not None and result.successes:
            route_ids = [r.route_id for r in result.successes]
            to_status = transitions.success.status or from_status
            success_history_specs = [
                RouteHistoryToCreate(
                    deployment_id=r.deployment_id,
                    creator=RouteHistoryCreator(
                        route_id=r.route_id,
                        category=handler_category,
                        phase=handler_name,
                        result=SchedulingResult.SUCCESS,
                        message=f"{handler_name} completed successfully",
                        from_status=from_status,
                        to_status=to_status,
                        from_sub_status=r.sub_status,
                        to_sub_status=transitions.success.sub_status,
                        sub_steps=extract_sub_steps_for_entity(r.route_id, records),
                    ),
                )
                for r in result.successes
            ]
            batch_updaters.append(
                ReplicaBatchUpdater(
                    replica_ids=route_ids,
                    status=OptionalState.from_nullable(transitions.success.status),
                    health_status=OptionalState.from_nullable(transitions.success.health_status),
                    sub_status=TriState.from_nullable(transitions.success.sub_status),
                    traffic_status=OptionalState.from_nullable(transitions.success.traffic_status),
                )
            )
            all_history_specs.extend(success_history_specs)

        # Handle failure transitions
        if transitions.failure is not None and result.errors:
            route_ids = [e.route_info.route_id for e in result.errors]
            to_status = transitions.failure.status or from_status
            failure_history_specs = [
                RouteHistoryToCreate(
                    deployment_id=e.route_info.deployment_id,
                    creator=RouteHistoryCreator(
                        route_id=e.route_info.route_id,
                        category=handler_category,
                        phase=handler_name,
                        result=SchedulingResult.FAILURE,
                        message=e.reason,
                        from_status=from_status,
                        to_status=to_status,
                        from_sub_status=e.route_info.sub_status,
                        to_sub_status=transitions.failure.sub_status,
                        error_code=e.error_code,
                        sub_steps=extract_sub_steps_for_entity(e.route_info.route_id, records),
                    ),
                )
                for e in result.errors
            ]
            failure_updater = ReplicaBatchUpdater(
                replica_ids=route_ids,
                status=OptionalState.from_nullable(transitions.failure.status),
                health_status=OptionalState.from_nullable(transitions.failure.health_status),
                sub_status=TriState.from_nullable(transitions.failure.sub_status),
                traffic_status=OptionalState.from_nullable(transitions.failure.traffic_status),
            )
            if transitions.failure.status is not None and transitions.failure.status.is_inactive():
                # The replica stops: record why, one row per route.
                occurred_at = await self._deployment_repository.get_db_now()
                batch_updaters.extend(
                    replace(
                        failure_updater,
                        replica_ids=[e.route_info.route_id],
                        error_data=OptionalState.update(
                            RouteErrorData(failure=_to_failure_data(e, handler_name, occurred_at))
                        ),
                    )
                    for e in result.errors
                )
            else:
                batch_updaters.append(failure_updater)
            all_history_specs.extend(failure_history_specs)

        # Handle stale transitions
        if transitions.stale is not None and result.stale:
            route_ids = [r.route_id for r in result.stale]
            to_status = transitions.stale.status or from_status
            stale_history_specs = [
                RouteHistoryToCreate(
                    deployment_id=r.deployment_id,
                    creator=RouteHistoryCreator(
                        route_id=r.route_id,
                        category=handler_category,
                        phase=handler_name,
                        result=SchedulingResult.SUCCESS,
                        message=f"{handler_name} marked route as stale",
                        from_status=from_status,
                        to_status=to_status,
                        from_sub_status=r.sub_status,
                        to_sub_status=transitions.stale.sub_status,
                        sub_steps=extract_sub_steps_for_entity(r.route_id, records),
                    ),
                )
                for r in result.stale
            ]
            batch_updaters.append(
                ReplicaBatchUpdater(
                    replica_ids=route_ids,
                    status=OptionalState.from_nullable(transitions.stale.status),
                    health_status=OptionalState.from_nullable(transitions.stale.health_status),
                    sub_status=TriState.from_nullable(transitions.stale.sub_status),
                    traffic_status=OptionalState.from_nullable(transitions.stale.traffic_status),
                )
            )
            all_history_specs.extend(stale_history_specs)

        # Execute all updates in a single transaction
        if batch_updaters:
            await self._deployment_repository.update_route_status_bulk_with_history(
                batch_updaters, all_history_specs
            )

    async def process_if_needed(self, lifecycle_type: RouteLifecycleType) -> None:
        """
        Process route lifecycle operation if needed (based on internal state).

        Args:
            lifecycle_type: Type of route lifecycle operation

        Returns:
            True if operation was performed, False otherwise
        """
        # Check internal state (uses Redis marks)
        if not await self._valkey_schedule.load_and_delete_route_mark(lifecycle_type.value):
            return
        await self.process_route_lifecycle(lifecycle_type)

    @staticmethod
    def _create_task_specs() -> list[RouteTaskSpec]:
        """Create task specifications for all route lifecycle types."""
        return [
            # Provision routes frequently with both short and long cycles
            RouteTaskSpec(
                RouteLifecycleType.PROVISIONING,
                short_interval=5.0,
                long_interval=60.0,
                initial_delay=10.0,
            ),
            # Check STARTING routes: wait for replica host/port
            RouteTaskSpec(
                RouteLifecycleType.CHECK_STARTING,
                short_interval=5.0,
                long_interval=60.0,
                initial_delay=10.0,
            ),
            # Check WARMING_UP routes: initial health probe
            RouteTaskSpec(
                RouteLifecycleType.CHECK_WARMING_UP,
                short_interval=5.0,
                long_interval=60.0,
                initial_delay=15.0,
            ),
            # Check RUNNING routes session liveness
            RouteTaskSpec(
                RouteLifecycleType.RUNNING,
                short_interval=10.0,
                long_interval=60.0,
                initial_delay=10.0,
            ),
            # Health check routes - frequent checking
            RouteTaskSpec(
                RouteLifecycleType.HEALTH_CHECK,
                short_interval=5.0,
                long_interval=60.0,
                initial_delay=20.0,
            ),
            # Evict unhealthy routes based on scaling group config - moderate frequency
            RouteTaskSpec(
                RouteLifecycleType.ROUTE_EVICTION,
                short_interval=None,  # No short-cycle for eviction
                long_interval=60.0,  # Every 1 minute
                initial_delay=30.0,
            ),
            # Drain traffic for routes entering termination - hint-driven short
            # cycle so AppProxy unregister follows the TERMINATING mark quickly;
            # long cycle is the safety net.
            RouteTaskSpec(
                RouteLifecycleType.DRAINING,
                short_interval=5.0,
                long_interval=30.0,
                initial_delay=15.0,
            ),
            # Terminate routes (after grace period) - only long cycle
            RouteTaskSpec(
                RouteLifecycleType.TERMINATING,
                short_interval=None,  # No short-cycle for cleanup
                long_interval=30.0,
                initial_delay=15.0,
            ),
            # Service discovery sync - only long cycle
            RouteTaskSpec(
                RouteLifecycleType.SERVICE_DISCOVERY_SYNC,
                short_interval=None,  # No short-cycle for sync
                long_interval=60.0,
                initial_delay=30.0,
            ),
            # AppProxy sync - hint-driven push of HEALTHY routes to AppProxy.
            # Short cycle drains the lifecycle mark set by API/hooks; long
            # cycle is a safety net so the AppProxy state eventually
            # converges with the manager's DB even if marks are missed.
            RouteTaskSpec(
                RouteLifecycleType.APPPROXY_SYNC,
                short_interval=5.0,
                long_interval=30.0,
                initial_delay=15.0,
            ),
            # Health observer - drives per-route HTTP probes. Ticks frequently so the
            # observer can honor each route's configured ``interval`` (it throttles
            # per route by last_check); intervals shorter than this tick are clamped.
            RouteTaskSpec(
                RouteLifecycleType.OBSERVE_HEALTH,
                short_interval=None,
                long_interval=10.0,
                initial_delay=15.0,
            ),
            # Probe target sync - refresh ReplicaProbeTarget TTL and recover lost Valkey entries
            RouteTaskSpec(
                RouteLifecycleType.PROBE_TARGET_SYNC,
                short_interval=None,
                long_interval=60.0,
                initial_delay=30.0,
            ),
        ]

    def create_task_specs(self) -> list[EventTaskSpec]:
        """Create task specifications for route lifecycle events."""
        task_specs = self._create_task_specs()
        specs: list[EventTaskSpec] = []

        for spec in task_specs:
            # Create short-cycle task spec if specified
            if spec.short_interval is not None:
                short_spec = EventTaskSpec(
                    name=spec.short_task_name,
                    event_factory=spec.create_if_needed_event,
                    interval=spec.short_interval,
                    initial_delay=0.0,  # Start immediately for short tasks
                )
                specs.append(short_spec)

            # Create long-cycle task spec (always present)
            long_spec = EventTaskSpec(
                name=spec.long_task_name,
                event_factory=spec.create_process_event,
                interval=spec.long_interval,
                initial_delay=spec.initial_delay,
            )
            specs.append(long_spec)

        return specs


def _to_failure_data(
    error: RouteExecutionError, phase: str, occurred_at: datetime
) -> ReplicaFailureData:
    """The failure a route records. Without hints, the error detail is the one hint."""
    hints = error.hints
    if hints is None and error.error_detail:
        hints = {"detail": error.error_detail}
    return ReplicaFailureData(
        phase=phase,
        message=error.reason,
        occurred_at=occurred_at,
        code=error.error_code,
        fixable_by=error.fixable_by,
        hints=hints,
        log_tail=error.log_tail,
    )
