"""``POST /session`` without a ``domain`` looks the project up in the caller's own domain."""

from __future__ import annotations

import secrets
import uuid
from typing import TYPE_CHECKING, Any
from unittest.mock import AsyncMock

import sqlalchemy as sa
from sqlalchemy.ext.asyncio.engine import AsyncEngine as SAEngine

from ai.backend.client.v2.registry import BackendAIClientRegistry
from ai.backend.common.dto.manager.session.request import CreateFromParamsRequest
from ai.backend.common.types import SessionTypes
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.types import UserScope

if TYPE_CHECKING:
    from tests.component.conftest import UserFixtureData


async def test_a_name_without_a_domain_is_looked_up_in_the_callers_domain(
    admin_registry: BackendAIClientRegistry,
    admin_user_fixture: UserFixtureData,
    db_engine: SAEngine,
    group_fixture: uuid.UUID,
    mock_create_session: AsyncMock,
) -> None:
    async with db_engine.begin() as conn:
        group_name = (
            await conn.execute(
                sa.select(ProjectRow.__table__.c.name).where(
                    ProjectRow.__table__.c.id == group_fixture
                )
            )
        ).scalar_one()
    request = CreateFromParamsRequest(
        session_name=f"fallback-session-{secrets.token_hex(3)}",
        image="python:latest",
        architecture="x86_64",
        session_type=SessionTypes.INTERACTIVE,
        group=str(group_name),
        reuse=False,
        enqueue_only=True,
    )

    await admin_registry._client._request(
        "POST", "/session", json=request.model_dump(mode="json", exclude_unset=True)
    )

    user_scope: Any = mock_create_session.call_args.args[2]
    assert isinstance(user_scope, UserScope)
    assert user_scope.user_uuid == admin_user_fixture.user_uuid
    assert user_scope.group_id == group_fixture
