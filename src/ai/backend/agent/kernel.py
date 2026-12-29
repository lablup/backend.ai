from __future__ import annotations

import asyncio
import codecs
import functools
import io
import json
import logging
import math
import os
import re
import secrets
import time
from abc import ABCMeta, abstractmethod
from collections import OrderedDict, UserDict
from collections.abc import (
    Iterator,
    Mapping,
    MutableMapping,
    Sequence,
)
from dataclasses import dataclass
from importlib.resources import files
from typing import (
    Any,
    Literal,
    NoReturn,
    NotRequired,
    TypedDict,
    cast,
    overload,
    override,
)

import zmq
import zmq.asyncio
from async_timeout import timeout

from ai.backend.agent.errors.kernel import (
    KernelRunnerInvalidReplyError,
    KernelRunnerReplyTimeoutError,
)
from ai.backend.common import msgpack
from ai.backend.common.asyncio import cancel_task, current_loop
from ai.backend.common.docker import ImageRef
from ai.backend.common.dto.agent.response import (
    CodeCompletionResp,
    CodeCompletionResult,
)
from ai.backend.common.enum_extension import StringSetFlag
from ai.backend.common.events.dispatcher import (
    EventProducer,
)
from ai.backend.common.events.event_types.kernel.types import (
    KernelLifecycleEventReason,
)
from ai.backend.common.json import load_json
from ai.backend.common.types import (
    AgentId,
    CommitStatus,
    ContainerId,
    KernelId,
    ServicePort,
    SessionId,
    SessionTypes,
    aobject,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.plugin.entrypoint import scan_entrypoints

from .defs import KRUNNER_ENTRYPOINT_GROUP
from .errors import (
    InvalidArgumentError,
    InvalidSocket,
    KernelRunnerNotInitializedError,
    OutputQueueMismatchError,
    OutputQueueNotInitializedError,
    RunIdNotSetError,
    UnsupportedBaseDistroError,
)
from .resources import KernelResourceSpec
from .types import AgentEventData, KernelLifecycleStatus, KernelOwnershipData

__all__ = ["KernelOwnershipData"]

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

# Must exceed the launch timeout that ai.backend.kernel.base grants a service port, which cannot
# be imported here because that package runs inside the container.
SERVICE_START_REPLY_TIMEOUT_SEC = 35.0

#: How long one request to the kernel runner may wait for its reply. Every wait needs a bound:
#: `create_kernel` retries status-then-apps under one shared `stop_after_delay` budget.
KERNEL_REPLY_TIMEOUT_SEC = 10.0

# msg types visible to the API client.
# (excluding control signals such as 'finished' and 'waiting-input'
# since they are passed as separate status field.)
ConsoleItemType = Literal[
    "stdout",
    "stderr",
    "media",
    "html",
    "log",
    "completion",
]
outgoing_msg_types: frozenset[ConsoleItemType] = frozenset([
    "stdout",
    "stderr",
    "media",
    "html",
    "log",
    "completion",
])
ResultType = (
    ConsoleItemType
    | Literal[
        "continued",
        "clean-finished",
        "build-finished",
        "finished",
        "exec-timeout",
        "waiting-input",
    ]
)


class ClientFeatures(StringSetFlag):
    INPUT = "input"
    CONTINUATION = "continuation"


# TODO: use Python 3.7 contextvars for per-client feature selection
default_client_features = frozenset({
    ClientFeatures.INPUT.value,
    ClientFeatures.CONTINUATION.value,
})
default_api_version = 4
RUN_ID_FOR_BATCH_JOB = "batch-job"  # TODO: Deprecate usage of run-id


def _dump_json_bytes(obj: Any) -> bytes:
    return json.dumps(obj).encode("utf-8")


class RunEvent(Exception):
    data: Any

    def __init__(self, data: Any = None) -> None:
        super().__init__()
        self.data = data


class InputRequestPending(RunEvent):
    pass


class CleanFinished(RunEvent):
    pass


class BuildFinished(RunEvent):
    pass


class RunFinished(RunEvent):
    pass


class ExecTimeout(RunEvent):
    pass


@dataclass
class ResultRecord:
    msg_type: ResultType
    data: str | None = None


class NextResult(TypedDict):
    runId: str | None
    status: ResultType
    exitCode: int | None
    options: Mapping[str, Any] | None
    # v1
    stdout: NotRequired[str | None]
    stderr: NotRequired[str | None]
    media: NotRequired[Sequence[Any]]
    html: NotRequired[Sequence[Any]]
    # v2
    console: NotRequired[Sequence[Any]]


class AbstractKernel(UserDict[str, Any], aobject, metaclass=ABCMeta):
    version: int
    ownership_data: KernelOwnershipData
    agent_config: Mapping[str, Any]
    session_id: SessionId
    kernel_id: KernelId
    agent_id: AgentId
    network_id: str
    container_id: ContainerId | None
    image: ImageRef
    resource_spec: KernelResourceSpec
    service_ports: list[ServicePort]
    data: dict[Any, Any]
    last_used: float
    termination_reason: KernelLifecycleEventReason | None
    model_service_error: str | None = None
    clean_event: asyncio.Future[Any] | None
    # FIXME: apply TypedDict to data in Python 3.8
    environ: Mapping[str, Any]
    state: KernelLifecycleStatus
    session_type: SessionTypes

    _tasks: set[asyncio.Task[Any]]

    runner: AbstractCodeRunner | None

    def __init__(
        self,
        ownership_data: KernelOwnershipData,
        network_id: str,
        image: ImageRef,
        version: int,
        *,
        agent_config: Mapping[str, Any],
        resource_spec: KernelResourceSpec,
        service_ports: Any,  # TODO: type-annotation
        data: dict[Any, Any],
        environ: Mapping[str, Any],
        session_type: SessionTypes = SessionTypes.INTERACTIVE,
    ) -> None:
        self.agent_config = agent_config
        self.ownership_data = ownership_data
        self.kernel_id = ownership_data.kernel_id
        self.session_id = ownership_data.session_id
        self.agent_id = ownership_data.agent_id
        self.network_id = network_id
        self.image = image
        self.version = version
        self.resource_spec = resource_spec
        self.service_ports = service_ports
        self.data = data
        self.last_used = time.monotonic()
        self.termination_reason = None
        self.clean_event = None
        self.environ = environ
        self.runner = None
        self.container_id = None
        self.state = KernelLifecycleStatus.PREPARING
        self.session_type = session_type

    def set_container_id(self, cid: ContainerId) -> None:
        self.container_id = cid
        self["container_id"] = cid

    async def init(self, event_producer: EventProducer) -> None:
        log.debug(
            "code runner starting",
            kernel_id=self.kernel_id,
            api_version=default_api_version,
            client_features=str(default_client_features),
        )
        try:
            self.runner = await self.create_code_runner(
                event_producer,
                client_features=default_client_features,
                api_version=default_api_version,
            )
        except Exception:
            self.runner = None
            raise

    @override
    def __getstate__(self) -> Mapping[str, Any]:
        props = self.__dict__.copy()
        del props["agent_config"]
        del props["clean_event"]
        return props

    def __setstate__(self, props: MutableMapping[str, Any]) -> None:
        # Used when a `Kernel` object is loaded from pickle data.
        if "state" not in props:
            props["state"] = KernelLifecycleStatus.RUNNING
        if "ownership_data" not in props:
            props["ownership_data"] = KernelOwnershipData(
                props["kernel_id"],
                props["session_id"],
                props["agent_id"],
            )
        if "session_type" not in props:
            props["session_type"] = SessionTypes.INTERACTIVE
        if "stats_enabled" in props:
            # stats_enabled is a property, not an attribute.
            del props["stats_enabled"]
        self.__dict__.update(props)
        # agent_config is set by the pickle.loads() caller.
        self.clean_event = None

    @abstractmethod
    async def close(self) -> None:
        """
        Release internal resources used for interacting with the kernel.
        Note that this does NOT terminate the container.
        """
        pass

    # We don't have "allocate_slots()" method here because:
    # - resource_spec is initialized by allocating slots at computer's alloc_map
    #   when creating new kernels.
    # - restoration from running containers is done by computer's classmethod
    #   "restore_from_container"

    def release_slots(self, computer_ctxs: Mapping[str, Any]) -> None:
        """
        Release the resource slots occupied by the kernel
        to the allocation maps.
        """
        for accel_key, accel_alloc in self.resource_spec.allocations.items():
            computer_ctxs[accel_key].alloc_map.free(accel_alloc)

    @property
    def stats_enabled(self) -> bool:
        """
        Returns True if the kernel supports statistics gathering.
        """
        return self.state == KernelLifecycleStatus.RUNNING

    @abstractmethod
    async def create_code_runner(
        self,
        event_producer: EventProducer,
        *,
        client_features: frozenset[str],
        api_version: int,
    ) -> AbstractCodeRunner:
        raise NotImplementedError

    @abstractmethod
    async def check_status(self) -> dict[str, Any] | None:
        raise NotImplementedError

    @abstractmethod
    async def get_completions(self, text: str, opts: Mapping[str, Any]) -> CodeCompletionResp:
        raise NotImplementedError

    @abstractmethod
    async def get_logs(self) -> dict[str, Any]:
        raise NotImplementedError

    @abstractmethod
    async def interrupt_kernel(self) -> dict[str, Any]:
        raise NotImplementedError

    @abstractmethod
    async def start_service(self, service: str, opts: Mapping[str, Any]) -> dict[str, Any]:
        raise NotImplementedError

    @abstractmethod
    async def start_model_service(self, model_service: Mapping[str, Any]) -> dict[str, Any]:
        raise NotImplementedError

    @abstractmethod
    async def shutdown_service(self, service: str) -> None:
        raise NotImplementedError

    @abstractmethod
    async def check_duplicate_commit(self, kernel_id: KernelId, subdir: str) -> CommitStatus:
        raise NotImplementedError

    @abstractmethod
    async def commit(
        self,
        kernel_id: KernelId,
        subdir: str,
        *,
        canonical: str | None = None,
        filename: str | None = None,
        extra_labels: dict[str, str] | None = None,
    ) -> None:
        raise NotImplementedError

    @abstractmethod
    async def get_service_apps(self) -> dict[str, Any]:
        raise NotImplementedError

    @abstractmethod
    async def accept_file(self, container_path: os.PathLike[str] | str, filedata: bytes) -> None:
        """
        Put the uploaded file to the designated container path.
        The path should be inside /home/work of the container.
        A relative path is interpreted as a subpath inside /home/work.

        WARNING: Since the implementations may use the scratch directory mounted as the home
        directory inside the container, the file may not be visible inside the container if the
        designated home-relative path overlaps with a vfolder mount.
        """
        raise NotImplementedError

    @abstractmethod
    async def download_file(self, container_path: os.PathLike[str] | str) -> bytes:
        """
        Download the designated path (a single file or an entire directory) as a tar archive.
        The path should be inside /home/work of the container.
        A relative path is interpreted as a subpath inside /home/work.
        The return value is the raw byte stream of the archive itself, and it is the caller's
        responsibility to extract the tar archive.

        This API is intended to download a small set of files from the container filesystem.
        """
        raise NotImplementedError

    @abstractmethod
    async def download_single(self, container_path: os.PathLike[str] | str) -> bytes:
        """
        Download the designated path (a single file) as a tar archive.
        The path should be inside /home/work of the container.
        A relative path is interpreted as a subpath inside /home/work.
        The return value is the content of the file *extracted* from the downloaded archive.

        This API is intended to download a small file from the container filesystem.
        """
        raise NotImplementedError

    @abstractmethod
    async def list_files(self, container_path: os.PathLike[str] | str) -> dict[str, Any]:
        """
        List the directory entries of the designated path.
        The path should be inside /home/work of the container.
        A relative path is interpreted as a subpath inside /home/work.
        """
        raise NotImplementedError

    @abstractmethod
    async def notify_event(self, evdata: AgentEventData) -> None:
        raise NotImplementedError

    async def ping(self) -> dict[str, float] | None:
        if self.runner is None:
            raise KernelRunnerNotInitializedError("Kernel runner is not initialized")
        return await self.runner.ping()

    async def execute(
        self,
        run_id: str | None,
        mode: Literal["batch", "query", "input", "continue"],
        text: str,
        *,
        opts: Mapping[str, Any],
        api_version: int,
        flush_timeout: float,
    ) -> NextResult:
        if self.runner is None:
            raise KernelRunnerNotInitializedError("Kernel runner is not initialized")
        try:
            log.debug(
                "kernel code executing",
                kernel_id=self.kernel_id,
                run_id=run_id,
                execution_mode=mode,
                execution_opts=str(opts),
            )
            await self.runner.attach_output_queue(run_id)
            try:
                if mode == "batch":
                    await self.runner.feed_batch(opts)
                elif mode == "query":
                    await self.runner.feed_code(text)
                elif mode == "input":
                    await self.runner.feed_input(text)
                elif mode == "continue":
                    pass
            except zmq.ZMQError as e:
                # cancel the operation by myself
                # since the peer is gone.
                raise asyncio.CancelledError from e

            return await self.runner.get_next_result(
                api_ver=api_version,
                flush_timeout=flush_timeout,
            )
        except asyncio.CancelledError:
            await self.runner.close()
            raise


@dataclass(frozen=True)
class AgentKernelRegistryKey:
    agent_id: AgentId
    kernel_id: KernelId


class KernelRegistryAgentMapping(MutableMapping[KernelId, AbstractKernel]):
    _registry: KernelRegistry
    _agent_id: AgentId

    def __init__(self, kernel_registry: KernelRegistry, agent_id: AgentId) -> None:
        super().__init__()

        self._registry = kernel_registry
        self._agent_id = agent_id

    @override
    def __getitem__(self, key: KernelId) -> AbstractKernel:
        return self._registry[AgentKernelRegistryKey(self._agent_id, key)]

    @override
    def __setitem__(self, key: KernelId, value: AbstractKernel) -> None:
        self._registry[AgentKernelRegistryKey(self._agent_id, key)] = value

    @override
    def __delitem__(self, key: KernelId) -> None:
        del self._registry[AgentKernelRegistryKey(self._agent_id, key)]

    @override
    def __iter__(self) -> Iterator[KernelId]:
        for registry_key in self._registry:
            if registry_key.agent_id == self._agent_id:
                yield registry_key.kernel_id

    @override
    def __len__(self) -> int:
        return sum(1 for key in self._registry if key.agent_id == self._agent_id)


class KernelRegistryGlobalView(Mapping[KernelId, AbstractKernel]):
    _registry: KernelRegistry

    def __init__(self, kernel_registry: KernelRegistry) -> None:
        super().__init__()

        self._registry = kernel_registry

    @override
    def __getitem__(self, key: KernelId) -> AbstractKernel:
        return self._registry[key]

    @override
    def __iter__(self) -> Iterator[KernelId]:
        for registry_key in self._registry:
            yield registry_key.kernel_id

    @override
    def __len__(self) -> int:
        return len(self._registry)


class KernelRegistry(MutableMapping[AgentKernelRegistryKey, AbstractKernel]):
    _registry: MutableMapping[AgentKernelRegistryKey, AbstractKernel]
    _global_registry: MutableMapping[KernelId, AbstractKernel]

    def __init__(self) -> None:
        super().__init__()

        self._registry = {}
        self._global_registry = {}

    def agent_mapping(self, agent_id: AgentId) -> KernelRegistryAgentMapping:
        return KernelRegistryAgentMapping(self, agent_id)

    def global_view(self) -> KernelRegistryGlobalView:
        return KernelRegistryGlobalView(self)

    @overload
    def __getitem__(self, key: KernelId) -> AbstractKernel: ...

    @overload
    def __getitem__(self, key: AgentKernelRegistryKey) -> AbstractKernel: ...

    @override
    def __getitem__(self, key: KernelId | AgentKernelRegistryKey) -> AbstractKernel:
        if isinstance(key, AgentKernelRegistryKey):
            return self._registry[key]
        return self._global_registry[key]

    @override
    def __setitem__(self, key: AgentKernelRegistryKey, value: AbstractKernel) -> None:
        self._registry[key] = value
        self._global_registry[key.kernel_id] = value

    @override
    def __delitem__(self, key: AgentKernelRegistryKey) -> None:
        del self._registry[key]
        del self._global_registry[key.kernel_id]

    @override
    def __iter__(self) -> Iterator[AgentKernelRegistryKey]:
        return iter(self._registry)

    @override
    def __len__(self) -> int:
        return len(self._registry)


_zctx = None


class RobustSocket:
    _zctx: zmq.asyncio.Context
    _sock: zmq.asyncio.Socket
    _socket_type: int
    _addr: str
    _closed: bool

    def __init__(
        self,
        socket_type: int,
        addr: str,
    ) -> None:
        self._init_zctx()
        self._socket_type = socket_type
        self._addr = addr
        self._sock = self._zctx.socket(self._socket_type)
        self._sock.connect(self._addr)
        self._sock.setsockopt(zmq.LINGER, 50)
        self._closed = False

    @property
    def addr(self) -> str:
        return self._addr

    @property
    def socket(self) -> zmq.asyncio.Socket:
        return self._sock

    @property
    def closed(self) -> bool:
        return self._closed

    def close(self) -> None:
        self._closed = True
        try:
            self._sock.close()
        except zmq.ZMQError:
            pass

    def _init_zctx(self) -> None:
        global _zctx
        if _zctx is None:
            _zctx = zmq.asyncio.Context()
        self._zctx = _zctx

    def recreate_socket(self) -> None:
        self._init_zctx()
        self._sock = self._zctx.socket(self._socket_type)
        self._sock.connect(self._addr)
        self._sock.setsockopt(zmq.LINGER, 50)


class SocketPair:
    input_sock: RobustSocket
    output_sock: RobustSocket

    def __init__(self, input_sock: RobustSocket, output_sock: RobustSocket) -> None:
        self.input_sock = input_sock
        self.output_sock = output_sock

    async def send_multipart(self, msg_parts: Sequence[bytes]) -> None:
        try:
            await self.input_sock.socket.send_multipart(msg_parts)
        except zmq.ZMQError as e:
            if e.errno in (zmq.ENOTSOCK, zmq.ETERM):
                if self.input_sock.closed:
                    # Closed with its runner: nothing would close a new socket, and it would
                    # reconnect to whichever kernel gets the address next.
                    raise InvalidSocket from e
                log.warning(
                    "code runner socket invalid, recreating",
                    socket_addr=self.input_sock.addr,
                    error_repr=repr(e),
                )
                self.input_sock.recreate_socket()
                self.output_sock.recreate_socket()
                await self.input_sock.socket.send_multipart(msg_parts)
            else:
                raise

    async def recv_multipart(self) -> list[bytes]:
        try:
            return await self.output_sock.socket.recv_multipart()
        except zmq.ZMQError as e:
            if e.errno in (zmq.ENOTSOCK, zmq.ETERM):
                log.exception("code runner socket invalid", socket_addr=self.output_sock.addr)
                raise InvalidSocket from e

            raise

    def close(self) -> None:
        self.input_sock.close()
        self.output_sock.close()


class AbstractCodeRunner(aobject, metaclass=ABCMeta):
    kernel_id: KernelId
    session_id: SessionId
    started_at: float
    finished_at: float | None
    exec_timeout: float
    max_record_size: int
    client_features: frozenset[str]

    event_producer: EventProducer

    _sockets: SocketPair | None

    completion_queue: asyncio.Queue[bytes]
    service_queue: asyncio.Queue[bytes]
    model_service_queue: asyncio.Queue[bytes]
    service_apps_info_queue: asyncio.Queue[bytes]
    status_queue: asyncio.Queue[bytes]
    _is_socket_invalid: bool
    output_queue: asyncio.Queue[ResultRecord] | None
    current_run_id: str | None
    pending_queues: OrderedDict[str, tuple[asyncio.Event, asyncio.Queue[ResultRecord]]]

    read_task: asyncio.Task[Any] | None
    status_task: asyncio.Task[Any] | None
    watchdog_task: asyncio.Task[Any] | None

    _closed: bool

    def __init__(
        self,
        kernel_id: KernelId,
        session_id: SessionId,
        event_producer: EventProducer,
        *,
        exec_timeout: float = 0,
        client_features: frozenset[str] | None = None,
    ) -> None:
        global _zctx
        self.kernel_id = kernel_id
        self.session_id = session_id
        self.event_producer = event_producer
        self.started_at = time.monotonic()
        self.finished_at = None
        if not math.isfinite(exec_timeout) or exec_timeout < 0:
            raise ValueError("execution timeout must be a zero or finite positive number.")
        self.exec_timeout = exec_timeout
        self.max_record_size = 10 * (2**20)  # 10 MBytes
        self.client_features = client_features or frozenset()
        if _zctx is None:
            _zctx = zmq.asyncio.Context()
        self.zctx = _zctx  # share the global context
        self._sockets = None
        self._is_socket_invalid = False
        self.completion_queue = asyncio.Queue(maxsize=128)
        self.service_queue = asyncio.Queue(maxsize=128)
        self.model_service_queue = asyncio.Queue(maxsize=128)
        self.service_apps_info_queue = asyncio.Queue(maxsize=128)
        self.status_queue = asyncio.Queue(maxsize=128)
        self.output_queue = None
        self.pending_queues = OrderedDict()
        self.current_run_id = None
        self.read_task = None
        self.status_task = None
        self.watchdog_task = None
        self._closed = False

    @override
    async def __ainit__(self) -> None:
        await self._get_socket_pair()
        await self._create_tasks()

    async def _create_sockets(self) -> SocketPair:
        input_sock = RobustSocket(zmq.PUSH, await self.get_repl_in_addr())
        output_sock = RobustSocket(zmq.PULL, await self.get_repl_out_addr())
        return SocketPair(input_sock, output_sock)

    async def _get_socket_pair(self) -> SocketPair:
        if self._sockets is None:
            self._sockets = await self._create_sockets()
        return self._sockets

    async def refresh_sockets(self) -> None:
        if self.read_task is not None:
            self.read_task.cancel()
        self._sockets = await self._create_sockets()
        loop = current_loop()
        self.read_task = loop.create_task(self.read_output())

    @override
    def __getstate__(self) -> Mapping[str, Any]:
        props = self.__dict__.copy()
        del props["zctx"]
        del props["_sockets"]
        del props["_is_socket_invalid"]
        del props["completion_queue"]
        del props["service_queue"]
        del props["model_service_queue"]
        del props["service_apps_info_queue"]
        del props["status_queue"]
        del props["output_queue"]
        del props["pending_queues"]
        del props["read_task"]
        del props["status_task"]
        del props["watchdog_task"]
        del props["_closed"]
        del props["event_producer"]
        return props

    def __setstate__(self, props: MutableMapping[str, Any]) -> None:
        global _zctx
        self.__dict__.update(props)
        if _zctx is None:
            _zctx = zmq.asyncio.Context()
        self.zctx = _zctx  # share the global context
        self._sockets = None
        self._is_socket_invalid = False
        self.completion_queue = asyncio.Queue(maxsize=128)
        self.service_queue = asyncio.Queue(maxsize=128)
        self.model_service_queue = asyncio.Queue(maxsize=128)
        self.service_apps_info_queue = asyncio.Queue(maxsize=128)
        self.status_queue = asyncio.Queue(maxsize=128)
        self.output_queue = None
        self.pending_queues = OrderedDict()
        self.read_task = None
        self.status_task = None
        self.watchdog_task = None
        self._closed = False
        # __ainit__() is called by the caller.

    @abstractmethod
    async def get_repl_in_addr(self) -> str:
        raise NotImplementedError

    @abstractmethod
    async def get_repl_out_addr(self) -> str:
        raise NotImplementedError

    async def close(self) -> None:
        if self._closed:
            return
        self._closed = True
        try:
            await self._close_tasks()
            if self._sockets is not None:
                self._sockets.close()
            # WARNING:
            # destroying zmq contexts here with possibility of re-entrance
            # may cause deadlocks.
        except Exception:
            log.exception("code runner close failed", kernel_id=self.kernel_id)

    async def _create_tasks(self) -> None:
        # close the previous task if any
        await self._close_tasks()

        loop = asyncio.get_running_loop()
        self.status_task = loop.create_task(self.ping_status())
        self.read_task = loop.create_task(self.read_output())
        if self.exec_timeout > 0:
            self.watchdog_task = loop.create_task(self.watchdog())

    async def _close_tasks(self) -> None:
        concurrent_safe_tasks: tuple[asyncio.Task[Any] | None, ...] = (
            self.status_task,
            self.read_task,
            self.watchdog_task,
        )
        await asyncio.gather(
            *[cancel_task(task) for task in concurrent_safe_tasks if task is not None],
            return_exceptions=True,
        )

    async def ping(self) -> dict[str, float] | None:
        try:
            return await self.feed_and_get_status()
        except KernelRunnerReplyTimeoutError:
            log.warning("code runner ping got no reply", kernel_id=self.kernel_id)
            return None
        except Exception:
            log.exception("code runner ping failed", kernel_id=self.kernel_id)
            return None

    async def ping_status(self) -> None:
        """
        This is to keep the REPL in/out port mapping in the Linux
        kernel's NAT table alive.
        """
        try:
            while True:
                try:
                    ret = await self.feed_and_get_status()
                except KernelRunnerReplyTimeoutError:
                    # A runner slow to start serving is not gone: keep the NAT entry alive.
                    log.debug("code runner status ping got no reply", kernel_id=self.kernel_id)
                else:
                    if ret is None:
                        break
                await asyncio.sleep(10)
        except asyncio.CancelledError:
            pass
        except Exception:
            log.exception("code runner ping status failed", kernel_id=self.kernel_id)

    async def feed_batch(self, opts: Mapping[str, Any]) -> None:
        sock = await self._get_socket_pair()
        clean_cmd = opts.get("clean", "")
        if clean_cmd is None:
            clean_cmd = ""
        await sock.send_multipart([
            b"clean",
            clean_cmd.encode("utf8"),
        ])
        build_cmd = opts.get("build", "")
        if build_cmd is None:
            build_cmd = ""
        await sock.send_multipart([
            b"build",
            build_cmd.encode("utf8"),
        ])
        exec_cmd = opts.get("exec", "")
        if exec_cmd is None:
            exec_cmd = ""
        await sock.send_multipart([
            b"exec",
            exec_cmd.encode("utf8"),
        ])

    async def feed_code(self, text: str) -> None:
        sock = await self._get_socket_pair()
        await sock.send_multipart([b"code", text.encode("utf8")])

    async def feed_input(self, text: str) -> None:
        sock = await self._get_socket_pair()
        await sock.send_multipart([b"input", text.encode("utf8")])

    async def feed_event(self, evdata: AgentEventData) -> None:
        sock = await self._get_socket_pair()
        data = {
            "type": evdata.type,
            "data": evdata.data,
        }
        await sock.send_multipart([b"event", _dump_json_bytes(data)])

    async def feed_interrupt(self) -> None:
        sock = await self._get_socket_pair()
        await sock.send_multipart([b"interrupt", b""])

    def _reject_status_ext_type(self, code: int, data: bytes) -> NoReturn:
        raise KernelRunnerInvalidReplyError(f"status reply has msgpack extension type {code}")

    async def feed_and_get_status(self) -> dict[str, float] | None:
        sock = await self._get_socket_pair()
        await sock.send_multipart([b"status", b""])
        # A reply that arrives after its request timed out is consumed by the next request.
        # Status replies are interchangeable snapshots, so that is tolerated rather than drained.
        try:
            async with asyncio.timeout(KERNEL_REPLY_TIMEOUT_SEC):
                result = await self.status_queue.get()
            self.status_queue.task_done()
            return cast(
                dict[str, float] | None,
                msgpack.unpackb(result, ext_hook=self._reject_status_ext_type),
            )
        except asyncio.CancelledError:
            return None
        except TimeoutError as e:
            raise KernelRunnerReplyTimeoutError(
                f"kernel runner did not answer status within {KERNEL_REPLY_TIMEOUT_SEC}s"
            ) from e

    async def feed_and_get_completion(
        self, code_text: str, opts: Mapping[str, Any]
    ) -> CodeCompletionResult:
        sock = await self._get_socket_pair()
        payload = {
            "code": code_text,
        }
        payload.update(opts)
        await sock.send_multipart([
            b"complete",
            _dump_json_bytes(payload),
        ])
        try:
            result = await self.completion_queue.get()
            self.completion_queue.task_done()
            return CodeCompletionResult.success(load_json(result))
        except asyncio.CancelledError:
            return CodeCompletionResult.failure()

    async def feed_start_model_service(self, model_info: Mapping[str, Any]) -> dict[str, Any]:
        sock = await self._get_socket_pair()
        await sock.send_multipart([
            b"start-model-service",
            _dump_json_bytes(model_info),
        ])
        health_check_info = model_info.get("service", {}).get("health_check")
        if health_check_info and health_check_info.get("enable"):
            timeout_seconds = (
                health_check_info["max_retries"] * health_check_info["max_wait_time"] + 10
            )
        else:
            timeout_seconds = 10
        try:
            async with timeout(timeout_seconds):
                result = await self.model_service_queue.get()
            self.model_service_queue.task_done()
            return cast(dict[str, Any], load_json(result))
        except asyncio.CancelledError:
            return {"status": "failed", "error": "cancelled"}
        except TimeoutError:
            return {"status": "failed", "error": "timeout"}

    async def feed_start_service(self, service_info: Mapping[str, Any]) -> dict[str, Any]:
        sock = await self._get_socket_pair()
        await sock.send_multipart([
            b"start-service",
            _dump_json_bytes(service_info),
        ])
        try:
            with timeout(SERVICE_START_REPLY_TIMEOUT_SEC):
                result = await self.service_queue.get()
            self.service_queue.task_done()
            return cast(dict[str, Any], load_json(result))
        except asyncio.CancelledError:
            return {"status": "failed", "error": "cancelled"}
        except TimeoutError:
            return {"status": "failed", "error": "timeout"}

    async def feed_shutdown_service(self, service_name: str) -> None:
        sock = await self._get_socket_pair()
        await sock.send_multipart([
            b"shutdown-service",
            _dump_json_bytes(service_name),
        ])

    async def feed_service_apps(self) -> dict[str, Any]:
        sock = await self._get_socket_pair()
        await sock.send_multipart([
            b"get-apps",
            b"",
        ])
        try:
            async with asyncio.timeout(KERNEL_REPLY_TIMEOUT_SEC):
                result = await self.service_apps_info_queue.get()
            self.service_apps_info_queue.task_done()
            return cast(dict[str, Any], load_json(result))
        except asyncio.CancelledError:
            return {"status": "failed", "error": "cancelled"}
        except TimeoutError:
            return {"status": "failed", "error": "timeout"}

    async def watchdog(self) -> None:
        try:
            await asyncio.sleep(self.exec_timeout)
            if self.output_queue is not None:
                # TODO: what to do if None?
                await self.output_queue.put(ResultRecord("exec-timeout", None))
        except asyncio.CancelledError:
            pass

    @staticmethod
    def aggregate_console(
        result: NextResult, records: Sequence[ResultRecord], api_ver: int
    ) -> None:
        if api_ver == 1:
            stdout_items = []
            stderr_items = []
            media_items = []
            html_items = []

            for rec in records:
                if rec.msg_type == "stdout":
                    stdout_items.append(rec.data or "")
                elif rec.msg_type == "stderr":
                    stderr_items.append(rec.data or "")
                elif rec.msg_type == "media" and rec.data is not None:
                    o = load_json(rec.data)
                    media_items.append((o["type"], o["data"]))
                elif rec.msg_type == "html":
                    html_items.append(rec.data)

            result["stdout"] = "".join(stdout_items)
            result["stderr"] = "".join(stderr_items)
            result["media"] = media_items
            result["html"] = html_items

        elif api_ver >= 2:
            console_items: list[tuple[ConsoleItemType, str | tuple[str, str]]] = []
            last_stdout = io.StringIO()
            last_stderr = io.StringIO()

            for rec in records:
                if last_stdout.tell() and rec.msg_type != "stdout":
                    console_items.append(("stdout", last_stdout.getvalue()))
                    last_stdout.seek(0)
                    last_stdout.truncate(0)
                if last_stderr.tell() and rec.msg_type != "stderr":
                    console_items.append(("stderr", last_stderr.getvalue()))
                    last_stderr.seek(0)
                    last_stderr.truncate(0)

                if rec.msg_type == "stdout":
                    last_stdout.write(rec.data or "")
                elif rec.msg_type == "stderr":
                    last_stderr.write(rec.data or "")
                elif rec.msg_type == "media" and rec.data is not None:
                    o = load_json(rec.data)
                    console_items.append(("media", (o["type"], o["data"])))
                elif rec.msg_type in outgoing_msg_types:
                    # FIXME: currently mypy cannot handle dynamic specialization of literals.
                    console_items.append((cast(ConsoleItemType, rec.msg_type), cast(str, rec.data)))

            if last_stdout.tell():
                console_items.append(("stdout", last_stdout.getvalue()))
            if last_stderr.tell():
                console_items.append(("stderr", last_stderr.getvalue()))

            result["console"] = console_items
            last_stdout.close()
            last_stderr.close()

        else:
            raise AssertionError("Unrecognized API version")

    async def get_next_result(self, api_ver: int = 2, flush_timeout: float = 2.0) -> NextResult:
        # Context: per API request
        has_continuation = ClientFeatures.CONTINUATION in self.client_features
        records = []
        result: NextResult
        try:
            if self.output_queue is None:
                raise OutputQueueNotInitializedError
            with timeout(flush_timeout if has_continuation else None):
                while True:
                    rec = await self.output_queue.get()
                    if rec.msg_type in outgoing_msg_types:
                        records.append(rec)
                    self.output_queue.task_done()
                    if rec.msg_type == "finished":
                        data = load_json(rec.data) if rec.data else {}
                        raise RunFinished(data)
                    if rec.msg_type == "clean-finished":
                        data = load_json(rec.data) if rec.data else {}
                        raise CleanFinished(data)
                    if rec.msg_type == "build-finished":
                        data = load_json(rec.data) if rec.data else {}
                        raise BuildFinished(data)
                    if rec.msg_type == "waiting-input":
                        opts = load_json(rec.data) if rec.data else {}
                        raise InputRequestPending(opts)
                    if rec.msg_type == "exec-timeout":
                        raise ExecTimeout
        except asyncio.CancelledError:
            self.resume_output_queue()
            raise
        except TimeoutError:
            result = {
                "runId": self.current_run_id,
                "status": "continued",
                "exitCode": None,
                "options": None,
            }
            type(self).aggregate_console(result, records, api_ver)
            self.resume_output_queue()
            return result
        except CleanFinished as e:
            result = {
                "runId": self.current_run_id,
                "status": "clean-finished",
                "exitCode": e.data.get("exitCode"),
                "options": None,
            }
            type(self).aggregate_console(result, records, api_ver)
            self.next_output_queue()
            return result
        except BuildFinished as e:
            result = {
                "runId": self.current_run_id,
                "status": "build-finished",
                "exitCode": e.data.get("exitCode"),
                "options": None,
            }
            type(self).aggregate_console(result, records, api_ver)
            self.next_output_queue()
            return result
        except RunFinished as e:
            result = {
                "runId": self.current_run_id,
                "status": "finished",
                "exitCode": e.data.get("exitCode"),
                "options": None,
            }
            type(self).aggregate_console(result, records, api_ver)
            self.next_output_queue()
            return result
        except ExecTimeout:
            result = {
                "runId": self.current_run_id,
                "status": "exec-timeout",
                "exitCode": None,
                "options": None,
            }
            log.trace("code execution timed out", kernel_id=self.kernel_id)
            type(self).aggregate_console(result, records, api_ver)
            self.next_output_queue()
            return result
        except InputRequestPending as e:
            result = {
                "runId": self.current_run_id,
                "status": "waiting-input",
                "exitCode": None,
                "options": e.data,
            }
            type(self).aggregate_console(result, records, api_ver)
            self.resume_output_queue()
            return result
        except Exception:
            log.exception("code runner result fetch failed", kernel_id=self.kernel_id)
            raise

    async def attach_output_queue(self, run_id: str | None) -> None:
        # Context: per API request
        if run_id is None:
            run_id = secrets.token_hex(16)
        if run_id is None:
            raise InvalidArgumentError("run_id cannot be None")
        if run_id not in self.pending_queues:
            q: asyncio.Queue[ResultRecord] = asyncio.Queue(maxsize=4096)
            activated = asyncio.Event()
            self.pending_queues[run_id] = (activated, q)
        else:
            activated, q = self.pending_queues[run_id]
        log.debug(
            "code runner output queue attached",
            kernel_id=self.kernel_id,
            run_id=run_id,
            run_activated=activated.is_set(),
        )
        if self.output_queue is None:
            self.output_queue = q
        elif self.current_run_id == run_id:
            # No need to wait if we are continuing.
            pass
        else:
            # If there is an outstanding ongoning execution,
            # wait until it has "finished".
            await activated.wait()
            activated.clear()
        self.current_run_id = run_id
        if self.output_queue is not q:
            raise OutputQueueMismatchError

    def resume_output_queue(self) -> None:
        """
        Use this to conclude get_next_result() when the execution should be
        continued from the client.

        At that time, we need to reuse the current run ID and its output queue.
        We don't change self.output_queue here so that we can continue to read
        outputs while the client sends the continuation request.
        """
        if self.current_run_id is None:
            return
        self.pending_queues.move_to_end(self.current_run_id, last=False)

    def next_output_queue(self) -> None:
        """
        Use this to conclude get_next_result() when we have finished a "run".
        """
        if self.current_run_id is None:
            raise RunIdNotSetError
        self.pending_queues.pop(self.current_run_id, None)
        self.current_run_id = None
        if len(self.pending_queues) > 0:
            # Make the next waiting API request handler to proceed.
            _, (activated, q) = self.pending_queues.popitem(last=False)
            self.output_queue = q
            activated.set()
        else:
            # If there is no pending request, just ignore all outputs
            # from the kernel.
            self.output_queue = None

    def _enqueue_status(self, msg_data: bytes) -> None:
        # Late replies pile up here; replace the oldest so `read_output` never blocks on status.
        if self.status_queue.full():
            self.status_queue.get_nowait()
            self.status_queue.task_done()
        self.status_queue.put_nowait(msg_data)

    async def read_output(self) -> None:
        # We should use incremental decoder because some kernels may
        # send us incomplete UTF-8 byte sequences (e.g., Julia).
        decoders = (
            codecs.getincrementaldecoder("utf8")(errors="replace"),
            codecs.getincrementaldecoder("utf8")(errors="replace"),
        )
        sock = await self._get_socket_pair()
        while True:
            try:
                data = await sock.recv_multipart()
                if len(data) != 2:
                    log.warning(
                        "code runner output invalid, skipped",
                        kernel_id=self.kernel_id,
                        output_data=str(data),
                    )
                    continue
                msg_type, msg_data = data
                try:
                    match msg_type:
                        case b"status":
                            self._enqueue_status(msg_data)
                        case b"completion":
                            await self.completion_queue.put(msg_data)
                        case b"service-result":
                            await self.service_queue.put(msg_data)
                        case b"model-service-result":
                            await self.model_service_queue.put(msg_data)
                        case b"model-service-status":
                            # no-op
                            pass
                        case b"apps-result":
                            await self.service_apps_info_queue.put(msg_data)
                        case b"stdout":
                            if self.output_queue is None:
                                continue
                            if len(msg_data) > self.max_record_size:
                                msg_data = msg_data[: self.max_record_size]
                            await self.output_queue.put(
                                ResultRecord(
                                    "stdout",
                                    decoders[0].decode(msg_data),
                                )
                            )
                        case b"stderr":
                            if self.output_queue is None:
                                continue
                            if len(msg_data) > self.max_record_size:
                                msg_data = msg_data[: self.max_record_size]
                            await self.output_queue.put(
                                ResultRecord(
                                    "stderr",
                                    decoders[1].decode(msg_data),
                                )
                            )
                        case _:
                            # Normal outputs should go to the current
                            # output queue.
                            if self.output_queue is None:
                                continue
                            await self.output_queue.put(
                                ResultRecord(
                                    cast(ResultType, msg_type.decode("ascii")),
                                    msg_data.decode("utf8"),
                                )
                            )
                except asyncio.QueueFull:
                    pass
                if msg_type == b"build-finished":
                    # finalize incremental decoder
                    decoders[0].decode(b"", True)
                    decoders[1].decode(b"", True)
                elif msg_type == b"finished":
                    # finalize incremental decoder
                    decoders[0].decode(b"", True)
                    decoders[1].decode(b"", True)
                    self.finished_at = time.monotonic()
            except InvalidSocket:
                self._is_socket_invalid = True
                break
            except (asyncio.CancelledError, GeneratorExit):
                break
            except Exception:
                log.exception("code runner output read failed", kernel_id=self.kernel_id)
                break


def match_distro_data(data: Mapping[str, Any], distro: str) -> tuple[str, Any]:
    """
    Find the latest or exactly matching entry from krunner_volumes mapping using the given distro
    string expression.

    It assumes that the keys of krunner_volumes mapping is a string concatenated with a distro
    prefix (e.g., "centos", "ubuntu") and a distro version composed of multiple integer components
    joined by single dots (e.g., "1.2.3", "18.04").
    """
    rx_ver_suffix = re.compile(r"(\d+(\.\d+)*)$")

    def _extract_version(key: str) -> tuple[int, ...]:
        m = rx_ver_suffix.search(key)
        if m is not None:
            return tuple(map(int, m.group(1).split(".")))
        return (0,)

    m = rx_ver_suffix.search(distro)
    if m is None:
        # Assume latest
        distro_prefix = distro
        distro_ver = None
    else:
        distro_prefix = distro[: -len(m.group(1))]
        distro_ver = tuple(map(int, m.group(1).split(".")))

    # Check if there are static-build krunners first.
    # krunner-alpine 5.x names its volume with the wheel platform tag (e.g., "musllinux_1_2").
    if distro_prefix == "alpine":
        static_keys: tuple[str, ...] = ("static-musl", "musllinux_")
    else:
        static_keys = ("static-gnu",)
    for key, volume in data.items():
        if key.startswith(static_keys):
            return key, volume

    # Search through the per-distro versions
    match_list = [
        (distro_key, value, _extract_version(distro_key))
        for distro_key, value in data.items()
        if distro_key.startswith(distro_prefix)
    ]

    match_list = sorted(match_list, key=lambda x: x[2], reverse=True)
    if match_list:
        if distro_ver is None:
            return match_list[0][:-1]  # return latest
        for distro_key, value, matched_distro_ver in match_list:
            if distro_ver >= matched_distro_ver:
                return (distro_key, value)
        return match_list[-1][:-1]  # fallback to the latest of its kind
    raise UnsupportedBaseDistroError(distro)


@functools.cache
def read_krunner_python_version(matched_distro: str) -> str | None:
    """
    Read the Python version of the krunner volume selected by `match_distro_data()`.
    The key does not always name its package (krunner-alpine 5.x uses "musllinux_1_2").
    """
    for entrypoint in scan_entrypoints(KRUNNER_ENTRYPOINT_GROUP):
        path = files(f"ai.backend.krunner.{entrypoint.name}").joinpath(
            f"krunner-python.{matched_distro}.txt"
        )
        if path.is_file():
            return path.read_text().strip()
    return None
