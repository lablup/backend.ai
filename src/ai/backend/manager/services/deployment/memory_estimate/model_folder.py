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
from ai.backend.manager.data.vfolder.types import VFolderData
from ai.backend.manager.defs import is_unmanaged
from ai.backend.manager.errors.storage import StorageProxyFileContentEmpty

__all__ = (
    "ModelFolderEntry",
    "StorageProxyModelFolderReader",
    "VFolderLocator",
)

VFolderLocator = Callable[[UUID], Awaitable[VFolderData]]
"""Resolves a vfolder id to its data, such as ``VFolderRepository.get_by_id``."""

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
        vfolder = await self._locate(vfolder_id)
        vfid = VFolderID(vfolder.quota_scope_id, vfolder.id)
        proxy_name, volume = self._storage_manager.get_proxy_and_volume(
            vfolder.host, is_unmanaged(vfolder.unmanaged_path)
        )
        return _Target(
            volume=volume,
            vfid=str(vfid),
            client=self._storage_manager.get_manager_facing_client(proxy_name),
        )
