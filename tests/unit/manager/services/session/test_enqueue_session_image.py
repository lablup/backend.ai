"""``SessionService.enqueue_session`` checking that the domain may use the image."""

from __future__ import annotations

import uuid
from dataclasses import replace
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupID, ResourceGroupName
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.types import AccessKey, SessionTypes
from ai.backend.manager.errors.image import ImageNotFound
from ai.backend.manager.models.user.row import UserRole
from ai.backend.manager.services.session.actions.enqueue_session import (
    EnqueueSessionAction,
    ResourceSlotEntry,
    SessionResourceSpec,
    SessionSchedulingSpec,
)
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs

_USER_ID = UserID(uuid.uuid4())
_OWNER_ID = UserID(uuid.uuid4())
_PROJECT_ID = ProjectID(uuid.uuid4())
_IMAGE_ID = uuid.uuid4()


@pytest.fixture
def scheduler_repository() -> MagicMock:
    repository = MagicMock()
    repository.get_project_domain = AsyncMock(
        return_value=(DomainID(uuid.uuid4()), DomainName("project-domain"))
    )
    repository.get_resource_group_name_by_id = AsyncMock(return_value=ResourceGroupName("default"))
    repository.check_available_image = AsyncMock()
    return repository


@pytest.fixture
def user_repository() -> MagicMock:
    owner = MagicMock(id=_OWNER_ID, role=UserRole.USER, domain_name="owner-domain")
    repository = MagicMock()
    repository.get_user_by_uuid = AsyncMock(return_value=owner)
    repository.default_access_key = AsyncMock(return_value=AccessKey("AKOWNER"))
    return repository


@pytest.fixture
def scheduling_controller() -> MagicMock:
    controller = MagicMock()
    controller.enqueue_session_from_draft = AsyncMock(return_value=SessionID(uuid.uuid4()))
    return controller


@pytest.fixture
async def session_service(
    scheduler_repository: MagicMock,
    user_repository: MagicMock,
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
            user_repository=user_repository,
        )
    )


@pytest.fixture
def action() -> EnqueueSessionAction:
    return EnqueueSessionAction(
        project_id=_PROJECT_ID,
        session_name="image-check",
        session_type=SessionTypes.INTERACTIVE,
        image_id=_IMAGE_ID,
        resource=SessionResourceSpec(
            entries=[ResourceSlotEntry(resource_type="cpu", quantity="1")],
            resource_group_id=ResourceGroupID(uuid.uuid4()),
        ),
        scheduling=SessionSchedulingSpec(),
        user_id=_USER_ID,
        access_key=AccessKey("AKTEST"),
        domain_name="default",
    )


class TestEnqueueSessionImage:
    async def test_checks_the_image_against_the_projects_domain(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        await session_service.enqueue_session(
            replace(action, user_role=UserRole.SUPERADMIN, owner_id=_OWNER_ID)
        )

        scheduler_repository.check_available_image.assert_awaited_once_with(
            ImageID(_IMAGE_ID), DomainName("project-domain"), _OWNER_ID
        )

    async def test_refuses_an_image_the_domain_may_not_use(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        scheduler_repository.check_available_image.side_effect = ImageNotFound

        with pytest.raises(ImageNotFound):
            await session_service.enqueue_session(action)

        scheduling_controller.enqueue_session_from_draft.assert_not_called()
