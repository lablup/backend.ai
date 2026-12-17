"""The structure of a route's ``error_data``: why the replica failed, or why it waits."""

from __future__ import annotations

from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from datetime import datetime
from typing import Final

from ai.backend.common.data.model_deployment.types import ReplicaFailureFixableBy

__all__ = (
    "LOG_TAIL_MAX_BYTES",
    "LOG_TAIL_MAX_LINES",
    "ReplicaFailureData",
    "ReplicaMissingResourceData",
    "ReplicaWaitData",
    "RouteErrorData",
)

# The log tail a failure keeps: the last lines of the container log within both limits.
LOG_TAIL_MAX_LINES: Final = 100
LOG_TAIL_MAX_BYTES: Final = 16 * 1024


@dataclass(frozen=True)
class ReplicaFailureData:
    """Why a replica failed. ``code`` and ``fixable_by`` are None until the failure is classified."""

    phase: str
    message: str
    occurred_at: datetime
    code: str | None = None
    fixable_by: ReplicaFailureFixableBy | None = None
    hints: Mapping[str, str] | None = None
    log_tail: str | None = None


@dataclass(frozen=True)
class ReplicaMissingResourceData:
    """A resource slot with too little capacity to place the replica."""

    slot_name: str
    requested: str
    available: str | None = None


@dataclass(frozen=True)
class ReplicaWaitData:
    """Why a provisioning replica is not placed yet."""

    reason: str
    missing_resources: Sequence[ReplicaMissingResourceData] = ()


@dataclass(frozen=True)
class RouteErrorData:
    """The ``error_data`` column of a route."""

    failure: ReplicaFailureData | None = None
    wait: ReplicaWaitData | None = None
