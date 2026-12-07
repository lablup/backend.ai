from __future__ import annotations

import logging
from typing import TYPE_CHECKING, override

from pydantic import Field

from ai.backend.common.bgtask.task.base import (
    BaseBackgroundTaskHandler,
    BaseBackgroundTaskManifest,
)
from ai.backend.common.data.entity.storage_volume import StorageVolumeName
from ai.backend.common.events.dispatcher import EventProducer
from ai.backend.common.events.event_types.vfolder.anycast import (
    VFolderCloneFailureEvent,
    VFolderCloneSuccessEvent,
)
from ai.backend.common.type_adapters import VFolderIDField
from ai.backend.logging.structured import StructuredLogger
from ai.backend.storage.bgtask.types import StorageBgtaskName

if TYPE_CHECKING:
    from ai.backend.storage.volumes.pool import VolumePool

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class VFolderCloneManifest(BaseBackgroundTaskManifest):
    """
    Manifest for cloning a virtual folder.
    """

    volume: str = Field(description="Volume name where the vfolders are located")
    src_vfolder: VFolderIDField = Field(description="Source vfolder ID to clone from")
    dst_vfolder: VFolderIDField = Field(description="Destination vfolder ID to clone to")


class VFolderCloneTaskHandler(BaseBackgroundTaskHandler[VFolderCloneManifest, None]):
    _volume_pool: VolumePool
    _event_producer: EventProducer

    def __init__(self, volume_pool: VolumePool, event_producer: EventProducer) -> None:
        self._volume_pool = volume_pool
        self._event_producer = event_producer

    @classmethod
    @override
    def name(cls) -> StorageBgtaskName:
        return StorageBgtaskName.CLONE_VFOLDER

    @classmethod
    @override
    def manifest_type(cls) -> type[VFolderCloneManifest]:
        return VFolderCloneManifest

    @override
    async def execute(self, manifest: VFolderCloneManifest) -> None:
        try:
            volume = self._volume_pool.get_volume_by_name(StorageVolumeName(manifest.volume))
            await volume.clone_vfolder(
                manifest.src_vfolder,
                manifest.dst_vfolder,
            )
        except Exception as e:
            log.exception(
                "vfolder clone failed",
                src_vfolder_id=str(manifest.src_vfolder),
                dst_vfolder_id=str(manifest.dst_vfolder),
            )
            await self._event_producer.anycast_event(
                VFolderCloneFailureEvent(
                    vfid=manifest.src_vfolder,
                    dst_vfid=manifest.dst_vfolder,
                    message=str(e),
                )
            )
            raise
        else:
            await self._event_producer.anycast_event(
                VFolderCloneSuccessEvent(
                    vfid=manifest.src_vfolder,
                    dst_vfid=manifest.dst_vfolder,
                )
            )
