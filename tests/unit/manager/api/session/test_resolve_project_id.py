"""Tests for the project a legacy session creation request names."""

from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.dto.manager.session.request import CreateClusterRequest
from ai.backend.common.exception import BackendAISchemaValidationFailed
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
    async def test_project_id_is_the_project(
        self, handler: SessionHandler, project_processors: MagicMock
    ) -> None:
        project_id = ProjectID(uuid.uuid4())

        resolved = await handler._resolve_project_id("default", "my-project", project_id)

        assert resolved == project_id
        project_processors.lookup.run.assert_not_awaited()

    async def test_group_name_is_looked_up_in_the_domain(
        self, handler: SessionHandler, project_processors: MagicMock
    ) -> None:
        resolved = await handler._resolve_project_id("default", "my-project", None)

        assert resolved == project_processors.lookup.run.return_value.entity_id()
        action = project_processors.lookup.run.await_args.args[0]
        assert action.domain_name == "default"
        assert action.project_name == "my-project"

    async def test_group_name_that_looks_like_a_uuid_stays_a_name(
        self, handler: SessionHandler, project_processors: MagicMock
    ) -> None:
        await handler._resolve_project_id("default", str(uuid.uuid4()), None)

        project_processors.lookup.run.assert_awaited_once()


class TestProjectReferenceInput:
    def test_group_and_project_id_together_are_rejected(self) -> None:
        with pytest.raises(BackendAISchemaValidationFailed):
            CreateClusterRequest.model_validate({
                "session_name": "s1",
                "template_id": str(uuid.uuid4()),
                "group": "my-project",
                "project_id": str(uuid.uuid4()),
            })

    def test_project_id_alone_is_accepted(self) -> None:
        project_id = ProjectID(uuid.uuid4())

        request = CreateClusterRequest.model_validate({
            "session_name": "s1",
            "template_id": str(uuid.uuid4()),
            "project_id": str(project_id),
        })

        assert request.project_id == project_id
