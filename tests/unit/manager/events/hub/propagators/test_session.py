"""A user and a domain admin get no event of another domain's project, even by its id."""

from __future__ import annotations

import uuid
from typing import Any
from unittest.mock import MagicMock

import pytest

from ai.backend.common.events.hub import WILDCARD
from ai.backend.manager.events.hub.propagators.session import SessionEventPropagator
from ai.backend.manager.models.user.row import UserRole

OWN_DOMAIN = "own-domain"
OTHER_DOMAIN = "other-domain"
USER_ID = uuid.uuid4()
OTHER_PROJECT_ID = uuid.uuid4()


def _propagator(user_role: UserRole, group_id: Any) -> SessionEventPropagator:
    return SessionEventPropagator(
        response=MagicMock(),
        db=MagicMock(),
        filters={
            "user_role": user_role,
            "user_uuid": USER_ID,
            "domain_name": OWN_DOMAIN,
            "group_id": group_id,
            "session_id": WILDCARD,
        },
    )


def _event_of_other_domain_project() -> dict[str, Any]:
    return {
        "domain_name": OTHER_DOMAIN,
        "group_id": OTHER_PROJECT_ID,
        "user_uuid": uuid.uuid4(),
        "session_id": uuid.uuid4(),
    }


class TestEventsOfAnotherDomainsProject:
    @pytest.mark.parametrize("user_role", [UserRole.USER, UserRole.ADMIN])
    async def test_a_user_and_an_admin_get_nothing_by_its_project_id(
        self, user_role: UserRole
    ) -> None:
        propagator = _propagator(user_role, OTHER_PROJECT_ID)

        assert not await propagator._should_send_event(_event_of_other_domain_project())
