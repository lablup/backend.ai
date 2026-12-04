from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from dataclasses import dataclass
from typing import override

from ai.backend.common.clients.valkey_client.sentinel_monitor.monitor_set import SentinelMonitorSet
from ai.backend.common.clients.valkey_client.valkey_live.client import ValkeyLiveClient
from ai.backend.common.clients.valkey_client.valkey_schedule import ValkeyScheduleClient
from ai.backend.common.clients.valkey_client.valkey_stat.client import ValkeyStatClient
from ai.backend.common.dependencies import DependencyComposer, DependencyStack
from ai.backend.common.events.dispatcher import EventProducer
from ai.backend.common.leader import ValkeyLeaderElection
from ai.backend.common.service_discovery.service_discovery import ServiceDiscovery
from ai.backend.common.types import ValkeyProfileTarget
from ai.backend.manager.clients.agent.pool import AgentClientPool
from ai.backend.manager.clients.appproxy.client import AppProxyClientPool
from ai.backend.manager.clients.prometheus.client import PrometheusClient
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.idle import IdleCheckerHost
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.plugin.network import NetworkPluginContext
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.fair_share.repository import FairShareRepository
from ai.backend.manager.repositories.idle_checker.repository import IdleCheckerRepository
from ai.backend.manager.repositories.metric.repository import MetricRepository
from ai.backend.manager.repositories.project.repository import ProjectRepository
from ai.backend.manager.repositories.prometheus_query_preset.repository import (
    PrometheusQueryPresetRepository,
)
from ai.backend.manager.repositories.replica_group.repository import ReplicaGroupRepository
from ai.backend.manager.repositories.resource_usage_history.repository import (
    ResourceUsageHistoryRepository,
)
from ai.backend.manager.repositories.retention.repository import RetentionRepository
from ai.backend.manager.repositories.runtime_variant.repository import RuntimeVariantRepository
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.repositories.system_session_environ.repository import (
    SystemSessionEnvironRepository,
)
from ai.backend.manager.sokovan.deployment.deployment_controller import DeploymentController
from ai.backend.manager.sokovan.deployment.route.route_controller import RouteController
from ai.backend.manager.sokovan.scheduler.hooks.post_transition import (
    PostTransitionHookRegistry,
)
from ai.backend.manager.sokovan.scheduler.provisioner.selectors.selector import AgentSelector
from ai.backend.manager.sokovan.scheduling_controller.scheduling_controller import (
    SchedulingController,
)
from ai.backend.manager.sokovan.sokovan import SokovanOrchestrator
from ai.backend.manager.types import DistributedLockFactory

from .idle_checker import IdleCheckerHostDependency, IdleCheckerInput
from .leader_election import LeaderElectionDependency, LeaderElectionInput
from .sokovan import SokovanOrchestratorDependency, SokovanOrchestratorInput


@dataclass
class OrchestrationInput:
    """Input required for orchestration layer setup.

    Aggregates all dependencies needed by the orchestration providers
    from lower layers (infrastructure, components, etc.).
    """

    # Common
    db: ExtendedAsyncSAEngine
    config_provider: ManagerConfigProvider
    event_producer: EventProducer
    distributed_lock_factory: DistributedLockFactory
    valkey_profile_target: ValkeyProfileTarget
    sentinel_monitors: SentinelMonitorSet
    valkey_schedule: ValkeyScheduleClient
    valkey_live: ValkeyLiveClient
    valkey_stat: ValkeyStatClient
    pidx: int
    # Sokovan-specific
    scheduler_repository: SchedulerRepository
    deployment_repository: DeploymentRepository
    replica_group_repository: ReplicaGroupRepository
    idle_checker_repository: IdleCheckerRepository
    metric_repository: MetricRepository
    fair_share_repository: FairShareRepository
    resource_usage_repository: ResourceUsageHistoryRepository
    retention_repository: RetentionRepository
    project_repository: ProjectRepository
    system_session_environ_repository: SystemSessionEnvironRepository
    agent_client_pool: AgentClientPool
    appproxy_client_pool: AppProxyClientPool
    network_plugin_ctx: NetworkPluginContext
    agent_selector: AgentSelector
    post_transition_hooks: PostTransitionHookRegistry
    scheduling_controller: SchedulingController
    deployment_controller: DeploymentController
    route_controller: RouteController
    service_discovery: ServiceDiscovery
    # Prometheus
    prometheus_client: PrometheusClient
    prometheus_query_preset_repository: PrometheusQueryPresetRepository
    # Runtime variant lookup (used by deployment executor for id→name
    # resolution at the AppProxy wire boundary)
    runtime_variant_repository: RuntimeVariantRepository


@dataclass
class OrchestrationResources:
    """Container for all orchestration resources.

    Holds idle checker host, sokovan orchestrator, and leader election.
    """

    idle_checker_host: IdleCheckerHost
    sokovan_orchestrator: SokovanOrchestrator
    leader_election: ValkeyLeaderElection


class OrchestrationComposer(DependencyComposer[OrchestrationInput, OrchestrationResources]):
    """Composes orchestration dependencies at Layer 5.

    Initializes three providers in order:
    1. IdleCheckerHost (independent)
    2. SokovanOrchestrator (independent)
    3. LeaderElection (depends on SokovanOrchestrator for task specs)
    """

    @property
    @override
    def stage_name(self) -> str:
        return "orchestration"

    @asynccontextmanager
    @override
    async def compose(
        self,
        stack: DependencyStack,
        setup_input: OrchestrationInput,
    ) -> AsyncGenerator[OrchestrationResources]:
        """Compose orchestration dependencies in order.

        Args:
            stack: The dependency stack to use for composition
            setup_input: Orchestration input containing all required dependencies

        Yields:
            OrchestrationResources containing idle checker, orchestrator, and election
        """
        # 1. Initialize idle checker host (independent)
        idle_checker_dep = IdleCheckerHostDependency()
        idle_checker_input = IdleCheckerInput(
            db=setup_input.db,
            config_provider=setup_input.config_provider,
            event_producer=setup_input.event_producer,
            lock_factory=setup_input.distributed_lock_factory,
            sentinel_monitors=setup_input.sentinel_monitors,
        )
        idle_checker_host = await stack.enter_dependency(
            idle_checker_dep,
            idle_checker_input,
        )

        # 2. Initialize sokovan orchestrator (independent)
        sokovan_dep = SokovanOrchestratorDependency()
        sokovan_input = SokovanOrchestratorInput(
            scheduler_repository=setup_input.scheduler_repository,
            deployment_repository=setup_input.deployment_repository,
            replica_group_repository=setup_input.replica_group_repository,
            idle_checker_repository=setup_input.idle_checker_repository,
            metric_repository=setup_input.metric_repository,
            fair_share_repository=setup_input.fair_share_repository,
            resource_usage_repository=setup_input.resource_usage_repository,
            system_session_environ_repository=setup_input.system_session_environ_repository,
            config_provider=setup_input.config_provider,
            agent_client_pool=setup_input.agent_client_pool,
            appproxy_client_pool=setup_input.appproxy_client_pool,
            network_plugin_ctx=setup_input.network_plugin_ctx,
            event_producer=setup_input.event_producer,
            valkey_schedule=setup_input.valkey_schedule,
            valkey_live=setup_input.valkey_live,
            valkey_stat=setup_input.valkey_stat,
            agent_selector=setup_input.agent_selector,
            post_transition_hooks=setup_input.post_transition_hooks,
            scheduling_controller=setup_input.scheduling_controller,
            deployment_controller=setup_input.deployment_controller,
            route_controller=setup_input.route_controller,
            distributed_lock_factory=setup_input.distributed_lock_factory,
            service_discovery=setup_input.service_discovery,
            prometheus_client=setup_input.prometheus_client,
            prometheus_query_preset_repository=setup_input.prometheus_query_preset_repository,
            runtime_variant_repository=setup_input.runtime_variant_repository,
        )
        sokovan_orchestrator = await stack.enter_dependency(
            sokovan_dep,
            sokovan_input,
        )

        # 3. Initialize leader election (depends on sokovan orchestrator)
        leader_dep = LeaderElectionDependency()
        leader_input = LeaderElectionInput(
            valkey_profile_target=setup_input.valkey_profile_target,
            sentinel_monitors=setup_input.sentinel_monitors,
            pidx=setup_input.pidx,
            config_provider=setup_input.config_provider,
            event_producer=setup_input.event_producer,
            sokovan_orchestrator=sokovan_orchestrator,
            retention_repository=setup_input.retention_repository,
            project_repository=setup_input.project_repository,
            valkey_live=setup_input.valkey_live,
        )
        leader_election = await stack.enter_dependency(
            leader_dep,
            leader_input,
        )

        yield OrchestrationResources(
            idle_checker_host=idle_checker_host,
            sokovan_orchestrator=sokovan_orchestrator,
            leader_election=leader_election,
        )
