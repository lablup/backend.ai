"""VFS Storage adapter bridging DTOs and Processors."""

from __future__ import annotations

from collections.abc import Sequence
from uuid import UUID

from ai.backend.common.dto.manager.v2.vfs_storage.request import (
    AdminSearchVFSStoragesInput,
    CreateVFSStorageInput,
    DeleteVFSStorageInput,
    UpdateVFSStorageInput,
)
from ai.backend.common.dto.manager.v2.vfs_storage.response import (
    AdminSearchVFSStoragesPayload,
    CreateVFSStoragePayload,
    DeleteVFSStoragePayload,
    UpdateVFSStoragePayload,
    VFSStorageNode,
)
from ai.backend.manager.api.adapter_options.pagination.pagination import PaginationSpec
from ai.backend.manager.api.adapters.base import BaseAdapter
from ai.backend.manager.data.vfs_storage.types import VFSStorageData
from ai.backend.manager.models.vfs_storage.conditions import VFSStorageConditions
from ai.backend.manager.models.vfs_storage.row import VFSStorageRow
from ai.backend.manager.repositories.base import BatchQuerier, OffsetPagination, Updater
from ai.backend.manager.repositories.base.creator import Creator
from ai.backend.manager.repositories.vfs_storage import VFSStorageCreatorSpec
from ai.backend.manager.repositories.vfs_storage.updaters import VFSStorageUpdaterSpec
from ai.backend.manager.services.vfs_storage.actions.create import CreateVFSStorageAction
from ai.backend.manager.services.vfs_storage.actions.delete import DeleteVFSStorageAction
from ai.backend.manager.services.vfs_storage.actions.get import GetVFSStorageAction
from ai.backend.manager.services.vfs_storage.actions.list import ListVFSStorageAction
from ai.backend.manager.services.vfs_storage.actions.search import SearchVFSStoragesAction
from ai.backend.manager.services.vfs_storage.actions.update import UpdateVFSStorageAction
from ai.backend.manager.types import OptionalState

_PAGINATION_SPEC = PaginationSpec(
    forward_order=VFSStorageRow.id.asc(),
    cursor_column=VFSStorageRow.id,
)


class VFSStorageAdapter(BaseAdapter):
    """Adapter for VFS storage domain operations."""

    async def create(self, input: CreateVFSStorageInput) -> CreateVFSStoragePayload:
        """Create a new VFS storage."""
        action_result = await self._processors.vfs_storage.create.wait_for_complete(
            CreateVFSStorageAction(
                creator=Creator(
                    spec=VFSStorageCreatorSpec(
                        name=input.name,
                        host=input.host,
                        base_path=input.base_path,
                    )
                )
            )
        )
        return CreateVFSStoragePayload(
            vfs_storage=self._vfs_storage_data_to_dto(action_result.result)
        )

    async def search(self, input: AdminSearchVFSStoragesInput) -> AdminSearchVFSStoragesPayload:
        """Search VFS storages with pagination."""
        querier = self._build_querier(
            conditions=[],
            orders=[],
            pagination_spec=_PAGINATION_SPEC,
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )
        action_result = await self._processors.vfs_storage.search_vfs_storages.wait_for_complete(
            SearchVFSStoragesAction(querier=querier)
        )
        return AdminSearchVFSStoragesPayload(
            items=[self._vfs_storage_data_to_dto(item) for item in action_result.storages],
            total_count=action_result.total_count,
            has_next_page=action_result.has_next_page,
            has_previous_page=action_result.has_previous_page,
        )

    async def batch_load_by_ids(self, ids: Sequence[UUID]) -> list[VFSStorageNode | None]:
        """Batch load VFS storages by IDs for DataLoader use.

        Returns VFSStorageNode DTOs in the same order as the input ids list.
        """
        if not ids:
            return []
        querier = BatchQuerier(
            pagination=OffsetPagination(limit=len(ids)),
            conditions=[VFSStorageConditions.by_ids(ids)],
        )
        action_result = await self._processors.vfs_storage.search_vfs_storages.wait_for_complete(
            SearchVFSStoragesAction(querier=querier)
        )
        storage_map = {
            item.id: self._vfs_storage_data_to_dto(item) for item in action_result.storages
        }
        return [storage_map.get(storage_id) for storage_id in ids]

    async def get(self, storage_id: UUID) -> VFSStorageNode:
        """Retrieve a single VFS storage by ID."""
        action_result = await self._processors.vfs_storage.get.wait_for_complete(
            GetVFSStorageAction(storage_id=storage_id)
        )
        return self._vfs_storage_data_to_dto(action_result.result)

    async def list_all(self) -> list[VFSStorageNode]:
        """List all VFS storages without pagination."""
        action_result = await self._processors.vfs_storage.list_storages.wait_for_complete(
            ListVFSStorageAction()
        )
        return [self._vfs_storage_data_to_dto(item) for item in action_result.data]

    async def update(self, input: UpdateVFSStorageInput) -> UpdateVFSStoragePayload:
        """Update an existing VFS storage."""
        spec = VFSStorageUpdaterSpec(
            name=OptionalState.update(input.name)
            if input.name is not None
            else OptionalState.nop(),
            host=OptionalState.update(input.host)
            if input.host is not None
            else OptionalState.nop(),
            base_path=(
                OptionalState.update(input.base_path)
                if input.base_path is not None
                else OptionalState.nop()
            ),
        )
        action_result = await self._processors.vfs_storage.update.wait_for_complete(
            UpdateVFSStorageAction(updater=Updater(spec=spec, pk_value=input.id))
        )
        return UpdateVFSStoragePayload(
            vfs_storage=self._vfs_storage_data_to_dto(action_result.result)
        )

    async def delete(self, input: DeleteVFSStorageInput) -> DeleteVFSStoragePayload:
        """Delete a VFS storage."""
        action_result = await self._processors.vfs_storage.delete.wait_for_complete(
            DeleteVFSStorageAction(storage_id=input.id)
        )
        return DeleteVFSStoragePayload(id=action_result.deleted_storage_id)

    @staticmethod
    def _vfs_storage_data_to_dto(data: VFSStorageData) -> VFSStorageNode:
        return VFSStorageNode(
            id=data.id,
            name=data.name,
            host=data.host,
            base_path=str(data.base_path),
        )
