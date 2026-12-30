from __future__ import annotations

import uuid
from datetime import UTC, datetime
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.artifact.types import (
    ArtifactRegistryType,
    VerificationStepResult,
    VerifierResult,
)
from ai.backend.common.data.entity.artifact import ArtifactID
from ai.backend.common.data.entity.artifact_revision import ArtifactRevisionID
from ai.backend.common.events.dispatcher import EventProducer
from ai.backend.common.events.event_types.artifact.anycast import ModelImportDoneEvent
from ai.backend.common.types import AgentId
from ai.backend.manager.data.artifact.types import (
    ArtifactAvailability,
    ArtifactData,
    ArtifactRevisionData,
    ArtifactStatus,
    ArtifactType,
)
from ai.backend.manager.event_dispatcher.handlers.artifact import ArtifactEventHandler
from ai.backend.manager.repositories.artifact.repository import ArtifactRepository
from ai.backend.manager.repositories.huggingface_registry.repository import HuggingFaceRepository
from ai.backend.manager.repositories.reservoir_registry.repository import (
    ReservoirRegistryRepository,
)


class TestHandleFailedModelImport:
    @pytest.fixture
    def artifact(self) -> ArtifactData:
        registry_id = uuid.uuid4()
        now = datetime.now(UTC)
        return ArtifactData(
            id=ArtifactID(uuid.uuid4()),
            name="org/model",
            type=ArtifactType.MODEL,
            description=None,
            registry_id=registry_id,
            source_registry_id=registry_id,
            registry_type=ArtifactRegistryType.HUGGINGFACE,
            source_registry_type=ArtifactRegistryType.HUGGINGFACE,
            availability=ArtifactAvailability.ALIVE,
            scanned_at=now,
            updated_at=now,
            readonly=True,
            extra=None,
        )

    @pytest.fixture
    def revision(self, artifact: ArtifactData) -> ArtifactRevisionData:
        return ArtifactRevisionData(
            id=ArtifactRevisionID(uuid.uuid4()),
            artifact_id=artifact.id,
            version="main",
            readme=None,
            size=1,
            status=ArtifactStatus.VERIFYING,
            remote_status=None,
            created_at=None,
            updated_at=None,
            digest=None,
            verification_result=None,
        )

    @pytest.fixture
    def artifact_repository(
        self, artifact: ArtifactData, revision: ArtifactRevisionData
    ) -> AsyncMock:
        repository = AsyncMock(spec=ArtifactRepository)
        repository.get_model_artifact.return_value = artifact
        repository.get_artifact_revision.return_value = revision
        return repository

    @pytest.fixture
    def event_producer(self) -> AsyncMock:
        return AsyncMock(spec=EventProducer)

    @pytest.fixture
    def handler(
        self, artifact_repository: AsyncMock, event_producer: AsyncMock
    ) -> ArtifactEventHandler:
        return ArtifactEventHandler(
            artifact_repository=artifact_repository,
            huggingface_repository=AsyncMock(spec=HuggingFaceRepository),
            reservoir_repository=AsyncMock(spec=ReservoirRegistryRepository),
            config_provider=MagicMock(),
            event_producer=event_producer,
        )

    @pytest.fixture
    def verification_result(self) -> VerificationStepResult:
        return VerificationStepResult(
            verifiers={
                "scanner": VerifierResult(
                    success=False,
                    infected_count=1,
                    scanned_at=datetime.now(UTC),
                    scan_time=0.1,
                    scanned_count=1,
                    metadata={},
                )
            }
        )

    def _event(self, verification_result: VerificationStepResult | None) -> ModelImportDoneEvent:
        return ModelImportDoneEvent(
            model_id="org/model",
            revision="main",
            registry_type=ArtifactRegistryType.HUGGINGFACE,
            registry_name="huggingface",
            success=False,
            digest=None,
            verification_result=verification_result,
        )

    async def test_saves_and_notifies_the_verification_result(
        self,
        handler: ArtifactEventHandler,
        artifact_repository: AsyncMock,
        event_producer: AsyncMock,
        revision: ArtifactRevisionData,
        verification_result: VerificationStepResult,
    ) -> None:
        await handler.handle_model_import_done(
            None, AgentId("storage-proxy"), self._event(verification_result)
        )

        artifact_repository.update_artifact_revision_verification_result.assert_awaited_once_with(
            revision.id, verification_result
        )
        artifact_repository.update_artifact_revision_status.assert_awaited_once_with(
            revision.id, ArtifactStatus.FAILED
        )
        [notification] = event_producer.anycast_event.await_args.args
        assert (
            notification.notification_data["verification_result"]
            == verification_result.model_dump()
        )

    async def test_keeps_the_stored_result_when_nothing_was_verified(
        self,
        handler: ArtifactEventHandler,
        artifact_repository: AsyncMock,
        revision: ArtifactRevisionData,
    ) -> None:
        await handler.handle_model_import_done(None, AgentId("storage-proxy"), self._event(None))

        artifact_repository.update_artifact_revision_verification_result.assert_not_awaited()
        artifact_repository.update_artifact_revision_status.assert_awaited_once_with(
            revision.id, ArtifactStatus.FAILED
        )
