from __future__ import annotations

import asyncio
import enum
import hashlib
import importlib.resources
import json
import os
import re
import secrets
import shutil
import tempfile
import uuid
from abc import ABCMeta, abstractmethod
from collections.abc import AsyncGenerator, Callable, Generator, Sequence
from contextlib import asynccontextmanager as actxmgr
from contextlib import contextmanager
from contextvars import ContextVar
from datetime import datetime
from functools import partial
from pathlib import Path
from typing import Any, Final, override

import aiofiles
import aiotools
import asyncpg
import tomlkit
from dateutil.tz import tzutc
from etcd_client import GRPCStatusError
from rich.text import Text
from ruamel.yaml import YAML
from textual.app import App
from textual.containers import Vertical
from textual.widgets import ProgressBar

from ai.backend.common.data.config.types import EtcdConfigData, EtcdTLSConfigData
from ai.backend.common.etcd import AsyncEtcd, ConfigScopes
from ai.backend.common.typed_validators import HostPortPair as HostPortPairModel
from ai.backend.common.types import HostPortPair

from .common import detect_os
from .dev import (
    bootstrap_pants,
    install_editable_webui,
    install_git_hooks,
    install_git_lfs,
    pants_export,
    pull_git_lfs,
)
from .docker import (
    check_docker,
    check_docker_desktop_mount,
    determine_docker_sudo,
    get_preferred_pants_local_exec_root,
)
from .http import wget
from .types import (
    Accelerator,
    DistInfo,
    FrontendMode,
    HalfstackConfig,
    HarborOptions,
    ImageSource,
    InstallInfo,
    InstallType,
    InstallVariable,
    OSInfo,
    PackageSource,
    Platform,
    PrerequisiteError,
    ProxyBackend,
    ServerAddr,
    ServiceConfig,
    SftpAgentOptions,
)
from .widgets import ProgressItem, SetupLog

current_log: ContextVar[SetupLog] = ContextVar("current_log")

# Must match the entrypoints in configs/traefik/traefik.halfstack.yml.
TRAEFIK_API_PORT: Final[int] = 8080
TRAEFIK_PORT_RANGE: Final[tuple[int, int]] = (10205, 10300)
# The coordinator emits wildcard routers on the fixed "domainproxy"
# entrypoint; the installer swaps the portproxy_* entrypoints for it when the
# wildcard traffic pattern is selected (same port the builtin wildcard
# frontend binds).
TRAEFIK_DOMAINPROXY_PORT: Final[int] = 10250
APPPROXY_TRAEFIK_PLUGIN_VERSION: Final[str] = "0.0.5"
APPPROXY_TRAEFIK_PLUGIN_REPO: Final[str] = "lablup/backend.ai-appproxy-worker-traefik"
TRAEFIK_MARKER_DIR_PLACEHOLDER: Final[str] = "/__APPPROXY_MARKER_DIR__"


class PostGuide(enum.Enum):
    UPDATE_ETC_HOSTS = 10


class Context(metaclass=ABCMeta):
    os_info: OSInfo
    docker_sudo: list[str]
    install_variable: InstallVariable

    _post_guides: list[PostGuide]

    def __init__(
        self,
        dist_info: DistInfo,
        install_variable: InstallVariable,
        app: App[None],
        *,
        non_interactive: bool = False,
    ) -> None:
        self._post_guides = []
        self.app = app
        self.install_variable = install_variable
        self.log = current_log.get()
        self.cwd = Path.cwd()
        self.dist_info = dist_info
        self.wget_sema = asyncio.Semaphore(3)
        self.non_interactive = non_interactive
        self.install_info = self.hydrate_install_info()

    @abstractmethod
    def hydrate_install_info(self) -> InstallInfo:
        raise NotImplementedError

    def _build_install_info(
        self,
        *,
        install_type: InstallType,
        base_path: Path,
        local_proxy_port: int,
        loopback_aliases: tuple[str, ...],
        harbor: HarborOptions | None = None,
        sftp_agent: SftpAgentOptions | None = None,
    ) -> InstallInfo:
        # TODO: customize addr/user/password options
        # TODO: multi-node setup
        public_facing_address = self.install_variable.public_facing_address
        if public_facing_address in loopback_aliases:
            public_component_bind_address = "127.0.0.1"
        else:
            public_component_bind_address = "0.0.0.0"
        halfstack_config = HalfstackConfig(
            ha_setup=False,
            postgres_addr=ServerAddr(HostPortPair("127.0.0.1", 8100)),
            postgres_user="postgres",
            postgres_password="develove",
            redis_addr=ServerAddr(HostPortPair("127.0.0.1", 8110)),
            redis_sentinel_addrs=[],
            redis_password=None,
            etcd_addr=[ServerAddr(HostPortPair("127.0.0.1", 8120))],
            etcd_user="root",
            etcd_password="develove",
        )
        service_config = ServiceConfig(
            webserver_addr=ServerAddr(
                bind=HostPortPair(public_component_bind_address, 8090),
                face=HostPortPair(public_facing_address, 8090),
            ),
            webserver_ipc_base_path="ipc/webserver",
            webserver_var_base_path="var/webserver",
            webui_menu_blocklist=["pipeline"],
            webui_menu_inactivelist=["statistics"],
            manager_addr=ServerAddr(HostPortPair("127.0.0.1", 8091)),
            storage_proxy_manager_auth_key=secrets.token_hex(32),
            manager_ipc_base_path="ipc/manager",
            manager_var_base_path="var/manager",
            local_proxy_addr=ServerAddr(
                bind=HostPortPair(public_component_bind_address, local_proxy_port),
                face=HostPortPair(public_facing_address, local_proxy_port),
            ),
            scaling_group="default",
            agent_rpc_addr=ServerAddr(HostPortPair("127.0.0.1", 6011)),
            agent_watcher_addr=ServerAddr(HostPortPair("127.0.0.1", 6019)),
            agent_sock_port=6007,
            agent_ipc_base_path="ipc/agent",
            agent_var_base_path="var/agent",
            storage_proxy_client_facing_addr=ServerAddr(
                bind=HostPortPair(public_component_bind_address, 6021),
                face=HostPortPair(public_facing_address, 6021),
            ),
            storage_proxy_manager_facing_addr=ServerAddr(HostPortPair("127.0.0.1", 6022)),
            storage_proxy_ipc_base_path="ipc/storage-proxy",
            storage_proxy_var_base_path="var/storage-proxy",
            storage_proxy_random=secrets.token_hex(32),
            storage_watcher_addr=ServerAddr(HostPortPair("127.0.0.1", 6029)),
            storage_agent_rpc_addr=ServerAddr(HostPortPair("127.0.0.1", 6012)),
            storage_agent_ipc_base_path="ipc/storage-agent",
            storage_agent_var_base_path="var/storage-agent",
            vfolder_relpath="vfolder/local/volume1",
            appproxy_api_secret=secrets.token_hex(32),
            appproxy_jwt_secret=secrets.token_hex(32),
            appproxy_permit_hash_secret=secrets.token_hex(32),
            appproxy_coordinator_addr=ServerAddr(HostPortPair(public_facing_address, 10200)),
            appproxy_worker_addr=ServerAddr(HostPortPair(public_facing_address, 10201)),
            appproxy_tcp_worker_addr=ServerAddr(HostPortPair(public_facing_address, 10202)),
            harbor=harbor,
            sftp_agent=sftp_agent,
            frontend_mode=self.install_variable.frontend_mode,
            proxy_backend=self.install_variable.proxy_backend,
        )
        return InstallInfo(
            version=self.dist_info.version,
            base_path=base_path,
            type=install_type,
            last_updated=datetime.now(tzutc()),
            halfstack_config=halfstack_config,
            service_config=service_config,
            accelerator=self.install_variable.accelerator,
        )

    async def _configure_mock_accelerator(self, accelerator: Accelerator) -> None:
        """
        Copy the matching mock-accelerator config template into the install
        directory as ``mock-accelerator.toml``.

        NOTE: these templates live only in the source tree
        (``configs/accelerator/`` at the repository root) — they are NOT
        bundled into the ``ai.backend.install.configs`` package resources.
        The copy therefore only succeeds when running from a source checkout
        (DEVELOP mode) or when the operator has placed the file at the same
        path relative to the installer's working directory.
        """
        mapping = {
            Accelerator.CUDA_MOCK: "configs/accelerator/mock-accelerator.toml",
            Accelerator.CUDA_MIG_MOCK: "configs/accelerator/cuda-mock-mig.toml",
            Accelerator.ROCM_MOCK: "configs/accelerator/rocm-mock.toml",
        }

        relpath = mapping.get(accelerator)
        if not relpath:
            return

        src = self.cwd / relpath
        if not src.exists():
            raise RuntimeError(
                f"Mock accelerator config template not found: {src} — these "
                "templates ship only in the source tree; place the file at "
                "that path relative to the installer's working directory and "
                "retry."
            )
        dst = self.install_info.base_path / "mock-accelerator.toml"
        self.log_header(f"Copying accelerator config: {src} -> {dst}")
        shutil.copy(src, dst)

    def add_post_guide(self, guide: PostGuide) -> None:
        self._post_guides.append(guide)

    def show_post_guide(self) -> None:
        pass

    def log_header(self, title: str) -> None:
        self.log.write(Text.from_markup(f"[bright_green]:green_circle: {title}"))

    def mangle_pkgname(self, name: str, fat: bool = False) -> str:
        return f"backendai-{name}-{self.os_info.platform}"

    @staticmethod
    @contextmanager
    def resource_path(pkg: str, filename: str) -> Generator[Path]:
        # pkg_resources is deprecated since .
        # importlib handles zipped resources as well.
        path_provider = importlib.resources.as_file(
            importlib.resources.files(pkg).joinpath(filename)
        )
        with path_provider as resource_path:
            yield resource_path

    async def install_system_package(self, name: dict[str, list[str]]) -> None:
        distro_pkg_name = " ".join(name[self.os_info.distro])
        match self.os_info.distro:
            case "Debian":
                await self.run_shell(f"sudo apt-get install -y {distro_pkg_name}")
            case "RedHat":
                await self.run_shell(f"sudo yum install -y {distro_pkg_name}")
            case "SUSE":
                await self.run_shell(f"sudo zypper install -y {distro_pkg_name}")
            case "Darwin":
                await self.run_shell(f"brew install {distro_pkg_name}")

    async def run_exec(self, cmdargs: Sequence[str], **kwargs: Any) -> int:
        p = await asyncio.create_subprocess_exec(
            *cmdargs,
            # Detach from the controlling terminal: a child that inherits the
            # TUI's stdin would steal terminal input (mouse drag events), which
            # breaks log text-selection partway through an install.
            stdin=kwargs.pop("stdin", asyncio.subprocess.DEVNULL),
            stdout=kwargs.pop("stdout", asyncio.subprocess.PIPE),
            stderr=kwargs.pop("stderr", asyncio.subprocess.PIPE),
            **kwargs,
        )

        async def read_stdout(stream: asyncio.StreamReader | None) -> None:
            if stream is None:
                return
            while True:
                line = await stream.readline()
                if not line:
                    break
                self.log.write(Text.from_ansi(line.decode()))

        async def read_stderr(stream: asyncio.StreamReader | None) -> None:
            if stream is None:
                return
            while True:
                line = await stream.readline()
                if not line:
                    break
                self.log.write(Text.from_ansi(line.decode(), style="bright_red"))

        try:
            async with asyncio.TaskGroup() as tg:
                tg.create_task(read_stdout(p.stdout))
                tg.create_task(read_stderr(p.stderr))
                exit_code = await p.wait()
        except asyncio.CancelledError:
            # Cancellation here is always a global abort (Ctrl-C / app shutdown /
            # parent-task cancel) -- no caller wraps run_exec in a timeout. Reap
            # the child, then re-raise so the abort propagates instead of silently
            # continuing to the next install step.
            p.terminate()
            try:
                await asyncio.wait_for(p.wait(), timeout=5.0)
            except TimeoutError:
                p.kill()
                await p.wait()
            raise
        return exit_code

    async def run_shell(self, script: str, **kwargs: Any) -> int:
        return await self.run_exec(["sh", "-c", script], **kwargs)

    def copy_config(self, template_name: str) -> Path:
        """Copy a bundled config template into the install directory
        (``install_info.base_path``: the source checkout in DEVELOP mode, the
        target path in PACKAGE/DOCKER modes), preserving sub-paths."""
        with self.resource_path("ai.backend.install.configs", template_name) as src_path:
            dst_path = self.install_info.base_path / template_name
            dst_path.parent.mkdir(parents=True, exist_ok=True)
            if src_path.is_dir():
                shutil.copytree(src_path, dst_path, dirs_exist_ok=True)
            else:
                shutil.copy(src_path, dst_path)
        return dst_path

    @staticmethod
    def sed_in_place(path: Path, pattern: str | re.Pattern[str], replacement: str) -> None:
        content = path.read_text()
        match pattern:
            case str():
                content = content.replace(pattern, replacement)
            case re.Pattern():
                content = pattern.sub(replacement, content)
        path.write_text(content)

    @staticmethod
    def set_toml_values(path: Path, table_keys: Sequence[str], values: dict[str, Any]) -> None:
        """Set `values` in the table at `table_keys` of the TOML file, creating missing tables."""
        with path.open("r") as fp:
            data = tomlkit.load(fp)
        table: Any = data
        for key in table_keys:
            if key not in table:
                table[key] = tomlkit.table()
            table = table[key]
        table.update(values)
        with path.open("w") as fp:
            tomlkit.dump(data, fp)

    def set_redis_config(self, toml_path: Path) -> None:
        """Write the Redis config of the halfstack to the `[redis]` table of the TOML file."""
        halfstack = self.install_info.halfstack_config
        values: dict[str, Any]
        if halfstack.ha_setup:
            if not halfstack.redis_sentinel_addrs:
                raise RuntimeError("redis_sentinel_addrs must be configured for HA setup")
            values = {
                "sentinel": ",".join(
                    f"{binding.host}:{binding.port}" for binding in halfstack.redis_sentinel_addrs
                ),
                "service_name": "mymaster",
            }
        else:
            if not halfstack.redis_addr:
                raise RuntimeError("redis_addr must be configured")
            values = {"addr": f"{halfstack.redis_addr.face.host}:{halfstack.redis_addr.face.port}"}
        if halfstack.redis_password:
            values["password"] = halfstack.redis_password
        self.set_toml_values(toml_path, ["redis"], values)

    @staticmethod
    def sed_in_place_multi(path: Path, subs: Sequence[tuple[str | re.Pattern[str], str]]) -> None:
        content = path.read_text()
        for pattern, replacement in subs:
            match pattern:
                case str():
                    content = content.replace(pattern, replacement)
                case re.Pattern():
                    content = pattern.sub(replacement, content)
        path.write_text(content)

    def _telemetry_active(self) -> bool:
        """Resolve the tri-state telemetry flag. ``None`` means use the install
        mode default (ON for SOURCE/develop, OFF for PACKAGE)."""
        if self.install_variable.enable_telemetry is not None:
            return self.install_variable.enable_telemetry
        return self.install_info.type == InstallType.SOURCE

    def _enabled_observability_sections(self) -> tuple[str, ...]:
        """Component config sections whose ``enabled = false`` should be flipped
        to ``true`` based on the active observability/telemetry flags."""
        if self.install_variable.enable_observability:
            return ("pyroscope", "otel")
        if self._telemetry_active():
            return ("otel",)
        return ()

    def enable_observability_in_toml(self, path: Path) -> None:
        """Flip ``enabled = false`` to ``enabled = true`` for the relevant
        observability sections of a component config (``[otel]`` always when
        either observability or telemetry is on; ``[pyroscope]`` only when full
        observability is requested). No-op when neither flag is active."""
        sections = self._enabled_observability_sections()
        if not sections:
            return
        content = path.read_text()
        for section in sections:
            section_pat = re.compile(
                rf"(\[{section}\][^\[]*?)^enabled\s*=\s*false",
                re.MULTILINE | re.DOTALL,
            )
            content = section_pat.sub(r"\1enabled = true", content, count=1)
        path.write_text(content)

    async def run_manager_cli(self, cmdargs: Sequence[str]) -> None:
        if self.install_info.type == InstallType.SOURCE:
            # Develop mode: use ./backend.ai from current directory
            cmd_str = " ".join(cmdargs)
            exit_code = await self.run_shell(f"./backend.ai {cmd_str}")

        elif self.install_info.type == InstallType.PACKAGE:
            # Package mode: use backendai-manager from base_path
            executable = Path(self.install_info.base_path) / "backendai-manager"
            exit_code = await self.run_exec(
                [str(executable), *cmdargs],
                cwd=self.install_info.base_path,
            )
        else:
            raise RuntimeError(f"Unsupported install type: {self.install_info.type}")

        if exit_code != 0:
            raise RuntimeError(
                f"Manager CLI command failed (exit {exit_code}): {' '.join(cmdargs)}"
            )

    async def run_appproxy_coordinator_cli(self, cmdargs: Sequence[str]) -> None:
        if self.install_info.type == InstallType.SOURCE:
            # Develop mode: use ./backend.ai from current directory
            cmd_str = " ".join(cmdargs)
            exit_code = await self.run_shell(f"./backend.ai app-proxy-coordinator {cmd_str}")

        elif self.install_info.type == InstallType.PACKAGE:
            # Package mode: use backendai-appproxy-coordinator from base_path
            executable = Path(self.install_info.base_path) / "backendai-appproxy-coordinator"
            exit_code = await self.run_exec(
                [str(executable), "app-proxy-coordinator", *cmdargs],
                cwd=self.install_info.base_path,
            )
        else:
            raise RuntimeError(f"Unsupported install type: {self.install_info.type}")

        if exit_code != 0:
            raise RuntimeError(
                f"App-proxy coordinator CLI command failed (exit {exit_code}): {' '.join(cmdargs)}"
            )

    @actxmgr
    async def etcd_ctx(self) -> AsyncGenerator[AsyncEtcd]:
        halfstack = self.install_info.halfstack_config
        etcd_config = EtcdConfigData(
            namespace="local",
            addrs=[
                HostPortPairModel(host=addr.face.host, port=addr.face.port)
                for addr in halfstack.etcd_addr
            ],
            user=halfstack.etcd_user,
            password=halfstack.etcd_password,
            keep_alive_interval=halfstack.etcd_keep_alive_interval,
            keep_alive_timeout=halfstack.etcd_keep_alive_timeout,
            tls=EtcdTLSConfigData(
                enabled=False,
                ca_cert=None,
                client_cert=None,
                client_key=None,
                handshake_timeout=None,
            ),
        )
        async with AsyncEtcd.create_from_config(etcd_config) as etcd:
            yield etcd

    async def etcd_put_json(
        self, key: str, value: Any, *, max_retries: int = 30, retry_interval: float = 2.0
    ) -> None:
        for attempt in range(1, max_retries + 1):
            try:
                async with self.etcd_ctx() as etcd:
                    await etcd.put_prefix(key, value, scope=ConfigScopes.GLOBAL)
                return
            except (GRPCStatusError, ConnectionError, OSError) as e:
                if attempt == max_retries:
                    raise
                self.log.write(
                    f"etcd connection failed ({type(e).__name__}: {e}), "
                    f"retrying ({attempt}/{max_retries})..."
                )
                await asyncio.sleep(retry_interval)

    async def etcd_get_json(self, key: str) -> Any:
        async with self.etcd_ctx() as etcd:
            return await etcd.get_prefix(key, scope=ConfigScopes.GLOBAL)

    async def _ensure_rover_installed(self) -> str:
        rover_bin = Path.home() / ".rover" / "bin" / "rover"

        if rover_bin.exists():
            self.log_header("Rover CLI is already installed.")
            return str(rover_bin)

        if shutil.which("rover"):
            self.log_header("Rover CLI found in PATH.")
            return "rover"

        self.log_header("Installing Rover CLI...")
        install_proc = await asyncio.create_subprocess_shell(
            "curl -sSL https://rover.apollo.dev/nix/latest | sh",
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
        _, stderr = await install_proc.communicate()
        if install_proc.returncode != 0:
            raise RuntimeError(f"Failed to install Rover CLI:\n{stderr.decode()}")

        if not rover_bin.exists():
            raise RuntimeError("Rover CLI installation completed but binary not found.")

        bashrc_path = Path.home() / ".bashrc"
        rover_path_export = 'export PATH="$HOME/.rover/bin:$PATH"'
        license_export = "export APOLLO_ELV2_LICENSE=accept"

        bashrc_content = ""
        if bashrc_path.exists():
            bashrc_content = bashrc_path.read_text()

        lines_to_add = []
        if rover_path_export not in bashrc_content:
            lines_to_add.append(rover_path_export)
        if license_export not in bashrc_content:
            lines_to_add.append(license_export)

        if lines_to_add:
            bashrc_addition = "\n# Added by Backend.AI installer for Rover CLI\n"
            bashrc_addition += "\n".join(lines_to_add) + "\n"

            def _write_bashrc() -> None:
                with bashrc_path.open("a") as f:
                    f.write(bashrc_addition)

            await asyncio.to_thread(_write_bashrc)
            self.log_header("Added Rover PATH and license to ~/.bashrc")

        self.log_header("Rover CLI installed successfully.")
        return str(rover_bin)

    async def install_halfstack(self) -> None:
        self.log_header("Installing halfstack...")
        await self._prepare_halfstack_files()
        await self._start_halfstack()
        await self._enable_etcd_auth()

    async def _prepare_halfstack_files(self) -> None:
        base_path = self.install_info.base_path

        # Copy gateway config from package resources
        with self.resource_path("ai.backend.install.configs", "gateway.config.ts") as src_gateway:
            dst_gateway = base_path / "gateway.config.ts"
            shutil.copy(src_gateway, dst_gateway)
            self.log_header(f"Copied gateway.config.ts -> {dst_gateway}")

        # Generate or copy supergraph.graphql based on install type
        if self.install_info.type == InstallType.SOURCE:
            # Develop mode: generate supergraph using rover CLI
            self.log_header("Generating supergraph.graphql via rover CLI...")

            rover_path = await self._ensure_rover_installed()

            # Accept ELv2 license for supergraph compose.
            # Although we add this to ~/.bashrc during installation, it won't take effect
            # in the current session, so we must pass it explicitly to the subprocess.
            env = os.environ.copy()
            env["APOLLO_ELV2_LICENSE"] = "accept"

            compose_cmd = [
                rover_path,
                "supergraph",
                "compose",
                "--config",
                "configs/graphql/supergraph.yaml",
            ]
            output_path = "docs/manager/graphql-reference/supergraph.graphql"

            proc = await asyncio.create_subprocess_exec(
                *compose_cmd,
                stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.PIPE,
                env=env,
            )
            stdout, stderr = await proc.communicate()
            if proc.returncode != 0:
                raise RuntimeError(f"Failed to compose supergraph schema:\n{stderr.decode()}")

            def _write_supergraph() -> None:
                with Path(output_path).open("wb") as f:
                    f.write(stdout)

            await asyncio.to_thread(_write_supergraph)
            self.log_header(f"Wrote supergraph schema to {output_path}")

            dst_supergraph = base_path / "supergraph.graphql"
            shutil.copy(Path(output_path), dst_supergraph)
            self.log_header(f"Copied supergraph.graphql -> {dst_supergraph}")
        else:
            # Package mode: download supergraph from GitHub releases
            from ai.backend.install import __version__

            self.log_header("Downloading supergraph.graphql from GitHub releases...")

            # Construct URL for the release version. Release tags carry no "v"
            # prefix (e.g. "26.4.4rc9"), matching _fetch_package's download URL.
            # NOTE: this uses the installer's own __version__, whereas the
            # DOCKER-mode service images pin dist_info.version — the two only
            # diverge when a DIST-INFO file overrides the version.
            version_tag = __version__
            url = (
                f"https://raw.githubusercontent.com/lablup/backend.ai/{version_tag}/"
                "docs/manager/graphql-reference/supergraph.graphql"
            )

            dst_supergraph = base_path / "supergraph.graphql"
            await wget(url, dst_supergraph)
            self.log_header(f"Downloaded supergraph.graphql -> {dst_supergraph}")

        # Copy from install package as docker-compose.yml, then rename to
        # docker-compose.halfstack.current.yml so the file name matches the convention
        # used by other dev scripts (start-dev.sh, refresh-graphql-gateway.sh, etc.).
        src_compose_path = self.copy_config("docker-compose.yml")
        dst_compose_path = src_compose_path.with_name("docker-compose.halfstack.current.yml")
        src_compose_path.rename(dst_compose_path)
        self.copy_config("prometheus.yaml")
        self.copy_config("grafana-dashboards")
        self.copy_config("grafana-provisioning")
        self.copy_config("otel-collector-config.yaml")
        self.copy_config("loki-config.yaml")
        self.copy_config("tempo-config.yaml")

        volume_path = self.install_info.base_path / "volumes"
        (volume_path / "postgres-data").mkdir(parents=True, exist_ok=True)
        (volume_path / "etcd-data").mkdir(parents=True, exist_ok=True)
        (volume_path / "redis-data").mkdir(parents=True, exist_ok=True)
        (volume_path / "grafana-data").mkdir(parents=True, exist_ok=True)

        # TODO: implement ha setup
        if not self.install_info.halfstack_config.redis_addr:
            raise RuntimeError("redis_addr must be configured")
        self.sed_in_place_multi(
            dst_compose_path,
            [
                ("8100:5432", f"{self.install_info.halfstack_config.postgres_addr.bind.port}:5432"),
                ("8110:6379", f"{self.install_info.halfstack_config.redis_addr.bind.port}:6379"),
                ("8120:2379", f"{self.install_info.halfstack_config.etcd_addr[0].bind.port}:2379"),
            ],
        )
        if self.install_variable.proxy_backend == ProxyBackend.TRAEFIK:
            await self.prepare_traefik_assets(dst_compose_path)

    def _halfstack_profile_args(self) -> list[str]:
        profile_args_list: list[str] = []
        if self.install_variable.enable_observability:
            # observability profile is a superset of telemetry; no need to add both.
            profile_args_list.append("--profile observability")
        elif self._telemetry_active():
            profile_args_list.append("--profile telemetry")
        if self.install_variable.enable_storage:
            profile_args_list.append("--profile storage")
        if self.install_variable.proxy_backend == ProxyBackend.TRAEFIK:
            profile_args_list.append("--profile traefik")
        return profile_args_list

    async def _start_halfstack(self) -> None:
        """
        Pull and start the halfstack containers from the prepared compose
        file. Overridden by install modes that run the halfstack as part of a
        larger compose project (see DockerContext).
        """
        sudo = " ".join(self.docker_sudo)
        profile_args = " ".join(self._halfstack_profile_args())
        compose_file_arg = "-f docker-compose.halfstack.current.yml"
        await self.run_shell(
            f"""
        {sudo} docker compose {compose_file_arg} {profile_args} pull && \\
        {sudo} docker compose {compose_file_arg} {profile_args} up -d --wait backendai-half-db && \\
        {sudo} docker compose {compose_file_arg} {profile_args} up -d --wait && \\
        {sudo} docker compose {compose_file_arg} {profile_args} ps
        """,
            cwd=self.install_info.base_path,
        )

    @property
    def traefik_marker_dir(self) -> Path:
        return self.install_info.base_path / "volumes" / "traefik" / "marker"

    async def prepare_traefik_assets(self, compose_path: Path) -> None:
        """Prepare the Traefik static config, appproxy plugin, and marker
        directory before ``compose up`` starts the "traefik" profile."""
        self.log_header("Preparing the Traefik assets (app-proxy traefik backend)...")
        marker_dir = self.traefik_marker_dir
        marker_dir.mkdir(parents=True, exist_ok=True)
        src_config_path = self.copy_config("traefik.yml")
        dst_config_path = src_config_path.with_name("traefik.halfstack.current.yml")
        src_config_path.rename(dst_config_path)
        self.sed_in_place(dst_config_path, TRAEFIK_MARKER_DIR_PLACEHOLDER, str(marker_dir))
        self.sed_in_place(compose_path, TRAEFIK_MARKER_DIR_PLACEHOLDER, str(marker_dir))
        if self.install_variable.frontend_mode == FrontendMode.WILDCARD:
            # The static config ships port-flavored (portproxy_* entrypoints).
            # For the wildcard traffic pattern the coordinator emits routers on
            # the fixed "domainproxy" entrypoint instead, and portproxy_10250
            # would collide with it on :10250 -- so swap the entrypoint set.
            yaml = YAML()
            with dst_config_path.open("r") as fp:
                static_conf = yaml.load(fp)
            entrypoints = static_conf["entryPoints"]
            for name in [k for k in entrypoints if k.startswith("portproxy_")]:
                del entrypoints[name]
            entrypoints["domainproxy"] = {
                "address": f":{TRAEFIK_DOMAINPROXY_PORT}",
            }
            with dst_config_path.open("w") as fp:
                yaml.dump(static_conf, fp)
        plugin_root = marker_dir.parent
        plugin_url = (
            f"https://github.com/{APPPROXY_TRAEFIK_PLUGIN_REPO}/releases/download/"
            f"{APPPROXY_TRAEFIK_PLUGIN_VERSION}/appproxy-traefik-plugin.tar.gz"
        )
        exit_code = await self.run_shell(
            f'curl -fsSL "{plugin_url}" | tar xz -C "{plugin_root}"',
        )
        if exit_code != 0:
            raise RuntimeError(
                f"Failed to download and extract the appproxy Traefik plugin "
                f"(exit {exit_code}); URL: {plugin_url}"
            )

    def _halfstack_compose_cmd(self) -> list[str]:
        compose_path = self.install_info.base_path / "docker-compose.halfstack.current.yml"
        return [*self.docker_sudo, "docker", "compose", "-f", str(compose_path)]

    async def _enable_etcd_auth(self) -> None:
        """Create the halfstack etcd root user and enable authentication, unless already enabled."""
        halfstack = self.install_info.halfstack_config
        # The etcd image has no shell, so etcdctl runs through `docker compose exec`.
        etcdctl = [*self._halfstack_compose_cmd(), "exec", "-T", "backendai-half-etcd", "etcdctl"]
        proc = await asyncio.create_subprocess_exec(
            *etcdctl,
            "auth",
            "status",
            stdin=asyncio.subprocess.DEVNULL,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.DEVNULL,
        )
        stdout, _ = await proc.communicate()
        if b"Authentication Status: false" not in stdout:
            return
        self.log_header("Enabling etcd authentication...")
        # The root user remains from an earlier run that stopped before `auth enable`.
        await self.run_exec([
            *etcdctl,
            "user",
            "add",
            halfstack.etcd_user,
            f"--new-user-password={halfstack.etcd_password}",
        ])
        exit_code = await self.run_exec([*etcdctl, "auth", "enable"])
        if exit_code != 0:
            raise RuntimeError(f"Failed to enable etcd authentication (exit {exit_code})")

    async def load_seeds(self) -> None:
        with (
            self.resource_path("ai.backend.install.seeds", "manager") as manager_seeds,
            self.resource_path("ai.backend.install.seeds", "examples/manager") as example_seeds,
            self.resource_path(
                "ai.backend.install.seeds", "examples/domain_admin"
            ) as domain_admin_seeds,
        ):
            await self.run_manager_cli([
                "mgr",
                "seed",
                "apply",
                str(manager_seeds),
                str(example_seeds),
            ])
            # Rows that carry this installation's addresses and secrets, rewritten on a re-run.
            with tempfile.TemporaryDirectory() as tmpdir:
                self.write_install_seeds(manager_seeds, Path(tmpdir))
                await self.run_manager_cli(["mgr", "seed", "apply", "--overwrite", tmpdir])
            await self.run_manager_cli([
                "mgr",
                "permissions",
                "provision",
                "--seeds",
                str(manager_seeds),
            ])
            # The example domain admins are granted roles that provisioning creates.
            await self.run_manager_cli(["mgr", "seed", "apply", str(domain_admin_seeds)])

    def read_seed_items(self, root: Path, kind: str) -> list[dict[str, Any]]:
        yaml = YAML(typ="safe")
        items: list[dict[str, Any]] = []
        for path in sorted(root.rglob("*.yaml")):
            document = yaml.load(path.read_text(encoding="utf8"))
            if isinstance(document, dict) and document.get("kind") == kind:
                items.extend(document["items"])
        return items

    def read_default_domain_id(self, manager_seeds: Path) -> str:
        return str(
            next(
                item["id"]
                for item in self.read_seed_items(manager_seeds, "domain")
                if item["name"] == "default"
            )
        )

    def write_seed_file(self, path: Path, kind: str, items: Sequence[dict[str, Any]]) -> None:
        with path.open("w", encoding="utf8") as fp:
            YAML(typ="safe").dump({"kind": kind, "version": 1, "items": list(items)}, fp)

    def write_install_seeds(self, manager_seeds: Path, out_dir: Path) -> None:
        """Write the default resource group pointed at the app-proxy coordinator, and the SFTP
        resource group allowed to the default domain when ``--with-sftp-agent`` is given."""
        service = self.install_info.service_config
        wsproxy_addr = (
            f"http://{service.appproxy_coordinator_addr.face.host}"
            f":{service.appproxy_coordinator_addr.face.port}"
        )
        resource_groups = [
            {
                **item,
                "wsproxy_addr": wsproxy_addr,
                "wsproxy_api_token": service.appproxy_api_secret,
            }
            for item in self.read_seed_items(manager_seeds, "resource_group")
            if item["name"] == "default"
        ]
        sftp = service.sftp_agent
        if sftp is not None:
            self.log_header(f"Registering '{sftp.scaling_group}' scaling group for SFTP agent...")
            resource_group_id = str(
                uuid.uuid5(uuid.NAMESPACE_URL, f"backend.ai/scaling-group/{sftp.scaling_group}")
            )
            default_domain_id = self.read_default_domain_id(manager_seeds)
            resource_groups.append({
                "id": resource_group_id,
                "name": sftp.scaling_group,
                "description": "Scaling group dedicated to SFTP upload sessions",
                "is_active": True,
                "driver": "static",
                "driver_opts": {},
                "scheduler": "fifo",
                "scheduler_opts": {},
                "wsproxy_addr": wsproxy_addr,
                "wsproxy_api_token": service.appproxy_api_secret,
            })
            self.write_seed_file(
                out_dir / "resource_group_for_domain.yaml",
                "resource_group_for_domain",
                [{"domain_id": default_domain_id, "resource_group_id": resource_group_id}],
            )
        self.write_seed_file(out_dir / "resource_group.yaml", "resource_group", resource_groups)

    async def check_prerequisites(self) -> None:
        self.os_info = await detect_os()
        text = Text()
        text.append("Detected OS info: ")
        text.append(self.os_info.__rich__())
        self.log.write(text)
        if "LiveCD" in self.os_info.distro_variants:
            self.log.write(
                Text.from_markup(
                    "[yellow bold]:warning: You are running under a temporary LiveCD/USB boot"
                    " environment.[/]"
                )
            )
            self.log.write(
                Text.from_markup(
                    "[yellow]Ensure that you have enough RAM disk space more than 10 GiB.[/]"
                )
            )
            await self.log.wait_continue()
        if "WSL" in self.os_info.distro_variants:
            self.log.write(
                Text.from_markup(
                    "[yellow bold]:warning: You are running under a WSL environment.[/]"
                )
            )
            # TODO: update the docs link
            self.log.write(
                Text.from_markup(
                    "[yellow]Checkout additional pre-setup guide for WSL:"
                    " https://docs.backend.ai/en/latest/install/env-wsl2.html[/]"
                )
            )
            await self.log.wait_continue()
        if await determine_docker_sudo():
            self.docker_sudo = ["sudo"]
            self.log.write(
                Text.from_markup(
                    "[yellow]The Docker API and commands require sudo. We will use sudo.[/]"
                )
            )
        else:
            self.docker_sudo = []
        await check_docker(self)
        if self.os_info.distro == "Darwin":
            await check_docker_desktop_mount(self)

    async def configure_manager(self) -> None:
        base_path = self.install_info.base_path
        halfstack = self.install_info.halfstack_config
        service = self.install_info.service_config
        toml_path = self.copy_config("manager.toml")
        alembic_path = self.copy_config("alembic.ini")
        (base_path / "fixtures" / "manager").mkdir(parents=True, exist_ok=True)
        await self.run_manager_cli(["mgr", "generate-rpc-keypair", "fixtures/manager", "manager"])
        self.sed_in_place_multi(
            toml_path,
            [
                (re.compile("^num-proc = .*", flags=re.MULTILINE), "num-proc = 1"),
                ("port = 8120", f"port = {halfstack.etcd_addr[0].face.port}"),
                ("port = 8100", f"port = {halfstack.postgres_addr.face.port}"),
                (
                    "port = 8081",
                    f"port = {self.install_info.service_config.manager_addr.bind.port}",
                ),
                (
                    re.compile("^(# )?ipc-base-path =.*", flags=re.MULTILINE),
                    f'ipc-base-path = "{self.install_info.service_config.manager_ipc_base_path}"',
                ),
            ],
        )
        self.sed_in_place(
            alembic_path,
            "localhost:8100",
            f"{halfstack.postgres_addr.face.host}:{halfstack.postgres_addr.face.port}",
        )
        await asyncio.sleep(0)
        storage_client_facing_addr = service.storage_proxy_client_facing_addr
        storage_manager_facing_addr = service.storage_proxy_manager_facing_addr
        data: Any = {
            "volumes": {
                "_types": {"group": "", "user": ""},
                "default_host": "local:volume1",
                "proxies": {
                    "local": {
                        "client_api": f"http://{storage_client_facing_addr.face.host}:{storage_client_facing_addr.face.port}",
                        "manager_api": f"https://{storage_manager_facing_addr.face.host}:{storage_manager_facing_addr.face.port}",
                        "secret": self.install_info.service_config.storage_proxy_manager_auth_key,
                        "ssl_verify": "false",
                    }
                },
                "exposed_volume_info": "percentage",
            },
        }
        # When a dedicated SFTP agent is configured, point the storage proxy's
        # sftp_scaling_groups at that agent's scaling group so that SFTP
        # upload sessions get routed through it.
        # Must be under volumes/proxies/<proxy>/ per manager config schema.
        if service.sftp_agent is not None:
            data["volumes"]["proxies"]["local"]["sftp_scaling_groups"] = (
                service.sftp_agent.scaling_group
            )
        await self.etcd_put_json("", data)
        self.set_redis_config(toml_path)
        data = {}
        # TODO: in dev-mode, enable these.
        data["api"] = {}
        data["api"]["allow-openapi-schema-introspection"] = "no"
        data["api"]["allow-graphql-schema-introspection"] = "no"
        (base_path / "etcd.config.json").write_text(json.dumps(data))
        await self.etcd_put_json("config", data)
        public_addr = self.install_variable.public_facing_address
        manager_port = self.install_info.service_config.manager_addr.bind.port
        self.sed_in_place(
            toml_path,
            re.compile(r"^internal-addr = .*$", flags=re.MULTILINE),
            f'internal-addr = {{ host = "0.0.0.0", port = 18080 }}\n'
            f'announce-addr = {{ host = "{public_addr}", port = {manager_port} }}\n'
            f'announce-internal-addr = {{ host = "{public_addr}", port = 18080 }}',
        )
        if self.install_variable.otel_endpoint:
            self.sed_in_place(
                toml_path,
                'endpoint = "http://127.0.0.1:4317"',
                f'endpoint = "{self.install_variable.otel_endpoint}"',
            )
        self.enable_observability_in_toml(toml_path)

    async def configure_agent(self) -> None:
        halfstack = self.install_info.halfstack_config
        service = self.install_info.service_config
        accelerator = self.install_info.accelerator
        base_path = self.install_info.base_path
        toml_path = self.copy_config("agent.toml")
        (base_path / "fixtures" / "agent").mkdir(parents=True, exist_ok=True)
        await self.run_manager_cli(["mgr", "generate-rpc-keypair", "fixtures/agent", "agent"])
        self.sed_in_place_multi(
            toml_path,
            [
                (
                    re.compile("^rpc-auth-manager-public-key = .*", flags=re.MULTILINE),
                    (
                        "rpc-auth-manager-public-key = "
                        f'"{base_path / "fixtures" / "manager" / "manager.key"}"'
                    ),
                ),
                (
                    re.compile("^rpc-auth-agent-keypair = .*", flags=re.MULTILINE),
                    f'rpc-auth-agent-keypair = "{base_path / "fixtures" / "agent" / "agent.key_secret"}"',
                ),
                ("port = 8120", f"port = {halfstack.etcd_addr[0].face.port}"),
                ("port = 6001", f"port = {service.agent_rpc_addr.bind.port}"),
                ("port = 6009", f"port = {service.agent_watcher_addr.bind.port}"),
                (
                    re.compile("^(# )?ipc-base-path = .*", flags=re.MULTILINE),
                    f'ipc-base-path = "{service.agent_ipc_base_path}"',
                ),
                (
                    re.compile("^(# )?var-base-path = .*", flags=re.MULTILINE),
                    f'var-base-path = "{service.agent_var_base_path}"',
                ),
                (
                    re.compile("(# )?mount_path = .*", flags=re.MULTILINE),
                    f'"{self.install_info.base_path / service.vfolder_relpath}"',
                ),
            ],
        )
        self._ensure_agent_var_base_path()
        self.set_redis_config(toml_path)
        if accelerator is not None:
            if accelerator == Accelerator.CUDA:
                plugin_list = ['"ai.backend.accelerator.cuda_open"']
            else:
                plugin_list = ['"ai.backend.accelerator.mock"']

            await self._configure_mock_accelerator(accelerator)
        else:
            plugin_list = []

        self.sed_in_place(
            toml_path,
            re.compile(r"^(# )?allow-compute-plugins = .*", flags=re.MULTILINE),
            f"allow-compute-plugins = [{', '.join(plugin_list)}]",
        )
        public_addr = self.install_variable.public_facing_address
        self.sed_in_place(
            toml_path,
            re.compile(
                r'^service-addr = \{ host = "0\.0\.0\.0", port = 6003 \}', flags=re.MULTILINE
            ),
            f'service-addr = {{ host = "0.0.0.0", port = 6003 }}\n'
            f'announce-addr = {{ host = "{public_addr}", port = 6003 }}',
        )
        if self.install_variable.otel_endpoint:
            self.sed_in_place(
                toml_path,
                'endpoint = "http://127.0.0.1:4317"',
                f'endpoint = "{self.install_variable.otel_endpoint}"',
            )
        self.enable_observability_in_toml(toml_path)

    async def configure_sftp_agent(self) -> None:
        """
        Configure an optional dedicated SFTP agent alongside the regular
        compute agent. This is gated by ``install_variable.with_sftp_agent``
        and piggybacks on Backend.AI's multi-agent-per-node feature.

        Clones the already-generated ``./agent.toml`` (produced by
        ``configure_agent``) so that etcd, mount-path, plugin, and other
        environment-specific settings are automatically shared.  Then
        applies SFTP-specific overrides (distinct ports, pid-file,
        initial-resource-group-name, ipc/var paths) so the two agents can coexist on
        the same node without resource collisions.
        """
        service = self.install_info.service_config
        sftp = service.sftp_agent
        if sftp is None:
            return

        # Clone the primary agent config instead of the bundled template
        # so that every environment-dependent setting (etcd addr, mount-path,
        # accelerator plugins, etc.) is inherited automatically.
        primary_toml = Path.cwd() / "agent.toml"
        toml_path = Path.cwd() / "agent-sftp.toml"
        shutil.copy2(primary_toml, toml_path)
        Path(sftp.var_base_path).mkdir(parents=True, exist_ok=True)

        self.sed_in_place_multi(
            toml_path,
            [
                # --- port collision avoidance ---
                (
                    f"port = {service.agent_rpc_addr.face.port}",
                    f"port = {sftp.rpc_addr.face.port}",
                ),
                (
                    f"agent-sock-port = {service.agent_sock_port}",
                    f"agent-sock-port = {sftp.sock_port}",
                ),
                (
                    f"port = {service.agent_watcher_addr.face.port}",
                    f"port = {sftp.watcher_addr.face.port}",
                ),
                # --- identity ---
                (
                    re.compile(r'^# id = "i-something-special"', flags=re.MULTILINE),
                    'id = "i-local-sftp"',
                ),
                (re.compile(r'^id = "i-.*"', flags=re.MULTILINE), 'id = "i-local-sftp"'),
                (
                    f'initial-resource-group-name = "{service.scaling_group}"',
                    f'initial-resource-group-name = "{sftp.scaling_group}"',
                ),
                # --- path isolation ---
                ('pid-file = "./agent.pid"', 'pid-file = "./agent-sftp.pid"'),
                (
                    f'ipc-base-path = "{service.agent_ipc_base_path}"',
                    f'ipc-base-path = "{sftp.ipc_base_path}"',
                ),
                (
                    f'var-base-path = "{service.agent_var_base_path}"',
                    f'var-base-path = "{sftp.var_base_path}"',
                ),
                # --- metric API service-addr (avoid port 6003 collision) ---
                (
                    'service-addr = { host = "0.0.0.0", port = 6003 }',
                    'service-addr = { host = "0.0.0.0", port = 6014 }',
                ),
                # --- container port range (non-overlapping) ---
                ("port-range = [30000, 31000]", "port-range = [31100, 31200]"),
                # --- disable compute plugins (SFTP only) ---
                (
                    re.compile(r"^allow-compute-plugins = \[.*\]", flags=re.MULTILINE),
                    "allow-compute-plugins = []",
                ),
                # --- pyroscope differentiation ---
                ('app-name = "backendai-half-agent"', 'app-name = "backendai-half-sftp-agent"'),
            ],
        )
        # Insert additional ports into [agent] section to avoid collision
        # with the primary agent (aiomonitor defaults: 38200/39200,
        # metadata-server-port default: 40128).
        self.sed_in_place_multi(
            toml_path,
            [
                (
                    'id = "i-local-sftp"',
                    (
                        'id = "i-local-sftp"\n'
                        "aiomonitor-termui-port = 38201\n"
                        "aiomonitor-webui-port = 39201\n"
                        "metadata-server-port = 40129"
                    ),
                ),
            ],
        )

    def _ensure_agent_var_base_path(self) -> None:
        """
        Create the agent's var-base-path host-side. Overridden to a no-op by
        install modes whose var-base-path lives under a root-owned system
        path the unprivileged installer cannot (and need not) create.
        """
        Path(self.install_info.service_config.agent_var_base_path).mkdir(
            parents=True, exist_ok=True
        )

    async def configure_storage_proxy(self) -> None:
        halfstack = self.install_info.halfstack_config
        service = self.install_info.service_config
        toml_path = self.copy_config("storage-proxy.toml")

        ssl_dir = self.install_info.base_path / "configs" / "storage-proxy" / "ssl"
        ssl_dir.mkdir(parents=True, exist_ok=True)
        cert_path = ssl_dir / "manager-api-selfsigned.cert.pem"
        key_path = ssl_dir / "manager-api-selfsigned.key.pem"

        # TODO: If the user disables SSL in the configuration, skip creating the PEM files.
        self.log_header("Generating self-signed SSL certificate for storage-proxy (manager API)...")
        public_addr = self.install_variable.public_facing_address
        subj = f"/C=KR/ST=Seoul/L=Seoul/O=BackendAI/OU=StorageProxy/CN={public_addr}"
        proc = await asyncio.create_subprocess_exec(
            "openssl",
            "req",
            "-x509",
            "-newkey",
            "rsa:2048",
            "-keyout",
            str(key_path),
            "-out",
            str(cert_path),
            "-days",
            "3650",
            "-nodes",
            "-subj",
            subj,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
        _, stderr = await proc.communicate()
        if proc.returncode != 0:
            raise RuntimeError(
                f"Failed to generate the storage-proxy self-signed certificate "
                f"(openssl exit {proc.returncode}):\n{stderr.decode(errors='replace')}"
            )
        self.log.write(Text.from_markup(f"Created SSL cert/key under {ssl_dir}"))

        with toml_path.open("r") as fp:
            data: Any = tomlkit.load(fp)
            etcd_table = tomlkit.table()
            etcd_addr_table = tomlkit.inline_table()
            etcd_addr_table["host"] = halfstack.etcd_addr[0].face.host
            etcd_addr_table["port"] = halfstack.etcd_addr[0].face.port
            etcd_table["addr"] = etcd_addr_table
            etcd_table["namespace"] = "local"
            etcd_table["user"] = halfstack.etcd_user
            etcd_table["password"] = halfstack.etcd_password
            data["etcd"] = etcd_table
            data["storage-proxy"]["secret"] = service.storage_proxy_random
            data["storage-proxy"]["ipc-base-path"] = service.storage_proxy_ipc_base_path
            client_facing_addr_table = tomlkit.inline_table()
            client_facing_addr_table["host"] = service.storage_proxy_client_facing_addr.bind.host
            client_facing_addr_table["port"] = service.storage_proxy_client_facing_addr.bind.port
            data["api"]["client"]["service-addr"] = client_facing_addr_table
            manager_facing_addr_table = tomlkit.inline_table()
            manager_facing_addr_table["host"] = service.storage_proxy_manager_facing_addr.bind.host
            manager_facing_addr_table["port"] = service.storage_proxy_manager_facing_addr.bind.port
            data["api"]["manager"]["service-addr"] = manager_facing_addr_table
            data["api"]["manager"]["secret"] = service.storage_proxy_manager_auth_key
            announce_addr_table = tomlkit.inline_table()
            announce_addr_table["host"] = self.install_variable.public_facing_address
            announce_addr_table["port"] = service.storage_proxy_manager_facing_addr.bind.port
            data["api"]["manager"]["announce-addr"] = announce_addr_table
            announce_internal_table = tomlkit.inline_table()
            announce_internal_table["host"] = self.install_variable.public_facing_address
            announce_internal_table["port"] = 16023
            data["api"]["manager"]["announce-internal-addr"] = announce_internal_table
            data["volume"]["volume1"]["path"] = service.vfolder_relpath
        with toml_path.open("w") as fp:
            tomlkit.dump(data, fp)
        self.set_redis_config(toml_path)
        if self.install_variable.otel_endpoint:
            self.sed_in_place(
                toml_path,
                'endpoint = "http://127.0.0.1:4317"',
                f'endpoint = "{self.install_variable.otel_endpoint}"',
            )
        self.enable_observability_in_toml(toml_path)

    async def configure_webserver(self) -> None:
        conf_path = self.copy_config("webserver.conf")
        halfstack = self.install_info.halfstack_config
        service = self.install_info.service_config
        endpoint_protocol = self.install_variable.endpoint_protocol
        fqdn_prefix = self.install_variable.fqdn_prefix
        storage_public_address = self.install_variable.storage_public_address
        public_facing_address = self.install_variable.public_facing_address
        if halfstack.redis_addr is None:
            raise RuntimeError("redis_addr must be configured")

        # use FQDN if provided, otherwise use public_facing_address
        if fqdn_prefix is not None:
            # With FQDN prefix, use public storage address with https
            wsproxy_url = f"https://{storage_public_address}:5050"
        else:
            # Without FQDN prefix, use public_facing_address with http
            wsproxy_url = f"http://{public_facing_address}:5050"
        # Use sed_in_place for dotted key wsproxy.url
        self.sed_in_place(
            conf_path,
            re.compile(r'^wsproxy\.url\s*=\s*".*"', flags=re.MULTILINE),
            f'wsproxy.url = "{wsproxy_url}"',
        )

        with conf_path.open("r") as fp:
            data: Any = tomlkit.load(fp)
            if endpoint_protocol is not None:
                data["service"]["force_endpoint_protocol"] = endpoint_protocol.value
            data["api"]["endpoint"] = (
                f"http://{service.manager_addr.face.host}:{service.manager_addr.face.port}"
            )
            helper_table = tomlkit.table()
            helper_table["socket_timeout"] = 5.0
            helper_table["socket_connect_timeout"] = 2.0
            helper_table["reconnect_poll_timeout"] = 0.3
            if halfstack.ha_setup:
                if not halfstack.redis_sentinel_addrs:
                    raise ValueError("Redis sentinel addresses must be configured for HA setup")
                redis_table = tomlkit.table()
                redis_table["sentinel"] = ",".join(
                    f"{binding.host}:{binding.port}" for binding in halfstack.redis_sentinel_addrs
                )
                redis_table["service_name"] = "mymaster"
                redis_table["redis_helper_config"] = helper_table
                if halfstack.redis_password:
                    redis_table["password"] = halfstack.redis_password
            else:
                redis_table = tomlkit.table()
                redis_table["addr"] = (
                    f"{halfstack.redis_addr.face.host}:{halfstack.redis_addr.face.port}"
                )
                redis_table["redis_helper_config"] = helper_table
                if halfstack.redis_password:
                    redis_table["password"] = halfstack.redis_password
            data["session"]["redis"] = redis_table
            data["ui"]["menu_blocklist"] = ",".join(service.webui_menu_blocklist)
            data["ui"]["menu_inactivelist"] = ",".join(service.webui_menu_inactivelist)
        with conf_path.open("w") as fp:
            tomlkit.dump(data, fp)
        if self.install_variable.otel_endpoint:
            self.sed_in_place(
                conf_path,
                'endpoint = "http://127.0.0.1:4317"',
                f'endpoint = "{self.install_variable.otel_endpoint}"',
            )
        self.enable_observability_in_toml(conf_path)

    async def configure_webui(self) -> None:
        dotenv_path = self.install_info.base_path / ".env"
        service = self.install_info.service_config
        envs = [
            f"PROXYLISTENIP={service.local_proxy_addr.bind.host}",
            f"PROXYBASEHOST={service.local_proxy_addr.face.host}",
            f"PROXYBASEPORT={service.local_proxy_addr.face.port}",
            "",
        ]
        dotenv_path.write_text("\n".join(envs))

    async def install_appproxy_db(self) -> None:
        halfstack = self.install_info.halfstack_config

        self.log_header("Setting up databases... (app-proxy)")

        # 1. Connect to core DB
        core_conn = await asyncpg.connect(
            host=halfstack.postgres_addr.face.host,
            port=halfstack.postgres_addr.face.port,
            user=halfstack.postgres_user,
            password=halfstack.postgres_password,
            database="backend",
        )

        # 2. Create role/database if not exist
        await core_conn.execute(
            """
            DO $$
            BEGIN
               IF NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = 'appproxy') THEN
                  CREATE ROLE appproxy WITH LOGIN PASSWORD 'develove';
               ELSE
                  ALTER ROLE appproxy WITH LOGIN PASSWORD 'develove';
               END IF;
            END
            $$;
            """
        )
        exists = await core_conn.fetchval("SELECT 1 FROM pg_database WHERE datname = 'appproxy'")
        if not exists:
            await core_conn.execute("CREATE DATABASE appproxy OWNER appproxy;")
        await core_conn.execute("GRANT ALL PRIVILEGES ON DATABASE appproxy TO appproxy;")
        await core_conn.close()

        # 3. Grant privileges
        app_conn = await asyncpg.connect(
            host=halfstack.postgres_addr.face.host,
            port=halfstack.postgres_addr.face.port,
            user=halfstack.postgres_user,
            password=halfstack.postgres_password,
            database="appproxy",
        )
        await app_conn.execute("GRANT ALL ON SCHEMA public TO appproxy;")
        await app_conn.close()

        # 4. Run the schema migration for app-proxy. The alembic scripts live
        # inside the ai.backend.appproxy package (script_location is a package
        # resource path), so this must run through the coordinator CLI -- the
        # installer's own interpreter cannot import them in PACKAGE mode.
        alembic_ini = self.copy_config("alembic-appproxy.ini")
        self._fixup_appproxy_alembic_ini(alembic_ini)
        await self.run_appproxy_coordinator_cli(["schema", "oneshot", "-f", str(alembic_ini)])
        # NOTE: The "default" scaling_group's wsproxy_addr/token are set by
        # load_seeds(). Do not update scaling_groups here -- the row does not
        # exist yet at this point in the install flow.

    def _fixup_appproxy_alembic_ini(self, alembic_ini: Path) -> None:
        """
        Hook for install modes whose coordinator CLI container cannot reach
        the database at the address the copied ini carries (see the
        DockerContext override). The default (in-place package layouts) needs
        no rewrite.
        """

    async def configure_appproxy(self) -> None:
        halfstack = self.install_info.halfstack_config
        service = self.install_info.service_config

        # Coordinator
        coord_conf = self.copy_config("app-proxy-coordinator.toml")

        self.log.write(f"DB HOST = {halfstack.postgres_addr.face.host}")
        self.log.write(f"DB PORT = {halfstack.postgres_addr.face.port}")
        self.log.write(f"API SECRET = {service.appproxy_api_secret}")

        tls_advertised = self.install_variable.tls_advertised
        advertised_port = self.install_variable.advertised_port
        wildcard_domain = self.install_variable.wildcard_domain
        proxy_backend = self.install_variable.proxy_backend
        public_facing_address = self.install_variable.public_facing_address
        apphub_address = self.install_variable.apphub_address
        app_address = self.install_variable.app_address
        frontend_mode = self.install_variable.frontend_mode

        with coord_conf.open("r") as fp:
            data = tomlkit.load(fp)
            data["db"]["type"] = "postgresql"  # ty: ignore[invalid-assignment]
            data["db"]["name"] = "appproxy"  # ty: ignore[invalid-assignment]
            data["db"]["user"] = "appproxy"  # ty: ignore[invalid-assignment]
            data["db"]["password"] = "develove"  # ty: ignore[invalid-assignment]
            data["db"]["pool_size"] = 8  # ty: ignore[invalid-assignment]
            data["db"]["max_overflow"] = 64  # ty: ignore[invalid-assignment]
            data["db"]["addr"]["host"] = halfstack.postgres_addr.face.host  # ty: ignore[invalid-assignment, not-subscriptable]
            data["db"]["addr"]["port"] = halfstack.postgres_addr.face.port  # ty: ignore[invalid-assignment, not-subscriptable]
            redis_addr_table = tomlkit.inline_table()
            redis_addr_table["host"] = halfstack.redis_addr.face.host
            redis_addr_table["port"] = halfstack.redis_addr.face.port
            data["redis"]["addr"] = redis_addr_table  # ty: ignore[invalid-assignment]
            data["secrets"]["api_secret"] = service.appproxy_api_secret  # ty: ignore[invalid-assignment]
            data["secrets"]["jwt_secret"] = service.appproxy_jwt_secret  # ty: ignore[invalid-assignment]
            data["permit_hash"]["secret"] = service.appproxy_permit_hash_secret  # ty: ignore[invalid-assignment]
            data["proxy_coordinator"]["bind_addr"]["host"] = "0.0.0.0"  # ty: ignore[invalid-assignment, not-subscriptable]
            data["proxy_coordinator"]["bind_addr"]["port"] = (  # ty: ignore[invalid-assignment, not-subscriptable]
                service.appproxy_coordinator_addr.bind.port
            )
            data["proxy_coordinator"]["advertised_addr"]["host"] = apphub_address  # ty: ignore[invalid-assignment, not-subscriptable]
            data["proxy_coordinator"]["advertised_addr"]["port"] = (  # ty: ignore[invalid-assignment, not-subscriptable]
                service.appproxy_coordinator_addr.bind.port
            )
            if tls_advertised:
                data["proxy_coordinator"]["tls_advertised"] = True  # ty: ignore[invalid-assignment]
                data["proxy_coordinator"]["advertised_addr"]["port"] = advertised_port  # ty: ignore[invalid-assignment, not-subscriptable]
            data["proxy_coordinator"]["metric_access_allowed_hosts"] = (  # ty: ignore[invalid-assignment]
                self.install_variable.metric_access_cidr
            )
            announce_addr_table = tomlkit.inline_table()
            announce_addr_table["host"] = public_facing_address
            announce_addr_table["port"] = service.appproxy_coordinator_addr.bind.port
            data["proxy_coordinator"]["announce_addr"] = announce_addr_table  # ty: ignore[invalid-assignment]
            if proxy_backend == ProxyBackend.TRAEFIK:
                # Publish routing rules to etcd for the Traefik dataplane.
                data["proxy_coordinator"]["enable_traefik"] = True  # ty: ignore[invalid-assignment]
                traefik_etcd_addr_table = tomlkit.inline_table()
                traefik_etcd_addr_table["host"] = halfstack.etcd_addr[0].face.host
                traefik_etcd_addr_table["port"] = halfstack.etcd_addr[0].face.port
                traefik_etcd_table = tomlkit.table()
                traefik_etcd_table["namespace"] = "traefik"
                traefik_etcd_table["addr"] = traefik_etcd_addr_table
                traefik_etcd_table["user"] = halfstack.etcd_user
                traefik_etcd_table["password"] = halfstack.etcd_password
                traefik_table = tomlkit.table()
                traefik_table["etcd"] = traefik_etcd_table
                data["proxy_coordinator"]["traefik"] = traefik_table  # ty: ignore[invalid-assignment]
        with coord_conf.open("w") as fp:
            tomlkit.dump(data, fp)

        # Worker
        worker_conf = self.copy_config("app-proxy-worker.toml")
        with worker_conf.open("r") as fp:
            data = tomlkit.load(fp)
            # Update redis addr inline table
            redis_addr_table = tomlkit.inline_table()
            redis_addr_table["host"] = halfstack.redis_addr.face.host
            redis_addr_table["port"] = halfstack.redis_addr.face.port
            data["redis"]["addr"] = redis_addr_table  # ty: ignore[invalid-assignment]

            data["proxy_worker"]["coordinator_endpoint"] = (  # ty: ignore[invalid-assignment]
                f"http://{service.appproxy_coordinator_addr.bind.host}:{service.appproxy_coordinator_addr.bind.port}"
            )

            # api_bind_addr as inline table
            api_bind_addr_table = tomlkit.inline_table()
            api_bind_addr_table["host"] = service.appproxy_worker_addr.bind.host
            api_bind_addr_table["port"] = service.appproxy_worker_addr.bind.port
            data["proxy_worker"]["api_bind_addr"] = api_bind_addr_table  # ty: ignore[invalid-assignment]

            # api_advertised_addr as inline table
            api_advertised_addr_table = tomlkit.inline_table()
            api_advertised_addr_table["host"] = public_facing_address
            api_advertised_addr_table["port"] = service.appproxy_worker_addr.bind.port
            data["proxy_worker"]["api_advertised_addr"] = api_advertised_addr_table  # ty: ignore[invalid-assignment]

            data["secrets"]["api_secret"] = service.appproxy_api_secret  # ty: ignore[invalid-assignment]
            data["secrets"]["jwt_secret"] = service.appproxy_jwt_secret  # ty: ignore[invalid-assignment]
            data["permit_hash"]["secret"] = service.appproxy_permit_hash_secret  # ty: ignore[invalid-assignment]

            # advertise TLS to external clients
            if tls_advertised:
                data["proxy_worker"]["tls_advertised"] = True  # ty: ignore[invalid-assignment]

            # Configure based on (traffic pattern, dataplane backend).
            if proxy_backend == ProxyBackend.TRAEFIK:
                # Delegate the dataplane to the halfstack Traefik container;
                # the traffic pattern becomes Traefik's internal sub-mode.
                data["proxy_worker"]["frontend_mode"] = "traefik"  # ty: ignore[invalid-assignment]
                if "port_proxy" in data["proxy_worker"]:  # ty: ignore[unsupported-operator]
                    del data["proxy_worker"]["port_proxy"]  # ty: ignore[not-subscriptable]
                traefik_table = tomlkit.table()
                traefik_table["api_port"] = TRAEFIK_API_PORT
                traefik_table["last_used_time_marker_directory"] = str(self.traefik_marker_dir)
                if frontend_mode == FrontendMode.WILDCARD:
                    if not wildcard_domain:
                        raise RuntimeError(
                            "The wildcard traffic pattern with the Traefik backend"
                            " requires a wildcard domain -- pass --fqdn-prefix (or"
                            " --app-base-domain) so the installer can derive it."
                        )
                    traefik_table["frontend_mode"] = "wildcard"
                    traefik_wildcard_table = tomlkit.table()
                    traefik_wildcard_table["domain"] = wildcard_domain
                    traefik_wildcard_table["advertised_port"] = advertised_port
                    traefik_wildcard_table["tls_advertised"] = tls_advertised
                    traefik_table["wildcard_domain"] = traefik_wildcard_table
                    # Advertise app URLs the same way as the builtin wildcard
                    # frontend does.
                    api_advertised_addr_table = tomlkit.inline_table()
                    api_advertised_addr_table["host"] = app_address
                    api_advertised_addr_table["port"] = advertised_port
                    data["proxy_worker"]["api_advertised_addr"] = api_advertised_addr_table  # ty: ignore[invalid-assignment]
                else:
                    traefik_table["frontend_mode"] = "port"
                    traefik_port_proxy_table = tomlkit.table()
                    traefik_port_proxy_table["advertised_host"] = public_facing_address
                    traefik_port_proxy_table["port_range"] = list(TRAEFIK_PORT_RANGE)
                    traefik_table["port_proxy"] = traefik_port_proxy_table
                data["proxy_worker"]["traefik"] = traefik_table  # ty: ignore[invalid-assignment]
            elif frontend_mode == FrontendMode.WILDCARD:
                data["proxy_worker"]["frontend_mode"] = frontend_mode.value  # ty: ignore[invalid-assignment]
                # Remove port_proxy section for wildcard mode
                if "port_proxy" in data["proxy_worker"]:  # ty: ignore[unsupported-operator]
                    del data["proxy_worker"]["port_proxy"]  # ty: ignore[not-subscriptable]

                # Override api_advertised_addr with app_address and advertised_port
                api_advertised_addr_table = tomlkit.inline_table()
                api_advertised_addr_table["host"] = app_address
                api_advertised_addr_table["port"] = advertised_port
                data["proxy_worker"]["api_advertised_addr"] = api_advertised_addr_table  # ty: ignore[invalid-assignment]

                # Add wildcard_domain section
                if wildcard_domain:
                    wildcard_table = tomlkit.table()
                    wildcard_table["domain"] = wildcard_domain
                    bind_addr_table = tomlkit.inline_table()
                    bind_addr_table["host"] = "0.0.0.0"
                    bind_addr_table["port"] = TRAEFIK_DOMAINPROXY_PORT
                    wildcard_table["bind_addr"] = bind_addr_table
                    wildcard_table["advertised_port"] = advertised_port
                    wildcard_table.add(tomlkit.nl())  # Add newline before next section
                    data["proxy_worker"]["wildcard_domain"] = wildcard_table  # ty: ignore[invalid-assignment]
            else:
                data["proxy_worker"]["frontend_mode"] = frontend_mode.value  # ty: ignore[invalid-assignment]
                # update port_proxy.advertised_host
                data["proxy_worker"]["port_proxy"]["advertised_host"] = public_facing_address  # ty: ignore[invalid-assignment, not-subscriptable]
            data["proxy_worker"]["metric_access_allowed_hosts"] = (  # ty: ignore[invalid-assignment]
                self.install_variable.metric_access_cidr
            )
        with worker_conf.open("w") as fp:
            tomlkit.dump(data, fp)

        # TCP Worker
        tcp_worker_conf = self.copy_config("app-proxy-worker-tcp.toml")
        with tcp_worker_conf.open("r") as fp:
            data = tomlkit.load(fp)
            redis_addr_table = tomlkit.inline_table()
            redis_addr_table["host"] = halfstack.redis_addr.face.host
            redis_addr_table["port"] = halfstack.redis_addr.face.port
            data["redis"]["addr"] = redis_addr_table  # ty: ignore[invalid-assignment]

            data["proxy_worker"]["coordinator_endpoint"] = (  # ty: ignore[invalid-assignment]
                f"http://{service.appproxy_coordinator_addr.bind.host}:{service.appproxy_coordinator_addr.bind.port}"
            )

            api_bind_addr_table = tomlkit.inline_table()
            api_bind_addr_table["host"] = service.appproxy_tcp_worker_addr.bind.host
            api_bind_addr_table["port"] = service.appproxy_tcp_worker_addr.bind.port
            data["proxy_worker"]["api_bind_addr"] = api_bind_addr_table  # ty: ignore[invalid-assignment]

            api_advertised_addr_table = tomlkit.inline_table()
            api_advertised_addr_table["host"] = public_facing_address
            api_advertised_addr_table["port"] = service.appproxy_tcp_worker_addr.bind.port
            data["proxy_worker"]["api_advertised_addr"] = api_advertised_addr_table  # ty: ignore[invalid-assignment]

            data["secrets"]["api_secret"] = service.appproxy_api_secret  # ty: ignore[invalid-assignment]
            data["secrets"]["jwt_secret"] = service.appproxy_jwt_secret  # ty: ignore[invalid-assignment]
            data["permit_hash"]["secret"] = service.appproxy_permit_hash_secret  # ty: ignore[invalid-assignment]

            if tls_advertised:
                data["proxy_worker"]["tls_advertised"] = True  # ty: ignore[invalid-assignment]

            data["proxy_worker"]["frontend_mode"] = frontend_mode.value  # ty: ignore[invalid-assignment]

            if frontend_mode == FrontendMode.WILDCARD:
                if "port_proxy" in data["proxy_worker"]:  # ty: ignore[unsupported-operator]
                    del data["proxy_worker"]["port_proxy"]  # ty: ignore[not-subscriptable]
                api_advertised_addr_table = tomlkit.inline_table()
                api_advertised_addr_table["host"] = app_address
                api_advertised_addr_table["port"] = advertised_port
                data["proxy_worker"]["api_advertised_addr"] = api_advertised_addr_table  # ty: ignore[invalid-assignment]
                if wildcard_domain:
                    wildcard_table = tomlkit.table()
                    wildcard_table["domain"] = wildcard_domain
                    bind_addr_table = tomlkit.inline_table()
                    bind_addr_table["host"] = "0.0.0.0"
                    bind_addr_table["port"] = 10550
                    wildcard_table["bind_addr"] = bind_addr_table
                    wildcard_table["advertised_port"] = advertised_port
                    wildcard_table.add(tomlkit.nl())
                    data["proxy_worker"]["wildcard_domain"] = wildcard_table  # ty: ignore[invalid-assignment]
            else:
                data["proxy_worker"]["port_proxy"]["advertised_host"] = public_facing_address  # ty: ignore[invalid-assignment, not-subscriptable]
        with tcp_worker_conf.open("w") as fp:
            tomlkit.dump(data, fp)

        # Alembic migration config
        alembic_cfg = self.copy_config("alembic-appproxy.ini")
        self.sed_in_place_multi(
            alembic_cfg,
            [
                (
                    "localhost:8100",
                    f"{halfstack.postgres_addr.face.host}:{halfstack.postgres_addr.face.port}",
                ),
                (
                    re.compile(r"^#?sqlalchemy.url\s*=.*", flags=re.MULTILINE),
                    f"sqlalchemy.url = postgresql+asyncpg://appproxy:develove@{halfstack.postgres_addr.face.host}:{halfstack.postgres_addr.face.port}/appproxy",
                ),
            ],
        )
        if self.install_variable.otel_endpoint:
            for conf in (coord_conf, worker_conf):
                self.sed_in_place(
                    conf,
                    'endpoint = "http://127.0.0.1:4317"',
                    f'endpoint = "{self.install_variable.otel_endpoint}"',
                )
        for conf in (coord_conf, worker_conf):
            self.enable_observability_in_toml(conf)

    async def configure_client(self) -> None:
        # TODO: add an option to generate keypairs
        base_path = self.install_info.base_path
        service = self.install_info.service_config
        current_shell = os.environ.get("SHELL", "sh")
        with self.resource_path("ai.backend.install.seeds", "examples/manager") as example_seeds:
            users = self.read_seed_items(example_seeds, "user")
        for user in users:
            username = user["username"]
            for keypair in user.get("keypairs", []):
                with (base_path / f"env-local-{username}-api.sh").open("w") as fp:
                    print("# Directly access to the manager using API keypair (admin)", file=fp)
                    print(
                        "export"
                        f" BACKEND_ENDPOINT=http://{service.manager_addr.face.host}:{service.manager_addr.face.port}/",
                        file=fp,
                    )
                    print("export BACKEND_ENDPOINT_TYPE=api", file=fp)
                    print(f"export BACKEND_ACCESS_KEY={keypair['access_key']}", file=fp)
                    print(f"export BACKEND_SECRET_KEY={keypair['secret_key']}", file=fp)
        for user in users:
            username = user["username"]
            with (base_path / f"env-local-{username}-session.sh").open("w") as fp:
                print(
                    "# Indirectly access to the manager via the web server using a cookie-based"
                    " login session",
                    file=fp,
                )
                print(
                    "export"
                    f" BACKEND_ENDPOINT=http://{service.webserver_addr.face.host}:{service.webserver_addr.face.port}/",
                    file=fp,
                )
                print("export BACKEND_ENDPOINT_TYPE=session", file=fp)
                if current_shell == "fish":
                    print("set -e BACKEND_ACCESS_KEY", file=fp)
                    print("set -e BACKEND_SECRET_KEY", file=fp)
                else:
                    print("unset BACKEND_ACCESS_KEY", file=fp)
                    print("unset BACKEND_SECRET_KEY", file=fp)
                client_executable = self.mangle_pkgname("client")
                print(
                    f"""echo 'Run `./{client_executable} login` to activate a login session.'""",
                    file=fp,
                )
                print(f"""echo 'Your email: {user["email"]}'""", file=fp)
                print(f"""echo 'Your password: {user["password"]}'""", file=fp)

    def _resolve_harbor_hostname(self, public_facing_address: str) -> str:
        """
        Pick a Harbor hostname that Harbor's ``prepare`` script will accept.

        Harbor explicitly rejects loopback addresses (``127.0.0.1`` /
        ``localhost``) and ``0.0.0.0``. When ``--public-facing-address`` is
        one of those (the dev-installer default is ``127.0.0.1``), fall back
        to ``host.docker.internal`` so Harbor still gets a reachable name on
        Docker Desktop / OrbStack hosts. Users can override the choice with
        ``--harbor-hostname``.
        """
        override = self.install_variable.harbor_hostname
        if override:
            return override
        if public_facing_address in ("127.0.0.1", "0.0.0.0", "localhost"):
            return "host.docker.internal"
        return public_facing_address

    async def configure_harbor(self) -> None:
        """
        Configure and install a local Harbor container registry.

        Downloads the Harbor offline installer archive, extracts it into
        ``<base_path>/harbor``, writes ``harbor.yml`` from the bundled template
        (replacing ``hostname``/``http port``/``admin password``/``data_volume``
        placeholders), and runs Harbor's own ``install.sh`` which in turn
        generates the working ``docker-compose.yml`` and config files for the
        core, portal, registry, jobservice, and database containers.

        The generated ``docker-compose.yml`` can then be managed with
        ``docker compose -f harbor/docker-compose.yml up -d`` or via the
        ``./dev harbor start/stop`` helpers.
        """
        service = self.install_info.service_config
        harbor = service.harbor
        if harbor is None:
            return

        base_path = self.install_info.base_path
        harbor_dir = base_path / "harbor"
        harbor_data_dir = base_path / "var" / "harbor"
        harbor_data_dir.mkdir(parents=True, exist_ok=True)

        if harbor.admin_password == "Harbor12345":
            self.log.write(
                Text.from_markup(
                    "[yellow]WARNING: using the well-known default Harbor admin "
                    "password 'Harbor12345'. Override with --harbor-admin-password "
                    "for anything beyond a throwaway dev box.[/]"
                )
            )

        # If a previous Harbor install has containers running, refusing to
        # re-prepare under them prevents desync between the on-disk compose
        # project and the running state (and avoids accidentally tearing
        # down a Harbor that this run did not start).
        if (
            harbor_dir / "docker-compose.yml"
        ).exists() and await self._harbor_compose_has_running_containers(harbor_dir):
            self.log.write(
                Text.from_markup(
                    "[yellow]Existing Harbor containers detected — leaving the "
                    "current installation in place. Run [bold]./dev harbor stop[/] "
                    "and re-run the installer to refresh the configuration.[/]"
                )
            )
            await self._register_local_harbor_registry(harbor)
            return

        download_uri = self.install_variable.harbor_download_uri
        expected_sha256 = self.install_variable.harbor_download_sha256
        archive_path = base_path / Path(download_uri).name

        # 1) Download the Harbor offline installer archive if not already present.
        if not archive_path.exists():
            self.log_header(f"Downloading Harbor offline installer from {download_uri}")
            exit_code = await self.run_exec(
                ["curl", "-fL", "--output", str(archive_path), download_uri],
                cwd=base_path,
            )
            if exit_code != 0:
                raise RuntimeError(
                    f"Harbor download failed (curl exit {exit_code}); URL: {download_uri}"
                )
        else:
            self.log.write(
                Text.from_markup(
                    f"Using cached Harbor installer archive at [bold]{archive_path}[/]"
                )
            )

        # 2) Verify the archive against a pinned SHA-256 when one is configured.
        #    Upstream Harbor publishes only MD5 sums, so the digest must be
        #    provided by the operator (--harbor-download-sha256). When unset
        #    we skip the check and surface a one-line warning rather than
        #    silently trusting the download.
        if expected_sha256:
            self.log_header("Verifying Harbor archive SHA-256...")
            actual_sha256 = await self._sha256_file(archive_path)
            if actual_sha256.lower() != expected_sha256.lower():
                raise RuntimeError(
                    f"Harbor archive SHA-256 mismatch: expected {expected_sha256}, "
                    f"got {actual_sha256}. Refusing to extract a potentially "
                    f"tampered archive at {archive_path}."
                )
            self.log.write(Text.from_markup(f"[green]SHA-256 OK[/] [dim]({actual_sha256})[/]"))
        else:
            self.log.write(
                Text.from_markup(
                    "[yellow]No --harbor-download-sha256 supplied; skipping "
                    "archive integrity check. Pass an expected digest to enable "
                    "verification.[/]"
                )
            )

        # 3) Replace the installer directory atomically so that scripts/configs
        #    from a previous (possibly different-version) archive do not linger.
        #    data_volume lives at <base_path>/var/harbor and is outside
        #    harbor_dir, so wiping harbor_dir does not touch persistent data.
        if harbor_dir.exists():
            shutil.rmtree(harbor_dir)
        harbor_dir.mkdir(parents=True, exist_ok=True)

        self.log_header("Extracting Harbor installer archive...")
        with tempfile.TemporaryDirectory(prefix="bai-harbor-") as extract_root:
            extract_path = Path(extract_root)
            exit_code = await self.run_exec(
                ["tar", "-xzf", str(archive_path), "-C", str(extract_path)],
                cwd=base_path,
            )
            if exit_code != 0:
                raise RuntimeError(
                    f"Harbor archive extraction failed (tar exit {exit_code}); archive may be corrupt: {archive_path}"
                )
            # The tarball extracts into a top-level ``harbor/`` directory.
            extracted_harbor_dir = extract_path / "harbor"
            if not extracted_harbor_dir.is_dir():
                raise RuntimeError(
                    f"Harbor archive did not contain a top-level 'harbor/' directory: {archive_path}"
                )
            for child in extracted_harbor_dir.iterdir():
                dest = harbor_dir / child.name
                if child.is_dir():
                    shutil.copytree(child, dest)
                else:
                    shutil.copy2(child, dest)

        # 4) Load Harbor's bundled ``harbor.yml.tmpl`` using ruamel.yaml
        #    (round-trip mode) so we can modify only the fields we care about
        #    while preserving comments and structure — mirroring the tomlkit
        #    pattern used for other service configs.
        self.log_header("Writing harbor.yml configuration...")
        harbor_template = harbor_dir / "harbor.yml.tmpl"
        if not harbor_template.exists():
            raise RuntimeError(
                f"Harbor template not found at {harbor_template}; archive may be corrupt."
            )
        yaml = YAML()
        yaml.preserve_quotes = True
        with harbor_template.open("r", encoding="utf-8") as fp:
            harbor_config = yaml.load(fp)
        harbor_config["hostname"] = harbor.hostname
        harbor_config["http"]["port"] = harbor.http_port
        harbor_config["harbor_admin_password"] = harbor.admin_password
        harbor_config["database"]["password"] = harbor.admin_password
        harbor_config["data_volume"] = str(harbor_data_dir)
        # Drop the https section entirely so that ``prepare`` does not require
        # certificate files. The template keeps it commented out by default,
        # but be defensive in case a newer archive enables it.
        if "https" in harbor_config:
            del harbor_config["https"]
        with (harbor_dir / "harbor.yml").open("w", encoding="utf-8") as fp:
            yaml.dump(harbor_config, fp)

        # 5) Load the bundled service images (``harbor.<version>.tar.gz``)
        #    so the prepare container — and any later ``./dev harbor start`` —
        #    can run without an internet round-trip.
        image_tarballs = sorted(harbor_dir.glob("harbor.*.tar.gz"))
        if image_tarballs:
            self.log_header("Loading bundled Harbor images into docker...")
            for image_tarball in image_tarballs:
                exit_code = await self.run_exec(
                    [*self.docker_sudo, "docker", "load", "-i", str(image_tarball)],
                    cwd=harbor_dir,
                )
                if exit_code != 0:
                    raise RuntimeError(
                        f"docker load failed for {image_tarball.name} (exit {exit_code})."
                    )

        # 6) Run Harbor's ``prepare`` script directly to generate
        #    docker-compose.yml and supporting service configs. We deliberately
        #    avoid ``install.sh`` because it also runs ``docker compose up`` —
        #    we manage Harbor's lifecycle via ``./dev harbor start|stop``, and
        #    bringing containers up here would force a ``docker compose down``
        #    that could tear down a Harbor someone else started.
        self.log_header("Running Harbor prepare script...")
        prepare_script = harbor_dir / "prepare"
        if not prepare_script.exists():
            raise RuntimeError(
                f"Harbor prepare script not found at {prepare_script}; archive may be corrupt."
            )
        exit_code = await self.run_exec(
            ["bash", "prepare"],
            cwd=harbor_dir,
        )
        if exit_code != 0:
            raise RuntimeError(
                f"Harbor prepare failed (exit {exit_code}); check the log above for details."
            )

        # 7) Register the local Harbor as a Backend.AI container registry so
        #    images can be scanned/pulled from it without an extra manual step.
        await self._register_local_harbor_registry(harbor)

        self.log.write(
            Text.from_markup(
                f"[green]Harbor is configured.[/] "
                f"Start it with [bold]./dev harbor start[/] and access it at "
                f"[bold]http://{harbor.hostname}:{harbor.http_port}[/]"
            )
        )

    async def _harbor_compose_has_running_containers(self, harbor_dir: Path) -> bool:
        """Return True if ``docker compose ps -q`` in ``harbor_dir`` lists any
        container IDs. Used to detect a previously-installed Harbor that is
        currently up, so the installer can refuse to re-prepare under it."""
        proc = await asyncio.create_subprocess_exec(
            *self.docker_sudo,
            "docker",
            "compose",
            "ps",
            "-q",
            cwd=str(harbor_dir),
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
        stdout, _ = await proc.communicate()
        return proc.returncode == 0 and bool(stdout.strip())

    @staticmethod
    async def _sha256_file(path: Path) -> str:
        """Compute the SHA-256 of ``path`` off the event loop."""

        def _digest() -> str:
            h = hashlib.sha256()
            with path.open("rb") as fp:
                for chunk in iter(lambda: fp.read(1024 * 1024), b""):
                    h.update(chunk)
            return h.hexdigest()

        return await asyncio.to_thread(_digest)

    async def _register_local_harbor_registry(self, harbor: HarborOptions) -> None:
        """
        Register the freshly configured local Harbor as a Backend.AI
        ``container_registries`` row (with admin credentials) so it shows up
        immediately in the manager API/UI without manual registration.

        The seed uses ``uuid5(NAMESPACE_URL, harbor_url)`` for the row ID
        so re-running the installer does not create duplicate rows — an
        existing row is skipped by ``mgr seed apply``.
        """
        harbor_url = f"http://{harbor.hostname}:{harbor.http_port}"
        # The registry name becomes the prefix of every image canonical
        # (``{registry_name}/{image}:{tag}``) that docker pushes/pulls
        # against, so it must be the actual reachable ``host:port`` — a bare
        # label without a dot or colon would be parsed by docker as a Docker
        # Hub namespace.
        registry_name = f"{harbor.hostname}:{harbor.http_port}"
        project = "library"
        registry_id = str(uuid.uuid5(uuid.NAMESPACE_URL, f"{harbor_url}/{project}"))
        seed_path = self.install_info.base_path / "harbor" / "container-registry-seed.yaml"
        self.write_seed_file(
            seed_path,
            "container_registry",
            [
                {
                    "id": registry_id,
                    "registry_name": registry_name,
                    "url": harbor_url,
                    "type": "harbor2",
                    "project": project,
                    "username": "admin",
                    "password": harbor.admin_password,
                    "ssl_verify": False,
                }
            ],
        )
        with self.resource_path("ai.backend.install.seeds", "manager") as manager_seeds:
            default_domain_id = self.read_default_domain_id(manager_seeds)
        relation_seed_path = (
            self.install_info.base_path / "harbor" / "domain-container-registry-seed.yaml"
        )
        self.write_seed_file(
            relation_seed_path,
            "domain_container_registry",
            [{"domain_id": default_domain_id, "registry_id": registry_id}],
        )
        self.log_header("Registering local Harbor as a Backend.AI container registry...")
        await self.run_manager_cli([
            "mgr",
            "seed",
            "apply",
            str(seed_path),
            str(relation_seed_path),
        ])

    async def dump_install_info(self) -> None:
        self.log_header("Dumping the installation configs...")
        base_path = self.install_info.base_path
        etcd_dump = dict(await self.etcd_get_json(""))  # conv chainmap to normal dict
        etcd_dump_path = base_path / "etcd.installed.json"
        etcd_dump_path.write_text(json.dumps(etcd_dump))
        self.log.write(
            Text.from_markup(f"stored the etcd configuration as [bold]{etcd_dump_path}[/]")
        )
        install_info_path = Path.cwd() / "INSTALL-INFO"
        install_info_path.write_text(self.install_info.model_dump_json())
        self.log.write(
            Text.from_markup(f"stored the installation info as [bold]{install_info_path}[/]")
        )

    async def get_db_connection(self) -> asyncpg.Connection:
        halfstack = self.install_info.halfstack_config
        return await asyncpg.connect(
            host=halfstack.postgres_addr.face.host,
            port=halfstack.postgres_addr.face.port,
            user=halfstack.postgres_user,
            password=halfstack.postgres_password,
            database="backend",
        )

    async def prepare_local_vfolder_host(self) -> None:
        await self._prepare_local_vfolder_files()
        await self._grant_local_vfolder_host()

    async def _prepare_local_vfolder_files(self) -> None:
        service = self.install_info.service_config
        volume_root = Path(self.install_info.base_path / service.vfolder_relpath)
        volume_root.mkdir(parents=True, exist_ok=True)
        await asyncio.sleep(0)
        Path(volume_root / "version.txt").write_text("3")
        scratch_root = Path(self.install_info.base_path / "scratches")
        scratch_root.mkdir(parents=True, exist_ok=True)
        await asyncio.sleep(0)

    async def _grant_local_vfolder_host(self) -> None:
        async with aiotools.closing_async(await self.get_db_connection()) as conn:  # ty: ignore[invalid-context-manager]
            default_vfolder_host_perms = [
                "create-vfolder",
                "modify-vfolder",
                "delete-vfolder",
                "mount-in-session",
                "upload-file",
                "download-file",
                "invite-others",
                "set-user-specific-permission",
            ]
            update_arg = json.dumps({"local:volume1": default_vfolder_host_perms})
            await conn.execute(
                "UPDATE domains SET allowed_vfolder_hosts = $1::jsonb;",
                update_arg,
            )
            await conn.execute(
                "UPDATE groups SET allowed_vfolder_hosts = $1::jsonb;",
                update_arg,
            )
            await conn.execute(
                "UPDATE keypair_resource_policies SET allowed_vfolder_hosts = $1::jsonb;",
                update_arg,
            )
            await conn.execute(
                "UPDATE vfolders SET host = $1;",
                "local:volume1",
            )

    async def alias_image(self, alias: str, target_ref: str, arch: str) -> None:
        await self.run_manager_cli([
            "mgr",
            "image",
            "alias",
            alias,
            target_ref,
            arch,
        ])

    async def populate_images(self) -> None:
        data: Any
        for image_source in self.dist_info.image_sources:
            match image_source:
                case ImageSource.BACKENDAI_REGISTRY:
                    self.log_header(
                        "Scanning and pulling configured Backend.AI container images..."
                    )

                    data = {
                        "docker": {
                            "image": {
                                "auto_pull": "tag",
                            },
                        },
                    }
                    await self.etcd_put_json("config", data)

                    await self.run_manager_cli(["mgr", "image", "rescan", "cr.backend.ai"])
                    if self.os_info.platform in (Platform.LINUX_ARM64, Platform.MACOS_ARM64):
                        await self.alias_image(
                            "python",
                            "cr.backend.ai/stable/python:3.13-ubuntu24.04-arm64",
                            "aarch64",
                        )
                    else:
                        await self.alias_image(
                            "python",
                            "cr.backend.ai/stable/python:3.13-ubuntu24.04-amd64",
                            "x86_64",
                        )

                    if self.install_info.service_config.sftp_agent is not None:
                        # Pre-pull the SFTP server image so the first SFTP
                        # session does not stall on a cold image fetch. The
                        # tag is single-arch (multi-arch manifest); the
                        # registered metadata also makes it resolvable for
                        # storage-proxy when routing SFTP upload sessions.
                        sftp_image_ref = "cr.backend.ai/stable/sftp-server:24.04-ubuntu24.04"
                        await self.run_exec([
                            *self.docker_sudo,
                            "docker",
                            "pull",
                            sftp_image_ref,
                        ])
                case ImageSource.DOCKER_HUB:
                    self.log_header(
                        "Scanning and pulling configured Docker Hub container images..."
                    )
                    data = {
                        "docker": {
                            "image": {
                                "auto_pull": "tag",
                            },
                        },
                    }
                    await self.etcd_put_json("config", data)

                    for ref in self.dist_info.image_refs:
                        await self.run_manager_cli(["mgr", "image", "rescan", ref])
                        await self.run_exec([*self.docker_sudo, "docker", "pull", ref])
                case ImageSource.LOCAL_DIR:
                    self.log_header("Populating local container images...")
                    for src in self.dist_info.image_payloads:
                        # TODO: Ensure src.ref
                        await self.run_exec([
                            *self.docker_sudo,
                            "docker",
                            "load",
                            "-i",
                            str(src.file),
                        ])
                case ImageSource.LOCAL_REGISTRY:
                    raise NotImplementedError


class DevContext(Context):
    @override
    def hydrate_install_info(self) -> InstallInfo:
        public_facing_address = self.install_variable.public_facing_address
        return self._build_install_info(
            install_type=InstallType.SOURCE,
            base_path=Path.cwd(),
            local_proxy_port=5050,
            loopback_aliases=("127.0.0.1", "localhost"),
            harbor=(
                HarborOptions(
                    hostname=self._resolve_harbor_hostname(public_facing_address),
                    http_port=self.install_variable.harbor_http_port,
                    admin_password=self.install_variable.harbor_admin_password,
                )
                if self.install_variable.with_harbor
                else None
            ),
            sftp_agent=(
                SftpAgentOptions(
                    rpc_addr=ServerAddr(HostPortPair("127.0.0.1", 6013)),
                    watcher_addr=ServerAddr(HostPortPair("127.0.0.1", 6015)),
                    sock_port=6017,
                    ipc_base_path="ipc/agent-sftp",
                    var_base_path="var/agent-sftp",
                    scaling_group="upload",
                )
                if self.install_variable.with_sftp_agent
                else None
            ),
        )

    @override
    async def check_prerequisites(self) -> None:
        await super().check_prerequisites()
        await install_git_lfs(self)
        await pull_git_lfs(self)
        await install_git_hooks(self)
        local_execution_root_dir = await get_preferred_pants_local_exec_root(self)
        await bootstrap_pants(self, local_execution_root_dir)

    async def install(self) -> None:
        await pants_export(self)
        await install_editable_webui(self)
        await self.install_halfstack()

    async def configure(self) -> None:
        self.log_header("Configuring manager...")
        await self.configure_manager()

        # Manager schema must exist before updating scaling_groups
        self.log_header("Initializing manager database schema...")
        await self.run_manager_cli(["mgr", "schema", "oneshot"])

        self.log_header("Configuring agent...")
        await self.configure_agent()

        if self.install_variable.with_sftp_agent:
            self.log_header("Configuring dedicated SFTP agent...")
            await self.configure_sftp_agent()

        self.log_header("Initializing app-proxy database...")
        await self.install_appproxy_db()

        self.log_header("Configuring storage-proxy...")
        await self.configure_storage_proxy()

        self.log_header("Configuring webserver and webui...")
        await self.configure_webserver()
        await self.configure_webui()

        self.log_header("Loading seeds...")
        await self.load_seeds()

        self.log_header("Configuring app-proxy...")
        await self.configure_appproxy()

        self.log_header("Generating client environ configs...")
        await self.configure_client()

        if self.install_variable.with_harbor:
            self.log_header("Configuring local Harbor registry...")
            await self.configure_harbor()

        self.log_header("Preparing vfolder volumes...")
        await self.prepare_local_vfolder_host()


class PackageContext(Context):
    @override
    def hydrate_install_info(self) -> InstallInfo:
        return self._build_install_info(
            install_type=InstallType.PACKAGE,
            base_path=self.dist_info.target_path,
            local_proxy_port=15050,
            loopback_aliases=("127.0.0.1", "0.0.0.0"),
        )

    @override
    async def check_prerequisites(self) -> None:
        await super().check_prerequisites()
        if self.install_variable.with_harbor:
            raise PrerequisiteError(
                "--with-harbor is supported only in DEVELOP/SOURCE install modes; "
                "package mode does not provision a local Harbor registry."
            )

    async def _validate_checksum(self, pkg_path: Path, csum_path: Path) -> None:
        proc = await asyncio.create_subprocess_exec(
            *["shasum", "-a", "256", "-c", csum_path.name],
            stdout=asyncio.subprocess.DEVNULL,
            stderr=asyncio.subprocess.DEVNULL,
            cwd=csum_path.parent,
        )
        exit_code = await proc.wait()
        if exit_code == 0:
            return
        raise RuntimeError(
            f"Failed to validate the checksum of {pkg_path}. "
            "Please check the install media and retry after removing it."
        )

    async def _fetch_package(self, name: str, vpane: Vertical) -> None:
        pkg_name = self.mangle_pkgname(name)
        dst_path = self.dist_info.target_path / pkg_name
        pkg_url = f"https://github.com/lablup/backend.ai/releases/download/{self.dist_info.version}/{pkg_name}"
        self.log.write(f"Downloading {pkg_url}...")
        item = ProgressItem(f"[blue](download)[/] {pkg_name}")
        await vpane.mount(item)
        progress = item.get_child_by_type(ProgressBar)
        async with self.wget_sema:
            await wget(pkg_url, dst_path, progress)

    async def _fetch_checksums(self, vpane: Vertical) -> None:
        csum_url = f"https://github.com/lablup/backend.ai/releases/download/{self.dist_info.version}/checksum.txt"
        dst_path = self.dist_info.target_path / "checksum.txt"
        self.log.write(f"Downloading {csum_url}...")
        item = ProgressItem("[blue](download)[/] checksum.txt")
        await vpane.mount(item)
        progress = item.get_child_by_type(ProgressBar)
        async with self.wget_sema:
            await wget(csum_url, dst_path, progress)

    async def _verify_package(self, name: str, *, fat: bool) -> None:
        pkg_name = self.mangle_pkgname(name, fat=fat)
        dst_path = self.dist_info.target_path / pkg_name
        self.log.write(f"Verifying {dst_path} ...")
        csum_path = self.dist_info.target_path / "checksum.txt"

        csum_line: str = ""
        with csum_path.open() as f:
            lines = f.readlines()
            for line in lines:
                if pkg_name in line:
                    csum_line = line
                    break
            else:
                raise ValueError(f"Checksum for {pkg_name} not found in {csum_path}")

        individual_csum_path = dst_path.with_name(pkg_name + ".sha256")
        with individual_csum_path.open("w") as f:
            f.write(csum_line)

        await self._validate_checksum(dst_path, individual_csum_path)
        individual_csum_path.unlink()
        dst_path.chmod(0o755)
        dst_path.rename(dst_path.with_name(f"backendai-{name}"))

    async def _install_package(self, name: str, vpane: Vertical, *, fat: bool) -> None:
        self.dist_info.target_path.mkdir(parents=True, exist_ok=True)
        pkg_name = self.mangle_pkgname(name, fat=fat)
        src_path = self.dist_info.package_dir / pkg_name
        dst_path = self.dist_info.target_path / pkg_name
        item = ProgressItem(f"[blue](install)[/] {pkg_name}")
        await vpane.mount(item)
        progress = item.get_child_by_type(ProgressBar)
        progress.update(total=src_path.stat().st_size)
        async with (
            aiofiles.open(src_path, "rb") as src,
            aiofiles.open(dst_path, "wb") as dst,
        ):
            while True:
                chunk = await src.read(1048576)
                if not chunk:
                    break
                await dst.write(chunk)
                progress.advance(len(chunk))
        loop = asyncio.get_running_loop()
        await loop.run_in_executor(
            None,
            partial(
                shutil.copy,
                src_path.with_name(pkg_name + ".sha256"),
                dst_path.with_name(pkg_name + ".sha256"),
            ),
        )

    async def install(self) -> None:
        vpane = Vertical(id="download-status")
        await self.log.mount(vpane)
        try:
            match self.dist_info.package_source:
                case PackageSource.GITHUB_RELEASE:
                    # Download (NOTE: we always use the lazy version here)
                    # In this case, we download the packages directly into the target path.
                    self.log_header(
                        f"Downloading prebuilt packages into {self.dist_info.target_path}..."
                    )
                    async with asyncio.TaskGroup() as tg:
                        tg.create_task(self._fetch_package("manager", vpane))
                        tg.create_task(self._fetch_package("agent", vpane))
                        tg.create_task(self._fetch_package("agent-watcher", vpane))
                        tg.create_task(self._fetch_package("webserver", vpane))
                        tg.create_task(self._fetch_package("appproxy-coordinator", vpane))
                        tg.create_task(self._fetch_package("appproxy-worker", vpane))
                        tg.create_task(self._fetch_package("storage-proxy", vpane))
                        tg.create_task(self._fetch_package("client", vpane))
                        tg.create_task(self._fetch_checksums(vpane))
                    # Verify the checksums of the downloaded packages.
                    await self._verify_package("manager", fat=False)
                    await self._verify_package("agent", fat=False)
                    await self._verify_package("agent-watcher", fat=False)
                    await self._verify_package("webserver", fat=False)
                    await self._verify_package("appproxy-coordinator", fat=False)
                    await self._verify_package("appproxy-worker", fat=False)
                    await self._verify_package("storage-proxy", fat=False)
                    await self._verify_package("client", fat=False)
                case PackageSource.LOCAL_DIR:
                    # Use the local files.
                    # Copy the packages into the target path.
                    self.log_header(f"Installing packages into {self.dist_info.target_path}...")
                    await self._install_package("manager", vpane, fat=self.dist_info.use_fat_binary)
                    await self._install_package("agent", vpane, fat=self.dist_info.use_fat_binary)
                    await self._install_package(
                        "agent-watcher", vpane, fat=self.dist_info.use_fat_binary
                    )
                    await self._install_package(
                        "webserver", vpane, fat=self.dist_info.use_fat_binary
                    )
                    await self._install_package(
                        "appproxy-coordinator", vpane, fat=self.dist_info.use_fat_binary
                    )
                    await self._install_package(
                        "appproxy-worker", vpane, fat=self.dist_info.use_fat_binary
                    )
                    await self._install_package(
                        "storage-proxy", vpane, fat=self.dist_info.use_fat_binary
                    )
                    await self._install_package("client", vpane, fat=self.dist_info.use_fat_binary)
                    # Verify the checksums.
                    await self._verify_package("manager", fat=self.dist_info.use_fat_binary)
                    await self._verify_package("agent", fat=self.dist_info.use_fat_binary)
                    await self._verify_package("agent-watcher", fat=self.dist_info.use_fat_binary)
                    await self._verify_package("webserver", fat=self.dist_info.use_fat_binary)
                    await self._verify_package(
                        "appproxy-coordinator", fat=self.dist_info.use_fat_binary
                    )
                    await self._verify_package("appproxy-worker", fat=self.dist_info.use_fat_binary)
                    await self._verify_package("storage-proxy", fat=self.dist_info.use_fat_binary)
                    await self._verify_package("client", fat=self.dist_info.use_fat_binary)
        finally:
            vpane.remove()
        self.log_header("Installing databases (halfstack)...")
        await self.install_halfstack()

    async def configure(self) -> None:
        self.log_header("Configuring manager...")
        await self.configure_manager()

        # Manager schema must exist before seeds and the app-proxy DB step
        # update scaling_groups (mirrors the DevContext.configure() order).
        self.log_header("Initializing manager database schema...")
        await self.run_manager_cli(["mgr", "schema", "oneshot"])

        self.log_header("Configuring agent...")
        await self.configure_agent()
        self.log_header("Configuring storage-proxy...")
        await self.configure_storage_proxy()
        self.log_header("Configuring webserver and webui...")
        await self.configure_webserver()
        await self.configure_webui()
        self.log_header("Configuring app-proxy...")
        await self.install_appproxy_db()
        await self.configure_appproxy()
        self.log_header("Generating client environ configs...")
        await self.configure_client()
        self.log_header("Loading seeds...")
        await self.load_seeds()
        self.log_header("Preparing vfolder volumes...")
        await self.prepare_local_vfolder_host()


class DockerContext(Context):
    """
    Deploys the published ``lablup/backend.ai-*`` service images with docker
    compose, reusing the same configuration, schema, fixture, and image
    bootstrap steps as the package-based install.

    Contract (mirrors ``docker/README.md``) — the generated compose file
    follows the same conventions as a hand-written deployment:

    - Every service reads its config from the image's default
      ``/etc/backend.ai/*`` path via a per-file read-only mount and runs the
      image's default command.
    - Host networking is granted only to the manager and the agent (and to
      manager-cli, the installer's one-off tool); the other services run on
      the compose project's bridge network with published ports, and
      ``_fixup_bridge_service_addresses`` rewrites their generated configs:
      DB/etcd/apollo-router addresses become compose service DNS names (the halfstack
      definition is MERGED into the single generated compose file, sharing
      its "half" network, with depends_on health gating), the redis address
      is the host's public IP + published port everywhere (it is shared
      across both network profiles via etcd), the manager API address
      becomes the host's public facing address (the host-network manager
      binds 0.0.0.0), and bind addresses become ``0.0.0.0``.
    - No running service mounts the install directory. The daemon-visible
      state lives under fixed system paths with host==container path parity:
      ``/var/lib/backend.ai`` + ``/tmp/backend.ai`` (agent) and
      ``/vfroot/local`` (agent + storage-proxy; the volume dir is chowned to
      the installing user by a root one-off). Only manager-cli — the
      installer's one-off tool — mounts the install directory, for fixture
      files (keeping ``working_dir`` there for relative-path CLI
      invocations). The manager exchanges the RPC keypair through
      ``<base_path>/fixtures`` mounted at ``/app/fixtures``.
    - The storage-proxy runs as the installing user (uid/gid substituted into
      the template), matching PACKAGE-mode file ownership.
    - One-off management commands run through ``docker compose run`` using
      the same images, with host paths passed as arguments bind-mounted
      read-only on demand — paths already covered by the service's parity
      mount are skipped.
    """

    # Bundled template resource name; the rendered+merged deployment file is
    # written under the de-facto standard name so a bare `docker compose`
    # from the install directory addresses the deployment without -f.
    SERVICES_COMPOSE_TEMPLATE = "docker-compose.services.yml"
    SERVICES_COMPOSE_FILENAME = "docker-compose.yaml"
    HALFSTACK_COMPOSE_FILENAME = "docker-compose.halfstack.current.yml"
    # Fixed system paths for the daemon-visible state, so NO service has to
    # bind-mount the (home-directory-resident) install directory:
    # - /var/lib/backend.ai: agent scratches / plugin var state / image
    #   commits / krunner share (root-owned; the agent runs as root)
    # - /tmp/backend.ai: agent<->kernel IPC sockets
    # - /vfroot/local/volume1: the local vfolder volume (chowned to the
    #   installing user for the non-root storage-proxy by a root one-off)
    SYSTEM_STATE_PATH = Path("/var/lib/backend.ai")
    SYSTEM_TMP_PATH = Path("/tmp/backend.ai")
    VFROOT_MOUNT_PATH = Path("/vfroot/local")
    VFROOT_VOLUME_PATH = Path("/vfroot/local/volume1")
    # Must match the agent image entrypoint's krunner share location
    # (env-overridable there via BACKENDAI_KRUNNER_SHARED; the entrypoint
    # fails fast when the share is not mounted). Covered by the
    # SYSTEM_STATE_PATH mount of the agent.
    KRUNNER_SHARED_PATH = Path("/var/lib/backend.ai/krunner")
    # In-container target of the <base_path>/alembic.ini mount on manager and
    # manager-cli; /app is the image WORKDIR, so `mgr schema` finds it with
    # the default `-f alembic.ini` inside the manager container.
    ALEMBIC_INI_MOUNT = "/app/alembic.ini"
    # Compose service DNS names of the halfstack members (same project via
    # the include: in the services compose file); bridge services address
    # them with the CONTAINER-side ports, not the host-published ones.
    HALF_DB = "backendai-half-db"
    HALF_ETCD = "backendai-half-etcd"
    HALF_APOLLO = "backendai-half-apollo-router"
    HALF_OTEL = "backendai-half-otel-collector"

    # Halfstack service names active under the current profiles, recorded
    # when the merged compose file is generated; consumed by
    # _start_halfstack() to start only the halfstack members.
    _halfstack_service_names: list[str] | None = None

    @override
    def hydrate_install_info(self) -> InstallInfo:
        info = self._build_install_info(
            install_type=InstallType.DOCKER,
            base_path=self.dist_info.target_path.resolve(),
            local_proxy_port=15050,
            loopback_aliases=("127.0.0.1", "0.0.0.0"),
        )
        service = info.service_config
        # The redis address is consumed from BOTH network profiles — the
        # host-network manager/agent and the bridge services read it from
        # their generated configs — so its face
        # must be reachable from both: the host's public IP with the
        # host-published port.
        halfstack = info.halfstack_config
        if halfstack.redis_addr is not None:
            halfstack.redis_addr = ServerAddr(
                bind=halfstack.redis_addr.bind,
                face=HostPortPair(
                    self.install_variable.public_facing_address,
                    halfstack.redis_addr.bind.port,
                ),
            )
        # The agent hands these paths to the host Docker daemon as kernel
        # bind-mount sources, so they must be absolute paths under the fixed
        # system mounts (NOT the install directory, which no service mounts
        # wholesale).
        service.agent_ipc_base_path = str(self.SYSTEM_TMP_PATH / "ipc" / "agent")
        # var-base-path is the mount root itself: plugin state dirs live as
        # siblings of scratches/, commit/, and krunner/ under the single
        # /var/lib/backend.ai mount of the agent container.
        service.agent_var_base_path = str(self.SYSTEM_STATE_PATH)
        # The storage-proxy's IPC sockets are consumed by nothing outside its
        # own container, so an absolute container-local path suffices (its
        # non-root user can always write under the container's /tmp).
        service.storage_proxy_ipc_base_path = str(self.SYSTEM_TMP_PATH / "ipc" / "storage-proxy")
        return info

    @override
    async def check_prerequisites(self) -> None:
        await super().check_prerequisites()
        if self.os_info.distro == "Darwin":
            raise PrerequisiteError(
                "DOCKER install mode requires a Linux host: the service containers "
                "rely on host-network, host-PID, and host-cgroup semantics that "
                "Docker Desktop on macOS cannot provide.",
                instruction="Use a Linux host, or the PACKAGE install mode on macOS.",
            )
        if self.install_variable.public_facing_address in (
            "127.0.0.1",
            "localhost",
            "::1",
            "0.0.0.0",
        ):
            raise PrerequisiteError(
                "DOCKER install mode requires a non-loopback public facing "
                "address: the bridge-networked service containers reach the "
                "shared redis and the manager API through it.",
                instruction="Re-run with a routable host IP as the public facing address.",
            )
        if self.install_variable.with_harbor:
            raise PrerequisiteError(
                "--with-harbor is supported only in DEVELOP/SOURCE install modes; "
                "docker mode does not provision a local Harbor registry."
            )
        if self.install_variable.with_sftp_agent:
            raise PrerequisiteError(
                "--with-sftp-agent is not yet supported in DOCKER install mode."
            )
        if self.install_variable.accelerator is not None:
            raise PrerequisiteError(
                "The published lablup/backend.ai-* service images do not yet "
                "bundle the accelerator plugins, so --accelerator would produce "
                "a broken DOCKER-mode deployment.",
                instruction=(
                    "Install without --accelerator, or use the PACKAGE/DEVELOP "
                    "install modes for accelerator support."
                ),
            )

    def _services_compose_args(self) -> list[str]:
        # The single generated compose file carries the WHOLE deployment
        # (the halfstack definition is merged in at generation time). The
        # halfstack profile flags keep the active model complete (no orphan
        # warnings about running observability containers).
        args = ["docker", "compose"]
        for profile_arg in self._halfstack_profile_args():
            args += profile_arg.split(" ")
        args += ["-f", str(self.install_info.base_path / self.SERVICES_COMPOSE_FILENAME)]
        return args

    @override
    async def install_halfstack(self) -> None:
        # The DOCKER mode generates ONE compose file: the halfstack
        # definition the base prepare step produced is merged into the
        # rendered services template (sharing the "half" network, so the
        # bridge services reach halfstack by service DNS), and only then are
        # the halfstack members started — the service containers start later,
        # after their configs are generated.
        self.log_header("Installing halfstack...")
        await self._prepare_halfstack_files()
        self.log_header("Generating the deployment compose file...")
        compose_path = await self.generate_services_compose()
        self.log.write(Text.from_markup(f"generated [bold]{compose_path}[/]"))
        await self._start_halfstack()
        await self._enable_etcd_auth()

    @override
    def _halfstack_compose_cmd(self) -> list[str]:
        return [*self.docker_sudo, *self._services_compose_args()]

    @override
    async def _start_halfstack(self) -> None:
        if self._halfstack_service_names is None:
            raise RuntimeError("generate_services_compose() must run before starting the halfstack")
        # Start only the halfstack members of the merged compose file; the
        # backend services follow in start_services() once configured.
        halfstack_services = self._halfstack_service_names
        compose_cmd = [*self.docker_sudo, *self._services_compose_args()]
        steps: list[list[str]] = [
            [*compose_cmd, "pull", *halfstack_services],
            [*compose_cmd, "up", "-d", "--wait", "backendai-half-db"],
            [*compose_cmd, "up", "-d", "--wait", *halfstack_services],
            [*compose_cmd, "ps", *halfstack_services],
        ]
        for step in steps:
            exit_code = await self.run_exec(step)
            if exit_code != 0:
                raise RuntimeError(
                    f"Failed to start the halfstack containers (exit {exit_code}): {' '.join(step)}"
                )

    async def _run_service_cli(
        self,
        service: str,
        container_cmd: Sequence[str],
        *,
        parity_mounted: bool = True,
    ) -> int:
        """
        Run a one-off management command inside a fresh container of the given
        compose service (same image, same networking, same volumes). Host
        paths passed as arguments (e.g. fixture files extracted from the
        installer package) are bind-mounted read-only at the identical path so
        the in-container command can read them unchanged.

        ``parity_mounted`` states whether the compose service carries the
        base_path parity mount: when it does, arguments under base_path are
        already visible and are not mounted again (a duplicate mount target
        would fail); when it does not (the config-only services), base_path
        arguments get the same per-file read-only treatment as outside paths.
        """
        base_path = self.install_info.base_path
        volume_args: list[str] = []
        for arg in container_cmd:
            p = Path(arg)
            if (
                p.is_absolute()
                and p.exists()
                and (not parity_mounted or not p.is_relative_to(base_path))
            ):
                volume_args += ["-v", f"{p}:{p}:ro"]
        return await self.run_exec([
            *self.docker_sudo,
            *self._services_compose_args(),
            "run",
            "--rm",
            "--no-deps",
            "--quiet-pull",
            *volume_args,
            service,
            *container_cmd,
        ])

    @override
    async def run_manager_cli(self, cmdargs: Sequence[str]) -> None:
        # Use the dedicated non-privileged "manager-cli" service (no docker
        # socket, no restart policy; its "cli" profile keeps `up -d` from
        # starting it, while `docker compose run` ignores profile gating for
        # the explicitly named service).
        exit_code = await self._run_service_cli("manager-cli", ["backend.ai", *cmdargs])
        if exit_code != 0:
            raise RuntimeError(
                f"Manager CLI command failed (exit {exit_code}): {' '.join(cmdargs)}"
            )

    @override
    async def run_appproxy_coordinator_cli(self, cmdargs: Sequence[str]) -> None:
        # The coordinator service mounts only its own config file, so
        # base_path arguments (e.g. the copied alembic-appproxy.ini) need the
        # per-file read-only mounts too.
        exit_code = await self._run_service_cli(
            "appproxy-coordinator",
            ["backend.ai", "app-proxy-coordinator", *cmdargs],
            parity_mounted=False,
        )
        if exit_code != 0:
            raise RuntimeError(
                f"App-proxy coordinator CLI command failed (exit {exit_code}): {' '.join(cmdargs)}"
            )

    @staticmethod
    def render_services_compose(
        template: str,
        *,
        base_path: Path,
        version: str,
        enable_gpu: bool,
        uid: int,
        gid: int,
    ) -> str:
        """
        Fill the bundled compose template: substitute the install directory,
        image version, and the installing user's uid/gid (the storage-proxy
        runs as that user), and strip the ``#gpu#`` comment prefixes when a
        CUDA accelerator is selected (leaving them keeps the block a comment).
        """
        rendered = (
            template
            .replace("{{BASE_PATH}}", str(base_path))
            .replace("{{VERSION}}", version)
            .replace("{{UID}}", str(uid))
            .replace("{{GID}}", str(gid))
        )
        if enable_gpu:
            # Line-anchored so only the marker prefixes are stripped, never an
            # occurrence of the token inside a line (e.g. in a comment).
            rendered = re.sub(r"^#gpu#", "", rendered, flags=re.MULTILINE)
        return rendered

    @staticmethod
    def merge_halfstack_into_services(services_doc: Any, halfstack_doc: Any) -> None:
        """
        Merge the prepared halfstack compose document into the rendered
        services document in place (services, networks, volumes, configs), so
        the whole deployment lives in ONE compose file. A service name
        collision is a bug in the templates, not something to silently
        overwrite.
        """
        for section in ("services", "networks", "volumes", "configs"):
            addition = halfstack_doc.get(section)
            if not addition:
                continue
            target = services_doc.setdefault(section, {})
            for key, value in addition.items():
                if key in target:
                    raise RuntimeError(
                        f"compose merge collision: {section}.{key} is defined by "
                        "both the services template and the halfstack file"
                    )
                target[key] = value

    async def generate_services_compose(self) -> Path:
        with self.resource_path("ai.backend.install.configs", self.SERVICES_COMPOSE_TEMPLATE) as p:
            template = Path(p).read_text()
        compose_path = self.install_info.base_path / self.SERVICES_COMPOSE_FILENAME
        rendered = self.render_services_compose(
            template,
            base_path=self.install_info.base_path,
            version=self.dist_info.version,
            enable_gpu=self.install_info.accelerator == Accelerator.CUDA,
            uid=os.getuid(),
            gid=os.getgid(),
        )
        # Fold the prepared halfstack definition into the rendered document
        # and drop the separate halfstack file: the deployment is ONE compose
        # file, and the halfstack services join it verbatim (their "half"
        # network is shared with the bridge-networked backend services).
        halfstack_path = self.install_info.base_path / self.HALFSTACK_COMPOSE_FILENAME
        yaml = YAML()
        yaml.preserve_quotes = True
        services_doc = yaml.load(rendered)
        halfstack_doc = yaml.load(halfstack_path.read_text())
        self.merge_halfstack_into_services(services_doc, halfstack_doc)
        active_profiles = {arg.split(" ")[1] for arg in self._halfstack_profile_args()}
        self._halfstack_service_names = [
            name
            for name, svc in halfstack_doc.get("services", {}).items()
            if not svc.get("profiles") or set(svc["profiles"]) & active_profiles
        ]
        with compose_path.open("w") as fp:
            yaml.dump(services_doc, fp)
        halfstack_path.unlink()
        return compose_path

    async def install(self) -> None:
        base_path = self.install_info.base_path
        base_path.mkdir(parents=True, exist_ok=True)
        # Operator staging dir for extra plugin wheels (e.g. accelerator
        # plugins), mounted read-write at /app/wheelhouse of the manager and
        # agent containers (the install unpacks the wheels in place).
        (base_path / "wheelhouse").mkdir(exist_ok=True)
        # The daemon-visible state lives under fixed root-owned system paths
        # (/var/lib/backend.ai, /tmp/backend.ai, /vfroot/local) — the Docker
        # daemon creates missing bind-mount sources automatically, and the
        # storage-proxy's user-owned volume dir is chowned by a root one-off
        # during configure(), once its config files exist to be mounted. Only refuse an obviously hostile
        # pre-existing krunner-share state here.
        if self.KRUNNER_SHARED_PATH.is_symlink():
            raise RuntimeError(
                f"Refusing to use the krunner share at {self.KRUNNER_SHARED_PATH}: "
                "the path is a symlink. Remove it (or point it back to a real "
                "directory) and retry."
            )

        # install_halfstack() prepares the halfstack files, merges them into
        # the single deployment compose file, and starts the halfstack
        # members (see the override above).
        await self.install_halfstack()

        self.log_header(f"Pulling service images (version {self.dist_info.version})...")
        exit_code = await self.run_exec([
            *self.docker_sudo,
            *self._services_compose_args(),
            "pull",
        ])
        if exit_code != 0:
            raise RuntimeError(
                f"Failed to pull the service images (exit {exit_code}). "
                f"Check that lablup/backend.ai-* images exist for version "
                f"{self.dist_info.version}."
            )

    async def _bootstrap_vfroot(self) -> None:
        """
        Create the local vfolder volume directory and hand it to the
        installing user. The installer runs unprivileged and /vfroot is
        root territory, so this goes through a root one-off container of the
        storage-proxy service: starting it makes the Docker daemon create
        the missing bind-mount source, and the ``--user 0`` override lets it
        chown the volume dir to the uid/gid the storage-proxy service runs
        as.
        """
        self.log_header("Preparing the vfolder volume root...")
        exit_code = await self.run_exec([
            *self.docker_sudo,
            *self._services_compose_args(),
            "run",
            "--rm",
            "--no-deps",
            "--quiet-pull",
            "--user",
            "0",
            "storage-proxy",
            "sh",
            "-c",
            (
                f"mkdir -p {self.VFROOT_VOLUME_PATH} && "
                f"chown {os.getuid()}:{os.getgid()} {self.VFROOT_VOLUME_PATH}"
            ),
        ])
        if exit_code != 0:
            raise RuntimeError(
                f"Failed to prepare the vfolder volume at {self.VFROOT_VOLUME_PATH} "
                f"(exit {exit_code})."
            )

    @override
    async def _prepare_local_vfolder_files(self) -> None:
        # The volume root was created and chowned by _bootstrap_vfroot(); the
        # scratch root is agent-managed under the root-owned system state
        # path, so no host-side mkdir here.
        version_txt = self.VFROOT_VOLUME_PATH / "version.txt"
        if not version_txt.exists():
            version_txt.write_text("3")

    async def configure(self) -> None:
        self.log_header("Configuring manager...")
        await self.configure_manager()

        # Manager schema must exist before seeds and the app-proxy DB step
        # update scaling_groups (mirrors the PackageContext.configure() order).
        # Use the compose mount explicitly rather than manager-cli's working_dir.
        self.log_header("Initializing manager database schema...")
        await self.run_manager_cli(["mgr", "schema", "oneshot", "-f", self.ALEMBIC_INI_MOUNT])

        self.log_header("Configuring agent...")
        await self.configure_agent()
        await self._fixup_agent_paths()
        await self._fixup_agent_bind_addresses()
        self.log_header("Configuring storage-proxy...")
        await self.configure_storage_proxy()
        self.log_header("Configuring webserver and webui...")
        await self.configure_webserver()
        await self.configure_webui()
        self.log_header("Configuring app-proxy...")
        # configure_appproxy() must run BEFORE install_appproxy_db(): the
        # latter's schema-oneshot one-off starts the coordinator compose
        # service, whose definition bind-mounts the coordinator config file —
        # if the source does not exist yet, the Docker daemon creates a
        # root-owned directory in its place. The bridge-address fixup must
        # also precede it, so the coordinator container reaches the DB.
        await self.configure_appproxy()
        await self._fixup_bridge_service_addresses()
        await self.install_appproxy_db()
        self.log_header("Generating client environ configs...")
        await self.configure_client()
        self.log_header("Loading seeds...")
        await self.load_seeds()
        self.log_header("Preparing vfolder volumes...")
        # The bootstrap runs a one-off container of the storage-proxy
        # SERVICE, whose definition bind-mounts the generated config file and
        # TLS directory — so it must run only after configure_storage_proxy()
        # has written them (a compose run against missing bind-mount sources
        # makes the Docker daemon create root-owned directories in their
        # place, the same trap as the coordinator schema one-off).
        await self._bootstrap_vfroot()
        await self.prepare_local_vfolder_host()

    @override
    def _ensure_agent_var_base_path(self) -> None:
        # /var/lib/backend.ai is root territory the unprivileged installer
        # cannot create — and does not need to: the Docker daemon creates the
        # mount source when the agent container starts, and the agent (root
        # in its container) creates its own subdirectories at runtime.
        pass

    async def _fixup_agent_paths(self) -> None:
        """
        Rewrite the remaining relative paths of the generated ``agent.toml``
        to absolute paths under the fixed system mounts. The containerized
        agent hands these to the host Docker daemon as kernel bind-mount
        sources, so container-relative (or unmounted) paths would not
        resolve.
        """
        toml_path = self.install_info.base_path / "agent.toml"
        self.sed_in_place_multi(
            toml_path,
            [
                (
                    re.compile(r"^scratch-root = .*$", flags=re.MULTILINE),
                    f'scratch-root = "{self.SYSTEM_STATE_PATH / "scratches"}"',
                ),
                (
                    re.compile(r"^mount-path = .*$", flags=re.MULTILINE),
                    f'mount-path = "{self.VFROOT_MOUNT_PATH}"',
                ),
                (
                    re.compile(r"^image-commit-path = .*$", flags=re.MULTILINE),
                    f'image-commit-path = "{self.SYSTEM_STATE_PATH / "commit"}"',
                ),
            ],
        )

    async def _fixup_agent_bind_addresses(self) -> None:
        """
        Move the agent's two bind addresses off the loopback interface.

        The bundled ``agent.toml`` pins both to 127.0.0.1, which is right for
        the DEVELOP/PACKAGE modes: there the agent, the app-proxy workers and
        the published kernel ports all share the host loopback. Here the
        workers are bridge containers that cannot reach it, so kernel service
        ports published on 127.0.0.1 would be unroutable and the manager
        would record a loopback contact address for the agent.

        This is DOCKER-mode only — the DEVELOP/PACKAGE modes keep the
        loopback defaults, which do not expose these ports off-host.
        """
        toml_path = self.install_info.base_path / "agent.toml"
        self.sed_in_place_multi(
            toml_path,
            self.agent_bind_address_subs(
                public_addr=self.install_variable.public_facing_address,
                rpc_port=self.install_info.service_config.agent_rpc_addr.bind.port,
            ),
        )

    @staticmethod
    def agent_bind_address_subs(
        *, public_addr: str, rpc_port: int
    ) -> list[tuple[str | re.Pattern[str], str]]:
        """The substitutions of :meth:`_fixup_agent_bind_addresses`."""
        return [
            (
                re.compile(r"^bind-host = .*$", flags=re.MULTILINE),
                f'bind-host = "{public_addr}"',
            ),
            (
                re.compile(r"^rpc-listen-addr = .*$", flags=re.MULTILINE),
                f'rpc-listen-addr = {{ host = "{public_addr}", port = {rpc_port} }}',
            ),
        ]

    @override
    def _fixup_appproxy_alembic_ini(self, alembic_ini: Path) -> None:
        # The schema-oneshot one-off runs inside the bridge-networked
        # coordinator container, which shares the compose project (and
        # network) with the halfstack — address the DB by service DNS and its
        # container-side port instead of the host-published localhost port.
        self.sed_in_place(alembic_ini, "@localhost:8100/", f"@{self.HALF_DB}:5432/")

    async def _fixup_bridge_service_addresses(self) -> None:
        """
        Rewrite the generated configs of the bridge-networked services
        (webserver, storage-proxy, app-proxy trio), which the package-layout
        generators wrote with host-loopback addressing:

        - halfstack and coordinator addresses become compose service DNS
          names with container-side ports (same project, same network),
        - the manager API address (a host-network process bound on 0.0.0.0)
          becomes the host's public facing address, and
        - bind addresses become ``0.0.0.0`` so the published container ports
          actually receive traffic,

        while announce/advertised addresses (consumed by *other* components
        through the published host ports) are left untouched. The
        storage-proxy additionally needs its working-dir-relative paths
        (vfolder root, TLS material, IPC dir) made absolute, because it runs
        with the image's default working directory instead of the install
        directory.
        """
        base_path = self.install_info.base_path
        service = self.install_info.service_config

        def rewrite(filename: str, mutate: Callable[[Any], None]) -> None:
            path = base_path / filename
            with path.open("r") as fp:
                data = tomlkit.load(fp)
            mutate(data)
            with path.open("w") as fp:
                tomlkit.dump(data, fp)

        def fixup_otel(data: Any) -> None:
            # Only the untouched default — a custom --otel-endpoint given at
            # install time must stay as the operator wrote it.
            if data.get("otel", {}).get("endpoint") == "http://127.0.0.1:4317":
                data["otel"]["endpoint"] = f"http://{self.HALF_OTEL}:4317"

        def fixup_webserver(data: Any) -> None:
            data["api"]["endpoint"] = (
                f"http://{self.install_variable.public_facing_address}"
                f":{service.manager_addr.face.port}"
            )
            data["apollo-router"]["endpoint"] = f"http://{self.HALF_APOLLO}:4000"
            fixup_otel(data)

        def fixup_storage_proxy(data: Any) -> None:
            data["etcd"]["addr"]["host"] = self.HALF_ETCD
            data["etcd"]["addr"]["port"] = 2379
            data["api"]["client"]["service-addr"]["host"] = "0.0.0.0"
            data["api"]["manager"]["service-addr"]["host"] = "0.0.0.0"
            data["api"]["manager"]["ssl-cert"] = str(
                base_path / "configs" / "storage-proxy" / "ssl" / "manager-api-selfsigned.cert.pem"
            )
            data["api"]["manager"]["ssl-privkey"] = str(
                base_path / "configs" / "storage-proxy" / "ssl" / "manager-api-selfsigned.key.pem"
            )
            data["volume"]["volume1"]["path"] = str(self.VFROOT_VOLUME_PATH)
            fixup_otel(data)

        def fixup_coordinator(data: Any) -> None:
            data["db"]["addr"]["host"] = self.HALF_DB
            data["db"]["addr"]["port"] = 5432
            fixup_otel(data)

        def fixup_worker(data: Any) -> None:
            data["proxy_worker"]["coordinator_endpoint"] = (
                f"http://appproxy-coordinator:{service.appproxy_coordinator_addr.bind.port}"
            )
            data["proxy_worker"]["api_bind_addr"]["host"] = "0.0.0.0"
            fixup_otel(data)

        rewrite("webserver.conf", fixup_webserver)
        rewrite("storage-proxy.toml", fixup_storage_proxy)
        rewrite("app-proxy-coordinator.toml", fixup_coordinator)
        rewrite("app-proxy-worker.toml", fixup_worker)
        rewrite("app-proxy-worker-tcp.toml", fixup_worker)

    async def start_services(self) -> None:
        self.log_header("Starting the Backend.AI services...")
        compose_cmd = [*self.docker_sudo, *self._services_compose_args()]
        exit_code = await self.run_exec([*compose_cmd, "up", "-d"])
        if exit_code != 0:
            raise RuntimeError(f"Failed to start the service containers (exit {exit_code}).")
        await self.run_exec([*compose_cmd, "ps"])
        # Post-start health verification: warn (but do not fail the install)
        # when some services are not in the running state.
        non_running = await self._collect_non_running_services()
        if non_running:
            self.log.write(
                Text.from_markup(
                    "[yellow bold]:warning: Some service containers are not "
                    f"running: {', '.join(sorted(non_running))}.[/]\n"
                    "[yellow]Inspect them with "
                    f"[bold]docker compose -f {self.SERVICES_COMPOSE_FILENAME} "
                    "ps / logs <service>[/] before using the deployment.[/]"
                )
            )
        # TODO: install as systemd services?

    async def _collect_non_running_services(self) -> list[str]:
        """
        Return the compose service names whose containers are not in the
        ``running`` state, parsed from ``docker compose ps --format json``.
        Output is captured directly (not streamed to the TUI log), so this
        uses a raw subprocess with the same space-safe argument list.
        """
        proc = await asyncio.create_subprocess_exec(
            *self.docker_sudo,
            *self._services_compose_args(),
            "ps",
            "--format",
            "json",
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
        stdout, _ = await proc.communicate()
        if proc.returncode != 0:
            return []
        entries: list[Any] = []
        for line in stdout.decode().splitlines():
            line = line.strip()
            if not line:
                continue
            try:
                parsed = json.loads(line)
            except json.JSONDecodeError:
                continue
            # docker compose emits one JSON object per line (v2.21+) or a
            # single JSON array (older releases).
            entries.extend(parsed if isinstance(parsed, list) else [parsed])
        non_running: list[str] = []
        for entry in entries:
            if not isinstance(entry, dict):
                continue
            if str(entry.get("State", "")).lower() != "running":
                non_running.append(str(entry.get("Service") or entry.get("Name") or "<unknown>"))
        return non_running
