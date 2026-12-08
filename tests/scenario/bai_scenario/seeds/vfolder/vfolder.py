"""Write specs for a folder.

A folder lands in a project: a person's own in the project that is theirs alone, a
project's in that project. Which one is the creator's to settle.
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import override

from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.types import QuotaScopeID, QuotaScopeType, VFolderMountPolicy
from ai.backend.manager.data.project.types import ProjectData
from ai.backend.manager.data.user.types import UserData
from ai.backend.manager.data.vfolder.types import VFolderData, VFolderOperationStatus
from ai.backend.manager.models.vfolder.creators import (
    PersonalVFolderCreator,
    ProjectVFolderCreator,
)
from bai_scenario.seeds.seeder import Naming, SeedRowFrom, SeedRowFromTwo


@dataclass(frozen=True)
class SeedPersonalVFolder(SeedRowFrom[UserData, VFolderData]):
    """A ready folder of the given person's own, on the given host."""

    host: str
    name_hint: str = "folder"
    default_mount_permission: VFolderMountPolicy | None = None

    @override
    def kind(self) -> str:
        return "개인 폴더"

    @override
    def detail(self) -> str:
        mount = (
            f", 남에게는 {self.default_mount_permission.value}로 마운트된다"
            if self.default_mount_permission is not None
            else ""
        )
        return f"그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다{mount}"

    @override
    def name(self, naming: Naming) -> str:
        return naming(self.name_hint)

    @override
    def seed(self, name: str, source: UserData) -> PersonalVFolderCreator:
        return PersonalVFolderCreator(
            name=name,
            quota_scope_id=str(QuotaScopeID(QuotaScopeType.USER, source.id)),
            host=self.host,
            creator_id=source.id,
            status=VFolderOperationStatus.READY,
            user=UserID(source.id),
            default_mount_permission=self.default_mount_permission,
        )


@dataclass(frozen=True)
<<<<<<< HEAD
class SeedProjectVFolder(SeedRowFromTwo[ProjectData, UserData, VFolderData]):
    """A ready folder of the given project, made by the given person, on the given host."""
=======
class TestSeedUnmanagedPersonalVFolder(TestSeedRowFrom[UserData, VFolderData]):
    """A folder of the given person's own that names a path the manager does not own."""

    host: str
    name_hint: str = "unmanaged"
    unmanaged_path: str = "/mnt/unmanaged"
    status: VFolderOperationStatus = VFolderOperationStatus.READY

    @override
    def kind(self) -> str:
        return Says("개인 vfolder", english="Personal vfolder")

    @override
    def detail(self) -> str:
        return Says(
            "그 사람의 개인 프로젝트에 놓이고, 관리하지 않는 경로를 가리킵니다",
            english="is placed in that person's personal project and points at a path"
            " the manager does not own",
        )

    @override
    def name(self, naming: Naming) -> str:
        return naming(self.name_hint)

    @override
    def seed(self, name: str, source: UserData) -> UnmanagedPersonalVFolderCreator:
        return UnmanagedPersonalVFolderCreator(
            name=name,
            quota_scope_id=str(QuotaScopeID(QuotaScopeType.USER, source.id)),
            host=self.host,
            creator_id=source.id,
            status=self.status,
            user=UserID(source.id),
            unmanaged_path=self.unmanaged_path,
        )


@dataclass(frozen=True)
class TestSeedProjectVFolder(TestSeedRowFromTwo[ProjectData, UserData, VFolderData]):
    """A folder of the given project, made by the given person, on the given host."""
>>>>>>> 9d04cbbc (fix(BAI-2010): use the project's domain for a project's vfolders and host listing (#17582))

    host: str
    name_hint: str = "folder"

    @override
    def kind(self) -> str:
        return "프로젝트 폴더"

    @override
    def detail(self) -> str:
        return "프로젝트에 놓이고, 쓸 수 있는 상태다"

    @override
    def name(self, naming: Naming) -> str:
        return naming(self.name_hint)

    @override
    def seed(self, name: str, first: ProjectData, second: UserData) -> ProjectVFolderCreator:
        return ProjectVFolderCreator(
            name=name,
            quota_scope_id=str(QuotaScopeID(QuotaScopeType.PROJECT, first.id)),
            host=self.host,
            creator_id=second.id,
            status=VFolderOperationStatus.READY,
            project=ProjectID(first.id),
        )
