"""Regression test for ImagePermissionContextBuilder with non-global registries.

Reproduces the KeyError bug where querying images with a single project scope
crashes when a non-global registry is associated with multiple projects.
See: https://github.com/lablup/backend.ai/pull/10482
"""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from uuid import UUID, uuid4

import pytest

from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.data.entity.container_registry import ContainerRegistryID
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.types import ResourceSlot
from ai.backend.manager.data.image.types import ImageStatus, ImageType
from ai.backend.manager.data.permission.permission_defs import ImagePermission

# ORM cluster registration: configure_mappers() (triggered when this isolated
# test registers a domain-cluster row) resolves string relationships against the
# registry. These rows are reachable via relationships but are not otherwise
# imported/registered by this test; _ORM_CLUSTER keeps them live.
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.association_container_registries_groups.row import (
    AssociationContainerRegistriesGroupsRow,
)
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.domain_container_registry_relation.row import (
    DomainContainerRegistryRelationRow,
)
from ai.backend.manager.models.image.row import (
    MEMBER_PERMISSIONS,
    ImagePermissionContextBuilder,
    ImageRow,
)
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac.base import ProjectScope, SystemScope, UserScope
from ai.backend.manager.models.rbac.context import ClientContext
from ai.backend.manager.models.rbac.exceptions import InvalidScope
from ai.backend.manager.models.resource_group.row import ResourceGroupForDomainRow
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.user.row import UserRole, UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.fixtures import DomainFixtureData
from ai.backend.testutils.virtual_entity import VirtualEntitySeeder

DOMAIN_NAME = "test-domain"
REGISTRY_URL = "https://cr.test.io"
REGISTRY_NAME = "cr.test.io"
USER_RESOURCE_POLICY_NAME = "test-user-policy"
PROJECT_RESOURCE_POLICY_NAME = "test-project-policy"


_ORM_CLUSTER = (
    AgentRow,
    ResourceGroupForDomainRow,
)


class TestImagePermissionContextNonGlobalRegistry:
    """Tests for ImagePermissionContextBuilder with non-global registry access control."""

    # ------------------------------------------------------------------
    # Helpers
    # ------------------------------------------------------------------

    async def _create_project(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        name: str,
        domain: DomainFixtureData,
        user: UserRow,
    ) -> UUID:
        project_id = uuid4()
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                ProjectRow(
                    id=project_id,
                    name=name,
                    domain_name=domain.domain_name,
                    is_active=True,
                    resource_policy=PROJECT_RESOURCE_POLICY_NAME,
                )
            )
            await sess.flush()
            await VirtualEntitySeeder().enroll_user_in_project(sess, project_id, user.uuid)
            await sess.commit()
        return project_id

    def _make_image(
        self,
        registry_id: UUID,
        project: str,
        name_suffix: str,
    ) -> ImageRow:
        return ImageRow(
            name=f"{REGISTRY_NAME}/{project}/{name_suffix}:latest",
            image=name_suffix,
            tag="latest",
            registry=REGISTRY_NAME,
            registry_id=registry_id,
            project=project,
            architecture="x86_64",
            config_digest=f"sha256:{uuid4().hex}",
            size_bytes=100_000,
            type=ImageType.COMPUTE,
            status=ImageStatus.ALIVE,
            labels={},
            resources={},
        )

    # ------------------------------------------------------------------
    # Fixtures
    # ------------------------------------------------------------------

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                UserRow,
                ProjectRow,
                ContainerRegistryRow,
                AssociationContainerRegistriesGroupsRow,
                DomainContainerRegistryRelationRow,
                ImageRow,
                VirtualEntityRow,
                EntityMembershipRow,
                ScopeBindingRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> DomainFixtureData:
        domain_id = DomainID(uuid.uuid4())
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                DomainRow(
                    id=domain_id,
                    name=DOMAIN_NAME,
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[REGISTRY_NAME],
                    dotfiles=b"\x90",
                )
            )
            sess.add(
                ProjectResourcePolicyRow(
                    name=PROJECT_RESOURCE_POLICY_NAME,
                    max_vfolder_count=0,
                    max_quota_scope_size=0,
                    max_network_count=0,
                )
            )
            await sess.commit()
        return DomainFixtureData(domain_name=DomainName(DOMAIN_NAME), domain_id=domain_id)

    @pytest.fixture
    async def user(
        self, db_with_cleanup: ExtendedAsyncSAEngine, domain: DomainFixtureData
    ) -> UserRow:
        user_id = uuid4()
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                UserResourcePolicyRow(
                    name=USER_RESOURCE_POLICY_NAME,
                    max_vfolder_count=0,
                    max_quota_scope_size=0,
                    max_session_count_per_model_session=0,
                    max_customized_image_count=0,
                )
            )
            await sess.flush()
            sess.add(
                UserRow(
                    uuid=user_id,
                    username="testuser",
                    email="testuser@test.io",
                    domain_name=domain.domain_name,
                    role=UserRole.USER,
                    resource_policy=USER_RESOURCE_POLICY_NAME,
                    domain_id=domain.domain_id,
                )
            )
            await sess.commit()

        async with db_with_cleanup.begin_readonly_session() as sess:
            return await sess.get_one(UserRow, user_id)

    @pytest.fixture
    async def queried_project(
        self, db_with_cleanup: ExtendedAsyncSAEngine, domain: DomainFixtureData, user: UserRow
    ) -> UUID:
        """The project used as the query scope."""
        return await self._create_project(db_with_cleanup, "queried-project", domain, user)

    @pytest.fixture
    async def other_associated_project(
        self, db_with_cleanup: ExtendedAsyncSAEngine, domain: DomainFixtureData, user: UserRow
    ) -> UUID:
        """Another project associated with the non-global registry, but NOT the query scope."""
        return await self._create_project(db_with_cleanup, "other-associated-project", domain, user)

    @pytest.fixture
    async def unassociated_project(
        self, db_with_cleanup: ExtendedAsyncSAEngine, domain: DomainFixtureData, user: UserRow
    ) -> UUID:
        """A project with NO association to the non-global registry."""
        return await self._create_project(db_with_cleanup, "unassociated-project", domain, user)

    @pytest.fixture
    async def global_registry_id(
        self, db_with_cleanup: ExtendedAsyncSAEngine, domain: DomainFixtureData
    ) -> UUID:
        registry_id = uuid4()
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                ContainerRegistryRow(
                    id=ContainerRegistryID(registry_id),
                    url=REGISTRY_URL,
                    registry_name=REGISTRY_NAME,
                    type=ContainerRegistryType.HARBOR2,
                    project="stable",
                    is_global=True,
                )
            )
            await sess.flush()
            sess.add(
                DomainContainerRegistryRelationRow(
                    domain_id=domain.domain_id,
                    container_registry_id=ContainerRegistryID(registry_id),
                )
            )
            await sess.commit()
        return registry_id

    @pytest.fixture
    async def non_global_registry_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain: DomainFixtureData,
        queried_project: UUID,
        other_associated_project: UUID,
    ) -> UUID:
        """A non-global registry associated with both queried_project and other_associated_project."""
        registry_id = uuid4()
        async with db_with_cleanup.begin_session() as sess:
            sess.add(
                ContainerRegistryRow(
                    id=ContainerRegistryID(registry_id),
                    url=REGISTRY_URL,
                    registry_name=REGISTRY_NAME,
                    type=ContainerRegistryType.HARBOR2,
                    project="community",
                    is_global=False,
                )
            )
            await sess.flush()
            sess.add(
                DomainContainerRegistryRelationRow(
                    domain_id=domain.domain_id,
                    container_registry_id=ContainerRegistryID(registry_id),
                )
            )
            for project_id in [queried_project, other_associated_project]:
                sess.add(
                    AssociationContainerRegistriesGroupsRow(
                        id=uuid4(),
                        registry_id=registry_id,
                        project_id=project_id,
                    )
                )
            await sess.commit()
        return registry_id

    @pytest.fixture
    async def global_image_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        global_registry_id: UUID,
    ) -> UUID:
        async with db_with_cleanup.begin_session() as sess:
            img = self._make_image(global_registry_id, "stable", "python")
            sess.add(img)
            await sess.flush()
            image_id = img.id
            await sess.commit()
        return image_id

    @pytest.fixture
    async def non_global_image_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        non_global_registry_id: UUID,
    ) -> UUID:
        async with db_with_cleanup.begin_session() as sess:
            img = self._make_image(non_global_registry_id, "community", "custom-env")
            sess.add(img)
            await sess.flush()
            image_id = img.id
            await sess.commit()
        return image_id

    @pytest.fixture
    def client_ctx(self, db_with_cleanup: ExtendedAsyncSAEngine, user: UserRow) -> ClientContext:
        return ClientContext(
            db=db_with_cleanup,
            domain_name=DOMAIN_NAME,
            user_id=user.uuid,
            user_role=UserRole.USER,
        )

    # ------------------------------------------------------------------
    # Tests
    # ------------------------------------------------------------------

    async def test_no_keyerror_when_non_global_registry_associated_with_multiple_projects(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        client_ctx: ClientContext,
        queried_project: UUID,
        other_associated_project: UUID,
        global_image_id: UUID,
        non_global_image_id: UUID,
    ) -> None:
        """Regression: querying with a single project scope must not KeyError
        when the non-global registry is also associated with another project.

        Before the fix, iterating all associated projects of the registry
        caused a KeyError for projects outside the queried scope.
        See: https://github.com/lablup/backend.ai/pull/10482
        """
        async with db_with_cleanup.begin_readonly_session() as db_session:
            builder = ImagePermissionContextBuilder(db_session)
            # Before the fix, this raised KeyError(str(other_associated_project))
            perm_ctx = await builder.build(
                client_ctx,
                ProjectScope(project_id=queried_project),
                ImagePermission.READ_ATTRIBUTE,
            )

        assert perm_ctx.query_condition is not None

        allowed_ids = set(perm_ctx.object_id_to_additional_permission_map.keys())
        assert global_image_id in allowed_ids
        assert non_global_image_id in allowed_ids

    async def test_unassociated_project_cannot_see_non_global_registry_images(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        client_ctx: ClientContext,
        queried_project: UUID,
        other_associated_project: UUID,
        unassociated_project: UUID,
        global_image_id: UUID,
        non_global_image_id: UUID,
    ) -> None:
        """A project with no association to the non-global registry
        should not see its images, but should still see global registry images."""
        async with db_with_cleanup.begin_readonly_session() as db_session:
            builder = ImagePermissionContextBuilder(db_session)
            perm_ctx = await builder.build(
                client_ctx,
                ProjectScope(project_id=unassociated_project),
                ImagePermission.READ_ATTRIBUTE,
            )

        allowed_ids = set(perm_ctx.object_id_to_additional_permission_map.keys())
        assert global_image_id in allowed_ids
        assert non_global_image_id not in allowed_ids

    async def test_user_scope_sees_non_global_images_of_every_related_project(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        client_ctx: ClientContext,
        user: UserRow,
        unassociated_project: UUID,
        non_global_image_id: UUID,
    ) -> None:
        """The user belongs to three projects; two are related to the non-global registry."""
        async with db_with_cleanup.begin_readonly_session() as db_session:
            builder = ImagePermissionContextBuilder(db_session)
            perm_ctx = await builder.build(
                client_ctx,
                UserScope(user_id=user.uuid),
                ImagePermission.READ_ATTRIBUTE,
            )

        assert perm_ctx.object_id_to_additional_permission_map[non_global_image_id] == (
            MEMBER_PERMISSIONS
        )

    async def test_missing_project_scope_raises_invalid_scope(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        client_ctx: ClientContext,
        global_image_id: UUID,
    ) -> None:
        async with db_with_cleanup.begin_readonly_session() as db_session:
            builder = ImagePermissionContextBuilder(db_session)
            with pytest.raises(InvalidScope):
                await builder.build(
                    client_ctx,
                    ProjectScope(project_id=uuid4()),
                    ImagePermission.READ_ATTRIBUTE,
                )

    async def test_system_scope_shows_nothing_to_a_user_without_projects(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        client_ctx: ClientContext,
        global_image_id: UUID,
    ) -> None:
        async with db_with_cleanup.begin_readonly_session() as db_session:
            builder = ImagePermissionContextBuilder(db_session)
            perm_ctx = await builder.build(
                client_ctx, SystemScope(), ImagePermission.READ_ATTRIBUTE
            )

        assert perm_ctx.object_id_to_additional_permission_map == {}
