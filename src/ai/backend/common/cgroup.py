# Relevant Linux kernel documentations
#
# For /proc filesystem, see
# https://docs.kernel.org/filesystems/proc.html
#
# For cgroup v1, see
# https://docs.kernel.org/admin-guide/cgroup-v1/
#
# For cgroup v2, see
# https://docs.kernel.org/admin-guide/cgroup-v2.html

import enum
import logging
import re
from dataclasses import dataclass
from http import HTTPStatus
from pathlib import Path
from typing import Final, Literal, override

import aiohttp
from aiohttp import web

from ai.backend.logging.structured import StructuredLogger

from .asyncio import run_in_executor_with_context
from .docker import get_docker_connector
from .exception import (
    BackendAIError,
    ErrorCode,
    ErrorDetail,
    ErrorDomain,
    ErrorOperation,
)
from .types import PID, ContainerId

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

# Leaf cgroups that container runtimes may interpose between the container scope and
# its processes. They carry no container identity of their own.
_CGROUP_SUBTREE_NAMES: Final[frozenset[str]] = frozenset({"container", "conmon", "supervisor"})
_CONTAINER_ID_PATTERN: Final[re.Pattern[str]] = re.compile(
    r"^(?:docker-|libpod-payload-|libpod-|crio-)?(?P<id>[0-9a-f]{12,64})(?:\.scope)?$"
)


class CgroupController(enum.StrEnum):
    """A cgroup resource controller, as named in /proc/<pid>/cgroup and /proc/mounts."""

    CPUACCT = "cpuacct"
    CPUSET = "cpuset"
    MEMORY = "memory"
    BLKIO = "blkio"
    PIDS = "pids"


class CgroupResolutionFailed(BackendAIError, web.HTTPInternalServerError):
    """Raised when the cgroup of a process or a container cannot be determined."""

    error_type = "https://api.backend.ai/probs/cgroup-resolution-failed"
    error_title = "Failed to resolve the cgroup."

    @override
    def error_code(self) -> ErrorCode:
        return ErrorCode(
            domain=ErrorDomain.AGENT,
            operation=ErrorOperation.READ,
            error_detail=ErrorDetail.NOT_FOUND,
        )


@dataclass
class CgroupVersion:
    version: Literal["1"] | Literal["2"]
    driver: Literal["systemd"] | Literal["cgroupfs"]


async def get_docker_cgroup_version() -> CgroupVersion:
    connector = get_docker_connector()
    async with aiohttp.ClientSession(connector=connector.connector) as sess:
        async with sess.get(connector.docker_host / "info") as resp:
            data = await resp.json()
            return CgroupVersion(data["CgroupVersion"], data["CgroupDriver"])


def get_cgroup_mount_point(version: str, controller: CgroupController) -> Path:
    for line in Path("/proc/mounts").read_text().splitlines():
        _device, mount_point, fstype, options, _ = line.split(" ", 4)
        match version:
            case "1":
                if fstype == "cgroup":
                    if controller.value in options.split(","):
                        return Path(mount_point)
            case "2":
                if fstype == "cgroup2":
                    return Path(mount_point)
    raise CgroupResolutionFailed("could not find the cgroup mount point")


def get_cgroup_of_pid(controller: CgroupController, pid: PID) -> str:
    # cgroup v1: 4:cpu,cpuacct:/<cgroup>
    # cgroup v2: 0::/<cgroup>
    # hybrid: v1 and v2 lines together; the line that names the controller takes precedence
    unified_cgroup: str | None = None
    for line in Path(f"/proc/{pid}/cgroup").read_text().splitlines():
        hierarchy_id, controllers, cgroup = line.split(":", 2)
        if controller.value in controllers.split(","):
            return cgroup.removeprefix("/")
        if hierarchy_id == "0":
            unified_cgroup = cgroup.removeprefix("/")
    # Do not look the controller up in /proc/cgroups: it describes cgroup v1 only, and
    # Linux 6.12+ omits the controllers built without v1 support from it.
    if unified_cgroup is None:
        raise CgroupResolutionFailed(f"could not find the {controller} cgroup of PID {pid}")
    return unified_cgroup


def get_container_id_of_cgroup(cgroup: str) -> str | None:
    # cgroupfs driver: docker/<id>
    # systemd driver: system.slice/docker-<id>.scope
    # podman: machine.slice/libpod-<id>.scope, optionally with a /container leaf
    # podman with split cgroups: <parent>/libpod-payload-<id>
    segments = [segment for segment in cgroup.strip("/").split("/") if segment]
    while segments and segments[-1] in _CGROUP_SUBTREE_NAMES:
        segments.pop()
    if not segments:
        return None
    if (matched := _CONTAINER_ID_PATTERN.match(segments[-1])) is None:
        return None
    return matched.group("id")


async def get_container_main_pid(cid: ContainerId) -> PID:
    connector = get_docker_connector()
    async with aiohttp.ClientSession(connector=connector.connector) as sess:
        async with sess.get(connector.docker_host / f"containers/{cid}/json") as resp:
            if resp.status != HTTPStatus.OK:
                # The container may have been removed since the caller observed it.
                raise CgroupResolutionFailed(
                    f"could not inspect container {cid} (HTTP {resp.status})"
                )
            data = await resp.json()
    state = data.get("State")
    if state is None or not state.get("Pid"):
        raise CgroupResolutionFailed(f"container {cid} has no running process")
    return PID(state["Pid"])


def get_cgroup_path_of_pid(version: str, controller: CgroupController, pid: PID) -> Path:
    return get_cgroup_mount_point(version, controller) / get_cgroup_of_pid(controller, pid)


async def get_container_cgroup_path(
    version: str, controller: CgroupController, cid: ContainerId
) -> Path:
    """
    Resolve the cgroup path of a container from the cgroup its main process actually
    belongs to, instead of assembling a runtime-specific path.
    """
    pid = await get_container_main_pid(cid)
    return get_cgroup_path_of_pid(version, controller, pid)


async def get_container_pids(cid: ContainerId) -> list[int]:
    cgroup_version = await get_docker_cgroup_version()
    log.debug(
        "cgroup version detected",
        cgroup_version=cgroup_version.version,
        cgroup_driver=cgroup_version.driver,
    )
    cgroup_path = await get_container_cgroup_path(
        cgroup_version.version, CgroupController.PIDS, cid
    )
    tasks_path = cgroup_path / ("cgroup.procs" if cgroup_version.version == "2" else "tasks")
    tasks = await run_in_executor_with_context(None, tasks_path.read_text)
    return [*map(int, tasks.splitlines())]
