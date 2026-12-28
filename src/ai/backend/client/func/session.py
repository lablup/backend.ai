from __future__ import annotations

import functools
import json
import secrets
import tarfile
import tempfile
from collections.abc import (
    AsyncIterator,
    Iterable,
    Mapping,
    Sequence,
)
from pathlib import Path
from typing import Any, Self, cast
from uuid import UUID

import aiohttp
from aiohttp import hdrs
from faker import Faker
from tqdm import tqdm

from ai.backend.cli.types import Undefined, undefined
from ai.backend.client.compat import current_loop
from ai.backend.client.config import DEFAULT_CHUNK_SIZE
from ai.backend.client.exceptions import BackendClientError
from ai.backend.client.output.fields import kernel_node_fields, session_fields, session_node_fields
from ai.backend.client.output.types import FieldSpec, PaginatedResult
from ai.backend.client.pagination import fetch_paginated_result
from ai.backend.client.request import (
    AttachedFile,
    Request,
    SSEContextManager,
    WebSocketContextManager,
    WebSocketResponse,
)
from ai.backend.client.session import api_session
from ai.backend.client.types import set_if_set
from ai.backend.client.utils import (
    ProgressReportingReader,
    create_connection_field,
    flatten_connection,
    to_global_id,
)
from ai.backend.client.utils import dedent as _d
from ai.backend.client.versioning import get_id_or_name, get_naming
from ai.backend.common.arch import DEFAULT_IMAGE_ARCH
from ai.backend.common.dto.manager.session.types import MountOption
from ai.backend.common.types import ClusterMode, SessionTypes

from .base import BaseFunction, api_function

__all__ = ("ComputeSession", "InferenceSession")

_default_list_fields = (
    session_fields["session_id"],
    session_fields["image"],
    session_fields["type"],
    session_fields["status"],
    session_fields["status_info"],
    session_fields["status_changed"],
    session_fields["result"],
    session_fields["abusing_reports"],
)

# TODO: Need to add more kernel node fields to the detail fields as not all fields are included
_default_kernel_node_detail_fields = (
    kernel_node_fields["row_id"],
    kernel_node_fields["image_reference"],
    kernel_node_fields["status"],
    kernel_node_fields["created_at"],
    kernel_node_fields["agent_id"],
)

_default_session_node_detail_fields = (
    session_node_fields["id"],
    session_node_fields["tag"],
    session_node_fields["name"],
    session_node_fields["type"],
    session_node_fields["priority"],
    session_node_fields["cluster_mode"],
    session_node_fields["domain_name"],
    session_node_fields["user_id"],
    session_node_fields["status"],
    session_node_fields["created_at"],
    session_node_fields["terminated_at"],
    session_node_fields["resource_opts"],
    session_node_fields["scaling_group"],
    session_node_fields["vfolder_mounts"],
    session_node_fields["image_references"],
    create_connection_field("kernel_nodes", _default_kernel_node_detail_fields),
)


def drop(d: Mapping[str, Any], value_to_drop: Any) -> Mapping[str, Any]:
    modified: dict[str, Any] = {}
    for k, v in d.items():
        if isinstance(v, (Mapping, dict)):
            modified[k] = drop(v, value_to_drop)
        elif v != value_to_drop:
            modified[k] = v
    return modified


class ComputeSession(BaseFunction):
    """
    Provides various interactions with compute sessions in Backend.AI.

    The term 'kernel' is now deprecated and we prefer 'compute sessions'.
    However, for historical reasons and to avoid confusion with client sessions, we
    keep the backward compatibility with the naming of this API function class.

    For multi-container sessions, all methods take effects to the master container
    only, except :func:`~ComputeSession.destroy` and :func:`~ComputeSession.restart` methods.
    So it is the user's responsibility to distribute uploaded files to multiple
    containers using explicit copies or virtual folders which are commonly mounted to
    all containers belonging to the same compute session.
    """

    id: UUID | None
    name: str | None
    owner_access_key: str | None
    created: bool
    status: str
    service_ports: list[str]
    domain: str
    group: str

    @api_function
    @classmethod
    async def paginated_list(
        cls,
        status: str | None = None,
        access_key: str | None = None,
        *,
        fields: Sequence[FieldSpec] = _default_list_fields,
        page_offset: int = 0,
        page_size: int = 20,
        filter: str | None = None,
        order: str | None = None,
    ) -> PaginatedResult[dict[str, Any]]:
        """
        Fetches the list of sessions.

        :param status: Fetches sessions in a specific status
                       (PENDING, SCHEDULED, PULLING, PREPARED, PREPARING,
                        CREATING, RUNNING, RESTARTING, RUNNING_DEGRADED,
                        TERMINATING, TERMINATED, ERROR, CANCELLED)
        :param fields: Additional per-session query fields to fetch.
        """
        return await fetch_paginated_result(
            "compute_session_list",
            {
                "status": (status, "String"),
                "access_key": (access_key, "String"),
                "filter": (filter, "String"),
                "order": (order, "String"),
            },
            fields,
            page_offset=page_offset,
            page_size=page_size,
        )

    @api_function
    @classmethod
    async def hello(cls) -> dict[str, Any]:
        rqst = Request("GET", "/")
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    @classmethod
    async def get_task_logs(
        cls,
        task_id: str,
        *,
        chunk_size: int = 8192,
    ) -> AsyncIterator[bytes]:
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "GET",
            f"/{prefix}/_/logs",
            params={
                "taskId": task_id,
            },
        )
        async with rqst.fetch() as resp:
            while True:
                chunk = await resp.raw_response.content.read(chunk_size)
                if not chunk:
                    break
                yield chunk

    @api_function
    @classmethod
    async def get_or_create(
        cls,
        image: str,
        *,
        name: str | None = None,
        type_: str = SessionTypes.INTERACTIVE.value,
        priority: int | None = None,
        starts_at: str | None = None,
        enqueue_only: bool = False,
        max_wait: int = 0,
        no_reuse: bool = False,
        dependencies: Sequence[UUID] | None = None,
        callback_url: str | None = None,
        mounts: list[str] | None = None,
        mount_map: Mapping[str, str] | None = None,
        mount_ids: list[UUID] | None = None,
        mount_id_map: Mapping[UUID, str] | None = None,
        mount_options: Mapping[str, MountOption] | None = None,
        envs: Mapping[str, str] | None = None,
        startup_command: str | None = None,
        batch_timeout: str | int | None = None,
        resources: Mapping[str, str | int] | None = None,
        resource_opts: Mapping[str, str | int] | None = None,
        cluster_size: int = 1,
        cluster_mode: ClusterMode = ClusterMode.SINGLE_NODE,
        domain_name: str | None = None,
        group_name: str | None = None,
        bootstrap_script: str | None = None,
        tag: str | None = None,
        architecture: str = DEFAULT_IMAGE_ARCH,
        scaling_group: str | None = None,
        owner_access_key: str | None = None,
        preopen_ports: list[int] | None = None,
        assign_agent: list[str] | None = None,
        attach_network: str | None = None,
    ) -> ComputeSession:
        """
        Get-or-creates a compute session.
        If *name* is ``None``, it creates a new compute session as long as
        the server has enough resources and your API key has remaining quota.
        If *name* is a valid string and there is an existing compute session
        with the same token and the same *image*, then it returns the :class:`ComputeSession`
        instance representing the existing session.

        :param image: The image name and tag for the compute session.
            Example: ``python:3.6-ubuntu``.
            Check out the full list of available images in your server using (TODO:
            new API).
        :param name: A client-side (user-defined) identifier to distinguish the session among currently
            running sessions.
            It may be used to seamlessly reuse the session already created.

            .. versionchanged:: 19.12.0

               Renamed from ``clientSessionToken``.
        :param type_: Either ``"interactive"`` (default) or ``"batch"``.

            .. versionadded:: 19.09.0
        :param enqueue_only: Just enqueue the session creation request and return immediately,
            without waiting for its startup. (default: ``false`` to preserve the legacy
            behavior)

            .. versionadded:: 19.09.0
        :param max_wait: The time to wait for session startup. If the cluster resource
            is being fully utilized, this waiting time can be arbitrarily long due to
            job queueing.  If the timeout reaches, the returned *status* field becomes
            ``"TIMEOUT"``.  Still in this case, the session may start in the future.

            .. versionadded:: 19.09.0
        :param no_reuse: Raises an explicit error if a session with the same *image* and
            the same *name* already exists instead of returning the information
            of it.

            .. versionadded:: 19.09.0
        :param mounts: The list of vfolder names that belongs to the current API
            access key.
        :param mount_map: Mapping which contains custom path to mount vfolder.
            Key and value of this map should be vfolder name and custom path.
            Default mounts or relative paths are under /home/work.
            If you want different paths, names should be absolute paths.
            The target mount path of vFolders should not overlap with the linux system folders.
            vFolders which has a dot(.) prefix in its name are not affected.
        :param mount_ids: The list of vfolder ids that belongs to the current API
            access key.
        :param mount_id_map: Mapping which contains custom path to mount vfolder.
            Key and value of this map should be vfolder id and custom path.
            Default mounts or relative paths are under /home/work.
            If you want different paths, names should be absolute paths.
            The target mount path of vFolders should not overlap with the linux system folders.
            vFolders which has a dot(.) prefix in its name are not affected.
        :param mount_options: Mapping which contains extra options for vfolder.
        :param envs: The environment variables which always bypasses the jail policy.
        :param resources: The resource specification. (TODO: details)
        :param cluster_size: The number of containers in this compute session.
            Must be at least 1.

            .. versionadded:: 19.09.0
            .. versionchanged:: 20.09.0
        :param cluster_mode: Set the clustering mode whether to use distributed
            nodes or a single node to spawn multiple containers for the new session.

            .. versionadded:: 20.09.0
        :param tag: An optional string to annotate extra information.
        :param owner: An optional access key that owns the created session. (Only
            available to administrators)
        :param attach_network: An optional string to select which network to attach to session. Must supply network ID (not name).

            .. versionadded:: 24.09.0
        :returns: The :class:`ComputeSession` instance.
        """
        if name is not None:
            if not (4 <= len(name) <= 64):
                raise ValueError("Client session token should be 4 to 64 characters long.")
        else:
            faker = Faker()
            name = f"pysdk-{faker.user_name()}"
        if mounts is None:
            mounts = []
        if mount_map is None:
            mount_map = {}
        if mount_ids is None:
            mount_ids = []
        if mount_id_map is None:
            mount_id_map = {}
        if mount_options is None:
            mount_options = {}
        if resources is None:
            resources = {}
        if resource_opts is None:
            resource_opts = {}
        if domain_name is None:
            # Even if config.domain is None, it can be guessed in the manager by user information.
            domain_name = api_session.get().config.domain
        if group_name is None:
            group_name = api_session.get().config.group

        mounts.extend(api_session.get().config.vfolder_mounts)
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request("POST", f"/{prefix}")
        params: dict[str, Any] = {
            "tag": tag,
            get_naming(api_session.get().api_version, "name_arg"): name,
            "config": {
                "mounts": mounts,
                "mount_ids": mount_ids,
                "environ": envs,
                "resources": resources,
                "resource_opts": resource_opts,
                "scalingGroup": scaling_group,
            },
        }
        if api_session.get().api_version >= (8, "20240915"):
            if batch_timeout is not None:
                params["batch_timeout"] = batch_timeout
            if priority is not None:
                params["priority"] = priority
            params["config"]["attach_network"] = attach_network
        if api_session.get().api_version >= (6, "20220315"):
            params["dependencies"] = dependencies
            params["callback_url"] = callback_url
            params["architecture"] = architecture
        if api_session.get().api_version >= (6, "20200815"):
            params["clusterSize"] = cluster_size
            params["clusterMode"] = cluster_mode
        else:
            params["config"]["clusterSize"] = cluster_size  # ty: ignore[invalid-assignment]
        if api_session.get().api_version >= (5, "20191215"):
            params["starts_at"] = starts_at
            params["bootstrap_script"] = bootstrap_script
            params["config"].update({  # ty: ignore[no-matching-overload]
                "mount_map": mount_map,
                "mount_id_map": mount_id_map,
                "mount_options": {
                    k: v.model_dump(exclude_none=True) for k, v in mount_options.items()
                },
                "preopen_ports": preopen_ports,
            })
            if assign_agent is not None:
                params["config"]["agentList"] = assign_agent
        if api_session.get().api_version >= (4, "20190615"):
            params.update({
                "owner_access_key": owner_access_key,
                "domain": domain_name,
                "group": group_name,
                "type": type_,
                "enqueueOnly": enqueue_only,
                "maxWaitSeconds": max_wait,
                "reuseIfExists": not no_reuse,
                "startupCommand": startup_command,
            })
        if api_session.get().api_version > (4, "20181215"):
            params["image"] = image
        else:
            params["lang"] = image
        rqst.set_json(params)
        async with rqst.fetch() as resp:
            data = await resp.json()
            o = cls(name, owner_access_key)
            if api_session.get().api_version[0] >= 5:
                o.id = UUID(data["sessionId"])
            o.created = data.get("created", True)  # True is for legacy
            o.status = data.get("status", "RUNNING")
            o.service_ports = data.get("servicePorts", [])
            o.domain = domain_name
            o.group = group_name
            return o

    @api_function
    @classmethod
    async def create_from_template(
        cls,
        template_id: str,
        *,
        name: str | Undefined = undefined,
        type_: str | Undefined = undefined,
        priority: int | Undefined = undefined,
        starts_at: str | None = None,  # not included in templates
        enqueue_only: bool | Undefined = undefined,
        max_wait: int | Undefined = undefined,
        dependencies: Sequence[UUID] | None = None,  # cannot be stored in templates
        callback_url: str | Undefined = undefined,
        no_reuse: bool | Undefined = undefined,
        image: str | Undefined = undefined,
        mounts: list[str] | Undefined = undefined,
        mount_map: Mapping[str, str] | Undefined = undefined,
        envs: Mapping[str, str] | Undefined = undefined,
        startup_command: str | Undefined = undefined,
        batch_timeout: str | int | Undefined = undefined,
        resources: Mapping[str, str | int] | Undefined = undefined,
        resource_opts: Mapping[str, str | int | bool] | Undefined = undefined,
        cluster_size: int | Undefined = undefined,
        cluster_mode: ClusterMode | Undefined = undefined,
        domain_name: str | Undefined = undefined,
        group_name: str | Undefined = undefined,
        bootstrap_script: str | Undefined = undefined,
        tag: str | Undefined = undefined,
        scaling_group: str | Undefined = undefined,
        owner_access_key: str | Undefined = undefined,
        _attach_network: str | None = None,  # TODO: Handle this argument properly
    ) -> ComputeSession:
        """
        Get-or-creates a compute session from template.
        All other parameters provided  will be overwritten to template, including
        vfolder mounts (not appended!).
        If *name* is ``None``, it creates a new compute session as long as
        the server has enough resources and your API key has remaining quota.
        If *name* is a valid string and there is an existing compute session
        with the same token and the same *image*, then it returns the :class:`ComputeSession`
        instance representing the existing session.

        :param template_id: Task template to apply to compute session.
        :param image: The image name and tag for the compute session.
            Example: ``python:3.6-ubuntu``.
            Check out the full list of available images in your server using (TODO:
            new API).
        :param name: A client-side (user-defined) identifier to distinguish the session among currently
            running sessions.
            It may be used to seamlessly reuse the session already created.

            .. versionchanged:: 19.12.0

               Renamed from ``clientSessionToken``.
        :param type_: Either ``"interactive"`` (default) or ``"batch"``.

            .. versionadded:: 19.09.0
        :param enqueue_only: Just enqueue the session creation request and return immediately,
            without waiting for its startup. (default: ``false`` to preserve the legacy
            behavior)

            .. versionadded:: 19.09.0
        :param max_wait: The time to wait for session startup. If the cluster resource
            is being fully utilized, this waiting time can be arbitrarily long due to
            job queueing.  If the timeout reaches, the returned *status* field becomes
            ``"TIMEOUT"``.  Still in this case, the session may start in the future.

            .. versionadded:: 19.09.0
        :param no_reuse: Raises an explicit error if a session with the same *image* and
            the same *name* already exists instead of returning the information
            of it.

            .. versionadded:: 19.09.0
        :param mounts: The list of vfolder names that belongs to the current API
            access key.
        :param mount_map: Mapping which contains custom path to mount vfolder.
            Key and value of this map should be vfolder name and custom path.
            Default mounts or relative paths are under /home/work.
            If you want different paths, names should be absolute paths.
            The target mount path of vFolders should not overlap with the linux system folders.
            vFolders which has a dot(.) prefix in its name are not affected.
        :param envs: The environment variables which always bypasses the jail policy.
        :param resources: The resource specification. (TODO: details)
        :param cluster_size: The number of containers in this compute session.
            Must be at least 1.

            .. versionadded:: 19.09.0
            .. versionchanged:: 20.09.0
        :param cluster_mode: Set the clustering mode whether to use distributed
            nodes or a single node to spawn multiple containers for the new session.

            .. versionadded:: 20.09.0
        :param tag: An optional string to annotate extra information.
        :param owner: An optional access key that owns the created session. (Only
            available to administrators)

        :returns: The :class:`ComputeSession` instance.
        """
        if name is not undefined:
            if not (4 <= len(name) <= 64):
                raise ValueError("Client session token should be 4 to 64 characters long.")
        else:
            name = f"pysdk-{secrets.token_urlsafe(8)}"

        if domain_name is undefined:
            # Even if config.domain is None, it can be guessed in the manager by user information.
            domain_name = api_session.get().config.domain
        if group_name is undefined:
            group_name = api_session.get().config.group
        if mounts is undefined:
            mounts = []
        if api_session.get().config.vfolder_mounts:
            mounts.extend(api_session.get().config.vfolder_mounts)
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request("POST", f"/{prefix}/_/create-from-template")
        params: dict[str, Any]
        params = {
            "template_id": template_id,
            "tag": tag,
            "image": image,
            "domain": domain_name,
            "group": group_name,
            get_naming(api_session.get().api_version, "name_arg"): name,
            "bootstrap_script": bootstrap_script,
            "enqueueOnly": enqueue_only,
            "maxWaitSeconds": max_wait,
            "dependencies": dependencies,
            "callbackURL": callback_url,
            "reuseIfExists": not no_reuse,
            "startupCommand": startup_command,
            "owner_access_key": owner_access_key,
            "type": type_,
            "starts_at": starts_at,
            "config": {
                "mounts": mounts,
                "mount_map": mount_map,
                "environ": envs,
                "resources": resources,
                "resource_opts": resource_opts,
                "scalingGroup": scaling_group,
            },
        }
        if api_session.get().api_version >= (8, "20240915"):
            if priority is not None:
                params["priority"] = priority
            if batch_timeout is not undefined:
                params["batch_timeout"] = batch_timeout
        if api_session.get().api_version >= (6, "20200815"):
            params["clusterSize"] = cluster_size
            params["clusterMode"] = cluster_mode
        else:
            params["config"]["clusterSize"] = cluster_size  # ty: ignore[invalid-assignment]
        params = cast(dict[str, Any], drop(params, undefined))
        rqst.set_json(params)
        async with rqst.fetch() as resp:
            data = await resp.json()
            o = cls(name, owner_access_key if owner_access_key is not undefined else None)
            if api_session.get().api_version[0] >= 5:
                o.id = UUID(data["sessionId"])
            o.created = data.get("created", True)  # True is for legacy
            o.status = data.get("status", "RUNNING")
            o.service_ports = data.get("servicePorts", [])
            o.domain = domain_name
            o.group = group_name
            return o

    def __init__(self, name: str | None, owner_access_key: str | None = None) -> None:
        self.id = None
        self.name = name
        self.owner_access_key = owner_access_key

    @classmethod
    def from_session_id(cls, session_id: UUID) -> Self:
        o = cls(None, None)
        o.id = session_id
        return o

    def get_session_identity_params(self) -> Mapping[str, str]:
        if self.id:
            identity_params = {
                "sessionId": str(self.id),
            }
        else:
            if self.name is None:
                raise ValueError("Session must have either id or name")
            identity_params = {
                "sessionName": self.name,
            }
            if self.owner_access_key:
                identity_params["owner_access_key"] = self.owner_access_key
        return identity_params

    @property
    def session_identifier(self) -> str:
        """
        Returns the session identifier, preferring the session ID if available,
        otherwise falling back to the session name.
        """
        if self.id:
            return str(self.id)
        if self.name:
            return self.name
        raise ValueError("Session must have either an ID or a name.")

    async def _fetch_session_id_by_name(self) -> UUID:
        rqst = Request("GET", "/session/_/match", params={"id": self.name or ""})
        async with rqst.fetch() as resp:
            data = await resp.json()
        for match in data["matches"]:
            if match["name"] == self.name:
                return UUID(match["id"])
        raise ValueError(f"No session is named {self.name!r}.")

    @api_function
    async def update(
        self,
        *,
        name: str | Undefined = undefined,
        priority: int | Undefined = undefined,
    ) -> dict[str, Any]:
        session_id = self.id or await self._fetch_session_id_by_name()
        client_mutation_id = secrets.token_urlsafe(16)
        query = _d("""
            mutation($input: ModifyComputeSessionInput!) {
                modify_compute_session(input: $input) {
                    item {
                        name
                        priority
                    }
                    clientMutationId
                }
            }
        """)
        inputs: dict[str, Any] = {
            "id": str(session_id),
            "clientMutationId": client_mutation_id,
        }
        set_if_set(inputs, "name", name)
        set_if_set(inputs, "priority", priority)
        variables = {
            "input": inputs,
        }
        data = await api_session.get().Admin._query(query, variables)
        return cast(dict[str, Any], data["modify_compute_session"])

    @api_function
    async def destroy(
        self, *, forced: bool = False, recursive: bool = False
    ) -> dict[str, Any] | None:
        """
        Destroys the compute session.
        Since the server literally kills the container(s), all ongoing executions are
        forcibly interrupted.
        """
        params = {}
        if self.owner_access_key is not None:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        if forced:
            params["forced"] = "true"
        if recursive:
            params["recursive"] = "true"

        rqst = Request(
            "DELETE",
            f"/{prefix}/{self.session_identifier}",
            params=params,
        )
        async with rqst.fetch() as resp:
            if resp.status == 200:
                result: dict[str, Any] = await resp.json()

                return result
        return None

    @api_function
    async def restart(self) -> None:
        """
        Restarts the compute session.
        The server force-destroys the current running container(s), but keeps their
        temporary scratch directories intact.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "PATCH",
            f"/{prefix}/{self.session_identifier}",
            params=params,
        )
        async with rqst.fetch():
            pass

    @api_function
    async def rename(self, new_name: str) -> None:
        """
        Renames Session ID of running compute session.
        """
        params = {"name": new_name}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "POST",
            f"/{prefix}/{self.session_identifier}/rename",
            params=params,
        )
        async with rqst.fetch():
            pass

    @api_function
    async def commit(self) -> dict[str, Any]:
        """
        Commit a running session to a tar file in the agent host.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "POST",
            f"/{prefix}/{self.session_identifier}/commit",
            params=params,
        )
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    async def export_to_image(self, new_image_name: str) -> dict[str, Any]:
        """
        Commits running session to new image and then uploads to designated container registry.
        Requires Backend.AI server set up for per-user image commit feature (24.03).
        """
        params = {"image_name": new_image_name}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "POST",
            f"/{prefix}/{self.session_identifier}/imagify",
            params=params,
        )
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    async def interrupt(self) -> None:
        """
        Tries to interrupt the current ongoing code execution.
        This may fail without any explicit errors depending on the code being
        executed.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "POST",
            f"/{prefix}/{self.session_identifier}/interrupt",
            params=params,
        )
        async with rqst.fetch():
            pass

    @api_function
    async def complete(self, code: str, opts: dict[str, Any] | None = None) -> Iterable[str]:
        """
        Gets the auto-completion candidates from the given code string,
        as if a user has pressed the tab key just after the code in
        IDEs.

        Depending on the language of the compute session, this feature
        may not be supported.  Unsupported sessions returns an empty list.

        :param code: An (incomplete) code text.
        :param opts: Additional information about the current cursor position,
            such as row, col, line and the remainder text.

        :returns: An ordered list of strings.
        """
        opts = {} if opts is None else opts
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "POST",
            f"/{prefix}/{self.session_identifier}/complete",
            params=params,
        )
        rqst.set_json({
            "code": code,
            "options": {
                "row": int(opts.get("row", 0)),
                "col": int(opts.get("col", 0)),
                "line": opts.get("line", ""),
                "post": opts.get("post", ""),
            },
        })
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    async def get_info(self) -> dict[str, Any]:
        """
        Retrieves a brief information about the compute session.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "GET",
            f"/{prefix}/{self.session_identifier}",
            params=params,
        )
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    async def detail(
        self, fields: Sequence[FieldSpec] = _default_session_node_detail_fields
    ) -> dict[str, Any]:
        """
        Retrieves a detailed information about the compute session.
        This is similar to :func:`get_info`, but includes more information
        such as the information about all kernels in the session,
        the list of vfolders mounted to the session, and so on.
        """
        query = _d("""
            query($id: GlobalIDField!) {
                compute_session_node(id: $id) {
                    $fields
                }
            }
        """)
        if self.id is None:
            raise ValueError(
                f"{self!r} must have a valid session ID to invoke the detail() method."
            )
        query = query.replace("$fields", " ".join(f.field_ref for f in fields))
        variables = {"id": to_global_id("compute_session_node", self.id)}
        data = await api_session.get().Admin._query(query, variables)
        compute_session_data = data["compute_session_node"]

        field_mappings = {
            "row_id": "id",
            "kernel_nodes": "kernels",
        }
        result = {}
        for key, value in compute_session_data.items():
            if key.endswith("_nodes") and isinstance(value, dict):
                flattened_data = flatten_connection(value)
                new_key = field_mappings.get(key, key)
                result[new_key] = flattened_data
                continue

            new_key = field_mappings.get(key, key)
            result[new_key] = value

        return result

    @api_function
    async def get_logs(self, kernel_id: UUID | None = None) -> dict[str, Any]:
        """
        Retrieves the console log of the compute session container.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        if kernel_id is not None:
            params["kernel_id"] = str(kernel_id)
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "GET",
            f"/{prefix}/{self.session_identifier}/logs",
            params=params,
        )
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    async def get_dependency_graph(self) -> dict[str, Any]:
        """
        Retrieves the root node of dependency graph of the compute session.
        """
        params = {}

        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key

        prefix = get_naming(api_session.get().api_version, "path")

        rqst = Request(
            "GET",
            f"/{prefix}/{self.session_identifier}/dependency-graph",
            params=params,
        )

        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    async def get_status_history(self) -> dict[str, Any]:
        """
        Retrieves the status transition history of the compute session.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "GET",
            f"/{prefix}/{self.session_identifier}/status-history",
            params=params,
        )
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    async def execute(
        self,
        run_id: str | None = None,
        code: str | None = None,
        mode: str = "query",
        opts: dict[str, Any] | None = None,
    ) -> dict[str, Any]:
        """
        Executes a code snippet directly in the compute session or sends a set of
        build/clean/execute commands to the compute session.

        For more details about using this API, please refer :doc:`the official API
        documentation <user-api/intro>`.

        :param run_id: A unique identifier for a particular run loop.  In the
            first call, it may be ``None`` so that the server auto-assigns one.
            Subsequent calls must use the returned ``runId`` value to request
            continuation or to send user inputs.
        :param code: A code snippet as string.  In the continuation requests, it
            must be an empty string.  When sending user inputs, this is where the
            user input string is stored.
        :param mode: A constant string which is one of ``"query"``, ``"batch"``,
            ``"continue"``, and ``"user-input"``.
        :param opts: A dict for specifying additional options. Mainly used in the
            batch mode to specify build/clean/execution commands.
            See :ref:`the API object reference <batch-execution-query-object>`
            for details.

        :returns: :ref:`An execution result object <execution-result-object>`
        """
        opts = opts if opts is not None else {}
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        if mode in {"query", "continue", "input"}:
            if code is None:
                raise ValueError("The code argument must be a valid string even when empty.")
            rqst = Request(
                "POST",
                f"/{prefix}/{self.session_identifier}",
                params=params,
            )
            rqst.set_json({
                "mode": mode,
                "code": code,
                "runId": run_id,
            })
        elif mode == "batch":
            rqst = Request(
                "POST",
                f"/{prefix}/{self.session_identifier}",
                params=params,
            )
            rqst.set_json({
                "mode": mode,
                "code": code,
                "runId": run_id,
                "options": {
                    "clean": opts.get("clean", None),
                    "build": opts.get("build", None),
                    "buildLog": bool(opts.get("buildLog", False)),
                    "exec": opts.get("exec", None),
                },
            })
        elif mode == "complete":
            rqst = Request(
                "POST",
                f"/{prefix}/{self.session_identifier}",
                params=params,
            )
            rqst.set_json({
                "code": code,
                "options": {
                    "row": int(opts.get("row", 0)),
                    "col": int(opts.get("col", 0)),
                    "line": opts.get("line", ""),
                    "post": opts.get("post", ""),
                },
            })
        else:
            raise BackendClientError(f"Invalid execution mode: {mode}")
        async with rqst.fetch() as resp:
            result = await resp.json()
            return cast(dict[str, Any], result["result"])

    @api_function
    async def upload(
        self,
        files: Sequence[str | Path],
        basedir: str | Path | None = None,
        show_progress: bool = False,
    ) -> Any:
        """
        Uploads the given list of files to the compute session.
        You may refer them in the batch-mode execution or from the code
        executed in the server afterwards.

        :param files: The list of file paths in the client-side.
            If the paths include directories, the location of them in the compute
            session is calculated from the relative path to *basedir* and all
            intermediate parent directories are automatically created if not exists.

            For example, if a file path is ``/home/user/test/data.txt`` (or
            ``test/data.txt``) where *basedir* is ``/home/user`` (or the current
            working directory is ``/home/user``), the uploaded file is located at
            ``/home/work/test/data.txt`` in the compute session container.
        :param basedir: The directory prefix where the files reside.
            The default value is the current working directory.
        :param show_progress: Displays a progress bar during uploads.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        base_path = Path.cwd() if basedir is None else Path(basedir).resolve()
        files = [Path(file).resolve() for file in files]
        total_size = 0
        for file_path in files:
            total_size += Path(file_path).stat().st_size
        tqdm_obj = tqdm(
            desc="Uploading files",
            unit="bytes",
            unit_scale=True,
            total=total_size,
            disable=not show_progress,
        )
        with tqdm_obj:
            attachments = []
            for file_path in files:
                try:
                    attachments.append(
                        AttachedFile(
                            str(Path(file_path).relative_to(base_path)),
                            ProgressReportingReader(str(file_path), tqdm_instance=tqdm_obj),
                            "application/octet-stream",
                        )
                    )
                except ValueError:
                    msg = f'File "{file_path}" is outside of the base directory "{base_path}".'
                    raise ValueError(msg) from None
            rqst = Request(
                "POST",
                f"/{prefix}/{self.session_identifier}/upload",
                params=params,
            )
            rqst.attach_files(attachments)
            async with rqst.fetch() as resp:
                return resp

    @api_function
    async def download(
        self,
        files: Sequence[str | Path],
        dest: str | Path = ".",
        show_progress: bool = False,
    ) -> dict[str, Any]:
        """
        Downloads the given list of files from the compute session.

        :param files: The list of file paths in the compute session.
            If they are relative paths, the path is calculated from
            ``/home/work`` in the compute session container.
        :param dest: The destination directory in the client-side.
        :param show_progress: Displays a progress bar during downloads.
        """
        params: dict[str, str | list[str]] = {
            "files": [*map(str, files)],
        }
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "POST",
            f"/{prefix}/{self.session_identifier}/download",
            params=params,
        )
        file_names = []
        async with rqst.fetch() as resp:
            loop = current_loop()
            tqdm_obj = tqdm(
                desc="Downloading files",
                unit="bytes",
                unit_scale=True,
                total=resp.content.total_bytes,
                disable=not show_progress,
            )
            reader = aiohttp.MultipartReader.from_response(resp.raw_response)
            with tqdm_obj as pbar:
                while True:
                    part = await reader.next()
                    if part is None:
                        break
                    if not isinstance(part, aiohttp.BodyPartReader):
                        raise TypeError(f"Expected BodyPartReader, got {type(part).__name__}")
                    content_encoding = part.headers.get(hdrs.CONTENT_ENCODING, "identity").lower()
                    if content_encoding != "identity":
                        raise ValueError(
                            f"Unexpected content encoding: {content_encoding}, expected 'identity'"
                        )
                    content_transfer = part.headers.get(
                        hdrs.CONTENT_TRANSFER_ENCODING, "binary"
                    ).lower()
                    if content_transfer not in ("binary", "8bit", "7bit"):
                        raise ValueError(
                            f"Unexpected content transfer encoding: {content_transfer}"
                        )
                    fp = tempfile.NamedTemporaryFile(suffix=".tar", delete=False)
                    while True:
                        chunk = await part.read_chunk(DEFAULT_CHUNK_SIZE)
                        if not chunk:
                            break
                        await loop.run_in_executor(None, functools.partial(fp.write, chunk))
                        pbar.update(len(chunk))
                    fp.close()
                    with tarfile.open(fp.name) as tarf:
                        tarf.extractall(path=dest, filter=tarfile.data_filter)
                        file_names.extend(tarf.getnames())
                    Path(fp.name).unlink()
        return {"file_names": file_names}

    @api_function
    async def list_files(self, path: str | Path = ".") -> dict[str, Any]:
        """
        Gets the list of files in the given path inside the compute session
        container.

        :param path: The directory path in the compute session.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "GET",
            f"/{prefix}/{self.session_identifier}/files",
            params=params,
        )
        rqst.set_json({
            "path": path,
        })
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    async def stream_app_info(self) -> Mapping[str, Any]:
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        id_or_name = get_id_or_name(api_session.get().api_version, self)
        api_request = Request(
            "GET",
            f"/stream/{prefix}/{id_or_name}/apps",
            params=params,
        )
        async with api_request.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return cast(Mapping[str, Any], result)

    @api_function
    async def get_abusing_report(self) -> Mapping[str, Any]:
        """
        Retrieves abusing reports of session's sibling kernels.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "GET",
            f"/{prefix}/{self.session_identifier}/abusing-report",
            params=params,
        )
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return cast(Mapping[str, Any], result)

    @api_function
    async def start_service(
        self,
        app: str,
        *,
        port: int | Undefined = undefined,
        envs: dict[str, Any] | Undefined = undefined,
        arguments: dict[str, Any] | Undefined = undefined,
        login_session_token: str | Undefined = undefined,
    ) -> Mapping[str, Any]:
        """
        Starts application from Backend.AI session and returns access credentials
        to access AppProxy endpoint.
        """
        body: dict[str, Any] = {"app": app}
        if port is not undefined:
            body["port"] = port
        if envs is not undefined:
            body["envs"] = json.dumps(envs)
        if arguments is not undefined:
            body["arguments"] = json.dumps(arguments)
        if login_session_token is not undefined:
            body["login_session_token"] = login_session_token

        prefix = get_naming(api_session.get().api_version, "path")
        rqst = Request(
            "POST",
            f"/{prefix}/{self.session_identifier}/start-service",
        )
        rqst.set_json(body)
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    # only supported in AsyncAPISession
    def listen_events(self, scope: str = "*") -> SSEContextManager:
        """
        Opens the stream of the kernel lifecycle events.
        Only the master kernel of each session is monitored.

        :returns: a :class:`StreamEvents` object.
        """
        if api_session.get().api_version[0] >= 6:
            request = Request(
                "GET",
                "/events/session",
                params={
                    **self.get_session_identity_params(),
                    "scope": scope,
                },
            )
        else:
            if self.name is None:
                raise ValueError("Session name is required for API version < 6")
            params = {
                get_naming(api_session.get().api_version, "event_name_arg"): self.name,
            }
            if self.owner_access_key:
                params["owner_access_key"] = self.owner_access_key
            path = get_naming(api_session.get().api_version, "session_events_path")
            request = Request(
                "GET",
                path,
                params=params,
            )
        return request.connect_events()

    stream_events = listen_events  # legacy alias

    # only supported in AsyncAPISession
    def stream_pty(self) -> WebSocketContextManager:
        """
        Opens a pseudo-terminal of the kernel (if supported) streamed via
        websockets.

        :returns: a :class:`StreamPty` object.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        id_or_name = get_id_or_name(api_session.get().api_version, self)
        request = Request(
            "GET",
            f"/stream/{prefix}/{id_or_name}/pty",
            params=params,
        )
        return request.connect_websocket(response_cls=StreamPty)

    # only supported in AsyncAPISession
    def stream_execute(
        self, code: str = "", *, mode: str = "query", opts: dict[str, Any] | None = None
    ) -> WebSocketContextManager:
        """
        Executes a code snippet in the streaming mode.
        Since the returned websocket represents a run loop, there is no need to
        specify *run_id* explicitly.
        """
        params = {}
        if self.owner_access_key:
            params["owner_access_key"] = self.owner_access_key
        prefix = get_naming(api_session.get().api_version, "path")
        id_or_name = get_id_or_name(api_session.get().api_version, self)
        opts = {} if opts is None else opts
        if mode == "query":
            opts = {}
        elif mode == "batch":
            opts = {
                "clean": opts.get("clean"),
                "build": opts.get("build"),
                "buildLog": bool(opts.get("buildLog", False)),
                "exec": opts.get("exec"),
            }
        else:
            msg = f"Invalid stream-execution mode: {mode}"
            raise BackendClientError(msg)
        request = Request(
            "GET",
            f"/stream/{prefix}/{id_or_name}/execute",
            params=params,
        )

        async def send_code(ws: WebSocketResponse) -> None:
            await ws.send_json({
                "code": code,
                "mode": mode,
                "options": opts,
            })

        return request.connect_websocket(on_enter=send_code)


class InferenceSession(BaseFunction):
    """
    Provides various interactions with inference sessions in Backend.AI.
    """

    id: UUID | None
    name: str | None
    owner_access_key: str | None
    created: bool
    status: str
    service_ports: list[str]
    domain: str
    group: str
    # endpoint: Endpoint

    @api_function
    @classmethod
    async def paginated_list(
        cls,
        status: str | None = None,
        access_key: str | None = None,
        *,
        fields: Sequence[FieldSpec] = _default_list_fields,
        page_offset: int = 0,
        page_size: int = 20,
        _filter: str | None = None,
        _order: str | None = None,
    ) -> PaginatedResult[dict[str, Any]]:
        """
        Fetches the list of inference sessions.
        """
        return await fetch_paginated_result(
            "inference_session_list",
            {
                "status": (status, "String"),
                "access_key": (access_key, "String"),
            },
            fields,
            page_offset=page_offset,
            page_size=page_size,
        )

    @api_function
    @classmethod
    async def hello(cls) -> dict[str, Any]:
        rqst = Request("GET", "/")
        async with rqst.fetch() as resp:
            result: dict[str, Any] = await resp.json()

            return result

    @api_function
    @classmethod
    async def get_task_logs(
        cls,
        task_id: str,
        *,
        chunk_size: int = 8192,
    ) -> AsyncIterator[bytes]:
        raise NotImplementedError

    @api_function
    @classmethod
    async def get_or_create(
        cls,
        image: str,
        *,
        name: str | None = None,
        type_: str = SessionTypes.INFERENCE.value,
        starts_at: str | None = None,
        enqueue_only: bool = False,
        max_wait: int = 0,
        no_reuse: bool = False,
        dependencies: Sequence[UUID] | None = None,
        callback_url: str | None = None,
        mounts: list[str] | None = None,
        mount_map: Mapping[str, str] | None = None,
        mount_options: Mapping[str, MountOption] | None = None,
        mount_ids: list[UUID] | None = None,
        mount_id_map: Mapping[UUID, str] | None = None,
        envs: Mapping[str, str] | None = None,
        startup_command: str | None = None,
        resources: Mapping[str, str] | None = None,
        resource_opts: Mapping[str, str | int | bool] | None = None,
        cluster_size: int = 1,
        cluster_mode: ClusterMode = ClusterMode.SINGLE_NODE,
        domain_name: str | None = None,
        group_name: str | None = None,
        bootstrap_script: str | None = None,
        tag: str | None = None,
        architecture: str | None = None,
        scaling_group: str | None = None,
        owner_access_key: str | None = None,
        preopen_ports: list[int] | None = None,
        assign_agent: list[str] | None = None,
    ) -> InferenceSession:
        """
        Get-or-creates an inference session.
        """
        raise NotImplementedError

    @api_function
    @classmethod
    async def create_from_template(
        cls,
        template_id: str,
        *,
        name: str | Undefined = undefined,
        type_: str | Undefined = undefined,
        starts_at: str | None = None,
        enqueue_only: bool | Undefined = undefined,
        max_wait: int | Undefined = undefined,
        dependencies: Sequence[UUID] | None = None,  # cannot be stored in templates
        no_reuse: bool | Undefined = undefined,
        image: str | Undefined = undefined,
        mounts: list[str] | Undefined = undefined,
        mount_map: Mapping[str, str] | Undefined = undefined,
        envs: Mapping[str, str] | Undefined = undefined,
        startup_command: str | Undefined = undefined,
        resources: Mapping[str, int] | Undefined = undefined,
        resource_opts: Mapping[str, str | int | bool] | Undefined = undefined,
        cluster_size: int | Undefined = undefined,
        cluster_mode: ClusterMode | Undefined = undefined,
        domain_name: str | Undefined = undefined,
        group_name: str | Undefined = undefined,
        bootstrap_script: str | Undefined = undefined,
        tag: str | Undefined = undefined,
        architecture: str | Undefined = undefined,
        scaling_group: str | Undefined = undefined,
        owner_access_key: str | Undefined = undefined,
    ) -> InferenceSession:
        """
        Get-or-creates an inference session from template.
        """
        raise NotImplementedError

    def __init__(self, name: str | None, owner_access_key: str | None = None) -> None:
        self.id = None
        self.name = name
        self.owner_access_key = owner_access_key

    @classmethod
    def from_session_id(cls, session_id: UUID) -> InferenceSession:
        o = cls(None, None)
        o.id = session_id
        return o

    def get_session_identity_params(self) -> Mapping[str, str]:
        if self.id:
            identity_params = {
                "sessionId": str(self.id),
            }
        else:
            if self.name is None:
                raise ValueError("Session must have either id or name")
            identity_params = {
                "sessionName": self.name,
            }
            if self.owner_access_key:
                identity_params["owner_access_key"] = self.owner_access_key
        return identity_params

    @api_function
    async def destroy(self, *, forced: bool = False) -> None:
        """
        Destroys the inference session.
        """
        raise NotImplementedError

    @api_function
    async def restart(self) -> None:
        """
        Restarts the inference session.
        """
        raise NotImplementedError

    @api_function
    async def rename(self, new_id: str) -> None:
        """
        Renames Session ID or running inference session.
        """
        raise NotImplementedError

    @api_function
    async def commit(self) -> None:
        """
        Commit a running session to a tar file in the agent host.
        """
        raise NotImplementedError

    @api_function
    async def interrupt(self) -> None:
        """
        Tries to interrupt the current ongoing code execution.
        This may fail without any explicit errors depending on the code being
        executed.
        """
        raise NotImplementedError

    @api_function
    async def complete(self, code: str, opts: dict[str, Any] | None = None) -> Iterable[str]:
        """
        Gets the auto-completion candidates from the given code string,
        as if an user has passed the tab key just after the code in
        IDEs.
        """
        raise NotImplementedError

    @api_function
    async def get_info(self) -> None:
        """
        Retrieves a brief information about the inference session.
        """
        raise NotImplementedError

    @api_function
    async def get_logs(self) -> None:
        """
        Retrieves the console log of the inference session container.
        """
        raise NotImplementedError

    @api_function
    async def get_status_history(self) -> None:
        """
        Retrieves the status transition history of the inference session.
        """
        raise NotImplementedError

    @api_function
    async def upload(
        self,
        files: Sequence[str | Path],
        basedir: str | Path | None = None,
        show_progress: bool = False,
    ) -> None:
        """
        Uploads the given list of files to the inference session.
        """
        raise NotImplementedError

    @api_function
    async def download(
        self,
        files: Sequence[str | Path],
        dest: str | Path = ".",
        show_progress: bool = False,
    ) -> None:
        """
        Downloads the given list of files from the inference session.
        """
        raise NotImplementedError

    @api_function
    async def list_files(self, path: str | Path = ".") -> None:
        """
        Gets the list of files in the given path inside the inference session
        container.
        """
        raise NotImplementedError

    @api_function
    async def stream_app_info(self) -> None:
        raise NotImplementedError

    @api_function
    async def get_abusing_report(self) -> None:
        """
        Retrieves abusing reports of session's sibling kernels.
        """
        raise NotImplementedError


class StreamPty(WebSocketResponse):
    """
    A derivative class of :class:`~ai.backend.client.request.WebSocketResponse` which
    provides additional functions to control the terminal.
    """

    __slots__ = ("ws",)

    async def resize(self, rows: int, cols: int) -> None:
        await self.ws.send_str(
            json.dumps({
                "type": "resize",
                "rows": rows,
                "cols": cols,
            })
        )

    async def restart(self) -> None:
        await self.ws.send_str(
            json.dumps({
                "type": "restart",
            })
        )
