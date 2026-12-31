from __future__ import annotations

import asyncio
import logging
import uuid
from typing import Final
from uuid import UUID

from ai.backend.common.bgtask.bgtask import BackgroundTaskManager
from ai.backend.common.bgtask.reporter import ProgressReporter
from ai.backend.common.clients.valkey_client.valkey_artifact.client import (
    ValkeyArtifactDownloadTrackingClient,
)
from ai.backend.common.contexts.user import current_user
from ai.backend.common.data.artifact.types import (
    ArtifactRegistryType,
    ArtifactRevisionDownloadProgress,
    CombinedDownloadProgress,
)
from ai.backend.common.data.entity.artifact_revision import ArtifactRevisionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.permission.types import Permission
from ai.backend.common.data.storage.registries.types import ModelTarget
from ai.backend.common.data.storage.types import (
    ArtifactStorageImportStep,
    ArtifactStorageType,
    VFolderStorageTarget,
)
from ai.backend.common.dto.manager.artifact_registry.request import (
    DelegateeTargetInput,
    DelegateImportArtifactsRequest,
    ImportArtifactsOptionsInput,
)
from ai.backend.common.dto.manager.v2.artifact import types as v2_types
from ai.backend.common.dto.storage.request import (
    DeleteObjectReq,
    HuggingFaceGetCommitHashReqPathParam,
    HuggingFaceGetCommitHashReqQueryParam,
    HuggingFaceImportModelsReq,
    ReservoirImportModelsReq,
    VFSDeleteFileReq,
)
from ai.backend.common.exception import UnreachableError
from ai.backend.common.types import VFolderID
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.clients.artifact_registry.reservoir_client import ReservoirRegistryClient
from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.config.provider import ManagerConfigProvider
from ai.backend.manager.config.unified import (
    ReservoirConfig,
)
from ai.backend.manager.data.artifact.types import (
    ArtifactRevisionData,
    ArtifactRevisionReadme,
    ArtifactStatus,
    ArtifactType,
)
from ai.backend.manager.data.artifact_registries.types import ArtifactRegistryData
from ai.backend.manager.data.reservoir_registry.types import ReservoirRegistryData
from ai.backend.manager.data.vfolder.types import VFolderData
from ai.backend.manager.errors.artifact import (
    ArtifactDeletionError,
    ArtifactImportBadRequestError,
    ArtifactRevisionDeletionBadRequestError,
    ArtifactRevisionImportInProgressError,
    RemoteReservoirArtifactImportError,
)
from ai.backend.manager.errors.artifact_registry import (
    InvalidArtifactRegistryTypeError,
)
from ai.backend.manager.errors.common import ServerMisconfiguredError
from ai.backend.manager.errors.object_storage import ObjectStorageNotFoundError
from ai.backend.manager.errors.permission import NotEnoughPermission
from ai.backend.manager.errors.storage import UnsupportedStorageTypeError
from ai.backend.manager.models.artifact_revision.queriers import ArtifactRevisionQuerier
from ai.backend.manager.repositories.artifact.repository import ArtifactRepository
from ai.backend.manager.repositories.artifact_registry.repository import ArtifactRegistryRepository
from ai.backend.manager.repositories.huggingface_registry.repository import HuggingFaceRepository
from ai.backend.manager.repositories.object_storage.repository import ObjectStorageRepository
from ai.backend.manager.repositories.ops.repository import OpsRepository
from ai.backend.manager.repositories.rbac.permission_check_repository import (
    RbacPermissionCheckRepository,
)
from ai.backend.manager.repositories.reservoir_registry.repository import (
    ReservoirRegistryRepository,
)
from ai.backend.manager.repositories.storage_namespace.repository import StorageNamespaceRepository
from ai.backend.manager.repositories.vfolder.repository import VfolderRepository
from ai.backend.manager.repositories.vfs_storage.repository import VFSStorageRepository
from ai.backend.manager.services.artifact.revision.actions.approve import (
    ApproveArtifactRevisionAction,
    ApproveArtifactRevisionActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.associate_with_storage import (
    AssociateWithStorageAction,
    AssociateWithStorageActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.cancel_import import (
    CancelImportAction,
    CancelImportActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.cleanup import (
    CleanupArtifactRevisionAction,
    CleanupArtifactRevisionActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.delegate_import_revision_batch import (
    DelegateImportArtifactRevisionBatchAction,
    DelegateImportArtifactRevisionBatchActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.disassociate_with_storage import (
    DisassociateWithStorageAction,
    DisassociateWithStorageActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.get_download_progress import (
    GetDownloadProgressAction,
    GetDownloadProgressActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.get_readme import (
    GetArtifactRevisionReadmeAction,
    GetArtifactRevisionReadmeActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.get_verification_result import (
    GetArtifactRevisionVerificationResultAction,
    GetArtifactRevisionVerificationResultActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.import_revision import (
    ImportArtifactRevisionAction,
    ImportArtifactRevisionActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.reject import (
    RejectArtifactRevisionAction,
    RejectArtifactRevisionActionResult,
)
from ai.backend.manager.services.artifact.revision.actions.search import (
    SearchArtifactRevisionsAction,
    SearchArtifactRevisionsActionResult,
)

_REMOTE_ARTIFACT_STATUS_POLL_INTERVAL: Final[int] = 30  # seconds
_REMOTE_ARTIFACT_MAX_WAIT_TIME: Final[int] = 3600  # 1 hour

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class ArtifactRevisionService:
    _artifact_repository: ArtifactRepository
    _artifact_registry_repository: ArtifactRegistryRepository
    _object_storage_repository: ObjectStorageRepository
    _vfs_storage_repository: VFSStorageRepository
    _storage_namespace_repository: StorageNamespaceRepository
    _huggingface_registry_repository: HuggingFaceRepository
    _reservoir_registry_repository: ReservoirRegistryRepository
    _vfolder_repository: VfolderRepository
    _permission_check: RbacPermissionCheckRepository
    _storage_manager: StorageSessionManager
    _config_provider: ManagerConfigProvider
    _background_task_manager: BackgroundTaskManager

    def __init__(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        artifact_registry_repository: ArtifactRegistryRepository,
        object_storage_repository: ObjectStorageRepository,
        vfs_storage_repository: VFSStorageRepository,
        storage_namespace_repository: StorageNamespaceRepository,
        huggingface_registry_repository: HuggingFaceRepository,
        reservoir_registry_repository: ReservoirRegistryRepository,
        vfolder_repository: VfolderRepository,
        permission_check: RbacPermissionCheckRepository,
        storage_manager: StorageSessionManager,
        config_provider: ManagerConfigProvider,
        valkey_artifact_client: ValkeyArtifactDownloadTrackingClient,
        background_task_manager: BackgroundTaskManager,
    ) -> None:
        self._artifact_repository = artifact_repository
        self._revision_ops = revision_ops
        self._artifact_registry_repository = artifact_registry_repository
        self._object_storage_repository = object_storage_repository
        self._vfs_storage_repository = vfs_storage_repository
        self._storage_namespace_repository = storage_namespace_repository
        self._huggingface_registry_repository = huggingface_registry_repository
        self._reservoir_registry_repository = reservoir_registry_repository
        self._vfolder_repository = vfolder_repository
        self._permission_check = permission_check
        self._storage_manager = storage_manager
        self._config_provider = config_provider
        self._valkey_artifact_client = valkey_artifact_client
        self._background_task_manager = background_task_manager

    def _resolve_storage_namespace(self, reservoir_config: ReservoirConfig) -> str:
        """Resolve namespace based on storage type
        Args:
            reservoir_config: Reservoir configuration
        Returns:
            Namespace (bucket name for object storage, subpath for VFS storage)
        """
        match reservoir_config.config.storage_type:
            case ArtifactStorageType.OBJECT_STORAGE.value:
                return reservoir_config.config.bucket_name
            case ArtifactStorageType.VFS_STORAGE.value:
                return reservoir_config.config.subpath
            case _:
                raise UnsupportedStorageTypeError(
                    f"Unsupported storage type: {reservoir_config.config.storage_type}"
                )

    async def _get_storage_info(
        self, storage_name: str, namespace: str
    ) -> tuple[str, uuid.UUID, str]:
        """Get storage info by trying object_storage first, then vfs_storage as fallback
        Args:
            storage_name: Name of the storage
            namespace: Bucket name for object storage or subpath for VFS storage
        Returns: (storage_host, namespace_id, storage_name)
        """
        try:
            object_storage_data = await self._object_storage_repository.get_by_name(storage_name)
        except ObjectStorageNotFoundError:
            vfs_storage_data = await self._vfs_storage_repository.get_by_name(storage_name)
            storage_namespace = (
                await self._storage_namespace_repository.get_by_storage_and_namespace(
                    vfs_storage_data.id, namespace
                )
            )
            return vfs_storage_data.host, storage_namespace.id, vfs_storage_data.name
        storage_namespace = await self._storage_namespace_repository.get_by_storage_and_namespace(
            object_storage_data.id, namespace
        )
        return object_storage_data.host, storage_namespace.id, object_storage_data.name

    async def get_readme(
        self, action: GetArtifactRevisionReadmeAction
    ) -> GetArtifactRevisionReadmeActionResult:
        readme = await self._artifact_repository.get_artifact_revision_readme(
            action.artifact_revision_id
        )
        readme_data = ArtifactRevisionReadme(readme=readme)
        return GetArtifactRevisionReadmeActionResult(readme_data=readme_data)

    async def get_verification_result(
        self, action: GetArtifactRevisionVerificationResultAction
    ) -> GetArtifactRevisionVerificationResultActionResult:
        revision = await self._revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=action.artifact_revision_id)
        )
        return GetArtifactRevisionVerificationResultActionResult(
            verification_result=revision.verification_result
        )

    async def get_download_progress(
        self, action: GetDownloadProgressAction
    ) -> GetDownloadProgressActionResult:
        # 1. Get artifact_revision info
        revision = await self._revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=action.artifact_revision_id)
        )

        # 2. Get artifact info to extract model_id and revision
        artifact = await self._artifact_repository.get_artifact_by_id(revision.artifact_id)
        model_id = artifact.name  # artifact name is the model_id
        revision_name = revision.version

        # 3. Get local progress from valkey
        local_progress = await self._valkey_artifact_client.get_download_progress(
            model_id=model_id,
            revision=revision_name,
        )

        # Build local progress with status
        local_download_progress = ArtifactRevisionDownloadProgress(
            progress=local_progress if local_progress.artifact_progress else None,
            status=revision.status.value,
        )

        # 4. Query remote progress when delegation is enabled
        remote_download_progress: ArtifactRevisionDownloadProgress | None = None

        # Only set remote for RESERVOIR type
        if artifact.registry_type == ArtifactRegistryType.RESERVOIR:
            reservoir_cfg = self._config_provider.config.reservoir
            # Default: create remote progress object with None progress and remote_status
            remote_status = revision.remote_status.value if revision.remote_status else "UNSCANNED"

            # Check if delegation is enabled
            if reservoir_cfg and reservoir_cfg.use_delegation:
                # If local is PULLING, return remote status without making remote request
                if revision.status == ArtifactStatus.PULLING:
                    remote_download_progress = ArtifactRevisionDownloadProgress(
                        progress=None,
                        status=remote_status,
                    )
                # Otherwise, query remote only if local has no progress
                elif local_progress.artifact_progress is None:
                    try:
                        # Get reservoir registry data
                        registry_data = await self._reservoir_registry_repository.get_reservoir_registry_data_by_id(
                            artifact.registry_id
                        )

                        # Create remote reservoir client
                        remote_reservoir_client = ReservoirRegistryClient(
                            registry_data=registry_data
                        )

                        # Query remote reservoir manager for download progress
                        remote_resp = await remote_reservoir_client.get_download_progress(
                            artifact_revision_id=ArtifactRevisionID(action.artifact_revision_id),
                        )

                        # Parse response - expecting GetDownloadProgressResponse structure
                        # We want the remote's "local" progress as our "remote" progress
                        remote_local = remote_resp.download_progress.local

                        remote_download_progress = ArtifactRevisionDownloadProgress(
                            progress=remote_local.progress,
                            status=remote_local.status,
                        )
                    except Exception as e:
                        # If remote query fails, return remote status without progress
                        log.warning("remote download progress fetch failed", exc_info=e)
                        remote_download_progress = ArtifactRevisionDownloadProgress(
                            progress=None,
                            status=remote_status,
                        )
                else:
                    # Local has progress, don't query remote
                    remote_download_progress = ArtifactRevisionDownloadProgress(
                        progress=None,
                        status=remote_status,
                    )
            else:
                # No delegation but still RESERVOIR type
                remote_download_progress = ArtifactRevisionDownloadProgress(
                    progress=None,
                    status=remote_status,
                )
        # else: Not RESERVOIR type, remote_download_progress remains None

        # 5. Build combined response
        combined_progress = CombinedDownloadProgress(
            local=local_download_progress,
            remote=remote_download_progress,
        )

        return GetDownloadProgressActionResult(download_progress=combined_progress)

    async def search_revision(
        self, action: SearchArtifactRevisionsAction
    ) -> SearchArtifactRevisionsActionResult:
        result = await self._artifact_repository.search_artifact_revisions(
            searcher=action.searcher,
        )
        return SearchArtifactRevisionsActionResult(
            data=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def approve(
        self, action: ApproveArtifactRevisionAction
    ) -> ApproveArtifactRevisionActionResult:
        result = await self._artifact_repository.approve_artifact(action.artifact_revision_id)
        return ApproveArtifactRevisionActionResult(result=result)

    async def reject(
        self, action: RejectArtifactRevisionAction
    ) -> RejectArtifactRevisionActionResult:
        result = await self._artifact_repository.reject_artifact(action.artifact_revision_id)
        return RejectArtifactRevisionActionResult(result=result)

    async def associate_with_storage(
        self, action: AssociateWithStorageAction
    ) -> AssociateWithStorageActionResult:
        result = await self._artifact_repository.associate_artifact_with_storage(
            action.artifact_revision_id, action.storage_namespace_id, action.storage_type
        )
        return AssociateWithStorageActionResult(result=result)

    async def disassociate_with_storage(
        self, action: DisassociateWithStorageAction
    ) -> DisassociateWithStorageActionResult:
        result = await self._artifact_repository.disassociate_artifact_with_storage(
            action.artifact_revision_id, action.storage_namespace_id
        )
        return DisassociateWithStorageActionResult(result=result)

    async def cancel_import(self, action: CancelImportAction) -> CancelImportActionResult:
        await self._artifact_repository.cancel_artifact_revision_import(action.artifact_revision_id)
        revision_data = await self._revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=action.artifact_revision_id)
        )
        return CancelImportActionResult(result=revision_data)

    async def import_revision(
        self, action: ImportArtifactRevisionAction
    ) -> ImportArtifactRevisionActionResult:
        # Checked before the try so that a denied caller does not mark the revision failed.
        vfolder_id: VFolderID | None = None
        volume_name: str | None = None
        if action.vfolder_id:
            vfolder_data = await self._get_updatable_vfolder(VFolderUUID(action.vfolder_id))
            vfolder_id = VFolderID(vfolder_data.quota_scope_id, vfolder_data.id)
            _, volume_name = self._storage_manager.get_proxy_and_volume(vfolder_data.host)

        try:
            revision_data = await self._revision_ops.get_field(
                ArtifactRevisionQuerier(revision_id=action.artifact_revision_id)
            )
            if revision_data.status in ArtifactStatus.import_in_progress():
                raise ArtifactRevisionImportInProgressError(
                    f"Artifact revision {revision_data.id} is already being imported"
                )

            artifact = await self._artifact_repository.get_artifact_by_id(revision_data.artifact_id)

            reservoir_config = self._config_provider.config.reservoir
            if reservoir_config is None:
                raise ServerMisconfiguredError("Reservoir configuration is missing")

            storage_type = reservoir_config.config.storage_type
            reservoir_archive_storage = reservoir_config.archive_storage

            # Get bucket name or subpath depending on storage type
            namespace = self._resolve_storage_namespace(reservoir_config)
            storage_host, namespace_id, _ = await self._get_storage_info(
                reservoir_archive_storage, namespace
            )

            storage_proxy_client = self._storage_manager.get_manager_facing_client(storage_host)

            task_id: UUID
            match artifact.registry_type:
                case ArtifactRegistryType.HUGGINGFACE:
                    huggingface_registry_data = await self._huggingface_registry_repository.get_registry_data_by_artifact_id(
                        artifact.id
                    )

                    # Check current commit hash for this revision
                    commit_hash_resp = await storage_proxy_client.get_huggingface_model_commit_hash(
                        path=HuggingFaceGetCommitHashReqPathParam(
                            model_id=artifact.name,
                        ),
                        query=HuggingFaceGetCommitHashReqQueryParam(
                            revision=revision_data.version,
                            registry_name=huggingface_registry_data.name,
                        ),
                    )
                    latest_commit_hash = commit_hash_resp.commit_hash

                    # Skip import if artifact revision is already Available and commit hash matches
                    # If current_commit_hash is None, always proceed with import
                    # If force is True, skip this check and always re-download
                    if not action.force and self._is_latest_commit_hash(
                        revision_data, latest_commit_hash
                    ):
                        # Return early without calling import API
                        return ImportArtifactRevisionActionResult(
                            result=revision_data, task_id=None
                        )

                    await self._artifact_repository.mark_artifact_revision_pulling(
                        action.artifact_revision_id
                    )

                    vfolder_target: VFolderStorageTarget | None = None
                    if vfolder_id is not None and volume_name is not None:
                        vfolder_target = VFolderStorageTarget(
                            vfolder_id=vfolder_id,
                            volume_name=volume_name,
                        )

                    huggingface_result = await storage_proxy_client.import_huggingface_models(
                        HuggingFaceImportModelsReq(
                            models=[
                                ModelTarget(model_id=artifact.name, revision=revision_data.version)
                            ],
                            registry_name=huggingface_registry_data.name,
                            storage_step_target_mappings=(
                                dict.fromkeys(ArtifactStorageImportStep, vfolder_target)
                                if vfolder_target is not None
                                else reservoir_config.resolve_storage_step_selection()
                            ),
                            storage_prefix=action.storage_prefix,
                        )
                    )
                    task_id = huggingface_result.task_id
                case ArtifactRegistryType.RESERVOIR:
                    registry_data = (
                        await self._reservoir_registry_repository.get_registry_data_by_artifact_id(
                            artifact.id
                        )
                    )
                    if not reservoir_config.use_delegation:
                        await self._check_remote_import_finished(registry_data, revision_data.id)

                    async def _task(_reporter: ProgressReporter) -> None:
                        # When use_delegation is True, if remote status is not AVAILABLE, delegate import
                        if reservoir_config.use_delegation:
                            remote_reservoir_client = ReservoirRegistryClient(
                                registry_data=registry_data
                            )

                            remote_progress_status_resp = (
                                await remote_reservoir_client.get_download_progress(
                                    revision_data.id
                                )
                            )
                            remote_progress = remote_progress_status_resp.download_progress.local

                            # Wait for remote to start pulling if not yet AVAILABLE
                            if remote_progress.status != ArtifactStatus.AVAILABLE.value:
                                delegate_import_req = DelegateImportArtifactsRequest(
                                    artifact_revision_ids=[revision_data.id],
                                    artifact_type=v2_types.ArtifactType(artifact.type.value),
                                    # We can't pass delegatee_reservoir_id here since we don't have it.
                                    # So we depend on default.
                                    delegator_reservoir_id=None,
                                    delegatee_target=None,
                                )

                                await remote_reservoir_client.delegate_import_artifacts(
                                    delegate_import_req
                                )

                                # Poll until remote status is AVAILABLE
                                elapsed_time = 0

                                log.debug(
                                    "waiting for remote artifact to become available",
                                    artifact_revision_id=revision_data.id,
                                )

                                while elapsed_time < _REMOTE_ARTIFACT_MAX_WAIT_TIME:
                                    await asyncio.sleep(_REMOTE_ARTIFACT_STATUS_POLL_INTERVAL)
                                    elapsed_time += _REMOTE_ARTIFACT_STATUS_POLL_INTERVAL

                                    remote_progress_status_resp = (
                                        await remote_reservoir_client.get_download_progress(
                                            revision_data.id
                                        )
                                    )
                                    remote_progress = (
                                        remote_progress_status_resp.download_progress.local
                                    )

                                    if remote_progress.status == ArtifactStatus.AVAILABLE.value:
                                        log.debug(
                                            "remote artifact available",
                                            artifact_revision_id=revision_data.id,
                                            elapsed_sec=elapsed_time,
                                        )
                                        break

                                    log.debug(
                                        "waiting for remote artifact",
                                        artifact_status=str(remote_progress.status),
                                        elapsed_sec=elapsed_time,
                                        artifact_revision_id=revision_data.id,
                                    )
                                else:
                                    # Timeout reached
                                    raise RemoteReservoirArtifactImportError(
                                        f"Timeout waiting for remote artifact to become AVAILABLE. "
                                        f"artifact_revision_id: {revision_data.id}, "
                                        f"Last status: {remote_progress.status}"
                                    )

                        await self._artifact_repository.mark_artifact_revision_pulling(
                            action.artifact_revision_id
                        )

                        vfolder_target: VFolderStorageTarget | None = None
                        if vfolder_id is not None and volume_name is not None:
                            vfolder_target = VFolderStorageTarget(
                                vfolder_id=vfolder_id,
                                volume_name=volume_name,
                            )

                        try:
                            # TODO: Utilize this internal import task_id
                            _result = await storage_proxy_client.import_reservoir_models(
                                ReservoirImportModelsReq(
                                    models=[
                                        ModelTarget(
                                            model_id=artifact.name, revision=revision_data.version
                                        )
                                    ],
                                    registry_name=registry_data.name,
                                    storage_step_target_mappings=(
                                        dict.fromkeys(ArtifactStorageImportStep, vfolder_target)
                                        if vfolder_target is not None
                                        else reservoir_config.resolve_storage_step_selection()
                                    ),
                                    source_bucket=(
                                        namespace
                                        if storage_type == ArtifactStorageType.OBJECT_STORAGE.value
                                        else None
                                    ),
                                    artifact_revision_ids=[str(action.artifact_revision_id)],
                                    storage_prefix=action.storage_prefix,
                                )
                            )
                        except Exception:
                            await self._artifact_repository.update_artifact_revision_status(
                                action.artifact_revision_id, ArtifactStatus.FAILED
                            )
                            raise

                    task_id = await self._background_task_manager.start(_task)
                case _:
                    raise InvalidArtifactRegistryTypeError(
                        f"Unsupported artifact registry type: {artifact.registry_type}"
                    )

            await self.associate_with_storage(
                AssociateWithStorageAction(
                    ArtifactRevisionID(revision_data.id),
                    namespace_id,
                    ArtifactStorageType(storage_type),
                )
            )

        except (ArtifactRevisionImportInProgressError, ArtifactImportBadRequestError):
            # Nothing was imported by this request; the revision must not be marked FAILED.
            raise
        except Exception:
            await self._artifact_repository.update_artifact_revision_status(
                action.artifact_revision_id, ArtifactStatus.FAILED
            )
            raise

        return ImportArtifactRevisionActionResult(result=revision_data, task_id=task_id)

    async def _check_remote_import_finished(
        self, registry_data: ReservoirRegistryData, revision_id: ArtifactRevisionID
    ) -> None:
        """Reject a revision whose files are not all on the remote Reservoir."""
        remote_client = ReservoirRegistryClient(registry_data=registry_data)
        resp = await remote_client.get_download_progress(revision_id)
        remote_status = resp.download_progress.local.status
        if remote_status in ArtifactStatus.import_in_progress():
            raise ArtifactRevisionImportInProgressError(
                f"Artifact revision {revision_id} is still being imported on the remote Reservoir"
            )
        # A failed or cancelled import leaves the files it had saved.
        if remote_status in (ArtifactStatus.FAILED, ArtifactStatus.SCANNED):
            raise ArtifactImportBadRequestError(
                f"Artifact revision {revision_id} is {remote_status} on the remote Reservoir. "
                "Import it there first"
            )

    async def _get_updatable_vfolder(self, vfolder_uuid: VFolderUUID) -> VFolderData:
        """The vfolder an import writes into, once the caller is shown to hold UPDATE on it."""
        requester = current_user()
        if requester is None:
            raise UnreachableError("User context is not available")
        held = await self._permission_check.held_permissions(
            UserID(requester.user_id), [vfolder_uuid]
        )
        if not held.get(vfolder_uuid, Permission.NONE).covers(Permission.UPDATE):
            raise NotEnoughPermission(
                f"The caller has no update permission on vfolder {vfolder_uuid}"
            )
        return await self._vfolder_repository.get_by_id(vfolder_uuid)

    async def cleanup(
        self, action: CleanupArtifactRevisionAction
    ) -> CleanupArtifactRevisionActionResult:
        revision_data = await self._revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=action.artifact_revision_id)
        )

        if revision_data.status in {ArtifactStatus.SCANNED, *ArtifactStatus.import_in_progress()}:
            raise ArtifactRevisionDeletionBadRequestError(
                "Artifact revision status not ready to be deleted"
            )

        await self._artifact_repository.reset_artifact_revision_status(revision_data.id)
        artifact_data = await self._artifact_repository.get_artifact_by_id(
            revision_data.artifact_id
        )

        reservoir_config = self._config_provider.config.reservoir
        if reservoir_config is None:
            raise ServerMisconfiguredError("Reservoir configuration is missing")

        reservoir_archive_storage = reservoir_config.archive_storage
        # TODO: Abstract this.
        namespace = self._resolve_storage_namespace(reservoir_config)

        storage_data = None
        vfs_storage_data = None
        storage_namespace = None
        storage_host = None
        namespace_id = None
        storage_name = None

        try:
            storage_data = await self._object_storage_repository.get_by_name(
                reservoir_archive_storage
            )
        except ObjectStorageNotFoundError:
            vfs_storage_data = await self._vfs_storage_repository.get_by_name(
                reservoir_archive_storage
            )
            storage_namespace = (
                await self._storage_namespace_repository.get_by_storage_and_namespace(
                    vfs_storage_data.id, namespace
                )
            )
            storage_host = vfs_storage_data.host
            namespace_id = storage_namespace.id
            storage_name = vfs_storage_data.name
        else:
            storage_namespace = (
                await self._storage_namespace_repository.get_by_storage_and_namespace(
                    storage_data.id, namespace
                )
            )
            storage_host = storage_data.host
            namespace_id = storage_namespace.id
            storage_name = storage_data.name

        if storage_data is None and vfs_storage_data is None:
            raise ArtifactDeletionError("Storage data not found for artifact deletion")

        storage_proxy_client = self._storage_manager.get_manager_facing_client(storage_host)
        key = f"{artifact_data.name}/{revision_data.version}/"

        try:
            if vfs_storage_data is not None:
                await storage_proxy_client.delete_vfs_file(
                    storage_name, VFSDeleteFileReq(filepath=key)
                )
            else:
                await storage_proxy_client.delete_s3_object(
                    storage_name=storage_name,
                    bucket_name=storage_namespace.namespace,
                    req=DeleteObjectReq(
                        key=key,
                    ),
                )
        except Exception as e:
            raise ArtifactDeletionError("Failed to delete artifact from storage") from e

        await self.disassociate_with_storage(
            DisassociateWithStorageAction(
                artifact_revision_id=ArtifactRevisionID(revision_data.id),
                storage_namespace_id=namespace_id,
            )
        )

        artifact_revision = await self._revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=revision_data.id)
        )
        return CleanupArtifactRevisionActionResult(result=artifact_revision)

    async def delegate_import_revision_batch(
        self, action: DelegateImportArtifactRevisionBatchAction
    ) -> DelegateImportArtifactRevisionBatchActionResult:
        # If this is a leaf node, perform local import instead of delegation
        reservoir_cfg = self._config_provider.config.reservoir
        if reservoir_cfg is None:
            raise ServerMisconfiguredError("Reservoir configuration is missing")

        if not reservoir_cfg.use_delegation:
            registry_id = None
            if action.delegatee_target:
                registry_id = action.delegatee_target.target_registry_id

            registry_meta = await self._resolve_artifact_registry_meta(
                action.artifact_type, registry_id
            )

            try:
                # TODO: Improve this
                task_ids = []
                result: list[ArtifactRevisionData] = []
                for revision_id in action.artifact_revision_ids:
                    import_result = await self.import_revision(
                        ImportArtifactRevisionAction(
                            artifact_revision_id=ArtifactRevisionID(revision_id),
                            force=action.force,
                        )
                    )
                    task_ids.append(import_result.task_id)  # Keep None values for zip alignment
                    result.append(import_result.result)
            except Exception as e:
                raise RemoteReservoirArtifactImportError(
                    f"Failed to import artifacts from remote reservoir: {e}"
                ) from e

            return DelegateImportArtifactRevisionBatchActionResult(result=result, task_ids=task_ids)

        # If not a leaf node, perform delegation to remote reservoir
        registry_meta = await self._resolve_artifact_registry_meta(
            action.artifact_type, action.delegator_reservoir_id
        )
        registry_type = registry_meta.type
        registry_id = registry_meta.registry_id

        if registry_type != ArtifactRegistryType.RESERVOIR:
            raise ArtifactImportBadRequestError(
                "Only Reservoir type registry is supported for delegated import"
            )

        registry_data = await self._reservoir_registry_repository.get_reservoir_registry_data_by_id(
            registry_id
        )

        # Update remote_status to SCANNED for all revisions before delegation
        result_revisions: list[ArtifactRevisionData] = []
        for revision_id in action.artifact_revision_ids:
            revision_data = await self._revision_ops.get_field(
                ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(revision_id))
            )
            result_revisions.append(revision_data)

        # Pass delegatee_reservoir_id to delegator_reservoir_id for the remote call
        delegatee_reservoir_id = (
            action.delegatee_target.delegatee_reservoir_id if action.delegatee_target else None
        )
        req = DelegateImportArtifactsRequest(
            artifact_revision_ids=action.artifact_revision_ids,
            delegator_reservoir_id=delegatee_reservoir_id,
            delegatee_target=(
                DelegateeTargetInput(
                    delegatee_reservoir_id=action.delegatee_target.delegatee_reservoir_id,
                    target_registry_id=action.delegatee_target.target_registry_id,
                )
                if action.delegatee_target
                else None
            ),
            artifact_type=(
                v2_types.ArtifactType(action.artifact_type.value) if action.artifact_type else None
            ),
            options=ImportArtifactsOptionsInput(force=action.force),
        )

        remote_reservoir_client = ReservoirRegistryClient(registry_data=registry_data)
        client_resp = await remote_reservoir_client.delegate_import_artifacts(req)

        # Extract task_ids from remote response
        task_ids = [uuid.UUID(task.task_id) if task.task_id else None for task in client_resp.tasks]

        return DelegateImportArtifactRevisionBatchActionResult(
            result=result_revisions, task_ids=task_ids
        )

    async def _resolve_artifact_registry_meta(
        self, _artifact_type: ArtifactType | None, registry_id_or_none: uuid.UUID | None
    ) -> ArtifactRegistryData:
        if registry_id_or_none is None:
            artifact_registry_cfg = self._config_provider.config.artifact_registry
            if artifact_registry_cfg is None:
                raise ServerMisconfiguredError("Artifact registry configuration is missing.")

            # TODO: Handle `artifact_type` for other types
            registry_name = artifact_registry_cfg.model_registry
            registry_meta = (
                await self._artifact_registry_repository.get_artifact_registry_data_by_name(
                    registry_name
                )
            )
        else:
            registry_id = registry_id_or_none
            registry_meta = await self._artifact_registry_repository.get_artifact_registry_data(
                registry_id
            )

        return registry_meta

    def _is_latest_commit_hash(
        self, artifact_revision: ArtifactRevisionData, latest_commit_hash: str | None
    ) -> bool:
        """
        Used in huggingface import to check if the latest commit hash matches the stored digest.
        """
        if latest_commit_hash is None:
            return False
        return (
            artifact_revision.status == ArtifactStatus.AVAILABLE
            and artifact_revision.digest == latest_commit_hash
        )
