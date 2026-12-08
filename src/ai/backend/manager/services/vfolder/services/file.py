import uuid
from pathlib import PurePosixPath

from ai.backend.common.data.user.types import UserRole
from ai.backend.common.dto.storage.request import FileDeleteAsyncRequest
from ai.backend.common.types import (
    VFolderHostPermission,
    VFolderID,
)
from ai.backend.manager.config.provider import ManagerConfigProvider
<<<<<<< HEAD
from ai.backend.manager.data.vfolder.types import VFolderData
=======
from ai.backend.manager.data.vfolder.types import VFolderData, VFolderStatusSet
from ai.backend.manager.defs import is_unmanaged
>>>>>>> 226bbd98a (fix(BAI-2157): check the vfolder status in the v2 file operations (#17667))
from ai.backend.manager.errors.storage import VFolderInvalidParameter
from ai.backend.manager.models.storage import StorageSessionManager
from ai.backend.manager.models.vfolder import (
    is_unmanaged,
)
from ai.backend.manager.repositories.user.repository import UserRepository
from ai.backend.manager.repositories.vfolder.repository import VfolderRepository
from ai.backend.manager.services.vfolder.actions.file import (
    CreateArchiveDownloadSessionAction,
    CreateArchiveDownloadSessionActionResult,
    CreateDownloadSessionAction,
    CreateDownloadSessionActionResult,
    CreateUploadSessionAction,
    CreateUploadSessionActionResult,
    DeleteFilesAction,
    DeleteFilesActionResult,
    DeleteFilesAsyncAction,
    DeleteFilesAsyncActionResult,
    ListFilesAction,
    ListFilesActionResult,
    MkdirAction,
    MkdirActionResult,
    MoveFileAction,
    MoveFileActionResult,
    RenameFileAction,
    RenameFileActionResult,
)
from ai.backend.manager.services.vfolder.actions.file_v2 import (
    CreateDownloadSessionV2Action,
    CreateDownloadSessionV2ActionResult,
    DeleteFilesV2Action,
    DeleteFilesV2ActionResult,
    ListFilesV2Action,
    ListFilesV2ActionResult,
    MkdirV2Action,
    MkdirV2ActionResult,
    MoveFileV2Action,
    MoveFileV2ActionResult,
)
from ai.backend.manager.services.vfolder.services.vfolder import _check_vfolder_status
from ai.backend.manager.services.vfolder.types import FileInfo


class VFolderFileService:
    _config_provider: ManagerConfigProvider
    _storage_manager: StorageSessionManager
    _vfolder_repository: VfolderRepository
    _user_repository: UserRepository

    def __init__(
        self,
        config_provider: ManagerConfigProvider,
        storage_manager: StorageSessionManager,
        vfolder_repository: VfolderRepository,
        user_repository: UserRepository,
    ) -> None:
        self._config_provider = config_provider
        self._storage_manager = storage_manager
        self._vfolder_repository = vfolder_repository
        self._user_repository = user_repository

    async def _ensure_writable(
        self, vfolder_data: VFolderData, user_id: uuid.UUID, user_role: UserRole | None
    ) -> None:
        """Refuse the operation when the caller only holds read access on the folder."""
        access_infos = await self._vfolder_repository.get_access_infos([vfolder_data], user_id)
        self._vfolder_repository.ensure_writable(access_infos[0], user_role)

    async def upload_file(
        self, action: CreateUploadSessionAction
    ) -> CreateUploadSessionActionResult:
        # Get VFolder data using repository
        user = await self._user_repository.get_user_by_uuid(action.user_uuid)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_uuid, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("VFolder not found")

        # Check host permissions
        allowed_vfolder_types = (
            await self._config_provider.legacy_etcd_config_loader.get_vfolder_types()
        )
        await self._vfolder_repository.ensure_host_permission_allowed(
            vfolder_data.host,
            permission=VFolderHostPermission.UPLOAD_FILE,
            allowed_vfolder_types=allowed_vfolder_types,
            user_uuid=action.user_uuid,
            resource_policy=action.keypair_resource_policy,
            domain_name=vfolder_data.domain_name,
        )

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )

        # Create VFolderID from data
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )

        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        storage_reply = await manager_client.upload_file(
            volume_name,
            str(vfolder_id),
            action.path,
            action.size,
        )
        client_api_url = self._storage_manager.get_client_api_url(proxy_name)
        return CreateUploadSessionActionResult(
            vfolder_uuid=action.vfolder_uuid,
            token=storage_reply["token"],
            url=str(client_api_url / "upload"),
        )

    async def download_file(
        self, action: CreateDownloadSessionAction
    ) -> CreateDownloadSessionActionResult:
        # Get VFolder data using repository
        user = await self._user_repository.get_user_by_uuid(action.user_uuid)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_uuid, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("VFolder not found")

        # Check host permissions
        allowed_vfolder_types = (
            await self._config_provider.legacy_etcd_config_loader.get_vfolder_types()
        )
        await self._vfolder_repository.ensure_host_permission_allowed(
            vfolder_data.host,
            permission=VFolderHostPermission.DOWNLOAD_FILE,
            allowed_vfolder_types=allowed_vfolder_types,
            user_uuid=action.user_uuid,
            resource_policy=action.keypair_resource_policy,
            domain_name=vfolder_data.domain_name,
        )

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )

        # Create VFolderID from data
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )

        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        # For download, we need to handle the request differently as it includes extra params
        storage_reply = await manager_client.download_file(
            volume=volume_name,
            vfid=str(vfolder_id),
            relpath=action.path,
            archive=action.archive,
            unmanaged_path=vfolder_data.unmanaged_path,
        )
        client_api_url = self._storage_manager.get_client_api_url(proxy_name)
        return CreateDownloadSessionActionResult(
            vfolder_uuid=action.vfolder_uuid,
            token=storage_reply["token"],
            url=str(client_api_url / "download"),
        )

    async def create_archive_download_session(
        self, action: CreateArchiveDownloadSessionAction
    ) -> CreateArchiveDownloadSessionActionResult:
        allowed_vfolder_types = (
            await self._config_provider.legacy_etcd_config_loader.get_vfolder_types()
        )
        info = await self._vfolder_repository.get_validated_vfolder_id(
            action.vfolder_uuid,
            permission=VFolderHostPermission.DOWNLOAD_FILE,
            allowed_vfolder_types=allowed_vfolder_types,
            resource_policy=action.keypair_resource_policy,
        )
        if is_unmanaged(info.unmanaged_path):
            raise VFolderInvalidParameter(
                "Archive download is not supported for unmanaged vfolders"
            )

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(info.host, False)
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        storage_reply = await manager_client.create_archive_download_token(
            volume=volume_name,
            virtual_folder_id=str(info.vfolder_id),
            files=action.files,
            filename=action.filename,
        )
        client_api_url = self._storage_manager.get_client_api_url(proxy_name)
        return CreateArchiveDownloadSessionActionResult(
            vfolder_uuid=action.vfolder_uuid,
            token=storage_reply["token"],
            url=str(client_api_url / "download-archive"),
        )

    async def list_files(self, action: ListFilesAction) -> ListFilesActionResult:
        # Get user info and check VFolder access using repository
        user = await self._user_repository.get_user_by_uuid(action.user_uuid)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_uuid, user.id, user.domain_name
        )

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )

        # Create VFolderID from data
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )

        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        result = await manager_client.list_files(
            volume_name,
            str(vfolder_id),
            action.path,
        )
        return ListFilesActionResult(
            vfolder_uuid=action.vfolder_uuid,
            files=[
                FileInfo(
                    name=item["name"],
                    type=item["type"],
                    size=item["stat"]["size"],
                    mode=item["stat"]["mode"],
                    created=item["stat"]["created"],
                    modified=item["stat"]["modified"],
                )
                for item in result["items"]
            ],
        )

    async def rename_file(self, action: RenameFileAction) -> RenameFileActionResult:
        # Get VFolder data using repository
        user = await self._user_repository.get_user_by_uuid(action.user_uuid)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_uuid, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("VFolder not found")

        # Check host permissions
        allowed_vfolder_types = (
            await self._config_provider.legacy_etcd_config_loader.get_vfolder_types()
        )
        await self._vfolder_repository.ensure_host_permission_allowed(
            vfolder_data.host,
            permission=VFolderHostPermission.MODIFY,
            allowed_vfolder_types=allowed_vfolder_types,
            user_uuid=action.user_uuid,
            resource_policy=action.keypair_resource_policy,
            domain_name=vfolder_data.domain_name,
        )

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )

        # Create VFolderID from data
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )

        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        await manager_client.rename_file(
            volume_name,
            str(vfolder_id),
            action.target_path,
            action.new_name,
        )
        return RenameFileActionResult(vfolder_uuid=action.vfolder_uuid)

    async def delete_files(self, action: DeleteFilesAction) -> DeleteFilesActionResult:
        # Get user info and check VFolder access using repository
        user = await self._user_repository.get_user_by_uuid(action.user_uuid)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_uuid, user.id, user.domain_name
        )

        if not vfolder_data:
            raise VFolderInvalidParameter("The specified vfolder is not accessible.")

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )

        # Create VFolderID from data
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )

        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        await manager_client.delete_files(
            volume_name,
            str(vfolder_id),
            action.files,
            action.recursive,
        )
        return DeleteFilesActionResult(vfolder_uuid=action.vfolder_uuid)

    async def delete_files_async(
        self, action: DeleteFilesAsyncAction
    ) -> DeleteFilesAsyncActionResult:
        # Get user info and check VFolder access using repository
        user = await self._user_repository.get_user_by_uuid(action.user_uuid)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_uuid, user.id, user.domain_name
        )

        if not vfolder_data:
            raise VFolderInvalidParameter("The specified vfolder is not accessible.")

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )

        # Create VFolderID from data
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )

        # Create request DTO
        request = FileDeleteAsyncRequest(
            volume=volume_name,
            vfid=vfolder_id,
            relpaths=[PurePosixPath(file) for file in action.files],
            recursive=action.recursive,
        )

        # Call storage proxy client
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        response = await manager_client.delete_files_async(request)

        return DeleteFilesAsyncActionResult(
            vfolder_uuid=action.vfolder_uuid, task_id=response.bgtask_id
        )

    async def mkdir(self, action: MkdirAction) -> MkdirActionResult:
        if isinstance(action.path, list) and len(action.path) > 50:
            raise VFolderInvalidParameter("Too many directories specified.")

        # Get VFolder data using repository
        user = await self._user_repository.get_user_by_uuid(action.user_id)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_uuid, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("VFolder not found")

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )

        # Create VFolderID from data
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )

        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        storage_reply = await manager_client.mkdir(
            volume=volume_name,
            vfid=str(vfolder_id),
            relpath=action.path,
            exist_ok=action.exist_ok,
            parents=action.parents,
        )
        results = storage_reply["results"]
        return MkdirActionResult(
            vfolder_uuid=action.vfolder_uuid,
            results=results,
            storage_resp_status=200,
        )

    async def move_file(self, action: MoveFileAction) -> MoveFileActionResult:
        user = await self._user_repository.get_user_by_uuid(action.user_uuid)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_uuid, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("VFolder not found")

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        await manager_client.move_file(
            volume_name,
            str(vfolder_id),
            action.src,
            action.dst,
        )
        return MoveFileActionResult(vfolder_uuid=action.vfolder_uuid)

    async def list_files_v2(self, action: ListFilesV2Action) -> ListFilesV2ActionResult:
        """List files in a vfolder (v2). Resolves policy internally from user_id."""
<<<<<<< HEAD
        user = await self._user_repository.get_user_by_uuid(action.user_id)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_id, user.id, user.domain_name
        )
=======
        vfolder_data = await self._vfolder_repository.get_by_id(action.vfolder_uuid)
        await _check_vfolder_status(vfolder_data.status, VFolderStatusSet.READABLE)
>>>>>>> 226bbd98a (fix(BAI-2157): check the vfolder status in the v2 file operations (#17667))

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        result = await manager_client.list_files(
            volume_name,
            str(vfolder_id),
            action.path,
        )
        return ListFilesV2ActionResult(
            files=[
                FileInfo(
                    name=item["name"],
                    type=item["type"],
                    size=item["stat"]["size"],
                    mode=item["stat"]["mode"],
                    created=item["stat"]["created"],
                    modified=item["stat"]["modified"],
                )
                for item in result["items"]
            ],
        )

    async def mkdir_v2(self, action: MkdirV2Action) -> MkdirV2ActionResult:
        """Create directories in a vfolder (v2). Resolves policy internally from user_id."""
        if isinstance(action.path, list) and len(action.path) > 50:
            raise VFolderInvalidParameter("Too many directories specified.")

<<<<<<< HEAD
        user = await self._user_repository.get_user_by_uuid(action.user_id)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_id, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("VFolder not found")
        await self._ensure_writable(vfolder_data, action.user_id, user.role)
=======
        vfolder_data = await self._vfolder_repository.get_by_id(action.vfolder_uuid)
        await _check_vfolder_status(vfolder_data.status, VFolderStatusSet.UPDATABLE)
>>>>>>> 226bbd98a (fix(BAI-2157): check the vfolder status in the v2 file operations (#17667))

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        await manager_client.mkdir(
            volume=volume_name,
            vfid=str(vfolder_id),
            relpath=action.path,
            exist_ok=action.exist_ok,
            parents=action.parents,
        )
        return MkdirV2ActionResult()

    async def move_file_v2(self, action: MoveFileV2Action) -> MoveFileV2ActionResult:
        """Move a file within a vfolder (v2). Resolves policy internally from user_id."""
<<<<<<< HEAD
        user = await self._user_repository.get_user_by_uuid(action.user_id)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_id, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("VFolder not found")
        await self._ensure_writable(vfolder_data, action.user_id, user.role)
=======
        vfolder_data = await self._vfolder_repository.get_by_id(action.vfolder_uuid)
        await _check_vfolder_status(vfolder_data.status, VFolderStatusSet.UPDATABLE)
>>>>>>> 226bbd98a (fix(BAI-2157): check the vfolder status in the v2 file operations (#17667))

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        await manager_client.move_file(
            volume_name,
            str(vfolder_id),
            action.src,
            action.dst,
        )
        return MoveFileV2ActionResult()

    async def delete_files_v2(self, action: DeleteFilesV2Action) -> DeleteFilesV2ActionResult:
        """Delete files in a vfolder (v2). Resolves policy internally from user_id."""
<<<<<<< HEAD
        user = await self._user_repository.get_user_by_uuid(action.user_id)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_id, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("The specified vfolder is not accessible.")
        await self._ensure_writable(vfolder_data, action.user_id, user.role)
=======
        vfolder_data = await self._vfolder_repository.get_by_id(action.vfolder_uuid)
        await _check_vfolder_status(vfolder_data.status, VFolderStatusSet.UPDATABLE)
>>>>>>> 226bbd98a (fix(BAI-2157): check the vfolder status in the v2 file operations (#17667))

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )
        request = FileDeleteAsyncRequest(
            volume=volume_name,
            vfid=vfolder_id,
            relpaths=[PurePosixPath(f) for f in action.files],
            recursive=action.recursive,
        )
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        response = await manager_client.delete_files_async(request)
        return DeleteFilesV2ActionResult(bgtask_id=str(response.bgtask_id))

    async def download_file_v2(
        self, action: CreateDownloadSessionV2Action
    ) -> CreateDownloadSessionV2ActionResult:
        """Create a download session (v2). Resolves policy internally from user_id."""
<<<<<<< HEAD
        user = await self._user_repository.get_user_by_uuid(action.user_id)
        if not user.domain_name:
            raise VFolderInvalidParameter("User has no domain assigned")
        vfolder_data = await self._vfolder_repository.get_by_id_validated(
            action.vfolder_id, user.id, user.domain_name
        )
        if not vfolder_data:
            raise VFolderInvalidParameter("VFolder not found")
=======
        vfolder_data = await self._vfolder_repository.get_by_id(action.vfolder_uuid)
        await _check_vfolder_status(vfolder_data.status, VFolderStatusSet.READABLE)
>>>>>>> 226bbd98a (fix(BAI-2157): check the vfolder status in the v2 file operations (#17667))

        # Host permission check — resolved from user_id
        await self._vfolder_repository.ensure_host_permission_allowed_by_user(
            vfolder_data.host,
            permission=VFolderHostPermission.DOWNLOAD_FILE,
            user_uuid=action.user_id,
        )

        proxy_name, volume_name = self._storage_manager.get_proxy_and_volume(
            vfolder_data.host, is_unmanaged(vfolder_data.unmanaged_path)
        )
        vfolder_id = VFolderID(
            quota_scope_id=vfolder_data.quota_scope_id,
            folder_id=vfolder_data.id,
        )
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)
        storage_reply = await manager_client.download_file(
            volume=volume_name,
            vfid=str(vfolder_id),
            relpath=action.path,
            archive=action.archive,
            unmanaged_path=vfolder_data.unmanaged_path,
        )
        client_api_url = self._storage_manager.get_client_api_url(proxy_name)
        return CreateDownloadSessionV2ActionResult(
            token=storage_reply["token"],
            url=str(client_api_url / "download"),
        )
