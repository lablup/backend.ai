"""``GET /folders/_/hosts`` for a project of another domain, through the real RBAC gates."""

from __future__ import annotations

import secrets
import uuid
from collections.abc import AsyncIterator
from typing import Any
from unittest.mock import AsyncMock

import pytest
import sqlalchemy as sa
from sqlalchemy.ext.asyncio.engine import AsyncEngine as SAEngine

from ai.backend.client.v2.exceptions import PermissionDeniedError
from ai.backend.client.v2.registry import BackendAIClientRegistry
from ai.backend.common.dto.manager.vfolder.request import ListHostsQuery
from ai.backend.common.types import ResourceSlot, VFolderHostPermission, VFolderHostPermissionMap
from ai.backend.manager.actions.registry.registry import ProcessorRegistry
from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.models.domain.row import domains
from ai.backend.manager.models.project.row import ProjectRow


@pytest.fixture()
def processor_registry(rbac_processor_registry: ProcessorRegistry[Any]) -> ProcessorRegistry[Any]:
    return rbac_processor_registry


@pytest.fixture()
def storage_manager() -> StorageSessionManager:
    """A storage proxy that serves one volume, the host the project grants."""
    manager = AsyncMock(spec=StorageSessionManager)
    manager.get_all_volumes = AsyncMock(
        return_value=[("local", {"name": "volume1", "backend": "vfs", "capabilities": []})]
    )
    manager.get_sftp_resource_groups = AsyncMock(return_value=[])
    manager._exposed_volume_info = []
    return manager


@pytest.fixture(autouse=True)
def project_vfolders_enabled(
    config_provider: ManagerConfigProvider, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Project folders are on, so the hosts a project grants are listed."""
    monkeypatch.setattr(
        config_provider.legacy_etcd_config_loader,
        "get_vfolder_types",
        AsyncMock(return_value=["user", "group"]),
    )


@pytest.fixture()
async def project_in_another_domain(
    db_engine: SAEngine,
    resource_policy_fixture: str,
) -> AsyncIterator[uuid.UUID]:
    """A project of a domain no test user belongs to, which alone grants `local:volume1`."""
    domain_name = f"other-domain-{secrets.token_hex(6)}"
    project_id = uuid.uuid4()
    async with db_engine.begin() as conn:
        await conn.execute(
            sa.insert(domains).values(
                name=domain_name, is_active=True, total_resource_slots=ResourceSlot()
            )
        )
        await conn.execute(
            sa.insert(ProjectRow.__table__).values(
                id=project_id,
                name=f"other-project-{secrets.token_hex(6)}",
                is_active=True,
                domain_name=domain_name,
                resource_policy=resource_policy_fixture,
                allowed_vfolder_hosts=VFolderHostPermissionMap({
                    "local:volume1": set(VFolderHostPermission)
                }),
            )
        )
    yield project_id
    async with db_engine.begin() as conn:
        await conn.execute(
            ProjectRow.__table__.delete().where(ProjectRow.__table__.c.id == project_id)
        )
        await conn.execute(domains.delete().where(domains.c.name == domain_name))


class TestListHostsOfAProjectInAnotherDomain:
    async def test_a_superadmin_gets_the_hosts_of_the_project(
        self,
        admin_registry: BackendAIClientRegistry,
        project_in_another_domain: uuid.UUID,
    ) -> None:
        result = await admin_registry.vfolder.list_hosts(
            ListHostsQuery(group_id=project_in_another_domain)
        )

        assert result.allowed == ["local:volume1"]

    async def test_a_regular_user_outside_the_project_is_refused(
        self,
        user_registry: BackendAIClientRegistry,
        project_in_another_domain: uuid.UUID,
    ) -> None:
        with pytest.raises(PermissionDeniedError):
            await user_registry.vfolder.list_hosts(
                ListHostsQuery(group_id=project_in_another_domain)
            )
