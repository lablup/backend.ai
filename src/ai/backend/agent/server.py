from __future__ import annotations

import asyncio
import errno
import fcntl
import functools
import inspect
import logging
import os
import signal
import ssl
import sys
import time
import traceback
from collections import OrderedDict, defaultdict
from collections.abc import (
    AsyncGenerator,
    Callable,
    Coroutine,
    Iterable,
    Mapping,
    Sequence,
)
from contextlib import AsyncExitStack, ExitStack, asynccontextmanager
from http import HTTPStatus
from ipaddress import ip_network
from pathlib import Path
from pprint import pformat, pprint
from typing import (
    IO,
    Any,
    ClassVar,
    Final,
    Literal,
    cast,
    override,
)
from uuid import UUID

import aiohttp_cors
import aiomonitor
import aiotools
import click
from aiohttp import web
from aiohttp.typedefs import Handler
from aiotools import aclosing
from callosum.lower.zeromq import ZeroMQAddress, ZeroMQRPCTransport
from callosum.ordering import ExitOrderedAsyncScheduler
from callosum.rpc import Peer, RPCMessage
from etcd_client import WatchEventType
from setproctitle import setproctitle
from zmq.auth.certs import load_certificate

from ai.backend.agent.errors import (
    AgentInitializationError,
    ResourceError,
)
from ai.backend.agent.errors.agent import (
    AgentAlreadyRunningError,
    ImagePullFailedError,
    ImagePullTimeoutError,
    KernelNotFoundError,
)
from ai.backend.agent.errors.resources import KernelAlreadyCreated, KernelCreationInProgress
from ai.backend.agent.health.docker import DockerHealthChecker
from ai.backend.agent.metrics.metric import RPCMetricObserver
from ai.backend.agent.monitor import AgentErrorPluginContext, AgentStatsPluginContext
from ai.backend.agent.resources import collect_device_capacities, scan_gpu_alloc_map
from ai.backend.agent.rpc.context import with_rpc_context, with_rpc_trace
from ai.backend.agent.rpc.health.registry import register_health_domain
from ai.backend.agent.rpc.hwinfo.registry import register_hwinfo_domain
from ai.backend.agent.rpc.kernel.registry import register_kernel_domain
from ai.backend.agent.rpc.middlewares.metric import build_metric_middleware
from ai.backend.agent.rpc.middlewares.tracing import build_tracing_middleware
from ai.backend.agent.rpc.routing import AgentRPCRegistry
from ai.backend.agent.runtime import AgentRuntime
from ai.backend.agent.types import AgentBackend
from ai.backend.common import config, identity, msgpack, utils
from ai.backend.common.asyncio import current_loop
from ai.backend.common.auth import AgentAuthHandler, PublicKey, SecretKey
from ai.backend.common.bgtask.reporter import ProgressReporter
from ai.backend.common.clients.valkey_client.sentinel_monitor.monitor_set import SentinelMonitorSet
from ai.backend.common.defs import RedisRole
from ai.backend.common.docker import ImageRef
from ai.backend.common.dto.agent.response import (
    AbstractAgentResp,
    CodeCompletionResp,
    PurgeImagesResp,
)
from ai.backend.common.dto.internal.health import (
    ConnectivityCheckResponse,
    HealthResponse,
    HealthStatus,
)
from ai.backend.common.dto.manager.rpc_request import PurgeImagesReq
from ai.backend.common.etcd import AsyncEtcd, ConfigScopes
from ai.backend.common.events.event_types.kernel.anycast import (
    KernelTerminatedAnycastEvent,
)
from ai.backend.common.events.event_types.kernel.broadcast import (
    KernelTerminatedBroadcastEvent,
)
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.exception import BackendAISchemaValidationFailed, ConfigurationError
from ai.backend.common.health_checker.checkers.etcd import EtcdHealthChecker
from ai.backend.common.health_checker.checkers.valkey import ValkeyHealthChecker
from ai.backend.common.health_checker.probe import HealthProbe, HealthProbeOptions
from ai.backend.common.health_checker.types import ComponentId
from ai.backend.common.json import pretty_json
from ai.backend.common.kernel_creation_config import KernelCreationConfig
from ai.backend.common.metrics.http import (
    build_api_metric_middleware,
)
from ai.backend.common.metrics.metric import CommonMetricRegistry
from ai.backend.common.metrics.profiler import Profiler, PyroscopeArgs
from ai.backend.common.networking import force_threaded_dns_resolver
from ai.backend.common.plugin.wheelhouse import load_configured_wheelhouse
from ai.backend.common.process.child_exit import ChildExitMonitor, ChildStatus
from ai.backend.common.process.crashdump import enable_crash_dump
from ai.backend.common.service_discovery.etcd_discovery.service_discovery import (
    ETCDServiceDiscovery,
    ETCDServiceDiscoveryArgs,
)
from ai.backend.common.service_discovery.event_publisher import ServiceDiscoveryEventPublisher
from ai.backend.common.service_discovery.redis_discovery.service_discovery import (
    RedisServiceDiscovery,
    RedisServiceDiscoveryArgs,
)
from ai.backend.common.service_discovery.service_discovery import (
    ServiceDiscovery,
    ServiceDiscoveryLoop,
    ServiceEndpoint,
    ServiceMetadata,
)
from ai.backend.common.types import (
    AgentId,
    ClusterInfo,
    CommitStatus,
    ContainerId,
    HardwareMetadata,
    HostPortPair,
    ImageConfig,
    ImageRegistry,
    KernelCreationResult,
    KernelCreationState,
    KernelId,
    QueueSentinel,
    ServiceDiscoveryType,
    SessionId,
    aobject,
)
from ai.backend.logging import Logger, LogLevel
from ai.backend.logging.otel import (
    LegacyOtelLogging,
    OpenTelemetrySpec,
    apply_otel_tracer,
    build_otel_server_middleware,
)
from ai.backend.logging.structured import StructuredLogger, with_log_context
from ai.backend.logging.structured_otel import StructuredOtelLogging

from . import __version__ as VERSION
from .config.unified import (
    AgentConfigValidationContext,
    AgentUnifiedConfig,
    APIConfig,
    ContainerLogsConfig,
    EventLoopType,
    KernelLifecyclesConfig,
)
from .types import (
    KernelLifecycleStatus,
    KernelOwnershipData,
    LifecycleEvent,
    get_agent_discovery,
)
from .utils import get_subnet_ip

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

_CRASH_DUMP_DIR_NAME: Final[str] = "crash-dumps"
_NUM_WORKERS: Final[int] = 1
_KERNEL_SCOPE_PARAMS: Final[tuple[str, ...]] = ("session_id", "kernel_id")


def collect_error(meth: Callable[..., Any]) -> Callable[..., Any]:
    @functools.wraps(meth)
    async def _inner(self: AgentRPCServer, *args: Any, **kwargs: Any) -> Any:
        try:
            return await meth(self, *args, **kwargs)
        except Exception:
            agent_id = kwargs.get("agent_id")
            agent = self.runtime.get_agent(agent_id)
            await agent.produce_error_event()
            raise

    return _inner


class _RPCRegistryBase:
    functions: set[str]
    _metric_observer: RPCMetricObserver

    def __init__(self) -> None:
        self.functions = set()
        self._metric_observer = RPCMetricObserver.instance()

    def _register[TResult](
        self,
        meth: Callable[..., Coroutine[None, None, TResult]],
        serialize: Callable[[TResult], Any],
        *,
        log_failure: bool,
    ) -> Callable[[AgentRPCServer, RPCMessage], Coroutine[None, None, Any]]:
        signature = inspect.signature(meth)

        @functools.wraps(meth)
        @_trace_rpc(meth.__name__)  # ty: ignore[missing-attribute]
        @_collect_metrics(self._metric_observer, meth.__name__)  # ty: ignore[missing-attribute]
        async def _inner(self_: AgentRPCServer, request: RPCMessage) -> Any:
            scoped = False
            with ExitStack() as stack:
                try:
                    args: Sequence[Any] = ()
                    kwargs: Mapping[str, Any] = {}
                    if request.body is not None:
                        args = request.body["args"]
                        kwargs = request.body["kwargs"]
                    bound = signature.bind_partial(self_, *args, **kwargs).arguments
                    agent_id = bound.get("agent_id") or self_.runtime.get_agent(None).id
                    kernel_scope = {
                        name: bound[name] for name in _KERNEL_SCOPE_PARAMS if name in bound
                    }
                    stack.enter_context(with_rpc_context(request, agent_id, **kernel_scope))
                    scoped = True
                    return serialize(await meth(self_, *args, **kwargs))
                except (TimeoutError, asyncio.CancelledError):
                    raise
                except ResourceError:
                    # This is an expected scenario.
                    raise
                except KernelNotFoundError:
                    log.trace("rpc target kernel not found")
                    raise
                except Exception:
                    if log_failure or not scoped:
                        log.exception("rpc handler failed")
                    await self_.error_monitor.capture_exception()
                    raise

        self.functions.add(meth.__name__)  # ty: ignore[missing-attribute]
        return _inner


class RPCFunctionRegistry(_RPCRegistryBase):
    def __call__(
        self,
        meth: Callable[..., Coroutine[None, None, Any]],
    ) -> Callable[[AgentRPCServer, RPCMessage], Coroutine[None, None, Any]]:
        return self._register(meth, lambda result: result, log_failure=True)

    def logs_own_failure(
        self,
        meth: Callable[..., Coroutine[None, None, Any]],
    ) -> Callable[[AgentRPCServer, RPCMessage], Coroutine[None, None, Any]]:
        """Register a handler that logs its own failures in a narrower scope."""
        return self._register(meth, lambda result: result, log_failure=False)


class RPCFunctionRegistryV2(_RPCRegistryBase):
    def __call__(
        self,
        meth: Callable[..., Coroutine[None, None, AbstractAgentResp]],
    ) -> Callable[[AgentRPCServer, RPCMessage], Coroutine[None, None, Any]]:
        return self._register(meth, lambda result: result.as_dict(), log_failure=True)


def _trace_rpc(method_name: str) -> Callable[..., Any]:
    def decorator(meth: Callable[..., Any]) -> Callable[[AgentRPCServer, RPCMessage], Any]:
        @functools.wraps(meth)
        async def _inner(self: AgentRPCServer, request: RPCMessage) -> Any:
            with with_rpc_trace(request, method_name):
                return await meth(self, request)

        return _inner

    return decorator


def _collect_metrics(observer: RPCMetricObserver, method_name: str) -> Callable[..., Any]:
    def decorator(meth: Callable[..., Any]) -> Callable[[AgentRPCServer, RPCMessage], Any]:
        @functools.wraps(meth)
        async def _inner(self: AgentRPCServer, *args: Any, **kwargs: Any) -> Any:
            start_time = time.perf_counter()
            try:
                res = await meth(self, *args, **kwargs)
                duration = time.perf_counter() - start_time
                observer.observe_rpc_request_success(
                    method=method_name,
                    duration=duration,
                )
                return res
            except BaseException as e:
                duration = time.perf_counter() - start_time
                observer.observe_rpc_request_failure(
                    method=method_name,
                    duration=duration,
                    exception=e,
                )
                raise

        return _inner

    return decorator


class AgentRPCServer(aobject):
    rpc_function: ClassVar[RPCFunctionRegistry] = RPCFunctionRegistry()
    rpc_function_v2: ClassVar[RPCFunctionRegistryV2] = RPCFunctionRegistryV2()

    rpc_auth_manager_public_key: PublicKey
    rpc_auth_agent_public_key: PublicKey
    rpc_auth_agent_secret_key: SecretKey

    loop: asyncio.AbstractEventLoop
    etcd: AsyncEtcd
    runtime: AgentRuntime
    #: Whether the RPC transport is serving; `start_serving` refuses until it is.
    _transport_entered: bool
    rpc_server: Peer
    rpc_addr: str
    agent_addr: str

    debug_server_task: asyncio.Task[Any]
    stats_monitor: AgentStatsPluginContext
    error_monitor: AgentErrorPluginContext
    health_probe: HealthProbe
    sentinel_monitors: SentinelMonitorSet

    def __init__(
        self,
        etcd: AsyncEtcd,
        local_config: AgentUnifiedConfig,
        *,
        skip_detect_manager: bool = False,
    ) -> None:
        self.loop = current_loop()
        self.etcd = etcd
        self.local_config = local_config
        self.skip_detect_manager = skip_detect_manager

    @override
    async def __ainit__(self) -> None:
        if not self.skip_detect_manager:
            await self.detect_manager()

        await self.read_agent_config()
        await self.read_agent_config_container()
        if not self.local_config.redis:
            raise ConfigurationError({"AgentRPCServer": "Redis runtime configuration is missing."})
        self.sentinel_monitors = SentinelMonitorSet(
            self.local_config.redis.to_redis_profile_target().valkey_targets()
        )
        await self.sentinel_monitors.start()

        self.stats_monitor = AgentStatsPluginContext(
            self.etcd, self.local_config.model_dump(by_alias=True)
        )
        self.error_monitor = AgentErrorPluginContext(
            self.etcd, self.local_config.model_dump(by_alias=True)
        )
        await self.stats_monitor.init()
        await self.error_monitor.init()

        manager_pkey, _ = load_certificate(
            str(self.local_config.agent_common.rpc_auth_manager_public_key)
        )
        self.rpc_auth_manager_public_key = PublicKey(manager_pkey)
        agent_pkey, agent_skey = load_certificate(
            str(self.local_config.agent_common.rpc_auth_agent_keypair)
        )
        if agent_skey is None:
            raise AgentInitializationError(
                "Agent secret key is not available from the keypair file."
            )
        self.rpc_auth_agent_public_key = PublicKey(agent_pkey)
        self.rpc_auth_agent_secret_key = SecretKey(agent_skey)
        log.info(
            "rpc encryption and authentication enabled",
            agent_public_key=self.rpc_auth_agent_public_key.decode("ascii"),
            manager_public_key=self.rpc_auth_manager_public_key.decode("ascii"),
        )
        auth_handler = AgentAuthHandler(
            "local",
            self.rpc_auth_manager_public_key,
            self.rpc_auth_agent_public_key,
            self.rpc_auth_agent_secret_key,
        )

        self._transport_entered = False
        self.runtime = await AgentRuntime.create_runtime(
            self.local_config,
            self.etcd,
            self.stats_monitor,
            self.error_monitor,
            self.rpc_auth_agent_public_key,
            self.sentinel_monitors,
        )

        # Start serving requests.
        async with asyncio.TaskGroup() as tg:
            for agent in self.runtime.get_agents():
                tg.create_task(self.update_status("starting", agent.id))

        rpc_addr = self.local_config.agent_common.rpc_listen_addr
        self.rpc_server = Peer(
            bind=ZeroMQAddress(f"tcp://{rpc_addr.address}"),
            transport=ZeroMQRPCTransport,
            authenticator=auth_handler,
            scheduler=ExitOrderedAsyncScheduler(),
            serializer=msgpack.packb,
            deserializer=msgpack.unpackb,
            debug_rpc=self.local_config.debug.enabled,
        )
        for func_name in self.rpc_function.functions:
            self.rpc_server.handle_function(func_name, getattr(self, func_name))

        for func_name in self.rpc_function_v2.functions:
            self.rpc_server.handle_function(func_name, getattr(self, func_name))

        # Not serving yet: the transport is entered in `__aenter__` (see `start_serving`).
        log.info("rpc handlers registered", rpc_addr=str(rpc_addr))

        debug_socket_path = (
            self.local_config.agent_common.ipc_base_path / "agent-registry-snapshot.sock"
        )
        server = await asyncio.start_unix_server(
            self.status_snapshot_request_handler, debug_socket_path.as_posix()
        )

        async def _debug_server_task() -> None:
            try:
                async with server:
                    await server.serve_forever()
            except Exception:
                log.exception("registry snapshot server failed")
                raise

        self.debug_server_task = asyncio.create_task(_debug_server_task())

        async with asyncio.TaskGroup() as tg:
            for agent in self.runtime.get_agents():
                etcd = self.runtime.get_etcd(agent.id)
                tg.create_task(etcd.put("ip", rpc_addr.host, scope=ConfigScopes.NODE))

                watcher_port = utils.nmget(
                    agent.local_config.model_dump(), "watcher.service-addr.port", None
                )
                if watcher_port is not None:
                    tg.create_task(etcd.put("watcher_port", watcher_port, scope=ConfigScopes.NODE))

        async with asyncio.TaskGroup() as tg:
            for agent in self.runtime.get_agents():
                tg.create_task(self.update_status("running", agent.id))

        # Initialize health probe
        self.health_probe = HealthProbe(options=HealthProbeOptions(check_interval=60))

        # Liveness-registered: also surfaced in readiness — connection-stuck
        # issues observed where restart is the actual recovery path.
        await self.health_probe.register_liveness(EtcdHealthChecker(etcd=self.etcd))

        # Get default agent for health checking
        default_agent = self.runtime.get_agent(None)

        if self.local_config.agent_common.backend == AgentBackend.DOCKER:
            from ai.backend.agent.docker.agent import DockerAgent

            docker_agent = cast(DockerAgent, default_agent)
            await self.health_probe.register_liveness(
                DockerHealthChecker(docker=docker_agent.docker)
            )

        await self.health_probe.register_liveness(
            ValkeyHealthChecker(
                clients={
                    ComponentId("stat"): default_agent.valkey_stat_client,
                    ComponentId("stream"): default_agent.valkey_stream_client,
                    ComponentId("bgtask"): default_agent.valkey_bgtask_client,
                    ComponentId("container_log"): default_agent.valkey_container_log_client,
                }
            )
        )

        # Start periodic health checking
        await self.health_probe.start()

        # v3 pydantic-typed RPC methods — handlers are registered
        # explicitly via per-domain registrar functions (see
        # ``agent/rpc/routing.py`` and the per-domain ``registry.py``
        # modules under ``agent/rpc/<domain>/``). Must run after
        # ``self.health_probe`` is initialised above, since
        # ``register_health_domain`` captures the probe at registration
        # time. Middleware providers are injected here so cross-cutting
        # concerns (metrics, …) compose at setup time rather than being
        # hard-coded.
        self._rpc_registry = AgentRPCRegistry(
            runtime=self.runtime,
            middlewares=[
                build_tracing_middleware(),
                build_metric_middleware(RPCMetricObserver.instance()),
            ],
        )
        register_kernel_domain(self._rpc_registry)
        register_health_domain(self._rpc_registry, health_probe=self.health_probe)
        register_hwinfo_domain(self._rpc_registry)
        self._rpc_registry.bind_to_rpc(self.rpc_server)

    async def status_snapshot_request_handler(
        self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter
    ) -> None:
        def _ensure_serializable(o: Any) -> Any:
            match o:
                case dict() | defaultdict() | OrderedDict():
                    return {_ensure_serializable(k): _ensure_serializable(v) for k, v in o.items()}
                case list():
                    return [_ensure_serializable(e) for e in o]
                case set():
                    return {_ensure_serializable(e) for e in o}
                case tuple():
                    return tuple(_ensure_serializable(e) for e in o)
                case _:
                    return str(o)

        try:
            if self.runtime.get_agents():
                snapshot = {
                    str(agent.id): {
                        "registry": {
                            str(kern_id): _ensure_serializable(kern.__getstate__())
                            for kern_id, kern in agent.kernel_registry.items()
                        },
                        "allocs": {
                            str(computer): _ensure_serializable(
                                dict(computer_ctx.alloc_map.allocations)
                            )
                            for computer, computer_ctx in agent.computers.items()
                        },
                    }
                    for agent in self.runtime.get_agents()
                }
                writer.write(pretty_json(snapshot))
            await writer.drain()
            writer.close()
            await writer.wait_closed()
        except Exception:
            log.exception("registry snapshot request failed")
            raise

    async def detect_manager(self) -> None:
        log.info("manager detecting")
        etcd = self.etcd
        manager_instances = await etcd.get_prefix("nodes/manager")
        if not manager_instances:
            log.warning("manager not available, watching etcd")
            async with aclosing(etcd.watch_prefix("nodes/manager")) as agen:
                async for ev in agen:
                    match ev:
                        case QueueSentinel.CLOSED | QueueSentinel.TIMEOUT:
                            break
                        case _:
                            if ev.event == WatchEventType.PUT and ev.value == "up":
                                break
        log.info("manager detected")

    async def read_agent_config(self) -> None:
        # Fill up vfolder configs from etcd and store as separate attributes
        # TODO: Integrate vfolder_config into local_config
        self._vfolder_config = config.vfolder_config_iv.check(
            await self.etcd.get_prefix("volumes"),
        )
        if self._vfolder_config["mount"] is None:
            log.info("vfolder mount path not configured, assuming storage-proxy")
        else:
            log.info(
                "vfolder mount configured",
                mount_path=str(self._vfolder_config["mount"]),
                fs_prefix=str(self._vfolder_config["fsprefix"]),
            )

        # Fill up shared agent configurations from etcd.
        agent_etcd_config_raw = await self.etcd.get_prefix("config/agent")
        if agent_etcd_config_raw:
            try:
                # Parse specific etcd configs and update the unified config
                api_config = APIConfig.model_validate(agent_etcd_config_raw.get("api", {}))
                container_logs_config = ContainerLogsConfig.model_validate(
                    agent_etcd_config_raw.get("container-logs", {})
                )
                kernel_lifecycles_config = KernelLifecyclesConfig.model_validate(
                    agent_etcd_config_raw.get("kernel-lifecycles", {})
                )

                # Update local config with parsed values
                self.local_config.overwrite(
                    api=api_config,
                    container_logs=container_logs_config,
                    kernel_lifecycles=kernel_lifecycles_config,
                )
            except Exception as e:
                log.warning("agent config from etcd invalid", exc_info=e)

    async def read_agent_config_container(self) -> None:
        # Fill up global container configurations from etcd.
        try:
            container_etcd_config_raw = await self.etcd.get_prefix("config/container")
            if container_etcd_config_raw:
                # Update config by creating a new instance with modified values
                container_updates = {}
                if "kernel-uid" in container_etcd_config_raw:
                    container_updates["kernel_uid"] = container_etcd_config_raw["kernel-uid"]
                    log.info(
                        "container kernel uid configured from etcd",
                        kernel_uid=str(container_etcd_config_raw["kernel-uid"]),
                    )
                if "kernel-gid" in container_etcd_config_raw:
                    container_updates["kernel_gid"] = container_etcd_config_raw["kernel-gid"]
                    log.info(
                        "container kernel gid configured from etcd",
                        kernel_gid=str(container_etcd_config_raw["kernel-gid"]),
                    )

                self.local_config.update(container_update=container_updates)
        except Exception as e:
            log.warning("container config from etcd invalid", exc_info=e)

    async def __aenter__(self) -> None:
        await self.rpc_server.__aenter__()
        self._transport_entered = True

    async def start_serving(self) -> None:
        """Publish readiness only after the RPC transport is serving."""
        if not self._transport_entered:
            raise AgentInitializationError(
                "the agent cannot announce itself before its RPC transport is serving: the"
                " manager marks a node ALIVE on the announcement and sends it work"
            )
        await self.runtime.start_serving()

    async def stop_serving(self) -> None:
        """Withdraw readiness after a partial or normal shutdown."""
        self._transport_entered = False
        await self.runtime.stop_serving()

    def mark_stop_signal(self, stop_signal: signal.Signals) -> None:
        self.runtime.mark_stop_signal(stop_signal)

    async def __aexit__(self, *exc_info: Any) -> None:
        # Stop receiving further requests.
        await self.rpc_server.__aexit__(*exc_info)
        self.debug_server_task.cancel()
        await asyncio.sleep(0)
        if not self.debug_server_task.done():
            await self.debug_server_task
        await self.runtime.__aexit__(*exc_info)
        await self.sentinel_monitors.close()
        await self.stats_monitor.cleanup()
        await self.error_monitor.cleanup()
        await self.health_probe.stop()

    @collect_error
    async def update_status(self, status: str, agent_id: AgentId) -> None:
        await self.runtime.update_status(status, agent_id)

    @rpc_function
    @collect_error
    async def ping(self, msg: str) -> str:
        return msg

    @rpc_function
    @collect_error
    async def health(self) -> Mapping[str, Any]:
        """
        Health check that returns agent health status with dependency connectivity.

        Returns HealthResponse with connectivity status for etcd and docker.
        """
        connectivity = await self.health_probe.get_connectivity_status()
        response = HealthResponse(
            status=HealthStatus.OK if connectivity.overall_healthy else HealthStatus.DEGRADED,
            component="agent",
            connectivity=connectivity,
        )
        return response.model_dump(mode="json")

    @rpc_function
    @collect_error
    async def gather_hwinfo(
        self,
        agent_id: AgentId | None = None,
    ) -> Mapping[str, HardwareMetadata]:
        agent = self.runtime.get_agent(agent_id)
        return await agent.gather_hwinfo()

    @rpc_function
    @collect_error
    async def ping_kernel(
        self,
        kernel_id: str,
        agent_id: AgentId | None = None,
    ) -> dict[str, float] | None:
        agent = self.runtime.get_agent(agent_id)
        return await agent.ping_kernel(KernelId(UUID(kernel_id)))

    @rpc_function
    @collect_error
    async def check_pulling(
        self,
        image_name: str,
        agent_id: AgentId | None = None,
    ) -> bool:
        """Check if an image is being pulled."""
        log.debug("image pull checking", image_name=image_name)
        agent = self.runtime.get_agent(agent_id)
        return image_name in agent._active_pulls

    @rpc_function
    @collect_error
    async def check_creating(
        self,
        kernel_id: str,
        agent_id: AgentId | None = None,
    ) -> bool:
        """Check if a kernel is being created or already exists."""
        kid = KernelId(UUID(kernel_id))
        agent = self.runtime.get_agent(agent_id)
        # Check if kernel is being created OR already exists in registry
        return kid in agent._active_creates or kid in agent.kernel_registry

    @rpc_function
    @collect_error
    async def check_running(
        self,
        kernel_id: str,
        agent_id: AgentId | None = None,
    ) -> bool:
        """Check if a kernel is running."""
        kid = KernelId(UUID(kernel_id))

        # Safely get kernel from registry
        agent = self.runtime.get_agent(agent_id)
        kernel_obj = agent.kernel_registry.get(kid)

        # Check if kernel exists and is running
        if kernel_obj is None:
            return False

        return kernel_obj.state == KernelLifecycleStatus.RUNNING

    @rpc_function
    @collect_error
    async def sync_kernel_registry(
        self,
        raw_kernel_session_ids: Iterable[tuple[str, str]],
        agent_id: AgentId | None = None,
    ) -> None:
        agent = self.runtime.get_agent(agent_id)

        kernel_session_ids = [
            (KernelId(UUID(raw_kid)), SessionId(UUID(raw_sid)))
            for raw_kid, raw_sid in raw_kernel_session_ids
        ]
        for kid, sid in kernel_session_ids:
            if kid not in agent.kernel_registry and kid not in agent._active_creates:
                # produce KernelTerminatedEvent
                await agent.anycast_and_broadcast_event(
                    KernelTerminatedAnycastEvent(
                        kernel_id=kid,
                        session_id=sid,
                        reason=KernelLifecycleEventReason.ALREADY_TERMINATED,
                    ),
                    KernelTerminatedBroadcastEvent(
                        kernel_id=kid,
                        session_id=sid,
                        reason=KernelLifecycleEventReason.ALREADY_TERMINATED,
                    ),
                )

        kernel_ids = {kern_id for kern_id, sess_id in kernel_session_ids}
        unknown_kernels = [
            (kid, kernel) for kid, kernel in agent.kernel_registry.items() if kid not in kernel_ids
        ]
        for kid, kernel in unknown_kernels:
            log.info(
                "kernel unknown to manager destroyed", kernel_id=kid, session_id=kernel.session_id
            )
            await agent.inject_container_lifecycle_event(
                kid,
                kernel.session_id,
                LifecycleEvent.DESTROY,
                KernelLifecycleEventReason.NOT_FOUND_IN_MANAGER,
                suppress_events=True,
            )
        if unknown_kernels:
            log.info("kernel registry synced with manager", kernel_count=len(unknown_kernels))

    @rpc_function
    @collect_error
    async def check_and_pull(
        self,
        image_configs: Mapping[str, ImageConfig],
        agent_id: AgentId | None = None,
    ) -> dict[str, str]:
        """
        Check whether the agent has images and pull if needed.
        Delegates to agent's check_and_pull method which handles tracking.
        """
        log.debug("images checking and pulling", image_names=str(list(image_configs.keys())))
        agent = self.runtime.get_agent(agent_id)
        return await agent.check_and_pull(image_configs)

    @rpc_function.logs_own_failure
    @collect_error
    async def create_kernels(
        self,
        raw_session_id: str,
        raw_kernel_ids: Sequence[str],
        raw_configs: Sequence[dict[str, Any]],
        raw_cluster_info: dict[str, Any],
        kernel_image_refs: dict[KernelId, ImageRef],
        agent_id: AgentId | None = None,
    ) -> Any:
        cluster_info = cast(ClusterInfo, raw_cluster_info)

        async def _create_kernel(
            ownership_data: KernelOwnershipData,
            kernel_image: ImageRef,
            kernel_config: KernelCreationConfig,
        ) -> KernelCreationResult:
            with with_log_context(
                session_id=ownership_data.session_id, kernel_id=ownership_data.kernel_id
            ):
                log.debug("kernel creating", image_name=kernel_image.canonical)
                try:
                    return await agent.create_kernel(
                        ownership_data,
                        kernel_image,
                        kernel_config,
                        cluster_info,
                        throttle_sema=throttle_sema,
                    )
                except (TimeoutError, asyncio.CancelledError, ResourceError):
                    raise
                except (ImagePullTimeoutError, ImagePullFailedError) as e:
                    log.trace("kernel image pull failed", error_repr=repr(e))
                    raise
                except Exception:
                    log.exception("kernel creation failed")
                    raise

        # Failures raised by `_create_kernel` are logged in their kernel scope; this logs the rest.
        try:
            agent = self.runtime.get_agent(agent_id)
            # The agent's own: `kernel-creation-concurrency` bounds the agent, not one request.
            throttle_sema = agent.kernel_creation_sema
            session_id = SessionId(UUID(raw_session_id))
            coros = []
            for raw_kernel_id, raw_config in zip(raw_kernel_ids, raw_configs, strict=True):
                kernel_id = KernelId(UUID(raw_kernel_id))
                coros.append(
                    _create_kernel(
                        KernelOwnershipData(
                            kernel_id,
                            session_id,
                            agent.id,
                            raw_config.get("owner_user_id"),
                            raw_config.get("owner_project_id"),
                        ),
                        kernel_image_refs[kernel_id],
                        cast(KernelCreationConfig, raw_config),
                    )
                )
            results = await asyncio.gather(*coros, return_exceptions=True)
            raw_results: list[dict[str, Any]] = []
            errors: list[BaseException] = []
            failures: list[BaseException] = []
            skipped: list[dict[str, str]] = []
            for raw_kernel_id, result in zip(raw_kernel_ids, results, strict=True):
                match result:
                    case BaseException():
                        errors.append(result)
                        match result:
                            case KernelAlreadyCreated():
                                skipped.append({
                                    "id": raw_kernel_id,
                                    "creation_state": KernelCreationState.ALREADY_CREATED,
                                })
                            case KernelCreationInProgress():
                                skipped.append({
                                    "id": raw_kernel_id,
                                    "creation_state": KernelCreationState.IN_PROGRESS,
                                })
                            case _:
                                failures.append(result)
                    case _:
                        raw_results.append({
                            "id": str(result["id"]),
                            "kernel_host": result["kernel_host"],
                            "repl_in_port": result["repl_in_port"],
                            "repl_out_port": result["repl_out_port"],
                            "stdin_port": result["stdin_port"],  # legacy
                            "stdout_port": result["stdout_port"],  # legacy
                            "service_ports": result["service_ports"],
                            "container_id": result["container_id"],
                            "resource_spec": result["resource_spec"],
                            "attached_devices": result["attached_devices"],
                            "agent_addr": result["agent_addr"],
                            "scaling_group": result["scaling_group"],
                        })
        except (TimeoutError, asyncio.CancelledError):
            raise
        except Exception:
            log.exception("rpc handler failed")
            raise
        if errors and cluster_info.get("report_kernel_creation_states"):
            if not failures:
                return raw_results + skipped
            errors = failures
        if errors:
            # Raise up the first error. The manager tells a creation in progress apart by
            # its name, so kernels that are all being created answer with one of them.
            if len(errors) == 1 or all(isinstance(e, KernelCreationInProgress) for e in errors):
                raise errors[0]
            raise aiotools.TaskGroupError("agent.create_kernels() failed", errors)
        return raw_results

    @rpc_function
    @collect_error
    async def destroy_kernel(
        self,
        kernel_id: str,
        session_id: str,
        reason: KernelLifecycleEventReason | None = None,
        suppress_events: bool = False,
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        loop = asyncio.get_running_loop()
        done = loop.create_future()
        agent = self.runtime.get_agent(agent_id)
        await agent.inject_container_lifecycle_event(
            KernelId(UUID(kernel_id)),
            SessionId(UUID(session_id)),
            LifecycleEvent.DESTROY,
            reason or KernelLifecycleEventReason.USER_REQUESTED,
            done_future=done,
            suppress_events=suppress_events,
        )
        return cast(dict[str, Any], await done)

    @rpc_function
    @collect_error
    async def interrupt_kernel(
        self,
        kernel_id: str,
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        agent = self.runtime.get_agent(agent_id)
        return await agent.interrupt_kernel(KernelId(UUID(kernel_id)))

    @rpc_function_v2
    @collect_error
    async def get_completions(
        self,
        kernel_id: str,
        text: str,
        opts: dict[str, Any],
        agent_id: AgentId | None = None,
    ) -> CodeCompletionResp:
        agent = self.runtime.get_agent(agent_id)
        return await agent.get_completions(KernelId(UUID(kernel_id)), text, opts)

    @rpc_function
    @collect_error
    async def get_logs(
        self,
        kernel_id: str,
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        agent = self.runtime.get_agent(agent_id)
        return await agent.get_logs(KernelId(UUID(kernel_id)))

    @rpc_function
    @collect_error
    async def restart_kernel(
        self,
        session_id: str,
        kernel_id: str,
        kernel_image: ImageRef,
        updated_config: dict[str, Any],
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        agent = self.runtime.get_agent(agent_id)
        return await agent.restart_kernel(
            KernelOwnershipData(
                KernelId(UUID(kernel_id)),
                SessionId(UUID(session_id)),
                agent.id,
            ),
            kernel_image,
            cast(KernelCreationConfig, updated_config),
        )

    @rpc_function
    @collect_error
    async def execute(
        self,
        session_id: str,
        kernel_id: str,
        api_version: int,
        run_id: str,
        mode: Literal["query", "batch", "continue", "input"],
        code: str,
        opts: dict[str, Any],
        flush_timeout: float,
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        if mode != "continue":
            log.trace("code executing", run_id=run_id, execution_mode=mode)
        agent = self.runtime.get_agent(agent_id)
        return await agent.execute(
            SessionId(UUID(session_id)),
            KernelId(UUID(kernel_id)),
            run_id,
            mode,
            code,
            opts=opts,
            api_version=api_version,
            flush_timeout=flush_timeout,
        )

    @rpc_function
    @collect_error
    async def trigger_batch_execution(
        self,
        session_id: str,
        kernel_id: str,
        code: str,
        timeout_seconds: float | None,
        agent_id: AgentId | None = None,
    ) -> None:
        log.trace("batch execution triggering", timeout_sec=timeout_seconds)
        agent = self.runtime.get_agent(agent_id)
        await agent.create_batch_execution_task(
            SessionId(UUID(session_id)), KernelId(UUID(kernel_id)), code, timeout_seconds
        )

    @rpc_function
    @collect_error
    async def start_service(
        self,
        kernel_id: str,
        service: str,
        opts: dict[str, Any],
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        log.trace("service starting", service_name=service)
        agent = self.runtime.get_agent(agent_id)
        return await agent.start_service(KernelId(UUID(kernel_id)), service, opts)

    @rpc_function
    @collect_error
    async def get_commit_status(
        self,
        kernel_id: str,
        subdir: str,
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        agent = self.runtime.get_agent(agent_id)
        status: CommitStatus = await agent.get_commit_status(
            KernelId(UUID(kernel_id)),
            subdir,
        )
        return {
            "kernel": kernel_id,
            "status": status.value,
        }

    @rpc_function
    @collect_error
    async def commit(
        self,
        kernel_id: str,
        subdir: str,
        *,
        canonical: str | None = None,
        filename: str | None = None,
        extra_labels: dict[str, str] | None = None,
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        if extra_labels is None:
            extra_labels = {}
        log.trace("kernel commit starting")
        agent = self.runtime.get_agent(agent_id)
        bgtask_mgr = agent.background_task_manager

        async def _commit(reporter: ProgressReporter) -> None:
            await agent.commit(
                reporter,
                KernelId(UUID(kernel_id)),
                subdir,
                canonical=canonical,
                filename=filename,
                extra_labels=extra_labels,
            )

        task_id = await bgtask_mgr.start(_commit)
        return {
            "bgtask_id": str(task_id),
            "kernel": kernel_id,
            "path": str(Path(subdir, filename)) if filename else None,
        }

    @rpc_function
    @collect_error
    async def push_image(
        self,
        image_ref: ImageRef,
        registry_conf: ImageRegistry,
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        log.trace("image push starting", image_name=image_ref.canonical)
        agent = self.runtime.get_agent(agent_id)
        bgtask_mgr = agent.background_task_manager

        image_push_timeout = self.local_config.api.push_timeout

        async def _push_image(_reporter: ProgressReporter) -> None:
            await agent.push_image(
                image_ref,
                registry_conf,
                timeout_seconds=image_push_timeout,
            )

        task_id = await bgtask_mgr.start(_push_image)
        return {
            "bgtask_id": str(task_id),
            "canonical": image_ref.canonical,
        }

    @rpc_function_v2
    @collect_error
    async def purge_images(
        self,
        image_canonicals: list[str],
        force: bool,
        noprune: bool,
        agent_id: AgentId | None = None,
    ) -> PurgeImagesResp:
        log.trace(
            "images purging",
            image_count=len(image_canonicals),
            force=force,
            noprune=noprune,
        )
        agent = self.runtime.get_agent(agent_id)
        return await agent.purge_images(
            PurgeImagesReq(images=image_canonicals, force=force, noprune=noprune)
        )

    @rpc_function
    @collect_error
    async def get_local_config(self, agent_id: AgentId | None = None) -> Mapping[str, Any]:
        report_path: Path | None = self.local_config.agent_common.abuse_report_path
        return {
            "agent": {
                "abuse-report-path": str(report_path) if report_path is not None else "",
            },
            "watcher": getattr(self, "_watcher_config", {}),
        }

    @rpc_function
    @collect_error
    async def shutdown_service(
        self,
        kernel_id: str,
        service: str,
        agent_id: AgentId | None = None,
    ) -> None:
        log.trace("service shutting down", service_name=service)
        agent = self.runtime.get_agent(agent_id)
        return await agent.shutdown_service(KernelId(UUID(kernel_id)), service)

    @rpc_function
    @collect_error
    async def upload_file(
        self,
        kernel_id: str,
        filename: str,
        filedata: bytes,
        agent_id: AgentId | None = None,
    ) -> None:
        agent = self.runtime.get_agent(agent_id)
        await agent.accept_file(KernelId(UUID(kernel_id)), filename, filedata)

    @rpc_function
    @collect_error
    async def download_file(
        self,
        kernel_id: str,
        filepath: str,
        agent_id: AgentId | None = None,
    ) -> bytes:
        agent = self.runtime.get_agent(agent_id)
        return await agent.download_file(KernelId(UUID(kernel_id)), filepath)

    @rpc_function
    @collect_error
    async def download_single(
        self,
        kernel_id: str,
        filepath: str,
        agent_id: AgentId | None = None,
    ) -> bytes:
        agent = self.runtime.get_agent(agent_id)
        return await agent.download_single(KernelId(UUID(kernel_id)), filepath)

    @rpc_function
    @collect_error
    async def list_files(
        self,
        kernel_id: str,
        path: str,
        agent_id: AgentId | None = None,
    ) -> dict[str, Any]:
        agent = self.runtime.get_agent(agent_id)
        return await agent.list_files(KernelId(UUID(kernel_id)), path)

    @rpc_function
    @collect_error
    async def shutdown_agent(
        self, terminate_kernels: bool, agent_id: AgentId | None = None
    ) -> None:
        # TODO: implement
        pass

    @rpc_function
    @collect_error
    async def create_local_network(
        self,
        network_name: str,
        agent_id: AgentId | None = None,
    ) -> None:
        log.debug("local network creating", network_name=network_name)
        agent = self.runtime.get_agent(agent_id)
        return await agent.create_local_network(network_name)

    @rpc_function
    @collect_error
    async def destroy_local_network(
        self,
        network_name: str,
        agent_id: AgentId | None = None,
    ) -> None:
        log.debug("local network destroying", network_name=network_name)
        agent = self.runtime.get_agent(agent_id)
        return await agent.destroy_local_network(network_name)

    @rpc_function
    @collect_error
    async def reset_agent(self, agent_id: AgentId | None = None) -> None:
        agent = self.runtime.get_agent(agent_id)
        kernel_ids = tuple(agent.kernel_registry.keys())
        tasks = []
        for kernel_id in kernel_ids:
            try:
                task = asyncio.ensure_future(
                    agent.destroy_kernel(kernel_id, ContainerId("agent-reset"))
                )
                tasks.append(task)
            except Exception:
                await self.error_monitor.capture_exception()
                log.exception("kernel destroy on agent reset failed", kernel_id=kernel_id)
        await asyncio.gather(*tasks)

    @rpc_function
    @collect_error
    async def assign_port(self, agent_id: AgentId | None = None) -> int:
        agent = self.runtime.get_agent(agent_id)
        # RPC path bypasses cooldown: callers (e.g. manager scheduler)
        # use this for ad-hoc/emergency allocation outside the normal
        # container creation flow.
        return agent.port_pool.acquire(respect_cooldown=False)

    @rpc_function
    @collect_error
    async def release_port(self, port_no: int, agent_id: AgentId | None = None) -> None:
        log.debug("port releasing", port_number=port_no)
        agent = self.runtime.get_agent(agent_id)
        agent.port_pool.release(port_no)

    @rpc_function
    @collect_error
    async def scan_gpu_alloc_map(self, agent_id: AgentId | None = None) -> Mapping[str, Any]:
        agent = self.runtime.get_agent(agent_id)
        scratch_root = agent.local_config.container.scratch_root
        result = await scan_gpu_alloc_map(
            list(agent.kernel_registry.keys()),
            scratch_root,
            collect_device_capacities(agent.computers),
        )
        return {k: str(v) for k, v in result.items()}


@aiotools.server_context
async def server_main_logwrapper(
    loop: asyncio.AbstractEventLoop,
    pidx: int,
    _args: Sequence[Any],
) -> AsyncGenerator[None, signal.Signals]:
    setproctitle(f"backend.ai: agent worker-{pidx}")
    local_cfg: AgentUnifiedConfig = _args[0]
    log_endpoint = _args[1]
    child_statuses: Sequence[ChildStatus] = _args[2]
    child_status = child_statuses[pidx]
    child_status.publish_pid()
    enable_crash_dump(local_cfg.agent_common.var_base_path / _CRASH_DUMP_DIR_NAME, f"worker-{pidx}")
    logger = Logger(
        local_cfg.logging,
        is_master=False,
        log_endpoint=log_endpoint,
        msgpack_options={
            "pack_opts": msgpack.DEFAULT_PACK_OPTS,
            "unpack_opts": msgpack.DEFAULT_UNPACK_OPTS,
        },
    )
    try:
        with logger:
            async with server_main(loop, pidx, _args):
                yield
            child_status.mark_clean_shutdown()
    except Exception:
        traceback.print_exc(file=sys.stderr)


def _build_agent_health_response(connectivity: ConnectivityCheckResponse) -> web.Response:
    """Detail /health — always 200; informational tier failures reported as
    DEGRADED in the body but not surfaced via HTTP status."""
    response = HealthResponse(
        status=HealthStatus.OK if connectivity.overall_healthy else HealthStatus.DEGRADED,
        component="agent",
        connectivity=connectivity,
    )
    return web.json_response(response.model_dump(mode="json"))


def _build_agent_probe_response(connectivity: ConnectivityCheckResponse) -> web.Response:
    """/livez, /readyz — 503 when any gating check fails so K8s probes trip."""
    is_healthy = connectivity.overall_healthy
    response = HealthResponse(
        status=HealthStatus.OK if is_healthy else HealthStatus.ERROR,
        component="agent",
        connectivity=connectivity,
    )
    return web.json_response(
        response.model_dump(mode="json"),
        status=HTTPStatus.OK if is_healthy else HTTPStatus.SERVICE_UNAVAILABLE,
    )


async def check_health(request: web.Request) -> web.Response:
    """Aggregated health (union of liveness and readiness)."""
    request["do_not_print_access_log"] = True
    health_probe: HealthProbe = request.app["health_probe"]
    connectivity = await health_probe.get_connectivity_status()
    return _build_agent_health_response(connectivity)


async def check_livez(request: web.Request) -> web.Response:
    """Liveness probe — only liveness-registered checkers."""
    request["do_not_print_access_log"] = True
    health_probe: HealthProbe = request.app["health_probe"]
    connectivity = await health_probe.get_liveness_status()
    return _build_agent_probe_response(connectivity)


async def check_readyz(request: web.Request) -> web.Response:
    """Readiness probe — only readiness-registered checkers."""
    request["do_not_print_access_log"] = True
    health_probe: HealthProbe = request.app["health_probe"]
    connectivity = await health_probe.get_readiness_status()
    return _build_agent_probe_response(connectivity)


def build_singleprocess_prometheus_metrics_handler(
    metric_registry: CommonMetricRegistry,
) -> Handler:
    async def prometheus_metrics_handler(_request: web.Request) -> web.Response:
        """
        Returns the Prometheus metrics from the process-local registry.

        The agent runs a single worker and must NOT use the multiprocess
        exposition: gauge series stored in multiprocess mmap files cannot be
        removed individually, so terminated kernels' utilization metrics
        would be exported forever.
        """
        metrics = metric_registry.to_prometheus_singleprocess()
        return web.Response(text=metrics, content_type="text/plain")

    return prometheus_metrics_handler


def build_root_server() -> web.Application:
    metric_registry = CommonMetricRegistry.instance()
    app = web.Application(
        middlewares=[
            build_api_metric_middleware(metric_registry.api),
        ],
    )
    cors = aiohttp_cors.setup(
        app,
        defaults={
            "*": aiohttp_cors.ResourceOptions(
                allow_credentials=False, expose_headers="*", allow_headers="*"
            ),
        },
    )
    cors.add(app.router.add_route("GET", r"/health", check_health))
    cors.add(app.router.add_route("GET", r"/livez", check_livez))
    cors.add(app.router.add_route("GET", r"/readyz", check_readyz))
    cors.add(
        app.router.add_route(
            "GET", r"/metrics", build_singleprocess_prometheus_metrics_handler(metric_registry)
        )
    )
    return app


@asynccontextmanager
async def aiomonitor_ctx(
    local_config: AgentUnifiedConfig,
    pidx: int,
) -> AsyncGenerator[aiomonitor.Monitor]:
    """
    Starts aiomonitor.
    """
    # Port is set by config where the defaults are:
    # termui_port = 38200 + pidx
    # webui_port = 39200 + pidx
    loop = asyncio.get_running_loop()
    monitor = aiomonitor.Monitor(
        loop,
        termui_port=local_config.agent_common.aiomonitor_termui_port + pidx,
        webui_port=local_config.agent_common.aiomonitor_webui_port + pidx,
        console_enabled=False,
        hook_task_factory=local_config.debug.enhanced_aiomonitor_task_info,
    )
    Profiler(
        pyroscope_args=PyroscopeArgs(
            enabled=local_config.pyroscope.enabled,
            application_name=local_config.pyroscope.app_name,
            server_address=local_config.pyroscope.server_addr,
            sample_rate=local_config.pyroscope.sample_rate,
        )
    )

    monitor.prompt = "monitor (agent) >>> "
    monitor.console_locals["local_config"] = local_config
    aiomon_started = False
    try:
        monitor.start()
        aiomon_started = True
    except Exception as e:
        log.warning("aiomonitor start failed, continuing without it", exc_info=e)
    try:
        yield monitor
    finally:
        if aiomon_started:
            monitor.close()


@asynccontextmanager
async def etcd_ctx(local_config: AgentUnifiedConfig) -> AsyncGenerator[AsyncEtcd]:
    scope_prefix_map = {
        ConfigScopes.GLOBAL: "",
        ConfigScopes.SGROUP: f"sgroup/{local_config.agent.legacy_sgroup_name()}",
        ConfigScopes.NODE: f"nodes/agents/{local_config.agent.defaulted_id}",
    }
    async with AsyncEtcd.create_from_config(
        local_config.etcd.to_dataclass(), scope_prefix_map
    ) as etcd:
        yield etcd


async def prepare_krunner_volumes(local_config: AgentUnifiedConfig) -> None:
    log.info("kernel runner environments preparing")
    agent_discovery = get_agent_discovery(local_config.agent_common.backend)
    krunner_volumes = await agent_discovery.prepare_krunner_env(
        local_config.model_dump(by_alias=True)
    )
    # TODO: merge k8s branch: nfs_mount_path = local_config['baistatic']['mounted-at']
    log.info("kernel runner environments prepared", distro_names=str([*krunner_volumes.keys()]))
    local_config.update(container_update={"krunner_volumes": krunner_volumes})


async def auto_detect_agent_identity(local_config: AgentUnifiedConfig) -> None:
    # Update agent id and instance type if not set
    agent_updates = {}
    if not local_config.agent_default.id:
        agent_updates["id"] = await identity.get_instance_id()
    if not local_config.agent_common.instance_type:
        agent_updates["instance_type"] = await identity.get_instance_type()
    local_config.update(agent_update=agent_updates)


async def auto_detect_agent_network(
    local_config: AgentUnifiedConfig,
    etcd: AsyncEtcd,
) -> None:
    rpc_addr = local_config.agent_common.rpc_listen_addr
    if not rpc_addr.host:
        _subnet_hint = await etcd.get("config/network/subnet/agent")
        subnet_hint = None
        if _subnet_hint is not None:
            subnet_hint = ip_network(_subnet_hint)
        log.debug("agent host auto-detecting")
        new_rpc_addr = HostPortPair(
            await identity.get_instance_ip(subnet_hint),
            rpc_addr.port,
        )
        local_config.update(agent_update={"rpc_listen_addr": new_rpc_addr})
    # Handle container bind-host configuration
    if not local_config.container.bind_host:
        log.debug("container bind host auto-detecting")
        bind_host = await get_subnet_ip(
            etcd,
            "container",
            fallback_addr=local_config.agent_common.rpc_listen_addr.host,
        )
        local_config.update(container_update={"bind_host": bind_host})
    log.info(
        "agent network detected",
        agent_host=str(local_config.agent_common.rpc_listen_addr.host),
        container_bind_host=str(local_config.container.bind_host),
    )
    # Update region if not set
    if not local_config.agent_common.region:
        region = await identity.get_instance_region()
        local_config.update(agent_update={"region": region})
    log.info(
        "agent node identified",
        node_id=local_config.agent_default.id,  # defaults to instance id
        instance_type=local_config.agent_common.instance_type,
        agent_host=str(rpc_addr.host),
    )


@asynccontextmanager
async def agent_server_ctx(
    local_config: AgentUnifiedConfig, etcd: AsyncEtcd
) -> AsyncGenerator[AgentRPCServer]:
    agent_server = await AgentRPCServer.new(
        etcd,
        local_config,
        skip_detect_manager=local_config.agent_common.skip_manager_detection,
    )
    app = build_root_server()
    app["health_probe"] = agent_server.health_probe
    if local_config.otel.enabled:
        app.middlewares.insert(0, build_otel_server_middleware())
    runner = web.AppRunner(app)
    await runner.setup()
    internal_addr = local_config.agent_common.internal_addr.to_legacy()
    ssl_ctx = None

    if local_config.agent_common.ssl_enabled:
        ssl_ctx = ssl.create_default_context(ssl.Purpose.CLIENT_AUTH)
        ssl_ctx.load_cert_chain(
            str(local_config.agent_common.ssl_cert),
            str(local_config.agent_common.ssl_key),
        )
    site = web.TCPSite(
        runner,
        str(internal_addr.host),
        internal_addr.port,
        backlog=1024,
        reuse_port=True,
        ssl_context=ssl_ctx,
    )
    await site.start()
    log.info("http server started", internal_addr=str(internal_addr))
    async with agent_server:
        # Announce only once RPC and HTTP both serve; withdraw on any exit, a failed start included.
        try:
            await agent_server.start_serving()
            yield agent_server
        finally:
            await agent_server.stop_serving()


@asynccontextmanager
async def service_discovery_ctx(
    etcd: AsyncEtcd,
    agent_server: AgentRPCServer,
) -> AsyncGenerator[None]:
    local_config = agent_server.local_config
    announce_internal_addr = local_config.agent_common.announce_internal_addr.to_legacy()
    sd_type = ServiceDiscoveryType(local_config.service_discovery.type)
    service_discovery: ServiceDiscovery
    match sd_type:
        case ServiceDiscoveryType.ETCD:
            service_discovery = ETCDServiceDiscovery(ETCDServiceDiscoveryArgs(etcd))
        case ServiceDiscoveryType.REDIS:
            await agent_server.read_agent_config()
            if not local_config.redis:
                raise ConfigurationError({"server_main": "Redis runtime configuration is missing."})
            valkey_profile_target = local_config.redis.to_valkey_profile_target()
            live_valkey_target = valkey_profile_target.profile_target(RedisRole.LIVE)
            service_discovery = await RedisServiceDiscovery.create(
                args=RedisServiceDiscoveryArgs(
                    valkey_target=live_valkey_target,
                    sentinel_monitor=agent_server.sentinel_monitors.monitor_for(live_valkey_target),
                )
            )
    sd_loop = ServiceDiscoveryLoop(
        sd_type,
        service_discovery,
        ServiceMetadata.for_endpoint(
            display_name=f"agent-{local_config.agent_default.defaulted_id}",  # defaults to instance id
            service_group="agent",
            version=VERSION,
            endpoint=ServiceEndpoint(
                address=str(announce_internal_addr),
                port=announce_internal_addr.port,
                protocol="http",
                prometheus_address=str(announce_internal_addr),
            ),
        ),
    )
    if local_config.otel.enabled:
        meta = sd_loop.metadata
        otel_spec = OpenTelemetrySpec(
            service_name=meta.service_group,
            service_version=meta.version,
            log_level=local_config.otel.log_level,
            endpoint=local_config.otel.endpoint,
            service_instance_id=meta.id,
            service_instance_name=meta.display_name,
            max_queue_size=local_config.otel.max_queue_size,
            max_export_batch_size=local_config.otel.max_export_batch_size,
        )
        LegacyOtelLogging(otel_spec).attach()
        apply_otel_tracer(otel_spec)
        StructuredOtelLogging(otel_spec).attach(local_config.logging.pkg_ns.keys())

    # Start event-based SD publishing if config has service_group set
    sd_config = local_config.service_discovery
    sd_event_publisher: ServiceDiscoveryEventPublisher | None = None
    if sd_config.service_group:
        from datetime import UTC, datetime

        default_agent = agent_server.runtime.get_agent(None)
        sd_event_publisher = ServiceDiscoveryEventPublisher(
            event_producer=default_agent.event_producer,
            config=sd_config,
            component_version=VERSION,
            startup_time=datetime.now(tz=UTC),
        )
        await sd_event_publisher.start()

    try:
        yield
    finally:
        if sd_event_publisher is not None:
            await sd_event_publisher.stop()
        sd_loop.close()


@aiotools.server_context
async def server_main(
    loop: asyncio.AbstractEventLoop,
    pidx: int,
    _args: Sequence[Any],
) -> AsyncGenerator[None, signal.Signals]:
    local_config: AgentUnifiedConfig = _args[0]
    loop.set_debug(local_config.debug.asyncio)
    agent_server: AgentRPCServer | None = None
    agent_init_stack = AsyncExitStack()
    init_error: Exception | None = None
    await agent_init_stack.__aenter__()
    try:
        monitor = await agent_init_stack.enter_async_context(aiomonitor_ctx(local_config, pidx))
        await prepare_krunner_volumes(local_config)
        await auto_detect_agent_identity(local_config)

        # etcd's scope-prefix map depends on the auto-detected identity info.
        etcd = await agent_init_stack.enter_async_context(etcd_ctx(local_config))
        await auto_detect_agent_network(local_config, etcd)
        plugins = await etcd.get_prefix_dict("config/plugins/accelerator")
        local_config.overwrite(plugins=plugins)

        # Start RPC server.
        agent_server = await agent_init_stack.enter_async_context(
            agent_server_ctx(local_config, etcd)
        )
        monitor.console_locals["agent_server"] = agent_server

        await agent_init_stack.enter_async_context(service_discovery_ctx(etcd, agent_server))
        log.info("agent service started")
    except Exception as e:
        log.exception("agent initialization failed, shutting down")
        loop.call_later(0.2, os.kill, 0, signal.SIGINT)
        init_error = e

    # Run!
    stop_signal = signal.SIGTERM  # default termination signal
    try:
        stop_signal = yield
    finally:
        log.info("agent service shutting down")
        if agent_server is not None:
            agent_server.mark_stop_signal(stop_signal)
        await agent_init_stack.__aexit__(None, None, None)
    if init_error is not None:
        raise init_error


_PID_FILE_LOCK_ATTEMPTS: Final = 5


def _is_same_file(handle: IO[str], path: Path) -> bool:
    try:
        on_disk = path.stat()
    except FileNotFoundError:
        return False
    opened = os.fstat(handle.fileno())
    return (opened.st_dev, opened.st_ino) == (on_disk.st_dev, on_disk.st_ino)


def _write_pid(handle: IO[str]) -> None:
    handle.seek(0)
    handle.truncate()
    handle.write(str(os.getpid()))
    handle.flush()


def _hold_pid_file(pid_file: Path) -> IO[str] | None:
    """Write the pid under an exclusive `flock`, held until the returned handle is closed.

    Returns None without locking for /dev/null, non-regular paths, or a filesystem without flock.
    """
    resolved = pid_file.resolve()
    if resolved == Path(os.devnull).resolve() or (resolved.exists() and not resolved.is_file()):
        return None
    for _ in range(_PID_FILE_LOCK_ATTEMPTS):
        handle = pid_file.open("a+")
        try:
            fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError as e:
            if e.errno in (errno.EWOULDBLOCK, errno.EAGAIN):
                handle.close()
                raise AgentAlreadyRunningError(
                    f"another agent process already holds {pid_file}"
                ) from e
            # The filesystem cannot lock it (ENOLCK, EOPNOTSUPP on NFS/FUSE): run unlocked.
            # Printed: this runs in `main()` before the logger is configured.
            print(
                f"Warning: pid file {pid_file} cannot be locked"
                f" ({errno.errorcode.get(e.errno or 0, str(e.errno))});"
                " running without the single-instance guard",
                file=sys.stderr,
            )
            _write_pid(handle)
            handle.close()
            return None
        if not _is_same_file(handle, pid_file):
            # The holder unlinked the file we opened; the lock we got is on an orphaned inode.
            handle.close()
            continue
        _write_pid(handle)
        return handle
    raise AgentAlreadyRunningError(f"{pid_file} kept being replaced while locking it")


@click.group(invoke_without_command=True)
@click.option(
    "-f",
    "--config-path",
    "--config",
    type=click.Path(exists=True, dir_okay=False, path_type=Path),
    default=None,
    help="The config file path. (default: ./agent.toml and /etc/backend.ai/agent.toml)",
)
@click.option(
    "--debug",
    is_flag=True,
    help="A shortcut to set `--log-level=DEBUG`",
)
@click.option(
    "--log-level",
    type=click.Choice([*LogLevel], case_sensitive=False),
    default=LogLevel.NOTSET,
    help="Set the logging verbosity level",
)
@click.pass_context
def main(
    cli_ctx: click.Context,
    config_path: Path | None,
    debug: bool,
    log_level: LogLevel,
) -> int:
    """Start the agent service as a foreground process."""
    force_threaded_dns_resolver()
    if debug:
        log_level = LogLevel.DEBUG

    # Determine where to read configuration.
    try:
        raw_cfg, _cfg_src_path = config.read_from_file(config_path, "agent")
    except config.ConfigurationError as e:
        print(
            "ConfigurationError: Could not read or validate the storage-proxy local config:",
            file=sys.stderr,
        )
        print(pformat(e.invalid_data), file=sys.stderr)
        raise click.Abort() from e

    # Override the read config with environment variables (for legacy).
    config.override_with_env(raw_cfg, ("etcd", "namespace"), "BACKEND_NAMESPACE")
    config.override_with_env(raw_cfg, ("etcd", "addr"), "BACKEND_ETCD_ADDR")
    config.override_with_env(raw_cfg, ("etcd", "user"), "BACKEND_ETCD_USER")
    config.override_with_env(raw_cfg, ("etcd", "password"), "BACKEND_ETCD_PASSWORD")
    config.override_with_env(
        raw_cfg, ("agent", "rpc-listen-addr", "host"), "BACKEND_AGENT_HOST_OVERRIDE"
    )
    config.override_with_env(raw_cfg, ("agent", "rpc-listen-addr", "port"), "BACKEND_AGENT_PORT")
    config.override_with_env(raw_cfg, ("agent", "pid-file"), "BACKEND_PID_FILE")
    config.override_with_env(raw_cfg, ("container", "port-range"), "BACKEND_CONTAINER_PORT_RANGE")
    config.override_with_env(raw_cfg, ("container", "bind-host"), "BACKEND_BIND_HOST_OVERRIDE")
    config.override_with_env(raw_cfg, ("container", "sandbox-type"), "BACKEND_SANDBOX_TYPE")
    config.override_with_env(raw_cfg, ("container", "scratch-root"), "BACKEND_SCRATCH_ROOT")

    # Validate and fill configurations
    # (allow_extra will make configs to be forward-copmatible)
    try:
        is_invoked_subcommand = cli_ctx.invoked_subcommand is not None
        server_config = AgentUnifiedConfig.model_validate(
            raw_cfg,
            context=AgentConfigValidationContext(
                debug=log_level == LogLevel.DEBUG,
                log_level=log_level,
                is_invoked_subcommand=is_invoked_subcommand,
            ),
        )

        if server_config.debug.enabled:
            print("== Agent configuration ==")
            pprint(server_config.model_dump(by_alias=True))
    except BackendAISchemaValidationFailed as e:
        print(
            "ConfigurationError: Agent local config failed validation checks:",
            file=sys.stderr,
        )
        print(e, file=sys.stderr)
        raise click.Abort() from e
    except Exception as e:
        print(
            "ConfigurationError: Parsing agent local config failed for an unknown reason:",
            file=sys.stderr,
        )
        print(str(e), file=sys.stderr)
        raise click.Abort() from e

    if not is_invoked_subcommand:
        try:
            # Forked workers inherit the lock fd, so the lock lives until they all exit too.
            pid_lock = _hold_pid_file(server_config.agent_common.pid_file)
        except AgentAlreadyRunningError as e:
            print(f"AgentAlreadyRunningError: {e}", file=sys.stderr)
            raise click.Abort() from e
        image_commit_path = server_config.agent_common.image_commit_path
        image_commit_path.mkdir(parents=True, exist_ok=True)
        ipc_base_path = server_config.agent_common.ipc_base_path
        log_sockpath = ipc_base_path / f"agent-logger-{os.getpid()}.sock"
        log_sockpath.parent.mkdir(parents=True, exist_ok=True)
        log_endpoint = f"ipc://{log_sockpath}"
        try:
            logger = Logger(
                server_config.logging,
                is_master=True,
                log_endpoint=log_endpoint,
                msgpack_options={
                    "pack_opts": msgpack.DEFAULT_PACK_OPTS,
                    "unpack_opts": msgpack.DEFAULT_UNPACK_OPTS,
                },
            )
            with logger:
                ns = server_config.etcd.namespace
                setproctitle(f"backend.ai: agent {ns}")
                enable_crash_dump(
                    server_config.agent_common.var_base_path / _CRASH_DUMP_DIR_NAME,
                    "supervisor",
                )
                log.info("agent starting", version=VERSION, runtime=utils.env_info())
                load_configured_wheelhouse(server_config.wheelhouse)

                # Built here rather than at module scope: these allocate shared memory
                # and a semaphore, which no other `ag` subcommand has any use for.
                child_statuses = tuple(ChildStatus() for _ in range(_NUM_WORKERS))
                child_exit_monitor = ChildExitMonitor(child_statuses)

                log_config = logging.getLogger("ai.backend.agent.config")
                if log_level == LogLevel.DEBUG:
                    log_config.debug("debug mode enabled.")
                runner: Callable[..., Any]
                match server_config.agent_common.event_loop:
                    case EventLoopType.UVLOOP:
                        import uvloop

                        runner = uvloop.run
                        log.info("event loop backend selected", event_loop_type="uvloop")
                    case EventLoopType.ASYNCIO:
                        runner = asyncio.run
                aiotools.start_server(
                    server_main_logwrapper,
                    main_ctxmgr=child_exit_monitor.main_context(),
                    num_workers=_NUM_WORKERS,
                    args=(server_config, log_endpoint, child_statuses),
                    wait_timeout=5.0,
                    runner=runner,
                )
                log.info("agent exited")
                child_exit_monitor.raise_system_exit()
        finally:
            if server_config.agent_common.pid_file.is_file():
                # check is_file() to prevent deleting /dev/null!
                server_config.agent_common.pid_file.unlink()
            if pid_lock is not None:
                # Released after the unlink so that no successor's pid file gets removed.
                pid_lock.close()
    else:
        # Click is going to invoke a subcommand.
        pass
    return 0


if __name__ == "__main__":
    sys.exit(main())
