"""REST v2 handler for the audit log domain."""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import TYPE_CHECKING, Final
from uuid import UUID

from pydantic import Field

from ai.backend.common.api_handlers import APIResponse, BaseRequestModel, BodyParam, PathParam
from ai.backend.common.data.entity.audit_log import AuditLogID
from ai.backend.common.dto.manager.v2.audit_log.request import (
    AdminSearchAuditLogsInput,
    SearchAuditLogScopesInput,
)
from ai.backend.logging.structured import StructuredLogger

if TYPE_CHECKING:
    from ai.backend.manager.api.adapters.audit_log.adapter import AuditLogAdapter

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class AuditLogIdPathParam(BaseRequestModel):
    audit_log_id: UUID = Field(description="Audit log ID.")


class V2AuditLogHandler:
    """REST v2 handler for audit log operations."""

    def __init__(self, *, adapter: AuditLogAdapter) -> None:
        self._adapter = adapter

    async def admin_search_audit_logs(
        self,
        body: BodyParam[AdminSearchAuditLogsInput],
    ) -> APIResponse:
        """Search audit logs with admin scope."""
        result = await self._adapter.admin_search(body.parsed)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)

    async def search_audit_log_scopes(
        self,
        path: PathParam[AuditLogIdPathParam],
        body: BodyParam[SearchAuditLogScopesInput],
    ) -> APIResponse:
        """Search the scopes one audit log recorded."""
        result = await self._adapter.search_scopes(
            AuditLogID(path.parsed.audit_log_id), body.parsed
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)
