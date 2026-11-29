"""Bulk soft delete of users is all or nothing, run against a real database."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator

import pytest
import sqlalchemy as sa

from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.types import ResourceSlot
from ai.backend.manager.data.secret.types import KeyProviderType
from ai.backend.manager.errors.user import UserNotFound
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.resource_policy.row import UserResourcePolicyRow
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.repositories.ops.v2.resource_policy.provider import (
    ResourcePolicyOpsProvider,
)
from ai.backend.manager.repositories.ops.v2.share.provider import ShareOpsProvider
from ai.backend.manager.repositories.user.repository import UserRepository
from ai.backend.manager.secret.pool import KeyProviderPool
from ai.backend.testutils.db import with_tables


class TestBulkDeleteUsers:
    @pytest.fixture
    async def db(
        self, database_connection: ExtendedAsyncSAEngine
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [DomainRow, UserResourcePolicyRow, UserRow],
        ):
            yield database_connection

    @pytest.fixture
    def repository(self, db: ExtendedAsyncSAEngine) -> UserRepository:
        return UserRepository(
            db=db,
            v2_ops_provider=V2DBOpsProvider(db),
            share_ops_provider=ShareOpsProvider(db),
            policy_ops_provider=ResourcePolicyOpsProvider(db),
            key_provider_pool=KeyProviderPool(
                providers=[], write_provider_type=KeyProviderType.PLAIN
            ),
        )

    @pytest.fixture
    async def user_ids(self, db: ExtendedAsyncSAEngine) -> list[uuid.UUID]:
        domain_id = DomainID(uuid.uuid4())
        domain_name = f"domain-{domain_id.hex[:8]}"
        ids = [uuid.uuid4() for _ in range(3)]
        async with db.begin_session() as session:
            session.add(
                DomainRow(
                    id=domain_id,
                    name=domain_name,
                    description="",
                    is_active=True,
                    total_resource_slots=ResourceSlot(),
                    allowed_vfolder_hosts={},
                    allowed_docker_registries=[],
                    integration_id=None,
                )
            )
            session.add(
                UserResourcePolicyRow(
                    name="policy",
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=10,
                )
            )
            await session.flush()
            for user_id in ids:
                session.add(
                    UserRow(
                        uuid=user_id,
                        username=f"user-{user_id.hex[:8]}",
                        email=f"user-{user_id.hex[:8]}@example.com",
                        password=None,
                        need_password_change=False,
                        full_name="",
                        description="",
                        status=UserStatus.ACTIVE,
                        status_info="",
                        domain_name=domain_name,
                        role=UserRole.USER,
                        resource_policy="policy",
                        allowed_client_ip=None,
                        totp_key=None,
                        domain_id=domain_id,
                    )
                )
        return ids

    async def _statuses(self, db: ExtendedAsyncSAEngine) -> set[UserStatus]:
        async with db.begin_readonly_session() as session:
            rows = await session.scalars(sa.select(UserRow.status))
            return set(rows)

    async def test_all_existing_users_are_deleted(
        self,
        db: ExtendedAsyncSAEngine,
        repository: UserRepository,
        user_ids: list[uuid.UUID],
    ) -> None:
        deleted = await repository.bulk_delete_users_by_uuid_validated(user_ids)

        assert [user.uuid for user in deleted] == user_ids
        assert await self._statuses(db) == {UserStatus.DELETED}

    async def test_missing_user_rolls_back_the_others(
        self,
        db: ExtendedAsyncSAEngine,
        repository: UserRepository,
        user_ids: list[uuid.UUID],
    ) -> None:
        with pytest.raises(UserNotFound):
            await repository.bulk_delete_users_by_uuid_validated([
                user_ids[0],
                uuid.uuid4(),
                user_ids[1],
            ])

        assert await self._statuses(db) == {UserStatus.ACTIVE}
