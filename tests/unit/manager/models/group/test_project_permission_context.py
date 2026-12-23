"""Tests for the projects the legacy `group_nodes` permission context lets a requester list."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from dataclasses import dataclass

import pytest
import sqlalchemy as sa

from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.types import ResourceSlot, VFolderHostPermissionMap
from ai.backend.manager.data.permission import types as permission_types
from ai.backend.manager.models.agent import AgentRow
from ai.backend.manager.models.association_container_registries_groups import (
    AssociationContainerRegistriesGroupsRow,
)
from ai.backend.manager.models.container_registry import ContainerRegistryRow
from ai.backend.manager.models.domain import DomainRow
from ai.backend.manager.models.group.row import GroupRow, get_permission_ctx
from ai.backend.manager.models.hasher.types import PasswordInfo
from ai.backend.manager.models.keypair import KeyPairRow
from ai.backend.manager.models.rbac import ContainerRegistryScope, SystemScope
from ai.backend.manager.models.rbac.context import ClientContext
from ai.backend.manager.models.rbac.permission_defs import ProjectPermission
from ai.backend.manager.models.rbac_models import RoleRow, UserRoleRow
from ai.backend.manager.models.rbac_models.association_scopes_entities import (
    AssociationScopesEntitiesRow,
)
from ai.backend.manager.models.resource_policy import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.scaling_group import ScalingGroupRow
from ai.backend.manager.models.user.row import PasswordHashAlgorithm, UserRole, UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.testutils.db import with_tables

# Project labels used in the expected values below.
MEMBER = "member"
NON_MEMBER = "non_member"
OTHER_DOMAIN = "other_domain"
ALL_PROJECTS = frozenset([MEMBER, NON_MEMBER, OTHER_DOMAIN])
OWN_DOMAIN_PROJECTS = frozenset([MEMBER, NON_MEMBER])


@dataclass(frozen=True)
class _Fixture:
    """A requester in its own domain, every project linked to one registry."""

    domain_name: str
    user_id: uuid.UUID
    registry_id: uuid.UUID
    project_ids: dict[str, uuid.UUID]


class TestProjectPermissionContext:
    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine, None]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ScalingGroupRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                GroupRow,
                AgentRow,
                ContainerRegistryRow,
                AssociationContainerRegistriesGroupsRow,
                AssociationScopesEntitiesRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def fixture(self, db_with_cleanup: ExtendedAsyncSAEngine) -> _Fixture:
        suffix = uuid.uuid4().hex[:8]
        own_domain = f"own-domain-{suffix}"
        other_domain = f"other-domain-{suffix}"
        policy_name = f"policy-{suffix}"
        user_id = uuid.uuid4()
        registry_id = uuid.uuid4()
        project_domains = {
            MEMBER: own_domain,
            NON_MEMBER: own_domain,
            OTHER_DOMAIN: other_domain,
        }
        project_ids = {label: uuid.uuid4() for label in project_domains}
        async with db_with_cleanup.begin_session() as sess:
            for domain_name in (own_domain, other_domain):
                sess.add(
                    DomainRow(
                        name=domain_name,
                        description="Test domain",
                        is_active=True,
                        total_resource_slots=ResourceSlot(),
                        allowed_vfolder_hosts=VFolderHostPermissionMap(),
                        allowed_docker_registries=[],
                    )
                )
            sess.add(
                ProjectResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_network_count=10,
                )
            )
            sess.add(
                UserResourcePolicyRow(
                    name=policy_name,
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=5,
                    max_customized_image_count=3,
                )
            )
            sess.add(
                ContainerRegistryRow(
                    id=registry_id,
                    url="https://docker.io",
                    registry_name=f"reg-{suffix}",
                    type=ContainerRegistryType.DOCKER,
                )
            )
            await sess.flush()
            sess.add(
                UserRow(
                    uuid=user_id,
                    username=f"user-{suffix}",
                    email=f"user-{suffix}@example.com",
                    password=PasswordInfo(
                        password="dummy",
                        algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                        rounds=600_000,
                        salt_size=32,
                    ),
                    need_password_change=False,
                    domain_name=own_domain,
                    role=UserRole.USER,
                    resource_policy=policy_name,
                )
            )
            for label, domain_name in project_domains.items():
                sess.add(
                    GroupRow(
                        id=project_ids[label],
                        name=f"{label}-{suffix}",
                        description="Test project",
                        is_active=True,
                        domain_name=domain_name,
                        total_resource_slots=ResourceSlot(),
                        allowed_vfolder_hosts=VFolderHostPermissionMap(),
                        integration_id=None,
                        resource_policy=policy_name,
                    )
                )
            await sess.flush()
            for project_id in project_ids.values():
                sess.add(
                    AssociationContainerRegistriesGroupsRow(
                        registry_id=registry_id,
                        group_id=project_id,
                    )
                )
            sess.add(
                AssociationScopesEntitiesRow(
                    scope_type=permission_types.ScopeType.PROJECT,
                    scope_id=str(project_ids[MEMBER]),
                    entity_type=permission_types.EntityType.USER,
                    entity_id=str(user_id),
                )
            )
        return _Fixture(
            domain_name=own_domain,
            user_id=user_id,
            registry_id=registry_id,
            project_ids=project_ids,
        )

    async def _listed_projects(
        self,
        db: ExtendedAsyncSAEngine,
        fixture: _Fixture,
        user_role: UserRole,
        container_registry_scope: ContainerRegistryScope | None = None,
    ) -> frozenset[str]:
        ctx = ClientContext(db, fixture.domain_name, fixture.user_id, user_role)
        async with db.connect() as db_conn:
            permission_ctx = await get_permission_ctx(
                db_conn,
                ctx,
                ProjectPermission.READ_ATTRIBUTE,
                SystemScope(),
                container_registry_scope,
            )
            cond = permission_ctx.query_condition
            if cond is None:
                return frozenset()
            listed_ids = set((await db_conn.scalars(sa.select(GroupRow.id).where(cond))).all())
        return frozenset(
            label for label, project_id in fixture.project_ids.items() if project_id in listed_ids
        )

    @pytest.mark.parametrize(
        ("user_role", "expected"),
        [
            pytest.param(UserRole.SUPERADMIN, ALL_PROJECTS, id="superadmin"),
            pytest.param(UserRole.MONITOR, ALL_PROJECTS, id="monitor"),
            pytest.param(UserRole.ADMIN, OWN_DOMAIN_PROJECTS, id="admin"),
            pytest.param(UserRole.USER, frozenset([MEMBER]), id="user"),
        ],
    )
    async def test_listing_without_scope_shows_the_projects_of_the_requester_role(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        fixture: _Fixture,
        user_role: UserRole,
        expected: frozenset[str],
    ) -> None:
        listed = await self._listed_projects(db_with_cleanup, fixture, user_role)

        assert listed == expected

    @pytest.mark.parametrize(
        ("user_role", "expected"),
        [
            pytest.param(UserRole.SUPERADMIN, ALL_PROJECTS, id="superadmin"),
            pytest.param(UserRole.MONITOR, ALL_PROJECTS, id="monitor"),
            pytest.param(UserRole.ADMIN, OWN_DOMAIN_PROJECTS, id="admin"),
            pytest.param(UserRole.USER, frozenset([MEMBER]), id="user"),
        ],
    )
    async def test_listing_by_registry_shows_the_projects_of_the_requester_role(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        fixture: _Fixture,
        user_role: UserRole,
        expected: frozenset[str],
    ) -> None:
        listed = await self._listed_projects(
            db_with_cleanup,
            fixture,
            user_role,
            ContainerRegistryScope(registry_id=fixture.registry_id),
        )

        assert listed == expected

    async def test_a_user_with_no_membership_lists_nothing(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        fixture: _Fixture,
    ) -> None:
        stranger = _Fixture(
            domain_name=fixture.domain_name,
            user_id=uuid.uuid4(),
            registry_id=fixture.registry_id,
            project_ids=fixture.project_ids,
        )

        listed = await self._listed_projects(db_with_cleanup, stranger, UserRole.USER)

        assert listed == frozenset()
