"""``SessionService.get_container_logs`` for a kernel that has no container."""

from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.types import AccessKey, KernelId
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.errors.kernel import KernelNotReady
from ai.backend.manager.services.session.actions.get_container_logs import (
    GetContainerLogsAction,
)
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs


class TestGetContainerLogs:
    @pytest.fixture
    def main_kernel(self) -> MagicMock:
        kernel = MagicMock()
        kernel.id = KernelId(uuid.uuid4())
        kernel.status = KernelStatus.PREPARING
        kernel.container_id = None
        return kernel

    @pytest.fixture
    def session_repository(self, main_kernel: MagicMock) -> MagicMock:
        session = MagicMock()
        session.status = SessionStatus.CREATING
        session.main_kernel = main_kernel
        repository = MagicMock()
        repository.get_session_validated = AsyncMock(return_value=session)
        return repository

    @pytest.fixture
    def agent_registry(self) -> MagicMock:
        registry = MagicMock()
        registry.get_logs_from_agent = AsyncMock(return_value="log line\n")
        return registry

    @pytest.fixture
    async def session_service(
        self, session_repository: MagicMock, agent_registry: MagicMock
    ) -> SessionService:
        return SessionService(
            SessionServiceArgs(
                agent_registry=agent_registry,
                event_fetcher=MagicMock(),
                background_task_manager=MagicMock(),
                event_hub=MagicMock(),
                error_monitor=MagicMock(),
                idle_checker_host=MagicMock(),
                session_repository=session_repository,
                scheduler_repository=MagicMock(),
                scheduling_controller=MagicMock(),
                appproxy_client_pool=MagicMock(),
                user_repository=MagicMock(),
            )
        )

    @pytest.fixture
    def action(self) -> GetContainerLogsAction:
        return GetContainerLogsAction(
            session_id=SessionID(uuid.uuid4()),
            session_name="creating",
            owner_access_key=AccessKey("AKOWNER"),
            kernel_id=None,
        )

    async def test_a_kernel_without_a_container_is_rejected_without_asking_the_agent(
        self,
        session_service: SessionService,
        agent_registry: MagicMock,
        action: GetContainerLogsAction,
    ) -> None:
        with pytest.raises(KernelNotReady):
            await session_service.get_container_logs(action)

        agent_registry.get_logs_from_agent.assert_not_called()

    async def test_a_kernel_with_a_container_returns_the_agent_logs(
        self,
        session_service: SessionService,
        main_kernel: MagicMock,
        action: GetContainerLogsAction,
    ) -> None:
        main_kernel.container_id = "c0ffee"

        result = await session_service.get_container_logs(action)

        assert result.result["result"]["logs"] == "log line\n"
