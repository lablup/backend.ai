from __future__ import annotations

from typing import override

from aiohttp import web

from ai.backend.common.exception import (
    BackendAIError,
    ErrorCode,
    ErrorDetail,
    ErrorDomain,
    ErrorOperation,
)


class ProxyTargetNotAllowedError(BackendAIError, web.HTTPBadRequest):
    """Raised when a proxy target lies outside `[proxy_coordinator.allowed_targets]`."""

    error_type = "https://api.backend.ai/probs/appproxy-coordinator/proxy-target-not-allowed"
    error_title = "The proxy target is not in the allowed targets."

    @override
    def error_code(self) -> ErrorCode:
        return ErrorCode(
            domain=ErrorDomain.APPPROXY,
            operation=ErrorOperation.REQUEST,
            error_detail=ErrorDetail.INVALID_PARAMETERS,
        )
