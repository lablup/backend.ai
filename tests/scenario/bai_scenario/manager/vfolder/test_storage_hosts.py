"""자기 폴더를 어느 스토리지 호스트에 만들 수 있는가."""

from __future__ import annotations

from dataclasses import dataclass
from datetime import UTC, datetime
from typing import Any, override

import pytest

from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.dto.manager.v2.vfolder.request import CreateVFolderInput
from ai.backend.common.dto.manager.v2.vfolder.response import VFolderNode
from ai.backend.common.types import VFolderHostPermission, VFolderHostPermissionMap
from ai.backend.manager.api.adapters.vfolder.adapter import VFolderAdapter
from ai.backend.manager.errors.storage import InsufficientStoragePermission
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.testutils.scenario_steps import Given, Says, Scenario, Then, When
from bai_scenario.components.answers import TheCallIsRefused
from bai_scenario.components.domain import WAS_HERE
from bai_scenario.components.vfolder import (
    STORAGE_HOST,
    AFolderMakerAndTheirDomain,
    SomeoneMakingFolders,
    TheFolderBelongsToTheMaker,
)
from bai_scenario.runner.acting import ActingAs
from bai_scenario.runner.planting import TestSeedingSession
from bai_scenario.runner.steps import run_scenario
from bai_scenario.seeds.domain.domain import TestSeedDomain
from bai_scenario.seeds.project.project import TestSeedProject
from bai_scenario.seeds.resource_policy.project import TestSeedProjectPolicy

MADE = "team-work"

type HostStep = Scenario[
    TestSeedingSession, AFolderMakerAndTheirDomain, VFolderAdapter, VFolderNode
]


@dataclass(frozen=True)
class AHostOnlyAProjectAllows(Given[Any, AFolderMakerAndTheirDomain]):
    """호스트를 프로젝트 하나만 허용하고, 사용자가 그 프로젝트 멤버인지는 행이 정한다."""

    joined: bool

    @override
    def describe(self) -> str:
        member_ko = "그 프로젝트 멤버인" if self.joined else "그 프로젝트 멤버가 아닌"
        member_en = "a member of" if self.joined else "not a member of"
        return Says(
            f"도메인과 키페어 정책은 {STORAGE_HOST} 를 허용하지 않고 프로젝트 하나만 허용하며, "
            f"자기 vfolder 를 생성할 수 있는 {member_ko} 사용자 한 명",
            english=(
                f"neither the domain nor the keypair policy allows {STORAGE_HOST}, only one "
                f"project does, and one user who can create their own vfolders is {member_en} "
                "that project"
            ),
        )

    @override
    async def lay(self, seeding: Any) -> AFolderMakerAndTheirDomain:
        domain = await seeding.creating(TestSeedDomain(name_hint="home", description=WAS_HERE))
        granted = await seeding.within(SomeoneMakingFolders(domain, vfolder_hosts=()))
        policy = await seeding.once(TestSeedProjectPolicy())
        project = await seeding.creating_from_two(
            TestSeedProject(
                name_hint="team",
                allowed_vfolder_hosts=VFolderHostPermissionMap({
                    STORAGE_HOST: set(VFolderHostPermission),
                }),
            ),
            domain,
            policy,
        )
        if self.joined:
            await seeding.joining(
                project,
                granted.user,
                project_id=lambda p: ProjectID(p.id),
                user_id=lambda u: UserID(u.id),
            )
        return AFolderMakerAndTheirDomain(seeding.made(domain), seeding.made(granted.user))


@dataclass(frozen=True)
class MakingAFolderOnTheHost(When[AFolderMakerAndTheirDomain, VFolderAdapter, VFolderNode]):
    """그 호스트에 자기 폴더를 하나 만든다."""

    @override
    def operation(self) -> str:
        return "create"

    @override
    def describe(self, laid: AFolderMakerAndTheirDomain) -> str:
        return Says(
            f"{laid.caller.username}이 {STORAGE_HOST} 에 {MADE} 라는 이름으로 vfolder 를 "
            "생성합니다",
            english=(f"{laid.caller.username} creates a vfolder named {MADE} on {STORAGE_HOST}"),
        )

    @override
    async def call(self, adapter: VFolderAdapter, laid: AFolderMakerAndTheirDomain) -> VFolderNode:
        with ActingAs(laid.caller):
            payload = await adapter.create(CreateVFolderInput(name=MADE, host=STORAGE_HOST))
        return payload.vfolder


@dataclass(frozen=True)
class AProjectMemberMakesAFolderOnTheProjectsHost(
    Scenario[TestSeedingSession, AFolderMakerAndTheirDomain, VFolderAdapter, VFolderNode]
):
    started: datetime

    @override
    def summary(self) -> str:
        return "a-project-member-makes-their-own-folder-on-a-host-only-the-project-allows"

    @override
    def describe(self) -> str:
        return Says(
            "도메인과 키페어 정책이 허용하지 않아도, 사용자가 속한 프로젝트가 허용하는 호스트에는 "
            "그 사용자가 자기 vfolder 를 생성할 수 있습니다",
            english=(
                "a user can create their own vfolder on a host that a project they belong to "
                "allows, even when neither the domain nor the keypair policy allows it"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, AFolderMakerAndTheirDomain]:
        return AHostOnlyAProjectAllows(joined=True)

    @override
    def when(self) -> When[AFolderMakerAndTheirDomain, VFolderAdapter, VFolderNode]:
        return MakingAFolderOnTheHost()

    @override
    def then(self) -> Then[AFolderMakerAndTheirDomain, VFolderNode]:
        return TheFolderBelongsToTheMaker(started=self.started, named=MADE)


@dataclass(frozen=True)
class AUserOutsideTheProjectMayNotMakeAFolderOnItsHost(
    Scenario[TestSeedingSession, AFolderMakerAndTheirDomain, VFolderAdapter, VFolderNode]
):
    @override
    def summary(self) -> str:
        return "a-user-outside-the-project-may-not-make-their-own-folder-on-its-host"

    @override
    def describe(self) -> str:
        return Says(
            "도메인, 키페어 정책, 사용자가 속한 프로젝트 어디에서도 허용하지 않는 호스트에 "
            "자기 vfolder 를 생성하려 하면 거부됩니다",
            english=(
                "when a user tries to create their own vfolder on a host that none of the "
                "domain, the keypair policy and the projects they belong to allows, it is "
                "rejected"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, AFolderMakerAndTheirDomain]:
        return AHostOnlyAProjectAllows(joined=False)

    @override
    def when(self) -> When[AFolderMakerAndTheirDomain, VFolderAdapter, VFolderNode]:
        return MakingAFolderOnTheHost()

    @override
    def then(self) -> Then[AFolderMakerAndTheirDomain, VFolderNode]:
        return TheCallIsRefused(InsufficientStoragePermission)


SCENARIOS: list[HostStep] = [
    AProjectMemberMakesAFolderOnTheProjectsHost(started=datetime.now(UTC)),
    AUserOutsideTheProjectMayNotMakeAFolderOnItsHost(),
]


@pytest.mark.parametrize("scenario", SCENARIOS, ids=lambda s: s.summary())
async def test_storage_hosts(
    scenario: HostStep, adapter: VFolderAdapter, engine: ExtendedAsyncSAEngine
) -> None:
    await run_scenario(scenario, adapter, engine)
