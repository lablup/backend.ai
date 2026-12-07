"""``RbacPermissionCheckRepository.project_access`` against real roles, projects and domains."""

from __future__ import annotations

import uuid
from collections.abc import Callable, Coroutine
from typing import TYPE_CHECKING, Any

import pytest
import sqlalchemy as sa
from sqlalchemy.ext.asyncio.engine import AsyncEngine as SAEngine

from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.session import SessionEntityType
from ai.backend.common.data.entity.vfolder import VFolderEntityType
from ai.backend.common.data.permission.types import Permission
from ai.backend.common.data.user.types import UserRole
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.data.permission.project_access import ProjectAccessRequest
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.ops.v2.permission.provider import PermissionOpsProvider
from ai.backend.manager.repositories.rbac.permission_check_repository import (
    RbacPermissionCheckRepository,
)
from ai.backend.testutils.fixtures import DomainFixtureData

if TYPE_CHECKING:
    from tests.component.conftest import ProvisionedUserData


@pytest.fixture()
def permission_check(
    database_engine: ExtendedAsyncSAEngine,
    config_provider: ManagerConfigProvider,
) -> RbacPermissionCheckRepository:
    return RbacPermissionCheckRepository(PermissionOpsProvider(database_engine), config_provider)


class TestProjectAccess:
    async def test_a_member_may_create_a_session_in_their_project(
        self,
        permission_check: RbacPermissionCheckRepository,
        provision_user: Callable[[], Coroutine[Any, Any, ProvisionedUserData]],
        domain_fixture: DomainFixtureData,
    ) -> None:
        user = await provision_user()

        access = await permission_check.project_access(
            ProjectAccessRequest(
                user_id=user.user_id,
                user_role=UserRole.USER,
                project_id=user.personal_project_id,
                entity_type=SessionEntityType(),
                permission=Permission.CREATE,
            )
        )

        assert access is not None
        assert access.project_id == user.personal_project_id
        assert access.domain_id == domain_fixture.domain_id
        assert access.domain_name == domain_fixture.domain_name

    @pytest.mark.parametrize("entity_type", [SessionEntityType(), VFolderEntityType()])
    async def test_a_non_member_may_not_act_in_the_project(
        self,
        permission_check: RbacPermissionCheckRepository,
        provision_user: Callable[[], Coroutine[Any, Any, ProvisionedUserData]],
        group_fixture: uuid.UUID,
        entity_type: SessionEntityType | VFolderEntityType,
    ) -> None:
        user = await provision_user()

        access = await permission_check.project_access(
            ProjectAccessRequest(
                user_id=user.user_id,
                user_role=UserRole.USER,
                project_id=ProjectID(group_fixture),
                entity_type=entity_type,
                permission=Permission.CREATE,
            )
        )

        assert access is None

    async def test_a_superadmin_needs_no_membership(
        self,
        permission_check: RbacPermissionCheckRepository,
        provision_user: Callable[[], Coroutine[Any, Any, ProvisionedUserData]],
        group_fixture: uuid.UUID,
        domain_fixture: DomainFixtureData,
    ) -> None:
        user = await provision_user()

        access = await permission_check.project_access(
            ProjectAccessRequest(
                user_id=user.user_id,
                user_role=UserRole.SUPERADMIN,
                project_id=ProjectID(group_fixture),
                entity_type=SessionEntityType(),
                permission=Permission.CREATE,
            )
        )

        assert access is not None
        assert access.domain_name == domain_fixture.domain_name

    async def test_an_unknown_project_is_refused(
        self,
        permission_check: RbacPermissionCheckRepository,
        provision_user: Callable[[], Coroutine[Any, Any, ProvisionedUserData]],
    ) -> None:
        user = await provision_user()

        access = await permission_check.project_access(
            ProjectAccessRequest(
                user_id=user.user_id,
                user_role=UserRole.SUPERADMIN,
                project_id=ProjectID(uuid.uuid4()),
                entity_type=SessionEntityType(),
                permission=Permission.CREATE,
            )
        )

        assert access is None

    async def test_an_inactive_project_is_refused_even_for_a_superadmin(
        self,
        permission_check: RbacPermissionCheckRepository,
        provision_user: Callable[[], Coroutine[Any, Any, ProvisionedUserData]],
        db_engine: SAEngine,
        group_fixture: uuid.UUID,
    ) -> None:
        user = await provision_user()
        async with db_engine.begin() as conn:
            await conn.execute(
                sa.update(ProjectRow.__table__)
                .where(ProjectRow.__table__.c.id == group_fixture)
                .values(is_active=False)
            )

        access = await permission_check.project_access(
            ProjectAccessRequest(
                user_id=user.user_id,
                user_role=UserRole.SUPERADMIN,
                project_id=ProjectID(group_fixture),
                entity_type=SessionEntityType(),
                permission=Permission.CREATE,
            )
        )

        assert access is None

    async def test_a_project_of_an_inactive_domain_is_refused(
        self,
        permission_check: RbacPermissionCheckRepository,
        provision_user: Callable[[], Coroutine[Any, Any, ProvisionedUserData]],
        db_engine: SAEngine,
        group_fixture: uuid.UUID,
        domain_fixture: DomainFixtureData,
    ) -> None:
        user = await provision_user()
        async with db_engine.begin() as conn:
            await conn.execute(
                sa.update(DomainRow.__table__)
                .where(DomainRow.__table__.c.name == domain_fixture.domain_name)
                .values(is_active=False)
            )

        access = await permission_check.project_access(
            ProjectAccessRequest(
                user_id=user.user_id,
                user_role=UserRole.SUPERADMIN,
                project_id=ProjectID(group_fixture),
                entity_type=SessionEntityType(),
                permission=Permission.CREATE,
            )
        )

        assert access is None
