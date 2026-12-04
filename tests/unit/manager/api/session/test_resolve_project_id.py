"""Tests for the project a legacy session creation request names."""

from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.manager.api.rest.session.handler import SessionHandler


@pytest.fixture
def project_processors() -> MagicMock:
    processors = MagicMock()
    lookup_result = MagicMock()
    lookup_result.entity_id.return_value = uuid.uuid4()
    processors.lookup.run = AsyncMock(return_value=lookup_result)
    return processors


@pytest.fixture
def handler(project_processors: MagicMock) -> SessionHandler:
    return SessionHandler(
        auth=MagicMock(),
        session=MagicMock(),
        project=project_processors,
        user=MagicMock(),
        agent=MagicMock(),
        vfolder=MagicMock(),
        config_provider=MagicMock(),
    )


class TestResolveProjectId:
    async def test_uuid_group_is_the_project_id(
        self, handler: SessionHandler, project_processors: MagicMock
    ) -> None:
        project_id = uuid.uuid4()

        resolved = await handler._resolve_project_id("default", str(project_id))

        assert resolved == project_id
        project_processors.lookup.run.assert_not_awaited()

    async def test_plain_group_is_looked_up_by_name_in_the_domain(
        self, handler: SessionHandler, project_processors: MagicMock
    ) -> None:
        resolved = await handler._resolve_project_id("default", "my-project")

        assert resolved == project_processors.lookup.run.return_value.entity_id()
        action = project_processors.lookup.run.await_args.args[0]
        assert action.domain_name == "default"
        assert action.project_name == "my-project"
