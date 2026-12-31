from __future__ import annotations

import asyncio
import logging
from collections import defaultdict
from collections.abc import Awaitable, Mapping
from dataclasses import dataclass
from itertools import groupby
from typing import Any
from uuid import UUID

import async_timeout
from callosum.rpc import RPCUserError
from cryptography.hazmat.backends import default_backend
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import rsa

from ai.backend.common.clients.valkey_client.valkey_schedule.client import ValkeyScheduleClient
from ai.backend.common.data.entity.network import NetworkID
from ai.backend.common.docker import ImageRef
from ai.backend.common.kernel_creation_config import KernelCreationConfig
from ai.backend.common.types import (
    AgentId,
    AutoPullBehavior,
    ClusterInfo,
    ClusterMode,
    ClusterSSHKeyPair,
    ClusterSSHPortMapping,
    ImageConfig,
    KernelCreationState,
    KernelId,
    SessionId,
)
from ai.backend.logging.structured import StructuredLogger, with_log_context
from ai.backend.manager.clients.agent.pool import AgentClientPool
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.data.dotfile.types import normalize_newlines
from ai.backend.manager.data.session.options import SessionClusterSSH
from ai.backend.manager.defs import START_SESSION_TIMEOUT_SEC
from ai.backend.manager.errors.kernel import KernelCreationFailedOnAgents, SessionStartTimeout
from ai.backend.manager.exceptions import convert_to_status_data
from ai.backend.manager.metrics.scheduler import (
    SchedulerPhaseMetricObserver,
)
from ai.backend.manager.models.network.row import NetworkType
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.models.system_session_environ.searchable_fields import (
    SystemSessionEnvironSearchableFields,
)
from ai.backend.manager.models.system_session_environ.searchers import (
    SystemSessionEnvironSearcher,
)
from ai.backend.manager.plugin.network import NetworkPluginContext
from ai.backend.manager.repositories.scheduler.repository import (
    SchedulerRepository,
)
from ai.backend.manager.repositories.system_session_environ.repository import (
    SystemSessionEnvironRepository,
)
from ai.backend.manager.sokovan.recorder.context import RecorderContext
from ai.backend.manager.sokovan.scheduler.results import (
    SessionStartFailure,
    SessionStartInProgress,
    SessionStartResult,
)
from ai.backend.manager.views.sokovan.config import NetworkSetup
from ai.backend.manager.views.sokovan.image import ImageConfigData
from ai.backend.manager.views.sokovan.lifecycle import (
    KernelBindingData,
    SessionDataForPull,
    SessionDataForStart,
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

# The agent rejects a kernel it is already creating with this error; the agent is not at fault.
_KERNEL_CREATION_IN_PROGRESS_ERROR = "KernelCreationInProgress"


@dataclass
class SessionLauncherArgs:
    scheduler_repository: SchedulerRepository
    system_session_environ_repository: SystemSessionEnvironRepository
    agent_client_pool: AgentClientPool
    network_plugin_ctx: NetworkPluginContext
    config_provider: ManagerConfigProvider
    valkey_schedule: ValkeyScheduleClient


class SessionLauncher:
    """
    Handles the execution of prepare and start operations for sessions.

    Orchestrates:
    1. Prepare: SCHEDULED -> PREPARING (image pulling)
    2. Start: PREPARED -> CREATING (kernel creation)
    3. Retry operations for stuck sessions
    """

    _scheduler_repository: SchedulerRepository
    _system_session_environ_repository: SystemSessionEnvironRepository
    _agent_client_pool: AgentClientPool
    _network_plugin_ctx: NetworkPluginContext
    _config_provider: ManagerConfigProvider
    _valkey_schedule: ValkeyScheduleClient
    _phase_metrics: SchedulerPhaseMetricObserver

    def __init__(self, args: SessionLauncherArgs) -> None:
        self._scheduler_repository = args.scheduler_repository
        self._system_session_environ_repository = args.system_session_environ_repository
        self._agent_client_pool = args.agent_client_pool
        self._network_plugin_ctx = args.network_plugin_ctx
        self._config_provider = args.config_provider
        self._valkey_schedule = args.valkey_schedule
        self._phase_metrics = SchedulerPhaseMetricObserver.instance()

    async def trigger_image_pulling(
        self,
        sessions: list[SessionDataForPull],
        image_configs: dict[UUID, ImageConfigData],
    ) -> None:
        """
        Trigger image checking and pulling on agents for the given sessions.

        Public method for SessionLifecycleHandler pattern.
        Used by CheckPreconditionLifecycleHandler to trigger image pulling
        after coordinator queries sessions.

        :param sessions: List of sessions with kernels
        :param image_configs: Image configurations indexed by image ID
        """
        await self._trigger_image_pulling_for_sessions(sessions, image_configs)

    async def _trigger_image_pulling_for_sessions(
        self,
        sessions: list[SessionDataForPull],
        image_configs: dict[UUID, ImageConfigData],
    ) -> None:
        """
        Trigger image checking and pulling on agents for the given sessions.

        Internal implementation method.

        :param sessions: List of sessions with kernels
        :param image_configs: Image configurations indexed by image ID
        """
        auto_pull = self._config_provider.config.docker.image.auto_pull.value

        # Group kernels by agent for image pulling
        agent_image_configs: defaultdict[AgentId, dict[str, ImageConfig]] = defaultdict(dict)

        # Build agent_image_configs by directly looking up configs
        for session in sessions:
            for kernel in session.kernels:
                agent_id = kernel.agent_id
                if agent_id and kernel.image_id is not None:
                    # Image config must exist since we queried based on kernels
                    img_cfg = image_configs[kernel.image_id]

                    # Convert ImageConfigData to ImageConfig format
                    # Use canonical as key for agent_image_configs to avoid duplicates
                    canonical = img_cfg.canonical
                    if canonical not in agent_image_configs[agent_id]:
                        image_config = img_cfg.to_image_config(AutoPullBehavior(auto_pull))
                        agent_image_configs[agent_id][canonical] = image_config

        # Trigger image checking and pulling on each agent
        async def pull_for_agent(
            agent_id: AgentId, images: dict[str, ImageConfig]
        ) -> Mapping[str, str]:
            with with_log_context(agent_id=agent_id):
                async with self._agent_client_pool.acquire(agent_id) as client:
                    return await client.check_and_pull(images)

        pull_agent_ids: list[AgentId] = []
        pull_tasks: list[Awaitable[Mapping[str, str]]] = []
        for agent_id, agent_images in agent_image_configs.items():
            pull_agent_ids.append(agent_id)
            pull_tasks.append(pull_for_agent(agent_id, agent_images))

        if pull_tasks:
            with RecorderContext[SessionId].shared_phase(
                "prepare_images",
                success_detail="Image pull requested",
            ):
                with RecorderContext[SessionId].shared_step(
                    "check_and_pull_images",
                    success_detail="Image pull triggered",
                ):
                    results = await asyncio.gather(*pull_tasks, return_exceptions=True)
            for agent_id, result in zip(pull_agent_ids, results, strict=True):
                if isinstance(result, Exception):
                    log.warning("image pull request failed", exc_info=result, agent_id=agent_id)

    async def start_sessions_for_handler(
        self,
        sessions: list[SessionDataForStart],
        image_configs: dict[UUID, ImageConfigData],
    ) -> SessionStartResult:
        """
        Start sessions on agents for the given sessions.

        Public method for SessionLifecycleHandler pattern.
        Used by StartSessionsLifecycleHandler to start sessions
        after coordinator queries sessions with user data.

        Note: Status transition is handled by the Coordinator, not here.

        :param sessions: List of sessions with full data for starting
        :param image_configs: Image configurations indexed by image ID
        :return: The sessions that started, are still being created, or failed with their errors
        """
        with RecorderContext[SessionId].shared_phase(
            "trigger_kernel_creation",
            success_detail="Kernel creation triggered",
        ):
            with RecorderContext[SessionId].shared_step(
                "create_kernels",
                success_detail="Kernel creation requested",
            ):
                return await self._start_sessions_concurrently(sessions, image_configs)

    async def _start_sessions_concurrently(
        self,
        sessions: list[SessionDataForStart],
        image_configs: dict[UUID, ImageConfigData],
    ) -> SessionStartResult:
        """
        Start multiple sessions concurrently with individual timeouts.

        :param sessions: List of sessions to start
        :param image_configs: Image configurations indexed by image ID
        :return: The sessions that started, are still being created, or failed with their errors
        """
        if not sessions:
            return SessionStartResult(started_session_ids=[], failures=[])
        system_session_environ_by_session = await self._system_session_environ_repository.resolve(
            sessions,
            SystemSessionEnvironSearcher(
                pagination=NoPagination(),
                conditions=[SystemSessionEnvironSearchableFields.own.deleted_at.filter.is_null()],
            ),
        )

        async def start_with_timeout(
            session: SessionDataForStart,
        ) -> SessionStartFailure | SessionStartInProgress | None:
            with with_log_context(session_id=session.session_id):
                try:
                    async with async_timeout.timeout(delay=START_SESSION_TIMEOUT_SEC):
                        return await self._start_single_session(
                            session,
                            image_configs,
                            system_session_environ_by_session[session.session_id],
                        )
                except TimeoutError as e:
                    raise SessionStartTimeout(
                        f"did not finish in {START_SESSION_TIMEOUT_SEC:g} seconds"
                    ) from e

        results = await asyncio.gather(
            *[start_with_timeout(session) for session in sessions],
            return_exceptions=True,
        )
        started_session_ids: list[SessionId] = []
        failures: list[SessionStartFailure] = []
        in_progress_session_ids: list[SessionId] = []
        for session, result in zip(sessions, results, strict=True):
            if isinstance(result, BaseException):
                log.warning(
                    "session start failed with unhandled exception",
                    session_id=session.session_id,
                    exc_info=result,
                )
                failures.append(SessionStartFailure(session_id=session.session_id, error=result))
            elif result is None:
                started_session_ids.append(session.session_id)
            elif isinstance(result, SessionStartInProgress):
                in_progress_session_ids.append(result.session_id)
            else:
                failures.append(result)
        return SessionStartResult(
            started_session_ids=started_session_ids,
            failures=failures,
            in_progress_session_ids=in_progress_session_ids,
        )

    async def _start_single_session(
        self,
        session: SessionDataForStart,
        image_configs: dict[UUID, ImageConfigData],
        system_session_environ: Mapping[str, str],
    ) -> SessionStartFailure | SessionStartInProgress | None:
        """
        Start a single session by creating kernels on agents.

        :param session: Session data to start
        :param image_configs: Image configurations indexed by image ID
        :param system_session_environ: The system session environ the session receives
        :return: The error the session failed to start with, the creation still in progress,
            or ``None`` when it started
        """
        log.debug(
            "session start attempted",
            session_type=session.session_type,
            session_name=session.name,
            access_key=session.access_key,
            cluster_mode=session.cluster_mode,
        )

        try:
            # Ensure we have kernels to start
            if len(session.kernels) == 0:
                raise ValueError(f"Session {session.session_id} has no kernels")

            # Get resource policy and idle timeout
            # In production, this would come from database lookups
            idle_timeout = 600  # Default timeout in seconds

            # Setup network configuration
            # Retries and overlapping attempts reuse the cluster SSH setup stored first.
            cluster_ssh = await self._scheduler_repository.get_session_cluster_ssh(
                session.session_id
            )
            network_setup = await self._setup_network_configuration(
                session, assign_ssh_ports=cluster_ssh is None
            )

            # Setup environment variables - similar to registry.py
            # Group kernels by cluster role for replica counting
            keyfunc = lambda k: k.cluster_role
            replicas = {
                cluster_role: len(list(group_iterator))
                for cluster_role, group_iterator in groupby(
                    sorted(session.kernels, key=keyfunc),
                    key=keyfunc,
                )
            }
            environ = {**session.environ, **system_session_environ}

            # Group kernels by agent to minimize RPC calls
            kernels_by_agent: defaultdict[AgentId, list[KernelBindingData]] = defaultdict(list)
            for kernel in session.kernels:
                if kernel.agent_id:
                    kernels_by_agent[kernel.agent_id].append(kernel)

            # Stored before any agent is asked to create a kernel
            if cluster_ssh is None:
                generated = await self._create_cluster_ssh_keypair()
                cluster_ssh = await self._scheduler_repository.store_session_cluster_ssh(
                    session.session_id,
                    SessionClusterSSH(
                        public_key=generated["public_key"],
                        private_key=generated["private_key"],
                        port_mapping=(
                            dict(network_setup.cluster_ssh_port_mapping)
                            if network_setup.cluster_ssh_port_mapping is not None
                            else None
                        ),
                    ),
                )
            ssh_keypair = ClusterSSHKeyPair(
                public_key=cluster_ssh.public_key,
                private_key=cluster_ssh.private_key,
            )
            cluster_ssh_port_mapping = (
                ClusterSSHPortMapping(cluster_ssh.port_mapping)
                if cluster_ssh.port_mapping is not None
                else None
            )
            log.debug("ssh connection info mapping: {}", cluster_ssh_port_mapping)

            # Convert ImageConfigData to ImageConfig format for agents
            # Build a mapping from image ID to agent-compatible ImageConfig
            auto_pull = AutoPullBehavior(self._config_provider.config.docker.image.auto_pull.value)
            image_configs_by_id: dict[UUID, ImageConfig] = {}
            for img_id, img_cfg in image_configs.items():
                image_configs_by_id[img_id] = img_cfg.to_image_config(auto_pull)

            in_progress_agent_ids: list[AgentId] = []

            # Create kernels on each agent
            async def create_kernels_on_agent(
                agent_id: AgentId,
                agent_kernels: list[KernelBindingData],
            ) -> None:
                # Prepare kernel creation configs
                kernel_ids = [k.kernel_id for k in agent_kernels]
                kernel_configs: list[KernelCreationConfig] = []
                kernel_image_refs: dict[KernelId, ImageRef] = {}

                for idx, k in enumerate(agent_kernels):
                    kernel_id_str = str(k.kernel_id)
                    image_str = k.image

                    # Use resolved image config by image_id
                    if k.image_id is None or k.image_id not in image_configs_by_id:
                        log.error(
                            "image not found in resolved configs",
                            image_id=k.image_id,
                            image_name=image_str,
                        )
                        raise ValueError(
                            f"Image {image_str} (id={k.image_id}) not found in database"
                            " - session start failed"
                        )

                    kernel_image_config = image_configs_by_id[k.image_id]

                    # Use cluster configuration from kernel data
                    cluster_role = k.cluster_role
                    cluster_idx = k.cluster_idx
                    local_rank = k.local_rank
                    cluster_hostname = k.cluster_hostname or f"{cluster_role}{cluster_idx}"

                    # Build proper KernelCreationConfig matching registry.py format
                    kernel_config: KernelCreationConfig = {
                        "image": kernel_image_config,
                        "kernel_id": kernel_id_str,
                        "session_id": str(session.session_id),
                        "session_name": session.name,
                        "owner_user_id": str(session.user_uuid),
                        "owner_project_id": None,  # TODO: Implement project-owned sessions
                        "network_id": str(session.session_id),
                        "session_type": session.session_type,
                        "cluster_mode": session.cluster_mode,
                        "cluster_role": cluster_role,
                        "cluster_idx": cluster_idx,
                        "cluster_hostname": cluster_hostname,
                        "local_rank": local_rank,
                        "uid": k.uid,
                        "main_gid": k.main_gid,
                        "supplementary_gids": k.gids or [],
                        "resource_slots": k.requested_slots.to_json(),
                        "resource_opts": k.resource_opts or {},
                        "environ": {
                            **environ,
                            "BACKENDAI_KERNEL_ID": kernel_id_str,
                            "BACKENDAI_KERNEL_IMAGE": image_str,
                            "BACKENDAI_CLUSTER_ROLE": cluster_role,
                            "BACKENDAI_CLUSTER_IDX": str(cluster_idx),
                            "BACKENDAI_CLUSTER_LOCAL_RANK": str(local_rank),
                            "BACKENDAI_CLUSTER_HOST": cluster_hostname,
                            "BACKENDAI_SERVICE_PORTS": str(
                                kernel_image_config.get("labels", {}).get(
                                    "ai.backend.service-ports", ""
                                )
                            ),
                        },
                        "mounts": [
                            m.to_json() if hasattr(m, "to_json") else m for m in k.vfolder_mounts
                        ],
                        "package_directory": tuple(),
                        "idle_timeout": int(idle_timeout),
                        "bootstrap_script": (
                            normalize_newlines(k.bootstrap_script)
                            if k.bootstrap_script is not None
                            else None
                        ),
                        "startup_command": k.startup_command,
                        "internal_data": k.internal_data,
                        "auto_pull": auto_pull,
                        "preopen_ports": k.preopen_ports or [],
                        "allocated_host_ports": [],  # Will be populated by agent
                        "agent_addr": k.agent_addr or "",
                        "scaling_group": k.resource_group,
                        "endpoint_id": None,  # For inference endpoints
                    }
                    kernel_configs.append(kernel_config)

                    # Create image ref for this kernel
                    kernel_image_refs[KernelId(k.kernel_id)] = ImageRef.from_image_str(
                        image_str,
                        project=kernel_image_config["project"],
                        registry=kernel_image_config["registry"]["name"],
                        architecture=k.architecture,
                        is_local=kernel_image_config["is_local"],
                    )

                # Create cluster info with network and SSH configuration
                cluster_info: ClusterInfo = {
                    "mode": session.cluster_mode,
                    "size": len(session.kernels),
                    "replicas": replicas,
                    "network_config": network_setup.network_config,
                    "ssh_keypair": ssh_keypair,
                    "cluster_ssh_port_mapping": cluster_ssh_port_mapping,
                    "report_kernel_creation_states": True,
                }

                # Create the kernels using connection pool
                async with self._agent_client_pool.acquire(agent_id) as client:
                    results = await client.create_kernels(
                        session.session_id,
                        kernel_ids,
                        kernel_configs,
                        cluster_info,
                        kernel_image_refs,
                    )
                for result in results:
                    if state := result.get("creation_state"):
                        if KernelCreationState(state) == KernelCreationState.IN_PROGRESS:
                            in_progress_agent_ids.append(agent_id)
                        log.debug(
                            "kernel creation skipped by agent",
                            agent_id=agent_id,
                            kernel_id=result["id"],
                            creation_state=KernelCreationState(state),
                        )

            agent_ids_ordered: list[AgentId] = []
            create_tasks: list[Awaitable[None]] = []
            for agent_id, agent_kernels in kernels_by_agent.items():
                agent_ids_ordered.append(agent_id)
                create_tasks.append(create_kernels_on_agent(agent_id, agent_kernels))

            if create_tasks:
                recorder = RecorderContext[SessionId].current_pool().recorder(session.session_id)
                with (
                    recorder.phase("kernel_creation"),
                    recorder.step(
                        "create_kernels_on_agents", success_detail="Kernels created on agents"
                    ),
                ):
                    results = await asyncio.gather(*create_tasks, return_exceptions=True)
                    failed_agent_ids: list[AgentId] = []
                    agent_errors: list[str] = []
                    for aid, result in zip(agent_ids_ordered, results, strict=True):
                        if not isinstance(result, BaseException):
                            continue
                        if isinstance(result, RPCUserError):
                            if result.name == _KERNEL_CREATION_IN_PROGRESS_ERROR:
                                log.debug(
                                    "kernel creation already in progress on agent", agent_id=aid
                                )
                                in_progress_agent_ids.append(aid)
                                continue
                            agent_errors.append(f"{aid}: {result.repr}")
                        else:
                            agent_errors.append(f"{aid}: {result!r}")
                        log.error("kernel creation failed on agent", agent_id=aid, exc_info=result)
                        failed_agent_ids.append(aid)
                    if failed_agent_ids:
                        try:
                            await self._valkey_schedule.record_session_failed_agents(
                                session.session_id, failed_agent_ids
                            )
                        except Exception:
                            log.warning("failed agents not recorded in Valkey", exc_info=True)
                        raise KernelCreationFailedOnAgents("; ".join(agent_errors))

            # The attempt that owns the creation decides what becomes of the session.
            if in_progress_agent_ids:
                return SessionStartInProgress(session_id=session.session_id)

            log.trace(
                "session started",
                session_type=session.session_type,
                cluster_mode=session.cluster_mode,
            )
            return None

        except KernelCreationFailedOnAgents as e:
            # Each agent failure is already logged above.
            error_info = convert_to_status_data(e, self._config_provider.config.debug.enabled)
            await self._scheduler_repository.update_session_error_info(
                session.session_id, error_info
            )
            return SessionStartFailure(session_id=session.session_id, error=e)
        except Exception as e:
            # Convert exception to error status info
            error_info = convert_to_status_data(e, self._config_provider.config.debug.enabled)
            log.warning("session start failed", exc_info=True)
            # Update error info in status_data without changing status
            # Session will be handled by timeout detection in Coordinator
            await self._scheduler_repository.update_session_error_info(
                session.session_id, error_info
            )
            return SessionStartFailure(session_id=session.session_id, error=e)

    async def _setup_network_configuration(
        self,
        session: SessionDataForStart,
        *,
        assign_ssh_ports: bool,
    ) -> NetworkSetup:
        """
        Setup network configuration based on session network type.

        :param session: Session data containing network type and configuration
        :param assign_ssh_ports: ``False`` when the session already has its SSH port mapping
        :return: NetworkSetup with network config and SSH port mapping
        """
        network_name: str | None = None
        network_config: dict[str, Any] = {}
        cluster_ssh_port_mapping: ClusterSSHPortMapping | None = None

        network_type = session.network_type or NetworkType.VOLATILE

        if network_type == NetworkType.PERSISTENT:
            # For persistent networks, use pre-created network
            if session.network_id:
                network = await self._scheduler_repository.get_attached_network(
                    NetworkID(UUID(session.network_id))
                )
                network_name = network.ref_name
                network_config = {"mode": "bridge", "network_name": network_name}
        elif network_type == NetworkType.VOLATILE:
            if session.cluster_mode == ClusterMode.SINGLE_NODE and len(session.kernels) > 1:
                # Create single-node network for multi-kernel sessions
                network_name = f"bai-singlenode-{session.session_id}"
                first_kernel = session.kernels[0]
                if not first_kernel.agent_id:
                    raise ValueError(f"No agent assigned for kernel {first_kernel.kernel_id}")
                try:
                    async with self._agent_client_pool.acquire(first_kernel.agent_id) as client:
                        await client.create_local_network(network_name)
                except Exception:
                    log.exception("agent-local network creation failed", network_name=network_name)
                    raise
                network_config = {
                    "mode": "bridge",
                    "network_name": network_name,
                }
            elif session.cluster_mode == ClusterMode.MULTI_NODE:
                # Create overlay network for multi-node sessions
                driver = self._config_provider.config.network.inter_container.default_driver
                if driver is None:
                    raise ValueError("No inter-container network driver is configured.")

                # Check if plugin is available
                if driver not in self._network_plugin_ctx.plugins:
                    available_plugins = list(self._network_plugin_ctx.plugins.keys())
                    log.error(
                        "network plugin not found",
                        driver_name=driver,
                        available_plugins=", ".join(available_plugins),
                    )
                    raise KeyError(
                        f"Network plugin '{driver}' not found. Available plugins: {available_plugins}. "
                        f"For overlay networks, ensure Docker Swarm is initialized with 'docker swarm init'."
                    )

                network_plugin = self._network_plugin_ctx.plugins[driver]
                try:
                    network_info = await network_plugin.create_network(
                        identifier=str(session.session_id)
                    )
                    network_config = dict(network_info.options)
                    network_name = network_info.network_id
                except Exception:
                    log.exception("inter-container network creation failed", driver_name=driver)
                    raise
        elif network_type == NetworkType.HOST:
            network_config = {"mode": "host"}
            network_name = "host"

            # Setup SSH port mapping for multi-kernel sessions in host mode
            if assign_ssh_ports and len(session.kernels) > 1:
                port_mapping: dict[str, tuple[str, int]] = {}
                for kernel in session.kernels:
                    if not kernel.agent_id:
                        log.warning(
                            "no agent assigned for kernel, port mapping skipped",
                            kernel_id=kernel.kernel_id,
                        )
                        continue
                    async with self._agent_client_pool.acquire(kernel.agent_id) as client:
                        port = await client.assign_port()
                    # Extract host from agent_addr
                    agent_addr = kernel.agent_addr or ""
                    agent_host = (
                        agent_addr.replace("tcp://", "").split(":", maxsplit=1)[0]
                        if agent_addr
                        else "localhost"
                    )
                    cluster_hostname = f"node-{kernel.kernel_id}"
                    port_mapping[cluster_hostname] = (agent_host, port)
                cluster_ssh_port_mapping = ClusterSSHPortMapping(port_mapping)

        if network_type != NetworkType.PERSISTENT:
            await self._scheduler_repository.update_session_network_id(
                session.session_id,
                network_name,
            )
        return NetworkSetup(
            network_name=network_name,
            network_config=network_config,
            cluster_ssh_port_mapping=cluster_ssh_port_mapping,
        )

    async def _create_cluster_ssh_keypair(self) -> ClusterSSHKeyPair:
        """
        Create SSH keypair for cluster communication.
        Generates actual RSA SSH keys using cryptography library.

        :return: ClusterSSHKeyPair with 'public_key' and 'private_key'
        """
        key = rsa.generate_private_key(
            backend=default_backend(),
            public_exponent=65537,
            key_size=2048,
        )
        public_key = key.public_key().public_bytes(
            serialization.Encoding.OpenSSH,
            serialization.PublicFormat.OpenSSH,
        )
        public_key += b" work@cluster.backend.ai.local"
        pem = key.private_bytes(
            encoding=serialization.Encoding.PEM,
            format=serialization.PrivateFormat.TraditionalOpenSSL,
            encryption_algorithm=serialization.NoEncryption(),
        )
        return ClusterSSHKeyPair(
            private_key=pem.decode("utf-8"),
            public_key=public_key.decode("utf-8"),
        )
