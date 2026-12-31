"""Artifact handler class using constructor dependency injection.

All handlers use the new ApiHandler pattern: typed parameters
(``BodyParam``, ``PathParam``) are automatically extracted by
``_wrap_api_handler`` and responses are returned as ``APIResponse``
objects.
"""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import TYPE_CHECKING, Final

from ai.backend.common.api_handlers import APIResponse, BodyParam, PathParam
from ai.backend.common.data.entity.artifact import ArtifactID
from ai.backend.common.data.entity.artifact_revision import ArtifactRevisionID
from ai.backend.common.dto.manager.artifact.request import (
    ArtifactPathParam,
    ArtifactRevisionPathParam,
    CancelImportTaskRequest,
    CleanupRevisionsRequest,
    ImportArtifactsRequest,
    UpdateArtifactRequest,
)
from ai.backend.common.dto.manager.artifact.response import (
    ApproveRevisionResponse,
    ArtifactRevisionImportTaskDTO,
    CancelImportTaskResponse,
    CleanupRevisionsResponse,
    GetRevisionDownloadProgressResponse,
    GetRevisionReadmeResponse,
    ImportArtifactsResponse,
    RejectRevisionResponse,
    UpdateArtifactResponse,
)
from ai.backend.common.dto.storage.request import GetVerificationResultReq
from ai.backend.common.dto.storage.response import GetVerificationResultResponse
from ai.backend.common.exception import BackendAIError
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.api.rest.artifact.converters import artifact_to_dto, revision_to_dto
from ai.backend.manager.errors.artifact import (
    ArtifactImportBadRequestError,
    ArtifactRevisionImportInProgressError,
)
from ai.backend.manager.models.artifact.updaters import ArtifactUpdater
from ai.backend.manager.services.artifact.actions.update import UpdateArtifactAction
from ai.backend.manager.services.artifact.revision.actions.approve import (
    ApproveArtifactRevisionAction,
)
from ai.backend.manager.services.artifact.revision.actions.cancel_import import (
    CancelImportAction,
)
from ai.backend.manager.services.artifact.revision.actions.cleanup import (
    CleanupArtifactRevisionAction,
)
from ai.backend.manager.services.artifact.revision.actions.get_download_progress import (
    GetDownloadProgressAction,
)
from ai.backend.manager.services.artifact.revision.actions.get_readme import (
    GetArtifactRevisionReadmeAction,
)
from ai.backend.manager.services.artifact.revision.actions.get_verification_result import (
    GetArtifactRevisionVerificationResultAction,
)
from ai.backend.manager.services.artifact.revision.actions.import_revision import (
    ImportArtifactRevisionAction,
)
from ai.backend.manager.services.artifact.revision.actions.reject import (
    RejectArtifactRevisionAction,
)
from ai.backend.manager.types import OptionalState, TriState

if TYPE_CHECKING:
    from ai.backend.manager.services.artifact.processors import ArtifactProcessors
    from ai.backend.manager.services.artifact.revision.processors import ArtifactRevisionProcessors

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class ArtifactHandler:
    """Artifact API handler with constructor-injected dependencies."""

    def __init__(
        self,
        *,
        artifact: ArtifactProcessors,
        artifact_revision: ArtifactRevisionProcessors,
    ) -> None:
        self._artifact = artifact
        self._artifact_revision = artifact_revision

    async def cleanup_artifacts(
        self,
        body: BodyParam[CleanupRevisionsRequest],
    ) -> APIResponse:
        """
        Clean up stored artifact revision data to free storage space.

        Removes the downloaded files for the specified artifact revisions and
        transitions them back to SCANNED status. The metadata remains, allowing
        the artifacts to be re-imported later if needed.

        Use this operation to manage storage usage by removing unused artifacts.
        """

        cleaned_revisions = []

        # Process each artifact revision sequentially
        # TODO: Optimize with asyncio.gather() for parallel processing
        for artifact_revision_id in body.parsed.artifact_revision_ids:
            action_result = await self._artifact_revision.cleanup.run(
                CleanupArtifactRevisionAction(
                    artifact_revision_id=ArtifactRevisionID(artifact_revision_id),
                )
            )
            cleaned_revisions.append(action_result.result)

        resp = CleanupRevisionsResponse(
            artifact_revisions=[revision_to_dto(revision) for revision in cleaned_revisions],
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def cancel_import_artifact(
        self,
        body: BodyParam[CancelImportTaskRequest],
    ) -> APIResponse:
        """
        Cancel an in-progress artifact import operation.

        Stops the download process for the specified artifact revision and
        reverts its status back to SCANNED. The partially downloaded data is cleaned up.
        """

        action_result = await self._artifact_revision.cancel_import.run(
            CancelImportAction(
                artifact_revision_id=ArtifactRevisionID(body.parsed.artifact_revision_id),
            )
        )

        resp = CancelImportTaskResponse(
            artifact_revision=revision_to_dto(action_result.result),
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def approve_artifact_revision(
        self,
        path: PathParam[ArtifactRevisionPathParam],
    ) -> APIResponse:
        """
        Approve an artifact revision for general use.

        Admin-only operation to approve artifact revisions, typically used
        in environments with approval workflows for artifact deployment.
        """

        action_result = await self._artifact_revision.approve.run(
            ApproveArtifactRevisionAction(
                artifact_revision_id=ArtifactRevisionID(path.parsed.artifact_revision_id),
            )
        )

        resp = ApproveRevisionResponse(
            artifact_revision=revision_to_dto(action_result.result),
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def reject_artifact_revision(
        self,
        path: PathParam[ArtifactRevisionPathParam],
    ) -> APIResponse:
        """
        Reject an artifact revision, preventing its use.

        Admin-only operation to reject artifact revisions, typically used
        in environments with approval workflows for artifact deployment.
        """

        action_result = await self._artifact_revision.reject.run(
            RejectArtifactRevisionAction(
                artifact_revision_id=ArtifactRevisionID(path.parsed.artifact_revision_id),
            )
        )

        resp = RejectRevisionResponse(
            artifact_revision=revision_to_dto(action_result.result),
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def import_artifacts(
        self,
        body: BodyParam[ImportArtifactsRequest],
    ) -> APIResponse:
        """
        Import scanned artifact revisions from external registries.

        Downloads the actual files for the specified artifact revisions, transitioning
        them from SCANNED -> PULLING -> PULLED -> AVAILABLE status.

        Returns background tasks that can be monitored for import progress.
        Once AVAILABLE, artifacts can be used by users in their sessions.
        """

        imported_revisions = []
        tasks = []

        # Process each artifact revision sequentially
        # TODO: Optimize with asyncio.gather() for parallel processing
        force = body.parsed.options.force if body.parsed.options is not None else False
        rejected: list[BackendAIError] = []
        for artifact_revision_id in body.parsed.artifact_revision_ids:
            # When using VFolderStorage (vfolder_id provided), store at root path
            storage_prefix = "/" if body.parsed.vfolder_id else None
            try:
                action_result = await self._artifact_revision.import_revision.run(
                    ImportArtifactRevisionAction(
                        artifact_revision_id=ArtifactRevisionID(artifact_revision_id),
                        vfolder_id=body.parsed.vfolder_id,
                        storage_prefix=storage_prefix,
                        force=force,
                    )
                )
            except (ArtifactRevisionImportInProgressError, ArtifactImportBadRequestError) as e:
                if len(body.parsed.artifact_revision_ids) == 1:
                    raise
                rejected.append(e)
                continue
            imported_revisions.append(action_result.result)
            tasks.append(
                ArtifactRevisionImportTaskDTO(
                    task_id=(
                        str(action_result.task_id) if action_result.task_id is not None else None
                    ),
                    artifact_revision=revision_to_dto(action_result.result),
                )
            )

        if rejected:
            raise ArtifactImportBadRequestError.from_rejected(
                rejected, len(body.parsed.artifact_revision_ids)
            )

        resp = ImportArtifactsResponse(tasks=tasks)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def update_artifact(
        self,
        path: PathParam[ArtifactPathParam],
        body: BodyParam[UpdateArtifactRequest],
    ) -> APIResponse:
        """
        Update artifact metadata properties.

        Modifies artifact metadata such as readonly status and description.
        This operation does not affect the actual artifact files or revisions.
        """

        action_result = await self._artifact.update.run(
            UpdateArtifactAction(
                artifact_id=ArtifactID(path.parsed.artifact_id),
                updater=ArtifactUpdater(
                    artifact_id=ArtifactID(path.parsed.artifact_id),
                    readonly=OptionalState.from_nullable(body.parsed.readonly),
                    description=TriState.from_nullable(body.parsed.description),
                ),
            )
        )

        resp = UpdateArtifactResponse(
            artifact=artifact_to_dto(action_result.result),
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def get_artifact_revision_readme(
        self,
        path: PathParam[ArtifactRevisionPathParam],
    ) -> APIResponse:
        """
        Retrieve the README content for a specific artifact revision.

        Returns the README documentation associated with the artifact revision,
        which typically contains usage instructions and model information.
        """

        action_result = await self._artifact_revision.get_readme.run(
            GetArtifactRevisionReadmeAction(
                artifact_revision_id=ArtifactRevisionID(path.parsed.artifact_revision_id),
            )
        )

        resp = GetRevisionReadmeResponse(
            readme=action_result.readme_data.readme,
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def get_artifact_revision_verification_result(
        self,
        path: PathParam[GetVerificationResultReq],
    ) -> APIResponse:
        """
        Retrieve the verification result for a specific artifact revision.

        Returns the verification result data associated with the artifact revision,
        which contains results from all verifiers that have been run on the artifact.
        """

        action_result = await self._artifact_revision.get_verification_result.run(
            GetArtifactRevisionVerificationResultAction(
                artifact_revision_id=ArtifactRevisionID(path.parsed.artifact_revision_id),
            )
        )

        resp = GetVerificationResultResponse(
            verification_result=action_result.verification_result,
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def get_download_progress(
        self,
        path: PathParam[ArtifactRevisionPathParam],
    ) -> APIResponse:
        """
        Retrieve download progress for an artifact revision.

        Returns detailed download progress information including artifact-level
        and file-level progress data for the specified artifact revision.
        Supports both local and remote download progress when delegation is enabled.
        """

        action_result = await self._artifact_revision.get_download_progress.run(
            GetDownloadProgressAction(
                artifact_revision_id=ArtifactRevisionID(path.parsed.artifact_revision_id),
            )
        )

        resp = GetRevisionDownloadProgressResponse(
            download_progress=action_result.download_progress,
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)
