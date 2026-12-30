"""A start attempt told that the kernel creation is in progress, and the promotion that follows."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator, Awaitable, Callable
from contextlib import asynccontextmanager
from datetime import datetime
from decimal import Decimal
from unittest.mock import AsyncMock, MagicMock

import pytest
import sqlalchemy as sa
from dateutil.tz import tzutc

from ai.backend.common.types import AccessKey, SessionId, SessionTypes
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SchedulingResult, SessionStatus
from ai.backend.manager.models.kernel import KernelRow
from ai.backend.manager.models.scheduling_history.row import SessionSchedulingHistoryRow
from ai.backend.manager.models.session import SessionRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.base.creator import BulkCreator
from ai.backend.manager.repositories.base.updater import BatchUpdater
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.repositories.scheduler.updaters import SessionStatusBatchUpdaterSpec
from ai.backend.manager.sokovan.scheduler.coordinator import ScheduleCoordinator
from ai.backend.manager.sokovan.scheduler.factory import _create_promotion_specs
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.start_sessions import (
    StartSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.hooks.registry import HookRegistry, HookRegistryArgs
from ai.backend.manager.sokovan.scheduler.results import (
    SessionExecutionResult,
    SessionStartResult,
)
from ai.backend.manager.sokovan.scheduler.types import ScheduleType

from .conftest import create_pending_session_with_kernels

_PHASE = StartSessionsLifecycleHandler.name()

type _MakeSession = Callable[[list[KernelStatus]], Awaitable[SessionId]]


@pytest.fixture
def repository(db_with_cleanup: ExtendedAsyncSAEngine) -> SchedulerRepository:
    return SchedulerRepository(
        db_with_cleanup,
        MagicMock(),
        MagicMock(),
    )


@pytest.fixture
def batch_client() -> AsyncMock:
    return AsyncMock()


@pytest.fixture
def coordinator(repository: SchedulerRepository, batch_client: AsyncMock) -> ScheduleCoordinator:
    """A coordinator over the real database; the agent and the event bus are mocks."""

    @asynccontextmanager
    async def acquire(_agent_id: str) -> AsyncGenerator[AsyncMock]:
        yield batch_client

    pool = MagicMock()
    pool.acquire = MagicMock(side_effect=acquire)
    coordinator = ScheduleCoordinator.__new__(ScheduleCoordinator)
    coordinator._repository = repository
    coordinator._operation_metrics = MagicMock()
    coordinator._hook_registry = HookRegistry(HookRegistryArgs(pool, MagicMock(), MagicMock()))
    coordinator._post_processors = []
    coordinator._kernel_post_processors = []
    coordinator._event_producer = AsyncMock()
    coordinator._valkey_schedule = AsyncMock()
    coordinator._kernel_state_engine = AsyncMock()
    return coordinator


@pytest.fixture
async def make_session(
    db_with_cleanup: ExtendedAsyncSAEngine,
    test_domain_name: str,
    test_scaling_group_name: str,
    test_group_id: uuid.UUID,
    test_user_uuid: uuid.UUID,
    test_access_key: AccessKey,
    test_agent_id: str,
    resource_slot_types: None,
) -> _MakeSession:
    async def make(kernel_statuses: list[KernelStatus]) -> SessionId:
        session_id, kernel_ids = await create_pending_session_with_kernels(
            db_with_cleanup,
            domain_name=test_domain_name,
            scaling_group_name=test_scaling_group_name,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_assignments=[(test_agent_id, Decimal(1), Decimal(1024))] * len(kernel_statuses),
            session_status=SessionStatus.PREPARED,
            kernel_status=KernelStatus.PREPARED,
            assign_agents=True,
        )
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa.update(SessionRow)
                .where(SessionRow.id == session_id)
                .values(session_type=SessionTypes.BATCH)
            )
            for kernel_id, status in zip(kernel_ids, kernel_statuses, strict=True):
                await db_sess.execute(
                    sa.update(KernelRow).where(KernelRow.id == kernel_id).values(status=status)
                )
        return session_id

    return make


async def _session(db: ExtendedAsyncSAEngine, session_id: SessionId) -> SessionRow:
    async with db.begin_readonly_session() as db_sess:
        return (
            await db_sess.scalars(sa.select(SessionRow).where(SessionRow.id == session_id))
        ).one()


async def _histories(
    db: ExtendedAsyncSAEngine, session_id: SessionId
) -> list[SessionSchedulingHistoryRow]:
    async with db.begin_readonly_session() as db_sess:
        rows = await db_sess.scalars(
            sa.select(SessionSchedulingHistoryRow)
            .where(SessionSchedulingHistoryRow.session_id == session_id)
            .order_by(SessionSchedulingHistoryRow.created_at)
        )
        return list(rows.all())


class TestStartInProgress:
    async def _run_start_pass(
        self,
        coordinator: ScheduleCoordinator,
        repository: SchedulerRepository,
        session_id: SessionId,
        answer: str,
    ) -> None:
        """One start-sessions pass in which the launcher answers ``failed`` or ``in_progress``."""
        session = MagicMock()
        session.session_info.identity.id = session_id
        session.session_info.lifecycle.status = SessionStatus.PREPARED
        session.session_info.metadata.access_key = "key"
        session.session_info.handler_options.resolve.return_value.is_retry_exhausted.side_effect = (
            lambda attempts: attempts >= 5
        )
        session.session_info.handler_options.resolve.return_value.is_timed_out.return_value = False
        history = (await repository.get_last_session_histories([session_id])).get(session_id)
        if history and history.phase == _PHASE:
            session.phase_attempts = history.attempts
            session.phase_started_at = history.created_at
        else:
            session.phase_attempts = 0
            session.phase_started_at = None

        launcher = AsyncMock()
        launcher.start_sessions_for_handler.return_value = SessionStartResult(
            started_session_ids=[],
            failures=[],
            in_progress_session_ids=[session_id] if answer == "in_progress" else [],
        )
        if answer == "failed":
            result = SessionExecutionResult(
                failures=[StartSessionsLifecycleHandler._to_transition_info(session)]
            )
        else:
            handler = StartSessionsLifecycleHandler(launcher, AsyncMock())
            result = await handler.execute("default", [session])
        await coordinator._handle_result(
            StartSessionsLifecycleHandler(launcher, AsyncMock()), result, {}, [session]
        )

    async def test_in_progress_is_recorded_and_keeps_the_session_prepared(
        self,
        coordinator: ScheduleCoordinator,
        repository: SchedulerRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        make_session: _MakeSession,
    ) -> None:
        session_id = await make_session([KernelStatus.PREPARED])

        await self._run_start_pass(coordinator, repository, session_id, "in_progress")

        assert (await _session(db_with_cleanup, session_id)).status == SessionStatus.PREPARED
        (history,) = await _histories(db_with_cleanup, session_id)
        assert history.result == SchedulingResult.SKIPPED
        assert history.message == "kernel creation already in progress"
        assert await repository.get_last_session_histories([session_id]) == {}

    async def test_in_progress_neither_raises_nor_resets_the_retry_count(
        self,
        coordinator: ScheduleCoordinator,
        repository: SchedulerRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        make_session: _MakeSession,
    ) -> None:
        session_id = await make_session([KernelStatus.PREPARED])

        for answer in ["failed", "in_progress", "failed", "in_progress", "in_progress"]:
            await self._run_start_pass(coordinator, repository, session_id, answer)

        assert (await _session(db_with_cleanup, session_id)).status == SessionStatus.PREPARED
        assert [(h.result, h.attempts) for h in await _histories(db_with_cleanup, session_id)] == [
            (SchedulingResult.NEED_RETRY, 2),
            (SchedulingResult.SKIPPED, 3),
        ]
        history = await repository.get_last_session_histories([session_id])
        assert history[session_id].attempts == 2


class TestPromotionFromPrepared:
    async def _promote(self, coordinator: ScheduleCoordinator, scaling_group_name: str) -> None:
        schedule_type = ScheduleType.CHECK_CREATING_PROGRESS
        await coordinator._process_promotion_scaling_group(
            _create_promotion_specs()[schedule_type], schedule_type, scaling_group_name
        )

    async def test_a_prepared_session_with_running_kernels_runs_once(
        self,
        coordinator: ScheduleCoordinator,
        repository: SchedulerRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        make_session: _MakeSession,
        test_scaling_group_name: str,
        batch_client: AsyncMock,
    ) -> None:
        session_id = await make_session([KernelStatus.RUNNING] * 2)

        await self._promote(coordinator, test_scaling_group_name)
        await self._promote(coordinator, test_scaling_group_name)
        # An attempt that read the session as PREPARED and ends late
        late = await repository.update_with_history(
            BatchUpdater(
                spec=SessionStatusBatchUpdaterSpec(
                    to_status=SessionStatus.CREATING,
                    status_changed_at=datetime.now(tzutc()),
                ),
                conditions=[
                    lambda: SessionRow.id.in_([session_id]),
                    lambda: SessionRow.status.in_([SessionStatus.PREPARED]),
                ],
            ),
            BulkCreator(specs=[]),
        )

        assert late == []
        session = await _session(db_with_cleanup, session_id)
        assert session.status == SessionStatus.RUNNING
        assert session.starts_at is not None
        assert SessionStatus.RUNNING.name in (session.status_history or {})
        batch_client.trigger_batch_execution.assert_awaited_once()
        (history,) = await _histories(db_with_cleanup, session_id)
        assert history.from_status == SessionStatus.PREPARED
        assert history.to_status == SessionStatus.RUNNING

    @pytest.mark.parametrize(
        "kernel_statuses",
        [
            [KernelStatus.RUNNING, KernelStatus.PREPARED],
            [KernelStatus.TERMINATED, KernelStatus.TERMINATED],
            [KernelStatus.RUNNING, KernelStatus.TERMINATED],
        ],
        ids=["left-to-run", "all-terminated", "running-and-terminated"],
    )
    async def test_a_prepared_session_without_every_kernel_running_stays(
        self,
        coordinator: ScheduleCoordinator,
        db_with_cleanup: ExtendedAsyncSAEngine,
        make_session: _MakeSession,
        test_scaling_group_name: str,
        batch_client: AsyncMock,
        kernel_statuses: list[KernelStatus],
    ) -> None:
        session_id = await make_session(kernel_statuses)

        await self._promote(coordinator, test_scaling_group_name)

        assert (await _session(db_with_cleanup, session_id)).status == SessionStatus.PREPARED
        batch_client.trigger_batch_execution.assert_not_awaited()
