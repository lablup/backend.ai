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

from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.types import AccessKey, SessionId, SessionTypes
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.secret.types import KeyProviderType
from ai.backend.manager.data.session.types import SchedulingResult, SessionStatus
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.scheduling_history.row import SessionSchedulingHistoryRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session.updaters import SessionStatusBatchUpdater
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.secret.pool import KeyProviderPool
from ai.backend.manager.sokovan.scheduler.coordinator import ScheduleCoordinator
from ai.backend.manager.sokovan.scheduler.factory import _create_promotion_specs
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.start_sessions import (
    StartSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.hooks.post_transition import PostTransitionHookRegistry
from ai.backend.manager.sokovan.scheduler.hooks.registry import HookRegistry, HookRegistryArgs
from ai.backend.manager.sokovan.scheduler.results import (
    SessionExecutionResult,
    SessionStartResult,
)
from ai.backend.manager.sokovan.scheduler.types import ScheduleType
from ai.backend.testutils.fixtures import DomainFixtureData

from .conftest import create_pending_session_with_kernels

_PHASE = StartSessionsLifecycleHandler.name()

type _MakeSession = Callable[[list[KernelStatus]], Awaitable[SessionId]]


@pytest.fixture
def repository(db_with_cleanup: ExtendedAsyncSAEngine) -> SchedulerRepository:
    return SchedulerRepository(
        db_with_cleanup,
        ReconcileOpsProvider(db_with_cleanup),
        valkey_stat=MagicMock(),
        valkey_schedule=AsyncMock(),
        config_provider=MagicMock(),
        storage_manager=MagicMock(),
        permission_check=MagicMock(),
        key_provider_pool=KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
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
    coordinator._post_transition_hooks = PostTransitionHookRegistry()
    coordinator._post_processors = []
    coordinator._event_producer = AsyncMock()
    return coordinator


@pytest.fixture
async def make_session(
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
) -> _MakeSession:
    async def make(kernel_statuses: list[KernelStatus]) -> SessionId:
        session_id, kernel_ids = await create_pending_session_with_kernels(
            db_with_cleanup,
            domain_id=test_domain_id,
            domain_name=test_domain.domain_name,
            resource_group_id=test_scaling_group_id,
            resource_group_name=test_scaling_group_name,
            group_id=test_group_id,
            user_uuid=test_user_uuid,
            access_key=test_access_key,
            agent_assignments=[(test_agent_id, Decimal(1), Decimal(1024))] * len(kernel_statuses),
            session_type=SessionTypes.BATCH,
            session_status=SessionStatus.PREPARED,
            assign_agents=True,
        )
        async with db_with_cleanup.begin_session() as db_sess:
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
            sa
            .select(SessionSchedulingHistoryRow)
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
        history = await repository.get_last_session_histories([session_id])
        coordinator._populate_phase_history([session], history, _PHASE)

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
            result = await handler.execute(ResourceGroupID(uuid.uuid4()), [session])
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
    async def _promote(
        self, coordinator: ScheduleCoordinator, resource_group_id: ResourceGroupID
    ) -> None:
        schedule_type = ScheduleType.CHECK_CREATING_PROGRESS
        await coordinator._process_promotion_resource_group(
            _create_promotion_specs()[schedule_type], schedule_type, resource_group_id
        )

    async def test_a_prepared_session_with_running_kernels_runs_once(
        self,
        coordinator: ScheduleCoordinator,
        repository: SchedulerRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        make_session: _MakeSession,
        test_scaling_group_id: ResourceGroupID,
        batch_client: AsyncMock,
    ) -> None:
        session_id = await make_session([KernelStatus.RUNNING] * 2)

        await self._promote(coordinator, test_scaling_group_id)
        await self._promote(coordinator, test_scaling_group_id)
        # An attempt that read the session as PREPARED and ends late
        late = await repository.update_with_history(
            SessionStatusBatchUpdater(
                session_ids=[session_id],
                to_status=SessionStatus.CREATING,
                status_changed_at=datetime.now(tzutc()),
                from_statuses=frozenset({SessionStatus.PREPARED}),
            ),
            [],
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
        test_scaling_group_id: ResourceGroupID,
        batch_client: AsyncMock,
        kernel_statuses: list[KernelStatus],
    ) -> None:
        session_id = await make_session(kernel_statuses)

        await self._promote(coordinator, test_scaling_group_id)

        assert (await _session(db_with_cleanup, session_id)).status == SessionStatus.PREPARED
        batch_client.trigger_batch_execution.assert_not_awaited()
