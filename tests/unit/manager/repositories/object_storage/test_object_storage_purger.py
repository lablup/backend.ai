"""The object storage purger refuses while namespaces still point at the storage."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator

import pytest
import sqlalchemy as sa

from ai.backend.common.data.entity.object_storage import ObjectStorageID
from ai.backend.common.data.entity.storage_namespace import StorageNamespaceID
from ai.backend.manager.errors.object_storage import ObjectStorageInUse
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.entity_label.row import EntityLabelRow
from ai.backend.manager.models.entity_share.row import EntityShareRow
from ai.backend.manager.models.object_storage.purgers import ObjectStoragePurger
from ai.backend.manager.models.object_storage.row import ObjectStorageRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.permission.permission import PermissionRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.storage_namespace.row import StorageNamespaceRow
from ai.backend.manager.models.user.row import UserRow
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
from ai.backend.testutils.db import with_tables


@pytest.fixture
async def db(
    global_entity_ids: ExtendedAsyncSAEngine,
) -> AsyncGenerator[ExtendedAsyncSAEngine]:
    async with with_tables(
        global_entity_ids,
        [
            VirtualEntityRow,
            EntityMembershipRow,
            EntityMembershipCapRow,
            EntityMembershipFieldRow,
            ScopeBindingRow,
            DomainRow,
            UserResourcePolicyRow,
            ProjectResourcePolicyRow,
            KeyPairResourcePolicyRow,
            RoleRow,
            PermissionRow,
            UserRoleRow,
            UserRow,
            ProjectRow,
            EntityLabelRow,
            EntityShareRow,
            ObjectStorageRow,
            StorageNamespaceRow,
        ],
    ):
        yield global_entity_ids


@pytest.fixture
async def storage_id(db: ExtendedAsyncSAEngine) -> ObjectStorageID:
    storage_id = ObjectStorageID(uuid.uuid4())
    async with db.begin_session() as db_sess:
        db_sess.add(
            ObjectStorageRow(
                id=storage_id,
                name="storage",
                host="host",
                access_key="ak",
                secret_key="sk",
                endpoint="http://localhost:9000",
                region=None,
            )
        )
    return storage_id


class TestObjectStoragePurger:
    async def test_refuses_while_a_namespace_remains(
        self, db: ExtendedAsyncSAEngine, storage_id: ObjectStorageID
    ) -> None:
        async with db.begin_session() as db_sess:
            db_sess.add(
                StorageNamespaceRow(
                    id=StorageNamespaceID(uuid.uuid4()),
                    storage_id=storage_id,
                    namespace="bucket",
                )
            )

        with pytest.raises(ObjectStorageInUse):
            async with V2DBOpsProvider(db).write_ops() as w:
                await w.purge_entity(ObjectStoragePurger(storage_id=storage_id))

        async with db.begin_readonly_session() as db_sess:
            count = await db_sess.scalar(sa.select(sa.func.count()).select_from(ObjectStorageRow))
        assert count == 1

    async def test_removes_a_storage_without_namespaces(
        self, db: ExtendedAsyncSAEngine, storage_id: ObjectStorageID
    ) -> None:
        async with V2DBOpsProvider(db).write_ops() as w:
            data = await w.purge_entity(ObjectStoragePurger(storage_id=storage_id))
        assert data is not None

        async with db.begin_readonly_session() as db_sess:
            count = await db_sess.scalar(sa.select(sa.func.count()).select_from(ObjectStorageRow))
        assert count == 0
