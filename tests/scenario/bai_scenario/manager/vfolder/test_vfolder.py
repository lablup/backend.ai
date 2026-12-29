"""자기 폴더를 만들고 조회하기, 그리고 누가 할 수 있는가."""

from __future__ import annotations

from dataclasses import dataclass
from datetime import UTC, datetime
from typing import override

import pytest

from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
from ai.backend.common.dto.manager.v2.vfolder.request import (
    CreateVFolderInput,
    ScopedSearchVFoldersInput,
)
from ai.backend.common.dto.manager.v2.vfolder.response import (
    SearchVFoldersPayload,
    VFolderNode,
)
from ai.backend.common.dto.manager.v2.vfolder.types import VFolderScope
from ai.backend.manager.api.adapters.vfolder.adapter import VFolderAdapter
from ai.backend.manager.errors.permission import NotEnoughPermission
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.testutils.scenario_steps import (
    Given,
    Says,
    Scenario,
    Then,
    When,
)
from bai_scenario.components.answers import TheCallIsRefused
from bai_scenario.components.nothing_is_found import NothingIsFound
from bai_scenario.components.vfolder import (
    AFolderMakerAndTheirDomain,
    SomeoneWhoMayMakeFolders,
    SomeoneWithNoGrant,
    TheFolderBelongsToTheMaker,
)
from bai_scenario.runner.acting import ActingAs
from bai_scenario.runner.planting import TestSeedingSession
from bai_scenario.runner.steps import run_scenario

MADE = "work"

type Answer = VFolderNode | SearchVFoldersPayload
type FolderStep = Scenario[TestSeedingSession, AFolderMakerAndTheirDomain, VFolderAdapter, Answer]


@dataclass(frozen=True)
class MakingAFolder(When[AFolderMakerAndTheirDomain, VFolderAdapter, Answer]):
    """자기 폴더를 하나 만든다."""

    named: str = MADE

    @override
    def operation(self) -> str:
        return "create"

    @override
    def describe(self, laid: AFolderMakerAndTheirDomain) -> str:
        return Says(
            f"{laid.caller.username}이 {self.named} 이라는 이름으로 vfolder 를 생성합니다",
            english=f"{laid.caller.username} creates a vfolder named {self.named}",
        )

    @override
    async def call(self, adapter: VFolderAdapter, laid: AFolderMakerAndTheirDomain) -> Answer:
        with ActingAs(laid.caller):
            payload = await adapter.create(CreateVFolderInput(name=self.named))
        return payload.vfolder


@dataclass(frozen=True)
class ListingMyFolders(When[AFolderMakerAndTheirDomain, VFolderAdapter, Answer]):
    """자기 폴더를 훑는다."""

    @override
    def operation(self) -> str:
        return "scoped_search"

    @override
    def describe(self, laid: AFolderMakerAndTheirDomain) -> str:
        return Says(
            f"{laid.caller.username}이 자기 vfolder 를 조회합니다",
            english=f"{laid.caller.username} lists their own vfolders",
        )

    @override
    async def call(self, adapter: VFolderAdapter, laid: AFolderMakerAndTheirDomain) -> Answer:
        with ActingAs(laid.caller):
            return await adapter.scoped_search(
                ScopedSearchVFoldersInput(
                    scope=VFolderScope(user=[UUIDScope(value=laid.caller.id)])
                )
            )


@dataclass(frozen=True)
class AGrantedUserMakesAFolderOfTheirOwn(
    Scenario[TestSeedingSession, AFolderMakerAndTheirDomain, VFolderAdapter, Answer]
):
    started: datetime

    @override
    def summary(self) -> str:
        return "a-user-granted-folder-create-makes-one-of-their-own"

    @override
    def describe(self) -> str:
        return Says(
            "자기 스코프에서 vfolder 생성 권한을 받은 사용자가 vfolder 를 생성하면, 그 vfolder 의 "
            "소유는 그 사용자에게 있습니다",
            english=(
                "when a user granted vfolder create in their own scope creates a vfolder, its "
                "ownership belongs to that user"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, AFolderMakerAndTheirDomain]:
        return SomeoneWhoMayMakeFolders()

    @override
    def when(self) -> When[AFolderMakerAndTheirDomain, VFolderAdapter, Answer]:
        return MakingAFolder()

    @override
    def then(self) -> Then[AFolderMakerAndTheirDomain, Answer]:
        return TheFolderBelongsToTheMaker(started=self.started, named=MADE)


@dataclass(frozen=True)
class AUserGrantedNothingMayNotMakeAFolder(
    Scenario[TestSeedingSession, AFolderMakerAndTheirDomain, VFolderAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-user-granted-nothing-may-not-make-a-folder"

    @override
    def describe(self) -> str:
        return Says(
            "아무 권한도 받지 않은 사용자가 vfolder 를 생성하려 하면 권한 부족으로 거부됩니다",
            english=(
                "when a user granted nothing tries to create a vfolder, it is rejected for lack "
                "of permission"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, AFolderMakerAndTheirDomain]:
        return SomeoneWithNoGrant()

    @override
    def when(self) -> When[AFolderMakerAndTheirDomain, VFolderAdapter, Answer]:
        return MakingAFolder(named="denied")

    @override
    def then(self) -> Then[AFolderMakerAndTheirDomain, Answer]:
        return TheCallIsRefused(NotEnoughPermission)


@dataclass(frozen=True)
class AUserWhoMadeNoFolderListsNone(
    Scenario[TestSeedingSession, AFolderMakerAndTheirDomain, VFolderAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-user-who-has-made-no-folder-lists-none"

    @override
    def describe(self) -> str:
        return Says(
            "vfolder 를 하나도 생성하지 않은 사용자가 자기 vfolder 를 조회하면, 응답은 비어 있습니다",
            english=(
                "when a user who has created no vfolder lists their own vfolders, the answer "
                "is empty"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, AFolderMakerAndTheirDomain]:
        return SomeoneWhoMayMakeFolders()

    @override
    def when(self) -> When[AFolderMakerAndTheirDomain, VFolderAdapter, Answer]:
        return ListingMyFolders()

    @override
    def then(self) -> Then[AFolderMakerAndTheirDomain, Answer]:
        return NothingIsFound()


SCENARIOS: list[FolderStep] = [
    AGrantedUserMakesAFolderOfTheirOwn(started=datetime.now(UTC)),
    AUserGrantedNothingMayNotMakeAFolder(),
    AUserWhoMadeNoFolderListsNone(),
]


@pytest.mark.parametrize("scenario", SCENARIOS, ids=lambda s: s.summary())
async def test_vfolder(
    scenario: FolderStep, adapter: VFolderAdapter, engine: ExtendedAsyncSAEngine
) -> None:
    await run_scenario(scenario, adapter, engine)
