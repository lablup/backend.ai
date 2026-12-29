"""``SessionService.download_file`` and ``download_files`` for a kernel that has no container."""

from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.types import AccessKey, KernelId
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SessionStatus
from ai.backend.manager.errors.kernel import KernelNotReady
from ai.backend.manager.services.session.actions.download_file import DownloadFileAction
from ai.backend.manager.services.session.actions.download_files import DownloadFilesAction
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs


@pytest.fixture
def main_kernel() -> MagicMock:
    kernel = MagicMock()
    kernel.id = KernelId(uuid.uuid4())
    kernel.status = KernelStatus.PENDING
    kernel.agent = None
    kernel.container_id = None
    return kernel


@pytest.fixture
def session_repository(main_kernel: MagicMock) -> MagicMock:
    session = MagicMock()
    session.status = SessionStatus.PENDING
    session.main_kernel = main_kernel
    repository = MagicMock()
    repository.get_session_validated = AsyncMock(return_value=session)
    return repository


@pytest.fixture
def agent_registry() -> MagicMock:
    registry = MagicMock()
    registry.download_single = AsyncMock(return_value=b"content")
    registry.download_file = AsyncMock(return_value=b"tar")
    return registry


@pytest.fixture
async def session_service(
    session_repository: MagicMock, agent_registry: MagicMock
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
def container_started(main_kernel: MagicMock) -> None:
    main_kernel.agent = "i-agent"
    main_kernel.container_id = "c0ffee"


class TestDownloadFile:
    @pytest.fixture
    def action(self) -> DownloadFileAction:
        return DownloadFileAction(
            session_id=SessionID(uuid.uuid4()),
            user_id=uuid.uuid4(),
            session_name="pending",
            file="/home/work/a.txt",
            owner_access_key=AccessKey("AKOWNER"),
        )

    async def test_a_kernel_without_a_container_is_rejected_without_asking_the_agent(
        self,
        session_service: SessionService,
        agent_registry: MagicMock,
        action: DownloadFileAction,
    ) -> None:
        with pytest.raises(KernelNotReady):
            await session_service.download_file(action)

        agent_registry.download_single.assert_not_called()

    @pytest.mark.usefixtures("container_started")
    async def test_a_kernel_with_a_container_returns_the_file(
        self,
        session_service: SessionService,
        action: DownloadFileAction,
    ) -> None:
        result = await session_service.download_file(action)

        assert result.bytes == b"content"


class TestDownloadFiles:
    @pytest.fixture
    def action(self) -> DownloadFilesAction:
        return DownloadFilesAction(
            session_id=SessionID(uuid.uuid4()),
            user_id=uuid.uuid4(),
            session_name="pending",
            files=["/home/work/a.txt"],
            owner_access_key=AccessKey("AKOWNER"),
        )

    async def test_a_kernel_without_a_container_is_rejected_without_asking_the_agent(
        self,
        session_service: SessionService,
        agent_registry: MagicMock,
        action: DownloadFilesAction,
    ) -> None:
        with pytest.raises(KernelNotReady):
            await session_service.download_files(action)

        agent_registry.download_file.assert_not_called()

    @pytest.mark.usefixtures("container_started")
    async def test_a_kernel_with_a_container_returns_the_files(
        self,
        session_service: SessionService,
        action: DownloadFilesAction,
    ) -> None:
        result = await session_service.download_files(action)

        assert len(result.result) == len(action.files)
