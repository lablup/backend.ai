"""Export handler class using constructor dependency injection.

All handlers use the new ApiHandler pattern: typed parameters
(``BodyParam``, ``PathParam``, ``HeaderParam``, etc.)
are automatically extracted by ``_wrap_api_handler`` and responses are
returned as ``APIResponse`` or ``web.StreamResponse`` objects.
"""

from __future__ import annotations

import logging
from collections.abc import AsyncIterator, Sequence
from http import HTTPStatus
from typing import Any, Final, Protocol

from aiohttp import web

from ai.backend.common.api_handlers import (
    APIResponse,
    BodyParam,
    HeaderParam,
    PathParam,
)
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.dto.manager.v2.export import (
    AuditLogExportCSVInput,
    ExportFieldInfoNode,
    ExportReportInfoNode,
    GetExportReportPayload,
    KeypairExportCSVInput,
    ListExportReportsPayload,
    ProjectExportCSVInput,
    SessionExportCSVInput,
    UserExportCSVInput,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.config.unified import ExportConfig
from ai.backend.manager.dto.context import RequestCtx, UserContext
from ai.backend.manager.dto.export import (
    ExportDomainPathParam,
    ExportFilenameHeader,
    ExportPathParam,
    ExportProjectPathParam,
)
from ai.backend.manager.exporter.csv import CSVExporter
from ai.backend.manager.exporter.stream import CSVExportStreamReader
from ai.backend.manager.repositories.base.export import ExportDataStream
from ai.backend.manager.services.domain.actions.lookup import LookupDomainAction
from ai.backend.manager.services.domain.processors import DomainProcessors
from ai.backend.manager.services.export.actions.export_audit_logs_csv import (
    ExportAuditLogsCSVAction,
)
from ai.backend.manager.services.export.actions.export_keypairs_csv import ExportKeypairsCSVAction
from ai.backend.manager.services.export.actions.export_my_keypairs_csv import (
    ExportMyKeypairsCSVAction,
)
from ai.backend.manager.services.export.actions.export_my_sessions_csv import (
    ExportMySessionsCSVAction,
)
from ai.backend.manager.services.export.actions.export_projects_csv import ExportProjectsCSVAction
from ai.backend.manager.services.export.actions.export_sessions_by_project_csv import (
    ExportSessionsByProjectCSVAction,
)
from ai.backend.manager.services.export.actions.export_sessions_csv import ExportSessionsCSVAction
from ai.backend.manager.services.export.actions.export_users_by_domain_csv import (
    ExportUsersByDomainCSVAction,
)
from ai.backend.manager.services.export.actions.export_users_csv import ExportUsersCSVAction
from ai.backend.manager.services.export.actions.get_report import GetReportAction
from ai.backend.manager.services.export.actions.list_reports import ListReportsAction
from ai.backend.manager.services.export.actions.public_get_report import PublicGetReportAction
from ai.backend.manager.services.export.processors import ExportProcessors

from .adapter import ExportAdapter

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class _CSVExportResult(Protocol):
    """Structural type shared by all CSV export action results."""

    @property
    def field_names(self) -> list[str]: ...

    @property
    def row_iterator(self) -> AsyncIterator[Sequence[Sequence[Any]]]: ...

    @property
    def encoding(self) -> str: ...

    @property
    def filename(self) -> str: ...


USERS_REPORT_KEY = "users"
SESSIONS_REPORT_KEY = "sessions"
PROJECTS_REPORT_KEY = "projects"
KEYPAIRS_REPORT_KEY = "keypairs"
AUDIT_LOGS_REPORT_KEY = "audit-logs"


class ExportHandler:
    """Export API handler with constructor-injected dependencies."""

    def __init__(
        self, *, export: ExportProcessors, domain: DomainProcessors, export_config: ExportConfig
    ) -> None:
        self._export = export
        self._domain = domain
        self._adapter = ExportAdapter()
        self._export_config = export_config

    # ------------------------------------------------------------------
    # list_reports (GET /export/reports)
    # ------------------------------------------------------------------

    async def _resolve_domain_id(self, domain_name: str) -> DomainID:
        result = await self._domain.lookup_name.run(
            LookupDomainAction(name=DomainName(domain_name))
        )
        return DomainID(result.entity_id())

    async def list_reports(self) -> APIResponse:
        """List available export reports."""
        action_result = await self._export.list_reports.run(ListReportsAction())

        reports = [
            ExportReportInfoNode(
                report_key=r.report_key,
                name=r.name,
                description=r.description,
                fields=[
                    ExportFieldInfoNode(
                        key=f.key,
                        name=f.name,
                        description=f.description,
                        field_type=f.field_type.value,
                    )
                    for f in r.fields
                ],
            )
            for r in action_result.reports
        ]

        resp = ListExportReportsPayload(reports=reports)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    # ------------------------------------------------------------------
    # get_report (GET /export/reports/{report_key})
    # ------------------------------------------------------------------

    async def get_report(
        self,
        path: PathParam[ExportPathParam],
    ) -> APIResponse:
        """Get a specific export report by key."""
        action_result = await self._export.get_report.run(
            GetReportAction(report_key=path.parsed.report_key)
        )

        report = action_result.report
        resp = GetExportReportPayload(
            report=ExportReportInfoNode(
                report_key=report.report_key,
                name=report.name,
                description=report.description,
                fields=[
                    ExportFieldInfoNode(
                        key=f.key,
                        name=f.name,
                        description=f.description,
                        field_type=f.field_type.value,
                    )
                    for f in report.fields
                ],
            )
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    # ------------------------------------------------------------------
    # export_users_csv (POST /export/users/csv)
    # ------------------------------------------------------------------

    async def export_users_csv(
        self,
        body: BodyParam[UserExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export user data as CSV."""
        report_result = await self._export.get_report.run(
            GetReportAction(report_key=USERS_REPORT_KEY)
        )
        query = self._adapter.build_user_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=body.parsed.filter,
            order=body.parsed.order,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportUsersCSVAction(
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_users_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # export_sessions_csv (POST /export/sessions/csv)
    # ------------------------------------------------------------------

    async def export_sessions_csv(
        self,
        body: BodyParam[SessionExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export session data as CSV."""
        report_result = await self._export.get_report.run(
            GetReportAction(report_key=SESSIONS_REPORT_KEY)
        )
        query = self._adapter.build_session_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=body.parsed.filter,
            order=body.parsed.order,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportSessionsCSVAction(
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_sessions_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # export_projects_csv (POST /export/projects/csv)
    # ------------------------------------------------------------------

    async def export_projects_csv(
        self,
        body: BodyParam[ProjectExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export project data as CSV."""
        report_result = await self._export.get_report.run(
            GetReportAction(report_key=PROJECTS_REPORT_KEY)
        )
        query = self._adapter.build_project_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=body.parsed.filter,
            order=body.parsed.order,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportProjectsCSVAction(
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_projects_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # export_keypairs_csv (POST /export/keypairs/csv)
    # ------------------------------------------------------------------

    async def export_keypairs_csv(
        self,
        body: BodyParam[KeypairExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export keypair data as CSV."""
        report_result = await self._export.get_report.run(
            GetReportAction(report_key=KEYPAIRS_REPORT_KEY)
        )
        query = self._adapter.build_keypair_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=None,
            order=None,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportKeypairsCSVAction(
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_keypairs_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # export_audit_logs_csv (POST /export/audit-logs/csv)
    # ------------------------------------------------------------------

    async def export_audit_logs_csv(
        self,
        body: BodyParam[AuditLogExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export audit log data as CSV."""
        report_result = await self._export.get_report.run(
            GetReportAction(report_key=AUDIT_LOGS_REPORT_KEY)
        )
        query = self._adapter.build_audit_log_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=body.parsed.filter,
            order=body.parsed.order,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportAuditLogsCSVAction(
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_audit_logs_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # export_sessions_by_project_csv
    # (POST /export/sessions/projects/{project_id}/csv)
    # ------------------------------------------------------------------

    async def export_sessions_by_project_csv(
        self,
        body: BodyParam[SessionExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        path: PathParam[ExportProjectPathParam],
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export session data as CSV scoped to a project."""
        report_result = await self._export.public_get_report.run(
            PublicGetReportAction(report_key=SESSIONS_REPORT_KEY)
        )
        query = self._adapter.build_session_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=body.parsed.filter,
            order=body.parsed.order,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportSessionsByProjectCSVAction(
            project_id=ProjectID(path.parsed.project_id),
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_sessions_by_project_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # export_users_by_domain_csv
    # (POST /export/users/domains/{domain_name}/csv)
    # ------------------------------------------------------------------

    async def export_users_by_domain_csv(
        self,
        body: BodyParam[UserExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        path: PathParam[ExportDomainPathParam],
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export user data as CSV scoped to a domain."""
        report_result = await self._export.public_get_report.run(
            PublicGetReportAction(report_key=USERS_REPORT_KEY)
        )
        query = self._adapter.build_user_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=body.parsed.filter,
            order=body.parsed.order,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportUsersByDomainCSVAction(
            domain_id=await self._resolve_domain_id(path.parsed.domain_name),
            domain_name=path.parsed.domain_name,
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_users_by_domain_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # export_my_sessions_csv (POST /export/sessions/my/csv)
    # ------------------------------------------------------------------

    async def export_my_sessions_csv(
        self,
        body: BodyParam[SessionExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        user_ctx: UserContext,
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export session data as CSV scoped to the current user."""
        report_result = await self._export.public_get_report.run(
            PublicGetReportAction(report_key=SESSIONS_REPORT_KEY)
        )
        query = self._adapter.build_session_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=body.parsed.filter,
            order=body.parsed.order,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportMySessionsCSVAction(
            user_uuid=UserID(user_ctx.user_uuid),
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_my_sessions_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # export_my_keypairs_csv (POST /export/keypairs/my/csv)
    # ------------------------------------------------------------------

    async def export_my_keypairs_csv(
        self,
        body: BodyParam[KeypairExportCSVInput],
        header: HeaderParam[ExportFilenameHeader],
        user_ctx: UserContext,
        request_ctx: RequestCtx,
    ) -> web.StreamResponse:
        """Export keypair data as CSV scoped to the current user."""
        report_result = await self._export.public_get_report.run(
            PublicGetReportAction(report_key=KEYPAIRS_REPORT_KEY)
        )
        query = self._adapter.build_keypair_query(
            report=report_result.report,
            fields=body.parsed.fields,
            filter=None,
            order=None,
            max_rows=self._export_config.max_rows,
            statement_timeout_sec=self._export_config.statement_timeout_sec,
        )
        action = ExportMyKeypairsCSVAction(
            user_uuid=UserID(user_ctx.user_uuid),
            query=query,
            encoding=body.parsed.encoding,
            filename=header.parsed.filename,
        )
        action_result = await self._export.export_my_keypairs_csv.run(action)
        return await self._build_csv_stream_response(request_ctx.request, action_result)

    # ------------------------------------------------------------------
    # Shared streaming helper
    # ------------------------------------------------------------------

    @staticmethod
    async def _build_csv_stream_response(
        request: web.Request,
        action_result: _CSVExportResult,
    ) -> web.StreamResponse:
        """Build a streaming CSV response from an export action result.

        Replicates the streaming logic from the old ``@stream_api_handler``
        decorator so that this handler works with ``_wrap_api_handler``.
        """
        data_stream = ExportDataStream(
            field_names=action_result.field_names,
            reader=action_result.row_iterator,
        )
        exporter = CSVExporter(data_stream, encoding=action_result.encoding)
        stream_reader = CSVExportStreamReader(exporter)

        headers = {
            "Content-Disposition": f'attachment; filename="{action_result.filename}"',
            "Content-Type": f"text/csv; charset={action_result.encoding}",
        }

        resp = web.StreamResponse(status=HTTPStatus.OK, headers=headers)
        body_iter = stream_reader.read()

        # Pull the first chunk before sending headers so that a failing source
        # can still be reported with an error status code.
        try:
            first_chunk = await anext(body_iter, None)
        except Exception as e:
            raise web.HTTPInternalServerError(
                reason=f"Failed to read first chunk from stream: {e!r}"
            ) from e

        if first_chunk is None:
            resp.content_length = 0

        try:
            await resp.prepare(request)
            if first_chunk is not None:
                await resp.write(first_chunk)
                async for chunk in body_iter:
                    await resp.write(chunk)
            await resp.write_eof()
        except ConnectionError as e:
            log.trace("client disconnected during stream response", reason=repr(e))
            resp.force_close()
        except Exception:
            log.exception("export stream response body iteration failed")
            resp.force_close()

        return resp
