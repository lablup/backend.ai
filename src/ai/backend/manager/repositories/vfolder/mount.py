from __future__ import annotations

import logging
import os.path
import uuid
from collections.abc import Awaitable, Callable, Iterable, Mapping, Sequence
from pathlib import PurePosixPath
from typing import Any, cast

import sqlalchemy as sa
from sqlalchemy.ext.asyncio import AsyncConnection as SAConnection

from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.types import EntityIdentifier
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.permission.types import Permission
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.types import (
    MountPermission,
    VFolderHostPermission,
    VFolderID,
    VFolderMount,
    VFolderMountOptions,
    VFolderMountPolicy,
    VFolderMountRequest,
    VFolderUsageMode,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.data.project.types import ProjectType as DataProjectType
from ai.backend.manager.data.vfolder.types import VFolderOperationStatus, VFolderOwnershipType
from ai.backend.manager.data.vfolder_auto_mount.types import VFolderAutoMountData
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.errors.storage import (
    InsufficientStoragePermission,
    VFolderNotFound,
    VFolderOperationFailed,
    VFolderPermissionError,
)
from ai.backend.manager.models.project.row import groups as groups_table
from ai.backend.manager.models.scopes import OperationScope
from ai.backend.manager.models.specs.orders.condition import ConditionOrder
from ai.backend.manager.models.user.queries import (
    joined_project_ids_query,
    personal_project_id_query,
)
from ai.backend.manager.models.vfolder.row import (
    VFolderRow,
    VFolderUserMountPolicyRow,
    vfolders,
)
from ai.backend.manager.models.vfolder.scopes import (
    ProjectVFolderTarget,
    UserVFolderTarget,
)
from ai.backend.manager.models.vfolder.searchable_fields import VFolderSearchableFields
from ai.backend.manager.repositories.vfolder.host_permission import ensure_host_permission_allowed
from ai.backend.manager.repositories.vfolder.mount_policy import resolve_mount_policy
from ai.backend.manager.types import UserScope

log = StructuredLogger(logging.getLogger(__spec__.name))

__all__: Sequence[str] = (
    "HeldPermissions",
    "joined_project_ids",
    "prepare_vfolder_mounts",
    "query_reachable_vfolders",
)

type HeldPermissions = Callable[
    [Sequence[VFolderUUID]], Awaitable[Mapping[EntityIdentifier, Permission]]
]


def _normalize_mount_subpath(raw_subpath: str | None) -> str:
    """Normalize a UUID-keyed mount's ``subpath`` option and reject any
    attempt to escape the vfolder root.

    Returns the normalized subpath (or ``"."`` when nothing was supplied).
    Raises :class:`InvalidAPIParameters` when the normalized form would
    leave the vfolder root via ``..``, ``../…``, or an absolute path.

    Note: ``PurePosixPath('..').is_relative_to('.')`` is ``True`` in
    Python ≥ 3.12, so the ``is_relative_to`` shorthand cannot be used
    as the escape guard — the explicit checks below are required.
    """
    candidate = raw_subpath if raw_subpath else "."
    normed = os.path.normpath(candidate)
    if normed == ".." or normed.startswith("../") or PurePosixPath(normed).is_absolute():
        raise InvalidAPIParameters(
            f"The subpath '{candidate}' must not escape the vfolder root.",
        )
    return normed


def check_overlapping_mounts(mounts: Iterable[str | PurePosixPath]) -> None:
    for p1 in mounts:
        for p2 in mounts:
            _p1 = PurePosixPath(p1)
            _p2 = PurePosixPath(p2)
            if _p1 == _p2:
                continue
            if _p1.is_relative_to(_p2):
                raise InvalidAPIParameters(
                    f"VFolder path '{_p1}' overlaps with '{_p2}'",
                )


def is_mount_duplicate(
    folder_id: VFolderID, subpath: PurePosixPath, mounts: Iterable[VFolderMount]
) -> bool:
    for mount in mounts:
        if mount.vfid != folder_id:
            continue
        if subpath.is_relative_to(mount.vfsubpath) or mount.vfsubpath.is_relative_to(subpath):
            return True
    return False


async def joined_project_ids(conn: SAConnection, user_id: UserID) -> Sequence[ProjectID]:
    """The projects the user has joined."""
    rows = await conn.scalars(joined_project_ids_query(user_id))
    return [ProjectID(row) for row in rows]


async def session_mount_project_ids(conn: SAConnection, user_scope: UserScope) -> list[ProjectID]:
    """The projects a session mounts vfolders from: the owner's joined projects, and the
    session's project when the owner is a superadmin."""
    project_ids = list(await joined_project_ids(conn, UserID(user_scope.user_uuid)))
    session_project_id = ProjectID(user_scope.group_id)
    if (
        user_scope.user_role == UserRole.SUPERADMIN
        and user_scope.group_id != uuid.UUID(int=0)
        and session_project_id not in project_ids
    ):
        project_ids.append(session_project_id)
    return project_ids


async def query_reachable_vfolders(
    conn: SAConnection,
    user_scope: UserScope,
    project_ids: Sequence[ProjectID],
    conditions: sa.ColumnElement[bool],
    held_permissions: HeldPermissions,
) -> list[dict[str, Any]]:
    """The vfolders matching ``conditions`` that the user's personal project or one of
    ``project_ids`` holds and the user may read, the session's project first.

    Each row carries the mount level the user gets on it: the folder's default, the
    user's own policy row over it, and read-write for the owner. ``none`` is kept on
    the row so a request naming the folder can be refused rather than not found.
    """
    user_id = UserID(user_scope.user_uuid)
    scopes: list[OperationScope] = [UserVFolderTarget(user_id=user_id)]
    scopes.extend(ProjectVFolderTarget(project_id=pid) for pid in project_ids)
    membership = VFolderSearchableFields.linked.membership
    project_id = ProjectID(user_scope.group_id)
    rows = (
        await conn.execute(
            sa.select(vfolders)
            .where(conditions, sa.or_(*(scope.to_condition()() for scope in scopes)))
            .order_by(
                ConditionOrder(membership.reached_by(ProjectEntityType(), project_id)).first(),
                ConditionOrder(membership.shared_to(user_id)).last(),
            )
        )
    ).all()
    vfolder_ids = [VFolderUUID(row.id) for row in rows]
    held = await held_permissions(vfolder_ids)
    policies = {
        VFolderUUID(policy.vfolder_id): VFolderMountPolicy(policy.permission)
        for policy in (
            await conn.execute(
                sa.select(
                    VFolderUserMountPolicyRow.vfolder_id, VFolderUserMountPolicyRow.permission
                ).where(
                    VFolderUserMountPolicyRow.user_id == user_id,
                    VFolderUserMountPolicyRow.vfolder_id.in_(vfolder_ids),
                )
            )
        ).all()
    }
    reachable: list[dict[str, Any]] = []
    for row in rows:
        bits = held.get(VFolderUUID(row.id), Permission.NONE)
        if not bits.covers(Permission.READ):
            continue
        level = resolve_mount_policy(
            user_id,
            owner_user_id=row.user,
            default_mount_permission=row.default_mount_permission,
            held=bits,
            user_policy=policies.get(VFolderUUID(row.id)),
        )
        reachable.append({**row._mapping, "permission": level})
    return reachable


def _is_local_folder_of_project(vfolder: Mapping[str, Any], project_id: ProjectID) -> bool:
    """Whether ``vfolder`` is the project-owned ``.local`` folder of ``project_id``. It is mounted
    into every session of the project without an auto-mount: each user gets their own
    ``<user uuid hex>`` directory of it at ``/home/work/.local``, for user-installed packages."""
    return bool(
        vfolder["name"] == ".local"
        and vfolder["ownership_type"] == VFolderOwnershipType.GROUP
        and vfolder["group"] == project_id
    )


async def prepare_vfolder_mounts(
    conn: SAConnection,
    storage_manager: StorageSessionManager,
    allowed_vfolder_types: Sequence[str],
    user_scope: UserScope,
    resource_policy: Mapping[str, Any],
    mount_requests: Sequence[VFolderMountRequest],
    held_permissions: HeldPermissions,
    auto_mounts: Sequence[VFolderAutoMountData] = (),
) -> Sequence[VFolderMount]:
    """
    Determine the actual mount information from the requested vfolder lists,
    vfolder configurations, and the given user scope.

    ``auto_mounts`` follow the requests. One that may not be mounted, or whose destination
    is already used, is left out instead of rejecting the session.
    """
    requested_mounts: list[str] = []
    requested_vfolder_names: dict[str | uuid.UUID | int, str] = {}
    requested_vfolder_ids: set[uuid.UUID] = set()
    requested_vfolder_subpaths: dict[str | uuid.UUID | int, str] = {}
    requested_vfolder_dstpaths: dict[str | uuid.UUID | int, str] = {}
    requested_mount_options: dict[str | uuid.UUID | int, VFolderMountOptions] = {}
    matched_vfolder_mounts: list[VFolderMount] = []
    # A vfolder referenced by UUID may be requested several times, each with a
    # different subpath/destination. Key each such request by its index in
    # ``mount_requests`` instead of the bare UUID so the entries no longer
    # collapse to one-per-vfolder; ``uuid_request_indices`` records which
    # request keys target each vfolder UUID (lablup/backend.ai#11936).
    uuid_request_indices: dict[uuid.UUID, list[int]] = {}

    # Split the requests into the UUID-referenced and name-referenced surfaces,
    # capturing each request's subpath, destination, and options up front.
    for index, req in enumerate(mount_requests):
        if isinstance(req.ref, uuid.UUID):
            requested_vfolder_ids.add(req.ref)
            uuid_request_indices.setdefault(req.ref, []).append(index)
            requested_mount_options[index] = req.options
            requested_vfolder_subpaths[index] = _normalize_mount_subpath(req.options.subpath)
            if req.dst_path is not None:
                requested_vfolder_dstpaths[index] = req.dst_path
        else:
            name, _, subpath = req.ref.partition("/")
            if not PurePosixPath(os.path.normpath(req.ref)).is_relative_to(name):
                raise InvalidAPIParameters(
                    f"The subpath '{subpath}' should designate a subdirectory of the vfolder '{name}'.",
                )
            requested_mounts.append(req.ref)
            requested_mount_options[req.ref] = req.options
            requested_vfolder_names[req.ref] = name
            requested_vfolder_subpaths[req.ref] = os.path.normpath(subpath)
            if req.dst_path is not None:
                requested_vfolder_dstpaths[req.ref] = req.dst_path

    # Check if there are overlapping mount sources
    for p1 in requested_mounts:
        for p2 in requested_mounts:
            if p1 == p2:
                continue
            if PurePosixPath(p1).is_relative_to(PurePosixPath(p2)):
                raise InvalidAPIParameters(
                    f"VFolder source path '{p1}' overlaps with '{p2}'",
                )

    # Fetch MODEL_STORE project IDs for cross-project mount allowance
    _ms_query = sa.select(groups_table.c.id).where(
        sa.and_(
            groups_table.c.domain_name == user_scope.domain_name,
            groups_table.c.type == DataProjectType.MODEL_STORE,
        )
    )
    _ms_result = await conn.execute(_ms_query)
    model_store_project_ids: set[uuid.UUID] = {row.id for row in _ms_result.fetchall()}
    # The folders of the session owner's personal project are the owner's own, so a session
    # the owner starts in any project may mount them.
    owner_personal_project_id = await conn.scalar(
        sa.select(personal_project_id_query(UserID(user_scope.user_uuid)))
    )

    project_id = ProjectID(user_scope.group_id)
    local_folder_of_project = sa.and_(
        VFolderRow.name == ".local",
        VFolderRow.ownership_type == VFolderOwnershipType.GROUP,
        VFolderRow.group == project_id,
    )
    # The vfolders this session may mount: the auto-mounted ones, the project's ``.local`` and
    # the requested ones, not deleted. ``query_reachable_vfolders`` narrows them to the ones
    # the user can read.
    extra_vf_conds: sa.ColumnElement[bool] = sa.or_(
        VFolderRow.id.in_([auto_mount.vfolder_id for auto_mount in auto_mounts]),
        local_folder_of_project,
    )
    if requested_vfolder_names:
        extra_vf_conds = sa.or_(
            extra_vf_conds, vfolders.c.name.in_(requested_vfolder_names.values())
        )
    if requested_vfolder_ids:
        extra_vf_conds = sa.or_(
            extra_vf_conds,
            VFolderRow.id.in_(requested_vfolder_ids),
        )
    extra_vf_conds = sa.and_(
        extra_vf_conds, VFolderRow.status.not_in(VFolderOperationStatus.dead())
    )
    accessible_vfolders = await query_reachable_vfolders(
        conn,
        user_scope,
        await session_mount_project_ids(conn, user_scope),
        extra_vf_conds,
        held_permissions,
    )

    # Fast-path for empty requested mounts
    if not accessible_vfolders:
        if requested_vfolder_names or requested_vfolder_ids:
            raise VFolderNotFound("There is no accessible vfolders at all.")
        return []

    resolved_vfolder_ids: set[uuid.UUID] = set()
    vfolders_by_uuid_request: dict[str | uuid.UUID | int, dict[str, Any]] = {
        index: row
        for row in accessible_vfolders
        for index in uuid_request_indices.get(row["id"], ())
    }
    for row in accessible_vfolders:
        vfid = row["id"]
        name = row["name"]
        if vfid in requested_vfolder_ids:
            resolved_vfolder_ids.add(vfid)
            # Bind every UUID-referenced request for this vfolder to its
            # resolved name. Each request keeps its own subpath/destination/
            # options (captured above), so multiple subpaths of one vfolder
            # all survive into the mount loop (lablup/backend.ai#11936). Source
            # overlap for these is enforced later by ``is_mount_duplicate``.
            for index in uuid_request_indices.get(vfid, ()):
                requested_vfolder_names[index] = name

    # A UUID-referenced request that matched no accessible vfolder would
    # otherwise be silently dropped (its index never enters the mount loop
    # below). Surface it like the name-referenced path does, so the caller
    # learns the requested mount was not honored (lablup/backend.ai#11936).
    if unresolved_vfolder_ids := (requested_vfolder_ids - resolved_vfolder_ids):
        raise VFolderNotFound(
            "VFolder(s) not found or accessible: "
            + ", ".join(sorted(str(vfid) for vfid in unresolved_vfolder_ids))
        )

    # add automount folder list into requested_vfolder_names
    # and requested_vfolder_subpath
    auto_mount_keys: set[str | uuid.UUID | int] = set()
    for row in accessible_vfolders:
        if _is_local_folder_of_project(row, project_id):
            auto_mount_keys.add(row["id"])
            vfolders_by_uuid_request[row["id"]] = row
            requested_vfolder_names[row["id"]] = row["name"]
            requested_vfolder_subpaths[row["id"]] = "."
            requested_vfolder_dstpaths[row["id"]] = "/home/work/.local"
    accessible_vfolders_by_id = {row["id"]: row for row in accessible_vfolders}
    for index, auto_mount in enumerate(auto_mounts, start=len(mount_requests)):
        if (vfolder := accessible_vfolders_by_id.get(auto_mount.vfolder_id)) is None:
            continue
        permission = MountPermission(auto_mount.mount_permission.value)
        if vfolder["permission"] == VFolderMountPolicy.READ_ONLY:
            permission = MountPermission.READ_ONLY
        auto_mount_keys.add(index)
        vfolders_by_uuid_request[index] = vfolder
        requested_vfolder_names[index] = vfolder["name"]
        requested_vfolder_subpaths[index] = _normalize_mount_subpath(auto_mount.subpath)
        requested_vfolder_dstpaths[index] = str(
            PurePosixPath("/home/work", auto_mount.mount_destination)
        )
        requested_mount_options[index] = VFolderMountOptions(permission=permission)

    # The session's project comes first, so its folder wins a name shared with another.
    accessible_vfolders_map: dict[str, dict[str, Any]] = {}
    for accessible_vfolder in accessible_vfolders:
        accessible_vfolders_map.setdefault(accessible_vfolder["name"], accessible_vfolder)
    for requested_key, vfolder_name in requested_vfolder_names.items():
        vfolder = vfolders_by_uuid_request.get(requested_key) or accessible_vfolders_map.get(
            vfolder_name
        )
        if vfolder is None:
            raise VFolderNotFound(f"VFolder {vfolder_name} is not found or accessible.")
        is_auto_mount = requested_key in auto_mount_keys
        # Two mounts at one destination reject the session, so the auto-mount gives way to the
        # requested mounts and the auto-mounts before it there. One above or below another
        # mount still rejects the session, as a requested mount does.
        if is_auto_mount and any(
            mount.kernel_path == PurePosixPath(requested_vfolder_dstpaths[requested_key])
            for mount in matched_vfolder_mounts
        ):
            log.trace("auto-mount skipped, destination already used", vfolder_id=vfolder["id"])
            continue
        if vfolder["permission"] == VFolderMountPolicy.NONE:
            if is_auto_mount:
                log.trace(
                    "auto-mount vfolder skipped, mount policy is none",
                    vfolder_id=vfolder["id"],
                )
                continue
            raise VFolderPermissionError(f"VFolder {vfolder_name} is not permitted to be mounted.")
        try:
            await ensure_host_permission_allowed(
                conn,
                vfolder["host"],
                allowed_vfolder_types=allowed_vfolder_types,
                user_uuid=user_scope.user_uuid,
                resource_policy=resource_policy,
                domain_name=user_scope.domain_name,
                group_id=user_scope.group_id,
                permission=VFolderHostPermission.MOUNT_IN_SESSION,
            )
        except InsufficientStoragePermission as e:
            if is_auto_mount:
                log.trace(
                    "auto-mount vfolder skipped, insufficient permission",
                    vfolder_id=vfolder["id"],
                )
                continue
            raise InsufficientStoragePermission(
                f"Permission denied to mount VFolder '{vfolder_name}' on host '{vfolder['host']}'. {e.extra_msg}",
                e.extra_data,
            ) from e
        if unmanaged_path := cast(str | None, vfolder["unmanaged_path"]):
            vfid = VFolderID(vfolder["quota_scope_id"], vfolder["id"])
            vfsubpath = PurePosixPath(".")
            if is_mount_duplicate(vfid, vfsubpath, matched_vfolder_mounts):
                continue
            kernel_path_raw = requested_vfolder_dstpaths.get(requested_key)
            if kernel_path_raw is None:
                kernel_path = PurePosixPath(f"/home/work/{vfolder['name']}")
            else:
                kernel_path = PurePosixPath(kernel_path_raw)
                if not kernel_path.is_absolute():
                    kernel_path = PurePosixPath("/home/work", kernel_path_raw)
            matched_vfolder_mounts.append(
                VFolderMount(
                    name=vfolder["name"],
                    vfid=vfid,
                    vfsubpath=vfsubpath,
                    host_path=PurePosixPath(unmanaged_path),
                    kernel_path=kernel_path,
                    mount_perm=MountPermission(vfolder["permission"].value),
                    usage_mode=vfolder["usage_mode"],
                )
            )
            continue
        # A personal folder also carries a project — its owner's personal project — so
        # project ownership is read off the ownership type, never off the column.
        is_project_vfolder = vfolder["ownership_type"] == VFolderOwnershipType.GROUP
        # A request may name any vfolder id, so a vfolder of a project other than the session's
        # or the owner's personal project is left out below.
        # An auto-mount skips that check:
        # - The scope search returns only the auto-mounts of the session's project and owner,
        #   and registering one requires its vfolder to be in that project or in the owner's
        #   personal project.
        is_cross_project = (
            is_project_vfolder
            and vfolder["group"] not in (user_scope.group_id, owner_personal_project_id)
            and not is_auto_mount
        )
        is_model_store_vfolder = is_project_vfolder and vfolder["group"] in model_store_project_ids
        if is_cross_project:
            if is_model_store_vfolder and vfolder["usage_mode"] == VFolderUsageMode.MODEL:
                pass  # Allow cross-project MODEL_STORE model vfolders (read-only)
            else:
                continue
        try:
            proxy_name, volume_name = storage_manager.get_proxy_and_volume(vfolder["host"])
            manager_client = storage_manager.get_manager_facing_client(proxy_name)
            mount_path_result = await manager_client.get_mount_path(
                volume_name,
                str(VFolderID(vfolder["quota_scope_id"], vfolder["id"])),
                str(PurePosixPath(requested_vfolder_subpaths[requested_key])),
            )
            mount_base_path = PurePosixPath(mount_path_result["path"])
        except VFolderOperationFailed as e:
            raise InvalidAPIParameters(e.extra_msg, e.extra_data) from None
        if _is_local_folder_of_project(vfolder, project_id):
            vfid = VFolderID(vfolder["quota_scope_id"], vfolder["id"])
            vfsubpath = PurePosixPath(user_scope.user_uuid.hex)
            if is_mount_duplicate(vfid, vfsubpath, matched_vfolder_mounts):
                continue
            # Auto-create per-user subdirectory inside the group-owned ".local" vfolder.
            proxy_name, volume_name = storage_manager.get_proxy_and_volume(vfolder["host"])
            manager_client = storage_manager.get_manager_facing_client(proxy_name)
            await manager_client.mkdir(
                volume=volume_name,
                vfid=str(vfid),
                relpath=[vfsubpath.as_posix()],
                exist_ok=True,
            )
            # Mount the per-user subdirectory as the ".local" vfolder.
            matched_vfolder_mounts.append(
                VFolderMount(
                    name=vfolder["name"],
                    vfid=VFolderID(vfolder["quota_scope_id"], vfolder["id"]),
                    vfsubpath=PurePosixPath(user_scope.user_uuid.hex),
                    host_path=mount_base_path / user_scope.user_uuid.hex,
                    kernel_path=PurePosixPath("/home/work/.local"),
                    mount_perm=MountPermission(vfolder["permission"].value),
                    usage_mode=vfolder["usage_mode"],
                )
            )
        else:
            # Normal vfolders
            vfid = VFolderID(vfolder["quota_scope_id"], vfolder["id"])
            vfsubpath = PurePosixPath(requested_vfolder_subpaths[requested_key])
            if is_mount_duplicate(vfid, vfsubpath, matched_vfolder_mounts):
                continue
            kernel_path_raw = requested_vfolder_dstpaths.get(requested_key)
            if kernel_path_raw is None:
                kernel_path = PurePosixPath(f"/home/work/{vfolder['name']}")
            else:
                kernel_path = PurePosixPath(kernel_path_raw)
                if not kernel_path.is_absolute():
                    kernel_path = PurePosixPath("/home/work", kernel_path_raw)
            mount_opts = requested_mount_options.get(requested_key, VFolderMountOptions())
            if is_cross_project and is_model_store_vfolder:
                mount_perm = MountPermission.READ_ONLY
            else:
                match mount_opts.permission:
                    case MountPermission.READ_ONLY:
                        mount_perm = MountPermission.READ_ONLY
                    case MountPermission.READ_WRITE | MountPermission.RW_DELETE:
                        if vfolder["permission"] == VFolderMountPolicy.READ_ONLY:
                            raise VFolderPermissionError(
                                f"VFolder {vfolder_name} is allowed to be accessed in '{vfolder['permission'].value}' mode, "
                                f"but attempted with '{mount_opts.permission.value}' mode."
                            )
                        mount_perm = mount_opts.permission
                    case _:  # None if unset
                        mount_perm = MountPermission(vfolder["permission"].value)

            matched_vfolder_mounts.append(
                VFolderMount(
                    name=vfolder["name"],
                    vfid=vfid,
                    vfsubpath=vfsubpath,
                    host_path=mount_base_path / vfsubpath,
                    kernel_path=kernel_path,
                    mount_perm=mount_perm,
                    usage_mode=vfolder["usage_mode"],
                )
            )

    # Check if there are overlapping mount targets
    check_overlapping_mounts([trgt.kernel_path for trgt in matched_vfolder_mounts])

    return matched_vfolder_mounts
