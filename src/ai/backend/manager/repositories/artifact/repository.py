import uuid
from dataclasses import dataclass
from datetime import UTC, datetime
from typing import override

import sqlalchemy as sa

from ai.backend.common.data.artifact.types import VerificationStepResult
from ai.backend.common.data.permission.types import RBACElementType
from ai.backend.common.data.storage.registries.types import ModelData
from ai.backend.common.data.storage.types import ArtifactStorageType
from ai.backend.common.exception import BackendAIError
from ai.backend.common.metrics.metric import DomainType, LayerType
from ai.backend.common.resilience.policies.metrics import MetricArgs, MetricPolicy
from ai.backend.common.resilience.policies.retry import BackoffStrategy, RetryArgs, RetryPolicy
from ai.backend.common.resilience.resilience import Resilience
from ai.backend.manager.data.artifact.types import (
    ArtifactData,
    ArtifactDataWithRevisions,
    ArtifactListResult,
    ArtifactRemoteStatus,
    ArtifactRevisionData,
    ArtifactRevisionListResult,
    ArtifactStatus,
    ArtifactWithRevisionsListResult,
)
from ai.backend.manager.data.association.types import AssociationArtifactsStoragesData
from ai.backend.manager.data.permission.types import RBACElementRef
from ai.backend.manager.models.artifact import ArtifactRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.artifact.creators import ArtifactCreatorSpec
from ai.backend.manager.repositories.artifact.db_source.db_source import ArtifactDBSource
from ai.backend.manager.repositories.base import BatchQuerier
from ai.backend.manager.repositories.base.rbac.entity_creator import (
    RBACEntityCreator,
    execute_rbac_entity_creator,
)
from ai.backend.manager.repositories.base.updater import Updater

artifact_repository_resilience = Resilience(
    policies=[
        MetricPolicy(MetricArgs(domain=DomainType.REPOSITORY, layer=LayerType.ARTIFACT_REPOSITORY)),
        RetryPolicy(
            RetryArgs(
                max_retries=10,
                retry_delay=0.1,
                backoff_strategy=BackoffStrategy.FIXED,
                non_retryable_exceptions=(BackendAIError,),
            )
        ),
    ]
)


@dataclass
class _ArtifactCreatorSpecWithRemoteId(ArtifactCreatorSpec):
    id: uuid.UUID | None = None

    @override
    def build_row(self) -> ArtifactRow:
        row = super().build_row()
        if self.id is not None:
            row.id = self.id
        return row


class ArtifactRepository:
    """Repository layer that delegates to data source."""

    _db: ExtendedAsyncSAEngine
    _db_source: ArtifactDBSource

    def __init__(self, db: ExtendedAsyncSAEngine) -> None:
        self._db = db
        self._db_source = ArtifactDBSource(db)

    @artifact_repository_resilience.apply()
    async def get_artifact_by_id(self, artifact_id: uuid.UUID) -> ArtifactData:
        return await self._db_source.get_artifact_by_id(artifact_id)

    @artifact_repository_resilience.apply()
    async def get_artifact_revision_by_id(self, revision_id: uuid.UUID) -> ArtifactRevisionData:
        return await self._db_source.get_artifact_revision_by_id(revision_id)

    @artifact_repository_resilience.apply()
    async def get_model_artifact(self, model_id: str, registry_id: uuid.UUID) -> ArtifactData:
        return await self._db_source.get_model_artifact(model_id, registry_id)

    @artifact_repository_resilience.apply()
    async def get_artifact_revision(
        self, artifact_id: uuid.UUID, revision: str
    ) -> ArtifactRevisionData:
        return await self._db_source.get_artifact_revision(artifact_id, revision)

    @artifact_repository_resilience.apply()
    async def update_artifact(self, updater: Updater[ArtifactRow]) -> ArtifactData:
        return await self._db_source.update_artifact(updater)

    @artifact_repository_resilience.apply()
    async def list_artifact_revisions(self, artifact_id: uuid.UUID) -> list[ArtifactRevisionData]:
        return await self._db_source.list_artifact_revisions(artifact_id)

    @artifact_repository_resilience.apply()
    async def upsert_artifacts(
        self,
        artifacts: list[ArtifactData],
    ) -> list[ArtifactData]:
        async with self._db.begin_session() as db_sess:
            result_artifacts: list[ArtifactData] = []

            for artifact_data in artifacts:
                # Check if artifact exists
                artifact_query_result = await db_sess.execute(
                    sa.select(ArtifactRow).where(
                        sa.and_(
                            ArtifactRow.name == artifact_data.name,
                            ArtifactRow.registry_id == artifact_data.registry_id,
                        )
                    )
                )
                existing_artifact = artifact_query_result.scalar_one_or_none()

                if existing_artifact is None:
                    # Create new artifact with RBAC scope association
                    rbac_creator = RBACEntityCreator(
                        spec=_ArtifactCreatorSpecWithRemoteId(
                            id=artifact_data.id,
                            name=artifact_data.name,
                            type=artifact_data.type,
                            description=artifact_data.description,
                            registry_id=artifact_data.registry_id,
                            registry_type=artifact_data.registry_type,
                            source_registry_id=artifact_data.source_registry_id,
                            source_registry_type=artifact_data.source_registry_type,
                            readonly=True,
                            extra=artifact_data.extra,
                        ),
                        element_type=RBACElementType.ARTIFACT,
                        scope_ref=RBACElementRef(
                            RBACElementType.ARTIFACT_REGISTRY,
                            str(artifact_data.registry_id),
                        ),
                    )
                    creator_result = await execute_rbac_entity_creator(db_sess, rbac_creator)
                    new_artifact = creator_result.row
                    await db_sess.refresh(
                        new_artifact, attribute_names=["scanned_at", "updated_at"]
                    )
                    result_artifacts.append(new_artifact.to_dataclass())
                else:
                    # Update existing artifact
                    has_changes = (existing_artifact.description != artifact_data.description) or (
                        existing_artifact.extra != artifact_data.extra
                    )
                    if has_changes:
                        existing_artifact.extra = artifact_data.extra
                        existing_artifact.description = artifact_data.description
                        existing_artifact.updated_at = datetime.now(UTC)

                    await db_sess.flush()
                    await db_sess.refresh(
                        existing_artifact, attribute_names=["scanned_at", "updated_at"]
                    )
                    result_artifacts.append(existing_artifact.to_dataclass())

            return result_artifacts

    @artifact_repository_resilience.apply()
    async def upsert_artifact_revisions(
        self,
        revisions: list[ArtifactRevisionData],
    ) -> list[ArtifactRevisionData]:
        return await self._db_source.upsert_artifact_revisions(revisions)

    @artifact_repository_resilience.apply()
    async def upsert_huggingface_model_artifacts(
        self,
        model_list: list[ModelData],
        registry_id: uuid.UUID,
    ) -> list[ArtifactDataWithRevisions]:
        return await self._db_source.upsert_huggingface_model_artifacts(model_list, registry_id)

    @artifact_repository_resilience.apply()
    async def associate_artifact_with_storage(
        self,
        artifact_revision_id: uuid.UUID,
        storage_namespace_id: uuid.UUID,
        storage_type: ArtifactStorageType,
    ) -> AssociationArtifactsStoragesData:
        return await self._db_source.associate_artifact_with_storage(
            artifact_revision_id, storage_namespace_id, storage_type
        )

    @artifact_repository_resilience.apply()
    async def disassociate_artifact_with_storage(
        self, artifact_revision_id: uuid.UUID, storage_namespace_id: uuid.UUID
    ) -> AssociationArtifactsStoragesData:
        return await self._db_source.disassociate_artifact_with_storage(
            artifact_revision_id, storage_namespace_id
        )

    @artifact_repository_resilience.apply()
    async def approve_artifact(self, revision_id: uuid.UUID) -> ArtifactRevisionData:
        return await self._db_source.approve_artifact(revision_id)

    @artifact_repository_resilience.apply()
    async def reject_artifact(self, revision_id: uuid.UUID) -> ArtifactRevisionData:
        return await self._db_source.reject_artifact(revision_id)

    @artifact_repository_resilience.apply()
    async def cancel_artifact_revision_import(self, revision_id: uuid.UUID) -> None:
        """Put the revision back to SCANNED, or leave it as it is when no import is running."""
        await self._db_source.cancel_artifact_revision_import(revision_id)

    @artifact_repository_resilience.apply()
    async def reset_artifact_revision_status(self, revision_id: uuid.UUID) -> uuid.UUID:
        return await self._db_source.reset_artifact_revision_status(revision_id)

    @artifact_repository_resilience.apply()
    async def update_artifact_revision_status(
        self, artifact_revision_id: uuid.UUID, status: ArtifactStatus
    ) -> uuid.UUID:
        return await self._db_source.update_artifact_revision_status(artifact_revision_id, status)

    @artifact_repository_resilience.apply()
    async def mark_artifact_revision_pulling(self, artifact_revision_id: uuid.UUID) -> None:
        """Raises ArtifactRevisionNotFoundError if the revision does not exist and
        ArtifactRevisionImportInProgressError if it is already being imported."""
        await self._db_source.mark_artifact_revision_pulling(artifact_revision_id)

    @artifact_repository_resilience.apply()
    async def update_artifact_revision_remote_status(
        self, artifact_revision_id: uuid.UUID, remote_status: ArtifactRemoteStatus
    ) -> uuid.UUID:
        return await self._db_source.update_artifact_revision_remote_status(
            artifact_revision_id, remote_status
        )

    @artifact_repository_resilience.apply()
    async def delete_artifacts(self, artifact_ids: list[uuid.UUID]) -> list[ArtifactData]:
        return await self._db_source.delete_artifacts(artifact_ids)

    @artifact_repository_resilience.apply()
    async def restore_artifacts(self, artifact_ids: list[uuid.UUID]) -> list[ArtifactData]:
        return await self._db_source.restore_artifacts(artifact_ids)

    @artifact_repository_resilience.apply()
    async def update_artifact_revision_bytesize(
        self, artifact_revision_id: uuid.UUID, size: int
    ) -> uuid.UUID:
        return await self._db_source.update_artifact_revision_bytesize(artifact_revision_id, size)

    @artifact_repository_resilience.apply()
    async def update_artifact_revision_digest(
        self, artifact_revision_id: uuid.UUID, digest: str
    ) -> uuid.UUID:
        return await self._db_source.update_artifact_revision_digest(artifact_revision_id, digest)

    @artifact_repository_resilience.apply()
    async def update_artifact_revision_readme(
        self, artifact_revision_id: uuid.UUID, readme: str
    ) -> uuid.UUID:
        return await self._db_source.update_artifact_revision_readme(artifact_revision_id, readme)

    @artifact_repository_resilience.apply()
    async def update_artifact_revision_verification_result(
        self, artifact_revision_id: uuid.UUID, verification_result: VerificationStepResult
    ) -> uuid.UUID:
        return await self._db_source.update_artifact_revision_verification_result(
            artifact_revision_id, verification_result
        )

    @artifact_repository_resilience.apply()
    async def get_artifact_revision_readme(self, artifact_revision_id: uuid.UUID) -> str | None:
        return await self._db_source.get_artifact_revision_readme(artifact_revision_id)

    @artifact_repository_resilience.apply()
    async def search_artifacts(
        self,
        querier: BatchQuerier,
    ) -> ArtifactListResult:
        """Search artifacts with querier pattern."""

        return await self._db_source.search_artifacts(querier=querier)

    @artifact_repository_resilience.apply()
    async def search_artifact_revisions(
        self,
        querier: BatchQuerier,
    ) -> ArtifactRevisionListResult:
        """Search artifact revisions with querier pattern."""

        return await self._db_source.search_artifact_revisions(querier=querier)

    @artifact_repository_resilience.apply()
    async def search_artifacts_with_revisions(
        self,
        querier: BatchQuerier,
    ) -> ArtifactWithRevisionsListResult:
        """Search artifacts with their revisions using querier pattern."""

        return await self._db_source.search_artifacts_with_revisions(querier=querier)
