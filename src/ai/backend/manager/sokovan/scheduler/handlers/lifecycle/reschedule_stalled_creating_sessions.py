"""Handler for rescheduling sessions that stopped making progress in CREATING."""

from __future__ import annotations

import logging
from collections.abc import Sequence
from typing import TYPE_CHECKING, override

from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SessionStatus, StatusTransitions
from ai.backend.manager.defs import LockID
from ai.backend.manager.sokovan.scheduler.handlers.base import SessionLifecycleHandler
from ai.backend.manager.sokovan.scheduler.results import SessionExecutionResult
from ai.backend.manager.sokovan.scheduler.types import ScheduleType
from ai.backend.manager.views.sokovan.lifecycle import SessionWithKernels

if TYPE_CHECKING:
    from ai.backend.manager.sokovan.scheduling_controller.scheduling_controller import (
        SchedulingController,
    )

log = StructuredLogger(logging.getLogger(__name__))


class RescheduleStalledCreatingSessionsLifecycleHandler(SessionLifecycleHandler):
    """Handler that moves sessions stuck in CREATING to RESCHEDULING.

    A kernel result event that never arrives leaves its session in CREATING for
    good. The age, status and kernel checks happen inside the status update, so
    the handler is self-driven and ``status_transitions()`` declares nothing.
    """

    _scheduling_controller: SchedulingController

    def __init__(self, scheduling_controller: SchedulingController) -> None:
        self._scheduling_controller = scheduling_controller

    @classmethod
    @override
    def name(cls) -> str:
        return "reschedule-stalled-creating-sessions"

    @classmethod
    @override
    def description(cls) -> str:
        return "Marks sessions that stayed in CREATING too long for rescheduling."

    @classmethod
    @override
    def target_statuses(cls) -> list[SessionStatus]:
        return [SessionStatus.CREATING]

    @classmethod
    @override
    def target_kernel_statuses(cls) -> list[KernelStatus] | None:
        """Sessions whose kernels all run only wait for promotion."""
        return list(KernelStatus.pre_running_statuses())

    @classmethod
    @override
    def status_transitions(cls) -> StatusTransitions:
        """Self-driven handler — no coordinator transitions (see class docstring)."""
        return StatusTransitions()

    @property
    @override
    def lock_id(self) -> LockID | None:
        """No lock: the conditional status update moves each session once."""
        return None

    @override
    async def execute(
        self,
        resource_group_id: ResourceGroupID,
        sessions: Sequence[SessionWithKernels],
    ) -> SessionExecutionResult:
        result = SessionExecutionResult()
        if not sessions:
            return result

        rescheduled = await self._scheduling_controller.reschedule_stalled_creating_sessions(
            [session.session_info.identity.id for session in sessions],
            phase=self.name(),
        )
        if rescheduled:
            await self._scheduling_controller.mark_scheduling_needed([ScheduleType.RESCHEDULING])
            log.info("stalled creating sessions rescheduling", session_count=len(rescheduled))
        return result
