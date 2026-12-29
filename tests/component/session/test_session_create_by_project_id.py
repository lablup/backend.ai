"""``POST /session`` names its project by ``project_id``, a project of any domain."""

from __future__ import annotations

import secrets
from typing import TYPE_CHECKING, Any
from unittest.mock import AsyncMock

import pytest

from ai.backend.client.v2.exceptions import InvalidRequestError
from ai.backend.client.v2.registry import BackendAIClientRegistry
from ai.backend.common.dto.manager.session.request import CreateFromParamsRequest
from ai.backend.common.types import SessionTypes
from ai.backend.manager.types import UserScope

if TYPE_CHECKING:
    from tests.component.conftest import UserFixtureData
    from tests.component.session.conftest import OtherDomainProject


def _request(**fields: Any) -> dict[str, Any]:
    request = CreateFromParamsRequest(
        session_name=f"project-session-{secrets.token_hex(3)}",
        image="python:latest",
        architecture="x86_64",
        session_type=SessionTypes.INTERACTIVE,
        reuse=False,
        enqueue_only=True,
        **fields,
    )
    return request.model_dump(mode="json", exclude_unset=True)


class TestCreateByProjectId:
    async def test_a_superadmin_names_a_project_of_another_domain_by_id_alone(
        self,
        admin_registry: BackendAIClientRegistry,
        admin_user_fixture: UserFixtureData,
        other_domain_project: OtherDomainProject,
        mock_create_session: AsyncMock,
    ) -> None:
        await admin_registry._client._request(
            "POST",
            "/session",
            json=_request(project_id=other_domain_project.project_id),
        )

        mock_create_session.assert_awaited_once()
        user_scope: Any = mock_create_session.call_args.args[2]
        assert isinstance(user_scope, UserScope)
        assert user_scope.user_uuid == admin_user_fixture.user_uuid
        assert user_scope.group_id == other_domain_project.project_id
        assert user_scope.domain_name == other_domain_project.domain_name

    async def test_a_regular_user_may_not_name_a_project_they_are_not_a_member_of_by_id(
        self,
        user_registry: BackendAIClientRegistry,
        other_domain_project: OtherDomainProject,
        mock_create_session: AsyncMock,
    ) -> None:
        with pytest.raises(InvalidRequestError):
            await user_registry._client._request(
                "POST",
                "/session",
                json=_request(project_id=other_domain_project.project_id),
            )

        mock_create_session.assert_not_awaited()
