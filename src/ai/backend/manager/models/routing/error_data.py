"""Reads and writes the ``routings.error_data`` column as :class:`RouteErrorData`."""

from __future__ import annotations

import logging
from collections.abc import Mapping
from typing import Any, Final

from pydantic import TypeAdapter, ValidationError

from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.deployment.route_error import RouteErrorData

log = StructuredLogger(logging.getLogger(__name__))

__all__ = ("read_route_error_data", "write_route_error_data")

_ADAPTER: Final = TypeAdapter(RouteErrorData)


def read_route_error_data(value: Mapping[str, Any] | None) -> RouteErrorData:
    """The column as :class:`RouteErrorData`. Keys of older writers are ignored, and a
    value that does not match reads as empty."""
    if not value:
        return RouteErrorData()
    try:
        return _ADAPTER.validate_python({
            key: value[key] for key in ("failure", "wait") if key in value
        })
    except ValidationError:
        log.debug("route error_data does not match RouteErrorData, read as empty")
        return RouteErrorData()


def write_route_error_data(data: RouteErrorData) -> dict[str, Any] | None:
    """The column value for ``data``; None when it holds neither a failure nor a wait."""
    if data.failure is None and data.wait is None:
        return None
    dumped: dict[str, Any] = _ADAPTER.dump_python(data, mode="json", exclude_none=True)
    return dumped
