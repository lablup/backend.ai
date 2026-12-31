"""The metadata of a scanned model is saved whether or not it has a README."""

from __future__ import annotations

from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.data.artifact.types import ArtifactRegistryType
from ai.backend.common.events.event_types.artifact.anycast import (
    ModelMetadataFetchDoneEvent,
    ModelMetadataInfo,
)
from ai.backend.common.types import AgentId
from ai.backend.manager.event_dispatcher.handlers.artifact import ArtifactEventHandler


@pytest.fixture
def revision() -> MagicMock:
    return MagicMock(id=uuid4())


@pytest.fixture
def artifact_repository(revision: MagicMock) -> AsyncMock:
    repository = AsyncMock()
    repository.get_artifact_revision.return_value = revision
    return repository


@pytest.fixture
def handler(artifact_repository: AsyncMock) -> ArtifactEventHandler:
    return ArtifactEventHandler(
        artifact_repository=artifact_repository,
        huggingface_repository=AsyncMock(),
        reservoir_repository=AsyncMock(),
        config_provider=MagicMock(),
        event_producer=AsyncMock(),
    )


def _event(readme: str | None) -> ModelMetadataFetchDoneEvent:
    info = ModelMetadataInfo(
        model_id="org/model",
        revision="main",
        readme_content=readme,
        registry_type=ArtifactRegistryType.HUGGINGFACE,
        registry_name="huggingface",
        size=100,
    )
    return ModelMetadataFetchDoneEvent(model=info)


async def test_size_and_readme_are_saved(
    handler: ArtifactEventHandler, artifact_repository: AsyncMock, revision: MagicMock
) -> None:
    await handler.handle_model_metadata_fetch_done(None, AgentId("agent"), _event("# Model"))

    artifact_repository.update_artifact_revision_readme.assert_awaited_once_with(
        revision.id, "# Model"
    )
    artifact_repository.update_artifact_revision_bytesize.assert_awaited_once_with(revision.id, 100)


async def test_missing_readme_saves_only_the_size(
    handler: ArtifactEventHandler, artifact_repository: AsyncMock, revision: MagicMock
) -> None:
    await handler.handle_model_metadata_fetch_done(None, AgentId("agent"), _event(None))

    artifact_repository.update_artifact_revision_readme.assert_not_awaited()
    artifact_repository.update_artifact_revision_bytesize.assert_awaited_once_with(revision.id, 100)
