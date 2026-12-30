"""Unit tests for Sokovan scheduler SessionLauncher.

Based on BEP-1033 test scenarios for launcher testing.

Test Scenarios:
- SC-LA-001 ~ SC-LA-004: Image Pulling
- SC-LA-005 ~ SC-LA-008: Kernel Creation
- SC-LA-009 ~ SC-LA-015: Network Setup
"""

from __future__ import annotations

import asyncio
import logging
from dataclasses import dataclass
from enum import StrEnum
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest
from callosum.rpc import RPCUserError

from ai.backend.common.types import AgentId, AutoPullBehavior
from ai.backend.manager.data.session.options import SessionClusterSSH
from ai.backend.manager.errors.agent import AgentConnectionUnavailable
from ai.backend.manager.errors.kernel import KernelCreationFailedOnAgents, SessionStartTimeout
from ai.backend.manager.sokovan.recorder.context import RecorderContext
from ai.backend.manager.sokovan.recorder.types import StepStatus
from ai.backend.manager.sokovan.scheduler.launcher.launcher import SessionLauncher
from ai.backend.manager.sokovan.scheduler.results import SessionStartResult
from ai.backend.manager.views.sokovan.image import ImageConfigData
from ai.backend.manager.views.sokovan.lifecycle import (
    SessionDataForPull,
    SessionDataForStart,
)

# =============================================================================
# TestSessionLauncherImagePulling (SC-LA-001 ~ SC-LA-004)
# =============================================================================


class TestSessionLauncherImagePulling:
    """Tests for image pulling functionality in SessionLauncher.

    Verifies the launcher correctly triggers image pulling on agents.
    """

    async def test_trigger_image_pulling_for_all_agents(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        sessions_for_pull_multiple: list[SessionDataForPull],
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-001: Image pulling triggered for all agents.

        Given: Sessions with kernels on different agents
        When: Trigger image pulling
        Then: check_and_pull called for each agent
        """
        # RecorderContext scope required for shared_phase in trigger_image_pulling
        session_ids = [s.session_id for s in sessions_for_pull_multiple]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.trigger_image_pulling(
                sessions_for_pull_multiple,
                image_config_default,
            )

        # Assert - check_and_pull called for both agents
        mock_client = mock_agent_client_pool._mock_client
        assert mock_client.check_and_pull.await_count == 2

    async def test_deduplicate_images_per_agent(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        session_for_pull_duplicate_images: SessionDataForPull,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-002: Duplicate images are deduplicated per agent.

        Given: Session with duplicate image references on same agent
        When: Trigger image pulling
        Then: Each unique image pulled only once per agent
        """
        session_ids = [session_for_pull_duplicate_images.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.trigger_image_pulling(
                [session_for_pull_duplicate_images],
                image_config_default,
            )

        # Assert - check_and_pull called once with deduplicated images
        mock_client = mock_agent_client_pool._mock_client
        mock_client.check_and_pull.assert_awaited_once()
        call_args = mock_client.check_and_pull.call_args
        images_dict = call_args[0][0]
        assert len(images_dict) == 1  # Only one unique image

    async def test_empty_session_list_does_nothing(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-003: Empty session list does nothing.

        Given: Empty session list
        When: Trigger image pulling
        Then: No agent calls made
        """
        # Act - empty list doesn't need RecorderContext
        await launcher.trigger_image_pulling([], image_config_default)

        # Assert - No check_and_pull calls
        mock_client = mock_agent_client_pool._mock_client
        mock_client.check_and_pull.assert_not_awaited()

    async def test_agent_pulling_failure_doesnt_block_others(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        sessions_for_pull_multiple: list[SessionDataForPull],
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-004: Agent pulling failure doesn't block other agents.

        Given: Multiple sessions, one agent fails
        When: Trigger image pulling
        Then: Other agents still receive pull requests (using gather)
        """
        # Arrange - First call fails, second succeeds
        mock_client = mock_agent_client_pool._mock_client
        mock_client.check_and_pull.side_effect = [
            RuntimeError("Agent 1 failed"),
            {},  # Agent 2 success
        ]

        session_ids = [s.session_id for s in sessions_for_pull_multiple]
        with RecorderContext.scope("test", entity_ids=session_ids):
            # Act - Should not raise
            await launcher.trigger_image_pulling(
                sessions_for_pull_multiple,
                image_config_default,
            )

        # Assert - Both agents were called despite failure
        assert mock_client.check_and_pull.await_count == 2


# =============================================================================
# TestSessionLauncherKernelCreation (SC-LA-005 ~ SC-LA-008)
# =============================================================================


class TestSessionLauncherKernelCreation:
    """Tests for kernel creation functionality in SessionLauncher.

    Verifies the launcher correctly creates kernels on agents.
    """

    @pytest.fixture(autouse=True)
    def setup_recorder_context(self) -> None:
        """Setup RecorderContext for kernel creation tests."""
        # Required for shared_phase and shared_step in start_sessions_for_handler

    async def test_start_single_kernel_session(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-005: Single kernel session started successfully.

        Given: Session with one kernel
        When: Start session
        Then: create_kernels called on agent
        """
        session_ids = [session_for_start_single_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel],
                image_config_default,
            )

        # Assert
        mock_client = mock_agent_client_pool._mock_client
        mock_client.create_kernels.assert_awaited_once()

        # Verify single kernel in create_kernels call
        call_args = mock_client.create_kernels.call_args
        kernel_ids = call_args[0][1]  # Second positional arg
        assert len(kernel_ids) == 1

    async def test_multi_kernel_cluster_session(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        session_for_start_multi_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-006: Multi-kernel cluster session started.

        Given: Session with multiple kernels on same agent
        When: Start session
        Then: All kernels created together
        """
        session_ids = [session_for_start_multi_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_multi_kernel],
                image_config_default,
            )

        # Assert
        mock_client = mock_agent_client_pool._mock_client
        mock_client.create_kernels.assert_awaited_once()

        # Verify kernel count in create_kernels call
        call_args = mock_client.create_kernels.call_args
        kernel_ids = call_args[0][1]  # Second positional arg
        assert len(kernel_ids) == 2

    async def test_session_without_kernels_raises_error(
        self,
        launcher: SessionLauncher,
        mock_repository: AsyncMock,
        session_for_start_no_kernels: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-007: Session without kernels updates error info.

        Given: Session with no kernels
        When: Start session
        Then: Error info updated (no exception raised due to exception handling)
        """
        session_ids = [session_for_start_no_kernels.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            # Act - Should handle exception internally
            await launcher.start_sessions_for_handler(
                [session_for_start_no_kernels],
                image_config_default,
            )

        # Assert - Error info should be updated
        mock_repository.update_session_error_info.assert_awaited()

    async def test_concurrent_session_start(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        sessions_for_concurrent_start: list[SessionDataForStart],
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-008: Multiple sessions started concurrently.

        Given: Multiple sessions to start
        When: Start sessions
        Then: All sessions started concurrently (using gather)
        """
        sessions = sessions_for_concurrent_start
        session_ids = [s.session_id for s in sessions]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                sessions,
                image_config_default,
            )

        # Assert - create_kernels called for each session
        mock_client = mock_agent_client_pool._mock_client
        assert mock_client.create_kernels.await_count == 2

    @pytest.mark.parametrize("auto_pull", list(AutoPullBehavior))
    async def test_kernel_creation_follows_auto_pull_config(
        self,
        auto_pull: AutoPullBehavior,
        launcher: SessionLauncher,
        mock_config_provider: MagicMock,
        mock_agent_client_pool: MagicMock,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """Kernel creation carries the configured auto_pull behavior.

        Given: auto_pull configured in docker.image
        When: Start session
        Then: create_kernels receives that behavior in the kernel and image configs
        """
        mock_config_provider.config.docker.image.auto_pull.value = auto_pull.value

        session_ids = [session_for_start_single_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel],
                image_config_default,
            )

        mock_client = mock_agent_client_pool._mock_client
        mock_client.create_kernels.assert_awaited_once()
        kernel_configs = mock_client.create_kernels.call_args[0][2]
        assert [c["auto_pull"] for c in kernel_configs] == [auto_pull]
        assert [c["image"]["auto_pull"] for c in kernel_configs] == [auto_pull]

    async def test_agent_kernel_creation_failure_logged_at_error(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        mock_valkey_schedule: AsyncMock,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
        caplog: pytest.LogCaptureFixture,
    ) -> None:
        """Kernel creation fails on one agent -> that exception is logged at error."""
        error = RuntimeError("agent refused kernel creation")
        mock_agent_client_pool._mock_client.create_kernels.side_effect = error

        session_ids = [session_for_start_single_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel],
                image_config_default,
            )

        (record,) = [r for r in caplog.records if r.levelno >= logging.ERROR]
        assert record.__dict__["log_tag_agent_id"] == "agent-1"
        assert record.__dict__["log_tag_session_id"] == str(
            session_for_start_single_kernel.session_id
        )
        assert record.exc_info is not None
        assert record.exc_info[1] is error
        mock_valkey_schedule.record_session_failed_agents.assert_awaited_once()

    async def test_creation_in_progress_on_agent_is_neither_logged_at_error_nor_recorded(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        mock_valkey_schedule: AsyncMock,
        mock_repository: AsyncMock,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
        caplog: pytest.LogCaptureFixture,
    ) -> None:
        mock_agent_client_pool._mock_client.create_kernels.side_effect = RPCUserError(
            "KernelCreationInProgress",
            "KernelCreationInProgress('Kernel creation already in progress')",
            "",
        )

        session_ids = [session_for_start_single_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel],
                image_config_default,
            )

        assert [r for r in caplog.records if r.levelno >= logging.ERROR] == []
        mock_valkey_schedule.record_session_failed_agents.assert_not_awaited()
        mock_repository.update_session_error_info.assert_not_awaited()

    async def test_agent_error_is_recorded_in_session_status_data_and_history(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        mock_repository: AsyncMock,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        error_repr = "ContainerCreationFailedError('bind source path does not exist')"
        mock_agent_client_pool._mock_client.create_kernels.side_effect = RPCUserError(
            "ContainerCreationFailedError", error_repr, ""
        )

        session_id = session_for_start_single_kernel.session_id
        with RecorderContext.scope("test", entity_ids=[session_id]) as pool:
            await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel],
                image_config_default,
            )

        mock_repository.update_session_error_info.assert_awaited_once()
        recorded_id, error_info = mock_repository.update_session_error_info.await_args.args
        assert recorded_id == session_id
        assert error_info["error"]["name"] == "KernelCreationFailedOnAgents"
        assert error_repr in error_info["error"]["repr"]
        (phase,) = [
            p for p in pool.build_all_records()[session_id].phases if p.name == "kernel_creation"
        ]
        (step,) = phase.steps
        assert step.status == StepStatus.FAILED
        assert step.detail is not None
        assert error_repr in step.detail

    async def test_another_resource_error_on_agent_is_logged_at_error_and_recorded(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        mock_valkey_schedule: AsyncMock,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
        caplog: pytest.LogCaptureFixture,
    ) -> None:
        mock_agent_client_pool._mock_client.create_kernels.side_effect = RPCUserError(
            "ResourceError", "ResourceError('Kernel already created')", ""
        )

        session_ids = [session_for_start_single_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel],
                image_config_default,
            )

        (record,) = [r for r in caplog.records if r.levelno >= logging.ERROR]
        assert record.__dict__["log_tag_agent_id"] == "agent-1"
        mock_valkey_schedule.record_session_failed_agents.assert_awaited_once()

    async def test_system_session_environ_overrides_the_session_environ(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        session_name_bound_to_key_a: None,
        session_for_start_with_user_environ: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """A system session environ value wins over the session's own entry under its key.

        Given: The session's environ sets A and U; a public row binds the session name to A
        When: Start session
        Then: The kernel's environ has the session name under A and the session's U
        """
        session_ids = [session_for_start_with_user_environ.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_with_user_environ],
                image_config_default,
            )

        kernel_configs = mock_agent_client_pool._mock_client.create_kernels.call_args[0][2]
        environ = kernel_configs[0]["environ"]
        assert environ["A"] == "test-session"
        assert environ["U"] == "mine"


class _StartFailureCause(StrEnum):
    AGENT_UNREACHABLE = "agent-unreachable"
    SESSION_WITHOUT_KERNELS = "session-without-kernels"
    START_TIMEOUT = "start-timeout"


@dataclass(frozen=True)
class _StartFailureCase:
    cause: _StartFailureCause
    expected_error_type: type[BaseException]


@dataclass(frozen=True)
class _SessionFailingToStart:
    session: SessionDataForStart
    expected_error_type: type[BaseException]


class TestSessionLauncherStartResult:
    """start_sessions_for_handler reports the sessions that started and the ones that did not."""

    @staticmethod
    async def _answer_after_the_start_timeout(*args: object, **kwargs: object) -> None:
        await asyncio.sleep(1)

    @pytest.fixture
    def session_failing_to_start(
        self,
        request: pytest.FixtureRequest,
        monkeypatch: pytest.MonkeyPatch,
        mock_agent_client_pool: MagicMock,
        session_for_start_single_kernel: SessionDataForStart,
        session_for_start_no_kernels: SessionDataForStart,
    ) -> _SessionFailingToStart:
        case: _StartFailureCase = request.param
        session = session_for_start_single_kernel
        match case.cause:
            case _StartFailureCause.AGENT_UNREACHABLE:
                mock_agent_client_pool.acquire.side_effect = AgentConnectionUnavailable(
                    AgentId("agent-1"), "connection unhealthy"
                )
            case _StartFailureCause.SESSION_WITHOUT_KERNELS:
                session = session_for_start_no_kernels
            case _StartFailureCause.START_TIMEOUT:
                monkeypatch.setattr(
                    "ai.backend.manager.sokovan.scheduler.launcher.launcher.START_SESSION_TIMEOUT_SEC",
                    0.01,
                )
                mock_agent_client_pool._mock_client.create_kernels.side_effect = (
                    self._answer_after_the_start_timeout
                )
        return _SessionFailingToStart(session=session, expected_error_type=case.expected_error_type)

    async def test_reports_a_session_that_started(
        self,
        launcher: SessionLauncher,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        session_ids = [session_for_start_single_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            start_result = await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel],
                image_config_default,
            )

        assert start_result == SessionStartResult(
            started_session_ids=[session_for_start_single_kernel.session_id], failures=[]
        )

    @pytest.mark.parametrize(
        "session_failing_to_start",
        [
            _StartFailureCase(
                cause=_StartFailureCause.AGENT_UNREACHABLE,
                expected_error_type=KernelCreationFailedOnAgents,
            ),
            _StartFailureCase(
                cause=_StartFailureCause.SESSION_WITHOUT_KERNELS,
                expected_error_type=ValueError,
            ),
            _StartFailureCase(
                cause=_StartFailureCause.START_TIMEOUT,
                expected_error_type=SessionStartTimeout,
            ),
        ],
        indirect=True,
        ids=lambda case: case.cause.value,
    )
    async def test_reports_a_session_that_did_not_start_with_its_error(
        self,
        launcher: SessionLauncher,
        session_failing_to_start: _SessionFailingToStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        session = session_failing_to_start.session
        with RecorderContext.scope("test", entity_ids=[session.session_id]):
            start_result = await launcher.start_sessions_for_handler(
                [session],
                image_config_default,
            )

        assert start_result.started_session_ids == []
        assert [(f.session_id, type(f.error)) for f in start_result.failures] == [
            (session.session_id, session_failing_to_start.expected_error_type)
        ]


@dataclass(frozen=True)
class _AgentAnswersCase:
    name: str
    answers: tuple[str, str]
    expected: str


# =============================================================================
# TestSessionLauncherNetworkSetup (SC-LA-009 ~ SC-LA-015)
# =============================================================================


class TestSessionLauncherNetworkSetup:
    """Tests for network setup functionality in SessionLauncher.

    Verifies the launcher correctly configures network for sessions.
    """

    async def test_volatile_network_single_node(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        mock_repository: AsyncMock,
        session_for_start_multi_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-009: Volatile network for single-node multi-kernel session.

        Given: Single-node session with multiple kernels
        When: Start session
        Then: Local network created on agent
        """
        session_ids = [session_for_start_multi_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_multi_kernel],
                image_config_default,
            )

        # Assert - Local network creation was requested
        mock_client = mock_agent_client_pool._mock_client
        mock_client.create_local_network.assert_awaited()

    async def test_volatile_network_multi_node_overlay(
        self,
        launcher: SessionLauncher,
        mock_network_plugin_ctx: MagicMock,
        session_for_start_multi_node: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-010: Volatile network for multi-node uses overlay.

        Given: Multi-node cluster session
        When: Start session
        Then: Overlay network created via plugin
        """
        session_ids = [session_for_start_multi_node.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_multi_node],
                image_config_default,
            )

        # Assert - Network plugin was used
        network_plugin = mock_network_plugin_ctx.plugins["overlay"]
        network_plugin.create_network.assert_awaited()

    async def test_host_network_with_ssh_port_mapping(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        session_for_start_host_network: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-011: Host network creates SSH port mapping.

        Given: Session with HOST network type and multiple kernels
        When: Start session
        Then: SSH ports assigned for each kernel
        """
        session_ids = [session_for_start_host_network.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_host_network],
                image_config_default,
            )

        # Assert - Ports were assigned
        mock_client = mock_agent_client_pool._mock_client
        # assign_port called for each kernel in host mode
        assert mock_client.assign_port.await_count == 2

    async def test_stored_cluster_ssh_setup_is_reused(
        self,
        launcher: SessionLauncher,
        mock_repository: AsyncMock,
        mock_agent_client_pool: MagicMock,
        session_for_start_host_network: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        stored = SessionClusterSSH(
            public_key="stored-public",
            private_key="stored-private",
            port_mapping={"node-a": ("agent-1", 30000)},
        )
        mock_repository.get_session_cluster_ssh.return_value = stored

        session_ids = [session_for_start_host_network.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_host_network], image_config_default
            )

        mock_client = mock_agent_client_pool._mock_client
        mock_client.assign_port.assert_not_awaited()
        mock_repository.store_session_cluster_ssh.assert_not_awaited()
        for call in mock_client.create_kernels.call_args_list:
            cluster_info = call[0][3]
            assert cluster_info["ssh_keypair"] == {
                "public_key": "stored-public",
                "private_key": "stored-private",
            }
            assert cluster_info["cluster_ssh_port_mapping"] == stored.port_mapping

    async def test_setup_stored_by_an_overlapping_attempt_wins(
        self,
        launcher: SessionLauncher,
        mock_repository: AsyncMock,
        mock_agent_client_pool: MagicMock,
        session_for_start_host_network: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        winner = SessionClusterSSH(
            public_key="first-public",
            private_key="first-private",
            port_mapping={"node-a": ("agent-1", 30000)},
        )
        mock_repository.store_session_cluster_ssh.side_effect = None
        mock_repository.store_session_cluster_ssh.return_value = winner

        session_ids = [session_for_start_host_network.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_host_network], image_config_default
            )

        cluster_info = mock_agent_client_pool._mock_client.create_kernels.call_args[0][3]
        assert cluster_info["ssh_keypair"]["private_key"] == "first-private"
        assert cluster_info["cluster_ssh_port_mapping"] == winner.port_mapping
        assert cluster_info["report_kernel_creation_states"] is True

    async def test_kernels_already_created_on_the_agent_start_the_session(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        mock_valkey_schedule: AsyncMock,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        mock_agent_client_pool._mock_client.create_kernels.return_value = [
            {"id": str(uuid4()), "creation_state": "already_created"},
        ]

        session_ids = [session_for_start_single_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            result = await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel], image_config_default
            )

        assert result.started_session_ids == session_ids
        mock_valkey_schedule.record_session_failed_agents.assert_not_awaited()

    @pytest.mark.parametrize(
        "case",
        [
            _AgentAnswersCase("in-progress-and-created", ("in_progress", "created"), "in_progress"),
            _AgentAnswersCase(
                "in-progress-and-already", ("already_created", "in_progress"), "in_progress"
            ),
            _AgentAnswersCase("old-agent-in-progress", ("error", "created"), "in_progress"),
            _AgentAnswersCase("in-progress-and-failed", ("in_progress", "failed"), "failed"),
            _AgentAnswersCase("old-agent-and-failed", ("error", "failed"), "failed"),
            _AgentAnswersCase("created-and-already", ("created", "already_created"), "started"),
        ],
        ids=lambda case: case.name,
    )
    async def test_the_answers_of_the_agents_decide_the_start(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        mock_repository: AsyncMock,
        session_for_start_multi_node: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
        case: _AgentAnswersCase,
    ) -> None:
        answers: dict[str, list[dict[str, str]] | Exception] = {
            "created": [{"id": str(uuid4())}],
            "already_created": [{"id": str(uuid4()), "creation_state": "already_created"}],
            "in_progress": [{"id": str(uuid4()), "creation_state": "in_progress"}],
            "error": RPCUserError("KernelCreationInProgress", "KernelCreationInProgress()", ""),
            "failed": RPCUserError("InsufficientResource", "InsufficientResource()", ""),
        }
        mock_agent_client_pool._mock_client.create_kernels.side_effect = [
            answers[answer] for answer in case.answers
        ]

        session_id = session_for_start_multi_node.session_id
        with RecorderContext.scope("test", entity_ids=[session_id]):
            result = await launcher.start_sessions_for_handler(
                [session_for_start_multi_node], image_config_default
            )

        assert result.started_session_ids == ([session_id] if case.expected == "started" else [])
        assert result.in_progress_session_ids == (
            [session_id] if case.expected == "in_progress" else []
        )
        assert [f.session_id for f in result.failures] == (
            [session_id] if case.expected == "failed" else []
        )
        assert mock_repository.update_session_error_info.await_count == (case.expected == "failed")

    async def test_network_id_persisted(
        self,
        launcher: SessionLauncher,
        mock_repository: AsyncMock,
        session_for_start_single_kernel: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-012: Network ID is persisted after setup.

        Given: Session starting
        When: Network setup completes
        Then: Network ID updated in repository
        """
        session_ids = [session_for_start_single_kernel.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_single_kernel],
                image_config_default,
            )

        # Assert - Network ID was updated
        mock_repository.update_session_network_id.assert_awaited()

    async def test_persistent_network_uses_ref_name(
        self,
        launcher: SessionLauncher,
        mock_agent_client_pool: MagicMock,
        session_for_start_persistent_network: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-014: Persistent network is addressed by its ref_name.

        Given: Session attached to a pre-created persistent network
        When: Start session
        Then: Kernels join the plugin-generated network under the network's driver
        """
        session_ids = [session_for_start_persistent_network.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_persistent_network],
                image_config_default,
            )

        mock_client = mock_agent_client_pool._mock_client
        cluster_info = mock_client.create_kernels.call_args[0][3]
        assert cluster_info["network_config"] == {
            "mode": "bridge",
            "network_name": "bai-multinode-00000000-0000-0000-0000-0000000000b2-nw",
        }

    async def test_persistent_network_id_not_overwritten(
        self,
        launcher: SessionLauncher,
        mock_repository: AsyncMock,
        session_for_start_persistent_network: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-015: Persistent network reference survives the start.

        Given: Session whose network_id points at a networks row
        When: Start session
        Then: The reference is left alone, so teardown can still resolve it
        """
        session_ids = [session_for_start_persistent_network.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            await launcher.start_sessions_for_handler(
                [session_for_start_persistent_network],
                image_config_default,
            )

        mock_repository.update_session_network_id.assert_not_awaited()

    async def test_no_network_plugin_error(
        self,
        launcher: SessionLauncher,
        mock_network_plugin_ctx: MagicMock,
        mock_repository: AsyncMock,
        session_for_start_multi_node: SessionDataForStart,
        image_config_default: dict[UUID, ImageConfigData],
    ) -> None:
        """SC-LA-013: Missing network plugin reports error.

        Given: Multi-node session with missing network plugin
        When: Start session
        Then: Error captured and reported
        """
        # Arrange - Remove the overlay plugin
        mock_network_plugin_ctx.plugins = {}

        session_ids = [session_for_start_multi_node.session_id]
        with RecorderContext.scope("test", entity_ids=session_ids):
            # Act - Should handle exception internally
            await launcher.start_sessions_for_handler(
                [session_for_start_multi_node],
                image_config_default,
            )

        # Assert - Error info should be updated
        mock_repository.update_session_error_info.assert_awaited()
