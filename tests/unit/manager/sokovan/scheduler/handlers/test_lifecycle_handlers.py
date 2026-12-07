"""Unit tests for Sokovan scheduler lifecycle handlers.

Based on BEP-1033 test scenarios for handler-level testing.

Test Scenarios:
- SC-SS-001 ~ SC-SS-005: ScheduleSessionsLifecycleHandler
- SC-CP-001 ~ SC-CP-006: CheckPreconditionLifecycleHandler
- SC-ST-001 ~ SC-ST-005: StartSessionsLifecycleHandler
- SC-TE-001 ~ SC-TE-005: TerminateSessionsLifecycleHandler
"""

from __future__ import annotations

import uuid
from collections.abc import Callable
from dataclasses import dataclass
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.types import SessionId
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.errors.kernel import KernelCreationFailedOnAgents
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.check_precondition import (
    CheckPreconditionLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.schedule_sessions import (
    ScheduleSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.start_sessions import (
    StartSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.handlers.lifecycle.terminate_sessions import (
    TerminateSessionsLifecycleHandler,
)
from ai.backend.manager.sokovan.scheduler.results import (
    ScheduleResult,
    SchedulingSkip,
    SessionStartFailure,
    SessionStartResult,
)
from ai.backend.manager.views.sokovan.allocation import SchedulingFailure
from ai.backend.manager.views.sokovan.lifecycle import (
    SessionsForPullWithImages,
    SessionsForStartWithImages,
    SessionWithKernels,
)
from ai.backend.manager.views.sokovan.scheduling import SchedulingData
from ai.backend.manager.views.sokovan.session import (
    TerminatingSessionData,
)

# =============================================================================
# ScheduleSessionsLifecycleHandler Tests (SC-SS-001 ~ SC-SS-005)
# =============================================================================


class TestScheduleSessionsLifecycleHandler:
    """Tests for ScheduleSessionsLifecycleHandler.

    Verifies the handler correctly delegates to provisioner and categorizes
    results into successes, failures, and skipped sessions.
    """

    @pytest.fixture
    def handler(
        self,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
    ) -> ScheduleSessionsLifecycleHandler:
        """Create handler with mocked dependencies."""
        return ScheduleSessionsLifecycleHandler(
            provisioner=mock_provisioner,
            repository=mock_repository,
            scheduling_controller=AsyncMock(),
        )

    @pytest.fixture
    def scheduling_data_without_workloads(self) -> SchedulingData:
        return SchedulingData(resource_group=MagicMock(), workloads=[], system_snapshot=MagicMock())

    async def test_all_sessions_scheduled_successfully(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
        scheduling_data_without_workloads: SchedulingData,
        pending_sessions_multiple: list[SessionWithKernels],
        schedule_result_success_factory: Callable[..., ScheduleResult],
    ) -> None:
        """SC-SS-001: All pending sessions are scheduled successfully.

        Given: Multiple PENDING sessions in the scaling group
        When: Provisioner schedules all sessions successfully
        Then: All sessions appear in result.successes with reason
        """
        # Arrange
        mock_repository.get_scheduling_data.return_value = scheduling_data_without_workloads
        mock_provisioner.schedule_resource_group.return_value = schedule_result_success_factory(
            pending_sessions_multiple
        )

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), pending_sessions_multiple)

        # Assert
        assert len(result.successes) == len(pending_sessions_multiple)
        assert len(result.skipped) == 0
        assert len(result.failures) == 0

        # Verify each session is in successes
        success_ids = {s.session_id for s in result.successes}
        for session in pending_sessions_multiple:
            assert session.session_info.identity.id in success_ids

    async def test_partial_scheduling_returns_skipped(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
        scheduling_data_without_workloads: SchedulingData,
        pending_sessions_multiple: list[SessionWithKernels],
    ) -> None:
        """SC-SS-002: Partial scheduling - some sessions skipped.

        Given: Multiple PENDING sessions in the scaling group
        When: Provisioner schedules only the first session
        Then: First session in successes, others in skipped
        """
        # Arrange - Only first session is scheduled
        first_session = pending_sessions_multiple[0]
        mock_repository.get_scheduling_data.return_value = scheduling_data_without_workloads
        mock_provisioner.schedule_resource_group.return_value = ScheduleResult(
            scheduled_session_ids=[first_session.session_info.identity.id],
            scheduling_failures=[],
            reserved_session_ids=[],
            preemption_plan=[],
        )

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), pending_sessions_multiple)

        # Assert
        assert len(result.successes) == 1
        assert len(result.skipped) == len(pending_sessions_multiple) - 1
        assert result.successes[0].session_id == first_session.session_info.identity.id

        # Verify skipped sessions are the remaining ones
        skipped_ids = {s.session_id for s in result.skipped}
        for session in pending_sessions_multiple[1:]:
            assert session.session_info.identity.id in skipped_ids

    async def test_non_scheduled_sessions_returned_as_skipped(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
        scheduling_data_without_workloads: SchedulingData,
        pending_sessions_multiple: list[SessionWithKernels],
    ) -> None:
        """SC-SS-003: Non-attempted sessions are marked as skipped (not failures).

        Given: Multiple PENDING sessions in the scaling group
        When: Provisioner schedules none of them without reporting failures
              (not attempted this cycle: priority/queue constraints)
        Then: All sessions appear in result.skipped with reason
        """
        # Arrange - No sessions scheduled, no failures reported
        mock_repository.get_scheduling_data.return_value = scheduling_data_without_workloads
        mock_provisioner.schedule_resource_group.return_value = ScheduleResult(
            scheduled_session_ids=[],
            scheduling_failures=[],
            reserved_session_ids=[],
            preemption_plan=[],
        )

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), pending_sessions_multiple)

        # Assert
        assert len(result.successes) == 0
        assert len(result.skipped) == len(pending_sessions_multiple)
        assert len(result.failures) == 0

        # Verify all sessions are skipped with appropriate reason
        for skipped in result.skipped:
            assert skipped.message == "not-scheduled-this-cycle"

    async def test_failed_sessions_returned_as_failures(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
        scheduling_data_without_workloads: SchedulingData,
        pending_sessions_multiple: list[SessionWithKernels],
    ) -> None:
        """SC-SS-006: Sessions reported as scheduling failures appear in result.failures.

        Given: Multiple PENDING sessions in the scaling group
        When: Provisioner reports them as scheduling failures (predicate failure,
              no suitable agent, etc.)
        Then: All sessions appear in result.failures with reason from the failure msg
        """
        # Arrange - All sessions fail scheduling
        mock_repository.get_scheduling_data.return_value = scheduling_data_without_workloads
        mock_provisioner.schedule_resource_group.return_value = ScheduleResult(
            scheduled_session_ids=[],
            scheduling_failures=[
                SchedulingFailure(
                    session_id=session.session_info.identity.id,
                    msg="no suitable agent",
                )
                for session in pending_sessions_multiple
            ],
            reserved_session_ids=[],
            preemption_plan=[],
        )

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), pending_sessions_multiple)

        # Assert
        assert len(result.successes) == 0
        assert len(result.skipped) == 0
        assert len(result.failures) == len(pending_sessions_multiple)
        for failure in result.failures:
            assert failure.message == "no suitable agent"

    async def test_mixed_results_categorized_correctly(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
        scheduling_data_without_workloads: SchedulingData,
        pending_sessions_multiple: list[SessionWithKernels],
    ) -> None:
        """SC-SS-007: Scheduled, failed, and non-attempted sessions are categorized.

        Given: Three PENDING sessions in the scaling group
        When: Provisioner schedules the first, fails the second, and does not
              attempt the third
        Then: Each session lands in successes, failures, and skipped respectively
        """
        # Arrange
        scheduled_session, failed_session, *rest = pending_sessions_multiple
        mock_repository.get_scheduling_data.return_value = scheduling_data_without_workloads
        mock_provisioner.schedule_resource_group.return_value = ScheduleResult(
            scheduled_session_ids=[scheduled_session.session_info.identity.id],
            scheduling_failures=[
                SchedulingFailure(
                    session_id=failed_session.session_info.identity.id,
                    msg="resource quota exceeded",
                )
            ],
            reserved_session_ids=[],
            preemption_plan=[],
        )

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), pending_sessions_multiple)

        # Assert
        assert [s.session_id for s in result.successes] == [
            scheduled_session.session_info.identity.id
        ]
        assert [f.session_id for f in result.failures] == [failed_session.session_info.identity.id]
        assert result.failures[0].message == "resource quota exceeded"
        assert {s.session_id for s in result.skipped} == {
            session.session_info.identity.id for session in rest
        }
        for skipped in result.skipped:
            assert skipped.message == "not-scheduled-this-cycle"

    async def test_unattempted_sessions_reported_as_skipped(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
        scheduling_data_without_workloads: SchedulingData,
        pending_sessions_multiple: list[SessionWithKernels],
    ) -> None:
        """SC-SS-008: Sessions left unattempted behind a blocked one are skipped.

        Given: Multiple PENDING sessions in the scaling group
        When: Provisioner fails the first on exhausted resources and reports
              the rest as skips
        Then: Only the attempted session is a failure; the rest are skipped
              with the provisioner's reason (no retry pressure charged)
        """
        # Arrange
        blocked_session, *rest = pending_sessions_multiple
        mock_repository.get_scheduling_data.return_value = scheduling_data_without_workloads
        mock_provisioner.schedule_resource_group.return_value = ScheduleResult(
            scheduled_session_ids=[],
            scheduling_failures=[
                SchedulingFailure(
                    session_id=blocked_session.session_info.identity.id,
                    msg="no agents can be allocated",
                )
            ],
            reserved_session_ids=[],
            preemption_plan=[],
            scheduling_skips=[
                SchedulingSkip(
                    session_id=session.session_info.identity.id,
                    msg="not attempted: resources exhausted",
                )
                for session in rest
            ],
        )

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), pending_sessions_multiple)

        # Assert
        assert len(result.successes) == 0
        assert [f.session_id for f in result.failures] == [blocked_session.session_info.identity.id]
        assert {s.session_id for s in result.skipped} == {
            session.session_info.identity.id for session in rest
        }
        for skipped in result.skipped:
            assert skipped.message == "not attempted: resources exhausted"

    async def test_empty_session_list_returns_empty_result(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
    ) -> None:
        """SC-SS-004: Empty session list returns empty result immediately.

        Given: Empty session list
        When: Handler is invoked
        Then: Returns empty result without calling provisioner
        """
        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), [])

        # Assert
        assert len(result.successes) == 0
        assert len(result.skipped) == 0
        assert len(result.failures) == 0

        # Verify provisioner was not called
        mock_provisioner.schedule_resource_group.assert_not_awaited()
        mock_repository.get_scheduling_data.assert_not_awaited()

    async def test_no_scheduling_data_skips_all_sessions(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
        pending_sessions_multiple: list[SessionWithKernels],
    ) -> None:
        """SC-SS-005: Missing scheduling data skips all sessions.

        Given: Repository returns no scheduling data for the resource group
        When: Handler is invoked
        Then: All sessions marked as skipped with appropriate reason
        """
        # Arrange
        mock_repository.get_scheduling_data.return_value = None

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), pending_sessions_multiple)

        # Assert
        assert len(result.successes) == 0
        assert len(result.skipped) == len(pending_sessions_multiple)
        assert len(result.failures) == 0

        # Verify reason for skip
        for skipped in result.skipped:
            assert skipped.message == "no-scheduling-data"

        # Verify provisioner was not called
        mock_provisioner.schedule_resource_group.assert_not_awaited()

    async def test_a_session_enqueued_after_the_coordinators_query_waits_for_the_next_cycle(
        self,
        handler: ScheduleSessionsLifecycleHandler,
        mock_provisioner: AsyncMock,
        mock_repository: AsyncMock,
        pending_sessions_multiple: list[SessionWithKernels],
        schedule_result_success_factory: Callable[..., ScheduleResult],
    ) -> None:
        handed_workloads = [
            MagicMock(meta=MagicMock(session_id=session.session_info.identity.id))
            for session in pending_sessions_multiple
        ]
        late_workload = MagicMock(meta=MagicMock(session_id=SessionId(uuid.uuid4())))
        mock_repository.get_scheduling_data.return_value = SchedulingData(
            resource_group=MagicMock(),
            workloads=[*handed_workloads, late_workload],
            system_snapshot=MagicMock(),
        )
        mock_provisioner.schedule_resource_group.return_value = schedule_result_success_factory(
            pending_sessions_multiple
        )

        result = await handler.execute(ResourceGroupID(uuid.uuid4()), pending_sessions_multiple)

        (scheduling_data,) = mock_provisioner.schedule_resource_group.await_args.args
        assert scheduling_data.workloads == handed_workloads
        assert {s.session_id for s in result.successes} == {
            session.session_info.identity.id for session in pending_sessions_multiple
        }


# =============================================================================
# CheckPreconditionLifecycleHandler Tests (SC-CP-001 ~ SC-CP-006)
# =============================================================================


class TestCheckPreconditionLifecycleHandler:
    """Tests for CheckPreconditionLifecycleHandler.

    Verifies the handler correctly triggers image pulling via launcher,
    marks SCHEDULED sessions as successful, and reports re-triggered
    PREPARING sessions as skipped.
    """

    @pytest.fixture
    def handler(
        self,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
    ) -> CheckPreconditionLifecycleHandler:
        """Create handler with mocked dependencies."""
        return CheckPreconditionLifecycleHandler(
            launcher=mock_launcher,
            repository=mock_repository,
        )

    async def test_image_pulling_triggered_for_all_sessions(
        self,
        handler: CheckPreconditionLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        scheduled_sessions_multiple: list[SessionWithKernels],
        sessions_for_pull_factory: Callable[..., SessionsForPullWithImages],
    ) -> None:
        """SC-CP-001: Image pulling is triggered for all sessions.

        Given: Multiple SCHEDULED sessions
        When: Handler triggers image pulling
        Then: All sessions marked as success with passed-preconditions reason
        """
        # Arrange
        sessions_for_pull = sessions_for_pull_factory(scheduled_sessions_multiple)
        mock_repository.get_sessions_for_pull_by_ids.return_value = sessions_for_pull

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), scheduled_sessions_multiple)

        # Assert
        assert len(result.successes) == len(scheduled_sessions_multiple)
        assert len(result.failures) == 0
        assert len(result.skipped) == 0

        # Verify image pulling was triggered
        mock_launcher.trigger_image_pulling.assert_awaited_once_with(
            sessions_for_pull.sessions,
            sessions_for_pull.image_configs,
        )

        # Verify success reason
        for success in result.successes:
            assert success.reason == "passed-preconditions"

    async def test_empty_session_list_does_nothing(
        self,
        handler: CheckPreconditionLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
    ) -> None:
        """SC-CP-002: Empty session list returns immediately.

        Given: Empty session list
        When: Handler is invoked
        Then: Returns empty result without triggering image pulling
        """
        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), [])

        # Assert
        assert len(result.successes) == 0
        assert len(result.failures) == 0
        assert len(result.skipped) == 0

        # Verify launcher was not called
        mock_launcher.trigger_image_pulling.assert_not_awaited()
        mock_repository.get_sessions_for_pull_by_ids.assert_not_awaited()

    async def test_image_pulling_exception_propagates(
        self,
        handler: CheckPreconditionLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        scheduled_session: SessionWithKernels,
        sessions_for_pull_factory: Callable[..., SessionsForPullWithImages],
    ) -> None:
        """SC-CP-003: Launcher exception propagates to coordinator.

        Given: Launcher raises an exception during image pulling
        When: Handler is invoked
        Then: Exception propagates (coordinator handles it)
        """
        # Arrange
        sessions_for_pull = sessions_for_pull_factory([scheduled_session])
        mock_repository.get_sessions_for_pull_by_ids.return_value = sessions_for_pull
        mock_launcher.trigger_image_pulling.side_effect = RuntimeError("Agent connection failed")

        # Act & Assert
        with pytest.raises(RuntimeError, match="Agent connection failed"):
            await handler.execute(ResourceGroupID(uuid.uuid4()), [scheduled_session])

    async def test_repository_query_extracts_correct_session_ids(
        self,
        handler: CheckPreconditionLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        scheduled_sessions_multiple: list[SessionWithKernels],
        sessions_for_pull_factory: Callable[..., SessionsForPullWithImages],
    ) -> None:
        """SC-CP-004: Repository is queried with correct session IDs.

        Given: Multiple SCHEDULED sessions
        When: Handler queries repository
        Then: Repository is called with all session IDs
        """
        # Arrange
        sessions_for_pull = sessions_for_pull_factory(scheduled_sessions_multiple)
        mock_repository.get_sessions_for_pull_by_ids.return_value = sessions_for_pull

        # Act
        await handler.execute(ResourceGroupID(uuid.uuid4()), scheduled_sessions_multiple)

        # Assert
        expected_ids = [s.session_info.identity.id for s in scheduled_sessions_multiple]
        mock_repository.get_sessions_for_pull_by_ids.assert_awaited_once_with(expected_ids)

    async def test_retriggered_preparing_session_reported_as_skipped(
        self,
        handler: CheckPreconditionLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        preparing_session_with_pulling_kernel: SessionWithKernels,
        sessions_for_pull_factory: Callable[..., SessionsForPullWithImages],
    ) -> None:
        """SC-CP-005: Re-triggered PREPARING session is skipped, not success.

        Given: A PREPARING session (re-triggered for a potentially stuck pull)
        When: Handler is invoked
        Then: Image pulling is re-triggered but the session is reported as
              skipped so the coordinator does not re-apply the PREPARING
              transition
        """
        # Arrange
        sessions = [preparing_session_with_pulling_kernel]
        sessions_for_pull = sessions_for_pull_factory(sessions)
        mock_repository.get_sessions_for_pull_by_ids.return_value = sessions_for_pull

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), sessions)

        # Assert
        assert len(result.successes) == 0
        assert len(result.failures) == 0
        assert len(result.skipped) == 1
        assert result.skipped[0].from_status == SessionStatus.PREPARING

        # Image pulling is still re-triggered for the skipped session
        mock_launcher.trigger_image_pulling.assert_awaited_once_with(
            sessions_for_pull.sessions,
            sessions_for_pull.image_configs,
        )

    async def test_mixed_scheduled_and_preparing_sessions_categorized(
        self,
        handler: CheckPreconditionLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        scheduled_session: SessionWithKernels,
        preparing_session_with_pulling_kernel: SessionWithKernels,
        sessions_for_pull_factory: Callable[..., SessionsForPullWithImages],
    ) -> None:
        """SC-CP-006: SCHEDULED sessions succeed while PREPARING ones are skipped.

        Given: A SCHEDULED session and a re-triggered PREPARING session
        When: Handler is invoked
        Then: The SCHEDULED session is reported as success and the PREPARING
              session as skipped, with image pulling triggered for both
        """
        # Arrange
        sessions = [scheduled_session, preparing_session_with_pulling_kernel]
        sessions_for_pull = sessions_for_pull_factory(sessions)
        mock_repository.get_sessions_for_pull_by_ids.return_value = sessions_for_pull

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), sessions)

        # Assert
        assert len(result.successes) == 1
        assert result.successes[0].session_id == scheduled_session.session_info.identity.id
        assert len(result.skipped) == 1
        assert (
            result.skipped[0].session_id
            == preparing_session_with_pulling_kernel.session_info.identity.id
        )
        assert len(result.failures) == 0

        # Image pulling is triggered for both sessions
        expected_ids = [s.session_info.identity.id for s in sessions]
        mock_repository.get_sessions_for_pull_by_ids.assert_awaited_once_with(expected_ids)


# =============================================================================
# StartSessionsLifecycleHandler Tests (SC-ST-001 ~ SC-ST-005)
# =============================================================================


@dataclass(frozen=True)
class _StartErrorCase:
    start_error: BaseException
    kernels_created_on_some_agent: bool
    expected_error_code: str | None
    expected_retryable: bool


@dataclass(frozen=True)
class _StartWithEachOutcome:
    sessions: list[SessionWithKernels]
    started_session_id: SessionId
    failed_session_id: SessionId
    unattempted_session_id: SessionId
    start_error: BaseException
    expected_error_code: str | None
    expected_retryable: bool


class TestStartSessionsLifecycleHandler:
    """Tests for StartSessionsLifecycleHandler.

    Verifies the handler starts sessions via launcher and reports each session
    by its start outcome: started, failed, or not attempted.
    """

    @pytest.fixture
    def handler(
        self,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
    ) -> StartSessionsLifecycleHandler:
        """Create handler with mocked dependencies."""
        return StartSessionsLifecycleHandler(
            launcher=mock_launcher,
            repository=mock_repository,
        )

    @pytest.fixture
    def start_with_each_outcome(
        self,
        request: pytest.FixtureRequest,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        prepared_session: SessionWithKernels,
        prepared_sessions_multiple: list[SessionWithKernels],
        sessions_for_start_factory: Callable[..., SessionsForStartWithImages],
    ) -> _StartWithEachOutcome:
        case: _StartErrorCase = request.param
        started_session, failed_session = prepared_sessions_multiple
        sessions = [started_session, failed_session, prepared_session]
        started_session_id = started_session.session_info.identity.id
        failed_session_id = failed_session.session_info.identity.id
        mock_repository.search_sessions_with_kernels_and_user.return_value = (
            sessions_for_start_factory([started_session, failed_session])
        )
        mock_launcher.start_sessions_for_handler = AsyncMock(
            return_value=SessionStartResult(
                started_session_ids=[started_session_id],
                failures=[
                    SessionStartFailure(
                        session_id=failed_session_id,
                        error=case.start_error,
                        kernels_created_on_some_agent=case.kernels_created_on_some_agent,
                    )
                ],
            )
        )
        return _StartWithEachOutcome(
            sessions=sessions,
            started_session_id=started_session_id,
            failed_session_id=failed_session_id,
            unattempted_session_id=prepared_session.session_info.identity.id,
            start_error=case.start_error,
            expected_error_code=case.expected_error_code,
            expected_retryable=case.expected_retryable,
        )

    @pytest.mark.parametrize(
        "start_with_each_outcome",
        [
            _StartErrorCase(
                start_error=KernelCreationFailedOnAgents("agent-1: AgentConnectionUnavailable"),
                kernels_created_on_some_agent=True,
                expected_error_code=str(KernelCreationFailedOnAgents().error_code()),
                expected_retryable=False,
            ),
            _StartErrorCase(
                start_error=TimeoutError(),
                kernels_created_on_some_agent=False,
                expected_error_code=None,
                expected_retryable=True,
            ),
        ],
        indirect=True,
        ids=lambda case: type(case.start_error).__name__,
    )
    async def test_reports_each_session_by_its_start_outcome(
        self,
        handler: StartSessionsLifecycleHandler,
        start_with_each_outcome: _StartWithEachOutcome,
    ) -> None:
        situation = start_with_each_outcome

        result = await handler.execute(ResourceGroupID(uuid.uuid4()), situation.sessions)

        assert [s.session_id for s in result.successes] == [situation.started_session_id]
        (failure,) = result.failures
        assert failure.session_id == situation.failed_session_id
        assert failure.message == str(situation.start_error)
        assert failure.error_code == situation.expected_error_code
        assert failure.retryable == situation.expected_retryable
        assert [s.session_id for s in result.skipped] == [situation.unattempted_session_id]

    async def test_all_sessions_started_successfully(
        self,
        handler: StartSessionsLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        prepared_sessions_multiple: list[SessionWithKernels],
        sessions_for_start_factory: Callable[..., SessionsForStartWithImages],
    ) -> None:
        """SC-ST-001: All prepared sessions are started successfully.

        Given: Multiple PREPARED sessions
        When: Handler starts all sessions
        Then: All sessions marked as success with triggered-by-scheduler reason
        """
        # Arrange
        sessions_for_start = sessions_for_start_factory(prepared_sessions_multiple)
        mock_repository.search_sessions_with_kernels_and_user.return_value = sessions_for_start

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), prepared_sessions_multiple)

        # Assert
        assert len(result.successes) == len(prepared_sessions_multiple)
        assert len(result.failures) == 0
        assert len(result.skipped) == 0

        # Verify launcher was called
        mock_launcher.start_sessions_for_handler.assert_awaited_once_with(
            sessions_for_start.sessions,
            sessions_for_start.image_configs,
        )

        # Verify success reason
        for success in result.successes:
            assert success.reason == "triggered-by-scheduler"

    async def test_empty_session_list_returns_empty(
        self,
        handler: StartSessionsLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
    ) -> None:
        """SC-ST-002: Empty session list returns empty result.

        Given: Empty session list
        When: Handler is invoked
        Then: Returns empty result without starting any sessions
        """
        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), [])

        # Assert
        assert len(result.successes) == 0
        assert len(result.failures) == 0
        assert len(result.skipped) == 0

        # Verify launcher was not called
        mock_launcher.start_sessions_for_handler.assert_not_awaited()
        mock_repository.search_sessions_with_kernels_and_user.assert_not_awaited()

    async def test_session_start_exception_propagates(
        self,
        handler: StartSessionsLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        prepared_session: SessionWithKernels,
        sessions_for_start_factory: Callable[..., SessionsForStartWithImages],
    ) -> None:
        """SC-ST-003: Launcher exception propagates to coordinator.

        Given: Launcher raises an exception during session start
        When: Handler is invoked
        Then: Exception propagates (coordinator handles it)
        """
        # Arrange
        sessions_for_start = sessions_for_start_factory([prepared_session])
        mock_repository.search_sessions_with_kernels_and_user.return_value = sessions_for_start
        mock_launcher.start_sessions_for_handler.side_effect = RuntimeError(
            "Kernel creation failed"
        )

        # Act & Assert
        with pytest.raises(RuntimeError, match="Kernel creation failed"):
            await handler.execute(ResourceGroupID(uuid.uuid4()), [prepared_session])

    async def test_repository_query_uses_batch_querier(
        self,
        handler: StartSessionsLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        prepared_sessions_multiple: list[SessionWithKernels],
        sessions_for_start_factory: Callable[..., SessionsForStartWithImages],
    ) -> None:
        """SC-ST-004: Repository is queried with BatchQuerier.

        Given: Multiple PREPARED sessions
        When: Handler queries repository
        Then: Repository search is called with appropriate querier
        """
        # Arrange
        sessions_for_start = sessions_for_start_factory(prepared_sessions_multiple)
        mock_repository.search_sessions_with_kernels_and_user.return_value = sessions_for_start

        # Act
        await handler.execute(ResourceGroupID(uuid.uuid4()), prepared_sessions_multiple)

        # Assert - verify repository was called
        mock_repository.search_sessions_with_kernels_and_user.assert_awaited_once()

        # Verify the call argument is a BatchQuerier (check call args)
        call_args = mock_repository.search_sessions_with_kernels_and_user.call_args
        querier = call_args[0][0]

        # BatchQuerier should have conditions with session IDs
        assert querier is not None

    async def test_single_session_started(
        self,
        handler: StartSessionsLifecycleHandler,
        mock_launcher: AsyncMock,
        mock_repository: AsyncMock,
        prepared_session: SessionWithKernels,
        sessions_for_start_factory: Callable[..., SessionsForStartWithImages],
    ) -> None:
        """SC-ST-005: Single session can be started.

        Given: Single PREPARED session
        When: Handler starts the session
        Then: Session is marked as success
        """
        # Arrange
        sessions_for_start = sessions_for_start_factory([prepared_session])
        mock_repository.search_sessions_with_kernels_and_user.return_value = sessions_for_start

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), [prepared_session])

        # Assert
        assert len(result.successes) == 1
        assert result.successes[0].session_id == prepared_session.session_info.identity.id


# =============================================================================
# TerminateSessionsLifecycleHandler Tests (SC-TE-001 ~ SC-TE-005)
# =============================================================================


class TestTerminateSessionsLifecycleHandler:
    """Tests for TerminateSessionsLifecycleHandler.

    Verifies the handler correctly terminates sessions via terminator
    and returns empty result (status transitions happen via agent events).
    """

    @pytest.fixture
    def handler(
        self,
        mock_terminator: AsyncMock,
        mock_repository: AsyncMock,
    ) -> TerminateSessionsLifecycleHandler:
        """Create handler with mocked dependencies."""
        return TerminateSessionsLifecycleHandler(
            terminator=mock_terminator,
            repository=mock_repository,
        )

    async def test_all_sessions_terminated_returns_empty_result(
        self,
        handler: TerminateSessionsLifecycleHandler,
        mock_terminator: AsyncMock,
        mock_repository: AsyncMock,
        terminating_sessions_multiple: list[SessionWithKernels],
        terminating_session_data_factory: Callable[..., list[TerminatingSessionData]],
    ) -> None:
        """SC-TE-001: All sessions are sent for termination.

        Given: Multiple TERMINATING sessions
        When: Handler sends termination RPCs
        Then: Returns empty result (no status transitions - handled by agent events)
        """
        # Arrange
        terminating_data = terminating_session_data_factory(terminating_sessions_multiple)
        mock_repository.get_terminating_sessions_by_ids.return_value = terminating_data

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), terminating_sessions_multiple)

        # Assert - Result should be empty (status updates via agent events)
        assert len(result.successes) == 0
        assert len(result.failures) == 0
        assert len(result.skipped) == 0

        # Verify terminator was called
        mock_terminator.terminate_sessions_for_handler.assert_awaited_once_with(terminating_data)

    async def test_empty_session_list_returns_immediately(
        self,
        handler: TerminateSessionsLifecycleHandler,
        mock_terminator: AsyncMock,
        mock_repository: AsyncMock,
    ) -> None:
        """SC-TE-002: Empty session list returns immediately.

        Given: Empty session list
        When: Handler is invoked
        Then: Returns empty result without calling terminator
        """
        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), [])

        # Assert
        assert len(result.successes) == 0
        assert len(result.failures) == 0
        assert len(result.skipped) == 0

        # Verify terminator was not called
        mock_terminator.terminate_sessions_for_handler.assert_not_awaited()
        mock_repository.get_terminating_sessions_by_ids.assert_not_awaited()

    async def test_no_terminating_data_returns_empty(
        self,
        handler: TerminateSessionsLifecycleHandler,
        mock_terminator: AsyncMock,
        mock_repository: AsyncMock,
        terminating_session: SessionWithKernels,
    ) -> None:
        """SC-TE-003: Empty terminating data returns empty result.

        Given: Repository returns empty terminating session list
        When: Handler is invoked
        Then: Returns empty result without calling terminator
        """
        # Arrange
        mock_repository.get_terminating_sessions_by_ids.return_value = []

        # Act
        result = await handler.execute(ResourceGroupID(uuid.uuid4()), [terminating_session])

        # Assert
        assert len(result.successes) == 0
        assert len(result.failures) == 0
        assert len(result.skipped) == 0

        # Verify terminator was not called since no data
        mock_terminator.terminate_sessions_for_handler.assert_not_awaited()

    async def test_terminator_exception_propagates(
        self,
        handler: TerminateSessionsLifecycleHandler,
        mock_terminator: AsyncMock,
        mock_repository: AsyncMock,
        terminating_session: SessionWithKernels,
        terminating_session_data_factory: Callable[..., list[TerminatingSessionData]],
    ) -> None:
        """SC-TE-004: Terminator exception propagates to coordinator.

        Given: Terminator raises an exception
        When: Handler is invoked
        Then: Exception propagates (coordinator handles it)
        """
        # Arrange
        terminating_data = terminating_session_data_factory([terminating_session])
        mock_repository.get_terminating_sessions_by_ids.return_value = terminating_data
        mock_terminator.terminate_sessions_for_handler.side_effect = RuntimeError(
            "Agent unreachable"
        )

        # Act & Assert
        with pytest.raises(RuntimeError, match="Agent unreachable"):
            await handler.execute(ResourceGroupID(uuid.uuid4()), [terminating_session])

    async def test_repository_query_extracts_correct_session_ids(
        self,
        handler: TerminateSessionsLifecycleHandler,
        mock_terminator: AsyncMock,
        mock_repository: AsyncMock,
        terminating_sessions_multiple: list[SessionWithKernels],
        terminating_session_data_factory: Callable[..., list[TerminatingSessionData]],
    ) -> None:
        """SC-TE-005: Repository is queried with correct session IDs.

        Given: Multiple TERMINATING sessions
        When: Handler queries repository
        Then: Repository is called with all session IDs
        """
        # Arrange
        terminating_data = terminating_session_data_factory(terminating_sessions_multiple)
        mock_repository.get_terminating_sessions_by_ids.return_value = terminating_data

        # Act
        await handler.execute(ResourceGroupID(uuid.uuid4()), terminating_sessions_multiple)

        # Assert
        expected_ids = [s.session_info.identity.id for s in terminating_sessions_multiple]
        mock_repository.get_terminating_sessions_by_ids.assert_awaited_once_with(expected_ids)
