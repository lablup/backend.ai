"""The project's domain, not the caller's, decides the domain a project reads resource groups in."""

from __future__ import annotations

from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.user.types import UserData, UserRole
from ai.backend.common.dto.manager.v2.resource_allocation.request import (
    EffectiveResourceAllocationInput,
)
from ai.backend.common.types import ResourceSlot, VFolderHostPermissionMap
from ai.backend.manager.actions.v2.ops.result import EntityOpsResult, LookupOpsResult
from ai.backend.manager.api.adapters.resource_allocation import adapter as adapter_module
from ai.backend.manager.api.adapters.resource_allocation.adapter import (
    ResourceAllocationAdapter,
)
from ai.backend.manager.api.rest.resource_group.handler import ResourceGroupHandler
from ai.backend.manager.data.project.types import ProjectData, ProjectType
from ai.backend.manager.dto.context import UserContext
from ai.backend.manager.models.resource_group.scopes import DomainResourceGroupTarget

PROJECT_ID = ProjectID(uuid4())
DEFAULT_DOMAIN = DomainID(uuid4())
FRONTEND_DOMAIN = DomainID(uuid4())
DOMAIN_IDS = {"default": DEFAULT_DOMAIN, "frontend": FRONTEND_DOMAIN}


def _project(domain_name: str) -> EntityOpsResult[ProjectData]:
    return EntityOpsResult(
        data=ProjectData(
            id=PROJECT_ID,
            name="proj",
            description=None,
            is_active=True,
            created_at=None,
            modified_at=None,
            integration_name=None,
            domain_name=domain_name,
            total_resource_slots=ResourceSlot(),
            allowed_vfolder_hosts=VFolderHostPermissionMap(),
            dotfiles=b"",
            resource_policy="default",
            type=ProjectType.GENERAL,
        )
    )


def _project_processors(project_domain: str) -> MagicMock:
    project = MagicMock()
    project.get_project.run = AsyncMock(return_value=_project(project_domain))
    project.lookup.run = AsyncMock(return_value=LookupOpsResult(resolved_entity_id=PROJECT_ID))
    return project


def _handler(project_domain: str) -> tuple[ResourceGroupHandler, MagicMock, MagicMock, MagicMock]:
    resource_group = MagicMock()
    resource_group.scoped_search_resource_groups.run = AsyncMock(return_value=MagicMock(items=[]))
    resource_group.get_wsproxy_version.run = AsyncMock(return_value=MagicMock(wsproxy_version="v2"))

    async def lookup_domain(action: Any) -> Any:
        return MagicMock(resolved_entity_id=DOMAIN_IDS[str(action.name)])

    domain = MagicMock()
    domain.lookup_name.run = AsyncMock(side_effect=lookup_domain)
    project = _project_processors(project_domain)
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
    @pytest.mark.parametrize("group", [str(PROJECT_ID), "proj"])
    async def test_superadmin_reads_in_the_project_domain(self, group: str) -> None:
        handler, resource_group, domain, _ = _handler(project_domain="frontend")
        await handler.list_available_sgroups(
            MagicMock(parsed=MagicMock(group=group)),
            _context(domain="default", is_admin=True),
        )
        action = resource_group.scoped_search_resource_groups.run.call_args.args[0]
        assert _domain_ids(action.searcher.scopes) == [FRONTEND_DOMAIN]
        looked_up = [call.args[0].name for call in domain.lookup_name.run.call_args_list]
        assert looked_up == ["frontend"]

    async def test_user_in_the_project_domain_reads_in_their_domain(self) -> None:
        handler, resource_group, _, _ = _handler(project_domain="default")
        await handler.list_available_sgroups(
            MagicMock(parsed=MagicMock(group=str(PROJECT_ID))),
            _context(domain="default", is_admin=False),
        )
        action = resource_group.scoped_search_resource_groups.run.call_args.args[0]
        assert _domain_ids(action.searcher.scopes) == [DEFAULT_DOMAIN]


class TestWsproxyVersion:
    async def test_project_domain_decides_the_domain_target(self) -> None:
        handler, resource_group, _, _ = _handler(project_domain="frontend")
        await handler.get_wsproxy_version(
            MagicMock(parsed=MagicMock(scaling_group="rg")),
            MagicMock(parsed=MagicMock(group=str(PROJECT_ID))),
            _context(domain="default", is_admin=True),
        )
        action = resource_group.get_wsproxy_version.run.call_args.args[0]
        assert _domain_ids(action.targets) == [FRONTEND_DOMAIN]

    async def test_without_a_group_the_caller_domain_is_used(self) -> None:
        handler, resource_group, _, project = _handler(project_domain="frontend")
        await handler.get_wsproxy_version(
            MagicMock(parsed=MagicMock(scaling_group="rg")),
            MagicMock(parsed=MagicMock(group=None)),
            _context(domain="default", is_admin=True),
        )
        action = resource_group.get_wsproxy_version.run.call_args.args[0]
        assert _domain_ids(action.targets) == [DEFAULT_DOMAIN]
        project.get_project.run.assert_not_called()


def _caller(domain: str) -> UserData:
    return UserData(
        user_id=uuid4(),
        is_authorized=True,
        is_admin=True,
        is_superadmin=True,
        role=UserRole.SUPERADMIN,
        domain_name=domain,
        domain_id=DOMAIN_IDS[domain],
    )


class TestEffectiveAllocationDomain:
    @pytest.mark.parametrize("project_domain", ["frontend", "default"])
    async def test_allocation_reads_the_project_domain(
        self, project_domain: str, monkeypatch: pytest.MonkeyPatch
    ) -> None:
        monkeypatch.setattr(adapter_module, "_allocation_to_payload", MagicMock())
        session = MagicMock()
        session.resource_allocation.get_effective_allocation.run = AsyncMock(
            return_value=MagicMock(allocation=MagicMock())
        )
        adapter = ResourceAllocationAdapter(
            session, MagicMock(), _project_processors(project_domain), None
        )
        with with_user_context(_caller("default")):
            await adapter.effective_allocation(
                EffectiveResourceAllocationInput(project_id=PROJECT_ID, resource_group_name="rg"),
                access_key="AKIA",
                resource_policy={},
            )
        action = session.resource_allocation.get_effective_allocation.run.call_args.args[0]
        assert action.domain_name == project_domain
