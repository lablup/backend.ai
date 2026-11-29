"""A notification channel and the rules that use it: no FK joins them, so the specs do."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator

import pytest
import sqlalchemy as sa

from ai.backend.common.data.entity.notification import NotificationChannelID
from ai.backend.common.data.notification import NotificationRuleType
from ai.backend.manager.errors.notification import (
    NotificationChannelInUse,
    NotificationChannelNotFound,
)
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.entity_label.row import EntityLabelRow
from ai.backend.manager.models.entity_share.row import EntityShareRow
from ai.backend.manager.models.notification.creators import NotificationRuleCreator
from ai.backend.manager.models.notification.purgers import NotificationChannelPurger
from ai.backend.manager.models.notification.row import (
    NotificationChannelRow,
    NotificationRuleRow,
)
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.permission.permission import PermissionRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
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
            NotificationChannelRow,
            NotificationRuleRow,
        ],
    ):
        yield global_entity_ids


@pytest.fixture
async def channel_id(db: ExtendedAsyncSAEngine) -> NotificationChannelID:
    channel_id = NotificationChannelID(uuid.uuid4())
    async with db.begin_session() as db_sess:
        db_sess.add(
            NotificationChannelRow(
                id=channel_id,
                name="channel",
                channel_type="webhook",
                config={"url": "http://localhost/hook"},
                enabled=True,
                created_by=uuid.uuid4(),
            )
        )
    return channel_id


def _rule_creator(channel_id: NotificationChannelID) -> NotificationRuleCreator:
    return NotificationRuleCreator(
        name="rule",
        rule_type=NotificationRuleType.SESSION_STARTED,
        channel_id=channel_id,
        message_template="started",
        created_by=uuid.uuid4(),
    )


async def _count(
    db: ExtendedAsyncSAEngine, row_class: type[NotificationChannelRow] | type[NotificationRuleRow]
) -> int:
    async with db.begin_readonly_session() as db_sess:
        return (await db_sess.scalar(sa.select(sa.func.count()).select_from(row_class))) or 0


class TestNotificationChannelPurger:
    async def test_refuses_while_a_rule_uses_the_channel(
        self, db: ExtendedAsyncSAEngine, channel_id: NotificationChannelID
    ) -> None:
        async with V2DBOpsProvider(db).write_ops() as w:
            await w.create_entity(_rule_creator(channel_id))

        with pytest.raises(NotificationChannelInUse):
            async with V2DBOpsProvider(db).write_ops() as w:
                await w.purge_entity(NotificationChannelPurger(channel_id=channel_id))

        assert await _count(db, NotificationChannelRow) == 1

    async def test_removes_a_channel_no_rule_uses(
        self, db: ExtendedAsyncSAEngine, channel_id: NotificationChannelID
    ) -> None:
        async with V2DBOpsProvider(db).write_ops() as w:
            data = await w.purge_entity(NotificationChannelPurger(channel_id=channel_id))
        assert data is not None
        assert await _count(db, NotificationChannelRow) == 0


class TestNotificationRuleCreator:
    async def test_refuses_a_channel_that_does_not_exist(self, db: ExtendedAsyncSAEngine) -> None:
        with pytest.raises(NotificationChannelNotFound):
            async with V2DBOpsProvider(db).write_ops() as w:
                await w.create_entity(_rule_creator(NotificationChannelID(uuid.uuid4())))

        assert await _count(db, NotificationRuleRow) == 0

    async def test_accepts_an_existing_channel(
        self, db: ExtendedAsyncSAEngine, channel_id: NotificationChannelID
    ) -> None:
        async with V2DBOpsProvider(db).write_ops() as w:
            data = await w.create_entity(_rule_creator(channel_id))
        assert data.channel_id == channel_id
