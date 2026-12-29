"""Runs the migration that marks personal vfolders as owned by their project against a real
database. Static analysis does not reach its SQL."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator, Callable
from dataclasses import dataclass

import pytest
import sqlalchemy as sa
from alembic.migration import MigrationContext
from alembic.operations import Operations

from ai.backend.common.types import QuotaScopeID, ResourceSlot, VFolderHostPermissionMap
from ai.backend.manager.data.vfolder.types import VFolderOperationStatus, VFolderOwnershipType
from ai.backend.manager.models.alembic.versions.c4f8a1d27e63_own_personal_vfolders_by_projects import (
    downgrade,
    upgrade,
)
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import ProjectRow, ProjectType
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow
from ai.backend.testutils.db import with_tables

USER = VFolderOwnershipType.USER
GROUP = VFolderOwnershipType.GROUP


@dataclass(frozen=True)
class _Owned:
    ownership_type: VFolderOwnershipType
    user: uuid.UUID | None
    group: uuid.UUID | None


@dataclass(frozen=True)
class _Seeded:
    owner_id: uuid.UUID
    personal_project_id: uuid.UUID
    team_project_id: uuid.UUID


@pytest.fixture
async def db(database_connection: ExtendedAsyncSAEngine) -> AsyncGenerator[ExtendedAsyncSAEngine]:
    async with with_tables(
        database_connection,
        [
            DomainRow,
            UserResourcePolicyRow,
            ProjectResourcePolicyRow,
            KeyPairResourcePolicyRow,
            UserRow,
            KeyPairRow,
            ProjectRow,
            VFolderRow,
        ],
    ):
        yield database_connection


@pytest.fixture
async def seeded(db: ExtendedAsyncSAEngine) -> _Seeded:
    seeded = _Seeded(uuid.uuid4(), uuid.uuid4(), uuid.uuid4())
    async with db.begin_session() as session:
        session.add(
            DomainRow(
                name="default",
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts=VFolderHostPermissionMap(),
                allowed_docker_registries=[],
                dotfiles=b"",
            )
        )
        session.add(
            ProjectResourcePolicyRow(
                name="default", max_vfolder_count=0, max_quota_scope_size=-1, max_network_count=3
            )
        )
        await session.flush()
        for project_id, name, project_type in (
            (seeded.personal_project_id, "alice", ProjectType.PERSONAL),
            (seeded.team_project_id, "team", ProjectType.GENERAL),
        ):
            session.add(
                ProjectRow(
                    id=project_id,
                    name=name,
                    domain_name="default",
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts=VFolderHostPermissionMap(),
                    resource_policy="default",
                    type=project_type,
                )
            )
    return seeded


async def _add(db: ExtendedAsyncSAEngine, owned: _Owned) -> uuid.UUID:
    vfolder_id = uuid.uuid4()
    async with db.begin_session() as session:
        session.add(
            VFolderRow(
                id=vfolder_id,
                name=f"vf-{vfolder_id.hex[:8]}",
                domain_name="default",
                quota_scope_id=QuotaScopeID.parse(f"user:{uuid.uuid4()}"),
                host="local",
                ownership_type=owned.ownership_type,
                user=owned.user,
                group=owned.group,
                status=VFolderOperationStatus.READY,
            )
        )
    return vfolder_id


async def _read(db: ExtendedAsyncSAEngine, vfolder_id: uuid.UUID) -> tuple[_Owned, str]:
    async with db.begin_readonly_session() as session:
        row = (
            await session.execute(
                sa.select(
                    VFolderRow.ownership_type,
                    VFolderRow.user,
                    VFolderRow.group,
                    VFolderRow.quota_scope_id,
                ).where(VFolderRow.id == vfolder_id)
            )
        ).one()
    return _Owned(row.ownership_type, row.user, row.group), str(row.quota_scope_id)


async def _migrate(db: ExtendedAsyncSAEngine, step: Callable[[], None]) -> None:
    def run(conn: sa.Connection) -> None:
        with Operations.context(MigrationContext.configure(conn)):
            step()

    async with db.begin() as conn:
        await conn.run_sync(run)


class TestOwnPersonalVFoldersByProjects:
    async def test_a_personal_folder_is_owned_by_its_project_and_the_downgrade_undoes_it(
        self, db: ExtendedAsyncSAEngine, seeded: _Seeded
    ) -> None:
        before = _Owned(USER, seeded.owner_id, seeded.personal_project_id)
        vfolder_id = await _add(db, before)
        _, quota_scope = await _read(db, vfolder_id)

        for _ in range(2):  # safe to apply again
            await _migrate(db, upgrade)
        after = _Owned(GROUP, seeded.owner_id, seeded.personal_project_id)
        assert await _read(db, vfolder_id) == (after, quota_scope)

        await _migrate(db, downgrade)
        assert await _read(db, vfolder_id) == (before, quota_scope)

    async def test_other_folders_are_left_alone(
        self, db: ExtendedAsyncSAEngine, seeded: _Seeded
    ) -> None:
        others = [
            _Owned(GROUP, None, seeded.team_project_id),
            _Owned(GROUP, None, seeded.personal_project_id),
            _Owned(USER, seeded.owner_id, None),
        ]
        ids = [await _add(db, owned) for owned in others]

        for step in (upgrade, downgrade):
            await _migrate(db, step)
            assert [(await _read(db, vfolder_id))[0] for vfolder_id in ids] == others
