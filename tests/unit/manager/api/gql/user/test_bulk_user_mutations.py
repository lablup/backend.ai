from __future__ import annotations

import uuid
from typing import Any, cast
from unittest.mock import AsyncMock, MagicMock

from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.user.types import UserData
from ai.backend.common.dto.manager.v2.user.response import (
    BulkPurgeUsersPayload,
    BulkPurgeUserV2Error,
    DeleteUsersPayload,
)
from ai.backend.manager.api.gql.user.resolver.mutation import (
    admin_bulk_purge_users_v2,
    admin_delete_users_v2,
)
from ai.backend.manager.api.gql.user.types.inputs import (
    BulkPurgeUsersV2InputGQL,
    DeleteUsersInputGQL,
)
from ai.backend.manager.models.user.row import UserRole


def _superadmin() -> UserData:
    return UserData(
        user_id=uuid.uuid4(),
        is_authorized=True,
        is_admin=True,
        is_superadmin=True,
        role=UserRole.SUPERADMIN,
        domain_name="default",
        domain_id=DomainID(uuid.uuid4()),
    )


class TestAdminDeleteUsersV2:
    async def test_delegates_to_one_bulk_call(self) -> None:
        user_ids = [uuid.uuid4(), uuid.uuid4()]
        info = MagicMock()
        info.context.adapters.user.bulk_delete_users = AsyncMock(
            return_value=DeleteUsersPayload(deleted_count=2)
        )
        info.context.adapters.user.delete_user_by_id = AsyncMock()

        with with_user_context(_superadmin()):
            payload = await cast(Any, admin_delete_users_v2).base_resolver(
                info, DeleteUsersInputGQL(user_ids=user_ids)
            )

        info.context.adapters.user.bulk_delete_users.assert_awaited_once_with(user_ids)
        info.context.adapters.user.delete_user_by_id.assert_not_awaited()
        assert payload.deleted_count == 2


class TestAdminBulkPurgeUsersV2:
    async def test_successes_match_purged_users(self) -> None:
        purged = [uuid.uuid4(), uuid.uuid4()]
        failed_id = uuid.uuid4()
        info = MagicMock()
        info.context.adapters.user.bulk_purge_users = AsyncMock(
            return_value=BulkPurgeUsersPayload(
                successes=purged,
                purged_count=len(purged),
                failed=[BulkPurgeUserV2Error(user_id=failed_id, message="busy")],
            )
        )

        with with_user_context(_superadmin()):
            payload = await cast(Any, admin_bulk_purge_users_v2).base_resolver(
                info,
                BulkPurgeUsersV2InputGQL(user_ids=[*purged, failed_id]),
            )

        assert payload.successes == purged
        assert len(payload.successes) == payload.purged_count == 2
        assert [error.user_id for error in payload.failed] == [failed_id]
