"""An import that starts no background task has no task ID."""

from __future__ import annotations

from typing import Any, cast
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest
from strawberry import ID

from ai.backend.common.api_handlers import BodyParam
from ai.backend.common.data.entity.artifact import ArtifactID
from ai.backend.common.data.entity.artifact_revision import ArtifactRevisionID
from ai.backend.common.dto.manager.artifact.request import ImportArtifactsRequest
from ai.backend.common.dto.manager.v2.artifact.response import ArtifactRevisionNode
from ai.backend.common.dto.manager.v2.artifact.types import ArtifactStatus as ArtifactStatusV2
from ai.backend.manager.api.gql.artifact.resolver import import_artifacts
from ai.backend.manager.api.gql.artifact.types import ImportArtifactsInput
from ai.backend.manager.api.rest.artifact.handler import ArtifactHandler
from ai.backend.manager.data.artifact.types import ArtifactRevisionData, ArtifactStatus
from ai.backend.manager.services.artifact.revision.actions.import_revision import (
    ImportArtifactRevisionActionResult,
)

REVISION_ID = uuid4()
TASK_ID = uuid4()


@pytest.mark.parametrize(
    ("task_id", "expected"),
    [(None, None), (TASK_ID, str(TASK_ID))],
    ids=["no-task", "task"],
)
class TestImportTaskID:
    async def test_graphql(self, task_id: UUID | None, expected: str | None) -> None:
        node = ArtifactRevisionNode(
            id=REVISION_ID,
            field_id=REVISION_ID,
            artifact_id=uuid4(),
            version="main",
            status=ArtifactStatusV2.AVAILABLE,
        )
        info = MagicMock()
        info.context.adapters.artifact.import_revision = AsyncMock(return_value=(node, task_id))

        payload = await cast(Any, import_artifacts).base_resolver(
            ImportArtifactsInput(artifact_revision_ids=[ID(str(REVISION_ID))]), info
        )

        assert [task.task_id for task in payload.tasks] == [expected]

    async def test_rest(self, task_id: UUID | None, expected: str | None) -> None:
        revision = ArtifactRevisionData(
            id=ArtifactRevisionID(REVISION_ID),
            artifact_id=ArtifactID(uuid4()),
            version="main",
            readme=None,
            size=None,
            status=ArtifactStatus.AVAILABLE,
            remote_status=None,
            created_at=None,
            updated_at=None,
            digest=None,
            verification_result=None,
        )
        processors = MagicMock()
        processors.import_revision.run = AsyncMock(
            return_value=ImportArtifactRevisionActionResult(result=revision, task_id=task_id)
        )
        handler = ArtifactHandler(artifact=MagicMock(), artifact_revision=processors)
        body = BodyParam(ImportArtifactsRequest).from_body({
            "artifact_revision_ids": [str(REVISION_ID)]
        })

        response = cast(dict[str, Any], (await handler.import_artifacts(body)).to_json)

        assert [task["task_id"] for task in response["tasks"]] == [expected]
