"""Handler for starting sessions."""

from __future__ import annotations

import logging
from collections.abc import Sequence
from typing import TYPE_CHECKING, override

from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.exception import BackendAIError
from ai.backend.common.types import AccessKey
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import (
    KERNEL_CREATION_IN_PROGRESS_HISTORY_CODE,
    SessionStatus,
    StatusTransitions,
    TransitionStatus,
)
from ai.backend.manager.defs import LockID
from ai.backend.manager.models.session.searchable_fields import SessionSearchableFields
from ai.backend.manager.models.session.searchers import SessionSearcher
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.sokovan.scheduler.handlers.base import SessionLifecycleHandler
from ai.backend.manager.sokovan.scheduler.results import (
    SessionExecutionResult,
    SessionTransitionInfo,
)
from ai.backend.manager.views.sokovan.lifecycle import SessionWithKernels

if TYPE_CHECKING:
    from ai.backend.manager.sokovan.scheduler.launcher.launcher import SessionLauncher

log = StructuredLogger(logging.getLogger(__name__))


class StartSessionsLifecycleHandler(SessionLifecycleHandler):
    """Handler for starting sessions that passed precondition checks.

    Following the DeploymentCoordinator pattern:
    - Coordinator queries sessions with PREPARED status (provides HandlerSessionData)
    - Handler queries additional data (SessionDataForStart + ImageConfigData) via Repository
    - Handler starts kernels on agents via Launcher
    - Coordinator updates sessions to CREATING status and broadcasts events
    """

    def __init__(
        self,
        launcher: SessionLauncher,
        repository: SchedulerRepository,
    ) -> None:
        self._launcher = launcher
        self._repository = repository

    @classmethod
    @override
    def name(cls) -> str:
        """Get the name of the handler."""
        return "start-sessions"

    @classmethod
    @override
    def description(cls) -> str:
        return "Starts the kernels of sessions that passed the precondition check."

    @classmethod
    @override
    def target_statuses(cls) -> list[SessionStatus]:
        """Sessions in PREPARED state."""
        return [SessionStatus.PREPARED]

    @classmethod
    @override
    def target_kernel_statuses(cls) -> list[KernelStatus] | None:
        """Include sessions where kernels are in PREPARED status."""
        return [KernelStatus.PREPARED]

    @classmethod
    @override
    def status_transitions(cls) -> StatusTransitions:
        """Define state transitions for start sessions handler (BEP-1030).

        - success: Session/kernel → CREATING
        - need_retry: None (stays PREPARED)
        - skipped: a kernel creation is in progress for another attempt (stays PREPARED,
          not counted as an attempt)
        - expired: Session/kernel → PENDING (re-scheduling after timeout —
          a different agent or a later slot may succeed)
        - give_up: Session/kernel → TERMINATING (retry budget exhausted —
          repeatedly failing to start a kernel signals a persistent
          problem with the kernel spec or environment; we surface the
          failure rather than rescheduling indefinitely)
        """
        return StatusTransitions(
            success=TransitionStatus(
                session=SessionStatus.CREATING,
                kernel=KernelStatus.CREATING,
            ),
            need_retry=None,
            expired=TransitionStatus(
                session=SessionStatus.PENDING,
                kernel=KernelStatus.PENDING,
            ),
            give_up=TransitionStatus(
                session=SessionStatus.TERMINATING,
                kernel=KernelStatus.TERMINATING,
            ),
        )

    @property
    @override
    def lock_id(self) -> LockID | None:
        """Lock for operations targeting PREPARED sessions transitioning to CREATING."""
        return LockID.LOCKID_SOKOVAN_TARGET_CREATING

    @override
    async def execute(
        self,
        _resource_group_id: ResourceGroupID,
        sessions: Sequence[SessionWithKernels],
    ) -> SessionExecutionResult:
        """Start kernels on agents for PREPARED sessions.

        The coordinator provides SessionWithKernels data.
        This handler:
        1. Extracts session IDs from SessionWithKernels
        2. Queries Repository for additional data (SessionDataForStart + ImageConfigData)
        3. Starts kernels on agents via Launcher
        """
        result = SessionExecutionResult()

        if not sessions:
            return result

        # Extract session IDs from SessionWithKernels
        session_ids = [s.session_info.identity.id for s in sessions]

        # Query Repository for additional data needed by Launcher
        # Use search_sessions_with_kernels_and_user to get user info for session start
        searcher = SessionSearcher(
            pagination=NoPagination(),
            conditions=[
                SessionSearchableFields.own.id.filter.in_(
                    UUIDInMatchSpec(values=session_ids, negated=False)
                )
            ],
        )
        sessions_data = await self._repository.search_sessions_with_kernels_and_user(searcher)

        # Start kernels on agents via Launcher
        # Note: RecorderContext is handled inside Launcher
        start_result = await self._launcher.start_sessions_for_handler(
            sessions_data.sessions,
            sessions_data.image_configs,
        )
        started_session_ids = set(start_result.started_session_ids)
        in_progress_session_ids = set(start_result.in_progress_session_ids)
        start_errors_by_session = {
            failure.session_id: failure.error for failure in start_result.failures
        }

        for session in sessions:
            session_id = session.session_info.identity.id
            if session_id in started_session_ids:
                result.successes.append(
                    self._to_transition_info(
                        session, reason=KernelLifecycleEventReason.TRIGGERED_BY_SCHEDULER
                    )
                )
            elif session_id in start_errors_by_session:
                start_error = start_errors_by_session[session_id]
                result.failures.append(
                    self._to_transition_info(
                        session,
                        message=str(start_error),
                        error_code=(
                            str(start_error.error_code())
                            if isinstance(start_error, BackendAIError)
                            else None
                        ),
                    )
                )
            elif session_id in in_progress_session_ids:
                result.skipped.append(
                    self._to_transition_info(
                        session,
                        message="kernel creation already in progress",
                        error_code=KERNEL_CREATION_IN_PROGRESS_HISTORY_CODE,
                    )
                )
            else:
                result.skipped.append(
                    self._to_transition_info(session, message="not-attempted-this-cycle")
                )

        return result

    @staticmethod
    def _to_transition_info(
        session: SessionWithKernels,
        *,
        reason: KernelLifecycleEventReason | None = None,
        message: str | None = None,
        error_code: str | None = None,
    ) -> SessionTransitionInfo:
        info = session.session_info
        return SessionTransitionInfo(
            session_id=info.identity.id,
            from_status=info.lifecycle.status,
            reason=reason,
            message=message,
            error_code=error_code,
            creation_id=info.identity.creation_id,
            access_key=AccessKey(info.metadata.access_key),
        )
