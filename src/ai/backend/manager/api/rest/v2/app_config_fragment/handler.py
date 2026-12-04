"""REST v2 handler for the app config fragment domain."""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import TYPE_CHECKING, Final

from ai.backend.common.api_handlers import APIResponse, BodyParam, PathParam
from ai.backend.common.data.entity.app_config_fragment import AppConfigFragmentID
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    AdminSearchAppConfigFragmentInput,
    BulkPurgeAppConfigFragmentInput,
    MyAppConfigFragmentsByNamesInput,
    MyPatchAppConfigFragmentsInput,
    MyUpsertAppConfigFragmentsInput,
    PartialBulkPurgeAppConfigFragmentsInput,
    ScopedAppConfigFragmentsByNamesInput,
    ScopedPatchAppConfigFragmentsInput,
    ScopedUpsertAppConfigFragmentsInput,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.response import (
    AppConfigFragmentBulkErrorInfo,
    AppConfigFragmentsByNamesPayload,
    BulkPurgeAppConfigFragmentPayload,
    UpsertAppConfigFragmentsPayload,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.api.rest.v2.path_params import AppConfigFragmentIdPathParam

if TYPE_CHECKING:
    from ai.backend.manager.api.adapters.app_config_fragment.adapter import (
        AppConfigFragmentAdapter,
    )

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class V2AppConfigFragmentHandler:
    """REST v2 handler for raw app config fragment operations."""

    _adapter: AppConfigFragmentAdapter

    def __init__(self, *, adapter: AppConfigFragmentAdapter) -> None:
        self._adapter = adapter

    async def get(
        self,
        path: PathParam[AppConfigFragmentIdPathParam],
    ) -> APIResponse:
        """Get a fragment by id (auth required, RBAC-gated)."""
        result = await self._adapter.get(AppConfigFragmentID(path.parsed.fragment_id))
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def purge(
        self,
        path: PathParam[AppConfigFragmentIdPathParam],
    ) -> APIResponse:
        """Purge a fragment by id (auth required, RBAC-gated)."""
        result = await self._adapter.purge(AppConfigFragmentID(path.parsed.fragment_id))
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def partial_bulk_purge(
        self,
        body: BodyParam[PartialBulkPurgeAppConfigFragmentsInput],
    ) -> APIResponse:
        """Purge several fragments, answering for each one (auth, RBAC-gated)."""
        result = await self._adapter.partial_bulk_purge(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def bulk_purge(
        self,
        body: BodyParam[BulkPurgeAppConfigFragmentInput],
    ) -> APIResponse:
        """Deprecated. Use `POST /v2/app-config-fragments/partial-bulk-purge`."""
        payload = await self._adapter.partial_bulk_purge(
            PartialBulkPurgeAppConfigFragmentsInput(ids=body.parsed.ids)
        )
        result = BulkPurgeAppConfigFragmentPayload(
            items=[node.id for node in payload.successes],
            failed=[
                AppConfigFragmentBulkErrorInfo(
                    id=AppConfigFragmentID(failure.id), message=failure.message
                )
                for failure in payload.failed
            ],
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def admin_search(
        self,
        body: BodyParam[AdminSearchAppConfigFragmentInput],
    ) -> APIResponse:
        """Search fragments across all scopes with pagination (superadmin only)."""
        result = await self._adapter.admin_search(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def scoped_fragments_by_names(
        self,
        body: BodyParam[ScopedAppConfigFragmentsByNamesInput],
    ) -> APIResponse:
        """Read one scope's fragments for the given config names (auth, RBAC-authorized)."""
        nodes = await self._adapter.scoped_app_config_fragments_by_names(body.parsed)
        return APIResponse.build(
            status_code=HTTPStatus.OK, response_model=AppConfigFragmentsByNamesPayload(nodes)
        )

    async def my_fragments_by_names(
        self,
        body: BodyParam[MyAppConfigFragmentsByNamesInput],
    ) -> APIResponse:
        """Read the caller's own user-scope fragments for the given config names (auth)."""
        nodes = await self._adapter.my_app_config_fragments_by_names(body.parsed)
        return APIResponse.build(
            status_code=HTTPStatus.OK, response_model=AppConfigFragmentsByNamesPayload(nodes)
        )

    async def scoped_atomic_bulk_upsert(
        self,
        body: BodyParam[ScopedUpsertAppConfigFragmentsInput],
    ) -> APIResponse:
        """Upsert many fragments at one scope, all or none (auth, RBAC)."""
        result = await self._adapter.scoped_atomic_bulk_upsert(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def my_atomic_bulk_upsert(
        self,
        body: BodyParam[MyUpsertAppConfigFragmentsInput],
    ) -> APIResponse:
        """Upsert many fragments at the caller's own user scope, all or none (auth)."""
        result = await self._adapter.my_atomic_bulk_upsert(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def scoped_atomic_bulk_patch(
        self,
        body: BodyParam[ScopedPatchAppConfigFragmentsInput],
    ) -> APIResponse:
        """Set and unset top-level keys of many fragments at one scope, all or none (auth, RBAC)."""
        result = await self._adapter.scoped_atomic_bulk_patch(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def my_atomic_bulk_patch(
        self,
        body: BodyParam[MyPatchAppConfigFragmentsInput],
    ) -> APIResponse:
        """Patch many fragments at the caller's own user scope, all or none (auth)."""
        result = await self._adapter.my_atomic_bulk_patch(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def scoped_bulk_upsert(
        self,
        body: BodyParam[ScopedUpsertAppConfigFragmentsInput],
    ) -> APIResponse:
        """Deprecated. Use `POST /v2/app-config-fragments/scoped/atomic-bulk-upsert`."""
        payload = await self._adapter.scoped_atomic_bulk_upsert(body.parsed)
        result = UpsertAppConfigFragmentsPayload(items=payload.items, failed=[])
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def my_bulk_upsert(
        self,
        body: BodyParam[MyUpsertAppConfigFragmentsInput],
    ) -> APIResponse:
        """Deprecated. Use `POST /v2/app-config-fragments/my/atomic-bulk-upsert`."""
        payload = await self._adapter.my_atomic_bulk_upsert(body.parsed)
        result = UpsertAppConfigFragmentsPayload(items=payload.items, failed=[])
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)
