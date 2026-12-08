"""``SessionService.enqueue_session`` checking that the domain may use the image."""

from __future__ import annotations

import uuid
from dataclasses import replace
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.identifier.image import ImageID
from ai.backend.common.types import AccessKey, SessionId, SessionTypes
from ai.backend.manager.errors.image import ImageNotFound
from ai.backend.manager.models.user.row import UserRole
from ai.backend.manager.services.session.actions.enqueue_session import (
    EnqueueSessionAction,
    ResourceSlotEntry,
    SessionResourceSpec,
    SessionSchedulingSpec,
)
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs

_USER_ID = uuid.uuid4()
_OWNER_ID = uuid.uuid4()
_PROJECT_ID = uuid.uuid4()
_IMAGE_ID = uuid.uuid4()


@pytest.fixture
def scheduler_repository() -> MagicMock:
    repository = MagicMock()
    repository.check_available_image = AsyncMock()
    return repository


@pytest.fixture
def user_repository() -> MagicMock:
    owner = MagicMock(
        id=_OWNER_ID,
        role=UserRole.USER,
        domain_name="owner-domain",
        main_access_key="AKOWNER",
    )
    repository = MagicMock()
    repository.get_user_by_uuid = AsyncMock(return_value=owner)
    return repository


@pytest.fixture
def scheduling_controller() -> MagicMock:
    controller = MagicMock()
    controller.enqueue_session_from_draft = AsyncMock(return_value=SessionId(uuid.uuid4()))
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
        session_name="image-check",
        session_type=SessionTypes.INTERACTIVE,
        image_id=_IMAGE_ID,
        resource=SessionResourceSpec(
            entries=[ResourceSlotEntry(resource_type="cpu", quantity="1")],
            resource_group="default",
        ),
        scheduling=SessionSchedulingSpec(),
        user_id=_USER_ID,
        access_key=AccessKey("AKTEST"),
        domain_name="default",
        group_id=_PROJECT_ID,
    )


class TestEnqueueSessionImage:
    async def test_checks_the_image_against_the_callers_domain(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        await session_service.enqueue_session(action)

        scheduler_repository.check_available_image.assert_awaited_once_with(
            ImageID(_IMAGE_ID), "default", _USER_ID
        )

    async def test_checks_the_image_against_the_delegated_owners_domain(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        await session_service.enqueue_session(
            replace(action, user_role=UserRole.SUPERADMIN, owner_id=_OWNER_ID)
        )

        scheduler_repository.check_available_image.assert_awaited_once_with(
            ImageID(_IMAGE_ID), "owner-domain", _OWNER_ID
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
