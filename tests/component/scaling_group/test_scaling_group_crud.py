from __future__ import annotations

import secrets
import uuid
from collections.abc import AsyncIterator

import pytest
import sqlalchemy as sa
from sqlalchemy.ext.asyncio.engine import AsyncEngine as SAEngine

from ai.backend.client.v2.exceptions import NotFoundError
from ai.backend.client.v2.registry import BackendAIClientRegistry
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.dto.manager.scaling_group import ListScalingGroupsResponse
from ai.backend.manager.models.resource_group.row import (
    resource_groups,
    sgroups_for_domains,
    sgroups_for_groups,
)
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.testutils.fixtures import DomainFixtureData


@pytest.fixture()
async def extra_scaling_group_fixture(
    db_engine: SAEngine,
    domain_fixture: DomainFixtureData,
    group_fixture: uuid.UUID,
) -> AsyncIterator[str]:
    """Create a second scaling group associated with the domain AND group."""
    sgroup_name = f"extra-sgroup-{secrets.token_hex(6)}"
    sgroup_id = uuid.uuid4()
    async with db_engine.begin() as conn:
        await conn.execute(
            sa.insert(resource_groups).values(
                id=sgroup_id,
                name=sgroup_name,
                description=f"Extra scaling group {sgroup_name}",
                is_active=True,
                is_public=True,
                driver="static",
                driver_opts={},
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
            )
        )
        await conn.execute(
            sa.insert(sgroups_for_domains).values(
                resource_group_id=sgroup_id,
                domain_id=domain_fixture.domain_id,
            )
        )
        await conn.execute(
            sa.insert(sgroups_for_groups).values(
                resource_group_id=sgroup_id,
                group=group_fixture,
            )
        )
    yield sgroup_name
    async with db_engine.begin() as conn:
        await conn.execute(
            sgroups_for_groups.delete().where(sgroups_for_groups.c.resource_group_id == sgroup_id)
        )
        await conn.execute(
            sgroups_for_domains.delete().where(sgroups_for_domains.c.resource_group_id == sgroup_id)
        )
        await conn.execute(resource_groups.delete().where(resource_groups.c.name == sgroup_name))


@pytest.fixture()
async def private_scaling_group_fixture(
    db_engine: SAEngine,
    domain_fixture: DomainFixtureData,
) -> AsyncIterator[str]:
    """Create a private (is_public=False) scaling group associated with the domain."""
    sgroup_name = f"private-sgroup-{secrets.token_hex(6)}"
    sgroup_id = uuid.uuid4()
    async with db_engine.begin() as conn:
        await conn.execute(
            sa.insert(resource_groups).values(
                id=sgroup_id,
                name=sgroup_name,
                description=f"Private scaling group {sgroup_name}",
                is_active=True,
                is_public=False,
                driver="static",
                driver_opts={},
                scheduler="fifo",
                scheduler_opts=ResourceGroupOpts(),
            )
        )
        await conn.execute(
            sa.insert(sgroups_for_domains).values(
                resource_group_id=sgroup_id,
                domain_id=domain_fixture.domain_id,
            )
        )
    yield sgroup_name
    async with db_engine.begin() as conn:
        await conn.execute(
            sgroups_for_domains.delete().where(sgroups_for_domains.c.resource_group_id == sgroup_id)
        )
        await conn.execute(resource_groups.delete().where(resource_groups.c.name == sgroup_name))


class TestScalingGroupCRUDLifecycle:
    """Scaling group lifecycle tests: create (via fixture) → list → verify → cleanup."""

    async def test_multiple_scaling_groups_listed(
        self,
        admin_registry: BackendAIClientRegistry,
        resource_group_name: ResourceGroupName,
        extra_scaling_group_fixture: str,
        group_fixture: uuid.UUID,
    ) -> None:
        """Multiple scaling groups created via fixtures are all visible in the list."""
        result = await admin_registry.scaling_group.list_scaling_groups(
            project_id=ProjectID(group_fixture),
        )
        assert isinstance(result, ListScalingGroupsResponse)
        names = [sg.name for sg in result.scaling_groups]
        assert resource_group_name in names
        assert extra_scaling_group_fixture in names

    async def test_scaling_group_domain_association(
        self,
        admin_registry: BackendAIClientRegistry,
        resource_group_name: ResourceGroupName,
        group_fixture: uuid.UUID,
    ) -> None:
        """A scaling group associated with the test domain is visible via group filter."""
        result = await admin_registry.scaling_group.list_scaling_groups(
            project_id=ProjectID(group_fixture),
        )
        assert isinstance(result, ListScalingGroupsResponse)
        assert any(sg.name == resource_group_name for sg in result.scaling_groups)

    async def test_regular_user_sees_public_scaling_groups(
        self,
        user_registry: BackendAIClientRegistry,
        resource_group_name: ResourceGroupName,
        private_scaling_group_fixture: str,
        group_fixture: uuid.UUID,
    ) -> None:
        """Regular user sees public scaling groups but not private ones.

        The fixture scaling_group_name defaults to is_public=True, so it
        should appear. private_scaling_group_fixture is is_public=False, so
        it should NOT appear for a regular user.
        """
        result = await user_registry.scaling_group.list_scaling_groups(
            project_id=ProjectID(group_fixture),
        )
        assert isinstance(result, ListScalingGroupsResponse)
        names = [sg.name for sg in result.scaling_groups]
        assert resource_group_name in names
        assert private_scaling_group_fixture not in names

    async def test_admin_sees_private_scaling_groups(
        self,
        admin_registry: BackendAIClientRegistry,
        private_scaling_group_fixture: str,
        group_fixture: uuid.UUID,
    ) -> None:
        """Admin can see private scaling groups."""
        result = await admin_registry.scaling_group.list_scaling_groups(
            project_id=ProjectID(group_fixture),
        )
        assert isinstance(result, ListScalingGroupsResponse)
        names = [sg.name for sg in result.scaling_groups]
        assert private_scaling_group_fixture in names

    async def test_wsproxy_version_not_configured(
        self,
        admin_registry: BackendAIClientRegistry,
        extra_scaling_group_fixture: str,
    ) -> None:
        """Wsproxy version request for a group without wsproxy_addr raises NotFoundError."""
        with pytest.raises(NotFoundError):
            await admin_registry.scaling_group.get_wsproxy_version(
                scaling_group=extra_scaling_group_fixture,
            )

    async def test_list_with_unknown_project_id_is_not_found(
        self,
        admin_registry: BackendAIClientRegistry,
    ) -> None:
        """A `project_id` of no project is rejected, since its domain cannot be read."""
        with pytest.raises(NotFoundError):
            await admin_registry.scaling_group.list_scaling_groups(
                project_id=ProjectID(uuid.uuid4()),
            )
