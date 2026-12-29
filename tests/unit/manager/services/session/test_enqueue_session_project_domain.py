"""``SessionService.enqueue_session`` records the domain of the ``project_id`` project."""

from __future__ import annotations

import uuid
from dataclasses import replace
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupID, ResourceGroupName
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.types import AccessKey, SessionTypes
from ai.backend.manager.models.user.row import UserRole
from ai.backend.manager.services.session.actions.enqueue_session import (
    EnqueueSessionAction,
    ResourceSlotEntry,
    SessionResourceSpec,
    SessionSchedulingSpec,
)
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs

_USER_ID = UserID(uuid.uuid4())
_PROJECT_ID = ProjectID(uuid.uuid4())
_FRONTEND_DOMAIN_ID = DomainID(uuid.uuid4())
_DEFAULT_DOMAIN_ID = DomainID(uuid.uuid4())
_PICKED_RESOURCE_GROUP_ID = ResourceGroupID(uuid.uuid4())


@pytest.fixture
def scheduler_repository() -> MagicMock:
    repository = MagicMock()
    repository.get_project_domain = AsyncMock(
        return_value=(_FRONTEND_DOMAIN_ID, DomainName("frontend"))
    )
    repository.pick_default_resource_group = AsyncMock(return_value=_PICKED_RESOURCE_GROUP_ID)
    repository.get_resource_group_name_by_id = AsyncMock(return_value=ResourceGroupName("default"))
    repository.check_available_image = AsyncMock()
    return repository


@pytest.fixture
def scheduling_controller() -> MagicMock:
    controller = MagicMock()
    controller.enqueue_session_from_draft = AsyncMock(return_value=SessionID(uuid.uuid4()))
    return controller


@pytest.fixture
async def session_service(
    scheduler_repository: MagicMock,
    scheduling_controller: MagicMock,
) -> SessionService:
    session_repository = MagicMock()
    session_repository.resolve_image_by_id = AsyncMock()
    session_repository.get_session_data_by_id = AsyncMock(return_value=MagicMock())
    return SessionService(
        SessionServiceArgs(
            agent_registry=MagicMock(),
            event_fetcher=MagicMock(),
            background_task_manager=MagicMock(),
            event_hub=MagicMock(),
            error_monitor=MagicMock(),
            idle_checker_host=MagicMock(),
            session_repository=session_repository,
            scheduler_repository=scheduler_repository,
            scheduling_controller=scheduling_controller,
            appproxy_client_pool=MagicMock(),
            user_repository=MagicMock(
                get_user_by_uuid=AsyncMock(return_value=MagicMock(sudo_session_enabled=False))
            ),
        )
    )


@pytest.fixture
def action() -> EnqueueSessionAction:
    return EnqueueSessionAction(
        project_id=_PROJECT_ID,
        session_name="project-domain",
        session_type=SessionTypes.INTERACTIVE,
        image_id=uuid.uuid4(),
        resource=SessionResourceSpec(
            entries=[ResourceSlotEntry(resource_type="cpu", quantity="1")],
        ),
        scheduling=SessionSchedulingSpec(),
        user_id=_USER_ID,
        user_role=UserRole.SUPERADMIN,
        access_key=AccessKey("AKREQUESTER"),
        domain_name="default",
    )


class TestEnqueueSessionProjectDomain:
    async def test_a_superadmin_session_takes_the_domain_of_the_project(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        await session_service.enqueue_session(action)

        scheduler_repository.get_project_domain.assert_awaited_once_with(_PROJECT_ID)
        scope = scheduling_controller.enqueue_session_from_draft.call_args.args[0].scope
        assert scope.domain_name == "frontend"
        assert scope.domain_id == _FRONTEND_DOMAIN_ID
        assert scope.project_id == _PROJECT_ID

    async def test_the_default_resource_group_is_picked_in_the_project_domain(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        await session_service.enqueue_session(action)

        scheduler_repository.pick_default_resource_group.assert_awaited_once_with(
            domain_id=_FRONTEND_DOMAIN_ID,
            project_id=_PROJECT_ID,
            user_id=_USER_ID,
        )
        scope = scheduling_controller.enqueue_session_from_draft.call_args.args[0].scope
        assert scope.resource_group_id == _PICKED_RESOURCE_GROUP_ID

    async def test_a_user_in_their_own_project_keeps_their_domain(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        scheduler_repository.get_project_domain.return_value = (
            _DEFAULT_DOMAIN_ID,
            DomainName("default"),
        )

        await session_service.enqueue_session(replace(action, user_role=UserRole.USER))

        scope = scheduling_controller.enqueue_session_from_draft.call_args.args[0].scope
        assert scope.domain_name == "default"
        assert scope.domain_id == _DEFAULT_DOMAIN_ID
        scheduler_repository.pick_default_resource_group.assert_awaited_once_with(
            domain_id=_DEFAULT_DOMAIN_ID,
            project_id=_PROJECT_ID,
            user_id=_USER_ID,
        )
