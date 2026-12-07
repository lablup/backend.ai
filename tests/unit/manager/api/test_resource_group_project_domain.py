"""The project's domain, not the caller's, decides the domain a project reads resource groups in."""

from __future__ import annotations

from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.dto.manager.scaling_group.request import (
    ListScalingGroupsRequest,
    WsproxyVersionQueryParam,
)
from ai.backend.common.exception import BackendAISchemaValidationFailed
from ai.backend.manager.actions.v2.ops.result import EntityOpsResult, LookupOpsResult
from ai.backend.manager.api.rest.resource_group.handler import ResourceGroupHandler
from ai.backend.manager.dto.context import UserContext
from ai.backend.manager.models.resource_group.scopes import DomainResourceGroupTarget

PROJECT_ID = ProjectID(uuid4())
DEFAULT_DOMAIN = DomainID(uuid4())
FRONTEND_DOMAIN = DomainID(uuid4())
DOMAIN_IDS = {"default": DEFAULT_DOMAIN, "frontend": FRONTEND_DOMAIN}


def _handler(project_domain: str) -> tuple[ResourceGroupHandler, MagicMock, MagicMock, MagicMock]:
    resource_group = MagicMock()
    resource_group.scoped_search_resource_groups.run = AsyncMock(return_value=MagicMock(items=[]))
    resource_group.get_wsproxy_version.run = AsyncMock(return_value=MagicMock(wsproxy_version="v2"))

    async def lookup_domain(action: Any) -> Any:
        return MagicMock(resolved_entity_id=DOMAIN_IDS[str(action.name)])

    domain = MagicMock()
    domain.lookup_name.run = AsyncMock(side_effect=lookup_domain)
    project = MagicMock()
    project.get_project.run = AsyncMock(
        return_value=EntityOpsResult(data=MagicMock(id=PROJECT_ID, domain_name=project_domain))
    )
    project.lookup.run = AsyncMock(return_value=LookupOpsResult(resolved_entity_id=PROJECT_ID))
    handler = ResourceGroupHandler(resource_group=resource_group, domain=domain, project=project)
    return handler, resource_group, domain, project


def _context(*, domain: str, is_admin: bool) -> UserContext:
    return UserContext(
        user_uuid=uuid4(),
        user_email="user@example.com",
        user_domain=domain,
        user_role=UserRole.SUPERADMIN if is_admin else UserRole.USER,
        access_key="AKIA",
        is_admin=is_admin,
        is_superadmin=is_admin,
    )


def _domain_ids(targets: Any) -> list[DomainID]:
    return [t.domain_id for t in targets if isinstance(t, DomainResourceGroupTarget)]


class TestListAvailableResourceGroups:
    async def test_project_id_reads_in_the_project_domain(self) -> None:
        handler, resource_group, domain, project = _handler(project_domain="frontend")
        await handler.list_available_sgroups(
            MagicMock(parsed=MagicMock(group=None, project_id=PROJECT_ID)),
            _context(domain="default", is_admin=True),
        )
        action = resource_group.scoped_search_resource_groups.run.call_args.args[0]
        assert _domain_ids(action.searcher.scopes) == [FRONTEND_DOMAIN]
        assert [c.args[0].name for c in domain.lookup_name.run.call_args_list] == ["frontend"]
        project.lookup.run.assert_not_called()

    async def test_group_name_reads_in_the_caller_domain(self) -> None:
        handler, resource_group, _, project = _handler(project_domain="default")
        await handler.list_available_sgroups(
            MagicMock(parsed=MagicMock(group="proj", project_id=None)),
            _context(domain="default", is_admin=False),
        )
        action = resource_group.scoped_search_resource_groups.run.call_args.args[0]
        assert _domain_ids(action.searcher.scopes) == [DEFAULT_DOMAIN]
        assert project.lookup.run.call_args.args[0].domain_name == "default"


class TestWsproxyVersion:
    async def test_project_id_decides_the_domain_target(self) -> None:
        handler, resource_group, _, _ = _handler(project_domain="frontend")
        await handler.get_wsproxy_version(
            MagicMock(parsed=MagicMock(scaling_group="rg")),
            MagicMock(parsed=MagicMock(group=None, project_id=PROJECT_ID)),
            _context(domain="default", is_admin=True),
        )
        action = resource_group.get_wsproxy_version.run.call_args.args[0]
        assert _domain_ids(action.targets) == [FRONTEND_DOMAIN]

    async def test_without_a_group_the_caller_domain_is_used(self) -> None:
        handler, resource_group, _, project = _handler(project_domain="frontend")
        await handler.get_wsproxy_version(
            MagicMock(parsed=MagicMock(scaling_group="rg")),
            MagicMock(parsed=MagicMock(group=None, project_id=None)),
            _context(domain="default", is_admin=True),
        )
        action = resource_group.get_wsproxy_version.run.call_args.args[0]
        assert _domain_ids(action.targets) == [DEFAULT_DOMAIN]
        project.get_project.run.assert_not_called()


class TestProjectReferenceInput:
    @pytest.mark.parametrize(
        "payload",
        [{}, {"group": "proj", "project_id": str(PROJECT_ID)}],
    )
    def test_list_requires_exactly_one_of_group_and_project_id(
        self, payload: dict[str, str]
    ) -> None:
        with pytest.raises(BackendAISchemaValidationFailed):
            ListScalingGroupsRequest.model_validate(payload)

    def test_wsproxy_rejects_both_of_group_and_project_id(self) -> None:
        with pytest.raises(BackendAISchemaValidationFailed):
            WsproxyVersionQueryParam.model_validate({
                "group": "proj",
                "project_id": str(PROJECT_ID),
            })

    def test_wsproxy_allows_neither(self) -> None:
        params = WsproxyVersionQueryParam.model_validate({})
        assert params.group is None
        assert params.project_id is None
