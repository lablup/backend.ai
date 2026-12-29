from __future__ import annotations

import asyncio
import asyncio.staggered
import base64
import enum
import functools
import json
import logging
import os
import socket
import time
import uuid
from collections.abc import Awaitable, Callable, Iterable
from ipaddress import _BaseAddress as BaseIPAddress
from ipaddress import _BaseNetwork as BaseIPNetwork
from ipaddress import ip_address
from pathlib import Path, PosixPath
from typing import Any

import aiohttp
import ifaddr
import psutil

from ai.backend.logging.structured import StructuredLogger

from .exception import CloudDetectionError
from .networking import curl

__all__ = (
    "current_provider",
    "detect_cloud",
    "get_instance_id",
    "get_instance_ip",
    "get_instance_region",
    "get_instance_type",
    "get_root_fs_type",
    "get_wsl_version",
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

_METADATA_TIMEOUT = aiohttp.ClientTimeout(total=1.0, connect=0.3, sock_read=0.5)

# ref: https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/configuring-instance-metadata-service.html
_AWS_TOKEN_URL = "http://169.254.169.254/latest/api/token"
_AWS_TOKEN_TTL_SECONDS = 60


class CloudProvider(enum.StrEnum):
    AWS = "amazon"
    GCP = "google"
    AZURE = "azure"


def is_containerized() -> bool:
    """
    Check if I am running inside a Linux container.
    """
    try:
        cginfo = Path("/proc/self/cgroup").read_text()
        return "/docker/" in cginfo or "/lxc/" in cginfo
    except OSError:
        return False


async def _request_aws_token_headers(session: aiohttp.ClientSession) -> dict[str, str]:
    """
    Request an IMDSv2 session token and return the headers that carry it.
    The headers are empty when no token is issued, which makes the caller use IMDSv1.
    """
    try:
        async with session.put(
            _AWS_TOKEN_URL,
            headers={"X-aws-ec2-metadata-token-ttl-seconds": str(_AWS_TOKEN_TTL_SECONDS)},
        ) as resp:
            if resp.status != 200:
                return {}
            token = (await resp.text()).strip()
    except aiohttp.SocketTimeoutError:
        # The response does not arrive when it needs more network hops than the instance allows.
        return {}
    return {"X-aws-ec2-metadata-token": token}


class _AWSTokenHeaders:
    """
    Keeps the headers of an issued IMDSv2 session token and reuses them for later reads.
    A failed token request is not kept, so the next read requests a token again.
    """

    _headers: dict[str, str]
    _reusable_until: float

    def __init__(self) -> None:
        self._headers = {}
        self._reusable_until = 0.0

    async def get(self) -> dict[str, str]:
        now = time.monotonic()
        if self._headers and now < self._reusable_until:
            return self._headers
        try:
            async with aiohttp.ClientSession(timeout=_METADATA_TIMEOUT) as session:
                self._headers = await _request_aws_token_headers(session)
        except (TimeoutError, aiohttp.ClientError):
            self._headers = {}
        # Stop reusing the token well before it expires, so a read does not carry an expired one.
        self._reusable_until = now + _AWS_TOKEN_TTL_SECONDS / 2
        return self._headers


async def _detect_aws(session: aiohttp.ClientSession) -> CloudProvider:
    async with session.get(
        "http://169.254.169.254/latest/meta-data/",
        headers=await _request_aws_token_headers(session),
    ) as resp:
        body = await resp.text()
        if resp.status != 200:
            raise CloudDetectionError(
                f"AWS detection failed with status {resp.status}", extra_data=f"{body[:200]!r}"
            )
        # ref: https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ec2-instance-metadata.html
        if "instance-id" not in body:
            raise CloudDetectionError(
                f"AWS detection failed with status {resp.status}", extra_data=f"{body[:200]!r}"
            )
        return CloudProvider.AWS


async def _detect_azure(session: aiohttp.ClientSession) -> CloudProvider:
    async with session.get(
        "http://169.254.169.254/metadata/instance/compute",
        params={"api-version": "2021-02-01"},
        headers={"Metadata": "true"},
    ) as resp:
        body = await resp.text()
        if resp.status != 200:
            raise CloudDetectionError(
                f"Azure detection failed with status {resp.status}", extra_data=f"{body[:200]!r})"
            )
        try:
            data = await resp.json()
        except (json.JSONDecodeError, ValueError):
            body = await resp.text()
            raise CloudDetectionError(
                f"Azure detection failed with status {resp.status}", extra_data=f"{body[:200]!r}"
            ) from None
        # ref: https://learn.microsoft.com/azure/virtual-machines/instance-metadata-service?tabs=linux
        if not isinstance(data, dict) or "vmId" not in data:
            body = await resp.text()
            raise CloudDetectionError(
                f"Azure detection failed with status {resp.status}",
                extra_data=f"missing vmId key (body={body[:200]!r}) ",
            ) from None
        return CloudProvider.AZURE


async def _detect_gcp(session: aiohttp.ClientSession) -> CloudProvider:
    async with session.get(
        "http://169.254.169.254/computeMetadata/v1/instance/id",
        headers={"Metadata-Flavor": "Google"},
    ) as resp:
        body = await resp.text()
        if resp.status != 200:
            raise CloudDetectionError(
                f"GCP detection failed with status {resp.status}", extra_data=f"{body[:64]!r})"
            )
        try:
            # ref: https://docs.cloud.google.com/compute/docs/metadata/predefined-metadata-keys
            int(body.strip())
        except ValueError:
            raise CloudDetectionError(
                f"GCP detection failed with status {resp.status}",
                extra_data=f"non-numeric body (body={body[:64]!r})",
            ) from None
        return CloudProvider.GCP


async def detect_cloud() -> CloudProvider | None:
    """
    Detect the cloud provider using asyncio.staggered_race()
    to get the fastest returning result from multiple metadata URL detectors.
    """
    async with aiohttp.ClientSession(timeout=_METADATA_TIMEOUT) as session:
        detection_tasks = [
            functools.partial(_detect_aws, session),
            functools.partial(_detect_azure, session),
            functools.partial(_detect_gcp, session),
        ]
        winner_value, _winner_index, exceptions = await asyncio.staggered.staggered_race(
            detection_tasks,
            delay=0.001,
        )
        if winner_value is not None:
            result: CloudProvider | None = winner_value
            return result
        for exc in exceptions:
            if exc is not None:
                log.debug("cloud detection failed", error=str(exc))
    return None


def fetch_local_ipaddrs(cidr: BaseIPNetwork[Any]) -> Iterable[BaseIPAddress]:
    proto = socket.AF_INET if cidr.version == 4 else socket.AF_INET6
    for adapter in ifaddr.get_adapters():
        if not adapter.ips:
            continue
        for entry in adapter.ips:
            if entry.is_IPv4 and proto == socket.AF_INET:
                if not isinstance(entry.ip, str):
                    raise TypeError(f"Expected str for IPv4 address, got {type(entry.ip)}")
                addr = ip_address(entry.ip)
            elif entry.is_IPv6 and proto == socket.AF_INET6:
                if not isinstance(entry.ip, tuple):
                    raise TypeError(f"Expected tuple for IPv6 address, got {type(entry.ip)}")
                addr = ip_address(entry.ip[0])
            else:
                continue
            if addr in cidr:
                yield addr


def get_root_fs_type() -> tuple[PosixPath, str]:
    for partition in psutil.disk_partitions():
        if partition.mountpoint == "/":
            return PosixPath(partition.device), partition.fstype
    raise RuntimeError("Could not find the root filesystem from the mounts.")


def get_wsl_version() -> int:
    """
    Returns the current WSL version we are running on, and 0 if we are not on WSL.

    ref) https://github.com/snapcore/snapd/blob/3a88dc38ca122eba97192dba3aad30f3bd3e3081/release/release.go#L116-L172
    """
    if not Path("/proc/sys/fs/binfmt_misc/WSLInterop").exists() and not Path("/run/WSL").exists():
        return 0
    try:
        _, root_fs_type = get_root_fs_type()
    except RuntimeError:
        return 2
    if root_fs_type in ("wslfs", "lxfs"):
        return 1
    return 2


# Detect upon module load.
try:
    try:
        asyncio.get_running_loop()
        # If there's already a running loop, skip detection at module load
        # to avoid "cannot be called from a running event loop" error
        current_provider = None
    except RuntimeError:
        # No running loop, safe to use asyncio.run()
        current_provider = asyncio.run(detect_cloud())
except Exception as e:
    log.warning("cloud provider detection failed", exc_info=e)
    current_provider = None

if current_provider is None:
    log.info("environment detected, node id follows the hostname")
else:
    log.info(
        "environment detected, node id follows the instance id",
        cloud_provider=current_provider,
    )

_defined: bool = False
get_instance_id: Callable[[], Awaitable[str]]
get_instance_ip: Callable[[BaseIPNetwork[Any] | None], Awaitable[str]]
get_instance_type: Callable[[], Awaitable[str]]
get_instance_region: Callable[[], Awaitable[str]]


def _define_functions() -> None:
    global _defined
    global get_instance_id
    global get_instance_ip
    global get_instance_type
    global get_instance_region
    if _defined:
        return

    match current_provider:
        case CloudProvider.AWS:
            # ref: http://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ec2-instance-metadata.html
            _metadata_prefix = "http://169.254.169.254/latest/meta-data/"
            _dynamic_prefix = "http://169.254.169.254/latest/dynamic/"
            _token_headers = _AWSTokenHeaders()

            async def _get_instance_id() -> str:
                return await curl(
                    _metadata_prefix + "instance-id",
                    lambda: f"i-{socket.gethostname()}",
                    headers=await _token_headers.get(),
                )

            async def _get_instance_ip(_subnet_hint: BaseIPNetwork[Any] | None = None) -> str:
                return await curl(
                    _metadata_prefix + "local-ipv4",
                    "127.0.0.1",
                    headers=await _token_headers.get(),
                )

            async def _get_instance_type() -> str:
                return await curl(
                    _metadata_prefix + "instance-type",
                    "unknown",
                    headers=await _token_headers.get(),
                )

            async def _get_instance_region() -> str:
                doc = await curl(
                    _dynamic_prefix + "instance-identity/document",
                    None,
                    headers=await _token_headers.get(),
                )
                if not doc:
                    return "amazon/unknown"
                try:
                    region = json.loads(doc)["region"]
                except (json.JSONDecodeError, KeyError):
                    return "amazon/unknown"
                return f"amazon/{region}"

        case CloudProvider.AZURE:
            # ref: https://learn.microsoft.com/en-us/azure/virtual-machines/instance-metadata-serviceb
            _metadata_prefix = "http://169.254.169.254/metadata/instance"

            async def _get_instance_id() -> str:
                data = await curl(
                    _metadata_prefix,
                    None,
                    params={"api-version": "2021-02-01"},
                    headers={"Metadata": "true"},
                )
                if not data:
                    return f"i-{socket.gethostname()}"
                try:
                    o = json.loads(data)
                    vm_name = o["compute"]["name"]  # unique within the resource group
                    vm_id = uuid.UUID(
                        o["compute"]["vmId"]
                    )  # prevent conflicts across resource group
                except (json.JSONDecodeError, KeyError, ValueError):
                    return f"i-{socket.gethostname()}"
                vm_id_hash = base64.b32encode(vm_id.bytes[-5:]).decode().lower()
                return f"i-{vm_name}-{vm_id_hash}"

            async def _get_instance_ip(_subnet_hint: BaseIPNetwork[Any] | None = None) -> str:
                data = await curl(
                    _metadata_prefix,
                    None,
                    params={"api-version": "2021-02-01"},
                    headers={"Metadata": "true"},
                )
                if not data:
                    return "127.0.0.1"
                try:
                    o = json.loads(data)
                    result: str = o["network"]["interface"][0]["ipv4"]["ipAddress"][0][
                        "privateIpAddress"
                    ]
                except (json.JSONDecodeError, KeyError, IndexError):
                    return "127.0.0.1"
                return result

            async def _get_instance_type() -> str:
                data = await curl(
                    _metadata_prefix,
                    None,
                    params={"api-version": "2021-02-01"},
                    headers={"Metadata": "true"},
                )
                if not data:
                    return "unknown"
                try:
                    o = json.loads(data)
                    result: str = o["compute"]["vmSize"]
                except (json.JSONDecodeError, KeyError):
                    return "unknown"
                return result

            async def _get_instance_region() -> str:
                data = await curl(
                    _metadata_prefix,
                    None,
                    params={"api-version": "2021-02-01"},
                    headers={"Metadata": "true"},
                )
                if not data:
                    return "azure/unknown"
                try:
                    o = json.loads(data)
                    region = o["compute"]["location"]
                except (json.JSONDecodeError, KeyError):
                    return "azure/unknown"
                return f"azure/{region}"

        case CloudProvider.GCP:
            # ref: https://cloud.google.com/compute/docs/storing-retrieving-metadata
            _metadata_prefix = "http://169.254.169.254/computeMetadata/v1/"

            async def _get_instance_id() -> str:
                vm_id = await curl(
                    _metadata_prefix + "instance/id",
                    None,
                    headers={"Metadata-Flavor": "Google"},
                )
                if not vm_id:
                    return f"i-{socket.gethostname()}"
                try:
                    vm_id_int = int(vm_id)
                except ValueError:
                    return f"i-{socket.gethostname()}"
                vm_name = await curl(
                    _metadata_prefix + "instance/name",
                    None,
                    headers={"Metadata-Flavor": "Google"},
                )
                vm_id_hash = base64.b32encode(vm_id_int.to_bytes(8, "big")[-5:]).decode().lower()
                return f"i-{vm_name}-{vm_id_hash}"

            async def _get_instance_ip(_subnet_hint: BaseIPNetwork[Any] | None = None) -> str:
                return await curl(
                    _metadata_prefix + "instance/network-interfaces/0/ip",
                    "127.0.0.1",
                    headers={"Metadata-Flavor": "Google"},
                )

            async def _get_instance_type() -> str:
                value = await curl(
                    _metadata_prefix + "instance/machine-type",
                    "unknown",
                    headers={"Metadata-Flavor": "Google"},
                )
                return value.rsplit("/")[-1]

            async def _get_instance_region() -> str:
                value = await curl(
                    _metadata_prefix + "instance/zone",
                    "unknown",
                    headers={"Metadata-Flavor": "Google"},
                )
                region = value.rsplit("/")[-1]
                return f"google/{region}"

        case _:

            async def _get_instance_id() -> str:
                return f"i-{socket.gethostname()}"

            async def _get_instance_ip(_subnet_hint: BaseIPNetwork[Any] | None = None) -> str:
                if _subnet_hint is not None and _subnet_hint.prefixlen > 0:
                    local_ipaddrs = [*fetch_local_ipaddrs(_subnet_hint)]
                    if local_ipaddrs:
                        return str(local_ipaddrs[0])
                    raise RuntimeError(
                        f"Could not find my IP address bound to subnet {_subnet_hint}"
                    )
                try:
                    myself = socket.gethostname()
                    loop = asyncio.get_running_loop()
                    addrinfo = await loop.getaddrinfo(
                        myself,
                        None,
                        family=socket.AF_INET,
                        type=socket.SOCK_STREAM,
                    )
                    return str(addrinfo[0][4][0])
                except (socket.gaierror, IndexError):
                    return "127.0.0.1"

            async def _get_instance_type() -> str:
                return "default"

            async def _get_instance_region() -> str:
                return os.environ.get("BACKEND_REGION", "local")

    get_instance_id = _get_instance_id
    get_instance_ip = _get_instance_ip
    get_instance_type = _get_instance_type
    get_instance_region = _get_instance_region
    _defined = True


_define_functions()
