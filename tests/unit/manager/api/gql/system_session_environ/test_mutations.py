from __future__ import annotations

import uuid
from dataclasses import dataclass
from datetime import UTC, datetime
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.system_session_environ import (
    SystemSessionEnvironID,
    SystemSessionEnvironScopeID,
)
from ai.backend.common.dto.manager.v2.system_session_environ.response import (
    CreateSystemSessionEnvironPayload,
    DeleteSystemSessionEnvironPayload,
    RestoreSystemSessionEnvironPayload,
    SystemSessionEnvironNode,
    UpdateSystemSessionEnvironPayload,
)
from ai.backend.common.dto.manager.v2.system_session_environ.types import (
    SystemSessionEnvironScopeInfo,
    SystemSessionEnvironScopeType,
)
from ai.backend.manager.api.gql.system_session_environ import resolver

_ENVIRON_ID = SystemSessionEnvironID(uuid.uuid4())


@dataclass(frozen=True)
class _MutationCase:
    resolver_name: str
    adapter_method: str
    payload_type: type[
        CreateSystemSessionEnvironPayload
        | UpdateSystemSessionEnvironPayload
        | DeleteSystemSessionEnvironPayload
        | RestoreSystemSessionEnvironPayload
    ]
    arguments: dict[str, Any]


class TestSystemSessionEnvironMutations:
    @pytest.fixture
    def info_with_written_row(self, case: _MutationCase) -> MagicMock:
        written_at = datetime(2026, 1, 1, tzinfo=UTC)
        written_row = SystemSessionEnvironNode(
            entity_id=_ENVIRON_ID,
            key="MY_SESSION_ID",
            value_source="session_id",
            scope=SystemSessionEnvironScopeInfo(
                scope_type=SystemSessionEnvironScopeType.PROJECT,
                scope_id=SystemSessionEnvironScopeID(uuid.uuid4()),
            ),
            created_at=written_at,
            updated_at=written_at,
        )
        info = MagicMock()
        setattr(
            info.context.adapters.system_session_environ,
            case.adapter_method,
            AsyncMock(return_value=case.payload_type(system_session_environ=written_row)),
        )
        return info

    @pytest.mark.parametrize(
        "case",
        [
            _MutationCase(
                resolver_name="create_system_session_environ",
                adapter_method="create",
                payload_type=CreateSystemSessionEnvironPayload,
                arguments={"input": MagicMock()},
            ),
            _MutationCase(
                resolver_name="update_system_session_environ",
                adapter_method="update",
                payload_type=UpdateSystemSessionEnvironPayload,
                arguments={"id": _ENVIRON_ID, "input": MagicMock()},
            ),
            _MutationCase(
                resolver_name="delete_system_session_environ",
                adapter_method="delete",
                payload_type=DeleteSystemSessionEnvironPayload,
                arguments={"id": _ENVIRON_ID},
            ),
            _MutationCase(
                resolver_name="restore_system_session_environ",
                adapter_method="restore",
                payload_type=RestoreSystemSessionEnvironPayload,
                arguments={"id": _ENVIRON_ID},
            ),
        ],
        ids=lambda case: case.adapter_method,
    )
    async def test_the_written_row_is_returned(
        self, case: _MutationCase, info_with_written_row: MagicMock
    ) -> None:
        payload = await getattr(resolver, case.resolver_name).base_resolver(
            info=info_with_written_row, **case.arguments
        )

        assert payload.system_session_environ.id == str(_ENVIRON_ID)
        assert payload.system_session_environ.key == "MY_SESSION_ID"
