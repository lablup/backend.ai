"""Object storage domain adapter - Pydantic-in/Pydantic-out transport layer."""

from __future__ import annotations

import json
from collections.abc import Sequence
from typing import assert_never
from uuid import UUID

from ai.backend.common.contexts.user import current_user
from ai.backend.common.data.entity.artifact_revision import ArtifactRevisionID
from ai.backend.common.data.entity.object_storage import ObjectStorageID
from ai.backend.common.dto.manager.defs import DEFAULT_PAGE_LIMIT
from ai.backend.common.dto.manager.v2.common import PartialBulkFailure, PartialBulkPayload
from ai.backend.common.dto.manager.v2.object_storage.request import (
    AdminSearchObjectStoragesInput,
    CreateObjectStorageInput,
    ObjectStorageFilter,
    ObjectStorageOrder,
    PartialBulkPurgeObjectStoragesInput,
    PartialBulkUpdateObjectStoragesInput,
    UpdateObjectStorageInput,
)
from ai.backend.common.dto.manager.v2.object_storage.response import (
    AdminSearchObjectStoragesPayload,
    CreateObjectStoragePayload,
    ObjectStorageNode,
    PresignedDownloadURLPayload,
    PresignedUploadURLPayload,
    PurgeObjectStoragePayload,
    UpdateObjectStoragePayload,
)
from ai.backend.common.dto.manager.v2.object_storage.types import (
    ObjectStorageOrderField,
    OrderDirection,
)
from ai.backend.manager.actions.v2.bulk.result import PartialBulkResult
from ai.backend.manager.api.adapter_options.pagination.pagination import (
    PaginationOptions,
    PaginationSpec,
)
from ai.backend.manager.api.adapters.base import BaseAdapter
from ai.backend.manager.data.object_storage.types import ObjectStorageData
from ai.backend.manager.models.clauses import QueryCondition, QueryOrder
from ai.backend.manager.models.object_storage.creators import ObjectStorageCreator
from ai.backend.manager.models.object_storage.row import ObjectStorageRow
from ai.backend.manager.models.object_storage.searchable_fields import (
    ObjectStorageSearchableFields,
)
from ai.backend.manager.models.object_storage.searchers import ObjectStorageSearcher
from ai.backend.manager.models.object_storage.updaters import ObjectStorageUpdater
from ai.backend.manager.models.specs.searcher import GlobalSearcher
from ai.backend.manager.placeholders import SECRET_KEY_PLACEHOLDER
from ai.backend.manager.services.object_storage.actions.bulk_get import (
    BulkGetObjectStoragesAction,
)
from ai.backend.manager.services.object_storage.actions.create import CreateObjectStorageAction
from ai.backend.manager.services.object_storage.actions.get import GetObjectStorageAction
from ai.backend.manager.services.object_storage.actions.get_download_presigned_url import (
    GetDownloadPresignedURLAction,
)
from ai.backend.manager.services.object_storage.actions.get_upload_presigned_url import (
    GetUploadPresignedURLAction,
)
from ai.backend.manager.services.object_storage.actions.partial_bulk_purge_object_storages import (
    PartialBulkPurgeObjectStoragesAction,
)
from ai.backend.manager.services.object_storage.actions.partial_bulk_update_object_storages import (
    PartialBulkUpdateObjectStoragesAction,
)
from ai.backend.manager.services.object_storage.actions.purge import PurgeObjectStorageAction
from ai.backend.manager.services.object_storage.actions.search import SearchObjectStoragesAction
from ai.backend.manager.services.object_storage.actions.update import UpdateObjectStorageAction
from ai.backend.manager.services.object_storage.processors import ObjectStorageProcessors
from ai.backend.manager.types import OptionalState, TriState

_PAGINATION_SPEC = PaginationSpec(
    forward_order=ObjectStorageSearchableFields.own.id.order.apply(ascending=True),
    cursor_column=ObjectStorageRow.id,
)


class ObjectStorageAdapter(BaseAdapter):
    """Adapter for object storage domain operations."""

    _object_storage: ObjectStorageProcessors

    def __init__(self, object_storage: ObjectStorageProcessors) -> None:
        self._object_storage = object_storage

    async def admin_search(
        self, input: AdminSearchObjectStoragesInput
    ) -> AdminSearchObjectStoragesPayload:
        """Search object storages with admin scope.

        Args:
            input: Pydantic DTO with filter, order, and pagination parameters.

        Returns:
            Pydantic payload with items and pagination info.
        """
        searcher = self.build_searcher(input)

        action_result = await self._object_storage.global_search_object_storages.run(
            SearchObjectStoragesAction(searcher=GlobalSearcher(used_by=(), searcher=searcher))
        )

        return AdminSearchObjectStoragesPayload(
            items=[self._data_to_dto(item) for item in action_result.items],
            total_count=action_result.total_count,
            has_next_page=action_result.has_next_page,
            has_previous_page=action_result.has_previous_page,
        )

    def build_searcher(self, input: AdminSearchObjectStoragesInput) -> ObjectStorageSearcher:
        """Build the search spec from the search input DTO."""
        conditions = self._convert_filter(input.filter) if input.filter else []
        orders = self._convert_orders(input.order) if input.order else []
        options = PaginationOptions(
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )
        limit = input.limit
        if limit is None and not options.has_cursor:
            limit = DEFAULT_PAGE_LIMIT

        return self._build_searcher(
            ObjectStorageSearcher,
            conditions=conditions,
            orders=orders,
            pagination_spec=_PAGINATION_SPEC,
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=limit,
            offset=input.offset,
        )

    def _convert_filter(self, filter: ObjectStorageFilter) -> list[QueryCondition]:
        fields = ObjectStorageSearchableFields.own
        return [
            *self.apply_string_filter(filter.name, fields.name.filter),
            *self.apply_string_filter(filter.host, fields.host.filter),
        ]

    @staticmethod
    def _convert_orders(orders: list[ObjectStorageOrder]) -> list[QueryOrder]:
        """``created_at`` has no column on the table, so it orders by nothing."""
        fields = ObjectStorageSearchableFields.own
        result: list[QueryOrder] = []
        for order in orders:
            ascending = order.direction == OrderDirection.ASC
            match order.field:
                case ObjectStorageOrderField.NAME:
                    result.append(fields.name.order.apply(ascending))
                case ObjectStorageOrderField.HOST:
                    result.append(fields.host.order.apply(ascending))
                case ObjectStorageOrderField.REGION:
                    result.append(fields.region.order.apply(ascending))
                case ObjectStorageOrderField.CREATED_AT:
                    continue
                case _:
                    assert_never(order.field)
        return result

    async def batch_load_by_ids(
        self, ids: Sequence[ObjectStorageID]
    ) -> list[ObjectStorageNode | Exception | None]:
        """Batch load object storages by id for DataLoader use.

        One answer per id in the given order: the node, ``None`` for an id matching no
        row, and the denial for one the caller may not read.
        """
        if not ids:
            return []
        entity_ids = [ObjectStorageID(value) for value in ids]
        result = await self._object_storage.bulk_get.run(
            BulkGetObjectStoragesAction(ids=entity_ids)
        )
        return [
            self._data_to_dto(item.value)
            if item.value is not None
            else self.batch_load_failure(item.error)
            for item in result.items
        ]

    async def get(self, storage_id: UUID) -> ObjectStorageNode:
        """Retrieve a single object storage by ID."""
        action_result = await self._object_storage.get.run(
            GetObjectStorageAction(storage_id=ObjectStorageID(storage_id))
        )
        return self._data_to_dto(action_result.data)

    async def create(self, input: CreateObjectStorageInput) -> CreateObjectStoragePayload:
        """Create a new object storage."""
        action_result = await self._object_storage.global_create.run(
            CreateObjectStorageAction(
                creator=ObjectStorageCreator(
                    name=input.name,
                    host=input.host,
                    access_key=input.access_key,
                    secret_key=input.secret_key,
                    endpoint=input.endpoint,
                    region=input.region,
                )
            )
        )
        return CreateObjectStoragePayload(object_storage=self._data_to_dto(action_result.data))

    async def update(
        self, storage_id: ObjectStorageID, input: UpdateObjectStorageInput
    ) -> UpdateObjectStoragePayload:
        """Update an existing object storage. The ID the input carries is not read."""
        action_result = await self._object_storage.update.run(
            UpdateObjectStorageAction(updater=self._to_updater(storage_id, input))
        )
        return UpdateObjectStoragePayload(object_storage=self._data_to_dto(action_result.data))

    async def purge(self, storage_id: ObjectStorageID) -> PurgeObjectStoragePayload:
        """Permanently remove an object storage."""
        action_result = await self._object_storage.purge.run(
            PurgeObjectStorageAction(storage_id=storage_id)
        )
        return PurgeObjectStoragePayload(id=action_result.data.id, entity_id=action_result.data.id)

    async def partial_bulk_update(
        self, input: PartialBulkUpdateObjectStoragesInput
    ) -> PartialBulkPayload[ObjectStorageNode]:
        """Update several object storages, answering for each one."""
        result = await self._object_storage.partial_bulk_update.run(
            PartialBulkUpdateObjectStoragesAction(
                updaters=[self._to_updater(ObjectStorageID(item.id), item) for item in input.items]
            )
        )
        return self._to_partial_bulk_payload(result)

    async def partial_bulk_purge(
        self, input: PartialBulkPurgeObjectStoragesInput
    ) -> PartialBulkPayload[ObjectStorageNode]:
        """Permanently remove several object storages, answering for each one."""
        result = await self._object_storage.partial_bulk_purge.run(
            PartialBulkPurgeObjectStoragesAction(
                ids=[ObjectStorageID(storage_id) for storage_id in input.ids]
            )
        )
        return self._to_partial_bulk_payload(result)

    def _to_updater(
        self, storage_id: ObjectStorageID, input: UpdateObjectStorageInput
    ) -> ObjectStorageUpdater:
        return ObjectStorageUpdater(
            storage_id=storage_id,
            name=OptionalState.from_unset(input.name),
            host=OptionalState.from_unset(input.host),
            access_key=OptionalState.from_unset(input.access_key),
            secret_key=OptionalState.from_unset(input.secret_key),
            endpoint=OptionalState.from_unset(input.endpoint),
            region=TriState.from_unset(input.region),
        )

    def _to_partial_bulk_payload(
        self, result: PartialBulkResult[ObjectStorageData]
    ) -> PartialBulkPayload[ObjectStorageNode]:
        return PartialBulkPayload[ObjectStorageNode](
            successes=[
                self._data_to_dto(item.value) for item in result.items if item.value is not None
            ],
            failed=[
                PartialBulkFailure(id=item.entity_id, message=str(item.error))
                for item in result.items
                if item.error is not None
            ],
        )

    async def get_presigned_download_url(
        self,
        artifact_revision_id: UUID,
        key: str,
        expiration: int | None = None,
    ) -> PresignedDownloadURLPayload:
        """Generate a presigned download URL for an artifact revision."""
        action_result = await self._object_storage.get_presigned_download_url.run(
            GetDownloadPresignedURLAction(
                artifact_revision_id=ArtifactRevisionID(artifact_revision_id),
                key=key,
                expiration=expiration,
            )
        )
        return PresignedDownloadURLPayload(presigned_url=action_result.presigned_url)

    async def get_presigned_upload_url(
        self,
        artifact_revision_id: UUID,
        key: str,
    ) -> PresignedUploadURLPayload:
        """Generate a presigned upload URL for an artifact revision."""
        action_result = await self._object_storage.get_presigned_upload_url.run(
            GetUploadPresignedURLAction(
                artifact_revision_id=ArtifactRevisionID(artifact_revision_id),
                key=key,
            )
        )
        return PresignedUploadURLPayload(
            presigned_url=action_result.presigned_url,
            fields=json.dumps(action_result.fields),
        )

    @staticmethod
    def _data_to_dto(data: ObjectStorageData) -> ObjectStorageNode:
        """Convert data layer type to Pydantic DTO; only a superadmin gets the secret key."""
        user = current_user()
        return ObjectStorageNode(
            id=data.id,
            entity_id=data.entity_id(),
            name=data.name,
            host=data.host,
            access_key=data.access_key,
            secret_key=(
                data.secret_key
                if user is not None and user.is_superadmin
                else SECRET_KEY_PLACEHOLDER
            ),
            endpoint=data.endpoint,
            region=data.region,
        )
