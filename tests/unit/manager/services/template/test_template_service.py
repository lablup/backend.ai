"""
Tests for TemplateService functionality.
Tests the service layer with mocked repository operations.
"""

from __future__ import annotations

import json
import uuid
from dataclasses import replace
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.domain import DomainName
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.session_template import SessionTemplateID
from ai.backend.common.data.entity.user import UserID
from ai.backend.manager.data.session_template.types import SessionTemplateOwnerData, TemplateType
from ai.backend.manager.errors.common import GenericForbidden
from ai.backend.manager.errors.resource import (
    DBOperationFailed,
    InvalidSessionTemplateOwner,
    ProjectNotFound,
    SessionTemplateNotFound,
)
from ai.backend.manager.errors.user import UserNotFound
from ai.backend.manager.exceptions import InvalidArgument
from ai.backend.manager.models.user.row import UserRole
from ai.backend.manager.repositories.template.repository import TemplateRepository
from ai.backend.manager.services.template.actions.create_cluster_template import (
    CreateClusterTemplateAction,
)
from ai.backend.manager.services.template.actions.create_task_template import (
    CreateTaskTemplateAction,
    TaskTemplateItemInput,
)
from ai.backend.manager.services.template.actions.delete_cluster_template import (
    DeleteClusterTemplateAction,
)
from ai.backend.manager.services.template.actions.delete_task_template import (
    DeleteTaskTemplateAction,
)
from ai.backend.manager.services.template.actions.get_cluster_template import (
    GetClusterTemplateAction,
)
from ai.backend.manager.services.template.actions.get_task_template import (
    GetTaskTemplateAction,
)
from ai.backend.manager.services.template.actions.global_list_task_templates import (
    GlobalListTaskTemplatesAction,
)
from ai.backend.manager.services.template.actions.list_cluster_templates import (
    ListClusterTemplatesAction,
)
from ai.backend.manager.services.template.actions.list_task_templates import (
    ListTaskTemplatesAction,
)
from ai.backend.manager.services.template.actions.update_cluster_template import (
    UpdateClusterTemplateAction,
)
from ai.backend.manager.services.template.actions.update_task_template import (
    UpdateTaskTemplateAction,
)
from ai.backend.manager.services.template.service import TemplateService

OWNER = SessionTemplateOwnerData(
    role=UserRole.USER,
    domain_name=DomainName("default"),
    is_domain_active=True,
    project_domain=DomainName("default"),
    is_project_member=True,
)


def _template_id(name: str) -> SessionTemplateID:
    """The same name always names the same template, so an assertion can restate it."""
    return SessionTemplateID(uuid.uuid5(uuid.NAMESPACE_OID, name))


def _make_valid_task_template(name: str = "my-task") -> dict[str, Any]:
    return {
        "api_version": "v1",
        "kind": "taskTemplate",
        "metadata": {"name": name},
        "spec": {
            "kernel": {
                "image": "cr.backend.ai/stable/python:3.9-ubuntu20.04",
            },
        },
    }


def _make_valid_cluster_template(
    name: str = "my-cluster",
    session_template_uuid: str | None = None,
) -> dict[str, Any]:
    st_uuid = session_template_uuid or uuid.uuid4().hex
    return {
        "api_version": "v1",
        "kind": "clusterTemplate",
        "mode": "multi-node",
        "metadata": {"name": name},
        "spec": {
            "nodes": [
                {
                    "role": "main",
                    "session_template": st_uuid,
                    "replicas": 1,
                },
                {
                    "role": "worker",
                    "session_template": st_uuid,
                    "replicas": 3,
                },
            ],
        },
    }


class TestCreateTaskTemplateAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    @pytest.fixture
    def base_action_kwargs(self) -> dict[str, Any]:
        return {
            "domain_name": "default",
            "requesting_project": ProjectID(uuid.uuid4()),
            "requester_uuid": uuid.uuid4(),
            "requester_access_key": "AKIAIOSFODNN7EXAMPLE",
            "requester_role": UserRole.USER,
            "requester_domain": "default",
            "owner_access_key": None,
        }

    async def test_valid_template_returns_id_and_owner(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        owner_uuid = uuid.uuid4()
        group_id = uuid.uuid4()
        mock_repo.resolve_owner = AsyncMock(return_value=(owner_uuid, group_id))
        mock_repo.create_task_templates = AsyncMock(
            return_value=[{"id": "abc123", "user": owner_uuid.hex}]
        )

        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=_make_valid_task_template())],
        )
        result = await service.create_task_template(action)

        assert len(result.created) == 1
        assert result.created[0].id == "abc123"
        assert result.created[0].user == owner_uuid.hex
        mock_repo.create_task_templates.assert_called_once()

    async def test_batch_creation_multiple_items(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        owner1 = UserID(uuid.uuid4())
        owner2 = UserID(uuid.uuid4())
        group1 = ProjectID(uuid.uuid4())
        group2 = ProjectID(uuid.uuid4())
        default_owner = uuid.uuid4()
        default_group = uuid.uuid4()
        mock_repo.resolve_owner = AsyncMock(return_value=(default_owner, default_group))
        mock_repo.get_template_owner = AsyncMock(return_value=OWNER)
        mock_repo.create_task_templates = AsyncMock(
            return_value=[
                {"id": "id1", "user": owner1.hex},
                {"id": "id2", "user": owner2.hex},
            ]
        )

        base_action_kwargs["requester_role"] = UserRole.ADMIN
        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[
                TaskTemplateItemInput(
                    template=_make_valid_task_template("t1"),
                    user_uuid=owner1,
                    group_id=group1,
                ),
                TaskTemplateItemInput(
                    template=_make_valid_task_template("t2"),
                    user_uuid=owner2,
                    group_id=group2,
                ),
            ],
        )
        result = await service.create_task_template(action)

        assert len(result.created) == 2
        call_args = mock_repo.create_task_templates.call_args
        items_arg = call_args[0][1]
        assert items_arg[0]["user_uuid"] == owner1
        assert items_arg[0]["group_id"] == group1
        assert items_arg[1]["user_uuid"] == owner2
        assert items_arg[1]["group_id"] == group2

    @pytest.mark.parametrize(
        ("requester_role", "owner", "error"),
        [
            pytest.param(UserRole.USER, OWNER, GenericForbidden, id="user-names-another-user"),
            pytest.param(
                UserRole.USER,
                replace(OWNER, role=UserRole.SUPERADMIN),
                GenericForbidden,
                id="user-names-a-superadmin",
            ),
            pytest.param(
                UserRole.ADMIN,
                replace(OWNER, role=UserRole.SUPERADMIN),
                GenericForbidden,
                id="admin-names-a-superadmin",
            ),
            pytest.param(
                UserRole.ADMIN,
                replace(OWNER, domain_name=DomainName("other")),
                GenericForbidden,
                id="admin-names-a-user-of-another-domain",
            ),
            pytest.param(
                UserRole.ADMIN,
                replace(OWNER, project_domain=DomainName("other")),
                GenericForbidden,
                id="project-of-another-domain",
            ),
            pytest.param(UserRole.ADMIN, None, UserNotFound, id="unknown-user"),
            pytest.param(
                UserRole.ADMIN,
                replace(OWNER, project_domain=None, is_project_member=False),
                ProjectNotFound,
                id="unknown-project",
            ),
            pytest.param(
                UserRole.ADMIN,
                replace(OWNER, is_project_member=False),
                InvalidSessionTemplateOwner,
                id="owner-not-in-the-project",
            ),
            pytest.param(
                UserRole.SUPERADMIN,
                replace(OWNER, domain_name=DomainName("other")),
                InvalidSessionTemplateOwner,
                id="superadmin-names-a-user-of-another-domain",
            ),
            pytest.param(
                UserRole.SUPERADMIN,
                replace(OWNER, is_domain_active=False),
                InvalidSessionTemplateOwner,
                id="owner-of-an-inactive-domain",
            ),
        ],
    )
    async def test_writes_nothing_when_the_named_owner_is_rejected(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
        requester_role: UserRole,
        owner: SessionTemplateOwnerData | None,
        error: type[Exception],
    ) -> None:
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))
        mock_repo.get_template_owner = AsyncMock(return_value=owner)

        base_action_kwargs["requester_role"] = requester_role
        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[
                TaskTemplateItemInput(template=_make_valid_task_template("t1")),
                TaskTemplateItemInput(
                    template=_make_valid_task_template("t2"), user_uuid=UserID(uuid.uuid4())
                ),
            ],
        )
        with pytest.raises(error):
            await service.create_task_template(action)

        mock_repo.create_task_templates.assert_not_called()

    @pytest.mark.parametrize(
        ("requester_role", "owner"),
        [
            pytest.param(
                UserRole.ADMIN,
                replace(OWNER, role=UserRole.ADMIN, is_project_member=False),
                id="domain-admin-not-in-the-project",
            ),
            pytest.param(
                UserRole.SUPERADMIN,
                replace(
                    OWNER,
                    role=UserRole.SUPERADMIN,
                    domain_name=DomainName("other"),
                    is_project_member=False,
                ),
                id="superadmin-of-another-domain",
            ),
        ],
    )
    async def test_an_admin_owner_needs_no_project_membership(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
        requester_role: UserRole,
        owner: SessionTemplateOwnerData,
    ) -> None:
        owner_id = UserID(uuid.uuid4())
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))
        mock_repo.get_template_owner = AsyncMock(return_value=owner)
        mock_repo.create_task_templates = AsyncMock(
            return_value=[{"id": uuid.uuid4().hex, "user": owner_id.hex}]
        )

        base_action_kwargs["requester_role"] = requester_role
        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=_make_valid_task_template(), user_uuid=owner_id)],
        )
        await service.create_task_template(action)

        written = mock_repo.create_task_templates.call_args[0][1]
        assert [item["user_uuid"] for item in written] == [owner_id]

    def test_scope_targets_hold_every_named_project(
        self,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        """The permission check covers the project a template is created in."""
        item_project = ProjectID(uuid.uuid4())
        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[
                TaskTemplateItemInput(template=_make_valid_task_template()),
                TaskTemplateItemInput(template=_make_valid_task_template(), group_id=item_project),
                TaskTemplateItemInput(template=_make_valid_task_template(), group_id=item_project),
            ],
        )

        assert action.scope_targets() == (base_action_kwargs["requesting_project"], item_project)

    async def test_invalid_kind_raises_error(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))

        bad_template = _make_valid_task_template()
        bad_template["kind"] = "invalid_kind"

        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=bad_template)],
        )
        with pytest.raises(Exception):
            await service.create_task_template(action)

    async def test_reserved_vfolder_mount_raises_invalid_argument(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))

        template = _make_valid_task_template()
        template["spec"]["mounts"] = {"my-vfolder": "/home/work/.ssh"}

        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=template)],
        )
        with pytest.raises(InvalidArgument, match="reserved"):
            await service.create_task_template(action)

    async def test_owner_access_key_override(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        override_owner = uuid.uuid4()
        override_group = uuid.uuid4()
        mock_repo.resolve_owner = AsyncMock(return_value=(override_owner, override_group))
        mock_repo.create_task_templates = AsyncMock(
            return_value=[{"id": "x", "user": override_owner.hex}]
        )

        base_action_kwargs["owner_access_key"] = "OVERRIDE_KEY"
        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=_make_valid_task_template())],
        )
        result = await service.create_task_template(action)

        mock_repo.resolve_owner.assert_called_once()
        call_kwargs = mock_repo.resolve_owner.call_args
        assert call_kwargs[1]["owner_access_key"] == "OVERRIDE_KEY"
        assert result.created[0].user == override_owner.hex

    async def test_name_from_metadata_when_not_provided(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))
        mock_repo.create_task_templates = AsyncMock(return_value=[{"id": "x", "user": "u"}])

        action = CreateTaskTemplateAction(
            **base_action_kwargs,
            items=[
                TaskTemplateItemInput(template=_make_valid_task_template("from-meta"), name=None)
            ],
        )
        await service.create_task_template(action)

        items_arg = mock_repo.create_task_templates.call_args[0][1]
        assert items_arg[0]["name"] == "from-meta"


class TestGetTaskTemplateAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    async def test_returns_full_data(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        user_uuid = uuid.uuid4()
        group_id = uuid.uuid4()
        template_data = _make_valid_task_template()
        mock_repo.get_task_template = AsyncMock(
            return_value={
                "template": template_data,
                "name": "test-template",
                "user_uuid": user_uuid,
                "group_id": group_id,
            }
        )

        action = GetTaskTemplateAction(template_id=_template_id("tmpl-123"))
        result = await service.get_task_template(action)

        assert result.template == template_data
        assert result.name == "test-template"
        assert result.user_uuid == user_uuid
        assert result.group_id == group_id

    async def test_json_string_template_parsed(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        template_data = _make_valid_task_template()
        mock_repo.get_task_template = AsyncMock(
            return_value={
                "template": json.dumps(template_data),
                "name": "test",
                "user_uuid": uuid.uuid4(),
                "group_id": uuid.uuid4(),
            }
        )

        action = GetTaskTemplateAction(template_id=_template_id("tmpl-123"))
        result = await service.get_task_template(action)

        assert isinstance(result.template, dict)
        assert result.template["kind"] == "taskTemplate"

    async def test_nonexistent_id_raises_not_found(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.get_task_template = AsyncMock(return_value=None)

        action = GetTaskTemplateAction(template_id=_template_id("nonexistent"))
        with pytest.raises(SessionTemplateNotFound):
            await service.get_task_template(action)


class TestListTaskTemplatesAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    async def test_returns_only_the_accessible_templates(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        user_uuid = uuid.uuid4()
        entries = [{"name": "my-task"}]
        mock_repo.list_accessible_templates = AsyncMock(return_value=entries)

        action = ListTaskTemplatesAction(
            user_uuid=UserID(user_uuid),
            user_role=UserRole.USER,
            domain_name="default",
        )
        result = await service.list_task_templates(action)

        assert result.entries == entries
        mock_repo.list_accessible_templates.assert_called_once_with(
            TemplateType.TASK,
            user_uuid,
            UserRole.USER,
            "default",
            allowed_types=["user", "group"],
        )


class TestGlobalListTaskTemplatesAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    async def test_returns_every_template(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        requester_id = UserID(uuid.uuid4())
        entries = [{"name": "t1"}, {"name": "t2"}]
        mock_repo.list_task_templates = AsyncMock(return_value=entries)

        result = await service.global_list_task_templates(
            GlobalListTaskTemplatesAction(requester_id=requester_id)
        )

        assert result.entries == entries
        mock_repo.list_task_templates.assert_called_once_with(requester_id)


class TestUpdateTaskTemplateAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    @pytest.fixture
    def base_action_kwargs(self) -> dict[str, Any]:
        return {
            "template_id": _template_id("tmpl-existing"),
            "domain_name": "default",
            "requesting_project": ProjectID(uuid.uuid4()),
            "requester_uuid": uuid.uuid4(),
            "requester_access_key": "AKIAIOSFODNN7EXAMPLE",
            "requester_role": UserRole.USER,
            "requester_domain": "default",
            "owner_access_key": None,
        }

    async def test_successful_update(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.task_template_exists = AsyncMock(return_value=True)
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))
        mock_repo.update_task_template = AsyncMock(return_value=1)

        action = UpdateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=_make_valid_task_template("updated"))],
        )
        result = await service.update_task_template(action)

        assert result is not None
        mock_repo.update_task_template.assert_called_once()

    async def test_nonexistent_raises_not_found(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.task_template_exists = AsyncMock(return_value=False)

        action = UpdateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=_make_valid_task_template())],
        )
        with pytest.raises(SessionTemplateNotFound):
            await service.update_task_template(action)

    async def test_invalid_template_raises_error(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.task_template_exists = AsyncMock(return_value=True)
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))

        bad_template = _make_valid_task_template()
        bad_template["kind"] = "wrong_kind"

        action = UpdateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=bad_template)],
        )
        with pytest.raises(Exception):
            await service.update_task_template(action)

    async def test_rowcount_not_one_raises_db_operation_failed(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.task_template_exists = AsyncMock(return_value=True)
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))
        mock_repo.update_task_template = AsyncMock(return_value=0)

        action = UpdateTaskTemplateAction(
            **base_action_kwargs,
            items=[TaskTemplateItemInput(template=_make_valid_task_template())],
        )
        with pytest.raises(DBOperationFailed):
            await service.update_task_template(action)


class TestDeleteTaskTemplateAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    async def test_soft_delete_success(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.task_template_exists = AsyncMock(return_value=True)
        mock_repo.soft_delete_template = AsyncMock(return_value=1)

        action = DeleteTaskTemplateAction(template_id=_template_id("tmpl-to-delete"))
        result = await service.delete_task_template(action)

        assert result is not None
        mock_repo.soft_delete_template.assert_called_once_with(
            str(_template_id("tmpl-to-delete")), TemplateType.TASK
        )

    async def test_nonexistent_raises_not_found(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.task_template_exists = AsyncMock(return_value=False)

        action = DeleteTaskTemplateAction(template_id=_template_id("nonexistent"))
        with pytest.raises(SessionTemplateNotFound):
            await service.delete_task_template(action)

    async def test_rowcount_not_one_raises_db_operation_failed(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.task_template_exists = AsyncMock(return_value=True)
        mock_repo.soft_delete_template = AsyncMock(return_value=0)

        action = DeleteTaskTemplateAction(template_id=_template_id("tmpl-x"))
        with pytest.raises(DBOperationFailed):
            await service.delete_task_template(action)


class TestCreateClusterTemplateAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    @pytest.fixture
    def base_action_kwargs(self) -> dict[str, Any]:
        return {
            "domain_name": "default",
            "requesting_project": ProjectID(uuid.uuid4()),
            "requester_uuid": uuid.uuid4(),
            "requester_access_key": "AKIAIOSFODNN7EXAMPLE",
            "requester_role": UserRole.USER,
            "requester_domain": "default",
            "owner_access_key": None,
        }

    async def test_valid_cluster_returns_id_and_owner_hex(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        owner_uuid = uuid.uuid4()
        group_id = uuid.uuid4()
        mock_repo.resolve_owner = AsyncMock(return_value=(owner_uuid, group_id))
        mock_repo.create_cluster_template = AsyncMock(return_value="cluster-tmpl-id")

        action = CreateClusterTemplateAction(
            **base_action_kwargs,
            template_data=_make_valid_cluster_template(),
        )
        result = await service.create_cluster_template(action)

        assert result.id == "cluster-tmpl-id"
        assert result.user == owner_uuid.hex

    async def test_no_master_node_raises_invalid_argument(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))

        template = _make_valid_cluster_template()
        template["spec"]["nodes"] = [
            {"role": "worker", "session_template": uuid.uuid4().hex, "replicas": 2},
        ]

        action = CreateClusterTemplateAction(
            **base_action_kwargs,
            template_data=template,
        )
        with pytest.raises(InvalidArgument, match="main"):
            await service.create_cluster_template(action)

    async def test_master_replicas_not_one_raises_invalid_argument(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))

        template = _make_valid_cluster_template()
        template["spec"]["nodes"][0]["replicas"] = 2

        action = CreateClusterTemplateAction(
            **base_action_kwargs,
            template_data=template,
        )
        with pytest.raises(InvalidArgument, match="main"):
            await service.create_cluster_template(action)

    async def test_invalid_kind_raises_error(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
        base_action_kwargs: dict[str, Any],
    ) -> None:
        mock_repo.resolve_owner = AsyncMock(return_value=(uuid.uuid4(), uuid.uuid4()))

        template = _make_valid_cluster_template()
        template["kind"] = "wrongKind"

        action = CreateClusterTemplateAction(
            **base_action_kwargs,
            template_data=template,
        )
        with pytest.raises(Exception):
            await service.create_cluster_template(action)


class TestGetClusterTemplateAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    async def test_returns_full_specification(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        template_data = {"spec": {"nodes": []}, "metadata": {"name": "test"}}
        mock_repo.get_cluster_template = AsyncMock(return_value=template_data)

        action = GetClusterTemplateAction(template_id=_template_id("cluster-1"))
        result = await service.get_cluster_template(action)

        assert result.template == template_data

    async def test_nonexistent_raises_not_found(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.get_cluster_template = AsyncMock(return_value=None)

        action = GetClusterTemplateAction(template_id=_template_id("nonexistent"))
        with pytest.raises(SessionTemplateNotFound):
            await service.get_cluster_template(action)


class TestListClusterTemplatesAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    async def test_superadmin_list_all_returns_domain_wide(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        user_uuid = uuid.uuid4()
        entries = [{"name": "cluster-1"}, {"name": "cluster-2"}]
        mock_repo.list_cluster_templates_all = AsyncMock(return_value=entries)

        action = ListClusterTemplatesAction(
            user_uuid=UserID(user_uuid),
            user_role=UserRole.SUPERADMIN,
            domain_name="default",
            is_superadmin=True,
            list_all=True,
            group_id_filter=None,
        )
        result = await service.list_cluster_templates(action)

        assert len(result.entries) == 2
        mock_repo.list_cluster_templates_all.assert_called_once_with(user_uuid)

    async def test_regular_user_returns_accessible_only(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        user_uuid = uuid.uuid4()
        entries = [{"name": "my-cluster"}]
        mock_repo.list_accessible_templates = AsyncMock(return_value=entries)

        action = ListClusterTemplatesAction(
            user_uuid=UserID(user_uuid),
            user_role=UserRole.USER,
            domain_name="default",
            is_superadmin=False,
            list_all=False,
            group_id_filter=None,
        )
        result = await service.list_cluster_templates(action)

        assert len(result.entries) == 1
        mock_repo.list_accessible_templates.assert_called_once_with(
            TemplateType.CLUSTER,
            user_uuid,
            UserRole.USER,
            "default",
            allowed_types=["user", "group"],
            group_id_filter=None,
        )

    async def test_group_id_filter_works(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        user_uuid = uuid.uuid4()
        group_id = uuid.uuid4()
        mock_repo.list_accessible_templates = AsyncMock(return_value=[])

        action = ListClusterTemplatesAction(
            user_uuid=UserID(user_uuid),
            user_role=UserRole.USER,
            domain_name="default",
            is_superadmin=False,
            list_all=False,
            group_id_filter=group_id,
        )
        await service.list_cluster_templates(action)

        mock_repo.list_accessible_templates.assert_called_once_with(
            TemplateType.CLUSTER,
            user_uuid,
            UserRole.USER,
            "default",
            allowed_types=["user", "group"],
            group_id_filter=group_id,
        )


class TestUpdateClusterTemplateAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    async def test_valid_update(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.cluster_template_exists = AsyncMock(return_value=True)
        mock_repo.update_cluster_template = AsyncMock(return_value=1)

        action = UpdateClusterTemplateAction(
            template_id=_template_id("cluster-1"),
            template_data=_make_valid_cluster_template("updated-cluster"),
        )
        result = await service.update_cluster_template(action)

        assert result is not None
        mock_repo.update_cluster_template.assert_called_once()

    async def test_nonexistent_raises_not_found(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.cluster_template_exists = AsyncMock(return_value=False)

        action = UpdateClusterTemplateAction(
            template_id=_template_id("nonexistent"),
            template_data=_make_valid_cluster_template(),
        )
        with pytest.raises(SessionTemplateNotFound):
            await service.update_cluster_template(action)

    async def test_no_master_node_raises_invalid_argument(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.cluster_template_exists = AsyncMock(return_value=True)

        template = _make_valid_cluster_template()
        template["spec"]["nodes"] = [
            {"role": "worker", "session_template": uuid.uuid4().hex, "replicas": 2},
        ]

        action = UpdateClusterTemplateAction(
            template_id=_template_id("cluster-1"),
            template_data=template,
        )
        with pytest.raises(InvalidArgument, match="main"):
            await service.update_cluster_template(action)

    async def test_rowcount_not_one_raises_db_operation_failed(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.cluster_template_exists = AsyncMock(return_value=True)
        mock_repo.update_cluster_template = AsyncMock(return_value=0)

        action = UpdateClusterTemplateAction(
            template_id=_template_id("cluster-1"),
            template_data=_make_valid_cluster_template(),
        )
        with pytest.raises(DBOperationFailed):
            await service.update_cluster_template(action)


class TestDeleteClusterTemplateAction:
    @pytest.fixture
    def mock_repo(self) -> MagicMock:
        return MagicMock(spec=TemplateRepository)

    @pytest.fixture
    def service(self, mock_repo: MagicMock) -> TemplateService:
        return TemplateService(repository=mock_repo)

    async def test_soft_delete_success(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.cluster_template_exists = AsyncMock(return_value=True)
        mock_repo.soft_delete_template = AsyncMock(return_value=1)

        action = DeleteClusterTemplateAction(template_id=_template_id("cluster-to-delete"))
        result = await service.delete_cluster_template(action)

        assert result is not None
        mock_repo.soft_delete_template.assert_called_once_with(
            str(_template_id("cluster-to-delete")), TemplateType.CLUSTER
        )

    async def test_nonexistent_raises_not_found(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.cluster_template_exists = AsyncMock(return_value=False)

        action = DeleteClusterTemplateAction(template_id=_template_id("nonexistent"))
        with pytest.raises(SessionTemplateNotFound):
            await service.delete_cluster_template(action)

    async def test_rowcount_not_one_raises_db_operation_failed(
        self,
        service: TemplateService,
        mock_repo: MagicMock,
    ) -> None:
        mock_repo.cluster_template_exists = AsyncMock(return_value=True)
        mock_repo.soft_delete_template = AsyncMock(return_value=0)

        action = DeleteClusterTemplateAction(template_id=_template_id("cluster-x"))
        with pytest.raises(DBOperationFailed):
            await service.delete_cluster_template(action)
