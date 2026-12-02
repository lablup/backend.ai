"""Read a model vfolder through the manager to storage-proxy path (BAI-1851)."""

from __future__ import annotations

import posixpath
from collections.abc import Awaitable, Callable
from dataclasses import dataclass
from uuid import UUID

from ai.backend.common.types import VFolderID
from ai.backend.manager.clients.storage_proxy.manager_facing_client import (
    StorageProxyManagerFacingClient,
)
from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.data.vfolder.types import VFolderLocation
from ai.backend.manager.errors.storage import StorageProxyFileContentEmpty

__all__ = (
    "ModelFolderEntry",
    "StorageProxyModelFolderReader",
    "VFolderLocator",
)

VFolderLocator = Callable[[UUID], Awaitable[VFolderLocation]]
"""Resolves a vfolder id to where it lives in storage."""

_FILE_TYPE = "FILE"


@dataclass(frozen=True)
class ModelFolderEntry:
    name: str
    size: int


@dataclass(frozen=True)
class _Target:
    volume: str
    vfid: str
    client: StorageProxyManagerFacingClient


class StorageProxyModelFolderReader:
    """List one directory level and read whole files of a vfolder."""

    _storage_manager: StorageSessionManager
    _locate: VFolderLocator

    def __init__(self, storage_manager: StorageSessionManager, locate: VFolderLocator) -> None:
        self._storage_manager = storage_manager
        self._locate = locate

    async def list_files(self, vfolder_id: UUID, directory: str) -> list[ModelFolderEntry]:
        """The regular files directly under ``directory``."""
        target = await self._resolve(vfolder_id)
        result = await target.client.list_files(target.volume, target.vfid, directory)
        return [
            ModelFolderEntry(name=item["name"], size=int(item["stat"]["size"]))
            for item in result["items"]
            if item["type"] == _FILE_TYPE
        ]

    async def read_file(self, vfolder_id: UUID, directory: str, name: str) -> bytes | None:
        """The whole file, or ``None`` when it is missing (the proxy answers it like an empty one)."""
        target = await self._resolve(vfolder_id)
        try:
            content = await target.client.fetch_file_content(
                target.volume, target.vfid, posixpath.join(directory, name)
            )
        except StorageProxyFileContentEmpty:
            return None
        return content or None

    async def _resolve(self, vfolder_id: UUID) -> _Target:
        location = await self._locate(vfolder_id)
        vfid = VFolderID(location.quota_scope_id, location.id)
        proxy_name, volume = self._storage_manager.get_proxy_and_volume(location.host)
        return _Target(
            volume=volume,
            vfid=str(vfid),
            client=self._storage_manager.get_manager_facing_client(proxy_name),
        )
