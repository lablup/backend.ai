from __future__ import annotations

import enum
from dataclasses import dataclass
from datetime import datetime
from typing import Any

from ai.backend.common.data.entity.error_log import ErrorLogID
from ai.backend.common.data.entity.types import FieldData
from ai.backend.common.data.entity.user import UserID


class ErrorLogSeverity(enum.StrEnum):
    CRITICAL = "critical"
    ERROR = "error"
    WARNING = "warning"

    @classmethod
    def of(cls, value: str | None) -> ErrorLogSeverity:
        """Read a stored value; NULL and values outside the enum (``info``, ``debug``) read as ``ERROR``."""
        if value is None:
            return cls.ERROR
        try:
            return cls(value)
        except ValueError:
            return cls.ERROR


@dataclass
class ErrorLogMeta:
    created_at: datetime
    user: UserID | None
    source: str
    is_read: bool
    is_cleared: bool
    context_lang: str
    context_env: dict[str, Any]
    request_url: str | None
    request_status: int | None


@dataclass
class ErrorLogContent:
    severity: ErrorLogSeverity
    message: str
    traceback: str | None


@dataclass
class ErrorLogData(FieldData):
    """One recorded error, read through the user it happened to."""

    id: ErrorLogID
    meta: ErrorLogMeta
    content: ErrorLogContent
