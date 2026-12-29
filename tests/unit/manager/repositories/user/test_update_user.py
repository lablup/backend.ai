"""Updating a user together with the projects it is on and the policy it is lent, run
against a real database."""

from __future__ import annotations

import asyncio
import uuid
from collections.abc import AsyncGenerator
from dataclasses import dataclass

import pytest
import sqlalchemy as sa
from sqlalchemy import Table

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.data.entity.domain import DomainEntityType, DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.resource_policy import UserResourcePolicyEntityType
from ai.backend.common.data.entity.user import UserEntityType, UserID
from ai.backend.common.types import AccessKey, ResourceSlot, VFolderHostPermissionMap
from ai.backend.manager.data.keypair.types import KeyPairSecrets
from ai.backend.manager.data.secret.types import KeyProviderType
from ai.backend.manager.errors.resource import ModelStoreProjectLeaveError
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.entity_label.row import EntityLabelRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.creators import ProjectCreator
from ai.backend.manager.models.project.row import ProjectRow, ProjectType
from ai.backend.manager.models.rbac_models.permission.permission import PermissionRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.role_permission_preset.row import (
    RolePermissionPresetRow,
)
from ai.backend.manager.models.rbac_models.role_preset.row import RolePresetRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.ssh_keypair.row import SSHKeypairRow
from ai.backend.manager.models.user.creators import UserCreator
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.user.updaters import UserUpdater
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.entity_membership_cap import (
    EntityMembershipCapRow,
)
from ai.backend.manager.models.virtual_entity.entity_membership_field import (
    EntityMembershipFieldRow,
)
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.repositories.ops.v2.resource_policy.provider import (
    ResourcePolicyOpsProvider,
)
from ai.backend.manager.repositories.ops.v2.share.provider import ShareOpsProvider
from ai.backend.manager.repositories.ops.v2.user.provider import UserOpsProvider
from ai.backend.manager.repositories.ops.v2.user.write import FullUserCreator
from ai.backend.manager.repositories.user.repository import UserRepository
from ai.backend.manager.secret.pool import KeyProviderPool
from ai.backend.manager.secret.types import SecretValue
from ai.backend.manager.types import OptionalState
from ai.backend.testutils.db import HasTable, with_tables

_TABLES: list[Table | type[HasTable]] = [
    DomainRow,
    UserResourcePolicyRow,
    ProjectResourcePolicyRow,
    KeyPairResourcePolicyRow,
    RolePresetRow,
    RolePermissionPresetRow,
    RoleRow,
    PermissionRow,
    UserRoleRow,
    UserRow,
    KeyPairRow,
    SSHKeypairRow,
    ProjectRow,
    VirtualEntityRow,
    ScopeBindingRow,
    EntityLabelRow,
    EntityMembershipRow,
    EntityMembershipCapRow,
    EntityMembershipFieldRow,
]

# An update waiting for its own lock never returns, so the wait has to be bounded.
_UPDATE_TIMEOUT_SECONDS = 10


@dataclass(frozen=True)
class _UserOnTheModelStore:
    """A user named ``alice`` under the ``default`` policy, on the model-store project
    alone, with a general project and the ``larger`` policy it may be moved to. Joining
    either project grants its ``member`` role."""

    repository: UserRepository
    user_id: UserID
    model_store: ProjectID
    general: ProjectID


@dataclass(frozen=True)
class _StoredUser:
    username: str
    project_ids: set[uuid.UUID]
    lent_policy_names: set[str]


class TestUpdateUser:
    @pytest.fixture
    async def db(
        self, global_entity_ids: ExtendedAsyncSAEngine
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(global_entity_ids, _TABLES):
            yield global_entity_ids

    @pytest.fixture
    async def user_on_the_model_store(self, db: ExtendedAsyncSAEngine) -> _UserOnTheModelStore:
        domain_id = DomainID(uuid.uuid4())
        domain_name = DomainName("test-domain")
        async with db.begin_session() as session:
            session.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    description="",
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                    allowed_docker_registries=[],
                    dotfiles=b"",
                    integration_id=None,
                )
            )
            for policy_name in ("default", "larger"):
                session.add(
                    UserResourcePolicyRow(
                        name=policy_name,
                        max_vfolder_count=0,
                        max_quota_scope_size=-1,
                        max_session_count_per_model_session=10,
                        max_customized_image_count=10,
                    )
                )
            session.add(
                ProjectResourcePolicyRow(
                    name="default",
                    max_vfolder_count=0,
                    max_quota_scope_size=-1,
                    max_network_count=3,
                )
            )
            session.add(
                KeyPairResourcePolicyRow(
                    name="default",
                    total_resource_slots=ResourceSlot(),
                    max_session_lifetime=0,
                    max_concurrent_sessions=30,
                    max_pending_session_count=None,
                    max_pending_session_resource_slots=None,
                    max_concurrent_sftp_sessions=10,
                    max_containers_per_session=1,
                    idle_timeout=1800,
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                )
            )
            session.add(
                RolePresetRow(name="member", scope_type=ProjectEntityType(), auto_assign=True)
            )
            domain_node = VirtualEntityRow(entity_type=DomainEntityType(), entity_id=domain_id)
            session.add(domain_node)
            await session.flush()
            session.add(
                EntityMembershipRow(
                    virtual_entity_id=domain_node.id, member_entity_id=domain_node.id, capped=False
                )
            )
            session.add(
                ScopeBindingRow(
                    virtual_entity_id=domain_node.id,
                    scope_entity_id=domain_node.id,
                    permission_cap=None,
                )
            )

        async with UserOpsProvider(db).write_ops() as w:
            model_store, general = [
                await w.create_role_managed_entity(
                    ProjectCreator(
                        name=project_type.value,
                        domain_id=domain_id,
                        domain_name=domain_name,
                        type=project_type,
                        resource_policy="default",
                    )
                )
                for project_type in (ProjectType.MODEL_STORE, ProjectType.GENERAL)
            ]
            created = await w.create_user(
                FullUserCreator(
                    user=UserCreator(
                        email="alice@test.local",
                        username="alice",
                        password=PasswordInfo(
                            password="test-password",
                            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                            rounds=1_000,
                            salt_size=32,
                        ),
                        need_password_change=False,
                        domain_id=domain_id,
                    ),
                    keypair_secrets=KeyPairSecrets(
                        access_key=AccessKey("AKALICE"), secret_key=SecretValue("SKALICE")
                    ),
                    keypair_resource_policy="default",
                )
            )
            user_id = UserID(created.user.id)
            await w.join_projects(user_id, domain_id, [])
        return _UserOnTheModelStore(
            repository=UserRepository(
                db=db,
                v2_ops_provider=V2DBOpsProvider(db),
                share_ops_provider=ShareOpsProvider(db),
                policy_ops_provider=ResourcePolicyOpsProvider(db),
                key_provider_pool=KeyProviderPool(
                    providers=[], write_provider_type=KeyProviderType.PLAIN
                ),
            ),
            user_id=user_id,
            model_store=ProjectID(model_store.id),
            general=ProjectID(general.id),
        )

    async def _stored_user(self, db: ExtendedAsyncSAEngine, user_id: UserID) -> _StoredUser:
        user_node = (
            sa
            .select(VirtualEntityRow.id)
            .where(
                VirtualEntityRow.entity_type == UserEntityType(),
                VirtualEntityRow.entity_id == user_id,
            )
            .scalar_subquery()
        )
        async with db.begin_readonly_session() as session:
            username = await session.scalar(
                sa.select(UserRow.username).where(UserRow.uuid == user_id)
            )
            project_ids = await session.scalars(
                sa
                .select(VirtualEntityRow.entity_id)
                .join(
                    EntityMembershipRow,
                    EntityMembershipRow.virtual_entity_id == VirtualEntityRow.id,
                )
                .join(ProjectRow, ProjectRow.id == VirtualEntityRow.entity_id)
                .where(
                    EntityMembershipRow.member_entity_id == user_node,
                    VirtualEntityRow.entity_type == ProjectEntityType(),
                    ProjectRow.type != ProjectType.PERSONAL,
                )
            )
            lent_policy_names = await session.scalars(
                sa
                .select(UserResourcePolicyRow.name)
                .join(VirtualEntityRow, VirtualEntityRow.entity_id == UserResourcePolicyRow.uuid)
                .join(
                    EntityMembershipRow,
                    EntityMembershipRow.member_entity_id == VirtualEntityRow.id,
                )
                .where(
                    EntityMembershipRow.virtual_entity_id == user_node,
                    VirtualEntityRow.entity_type == UserResourcePolicyEntityType(),
                )
            )
            assert username is not None
            return _StoredUser(
                username=username,
                project_ids=set(project_ids),
                lent_policy_names=set(lent_policy_names),
            )

    async def test_username_and_projects_change_together(
        self, db: ExtendedAsyncSAEngine, user_on_the_model_store: _UserOnTheModelStore
    ) -> None:
        situation = user_on_the_model_store

        async with asyncio.timeout(_UPDATE_TIMEOUT_SECONDS):
            await situation.repository.update_user_by_uuid_validated(
                UserUpdater(
                    user_id=situation.user_id,
                    username=OptionalState.update("alice-renamed"),
                    group_ids=OptionalState.update([
                        str(situation.model_store),
                        str(situation.general),
                    ]),
                )
            )

        stored = await self._stored_user(db, situation.user_id)
        assert stored.username == "alice-renamed"
        assert stored.project_ids == {situation.model_store, situation.general}

    async def test_username_and_projects_change_together_in_a_bulk_update(
        self, db: ExtendedAsyncSAEngine, user_on_the_model_store: _UserOnTheModelStore
    ) -> None:
        situation = user_on_the_model_store

        async with asyncio.timeout(_UPDATE_TIMEOUT_SECONDS):
            result = await situation.repository.bulk_update_users_validated([
                UserUpdater(
                    user_id=situation.user_id,
                    username=OptionalState.update("alice-renamed"),
                    group_ids=OptionalState.update([
                        str(situation.model_store),
                        str(situation.general),
                    ]),
                )
            ])

        assert result.failures == []
        stored = await self._stored_user(db, situation.user_id)
        assert stored.username == "alice-renamed"
        assert stored.project_ids == {situation.model_store, situation.general}

    async def test_refused_project_change_keeps_the_username(
        self, db: ExtendedAsyncSAEngine, user_on_the_model_store: _UserOnTheModelStore
    ) -> None:
        situation = user_on_the_model_store

        with pytest.raises(ModelStoreProjectLeaveError):
            await situation.repository.update_user_by_uuid_validated(
                UserUpdater(
                    user_id=situation.user_id,
                    username=OptionalState.update("alice-renamed"),
                    group_ids=OptionalState.update([str(situation.general)]),
                )
            )

        stored = await self._stored_user(db, situation.user_id)
        assert stored.username == "alice"
        assert stored.project_ids == {situation.model_store}

    async def test_new_resource_policy_is_lent_to_the_user(
        self, db: ExtendedAsyncSAEngine, user_on_the_model_store: _UserOnTheModelStore
    ) -> None:
        situation = user_on_the_model_store

        await situation.repository.update_user_by_uuid_validated(
            UserUpdater(user_id=situation.user_id, resource_policy=OptionalState.update("larger"))
        )

        stored = await self._stored_user(db, situation.user_id)
        assert stored.lent_policy_names == {"larger"}
