"""Who may take back or change the shares of a vfolder through `VfolderRepository`."""

from __future__ import annotations

from collections.abc import AsyncGenerator
from uuid import UUID, uuid4

import pytest
import sqlalchemy as sa

from ai.backend.common.data.user.types import UserData
from ai.backend.common.identifier.vfolder import VFolderUUID
from ai.backend.common.types import BinarySize, ResourceSlot, VFolderHostPermissionMap
from ai.backend.manager.errors.storage import VFolderNotFound
from ai.backend.manager.models.domain import DomainRow
from ai.backend.manager.models.group import GroupRow, ProjectType
from ai.backend.manager.models.hasher.types import PasswordInfo
from ai.backend.manager.models.keypair import KeyPairRow
from ai.backend.manager.models.rbac_models import RoleRow, UserRoleRow
from ai.backend.manager.models.resource_policy import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.scaling_group import ScalingGroupRow
from ai.backend.manager.models.user import PasswordHashAlgorithm, UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder import (
    VFolderOperationStatus,
    VFolderOwnershipType,
    VFolderPermission,
    VFolderPermissionRow,
    VFolderRow,
)
from ai.backend.manager.repositories.vfolder.repository import VfolderRepository
from ai.backend.testutils.db import with_tables

DOMAIN_NAME = "test-domain-share-manage"
ADMIN_ROLES = frozenset({UserRole.ADMIN, UserRole.SUPERADMIN})


def _requester(user_id: UUID, role: UserRole, domain_name: str = DOMAIN_NAME) -> UserData:
    return UserData(
        user_id=user_id,
        is_authorized=True,
        is_admin=role in ADMIN_ROLES,
        is_superadmin=role == UserRole.SUPERADMIN,
        role=role,
        domain_name=domain_name,
    )


async def _add_user(db: ExtendedAsyncSAEngine, resource_policy: str) -> UUID:
    user_id = uuid4()
    async with db.begin_session() as sess:
        sess.add(
            UserRow(
                uuid=user_id,
                username=f"user-{user_id.hex[:8]}",
                email=f"{user_id.hex[:8]}@example.com",
                password=PasswordInfo(
                    password="dummy",
                    algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                    rounds=600_000,
                    salt_size=32,
                ),
                need_password_change=False,
                status=UserStatus.ACTIVE,
                status_info="active",
                domain_name=DOMAIN_NAME,
                role=UserRole.USER,
                resource_policy=resource_policy,
            )
        )
        await sess.flush()
    return user_id


async def _shares(
    db: ExtendedAsyncSAEngine, vfolder_id: VFolderUUID
) -> dict[UUID, VFolderPermission | None]:
    async with db.begin_readonly_session_read_committed() as sess:
        rows = await sess.execute(
            sa.select(VFolderPermissionRow.user, VFolderPermissionRow.permission).where(
                VFolderPermissionRow.vfolder == vfolder_id
            )
        )
        return {row.user: row.permission for row in rows}


@pytest.fixture
async def db(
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
            VFolderRow,
            VFolderPermissionRow,
        ],
    ):
        yield database_connection


@pytest.fixture
async def user_resource_policy(db: ExtendedAsyncSAEngine) -> str:
    """The test domain and a user resource policy in it."""
    name = f"user-{uuid4().hex[:8]}"
    async with db.begin_session() as sess:
        sess.add(
            DomainRow(
                name=DOMAIN_NAME,
                description="",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts=VFolderHostPermissionMap(),
                allowed_docker_registries=[],
            )
        )
        sess.add(
            UserResourcePolicyRow(
                name=name,
                max_vfolder_count=10,
                max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                max_session_count_per_model_session=5,
                max_customized_image_count=3,
            )
        )
        await sess.flush()
    return name


@pytest.fixture
async def owner(db: ExtendedAsyncSAEngine, user_resource_policy: str) -> UUID:
    return await _add_user(db, user_resource_policy)


@pytest.fixture
async def rw_recipient(db: ExtendedAsyncSAEngine, user_resource_policy: str) -> UUID:
    return await _add_user(db, user_resource_policy)


@pytest.fixture
async def ro_recipient(db: ExtendedAsyncSAEngine, user_resource_policy: str) -> UUID:
    return await _add_user(db, user_resource_policy)


class TestShareManagement:
    """A user folder is shared read-write with one user and read-only with another.

    Every case asks to take back the read-only share and raise the read-write share to
    read-write-delete, and reads back which shares are left.
    """

    @pytest.fixture
    async def vfolder(
        self,
        db: ExtendedAsyncSAEngine,
        owner: UUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
    ) -> VFolderUUID:
        vfolder_id = VFolderUUID(uuid4())
        async with db.begin_session() as sess:
            sess.add(
                VFolderRow(
                    id=vfolder_id,
                    name=f"vf-{vfolder_id.hex[:8]}",
                    host="local",
                    domain_name=DOMAIN_NAME,
                    quota_scope_id=f"user:{owner}",
                    ownership_type=VFolderOwnershipType.USER,
                    user=owner,
                    group=None,
                    creator="owner@example.com",
                    creator_id=owner,
                    unmanaged_path=None,
                    cloneable=False,
                    status=VFolderOperationStatus.READY,
                )
            )
            await sess.flush()
            sess.add_all([
                VFolderPermissionRow(
                    permission=VFolderPermission.READ_WRITE, vfolder=vfolder_id, user=rw_recipient
                ),
                VFolderPermissionRow(
                    permission=VFolderPermission.READ_ONLY, vfolder=vfolder_id, user=ro_recipient
                ),
            ])
            await sess.flush()
        return vfolder_id

    async def _take_back_ro_and_raise_rw(
        self,
        db: ExtendedAsyncSAEngine,
        vfolder_id: UUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
        requester: UserData,
    ) -> None:
        await VfolderRepository(db).update_vfolder_sharing_status(
            vfolder_id,
            [ro_recipient],
            [(rw_recipient, VFolderPermission.RW_DELETE)],
            requester,
        )

    @pytest.mark.parametrize(
        "role",
        [UserRole.SUPERADMIN, UserRole.ADMIN],
        ids=["superadmin", "domain-admin"],
    )
    async def test_an_admin_changes_the_shares(
        self,
        db: ExtendedAsyncSAEngine,
        vfolder: VFolderUUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
        role: UserRole,
    ) -> None:
        await self._take_back_ro_and_raise_rw(
            db, vfolder, rw_recipient, ro_recipient, _requester(uuid4(), role)
        )

        assert await _shares(db, vfolder) == {rw_recipient: VFolderPermission.RW_DELETE}

    async def test_the_owner_changes_the_shares(
        self,
        db: ExtendedAsyncSAEngine,
        vfolder: VFolderUUID,
        owner: UUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
    ) -> None:
        await self._take_back_ro_and_raise_rw(
            db, vfolder, rw_recipient, ro_recipient, _requester(owner, UserRole.USER)
        )

        assert await _shares(db, vfolder) == {rw_recipient: VFolderPermission.RW_DELETE}

    async def test_a_read_write_recipient_changes_no_share(
        self,
        db: ExtendedAsyncSAEngine,
        vfolder: VFolderUUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
    ) -> None:
        with pytest.raises(VFolderNotFound):
            await self._take_back_ro_and_raise_rw(
                db, vfolder, rw_recipient, ro_recipient, _requester(rw_recipient, UserRole.USER)
            )

        assert await _shares(db, vfolder) == {
            rw_recipient: VFolderPermission.READ_WRITE,
            ro_recipient: VFolderPermission.READ_ONLY,
        }

    async def test_an_admin_of_another_domain_changes_no_share(
        self,
        db: ExtendedAsyncSAEngine,
        vfolder: VFolderUUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
    ) -> None:
        with pytest.raises(VFolderNotFound):
            await self._take_back_ro_and_raise_rw(
                db,
                vfolder,
                rw_recipient,
                ro_recipient,
                _requester(uuid4(), UserRole.ADMIN, domain_name="other-domain"),
            )

        assert await _shares(db, vfolder) == {
            rw_recipient: VFolderPermission.READ_WRITE,
            ro_recipient: VFolderPermission.READ_ONLY,
        }

    async def test_a_missing_folder_is_not_found(
        self,
        db: ExtendedAsyncSAEngine,
        owner: UUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
    ) -> None:
        with pytest.raises(VFolderNotFound):
            await self._take_back_ro_and_raise_rw(
                db, uuid4(), rw_recipient, ro_recipient, _requester(owner, UserRole.USER)
            )

    async def test_a_read_write_recipient_takes_back_no_single_share(
        self,
        db: ExtendedAsyncSAEngine,
        vfolder: VFolderUUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
    ) -> None:
        with pytest.raises(VFolderNotFound):
            await VfolderRepository(db).revoke_vfolder_permission(
                vfolder, ro_recipient, _requester(rw_recipient, UserRole.USER)
            )

        assert ro_recipient in await _shares(db, vfolder)

    async def test_a_read_write_recipient_changes_no_single_mount_level(
        self,
        db: ExtendedAsyncSAEngine,
        vfolder: VFolderUUID,
        rw_recipient: UUID,
        ro_recipient: UUID,
    ) -> None:
        with pytest.raises(VFolderNotFound):
            await VfolderRepository(db).update_invited_vfolder_mount_permission(
                vfolder,
                ro_recipient,
                VFolderPermission.RW_DELETE,
                _requester(rw_recipient, UserRole.USER),
            )

        assert (await _shares(db, vfolder))[ro_recipient] == VFolderPermission.READ_ONLY


class TestProjectFolderShareManagement:
    """A project folder shared read-only with one user: only admins manage its shares."""

    @pytest.fixture
    async def project_vfolder(self, db: ExtendedAsyncSAEngine, ro_recipient: UUID) -> VFolderUUID:
        project_id = uuid4()
        policy = f"proj-{project_id.hex[:8]}"
        vfolder_id = VFolderUUID(uuid4())
        async with db.begin_session() as sess:
            sess.add(
                ProjectResourcePolicyRow(
                    name=policy,
                    max_vfolder_count=10,
                    max_quota_scope_size=BinarySize.finite_from_str("10GiB"),
                    max_network_count=5,
                )
            )
            await sess.flush()
            sess.add(
                GroupRow(
                    id=project_id,
                    name=policy,
                    domain_name=DOMAIN_NAME,
                    resource_policy=policy,
                    description="",
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                    type=ProjectType.GENERAL,
                )
            )
            await sess.flush()
            sess.add(
                VFolderRow(
                    id=vfolder_id,
                    name=f"vf-{vfolder_id.hex[:8]}",
                    host="local",
                    domain_name=DOMAIN_NAME,
                    quota_scope_id=f"project:{project_id}",
                    ownership_type=VFolderOwnershipType.GROUP,
                    user=None,
                    group=project_id,
                    creator="creator@example.com",
                    creator_id=None,
                    unmanaged_path=None,
                    cloneable=False,
                    status=VFolderOperationStatus.READY,
                )
            )
            await sess.flush()
            sess.add(
                VFolderPermissionRow(
                    permission=VFolderPermission.READ_ONLY, vfolder=vfolder_id, user=ro_recipient
                )
            )
            await sess.flush()
        return vfolder_id

    async def test_a_user_changes_no_share(
        self, db: ExtendedAsyncSAEngine, project_vfolder: VFolderUUID, ro_recipient: UUID
    ) -> None:
        with pytest.raises(VFolderNotFound):
            await VfolderRepository(db).update_vfolder_sharing_status(
                project_vfolder, [ro_recipient], [], _requester(uuid4(), UserRole.USER)
            )

        assert await _shares(db, project_vfolder) == {ro_recipient: VFolderPermission.READ_ONLY}

    async def test_a_domain_admin_changes_the_shares(
        self, db: ExtendedAsyncSAEngine, project_vfolder: VFolderUUID, ro_recipient: UUID
    ) -> None:
        await VfolderRepository(db).update_vfolder_sharing_status(
            project_vfolder, [ro_recipient], [], _requester(uuid4(), UserRole.ADMIN)
        )

        assert await _shares(db, project_vfolder) == {}
