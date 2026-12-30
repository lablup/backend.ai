"""
Result type for scheduling operations.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from uuid import UUID

from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.types import (
    AccessKey,
    AgentId,
    KernelId,
    ResourceSlot,
    SessionId,
    SessionTypes,
)
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.models.session import SessionStatus
from ai.backend.manager.sokovan.data.allocation import SchedulingFailure

__all__ = ["ScheduleResult"]


@dataclass
class ScheduleResult:
    """Result of a scheduling operation."""

    # Ids of the sessions that were actually allocated this pass.
    scheduled_session_ids: list[SessionId]
    # Sessions whose scheduling attempt failed this pass (predicate failure,
    # no suitable agent, etc.), as reported by the provisioner.
    scheduling_failures: list[SchedulingFailure]

    def success_count(self) -> int:
        """Get the count of successfully scheduled sessions."""
        return len(self.scheduled_session_ids)


@dataclass(frozen=True)
class SessionStartFailure:
    session_id: SessionId
    error: BaseException


@dataclass(frozen=True)
class SessionStartInProgress:
    """An agent is already creating a kernel of the session for another attempt."""

    session_id: SessionId


@dataclass(frozen=True)
class SessionStartResult:
    started_session_ids: list[SessionId]
    failures: list[SessionStartFailure]
    in_progress_session_ids: list[SessionId] = field(default_factory=list)


# ============================================================================
# New types for coordinator-handler pattern (DeploymentCoordinator style)
# ============================================================================


@dataclass
class SessionTransitionInfo:
    """Session transition information for history recording and event broadcasting.

    Contains session_id with its actual from_status at the time of processing.
    Also includes creation_id and access_key for:
    - Event broadcasting (session_id, creation_id, reason)
    - Cache invalidation (access_key)
    """

    session_id: SessionId
    from_status: SessionStatus
    reason: KernelLifecycleEventReason | None = None
    message: str | None = None
    error_code: str | None = None
    creation_id: str | None = None
    access_key: AccessKey | None = None


@dataclass
class HandlerKernelData:
    """Kernel data for handler execution.

    Contains minimal kernel information needed by handlers.
    """

    kernel_id: UUID
    agent_id: AgentId | None
    status: KernelStatus
    container_id: str | None = None
    occupied_slots: ResourceSlot | None = None


@dataclass
class HandlerSessionData:
    """Session data passed to handlers by coordinator.

    Contains all necessary information for handler execution
    without requiring additional database queries for basic operations.
    """

    session_id: SessionId
    creation_id: str
    access_key: AccessKey
    status: SessionStatus
    scaling_group: str
    session_type: SessionTypes
    status_info: str | None = None
    kernels: list[HandlerKernelData] = field(default_factory=list)


@dataclass
class SessionExecutionResult:
    """Result of a session lifecycle handler execution (BEP-1030).

    Follows the DeploymentCoordinator pattern with successes, failures, and skipped.
    Handler reports what happened, Coordinator applies policy (retry count, timeout)
    to determine the outcome (need_retry/expired/give_up) for failures.

    Fields:
    - successes: Sessions that completed successfully
    - failures: Sessions that failed (Coordinator determines retry/expired/give_up)
    - skipped: Sessions that were skipped (no action needed, no status change)
    """

    # Handler outcome fields
    successes: list[SessionTransitionInfo] = field(default_factory=list)
    failures: list[SessionTransitionInfo] = field(default_factory=list)
    skipped: list[SessionTransitionInfo] = field(default_factory=list)

    def success_count(self) -> int:
        """Get the count of successfully processed sessions."""
        return len(self.successes)

    def success_ids(self) -> list[SessionId]:
        """Get list of successful session IDs."""
        return [s.session_id for s in self.successes]

    def has_transitions(self) -> bool:
        """Check if there are any transitions (successes or failures)."""
        return bool(self.successes or self.failures)


# ============================================================================
# Kernel handler types for KernelLifecycleHandler (Phase 3)
# ============================================================================


@dataclass
class KernelTransitionInfo:
    """Kernel transition information for history recording.

    Contains kernel_id with its actual from_status at the time of processing.
    """

    kernel_id: KernelId
    from_status: KernelStatus
    reason: KernelLifecycleEventReason | None = None


@dataclass
class KernelExecutionResult:
    """Result of a kernel lifecycle handler execution.

    Follows the same pattern as SessionExecutionResult with successes and failures.
    Handler reports what happened, Coordinator applies the status transitions.

    Fields:
    - successes: Kernels that completed successfully
    - failures: Kernels that failed
    """

    successes: list[KernelTransitionInfo] = field(default_factory=list)
    failures: list[KernelTransitionInfo] = field(default_factory=list)

    def success_count(self) -> int:
        """Get the count of successfully processed kernels."""
        return len(self.successes)

    def success_ids(self) -> list[KernelId]:
        """Get list of successful kernel IDs."""
        return [k.kernel_id for k in self.successes]

    def has_transitions(self) -> bool:
        """Check if there are any transitions (successes or failures)."""
        return bool(self.successes or self.failures)


@dataclass(frozen=True)
class KernelStatusTransitions:
    """Defines state transitions for kernel handler outcomes.

    Used by KernelLifecycleHandler for kernel status changes.

    Attributes:
        success: Target kernel status for success, None means no change
        failure: Target kernel status for failure (e.g., TERMINATED)
    """

    success: KernelStatus | None = None
    failure: KernelStatus | None = None
