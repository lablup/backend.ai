"""``SessionService.enqueue_session`` with ``owner_id`` naming another user."""

from __future__ import annotations

import uuid
from dataclasses import dataclass, replace
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupID, ResourceGroupName
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.types import AccessKey, SessionTypes
from ai.backend.manager.data.user.types import UserData
from ai.backend.manager.errors.auth import InsufficientPrivilege
from ai.backend.manager.models.user.row import UserRole
from ai.backend.manager.services.session.actions.enqueue_session import (
    EnqueueSessionAction,
    ResourceSlotEntry,
    SessionResourceSpec,
    SessionSchedulingSpec,
)
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs

_REQUESTER_ID = UserID(uuid.uuid4())
_OWNER_ID = UserID(uuid.uuid4())
_OWNER_ACCESS_KEY = AccessKey("AKOWNER")
_PROJECT_ID = ProjectID(uuid.uuid4())


def _user(
    user_id: UserID, role: UserRole, domain_name: str, *, sudo_session_enabled: bool = False
) -> UserData:
    return UserData(
        id=user_id,
        uuid=user_id,
        username="owner",
        email="owner@example.com",
        need_password_change=False,
        full_name=None,
        description=None,
        is_active=True,
        status="active",
        status_info=None,
        created_at=None,
        modified_at=None,
        domain_name=domain_name,
        domain_id=DomainID(uuid.uuid4()),
        role=role,
        resource_policy="default",
        allowed_client_ip=None,
        totp_activated=False,
        totp_activated_at=None,
        sudo_session_enabled=sudo_session_enabled,
        container_uid=None,
        container_main_gid=None,
        container_gids=None,
    )


@pytest.fixture
def user_repository() -> MagicMock:
    repository = MagicMock()
    repository.get_user_by_uuid = AsyncMock(return_value=_user(_OWNER_ID, UserRole.USER, "default"))
    repository.default_access_key = AsyncMock(return_value=_OWNER_ACCESS_KEY)
    return repository


@pytest.fixture
def scheduling_controller() -> MagicMock:
    controller = MagicMock()
    controller.enqueue_session_from_draft = AsyncMock(return_value=SessionID(uuid.uuid4()))
    return controller


@pytest.fixture
def scheduler_repository() -> MagicMock:
    repository = MagicMock()
    repository.get_project_domain = AsyncMock(
        return_value=(DomainID(uuid.uuid4()), DomainName("default"))
    )
    repository.get_resource_group_name_by_id = AsyncMock(return_value=ResourceGroupName("default"))
    repository.check_available_image = AsyncMock()
    return repository


@pytest.fixture
async def session_service(
    user_repository: MagicMock,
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
            user_repository=user_repository,
        )
    )


@pytest.fixture
def action() -> EnqueueSessionAction:
    return EnqueueSessionAction(
        project_id=_PROJECT_ID,
        session_name="delegated",
        session_type=SessionTypes.INTERACTIVE,
        image_id=uuid.uuid4(),
        resource=SessionResourceSpec(
            entries=[ResourceSlotEntry(resource_type="cpu", quantity="1")],
            resource_group_id=ResourceGroupID(uuid.uuid4()),
        ),
        scheduling=SessionSchedulingSpec(),
        user_id=_REQUESTER_ID,
        user_role=UserRole.USER,
        access_key=AccessKey("AKREQUESTER"),
        domain_name="default",
        owner_id=_OWNER_ID,
    )


class TestEnqueueSessionDelegation:
    async def test_a_superadmin_enqueues_as_the_owner(
        self,
        session_service: SessionService,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        await session_service.enqueue_session(
            replace(action, user_role=UserRole.SUPERADMIN, domain_name="other")
        )

        draft = scheduling_controller.enqueue_session_from_draft.call_args.args[0]
        assert draft.resource_spec.identity.user_uuid == _OWNER_ID
        assert draft.resource_spec.identity.access_key == _OWNER_ACCESS_KEY

    async def test_a_delegated_session_takes_the_domain_of_the_project_not_the_owner(
        self,
        session_service: SessionService,
        scheduler_repository: MagicMock,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        project_domain_id = DomainID(uuid.uuid4())
        scheduler_repository.get_project_domain.return_value = (
            project_domain_id,
            DomainName("frontend"),
        )

        await session_service.enqueue_session(replace(action, user_role=UserRole.SUPERADMIN))

        scope = scheduling_controller.enqueue_session_from_draft.call_args.args[0].scope
        assert scope.domain_name == "frontend"
        assert scope.domain_id == project_domain_id

    async def test_a_domain_admin_enqueues_for_a_user_of_the_same_domain(
        self,
        session_service: SessionService,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        await session_service.enqueue_session(replace(action, user_role=UserRole.ADMIN))

        draft = scheduling_controller.enqueue_session_from_draft.call_args.args[0]
        assert draft.resource_spec.identity.user_uuid == _OWNER_ID

    async def test_a_domain_admin_is_refused_a_user_of_another_domain(
        self,
        session_service: SessionService,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        with pytest.raises(InsufficientPrivilege):
            await session_service.enqueue_session(
                replace(action, user_role=UserRole.ADMIN, domain_name="other")
            )

        scheduling_controller.enqueue_session_from_draft.assert_not_called()

    async def test_a_domain_admin_is_refused_a_superadmin_owner(
        self,
        session_service: SessionService,
        user_repository: MagicMock,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        user_repository.get_user_by_uuid.return_value = _user(
            _OWNER_ID, UserRole.SUPERADMIN, "default"
        )

        with pytest.raises(InsufficientPrivilege):
            await session_service.enqueue_session(replace(action, user_role=UserRole.ADMIN))

        scheduling_controller.enqueue_session_from_draft.assert_not_called()

    async def test_a_user_is_refused_another_owner(
        self,
        session_service: SessionService,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        with pytest.raises(InsufficientPrivilege):
            await session_service.enqueue_session(action)

        scheduling_controller.enqueue_session_from_draft.assert_not_called()

    async def test_a_user_naming_themselves_is_not_checked(
        self,
        session_service: SessionService,
        user_repository: MagicMock,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
    ) -> None:
        user_repository.get_user_by_uuid.return_value = _user(
            _REQUESTER_ID, UserRole.USER, "default"
        )

        await session_service.enqueue_session(replace(action, owner_id=_REQUESTER_ID))

        draft = scheduling_controller.enqueue_session_from_draft.call_args.args[0]
        assert draft.resource_spec.identity.user_uuid == _REQUESTER_ID


@dataclass(frozen=True)
class _SudoSessionCase:
    owner_id: UserID | None
    sudo_session_enabled: bool


class TestEnqueueSessionSudo:
    @pytest.fixture
    def user_repository(self) -> MagicMock:
        """Only the requester may create sudo sessions."""
        users = {
            _REQUESTER_ID: _user(
                _REQUESTER_ID, UserRole.SUPERADMIN, "default", sudo_session_enabled=True
            ),
            _OWNER_ID: _user(_OWNER_ID, UserRole.USER, "default", sudo_session_enabled=False),
        }
        repository = MagicMock()
        repository.get_user_by_uuid = AsyncMock(side_effect=users.__getitem__)
        repository.default_access_key = AsyncMock(return_value=_OWNER_ACCESS_KEY)
        return repository

    @pytest.mark.parametrize(
        "case",
        [
            _SudoSessionCase(owner_id=None, sudo_session_enabled=True),
            _SudoSessionCase(owner_id=_OWNER_ID, sudo_session_enabled=False),
        ],
        ids=["own-session", "delegated-session"],
    )
    async def test_follows_the_sudo_setting_of_the_session_owner(
        self,
        session_service: SessionService,
        scheduling_controller: MagicMock,
        action: EnqueueSessionAction,
        case: _SudoSessionCase,
    ) -> None:
        await session_service.enqueue_session(
            replace(action, user_role=UserRole.SUPERADMIN, owner_id=case.owner_id)
        )

        draft = scheduling_controller.enqueue_session_from_draft.call_args.args[0]
        assert (
            draft.resource_spec.internal_data_extras.sudo_session_enabled
            == case.sudo_session_enabled
        )
