"""BAI-3560: rescheduling sessions that stopped making progress in CREATING,
against a real database."""

from __future__ import annotations

import asyncio
import uuid
from collections.abc import Awaitable, Callable
from datetime import datetime, timedelta
from decimal import Decimal
from unittest.mock import AsyncMock, MagicMock

import pytest
import sqlalchemy as sa
from dateutil.tz import tzutc

from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.types import AccessKey, KernelId, SessionId
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.secret.types import KeyProviderType
from ai.backend.manager.data.session.types import SchedulingResult, SessionStatus
from ai.backend.manager.defs import START_SESSION_TIMEOUT_SEC
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.scheduling_history.row import SessionSchedulingHistoryRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session.updaters import SessionStatusBatchUpdater
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.scheduler.db_source.db_source import ScheduleDBSource
from ai.backend.manager.secret.pool import KeyProviderPool
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.reschedule_sessions import (
    RescheduleSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.reschedule_stalled_creating_sessions import (
    RescheduleStalledCreatingSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.hooks.post_transition import PostTransitionHookRegistry
from ai.backend.manager.sokovan.scheduling_controller.scheduling_controller import (
    SchedulingController,
    SchedulingControllerArgs,
)
from ai.backend.testutils.fixtures import DomainFixtureData

from .conftest import (
    create_pending_session_with_kernels,
    fetch_agent_resources,
    seed_agent_resources,
)

_PHASE = RescheduleStalledCreatingSessionsLifecycleHandler.name()
_STALE = timedelta(seconds=START_SESSION_TIMEOUT_SEC + 60)
_FRESH = timedelta(seconds=START_SESSION_TIMEOUT_SEC - 60)

type SessionFactory = Callable[..., Awaitable[tuple[SessionId, list[KernelId]]]]


@pytest.fixture
def db_source(db_with_cleanup: ExtendedAsyncSAEngine) -> ScheduleDBSource:
    return ScheduleDBSource(
        db_with_cleanup,
        ReconcileOpsProvider(db_with_cleanup),
        KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
    )


@pytest.fixture
def repository(db_source: ScheduleDBSource) -> AsyncMock:
    """Repository facade delegating to the real db_source."""
    repository = AsyncMock()
    for method in (
        "get_db_now",
        "update_with_history",
        "mark_sessions_status",
        "reset_kernels_to_pending_for_sessions",
    ):
        getattr(repository, method).side_effect = getattr(db_source, method)
    return repository


@pytest.fixture
def controller(repository: AsyncMock) -> SchedulingController:
    event_producer = MagicMock()
    event_producer.broadcast_events_batch = AsyncMock()
    valkey_schedule = MagicMock()
    valkey_schedule.mark_schedules_needed_batch = AsyncMock()
    return SchedulingController(
        SchedulingControllerArgs(
            repository=repository,
            config_provider=MagicMock(),
            storage_manager=MagicMock(),
            event_producer=event_producer,
            valkey_schedule=valkey_schedule,
            network_plugin_ctx=MagicMock(),
            hook_plugin_ctx=MagicMock(),
            agent_selector=MagicMock(),
            post_transition_hooks=PostTransitionHookRegistry(),
        )
    )


@pytest.fixture
def creating_session(
    db_with_cleanup: ExtendedAsyncSAEngine,
    test_domain_id: DomainID,
    test_domain: DomainFixtureData,
    test_scaling_group_id: ResourceGroupID,
    test_scaling_group_name: str,
    test_group_id: uuid.UUID,
    test_user_uuid: uuid.UUID,
    test_access_key: AccessKey,
    test_agent_id: str,
    resource_slot_types: None,
) -> SessionFactory:
    """Create a session that entered CREATING ``age`` ago."""

    async def _create(
        age: timedelta,
        kernel_status: KernelStatus = KernelStatus.PREPARED,
        session_status: SessionStatus = SessionStatus.CREATING,
    ) -> tuple[SessionId, list[KernelId]]:
        session_id, kernel_ids = await create_pending_session_with_kernels(
            db_with_cleanup,
            agent_assignments=[(test_agent_id, Decimal("2"), Decimal("4096"))],
            domain_id=test_domain_id,
            domain_name=test_domain.domain_name,
            resource_group_id=test_scaling_group_id,
            resource_group_name=test_scaling_group_name,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            session_status=session_status,
            kernel_status=kernel_status,
            assign_agents=True,
        )
        entered_at = datetime.now(tzutc()) - age
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(SessionRow)
                .where(SessionRow.id == session_id)
                .values(status_history={SessionStatus.CREATING.name: entered_at.isoformat()})
            )
        return session_id, kernel_ids

    return _create


async def _session_status(db: ExtendedAsyncSAEngine, session_id: SessionId) -> SessionStatus:
    async with db.begin_readonly_session() as db_sess:
        return (
            await db_sess.scalars(sa.select(SessionRow.status).where(SessionRow.id == session_id))
        ).one()


async def _histories(
    db: ExtendedAsyncSAEngine, session_id: SessionId
) -> list[SessionSchedulingHistoryRow]:
    async with db.begin_readonly_session() as db_sess:
        return list(
            await db_sess.scalars(
                sa
                .select(SessionSchedulingHistoryRow)
                .where(SessionSchedulingHistoryRow.session_id == session_id)
                .order_by(SessionSchedulingHistoryRow.created_at)
            )
        )


class TestRescheduleStalledCreatingSessions:
    async def test_stalled_session_moves_to_rescheduling_with_history(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        controller: SchedulingController,
        creating_session: SessionFactory,
    ) -> None:
        session_id, _ = await creating_session(_STALE)

        moved = await controller.reschedule_stalled_creating_sessions([session_id], _PHASE)

        assert moved == [session_id]
        assert await _session_status(db_with_cleanup, session_id) == SessionStatus.RESCHEDULING
        (history,) = await _histories(db_with_cleanup, session_id)
        assert history.phase == _PHASE
        assert history.result == SchedulingResult.EXPIRED
        assert history.from_status == SessionStatus.CREATING
        assert history.to_status == SessionStatus.RESCHEDULING
        assert "CREATING" in history.message

    @pytest.mark.parametrize(
        ("age", "kernel_status", "session_status"),
        [
            (_FRESH, KernelStatus.PREPARED, SessionStatus.CREATING),
            # only the promotion to RUNNING is left
            (_STALE, KernelStatus.RUNNING, SessionStatus.CREATING),
            (_STALE, KernelStatus.PREPARED, SessionStatus.PREPARED),
        ],
        ids=["within-timeout", "kernels-running", "not-creating"],
    )
    async def test_session_is_left_alone(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        controller: SchedulingController,
        creating_session: SessionFactory,
        age: timedelta,
        kernel_status: KernelStatus,
        session_status: SessionStatus,
    ) -> None:
        session_id, _ = await creating_session(age, kernel_status, session_status)

        moved = await controller.reschedule_stalled_creating_sessions([session_id], _PHASE)

        assert moved == []
        assert await _session_status(db_with_cleanup, session_id) == session_status
        assert await _histories(db_with_cleanup, session_id) == []

    async def test_kernel_that_started_after_the_read_keeps_the_session(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        controller: SchedulingController,
        creating_session: SessionFactory,
    ) -> None:
        """The candidate was read with a PREPARED kernel; the update checks again."""
        session_id, kernel_ids = await creating_session(_STALE)
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(KernelRow)
                .where(KernelRow.id == kernel_ids[0])
                .values(status=KernelStatus.RUNNING)
            )

        moved = await controller.reschedule_stalled_creating_sessions([session_id], _PHASE)

        assert moved == []
        assert await _session_status(db_with_cleanup, session_id) == SessionStatus.CREATING

    @pytest.mark.parametrize(
        "status_history",
        [
            {},
            {"CREATING": "yesterday"},
            {"CREATING": "2026-02-30T00:00:00+00:00"},
        ],
        ids=["no-time", "not-a-timestamp", "no-such-date"],
    )
    async def test_unreadable_entry_time_leaves_out_only_that_session(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        controller: SchedulingController,
        creating_session: SessionFactory,
        status_history: dict[str, str],
    ) -> None:
        unreadable_id, _ = await creating_session(_STALE)
        stalled_id, _ = await creating_session(_STALE)
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(SessionRow)
                .where(SessionRow.id == unreadable_id)
                .values(status_history=status_history)
            )

        moved = await controller.reschedule_stalled_creating_sessions(
            [unreadable_id, stalled_id], _PHASE
        )

        assert moved == [stalled_id]
        assert await _session_status(db_with_cleanup, unreadable_id) == SessionStatus.CREATING

    async def test_second_creating_entry_counts_from_the_latest_time(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        db_source: ScheduleDBSource,
        controller: SchedulingController,
        creating_session: SessionFactory,
    ) -> None:
        session_id, _ = await creating_session(_STALE, session_status=SessionStatus.PREPARED)
        await db_source.update_with_history(
            SessionStatusBatchUpdater(
                session_ids=[session_id],
                to_status=SessionStatus.CREATING,
                status_changed_at=await db_source.get_db_now(),
            ),
            [],
        )

        moved = await controller.reschedule_stalled_creating_sessions([session_id], _PHASE)

        assert moved == []
        assert await _session_status(db_with_cleanup, session_id) == SessionStatus.CREATING

    async def test_concurrent_managers_move_the_session_once(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        controller: SchedulingController,
        creating_session: SessionFactory,
    ) -> None:
        session_id, _ = await creating_session(_STALE)

        results = await asyncio.gather(
            controller.reschedule_stalled_creating_sessions([session_id], _PHASE),
            controller.reschedule_stalled_creating_sessions([session_id], _PHASE),
        )

        assert sorted(results, key=len) == [[], [session_id]]
        assert len(await _histories(db_with_cleanup, session_id)) == 1

    async def test_requeued_after_teardown_without_the_old_hold(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        db_source: ScheduleDBSource,
        repository: AsyncMock,
        controller: SchedulingController,
        creating_session: SessionFactory,
        test_scaling_group_id: ResourceGroupID,
        test_agent_id: str,
    ) -> None:
        session_id, kernel_ids = await creating_session(_STALE)
        await seed_agent_resources(
            db_with_cleanup,
            test_agent_id,
            cpu_capacity=Decimal("8"),
            mem_capacity=Decimal("16384"),
            cpu_reserved=Decimal("2"),
            mem_reserved=Decimal("4096"),
        )
        handler = RescheduleStalledCreatingSessionsLifecycleHandler(controller)
        creating = await db_source.fetch_sessions_for_handler(
            test_scaling_group_id, handler.target_statuses(), handler.target_kernel_statuses()
        )
        await handler.execute(test_scaling_group_id, creating)
        await db_source.update_kernel_status_terminated(kernel_ids[0], "hang-timeout")

        rescheduling = await db_source.fetch_sessions_for_handler(
            test_scaling_group_id, [SessionStatus.RESCHEDULING], None
        )
        await RescheduleSessionsLifecycleHandler(MagicMock(), repository, controller).execute(
            test_scaling_group_id, rescheduling
        )

        assert await _session_status(db_with_cleanup, session_id) == SessionStatus.PENDING
        async with db_with_cleanup.begin_readonly_session() as db_sess:
            kernel = (
                await db_sess.scalars(sa.select(KernelRow).where(KernelRow.id == kernel_ids[0]))
            ).one()
        assert kernel.status == KernelStatus.PENDING
        assert kernel.agent is None
        resources = await fetch_agent_resources(db_with_cleanup, test_agent_id)
        assert [resources[slot].reserved for slot in ("cpu", "mem")] == [0, 0]
