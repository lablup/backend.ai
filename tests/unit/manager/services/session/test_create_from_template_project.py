"""``SessionService.create_from_template`` finds the project by the ``project_id`` of the
request when it is given, and by the group name otherwise."""

from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.types import AccessKey, ClusterMode, SessionTypes
from ai.backend.manager.models.user.row import UserRole
from ai.backend.manager.services.session.actions.create_from_template import (
    CreateFromTemplateAction,
    CreateFromTemplateActionParams,
)
from ai.backend.manager.services.session.service import SessionService, SessionServiceArgs

_PROJECT_ID = ProjectID(uuid.uuid4())
_REQUESTED_PROJECT_ID = ProjectID(uuid.uuid4())


class _QueriedUserinfo(Exception):
    """Raised by the stubbed ``query_userinfo`` once the project to look up is known."""


@pytest.fixture
def session_repository() -> MagicMock:
    repository = MagicMock()
    repository.get_template_info_by_id = AsyncMock(
        return_value={
            "domain_name": None,
            "group_id": None,
            "template": {
                "metadata": {},
                "spec": {
                    "session_type": "interactive",
                    "kernel": {
                        "image": "python:latest",
                        "architecture": "x86_64",
                        "run": None,
                        "git": None,
                    },
                },
            },
        }
    )
    repository.query_userinfo = AsyncMock(side_effect=_QueriedUserinfo)
    return repository


@pytest.fixture
async def session_service(session_repository: MagicMock) -> SessionService:
    return SessionService(
        SessionServiceArgs(
            agent_registry=MagicMock(),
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


def _action(project_id: ProjectID | None = None) -> CreateFromTemplateAction:
    return CreateFromTemplateAction(
        project_id=_PROJECT_ID,
        params=CreateFromTemplateActionParams(
            template_id=uuid.uuid4(),
            session_name="from-template",
            image="python:latest",
            architecture="x86_64",
            session_type=SessionTypes.INTERACTIVE,
            group_name="my-project",
            domain_name="default",
            cluster_size=1,
            cluster_mode=ClusterMode.SINGLE_NODE,
            config={},
            tag="test",
            priority=10,
            is_preemptible=True,
            owner_access_key=AccessKey("AKOWNER"),
            enqueue_only=True,
            max_wait_seconds=0,
            starts_at=None,
            reuse_if_exists=False,
            startup_command=None,
            batch_timeout=None,
            bootstrap_script=None,
            dependencies=None,
            callback_url=None,
            project_id=project_id,
        ),
        user_id=uuid.uuid4(),
        user_role=UserRole.SUPERADMIN,
        sudo_session_enabled=False,
        requester_access_key=AccessKey("AKREQUESTER"),
        keypair_resource_policy={},
    )


class TestCreateFromTemplateProject:
    async def test_the_project_id_of_the_request_replaces_the_group(
        self, session_service: SessionService, session_repository: MagicMock
    ) -> None:
        with pytest.raises(_QueriedUserinfo):
            await session_service.create_from_template(_action(_REQUESTED_PROJECT_ID))

        requesting_project = session_repository.query_userinfo.call_args.args[6]
        assert requesting_project == _REQUESTED_PROJECT_ID
