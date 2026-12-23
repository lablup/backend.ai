"""
Tests for TemplateRepository functionality.
Tests the repository layer with real database operations.
"""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from unittest.mock import AsyncMock, patch

import pytest
import sqlalchemy as sa

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.session_template import SessionTemplateEntityType
from ai.backend.common.data.entity.user import UserEntityType, UserID
from ai.backend.common.types import DefaultForUnspecified, ResourceSlot, VFolderHostPermissionMap
from ai.backend.manager.data.session_template.types import TemplateType
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.errors.common import GenericForbidden
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import AssocGroupUserRow, ProjectRow
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session_template.row import SessionTemplateRow
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.entity_membership_cap import EntityMembershipCapRow
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.ops.v2.share.provider import ShareOpsProvider
from ai.backend.manager.repositories.ops.v2.share.write import V2ShareWriteOps
from ai.backend.manager.repositories.template.repository import TemplateRepository
from ai.backend.manager.secret.types import SecretValue
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.fixtures import DomainFixtureData
from ai.backend.testutils.virtual_entity import VirtualEntitySeeder


async def _owning_scopes(db: ExtendedAsyncSAEngine, template_id: str) -> set[tuple[str, uuid.UUID]]:
    """The (entity type, id) of every scope that both owns and governs the template."""
    template_node = VirtualEntityRow.__table__.alias("template_node")
    scope_node = VirtualEntityRow.__table__.alias("scope_node")
    membership = EntityMembershipRow.__table__
    binding = ScopeBindingRow.__table__
    async with db.begin_readonly_session() as session:
        rows = await session.execute(
            sa
            .select(scope_node.c.entity_type, scope_node.c.entity_id)
            .select_from(
                template_node
                .join(
                    membership,
                    sa.and_(
                        membership.c.member_entity_id == template_node.c.id,
                        membership.c.virtual_entity_id != template_node.c.id,
                    ),
                )
                .join(scope_node, scope_node.c.id == membership.c.virtual_entity_id)
                .join(
                    binding,
                    sa.and_(
                        binding.c.virtual_entity_id == template_node.c.id,
                        binding.c.scope_entity_id == scope_node.c.id,
                    ),
                )
            )
            .where(
                template_node.c.entity_type == SessionTemplateEntityType(),
                template_node.c.entity_id == uuid.UUID(template_id),
            )
        )
        return {(str(row.entity_type), row.entity_id) for row in rows}


class TestTemplateRepository:
    """Test cases for TemplateRepository CRUD operations."""

    # =========================================================================
    # Fixtures
    # =========================================================================

    @pytest.fixture
    def test_password_info(self) -> PasswordInfo:
        return PasswordInfo(
            password="test_password",
            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
            rounds=100_000,
            salt_size=32,
        )

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ResourceGroupRow,
                AgentRow,
                UserResourcePolicyRow,
                KeyPairResourcePolicyRow,
                ProjectResourcePolicyRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                AssocGroupUserRow,
                ContainerRegistryRow,
                ImageRow,
                SessionRow,
                SessionTemplateRow,
                VirtualEntityRow,
                EntityMembershipRow,
                EntityMembershipCapRow,
                ScopeBindingRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def test_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> DomainFixtureData:
        domain_id = DomainID(uuid.uuid4())
        domain_name = f"test-domain-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as session:
            domain = DomainRow(
                id=domain_id,
                name=domain_name,
                description="Test domain",
                is_active=True,
                total_resource_slots=ResourceSlot.from_user_input({"cpu": "4", "mem": "8g"}, None),
                allowed_vfolder_hosts=VFolderHostPermissionMap(),
                allowed_docker_registries=[],
                dotfiles=b"",
                integration_id=None,
            )
            session.add(domain)
            await session.commit()
        return DomainFixtureData(domain_name=DomainName(domain_name), domain_id=domain_id)

    @pytest.fixture
    async def default_user_resource_policy(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        policy_name = "default"
        async with db_with_cleanup.begin_session() as session:
            policy = UserResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=0,
                max_quota_scope_size=-1,
                max_session_count_per_model_session=10,
                max_customized_image_count=10,
            )
            session.add(policy)
            await session.commit()
        return policy_name

    @pytest.fixture
    async def default_keypair_resource_policy(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        policy_name = "default"
        async with db_with_cleanup.begin_session() as session:
            policy = KeyPairResourcePolicyRow(
                name=policy_name,
                default_for_unspecified=DefaultForUnspecified.UNLIMITED,
                total_resource_slots=ResourceSlot(),
                max_session_lifetime=0,
                max_concurrent_sessions=30,
                max_concurrent_sftp_sessions=5,
                max_containers_per_session=1,
                idle_timeout=1800,
            )
            session.add(policy)
            await session.commit()
        return policy_name

    @pytest.fixture
    async def test_user(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        default_user_resource_policy: str,
        test_password_info: PasswordInfo,
    ) -> uuid.UUID:
        user_uuid = uuid.uuid4()
        async with db_with_cleanup.begin_session() as session:
            user = UserRow(
                uuid=user_uuid,
                username=f"testuser-{user_uuid.hex[:8]}",
                email=f"test-{user_uuid.hex[:8]}@example.com",
                password=test_password_info,
                need_password_change=False,
                full_name="Test User",
                description="Test user",
                status=UserStatus.ACTIVE,
                status_info="active",
                domain_name=test_domain.domain_name,
                role=UserRole.USER,
                resource_policy=default_user_resource_policy,
                domain_id=test_domain.domain_id,
            )
            session.add(user)
            await VirtualEntitySeeder().provision(session, UserEntityType(), user_uuid)
            await session.commit()
        return user_uuid

    @pytest.fixture
    async def test_superadmin(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        default_user_resource_policy: str,
        test_password_info: PasswordInfo,
    ) -> uuid.UUID:
        user_uuid = uuid.uuid4()
        async with db_with_cleanup.begin_session() as session:
            user = UserRow(
                uuid=user_uuid,
                username=f"admin-{user_uuid.hex[:8]}",
                email=f"admin-{user_uuid.hex[:8]}@example.com",
                password=test_password_info,
                need_password_change=False,
                full_name="Super Admin",
                description="Superadmin user",
                status=UserStatus.ACTIVE,
                status_info="active",
                domain_name=test_domain.domain_name,
                role=UserRole.SUPERADMIN,
                resource_policy=default_user_resource_policy,
                domain_id=test_domain.domain_id,
            )
            session.add(user)
            await VirtualEntitySeeder().provision(session, UserEntityType(), user_uuid)
            await session.commit()
        return user_uuid

    @pytest.fixture
    async def test_keypair(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user: uuid.UUID,
        default_keypair_resource_policy: str,
    ) -> str:
        access_key = f"AKIATEST{uuid.uuid4().hex[:12].upper()}"
        async with db_with_cleanup.begin_session() as session:
            keypair = KeyPairRow(
                access_key=access_key,
                secret_key=SecretValue("testsecretkey1234567890"),
                is_active=True,
                is_admin=False,
                user=test_user,
                resource_policy=default_keypair_resource_policy,
            )
            session.add(keypair)
            await session.commit()
        return access_key

    @pytest.fixture
    async def test_project_resource_policy(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> str:
        policy_name = "default-project-policy"
        async with db_with_cleanup.begin_session() as session:
            policy = ProjectResourcePolicyRow(
                name=policy_name,
                max_vfolder_count=100,
                max_quota_scope_size=-1,
                max_network_count=10,
            )
            session.add(policy)
            await session.commit()
        return policy_name

    @pytest.fixture
    async def test_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_project_resource_policy: str,
    ) -> tuple[uuid.UUID, str]:
        group_id = uuid.uuid4()
        group_name = f"test-group-{group_id.hex[:8]}"
        async with db_with_cleanup.begin_session() as session:
            group = ProjectRow(
                id=group_id,
                name=group_name,
                description="Test group",
                is_active=True,
                domain_name=test_domain.domain_name,
                total_resource_slots=ResourceSlot.from_user_input({"cpu": "4", "mem": "8g"}, None),
                allowed_vfolder_hosts=VFolderHostPermissionMap(),
                resource_policy=test_project_resource_policy,
            )
            session.add(group)
            await VirtualEntitySeeder().provision(session, ProjectEntityType(), group_id)
            await session.commit()
        return group_id, group_name

    @pytest.fixture
    async def other_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_project_resource_policy: str,
    ) -> uuid.UUID:
        group_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as session:
            session.add(
                ProjectRow(
                    id=group_id,
                    name=f"other-group-{group_id.hex[:8]}",
                    description="Another group",
                    is_active=True,
                    domain_name=test_domain.domain_name,
                    total_resource_slots=ResourceSlot.from_user_input(
                        {"cpu": "4", "mem": "8g"}, None
                    ),
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                    resource_policy=test_project_resource_policy,
                )
            )
            await VirtualEntitySeeder().provision(session, ProjectEntityType(), group_id)
            await session.commit()
        return group_id

    @pytest.fixture
    async def other_domain(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> DomainFixtureData:
        domain_id = DomainID(uuid.uuid4())
        domain_name = f"other-domain-{uuid.uuid4().hex[:8]}"
        async with db_with_cleanup.begin_session() as session:
            session.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    description="Another domain",
                    is_active=True,
                    total_resource_slots=ResourceSlot.from_user_input(
                        {"cpu": "4", "mem": "8g"}, None
                    ),
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                    allowed_docker_registries=[],
                    dotfiles=b"",
                    integration_id=None,
                )
            )
            await session.commit()
        return DomainFixtureData(domain_name=DomainName(domain_name), domain_id=domain_id)

    @pytest.fixture
    async def other_domain_project(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        other_domain: DomainFixtureData,
        test_project_resource_policy: str,
    ) -> ProjectID:
        project_id = ProjectID(uuid.uuid4())
        async with db_with_cleanup.begin_session() as session:
            session.add(
                ProjectRow(
                    id=project_id,
                    name=f"other-domain-group-{project_id.hex[:8]}",
                    description="A group of another domain",
                    is_active=True,
                    domain_name=other_domain.domain_name,
                    total_resource_slots=ResourceSlot.from_user_input(
                        {"cpu": "4", "mem": "8g"}, None
                    ),
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                    resource_policy=test_project_resource_policy,
                )
            )
            await VirtualEntitySeeder().provision(session, ProjectEntityType(), project_id)
            await session.commit()
        return project_id

    @pytest.fixture
    async def other_domain_user(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        other_domain: DomainFixtureData,
        other_domain_project: ProjectID,
        default_user_resource_policy: str,
        test_password_info: PasswordInfo,
    ) -> UserID:
        """A user of another domain, in the project of that domain."""
        user_id = UserID(uuid.uuid4())
        async with db_with_cleanup.begin_session() as session:
            session.add(
                UserRow(
                    uuid=user_id,
                    username=f"otheruser-{user_id.hex[:8]}",
                    email=f"other-{user_id.hex[:8]}@example.com",
                    password=test_password_info,
                    need_password_change=False,
                    full_name="Other User",
                    description="User of another domain",
                    status=UserStatus.ACTIVE,
                    status_info="active",
                    domain_name=other_domain.domain_name,
                    role=UserRole.USER,
                    resource_policy=default_user_resource_policy,
                    domain_id=other_domain.domain_id,
                )
            )
            await VirtualEntitySeeder().provision(session, UserEntityType(), user_id)
            await VirtualEntitySeeder().enroll_user_in_project(
                session, other_domain_project, user_id
            )
            await session.commit()
        return user_id

    @pytest.fixture
    async def domain_admin(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        default_user_resource_policy: str,
        test_password_info: PasswordInfo,
    ) -> UserID:
        user_id = UserID(uuid.uuid4())
        async with db_with_cleanup.begin_session() as session:
            session.add(
                UserRow(
                    uuid=user_id,
                    username=f"domainadmin-{user_id.hex[:8]}",
                    email=f"domainadmin-{user_id.hex[:8]}@example.com",
                    password=test_password_info,
                    need_password_change=False,
                    full_name="Domain Admin",
                    description="Domain admin",
                    status=UserStatus.ACTIVE,
                    status_info="active",
                    domain_name=test_domain.domain_name,
                    role=UserRole.ADMIN,
                    resource_policy=default_user_resource_policy,
                    domain_id=test_domain.domain_id,
                )
            )
            await VirtualEntitySeeder().provision(session, UserEntityType(), user_id)
            await session.commit()
        return user_id

    @pytest.fixture
    async def test_user_in_group(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        async with db_with_cleanup.begin_session() as session:
            await VirtualEntitySeeder().enroll_user_in_project(session, group_id, test_user)
            await session.commit()

    @pytest.fixture
    def template_repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> TemplateRepository:
        return TemplateRepository(
            db=db_with_cleanup, ops_provider=ShareOpsProvider(db_with_cleanup)
        )

    # =========================================================================
    # Task Template CRUD Tests
    # =========================================================================

    async def test_create_task_templates_single(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        items = [
            {
                "id": template_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "test-task-template",
                "template": {"apiVersion": "v1", "kind": "taskTemplate"},
            }
        ]

        results = await template_repository.create_task_templates(test_domain.domain_name, items)

        assert len(results) == 1
        assert results[0]["id"] == template_id
        assert results[0]["user"] == str(test_user)

    async def test_create_task_templates_batch(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        items = [
            {
                "id": uuid.uuid4().hex,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": f"task-template-{i}",
                "template": {"apiVersion": "v1", "kind": "taskTemplate"},
            }
            for i in range(3)
        ]

        results = await template_repository.create_task_templates(test_domain.domain_name, items)

        assert len(results) == 3
        for result in results:
            assert result["user"] == str(test_user)

    async def test_create_task_templates_is_created_in_owner_and_project(
        self,
        template_repository: TemplateRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        items = [
            {
                "id": template_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "in-graph",
                "template": {"apiVersion": "v1", "kind": "taskTemplate"},
            }
        ]

        await template_repository.create_task_templates(test_domain.domain_name, items)

        assert await _owning_scopes(db_with_cleanup, template_id) == {
            (UserEntityType().name(), test_user),
            (ProjectEntityType().name(), group_id),
        }

    async def test_create_cluster_template_is_created_in_owner_and_project(
        self,
        template_repository: TemplateRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group

        template_id = await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "cluster-in-graph", {"apiVersion": "v1"}
        )

        assert await _owning_scopes(db_with_cleanup, template_id) == {
            (UserEntityType().name(), test_user),
            (ProjectEntityType().name(), group_id),
        }

    async def test_get_task_template_exists(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        template_data = {"apiVersion": "v1", "kind": "taskTemplate", "spec": {"image": "python"}}
        items = [
            {
                "id": template_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "my-template",
                "template": template_data,
            }
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)

        result = await template_repository.get_task_template(template_id)

        assert result is not None
        assert result["name"] == "my-template"
        assert result["user_uuid"] == test_user
        assert result["group_id"] == group_id
        assert result["template"] == template_data

    async def test_get_task_template_not_found(
        self,
        template_repository: TemplateRepository,
    ) -> None:
        result = await template_repository.get_task_template(uuid.uuid4().hex)
        assert result is None

    async def test_task_template_exists_true(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        items = [
            {
                "id": template_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "exists-check",
                "template": {"apiVersion": "v1"},
            }
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)

        assert await template_repository.task_template_exists(template_id) is True

    async def test_task_template_exists_false(
        self,
        template_repository: TemplateRepository,
    ) -> None:
        assert await template_repository.task_template_exists(uuid.uuid4().hex) is False

    async def test_list_task_templates(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, group_name = test_group
        items = [
            {
                "id": uuid.uuid4().hex,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": f"list-task-{i}",
                "template": {"apiVersion": "v1", "kind": "taskTemplate"},
            }
            for i in range(2)
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)

        entries = await template_repository.list_task_templates(test_user)

        assert len(entries) == 2
        for entry in entries:
            assert entry["is_owner"] is True
            assert entry["user"] == str(test_user)
            assert entry["group"] == str(group_id)
            assert entry["group_name"] == group_name

    async def test_list_task_templates_empty(
        self,
        template_repository: TemplateRepository,
    ) -> None:
        entries = await template_repository.list_task_templates(uuid.uuid4())
        assert entries == []

    async def test_list_task_templates_only_active(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        active_id = uuid.uuid4().hex
        deleted_id = uuid.uuid4().hex
        items = [
            {
                "id": active_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "active-template",
                "template": {"apiVersion": "v1", "kind": "taskTemplate"},
            },
            {
                "id": deleted_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "deleted-template",
                "template": {"apiVersion": "v1", "kind": "taskTemplate"},
            },
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)
        await template_repository.soft_delete_template(deleted_id, TemplateType.TASK)

        entries = await template_repository.list_task_templates(test_user)

        assert len(entries) == 1
        assert entries[0]["id"].hex == active_id

    async def test_update_task_template(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        items = [
            {
                "id": template_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "original",
                "template": {"apiVersion": "v1"},
            }
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)

        new_template = {"apiVersion": "v2", "updated": True}
        rowcount = await template_repository.update_task_template(
            template_id, group_id, test_user, "updated-name", new_template
        )

        assert rowcount == 1
        result = await template_repository.get_task_template(template_id)
        assert result is not None
        assert result["name"] == "updated-name"
        assert result["template"] == new_template

    async def test_update_task_template_moves_to_new_project(
        self,
        template_repository: TemplateRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
        other_group: uuid.UUID,
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        items = [
            {
                "id": template_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "movable",
                "template": {"apiVersion": "v1"},
            }
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)

        await template_repository.update_task_template(
            template_id, other_group, test_user, "movable", {"apiVersion": "v1"}
        )

        assert await _owning_scopes(db_with_cleanup, template_id) == {
            (UserEntityType().name(), test_user),
            (ProjectEntityType().name(), other_group),
        }

    async def test_update_task_template_moves_to_new_owner(
        self,
        template_repository: TemplateRepository,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_superadmin: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        items = [
            {
                "id": template_id,
                "user_uuid": test_superadmin,
                "group_id": group_id,
                "name": "movable",
                "template": {"apiVersion": "v1"},
            }
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)

        await template_repository.update_task_template(
            template_id, group_id, test_user, "movable", {"apiVersion": "v1"}
        )

        result = await template_repository.get_task_template(template_id)
        assert result is not None
        assert result["user_uuid"] == test_user
        assert await _owning_scopes(db_with_cleanup, template_id) == {
            (UserEntityType().name(), test_user),
            (ProjectEntityType().name(), group_id),
        }

    async def test_update_task_template_keeps_the_owner_when_the_move_fails(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_superadmin: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        items = [
            {
                "id": template_id,
                "user_uuid": test_superadmin,
                "group_id": group_id,
                "name": "original",
                "template": {"apiVersion": "v1"},
            }
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)

        with patch.object(V2ShareWriteOps, "transfer", AsyncMock(side_effect=GenericForbidden)):
            with pytest.raises(GenericForbidden):
                await template_repository.update_task_template(
                    template_id, group_id, test_user, "renamed", {"apiVersion": "v2"}
                )

        result = await template_repository.get_task_template(template_id)
        assert result is not None
        assert result["user_uuid"] == test_superadmin
        assert result["name"] == "original"

    async def test_update_task_template_nonexistent(
        self,
        template_repository: TemplateRepository,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        rowcount = await template_repository.update_task_template(
            uuid.uuid4().hex, group_id, test_user, "name", {"data": True}
        )
        assert rowcount == 0

    # =========================================================================
    # Soft Delete Tests
    # =========================================================================

    async def test_soft_delete_task_template(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = uuid.uuid4().hex
        items = [
            {
                "id": template_id,
                "user_uuid": test_user,
                "group_id": group_id,
                "name": "to-delete",
                "template": {"apiVersion": "v1"},
            }
        ]
        await template_repository.create_task_templates(test_domain.domain_name, items)

        rowcount = await template_repository.soft_delete_template(template_id, TemplateType.TASK)

        assert rowcount == 1
        assert await template_repository.task_template_exists(template_id) is False

    async def test_soft_delete_nonexistent(
        self,
        template_repository: TemplateRepository,
    ) -> None:
        rowcount = await template_repository.soft_delete_template(
            uuid.uuid4().hex, TemplateType.TASK
        )
        assert rowcount == 0

    # =========================================================================
    # Cluster Template CRUD Tests
    # =========================================================================

    async def test_create_cluster_template(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_data = {"apiVersion": "v1", "kind": "clusterTemplate", "spec": {"nodes": []}}

        template_id = await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "cluster-1", template_data
        )

        assert isinstance(template_id, str)
        assert len(template_id) == 32  # hex UUID

    async def test_get_cluster_template_exists(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_data = {"apiVersion": "v1", "kind": "clusterTemplate", "nodes": ["master"]}
        template_id = await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "cluster-get", template_data
        )

        result = await template_repository.get_cluster_template(template_id)

        assert result is not None
        assert result == template_data

    async def test_get_cluster_template_not_found(
        self,
        template_repository: TemplateRepository,
    ) -> None:
        result = await template_repository.get_cluster_template(uuid.uuid4().hex)
        assert result is None

    async def test_cluster_template_exists_true(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "exists-check", {"data": True}
        )

        assert await template_repository.cluster_template_exists(template_id) is True

    async def test_cluster_template_exists_false(
        self,
        template_repository: TemplateRepository,
    ) -> None:
        assert await template_repository.cluster_template_exists(uuid.uuid4().hex) is False

    async def test_list_cluster_templates_all(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, group_name = test_group
        for i in range(2):
            await template_repository.create_cluster_template(
                test_domain.domain_name, group_id, test_user, f"cluster-{i}", {"data": i}
            )

        entries = await template_repository.list_cluster_templates_all(test_user)

        assert len(entries) == 2
        for entry in entries:
            assert entry["is_owner"] is True
            assert entry["user"] == str(test_user)
            assert entry["group"] == str(group_id)
            assert entry["group_name"] == group_name

    async def test_list_cluster_templates_all_empty(
        self,
        template_repository: TemplateRepository,
    ) -> None:
        entries = await template_repository.list_cluster_templates_all(uuid.uuid4())
        assert entries == []

    async def test_update_cluster_template(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "original", {"v": 1}
        )

        new_data = {"v": 2, "updated": True}
        rowcount = await template_repository.update_cluster_template(
            template_id, new_data, "updated-cluster"
        )

        assert rowcount == 1
        result = await template_repository.get_cluster_template(template_id)
        assert result == new_data

    async def test_update_cluster_template_nonexistent(
        self,
        template_repository: TemplateRepository,
    ) -> None:
        rowcount = await template_repository.update_cluster_template(
            uuid.uuid4().hex, {"v": 1}, "name"
        )
        assert rowcount == 0

    async def test_soft_delete_cluster_template(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        template_id = await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "to-delete", {"data": True}
        )

        rowcount = await template_repository.soft_delete_template(template_id, TemplateType.CLUSTER)

        assert rowcount == 1
        assert await template_repository.cluster_template_exists(template_id) is False

    # =========================================================================
    # list_accessible_templates Tests
    # =========================================================================

    async def test_list_accessible_task_templates_leave_out_what_the_user_cannot_see(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_superadmin: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        own_template = {"apiVersion": "v1", "kind": "taskTemplate"}
        own_template_id = uuid.uuid4().hex
        await template_repository.create_task_templates(
            test_domain.domain_name,
            [
                {
                    "id": own_template_id,
                    "user_uuid": test_user,
                    "group_id": group_id,
                    "name": "own-task",
                    "template": own_template,
                },
                {
                    "id": uuid.uuid4().hex,
                    "user_uuid": test_superadmin,
                    "group_id": group_id,
                    "name": "task-of-a-project-the-user-is-not-in",
                    "template": {"apiVersion": "v1", "kind": "taskTemplate"},
                },
            ],
        )
        await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "own-cluster", {"data": True}
        )

        entries = await template_repository.list_accessible_templates(
            TemplateType.TASK, test_user, UserRole.USER, test_domain.domain_name, ["user", "group"]
        )

        assert [entry["id"].hex for entry in entries] == [own_template_id]
        assert entries[0]["type"] == TemplateType.TASK
        assert entries[0]["template"] == own_template

    async def test_list_accessible_task_templates_include_a_project_the_user_is_in(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_superadmin: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
    ) -> None:
        group_id, group_name = test_group
        project_template = {"apiVersion": "v1", "kind": "taskTemplate"}
        await template_repository.create_task_templates(
            test_domain.domain_name,
            [
                {
                    "id": uuid.uuid4().hex,
                    "user_uuid": test_superadmin,
                    "group_id": group_id,
                    "name": "task-of-the-project",
                    "template": project_template,
                },
            ],
        )

        entries = await template_repository.list_accessible_templates(
            TemplateType.TASK, test_user, UserRole.USER, test_domain.domain_name, ["user", "group"]
        )

        assert len(entries) == 1
        assert entries[0]["group_name"] == group_name
        assert entries[0]["is_owner"] is False
        assert entries[0]["type"] == TemplateType.TASK
        assert entries[0]["template"] == project_template

    async def test_list_accessible_user_templates(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        """User-type templates are owned by the user."""
        group_id, _ = test_group
        await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "my-cluster", {"data": True}
        )

        entries = await template_repository.list_accessible_templates(
            TemplateType.CLUSTER, test_user, UserRole.USER, test_domain.domain_name, ["user"]
        )

        assert len(entries) == 1
        assert entries[0]["is_owner"] is True
        assert entries[0]["name"] == "my-cluster"

    async def test_list_accessible_group_templates(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_superadmin: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
    ) -> None:
        """Group-type templates from groups the user belongs to (excluding own)."""
        group_id, group_name = test_group
        # Create a template owned by superadmin, visible via group
        await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_superadmin, "admin-cluster", {"data": True}
        )

        entries = await template_repository.list_accessible_templates(
            TemplateType.CLUSTER,
            test_user,
            UserRole.USER,
            test_domain.domain_name,
            ["user", "group"],
        )

        group_entries = [e for e in entries if e["group_name"] == group_name]
        assert len(group_entries) == 1
        assert group_entries[0]["is_owner"] is False

    async def test_list_accessible_with_group_id_filter(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        await template_repository.create_cluster_template(
            test_domain.domain_name, group_id, test_user, "filtered", {"data": True}
        )

        # Filter by the correct group
        entries = await template_repository.list_accessible_templates(
            TemplateType.CLUSTER,
            test_user,
            UserRole.USER,
            test_domain.domain_name,
            ["user"],
            group_id_filter=group_id,
        )
        assert len(entries) == 1

        # Filter by a different group
        entries = await template_repository.list_accessible_templates(
            TemplateType.CLUSTER,
            test_user,
            UserRole.USER,
            test_domain.domain_name,
            ["user"],
            group_id_filter=uuid.uuid4(),
        )
        assert len(entries) == 0

    # =========================================================================
    # resolve_owner Tests
    # =========================================================================

    async def test_resolve_owner_self(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_keypair: str,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
    ) -> None:
        """When no owner_access_key override, resolves to the requester."""
        group_uuid, _ = test_group
        owner_uuid, project_id = await template_repository.resolve_owner(
            requester_uuid=test_user,
            requester_access_key=test_keypair,
            requester_role=UserRole.USER,
            requester_domain=test_domain.domain_name,
            requesting_domain=test_domain.domain_name,
            requesting_project_id=ProjectID(group_uuid),
        )

        assert owner_uuid == test_user
        assert project_id == ProjectID(group_uuid)

    async def test_resolve_owner_invalid_domain(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_keypair: str,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
    ) -> None:
        """Regular user cannot set domain different from their own."""
        group_uuid, _ = test_group
        with pytest.raises(InvalidAPIParameters, match="domain"):
            await template_repository.resolve_owner(
                requester_uuid=test_user,
                requester_access_key=test_keypair,
                requester_role=UserRole.USER,
                requester_domain=test_domain.domain_name,
                requesting_domain="other-domain",
                requesting_project_id=ProjectID(group_uuid),
            )

    async def test_resolve_owner_invalid_group(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_keypair: str,
    ) -> None:
        """Project the user has no membership in raises InvalidAPIParameters."""
        with pytest.raises(InvalidAPIParameters, match="group"):
            await template_repository.resolve_owner(
                requester_uuid=test_user,
                requester_access_key=test_keypair,
                requester_role=UserRole.USER,
                requester_domain=test_domain.domain_name,
                requesting_domain=test_domain.domain_name,
                requesting_project_id=ProjectID(uuid.uuid4()),
            )

    # =========================================================================
    # check_item_owners Tests
    # =========================================================================

    async def test_check_item_owners_admin_may_name_a_member_of_the_same_domain(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        domain_admin: UserID,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
    ) -> None:
        group_id, _ = test_group
        await template_repository.check_item_owners(
            requester_uuid=domain_admin,
            requester_role=UserRole.ADMIN,
            requester_domain=test_domain.domain_name,
            requesting_domain=test_domain.domain_name,
            owners=[(UserID(test_user), ProjectID(group_id))],
        )

    async def test_check_item_owners_admin_may_not_name_a_user_of_another_domain(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        domain_admin: UserID,
        other_domain_user: UserID,
        other_domain_project: ProjectID,
    ) -> None:
        with pytest.raises(GenericForbidden):
            await template_repository.check_item_owners(
                requester_uuid=domain_admin,
                requester_role=UserRole.ADMIN,
                requester_domain=test_domain.domain_name,
                requesting_domain=test_domain.domain_name,
                owners=[(other_domain_user, other_domain_project)],
            )

    async def test_check_item_owners_admin_may_not_name_a_project_of_another_domain(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        domain_admin: UserID,
        other_domain_project: ProjectID,
    ) -> None:
        with pytest.raises(GenericForbidden):
            await template_repository.check_item_owners(
                requester_uuid=domain_admin,
                requester_role=UserRole.ADMIN,
                requester_domain=test_domain.domain_name,
                requesting_domain=test_domain.domain_name,
                owners=[(domain_admin, other_domain_project)],
            )

    async def test_check_item_owners_admin_may_not_name_a_superadmin(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        domain_admin: UserID,
        test_superadmin: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        with pytest.raises(GenericForbidden):
            await template_repository.check_item_owners(
                requester_uuid=domain_admin,
                requester_role=UserRole.ADMIN,
                requester_domain=test_domain.domain_name,
                requesting_domain=test_domain.domain_name,
                owners=[(UserID(test_superadmin), ProjectID(group_id))],
            )

    async def test_check_item_owners_user_may_not_name_another_user(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        domain_admin: UserID,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
    ) -> None:
        group_id, _ = test_group
        with pytest.raises(GenericForbidden):
            await template_repository.check_item_owners(
                requester_uuid=UserID(test_user),
                requester_role=UserRole.USER,
                requester_domain=test_domain.domain_name,
                requesting_domain=test_domain.domain_name,
                owners=[(domain_admin, ProjectID(group_id))],
            )

    async def test_check_item_owners_user_may_name_themselves_in_their_project(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
    ) -> None:
        group_id, _ = test_group
        await template_repository.check_item_owners(
            requester_uuid=UserID(test_user),
            requester_role=UserRole.USER,
            requester_domain=test_domain.domain_name,
            requesting_domain=test_domain.domain_name,
            owners=[(UserID(test_user), ProjectID(group_id))],
        )

    async def test_check_item_owners_rejects_a_project_the_owner_is_not_in(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
        other_group: uuid.UUID,
    ) -> None:
        with pytest.raises(InvalidAPIParameters, match="group"):
            await template_repository.check_item_owners(
                requester_uuid=UserID(test_user),
                requester_role=UserRole.USER,
                requester_domain=test_domain.domain_name,
                requesting_domain=test_domain.domain_name,
                owners=[(UserID(test_user), ProjectID(other_group))],
            )

    async def test_check_item_owners_rejects_all_when_one_is_rejected(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        domain_admin: UserID,
        test_user: uuid.UUID,
        test_group: tuple[uuid.UUID, str],
        test_user_in_group: None,
        other_domain_user: UserID,
    ) -> None:
        group_id, _ = test_group
        with pytest.raises(GenericForbidden):
            await template_repository.check_item_owners(
                requester_uuid=domain_admin,
                requester_role=UserRole.ADMIN,
                requester_domain=test_domain.domain_name,
                requesting_domain=test_domain.domain_name,
                owners=[
                    (UserID(test_user), ProjectID(group_id)),
                    (other_domain_user, ProjectID(group_id)),
                ],
            )

    async def test_check_item_owners_unknown_user(
        self,
        template_repository: TemplateRepository,
        test_domain: DomainFixtureData,
        domain_admin: UserID,
        test_group: tuple[uuid.UUID, str],
    ) -> None:
        group_id, _ = test_group
        with pytest.raises(InvalidAPIParameters, match="owner"):
            await template_repository.check_item_owners(
                requester_uuid=domain_admin,
                requester_role=UserRole.ADMIN,
                requester_domain=test_domain.domain_name,
                requesting_domain=test_domain.domain_name,
                owners=[(UserID(uuid.uuid4()), ProjectID(group_id))],
            )
