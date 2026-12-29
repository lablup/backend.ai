"""``SessionService.enqueue_session`` with ``attach_network`` naming a network."""

from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.types import AccessKey, SessionId, SessionTypes
from ai.backend.manager.errors.common import ObjectNotFound
from ai.backend.manager.services.session.actions.enqueue_session import (
    EnqueueSessionAction,
    ResourceSlotEntry,
    SessionResourceSpec,
    SessionSchedulingSpec,
)
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs

_USER_ID = uuid.uuid4()
_PROJECT_ID = uuid.uuid4()
_NETWORK_ID = uuid.uuid4()


@pytest.fixture
def scheduler_repository() -> MagicMock:
    repository = MagicMock()
    repository.check_available_image = AsyncMock()
    repository.get_attached_network_ref = AsyncMock()
    return repository


@pytest.fixture
def scheduling_controller() -> MagicMock:
    controller = MagicMock()
    controller.enqueue_session_from_draft = AsyncMock(return_value=SessionId(uuid.uuid4()))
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
            user_repository=MagicMock(),
        )
    )


@pytest.fixture
def action() -> EnqueueSessionAction:
    return EnqueueSessionAction(
        session_name="attached",
        session_type=SessionTypes.INTERACTIVE,
        image_id=uuid.uuid4(),
        resource=SessionResourceSpec(
            entries=[ResourceSlotEntry(resource_type="cpu", quantity="1")],
            resource_group="default",
        ),
        scheduling=SessionSchedulingSpec(attach_network=_NETWORK_ID),
        user_id=_USER_ID,
        access_key=AccessKey("AKTEST"),
        domain_name="default",
        group_id=_PROJECT_ID,
    )


class TestEnqueueSessionNetwork:
    async def test_attaches_the_session_to_the_network(
        self,
        session_service: SessionService,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        await session_service.enqueue_session(action)

        draft = scheduling_controller.enqueue_session_from_draft.call_args.args[0]
        assert draft.network.network_id == str(_NETWORK_ID)

    async def test_refuses_a_network_that_does_not_exist(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        scheduler_repository.get_attached_network_ref.side_effect = ObjectNotFound(
            object_name="network"
        )

        with pytest.raises(ObjectNotFound):
            await session_service.enqueue_session(action)

        scheduling_controller.enqueue_session_from_draft.assert_not_called()
