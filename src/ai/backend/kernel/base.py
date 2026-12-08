from __future__ import annotations

import asyncio
import concurrent.futures
import enum
import json
import logging
import os
import resource
import signal
import sys
import time
import urllib.error
import urllib.request
import uuid
from abc import ABCMeta, abstractmethod
from collections.abc import Awaitable, Mapping, MutableMapping, Sequence
from functools import partial
from pathlib import Path
from typing import (
    TYPE_CHECKING,
    Any,
    ClassVar,
    TypeVar,
    cast,
)

if TYPE_CHECKING:
    from janus import _AsyncQueueProxy

import janus
import msgpack
import zmq
from jupyter_client.asynchronous.client import AsyncKernelClient
from jupyter_client.kernelspec import KernelSpecManager
from jupyter_client.manager import AsyncKernelManager

from .compat import current_loop
from .intrinsic import (
    init_sshd_service,
    prepare_etty_service,
    prepare_sshd_service,
    prepare_ttyd_service,
)
from .jupyter_client import aexecute_interactive
from .logging import BraceStyleAdapter, setup_logger, setup_logger_basic
from .service import ServiceParser
from .utils import TracebackSourceFilter, scan_proc_stats, wait_local_port_open

logger = logging.getLogger()
logger.addFilter(TracebackSourceFilter(str(Path(__file__).parent)))
log = BraceStyleAdapter(logger)

TReturn = TypeVar("TReturn")

DEFAULT_SERVICE_LAUNCH_TIMEOUT_SEC = 30.0


class FailureSentinel(enum.Enum):
    TOKEN = 0


FAILURE = FailureSentinel.TOKEN


class HealthStatus(enum.Enum):
    HEALTHY = 0
    UNHEALTHY = 1
    UNDETERMINED = 2


async def pipe_output(
    stream: asyncio.StreamReader,
    outsock: zmq.Socket[Any],
    target: str,
    log_fd: int,
) -> None:
    if target not in ("stdout", "stderr"):
        raise ValueError(f"Invalid target: {target}. Must be 'stdout' or 'stderr'")
    console_fd = sys.stdout.fileno() if target == "stdout" else sys.stderr.fileno()
    target_bytes = target.encode("ascii")
    loop = current_loop()
    try:
        while True:
            data = await stream.read(4096)
            if not data:
                break
            await asyncio.gather(
                loop.run_in_executor(None, os.write, console_fd, data),
                loop.run_in_executor(None, os.write, log_fd, data),
                outsock.send_multipart([target_bytes, data]),
                return_exceptions=True,
            )
    except asyncio.CancelledError:
        pass
    except Exception:
        log.exception("unexpected error")


async def terminate_and_wait(
    proc: asyncio.subprocess.Process, timeout_seconds: float = 2.0
) -> None:
    try:
        proc.terminate()
        try:
            await asyncio.wait_for(proc.wait(), timeout=timeout_seconds)
        except TimeoutError:
            proc.kill()
            await proc.wait()
    except ProcessLookupError:
        pass


def glob_path(base: Path | str, pattern: str) -> Path | None:
    paths = [*Path(base).glob(pattern)]
    if paths:
        return paths[0]
    return None


def promote_path(path_env: str, path_to_promote: Path | str | None) -> str:
    if not path_to_promote:
        return path_env
    paths = path_env.split(":")
    path_to_promote = os.fsdecode(path_to_promote)
    result_paths = [p for p in paths if path_to_promote != p]
    result_paths.insert(0, path_to_promote)
    return ":".join(result_paths)


class BaseRunner(metaclass=ABCMeta):
    log_prefix: ClassVar[str] = "generic-kernel"
    log_queue: janus.Queue[
        logging.LogRecord
    ]  # Actually contains tuples due to LogQHandler transformation
    task_queue: asyncio.Queue[Any]  # Contains partial functions returning Coroutines
    default_runtime_path: ClassVar[str | os.PathLike[str]] = "/bin/true"
    default_child_env: ClassVar[dict[str, str]] = {
        "LANG": "C.UTF-8",
        "HOME": "/home/work",
        "TERM": "xterm",
        "LD_LIBRARY_PATH": os.environ.get("LD_LIBRARY_PATH", ""),
        "LD_PRELOAD": os.environ.get("LD_PRELOAD", ""),
        "SSH_AUTH_SOCK": os.environ.get("SSH_AUTH_SOCK", ""),
        "SSH_AGENT_PID": os.environ.get("SSH_AGENT_PID", ""),
    }
    default_child_env_path = ":".join([
        "/usr/local/sbin",
        "/usr/local/bin",
        "/usr/sbin",
        "/usr/bin",
        "/sbin",
        "/bin",
    ])
    default_child_env_shell = "/bin/ash" if Path("/bin/ash").is_file() else "/bin/bash"
    jupyter_kspec_name: ClassVar[str] = ""
    kernel_mgr: AsyncKernelManager | None = None
    kernel_client: AsyncKernelClient | None = None

    child_env: MutableMapping[str, str]
    subproc: asyncio.subprocess.Process | None
    service_parser: ServiceParser | None
    runtime_path: Path

    services_running: dict[str, asyncio.subprocess.Process]

    intrinsic_host_ports_mapping: Mapping[str, int]

    _build_success: bool | None

    # Set by subclasses.
    user_input_queue: asyncio.Queue[str] | _AsyncQueueProxy[str] | None

    _main_task: asyncio.Task[Any]
    _run_task: asyncio.Task[Any]
    _health_check_task: asyncio.Task[Any] | None
    _background_tasks: set[asyncio.Task[Any]]

    def __init__(self, runtime_path: Path) -> None:
        setup_logger_basic(self.log_prefix, False)
        self.subproc = None
        self._background_tasks = set()
        self.runtime_path = runtime_path
        self.child_env = {**os.environ, **self.default_child_env}
        # set some defaults only when they are missing from the image
        if "PATH" not in self.child_env:
            self.child_env["PATH"] = self.default_child_env_path
        if "SHELL" not in self.child_env:
            self.child_env["SHELL"] = self.default_child_env_shell
        config_dir = Path("/home/config")
        try:
            evdata = (config_dir / "environ.txt").read_text()
            for line in evdata.splitlines():
                k, v = line.split("=", 1)
                self.child_env[k] = v
                os.environ[k] = v
        except FileNotFoundError:
            pass
        except Exception:
            log.exception("Reading /home/config/environ.txt failed!")

        work_dir = Path("/home/work")
        work_dir_owner = work_dir.stat().st_uid
        process_owner = os.getuid()
        if work_dir_owner != process_owner:
            log.warning(
                "{} (uid: {}) is not owned by the current user {}!",
                work_dir,
                work_dir_owner,
                process_owner,
            )

        path_env = self.child_env["PATH"]
        if Path("/usr/local/cuda/bin").is_dir():
            path_env = promote_path(path_env, "/usr/local/cuda/bin")
        if Path("/usr/local/nvidia/bin").is_dir():
            path_env = promote_path(path_env, "/usr/local/nvidia/bin")
        if Path("/home/linuxbrew/.linuxbrew").is_dir():
            path_env = promote_path(path_env, "/home/linuxbrew/.linuxbrew/bin")
        path_env = promote_path(path_env, "/home/work/.local/bin")
        self.child_env["PATH"] = path_env

        self.started_at: float = time.monotonic()
        self.services_running = {}

        self.intrinsic_host_ports_mapping = {}

        # If the subclass implements interatcive user inputs, it should set a
        # asyncio.Queue-like object to self.user_input_queue in the
        # init_with_loop() method.
        self.user_input_queue = None

        # build status tracker to skip the execute step
        self._build_success = None

        # A reference to the health check task for model-serving kernels.
        # It will be cancelled gracefully on kernel shutdown.
        self._health_check_task = None

    async def _init(self, cmdargs: Any) -> None:
        self.cmdargs = cmdargs
        setup_logger_basic(self.log_prefix, cmdargs.debug)
        loop = current_loop()
        self._service_lock = asyncio.Lock()

        # Initialize event loop.
        executor = concurrent.futures.ThreadPoolExecutor(max_workers=2)
        loop.set_default_executor(executor)

        self.zctx = zmq.asyncio.Context()

        intrinsic_host_ports_mapping_path = Path("/home/config/intrinsic-ports.json")
        if intrinsic_host_ports_mapping_path.is_file():
            intrinsic_host_ports_mapping = json.loads(
                await asyncio.get_running_loop().run_in_executor(
                    None,
                    lambda: intrinsic_host_ports_mapping_path.read_text(),
                )
            )
            self.intrinsic_host_ports_mapping = intrinsic_host_ports_mapping

        insock_port = self.intrinsic_host_ports_mapping.get("replin", "2000")
        outsock_port = self.intrinsic_host_ports_mapping.get("replout", "2001")
        self.insock = self.zctx.socket(zmq.PULL)
        self.insock.bind(f"tcp://*:{insock_port}")
        log.debug("binding the kernel-runner inbound socket to tcp://*:{}", insock_port)
        self.outsock = self.zctx.socket(zmq.PUSH)
        self.outsock.bind(f"tcp://*:{outsock_port}")
        log.debug("binding the kernel-runner outbound socket to tcp://*:{}", outsock_port)

        self.log_queue = janus.Queue()
        self.task_queue = asyncio.Queue()
        self.init_done = asyncio.Event()

        setup_logger(self.log_queue.sync_q, self.log_prefix, cmdargs.debug)
        self._log_task = loop.create_task(self._handle_logs())
        await asyncio.sleep(0)

        self.service_parser = ServiceParser({
            "runtime_path": str(self.runtime_path),
        })
        service_def_folder = Path("/etc/backend.ai/service-defs")
        if service_def_folder.is_dir():
            await self.service_parser.parse(service_def_folder)
            log.debug("Loaded new-style service definitions.")

        self._main_task = loop.create_task(self.main_loop(cmdargs))
        self._run_task = loop.create_task(self.run_tasks())

    async def _shutdown(self) -> None:
        try:
            self.insock.close()
            log.info("shutting down...")
            self._run_task.cancel()
            self._main_task.cancel()
            await self._run_task
            await self._main_task
            if health_check_task := self._health_check_task:
                health_check_task.cancel()
                await health_check_task
            log.info("terminating service processes...")
            running_procs = [*self.services_running.values()]
            async with self._service_lock:
                await asyncio.gather(
                    *(terminate_and_wait(proc) for proc in running_procs),
                    return_exceptions=True,
                )
                await asyncio.sleep(0.01)
            log.info("terminated.")
        finally:
            # allow remaining logs to be flushed.
            await asyncio.sleep(0.1)
            try:
                self.outsock.close()
                await self._shutdown_jupyter_kernel()
            finally:
                self._log_task.cancel()
                await self._log_task

    async def _init_jupyter_kernel(self) -> None:
        """Detect ipython kernel spec for backend.ai and start it if found.

        Called after `init_with_loop`. `jupyter_kspec_name` should be defined to
        initialize jupyter kernel.
        """
        # Make inline backend defaults in Matplotlib.
        self.kernel_mgr = None
        try:
            kconfigdir = Path("/home/work/.ipython/profile_default/")
            kconfigdir.mkdir(parents=True, exist_ok=True)
            kconfig_file = kconfigdir / "ipython_kernel_config.py"
            kconfig_file.write_text("c.InteractiveShellApp.matplotlib = 'inline'")

            kernelspec_mgr = KernelSpecManager()
            kernelspec_mgr.ensure_native_kernel = False
            kspecs = kernelspec_mgr.get_all_specs()
            for kname in kspecs:
                if self.jupyter_kspec_name in kname:
                    log.debug("starting %s kernel...", kname)
                    self.kernel_mgr = AsyncKernelManager(kernel_name=kname)
                    await self.kernel_mgr.start_kernel()
                    if not await self.kernel_mgr.is_alive():
                        log.error("jupyter query mode is disabled: failed to start jupyter kernel")
                    else:
                        self.kernel_client = self.kernel_mgr.client()
                        if self.kernel_client is None:
                            raise RuntimeError("Failed to create kernel client")
                        self.kernel_client.start_channels(
                            shell=True, iopub=True, stdin=True, hb=True
                        )
                        try:
                            await self.kernel_client.wait_for_ready(timeout=10)
                            # self.init_jupyter_kernel()
                        except RuntimeError:
                            # Clean up for client and kernel will be done in `shutdown`.
                            log.exception("jupyter channel is not active!")
                            self.kernel_mgr = None
                    break
            else:
                log.warning("jupyter query mode is not available: no jupyter kernelspec found")
        except OSError:
            log.exception(
                "Failed to create the ipython kernel configuration to handle code execution requests."
            )
            log.warning(
                "All query-mode code execution requests will get the exit code 127 immediately."
            )

    async def _shutdown_jupyter_kernel(self) -> None:
        if self.kernel_mgr and await self.kernel_mgr.is_alive():
            if self.kernel_client is None:
                raise RuntimeError("Kernel client is not initialized")
            log.info("shutting down %s kernel...", self.jupyter_kspec_name)
            await self.kernel_mgr.shutdown_kernel()
            self.kernel_client.stop_channels()
            if await self.kernel_mgr.is_alive():
                raise RuntimeError("ipykernel failed to shutdown")

    async def _handle_exception(
        self, coro: Awaitable[TReturn], help_text: str | None = None
    ) -> TReturn | FailureSentinel:
        try:
            return await coro
        except Exception as e:
            match e:
                case FileNotFoundError():
                    msg = "File not found: {!r}"
                    if help_text:
                        msg += f" ({help_text})"
                    log.exception(msg, e.filename)
                case _:
                    msg = "Unexpected error!"
                    if help_text:
                        msg += f" ({help_text})"
                    log.exception(msg)
            return FAILURE

    async def _init_with_loop(self) -> None:
        if self.init_done is not None:
            self.init_done.clear()
        try:
            ret = await self._handle_exception(
                self.init_with_loop(),
                "Check the image configs/labels like `ai.backend.runtime-path`",
            )
            if ret is FAILURE:
                log.warning(
                    "We are skipping the runtime-specific initialization failure, "
                    "and the container may not work as expected."
                )
            await self._handle_exception(
                init_sshd_service(self.child_env, self.cmdargs.cluster_roles),
                "Verify agent installation with the embedded prebuilt binaries",
            )
        finally:
            if self.init_done is not None:
                self.init_done.set()

    @abstractmethod
    async def init_with_loop(self) -> None:
        """Initialize after the event loop is created."""

    async def _clean(self, clean_cmd: str | None) -> None:
        ret = 0
        try:
            if clean_cmd is None or clean_cmd == "":
                # skipped
                return
            if clean_cmd == "*":
                ret = await self.clean_heuristic()
            else:
                ret = await self.run_subproc(clean_cmd)
        except Exception:
            log.exception("unexpected error")
            ret = -1
        finally:
            await asyncio.sleep(0.01)  # extra delay to flush logs
            payload = json.dumps({
                "exitCode": ret,
            }).encode("utf8")
            await self.outsock.send_multipart([b"clean-finished", payload])

    async def clean_heuristic(self) -> int:
        # it should not do anything by default.
        return 0

    async def _bootstrap(self, script_path: Path) -> None:
        log.info("Running the user bootstrap script...")
        ret = 0
        try:
            ret = await self.run_subproc(["/bin/sh", str(script_path)])
        except Exception:
            log.exception("unexpected error while executing the user bootstrap script")
            ret = -1
        finally:
            await asyncio.sleep(0.01)  # extra delay to flush logs
            log.info("The user bootstrap script has exited with code {}", ret)

    async def _build(self, build_cmd: str | None) -> None:
        ret = 0
        try:
            if build_cmd is None or build_cmd == "":
                # skipped
                return
            if build_cmd == "*":
                if Path("Makefile").is_file():
                    ret = await self.run_subproc("make")
                else:
                    ret = await self.build_heuristic()
            else:
                ret = await self.run_subproc(build_cmd)
        except Exception:
            log.exception("unexpected error")
            ret = -1
        finally:
            await asyncio.sleep(0.01)  # extra delay to flush logs
            self._build_success = ret == 0
            payload = json.dumps({
                "exitCode": ret,
            }).encode("utf8")
            await self.outsock.send_multipart([b"build-finished", payload])

    @abstractmethod
    async def build_heuristic(self) -> int:
        """Process build step."""

    async def _execute(self, exec_cmd: str) -> None:
        ret = 0
        try:
            if exec_cmd is None or exec_cmd == "":
                # skipped
                return
            if exec_cmd == "*":
                ret = await self.execute_heuristic()
            else:
                ret = await self.run_subproc(exec_cmd, batch=True)
        except Exception:
            log.exception("unexpected error")
            ret = -1
        finally:
            await asyncio.sleep(0.01)  # extra delay to flush logs
            payload = json.dumps({
                "exitCode": ret,
            }).encode("utf8")
            await self.outsock.send_multipart([b"finished", payload])

    @abstractmethod
    async def execute_heuristic(self) -> int:
        """Process execute step."""

    async def _query(self, code_text: str) -> None:
        ret = 0
        try:
            ret = await self.query(code_text)
        except Exception:
            log.exception("unexpected error")
            ret = -1
        finally:
            payload = json.dumps({
                "exitCode": ret,
            }).encode("utf8")
            await self.outsock.send_multipart([b"finished", payload])

    async def query(self, code_text: str) -> int:
        """Run user's code in query mode.

        The default interface is jupyter kernel. To use different interface,
        `Runner` subclass should override this method.
        """
        if not hasattr(self, "kernel_mgr") or self.kernel_mgr is None:
            log.error("query mode is disabled: failed to start jupyter kernel")
            return 127

        if self.kernel_client is None:
            raise RuntimeError("Kernel client is not initialized")
        log.debug("executing in query mode...")
        exit_code = 0

        async def output_hook(msg: Mapping[str, Any]) -> None:
            nonlocal exit_code
            content = msg.get("content", "")
            if msg["msg_type"] == "stream":
                # content['name'] will be 'stdout' or 'stderr'.
                await self.outsock.send_multipart([
                    content["name"].encode("ascii"),
                    content["text"].encode("utf-8"),
                ])
            elif msg["msg_type"] == "error":
                ename = content.get("ename")
                evalue = content.get("evalue")

                if ename == "SystemExit":
                    try:
                        exit_code = int(evalue) if evalue not in (None, "") else 0
                    except Exception:
                        exit_code = 1
                else:
                    exit_code = 1
                tbs = "\n".join(content["traceback"])
                await self.outsock.send_multipart([b"stderr", tbs.encode("utf-8")])
            elif msg["msg_type"] in ["execute_result", "display_data"]:
                data = content["data"]
                if len(data) < 1:
                    return
                if len(data) > 1:
                    data.pop("text/plain", None)
                dtype, dval = list(data.items())[0]

                if dtype == "text/plain":
                    await self.outsock.send_multipart([b"stdout", dval.encode("utf-8")])
                elif dtype == "text/html":
                    await self.outsock.send_multipart([b"media", dval.encode("utf-8")])
                # elif dtype == 'text/markdown':
                #     NotImplementedError
                # elif dtype == 'text/latex':
                #     NotImplementedError
                # elif dtype in ['application/json', 'application/javascript']:
                #     NotImplementedError
                elif dtype in ["image/png", "image/jpeg"]:
                    await self.outsock.send_multipart([
                        b"media",
                        json.dumps({
                            "type": dtype,
                            "data": f"data:{dtype};base64,{dval}",
                        }).encode("utf-8"),
                    ])
                elif dtype == "image/svg+xml":
                    await self.outsock.send_multipart([
                        b"media",
                        json.dumps({"type": dtype, "data": dval}).encode("utf8"),
                    ])

        async def stdin_hook(msg: Mapping[str, Any]) -> None:
            if self.kernel_client is None:
                raise RuntimeError("Kernel client is not initialized")
            if self.user_input_queue is None:
                raise RuntimeError("User input queue is not initialized")
            if msg["msg_type"] == "input_request":
                prompt = msg["content"]["prompt"]
                password = msg["content"]["password"]
                if prompt:
                    await self.outsock.send_multipart([b"stdout", prompt.encode("utf-8")])
                await self.outsock.send_multipart([
                    b"waiting-input",
                    json.dumps({"is_password": password}).encode("utf-8"),
                ])
                user_input = await self.user_input_queue.get()
                self.kernel_client.input(user_input)

        # Run jupyter kernel's blocking execution method in an executor pool.
        allow_stdin = self.user_input_queue is not None
        try:
            await aexecute_interactive(
                self.kernel_client,
                code_text,
                timeout_seconds=None,
                output_hook=output_hook,
                allow_stdin=allow_stdin,
                stdin_hook=stdin_hook if allow_stdin else None,
            )
        except Exception:
            log.exception("Failed to run the command")
            return 127
        return exit_code

    async def _complete(self, completion_data: Any) -> None:
        result: Sequence[str] = []
        try:
            result = await self.complete(completion_data)
        except Exception:
            log.exception("unexpected error")
        finally:
            await self.outsock.send_multipart([
                b"completion",
                json.dumps({"suggestions": result}).encode("utf8"),
            ])

    async def complete(self, completion_data: Any) -> Sequence[str]:
        """Return the list of strings to be shown in the auto-complete list.

        The default interface is jupyter kernel. To use different interface,
        `Runner` subclass should override this method.
        """
        # TODO: implement with jupyter_client
        """
        matches = []
        self.outsock.send_multipart([
            b'completion',
            json.dumps(matches).encode('utf8'),
        ])
        """
        # if hasattr(self, 'kernel_mgr') and self.kernel_mgr is not None:
        #     self.kernel_mgr.complete(data, len(data))
        # else:
        #     return []
        return []

    async def _interrupt(self) -> None:
        try:
            if self.subproc:
                self.subproc.send_signal(signal.SIGINT)
                return None
            return await self.interrupt()
        except Exception:
            log.exception("unexpected error")
        finally:
            # this is a unidirectional command -- no explicit finish!
            pass

    async def interrupt(self) -> None:
        """Interrupt the running user code (only called for query-mode).

        The default interface is jupyter kernel. To use different interface,
        `Runner` subclass should implement its own `complete` method.
        """
        if hasattr(self, "kernel_mgr") and self.kernel_mgr is not None:
            await self.kernel_mgr.interrupt_kernel()

    async def log_oom(self) -> None:
        log.warning("Out-of-memory detected!")
        prev_pid_set = {}
        for history in self._pid_set_history:  # merge the history
            prev_pid_set.update(history)
        terminated_pid_list: list[int] = []
        for _ in range(30):
            current_pid_set = scan_proc_stats()
            terminated_pid_list = sorted(set(prev_pid_set.keys()) - set(current_pid_set.keys()))
            if not terminated_pid_list:
                await asyncio.sleep(0.5)
                continue
            break
        else:
            log.warning("failed to get the information of oom-killed processes")
            return
        pgsize = resource.getpagesize()
        for pid, pstat in map(lambda p: (p, prev_pid_set[p]), terminated_pid_list):
            process_tree = []
            count = 0
            while True:
                if count > 0:
                    indent = ("   " * (count - 1)) + "└─ "
                else:
                    indent = ""
                cmdline = pstat["cmdline"].replace(b"\0", b" ").decode("utf8")
                elapsed_time = "{:,.2f}".format(time.monotonic() - pstat["starttime"])
                vm_size = "{:,}".format(pstat["vsize"] // (2**20))
                rss = "{:,}".format((pstat["rss"] * pgsize) // (2**20))
                process_tree.append(
                    f"{indent}{pid} (running for {elapsed_time}s, vm: {vm_size}m, rss:"
                    f" {rss}m): {cmdline}"
                )
                ppid = pstat["ppid"]
                if ppid == 0 or ppid == pid:
                    break
                pid = ppid
                pstat = prev_pid_set[ppid]
                count += 1
            log.warning(
                "detected potentially oom-killed process:\n{}",
                "\n".join(process_tree),
            )

    async def log_event(self, data: Mapping[str, Any]) -> None:
        match data["type"]:
            case "oom":
                await self.log_oom()
            case _:
                log.info(
                    "Agent-notified event: {}",
                    data,
                )

    async def _send_status(self) -> None:
        data = {
            "started_at": self.started_at,
        }
        await self.outsock.send_multipart([
            b"status",
            msgpack.packb(data, use_bin_type=True),
        ])

    @abstractmethod
    async def start_service(
        self,
        service_info: Mapping[str, Any],
    ) -> (
        tuple[list[str] | None, dict[str, str]]
        | tuple[list[str] | None, dict[str, str], str]
        | None
    ):
        """Start an application service daemon."""
        return None, {}

    async def start_model_service(self, model_info: Mapping[str, Any]) -> None:
        if self.service_parser is None:
            raise RuntimeError("Service parser is not initialized")
        model_service_info = model_info.get("service")
        result: dict[str, Any] = {}
        started = False
        try:
            if model_service_info is None:
                result = {"status": "failed", "error": "service info not provided"}
                return
            # After the None check, narrow the type
            model_service_info = cast(Mapping[str, Any], model_service_info)
            service_name = f"{model_info['name']}-{model_service_info['port']}"
            self.service_parser.add_model_service(service_name, dict(model_service_info))
            service_info = {
                "name": service_name,
                "port": model_service_info["port"],
                "ports": [model_service_info["port"]],
                "protocol": "http",
                "options": {"interpolation": model_service_info.get("interpolation")},
            }
            result = await self._start_service(
                service_info,
                cwd=model_info["model_path"],
                launch_timeout=None,  # model service launches may take a long time
            )
            started = result["status"] == "running" or result["status"] == "started"
        finally:
            if not started:
                result = {"status": "failed", "error": "service failed to start"}
            await self.outsock.send_multipart([
                b"model-service-result",
                json.dumps(result).encode("utf8"),
            ])
            if started:
                # If started is True, model_service_info is guaranteed to be non-None
                if model_service_info is None:
                    raise RuntimeError("model_service_info is None despite service being started")
                model_service_info = cast(Mapping[str, Any], model_service_info)
                health_check_info = model_service_info.get("health_check")
                if health_check_info and health_check_info.get("enable"):
                    self._health_check_task = asyncio.create_task(
                        self.check_model_health(model_info["name"], model_service_info)
                    )
                else:
                    await self.outsock.send_multipart([
                        b"model-service-status",
                        json.dumps({"model_name": model_info["name"], "is_healthy": True}).encode(
                            "utf8"
                        ),
                    ])

    async def check_model_health(
        self, model_name: str, model_service_info: Mapping[str, Any]
    ) -> None:
        health_check_info = cast(Mapping[str, Any], model_service_info.get("health_check"))
        health_check_endpoint = (
            f"http://localhost:{model_service_info['port']}{health_check_info['path']}"
        )
        retries = 0
        current_health_status = HealthStatus.UNDETERMINED
        while True:
            elapsed_time = 0.0
            start_time = time.monotonic()
            new_health_status = HealthStatus.UNHEALTHY
            try:
                async with asyncio.timeout(health_check_info["max_wait_time"]):
                    try:
                        resp = await asyncio.get_running_loop().run_in_executor(
                            None, urllib.request.urlopen, health_check_endpoint
                        )
                        if resp.status == health_check_info["expected_status_code"]:
                            new_health_status = HealthStatus.HEALTHY
                    except urllib.error.URLError:
                        pass
            except TimeoutError:
                elapsed_time = health_check_info["max_wait_time"]
                pass
            finally:
                if (
                    new_health_status == HealthStatus.HEALTHY
                    and current_health_status != HealthStatus.HEALTHY
                ):
                    current_health_status = HealthStatus.HEALTHY
                    retries = 0
                    log.info("check_model_health(): new status -> healthy")
                    await self.outsock.send_multipart([
                        b"model-service-status",
                        json.dumps({"model_name": model_name, "is_healthy": True}).encode("utf8"),
                    ])
                elif new_health_status == HealthStatus.UNHEALTHY:
                    if (
                        retries > health_check_info["max_retries"]
                        and current_health_status != HealthStatus.UNHEALTHY
                    ):
                        current_health_status = HealthStatus.UNHEALTHY
                        log.info("check_model_health(): new status -> unhealthy")
                        await self.outsock.send_multipart([
                            b"model-service-status",
                            json.dumps({"model_name": model_name, "is_healthy": False}).encode(
                                "utf8"
                            ),
                        ])
                    retries += 1

            elapsed_time = time.monotonic() - start_time
            if (adjusted_interval := health_check_info["interval"] - elapsed_time) > 0:
                await asyncio.sleep(adjusted_interval)

    async def _start_service_and_feed_result(self, service_info: Mapping[str, Any]) -> None:
        result = await self._start_service(service_info)
        await self.outsock.send_multipart([
            b"service-result",
            json.dumps(result).encode("utf8"),
        ])

    async def _start_service(
        self,
        service_info: Mapping[str, Any],
        *,
        cwd: str | None = None,
        launch_timeout: float | None = DEFAULT_SERVICE_LAUNCH_TIMEOUT_SEC,
    ) -> dict[str, Any]:
        error_reason = None
        try:
            async with self._service_lock:
                try:
                    if service_info["protocol"] == "preopen":
                        # skip subprocess spawning as we assume the user runs it manually.
                        return {"status": "started"}
                    if service_info["name"] in self.services_running:
                        return {"status": "running"}
                    if service_info["protocol"] == "pty":
                        error_reason = "not implemented yet"
                        return {"status": "failed", "error": error_reason}
                    _cwd = Path.cwd()
                    if cwd:
                        _cwd = Path(cwd)

                    if not _cwd.exists():
                        error_reason = f"the model directory does not exist: {_cwd}"
                        return {
                            "status": "failed",
                            "error": error_reason,
                        }

                    cmdargs: Sequence[str | os.PathLike[str]] | None
                    env: Mapping[str, str]
                    cmdargs, env = None, {}
                    if service_info["name"] == "ttyd":
                        cmdargs, env = await prepare_ttyd_service(service_info)
                    elif service_info["name"] == "etty":
                        cmdargs, env = await prepare_etty_service(service_info)
                    elif service_info["name"] == "sshd":
                        cmdargs, env = await prepare_sshd_service(service_info)
                    elif self.service_parser is not None:
                        self.service_parser.variables["ports"] = service_info["ports"]
                        cmdargs, env = await self.service_parser.start_service(
                            service_info["name"],
                            self.child_env.keys(),
                            service_info["options"],
                        )
                    if cmdargs is None:
                        # fall-back to legacy service routine
                        start_info = await self.start_service(service_info)
                        if start_info is None:
                            cmdargs, env = None, {}
                        elif len(start_info) == 3:
                            cmdargs, env, cwd_str = start_info
                            _cwd = Path(cwd_str)
                        elif len(start_info) == 2:
                            cmdargs, env = start_info
                    if cmdargs is None:
                        # still not found?
                        error_reason = "unsupported service: {}".format(service_info["name"])
                        return {
                            "status": "failed",
                            "error": error_reason,
                        }
                    cmdargs = self._override_jupyter_cookie(service_info["name"], cmdargs)
                    service_env = {**self.child_env, **env}
                    # avoid conflicts with Python binary used by service apps.
                    if "LD_LIBRARY_PATH" in service_env:
                        service_env["LD_LIBRARY_PATH"] = service_env["LD_LIBRARY_PATH"].replace(
                            "/opt/backend.ai/lib:", ""
                        )
                    log.debug("cmdargs: {0}", cmdargs)
                    log.debug("env: {0}", service_env)
                    proc: asyncio.subprocess.Process
                    try:
                        proc = await asyncio.create_subprocess_exec(
                            *map(str, cmdargs),
                            env=service_env,
                            cwd=_cwd,
                            stdin=asyncio.subprocess.DEVNULL,
                            start_new_session=True,
                        )
                        self.services_running[service_info["name"]] = proc
                        wait_task = asyncio.create_task(
                            self._wait_service_proc(service_info["name"], proc)
                        )
                        self._background_tasks.add(wait_task)
                        wait_task.add_done_callback(self._background_tasks.discard)
                        if launch_timeout is not None:
                            async with asyncio.timeout(launch_timeout):
                                await wait_local_port_open(service_info["port"])
                        log.info(
                            "Service {} has started (pid: {}, port: {})",
                            service_info["name"],
                            proc.pid,
                            service_info["port"],
                        )
                        return {"status": "started"}
                    except asyncio.CancelledError:
                        # This may happen if the service process gets started but it fails to
                        # open the port and then terminates (with an error).
                        error_reason = f"the process did not start properly: {cmdargs[0]}"
                        return {
                            "status": "failed",
                            "error": error_reason,
                        }
                    except TimeoutError:
                        # Takes too much time to open a local port.
                        if (
                            running_proc := self.services_running.pop(service_info["name"], None)
                        ) is not None:
                            await terminate_and_wait(running_proc, timeout_seconds=10.0)
                            error_reason = (
                                f"opening the service port timed out: {service_info['name']}"
                            )
                        else:
                            error_reason = "TimeoutError (unknown)"
                        return {
                            "status": "failed",
                            "error": error_reason,
                        }
                    except PermissionError:
                        error_reason = f"the target file is not executable: {cmdargs[0]}"
                        return {
                            "status": "failed",
                            "error": error_reason,
                        }
                    except FileNotFoundError:
                        error_reason = f"the executable file is not found: {cmdargs[0]}"
                        return {
                            "status": "failed",
                            "error": error_reason,
                        }
                except Exception as e:
                    log.exception("start_service: unexpected error")
                    error_reason = repr(e)
                    return {
                        "status": "failed",
                        "error": error_reason,
                    }
        finally:
            if error_reason:
                log.warning("failed to start service {}: {}", service_info["name"], error_reason)

    def _override_jupyter_cookie(
        self, service_name: str, cmdargs: Sequence[str | os.PathLike[str]]
    ) -> Sequence[str | os.PathLike[str]]:
        # Jupyter's default login cookie lasts 30 days under a name that carries the host port,
        # so every session left one behind. Applied here to cover images' service-defs too.
        if service_name not in ("jupyter", "jupyterlab"):
            return cmdargs
        return [
            *cmdargs,
            '--IdentityProvider.cookie_options={"expires_days": None}',
            f"--IdentityProvider.cookie_name=bai-jupyter-{self.cmdargs.session_id}",
        ]

    async def _wait_service_proc(
        self,
        service_name: str,
        proc: asyncio.subprocess.Process,
    ) -> None:
        exitcode = await proc.wait()
        log.info(
            "Service {} (pid: {}) has terminated with exit code: {}",
            service_name,
            proc.pid,
            exitcode,
        )
        self.services_running.pop(service_name, None)

    async def run_subproc(self, cmd: str | list[str], batch: bool = False) -> int:
        """A thin wrapper for an external command."""
        loop = current_loop()
        if Path("/home/work/.logs").is_dir():
            kernel_id = os.environ["BACKENDAI_KERNEL_ID"]
            kernel_id_hex = uuid.UUID(kernel_id).hex
            log_path = Path(
                "/home/work/.logs/task/"
                f"{kernel_id_hex[:2]}/{kernel_id_hex[2:4]}/{kernel_id_hex[4:]}.log",
            )
            log_path.parent.mkdir(parents=True, exist_ok=True)
        else:
            log_path = Path(os.path.devnull)
        try:
            # errors like "command not found" is handled by the spawned shell.
            # (the subproc will terminate immediately with return code 127)
            if isinstance(cmd, (list, tuple)):
                exec_func = partial(asyncio.create_subprocess_exec, *map(str, cmd))
            else:
                exec_func = partial(asyncio.create_subprocess_shell, str(cmd))
            pipe_opts: dict[str, Any] = {}
            pipe_opts["stdout"] = asyncio.subprocess.PIPE
            pipe_opts["stderr"] = asyncio.subprocess.PIPE
            log_out = await asyncio.to_thread(Path(log_path).open, "ab")
            try:
                env = {**self.child_env}
                if batch:
                    env["_BACKEND_BATCH_MODE"] = "1"
                proc = await exec_func(
                    env=env,
                    stdin=asyncio.subprocess.DEVNULL,
                    start_new_session=True,
                    **pipe_opts,
                )
                self.subproc = proc
                if proc.stdout is None or proc.stderr is None:
                    raise RuntimeError("Process stdout or stderr is None")
                pipe_tasks = [
                    loop.create_task(
                        pipe_output(proc.stdout, self.outsock, "stdout", log_out.fileno())
                    ),
                    loop.create_task(
                        pipe_output(proc.stderr, self.outsock, "stderr", log_out.fileno())
                    ),
                ]
                retcode = await proc.wait()
                await asyncio.gather(*pipe_tasks)
                return retcode
            finally:
                await asyncio.to_thread(log_out.close)
        except Exception:
            log.exception("unexpected error")
            return -1
        finally:
            self.subproc = None

    async def shutdown(self) -> None:
        pass

    async def _shutdown_service(self, service_name: str) -> None:
        try:
            async with self._service_lock:
                if service_name in self.services_running:
                    await terminate_and_wait(self.services_running[service_name])
                    self.services_running.pop(service_name, None)
        except Exception:
            log.exception("unexpected error (shutdown_service)")

    async def handle_user_input(
        self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter
    ) -> None:
        try:
            if self.user_input_queue is None:
                writer.write(b"<user-input is unsupported>")
            else:
                await self.outsock.send_multipart([b"waiting-input", b""])
                text = await self.user_input_queue.get()
                writer.write(text.encode("utf8"))
            await writer.drain()
            writer.close()
        except Exception:
            log.exception("unexpected error (handle_user_input)")

    async def run_tasks(self) -> None:
        while True:
            try:
                coro = await self.task_queue.get()

                if (
                    self._build_success is not None
                    and coro.func == self._execute
                    and not self._build_success
                ):
                    self._build_success = None
                    # skip exec step with "command not found" exit code
                    payload = json.dumps({
                        "exitCode": 127,
                    }).encode("utf8")
                    await self.outsock.send_multipart([b"finished", payload])
                    self.task_queue.task_done()
                    continue

                await coro()
                self.task_queue.task_done()
            except asyncio.CancelledError:
                break

    async def _handle_logs(self) -> None:
        log_queue = self.log_queue.async_q
        try:
            while True:
                rec = await log_queue.get()
                await self.outsock.send_multipart(rec)  # type: ignore[arg-type]
                log_queue.task_done()
        except asyncio.CancelledError:
            self.log_queue.close()
            await self.log_queue.wait_closed()

    async def _get_apps(self, service_name: str) -> None:
        result: dict[str, Any] = {"status": "done", "data": []}
        if self.service_parser is not None:
            if service_name:
                apps = await self.service_parser.get_apps(selected_service=service_name)
            else:
                apps = await self.service_parser.get_apps()
            result["data"] = apps
        await self.outsock.send_multipart([
            b"apps-result",
            json.dumps(result).encode("utf8"),
        ])

    async def _monitor_processes(self) -> None:
        while True:
            self._pid_set_history.append(scan_proc_stats())
            if len(self._pid_set_history) > 2:
                self._pid_set_history.pop(0)
            try:
                await asyncio.sleep(2)
            except asyncio.CancelledError:
                return

    async def main_loop(self, cmdargs: Any) -> None:
        log.debug("starting user input server...")
        user_input_server = await asyncio.start_unix_server(
            self.handle_user_input, "/tmp/bai-user-input.sock"
        )
        log.debug("initializing krunner...")
        await self._init_with_loop()
        log.debug("initializing jupyter kernel...")
        await self._init_jupyter_kernel()

        user_bootstrap_path = Path("/home/work/bootstrap.sh")
        if user_bootstrap_path.is_file():
            log.debug("running user bootstrap script...")
            await self._bootstrap(user_bootstrap_path)

        self._pid_set_history: list[dict[int, dict[str, Any]]] = []
        monitor_proc_task = asyncio.create_task(self._monitor_processes())

        log.debug("starting intrinsic services: sshd, ttyd, etty ...")
        intrinsic_spawn_coros = []
        intrinsic_spawn_coros.append(
            self._start_service(
                {
                    "name": "sshd",
                    "port": self.intrinsic_host_ports_mapping.get("sshd", 2200),
                    "protocol": "tcp",
                },
                launch_timeout=10.0,
            )
        )
        intrinsic_spawn_coros.append(
            self._start_service(
                {
                    "name": "ttyd",
                    "port": self.intrinsic_host_ports_mapping.get("ttyd", 7681),
                    "protocol": "http",
                },
                launch_timeout=10.0,
            )
        )
        intrinsic_spawn_coros.append(
            self._start_service(
                {
                    "name": "etty",
                    "port": self.intrinsic_host_ports_mapping.get("etty", 7682),
                    "protocol": "http",
                },
                launch_timeout=10.0,
            )
        )
        results = await asyncio.gather(*intrinsic_spawn_coros, return_exceptions=True)
        for result in results:
            if isinstance(result, Exception):
                log.exception(
                    "error during starting intrinsic services",
                    exc_info=result,
                )

        log.debug("start serving...")
        op_type = ""
        while True:
            try:
                data = await self.insock.recv_multipart()
                if len(data) != 2:
                    # maybe some garbage data
                    continue
                op_type = data[0].decode("ascii")
                text = data[1].decode("utf8")
                if op_type == "clean":
                    await self.task_queue.put(partial(self._clean, text))
                if op_type == "build":  # batch-mode step 1
                    await self.task_queue.put(partial(self._build, text))
                elif op_type == "exec":  # batch-mode step 2
                    await self.task_queue.put(partial(self._execute, text))
                elif op_type == "code":  # query-mode
                    await self.task_queue.put(partial(self._query, text))
                elif op_type == "input":  # interactive input
                    if self.user_input_queue is not None:
                        await self.user_input_queue.put(text)
                elif op_type == "complete":  # auto-completion
                    data = json.loads(text)
                    await self._complete(data)
                elif op_type == "interrupt":
                    await self._interrupt()
                elif op_type == "status":
                    await self._send_status()
                elif op_type == "event":
                    data = json.loads(text)
                    event_task = asyncio.create_task(self.log_event(data))
                    self._background_tasks.add(event_task)
                    event_task.add_done_callback(self._background_tasks.discard)
                elif op_type == "start-model-service":  # activate a service port
                    data = json.loads(text)
                    model_service_task = asyncio.create_task(self.start_model_service(data))
                    self._background_tasks.add(model_service_task)
                    model_service_task.add_done_callback(self._background_tasks.discard)
                elif op_type == "start-service":  # activate a service port
                    data = json.loads(text)
                    service_task = asyncio.create_task(self._start_service_and_feed_result(data))
                    self._background_tasks.add(service_task)
                    service_task.add_done_callback(self._background_tasks.discard)
                elif op_type == "shutdown-service":  # shutdown the service by its name
                    data = json.loads(text)
                    await self._shutdown_service(data)
                elif op_type == "get-apps":
                    await self._get_apps(text)
            except asyncio.CancelledError:
                break
            except NotImplementedError:
                log.exception("Unsupported operation for this kernel: {0}", op_type)
                await asyncio.sleep(0)
            except Exception:
                log.exception("main_loop: unexpected error")
                # we need to continue anyway unless we are shutting down
                continue
        user_input_server.close()
        await user_input_server.wait_closed()
        monitor_proc_task.cancel()
        await monitor_proc_task
        await self.shutdown()
