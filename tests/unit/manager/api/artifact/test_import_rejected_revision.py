"""A rejected revision does not keep the other revisions of the request from being imported."""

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
from ai.backend.manager.errors.artifact import (
    ArtifactImportBadRequestError,
    ArtifactRevisionImportInProgressError,
)
from ai.backend.manager.services.artifact.revision.actions.import_revision import (
    ImportArtifactRevisionAction,
    ImportArtifactRevisionActionResult,
)

FIRST_ID, IN_PROGRESS_ID, FAILED_ID, LAST_ID = (uuid4() for _ in range(4))
REJECTIONS = {
    IN_PROGRESS_ID: ArtifactRevisionImportInProgressError("still being imported"),
    FAILED_ID: ArtifactImportBadRequestError("failed on the remote"),
}


class Importer:
    """Stands in for the adapter of GraphQL and the processor of REST."""

    started: list[UUID]

    def __init__(self) -> None:
        self.started = []

    def _start(self, revision_id: UUID) -> UUID:
        if revision_id in REJECTIONS:
            raise REJECTIONS[revision_id]
        self.started.append(revision_id)
        return uuid4()

    async def import_revision(
        self, artifact_revision_id: UUID, **_: Any
    ) -> tuple[ArtifactRevisionNode, UUID]:
        task_id = self._start(artifact_revision_id)
        node = ArtifactRevisionNode(
            id=artifact_revision_id,
            field_id=artifact_revision_id,
            artifact_id=uuid4(),
            version="main",
            status=ArtifactStatusV2.SCANNED,
        )
        return node, task_id

    async def run(self, action: ImportArtifactRevisionAction) -> ImportArtifactRevisionActionResult:
        task_id = self._start(action.artifact_revision_id)
        revision = ArtifactRevisionData(
            id=ArtifactRevisionID(action.artifact_revision_id),
            artifact_id=ArtifactID(uuid4()),
            version="main",
            readme=None,
            size=None,
            status=ArtifactStatus.SCANNED,
            remote_status=None,
            created_at=None,
            updated_at=None,
            digest=None,
            verification_result=None,
        )
        return ImportArtifactRevisionActionResult(result=revision, task_id=task_id)


async def _import_by_graphql(importer: Importer, revision_ids: list[UUID]) -> None:
    info = MagicMock()
    info.context.adapters.artifact.import_revision = importer.import_revision
    await cast(Any, import_artifacts).base_resolver(
        ImportArtifactsInput(artifact_revision_ids=[ID(str(r)) for r in revision_ids]), info
    )


async def _import_by_rest(importer: Importer, revision_ids: list[UUID]) -> None:
    processors = MagicMock()
    processors.import_revision.run = AsyncMock(side_effect=importer.run)
    handler = ArtifactHandler(artifact=MagicMock(), artifact_revision=processors)
    await handler.import_artifacts(
        BodyParam(ImportArtifactsRequest).from_body({
            "artifact_revision_ids": [str(r) for r in revision_ids]
        })
    )


@pytest.mark.parametrize("import_revisions", [_import_by_graphql, _import_by_rest])
class TestRejectedRevision:
    async def test_other_revisions_are_imported(self, import_revisions: Any) -> None:
        importer = Importer()

        with pytest.raises(ArtifactImportBadRequestError) as exc_info:
            await import_revisions(importer, [FIRST_ID, IN_PROGRESS_ID, FAILED_ID, LAST_ID])

        assert importer.started == [FIRST_ID, LAST_ID]
        assert exc_info.value.extra_msg == (
            "2 of 4 artifact revisions were not imported: "
            "still being imported; failed on the remote"
        )

    async def test_only_revision_keeps_its_error(self, import_revisions: Any) -> None:
        with pytest.raises(ArtifactRevisionImportInProgressError):
            await import_revisions(Importer(), [IN_PROGRESS_ID])
