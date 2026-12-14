"""Handler for deprioritizing sessions that exceeded max scheduling retries."""

from __future__ import annotations

import logging
from collections.abc import Sequence
from typing import override

from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.defs.session import SESSION_PRIORITY_MIN
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.types import AccessKey
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SessionStatus, StatusTransitions, TransitionStatus
from ai.backend.manager.defs import LockID
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.sokovan.scheduler.handlers.base import SessionLifecycleHandler
from ai.backend.manager.sokovan.scheduler.results import (
    SessionExecutionResult,
    SessionTransitionInfo,
)
from ai.backend.manager.views.sokovan.lifecycle import SessionWithKernels

log = StructuredLogger(logging.getLogger(__name__))

# Amount to lower priority when deprioritizing
DEPRIORITIZE_AMOUNT = 10


class DeprioritizeSessionsLifecycleHandler(SessionLifecycleHandler):
    """Handler for deprioritizing sessions that exceeded max scheduling retries.

    When sessions in PENDING status exceed max scheduling retries (give_up),
    they transition to DEPRIORITIZING. This handler:
    1. Lowers the session priority
    2. Transitions back to PENDING for re-scheduling with lower priority

    This allows sessions to eventually be scheduled when resources become available,
    rather than being terminated outright.
    """

    def __init__(
        self,
        repository: SchedulerRepository,
    ) -> None:
        self._repository = repository

    @classmethod
    @override
    def name(cls) -> str:
        """Get the name of the handler."""
        return "deprioritize-sessions"

    @classmethod
    @override
    def description(cls) -> str:
        return "Lowers the priority of sessions past the scheduling retry limit and requeues them."

    @classmethod
    @override
    def target_statuses(cls) -> list[SessionStatus]:
        """Sessions in DEPRIORITIZING state."""
        return [SessionStatus.DEPRIORITIZING]

    @classmethod
    @override
    def target_kernel_statuses(cls) -> list[KernelStatus] | None:
        """No kernel filtering for deprioritize."""
        return None

    @classmethod
    @override
    def status_transitions(cls) -> StatusTransitions:
        """Define state transitions for deprioritize handler (BEP-1030).

        - success: Session → PENDING (re-schedule with lower priority)
        - need_retry: None
        - expired: None (the operation is a single repository update —
          no phase timeout to enforce)
        - give_up: Session → PENDING (same target as success — the
          priority adjustment is a single best-effort write; if it
          repeatedly fails, leaving the session stuck in
          DEPRIORITIZING is worse than putting it back in the queue
          with whatever priority it currently has)

        Both move only sessions still DEPRIORITIZING, so a session cancelled
        meanwhile is not put back to PENDING.
        """
        return StatusTransitions(
            success=TransitionStatus(
                session=SessionStatus.PENDING,
                kernel=None,  # Kernel status unchanged
                from_statuses=frozenset({SessionStatus.DEPRIORITIZING}),
            ),
            need_retry=None,
            expired=None,
            give_up=TransitionStatus(
                session=SessionStatus.PENDING,
                kernel=None,
                from_statuses=frozenset({SessionStatus.DEPRIORITIZING}),
            ),
        )

    @property
    @override
    def lock_id(self) -> LockID | None:
        """No lock needed for deprioritizing sessions."""
        return None

    @override
    async def execute(
        self,
        resource_group_id: ResourceGroupID,
        sessions: Sequence[SessionWithKernels],
    ) -> SessionExecutionResult:
        """Lower priority and prepare for re-scheduling.

        The coordinator provides SessionWithKernels.
        This handler:
        1. Lowers priority for each session via repository
        2. Reports all as success for Coordinator to transition to PENDING
        """
        result = SessionExecutionResult()

        if not sessions:
            return result

        # Lower priority for all sessions (with floor at SESSION_PRIORITY_MIN)
        session_ids = [s.session_info.identity.id for s in sessions]
        await self._repository.lower_session_priority(
            session_ids, DEPRIORITIZE_AMOUNT, SESSION_PRIORITY_MIN
        )

        log.debug(
            "session priority lowered",
            priority_delta=DEPRIORITIZE_AMOUNT,
            session_count=len(sessions),
        )

        # Mark all sessions as success for status transition to PENDING
        for session in sessions:
            session_info = session.session_info
            result.successes.append(
                SessionTransitionInfo(
                    session_id=session_info.identity.id,
                    from_status=session_info.lifecycle.status,
                    reason=KernelLifecycleEventReason.DEPRIORITIZED_FOR_RESCHEDULING,
                    creation_id=session_info.identity.creation_id,
                    access_key=AccessKey(session_info.metadata.access_key),
                )
            )

        return result
