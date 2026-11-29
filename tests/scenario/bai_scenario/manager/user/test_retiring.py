"""사용자 물리기, 되살리기, 지우기 — 무엇이 바뀌고 누가 할 수 있는가."""

from __future__ import annotations

import dataclasses
from dataclasses import dataclass
from datetime import UTC, datetime
from typing import Any, override
from uuid import UUID, uuid4

import pytest

from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.dto.manager.v2.user.request import (
    DeleteUserInput,
    PurgeUserInput,
    RestoreUserInput,
)
from ai.backend.common.dto.manager.v2.user.response import (
    BulkPurgeUsersPayload,
    DeleteUserPayload,
    DeleteUsersPayload,
    PurgeUserPayload,
    RestoreUserPayload,
    UserNode,
)
from ai.backend.manager.api.adapters.user.adapter import UserAdapter
from ai.backend.manager.data.domain.types import DomainData
from ai.backend.manager.data.permission.types import Permission
from ai.backend.manager.data.user.types import UserData, UserStatus
from ai.backend.manager.errors.auth import InsufficientPrivilege
from ai.backend.manager.errors.permission import NotEnoughPermission
from ai.backend.manager.errors.user import UserNotFound
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.services.user.actions.purge_user import BulkPurgeUserAction
from ai.backend.testutils.scenario_steps import (
    Answered,
    Condition,
    Given,
    Held,
    Refused,
    Same,
    SameAs,
    Scenario,
    Skipped,
    Then,
    Verdict,
    When,
)
from bai_scenario.components.answers import TheCallIsRefused
from bai_scenario.components.domain import WAS_HERE, SomeoneOf
from bai_scenario.components.user import AGrant, UserNodeLook
from bai_scenario.runner.acting import ActingAs
from bai_scenario.runner.planting import SeedingSession
from bai_scenario.runner.steps import run_scenario
from bai_scenario.seeds.domain.domain import SeedDomain
from bai_scenario.seeds.resource_policy.keypair import SeedKeypairPolicy
from bai_scenario.seeds.resource_policy.project import SeedProjectPolicy
from bai_scenario.seeds.resource_policy.user import SeedUserPolicy
from bai_scenario.seeds.seeder import Laid, Seeder, SeedNest
from bai_scenario.seeds.user.user import SeedUserOf

type Loaded = list[UserNode | Exception | None]
type Answer = (
    tuple[DeleteUserPayload | RestoreUserPayload, UserNode]
    | tuple[PurgeUserPayload, Loaded]
    | DeleteUserPayload
    | RestoreUserPayload
    | PurgeUserPayload
    | BulkPurgeUsersPayload
<<<<<<< HEAD
=======
    | DeleteUsersPayload
    | UserNode
    | BulkUpdateUsersPayload
>>>>>>> fe5e4635 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
)


@dataclass(frozen=True)
class ACallerAndATarget:
    """부르는 사람, 건드릴 사람, 그리고 지운 뒤를 읽어 볼 슈퍼관리자."""

    caller: UserData
    target: UserData
    overseer: UserData | None


@dataclass(frozen=True)
class ASuperadminAndUsers:
    """일괄로 지우는 사람과, 지울 사용자들. `missing`은 어떤 사용자도 아닌 id다."""

    caller: UserData
    users: tuple[UserData, ...]
    missing: UUID | None


@dataclass(frozen=True)
class SomeoneStandingAs(SeedNest[Laid[UserData]]):
    """그 도메인에 속한 사용자 한 명을 `status` 상태로. 매니저가 사용자를 만드는 경로를 그대로 탄다."""

    domain: Laid[DomainData]
    status: UserStatus

    @override
    def kind(self) -> str:
        return f"도메인에 속한 {self.status.value} 상태 사용자 한 명 준비"

    @override
    def lay(self, seed: Seeder) -> Laid[UserData]:
        seed.once(SeedProjectPolicy())
        policy = seed.creating(SeedUserPolicy())
        key_policy = seed.creating(SeedKeypairPolicy())
        return seed.provisioning(
            SeedUserOf(is_active=False, status=self.status), self.domain, policy, key_policy
        )


@dataclass(frozen=True)
class ATargetAndSomeone(Given[Any, ACallerAndATarget]):
    """한 도메인의 대상 사용자와 부르는 사람. 부르는 사람은 대상 사용자에 `permissions`를 받는다."""

    permissions: tuple[Permission, ...] = ()
    target_status: UserStatus = UserStatus.ACTIVE
    overseer: bool = False

    @override
    def describe(self) -> str:
        state = (
            "사용자"
            if self.target_status == UserStatus.ACTIVE
            else f"{self.target_status.value} 상태 사용자"
        )
        granted = (
            f", 부르는 사람은 대상에 대한 사용자 {', '.join(str(p.name) for p in self.permissions)} 권한을 받았다"
            if self.permissions
            else ", 부르는 사람은 아무 권한도 받지 않았다"
        )
        return f"도메인 하나와 대상 {state} 하나, 부르는 사람 하나{granted}"

    @override
    async def lay(self, seeding: Any) -> ACallerAndATarget:
        domain = await seeding.creating(SeedDomain(name_hint="home", description=WAS_HERE))
        target = await seeding.within(
            SomeoneOf(domain)
            if self.target_status == UserStatus.ACTIVE
            else SomeoneStandingAs(domain, self.target_status)
        )
        caller = await seeding.within(SomeoneOf(domain))
        if self.permissions:
            await seeding.within(AGrant.on_user(target, caller, *self.permissions))
        overseer = (
            await seeding.within(SomeoneOf(domain, role=UserRole.SUPERADMIN))
            if self.overseer
            else None
        )
        return ACallerAndATarget(
            seeding.made(caller),
            seeding.made(target),
            seeding.made(overseer) if overseer is not None else None,
        )


@dataclass(frozen=True)
class ASuperadminAndSomeUsers(Given[Any, ASuperadminAndUsers]):
    """한 도메인의 슈퍼관리자와 사용자 `count`명. `with_missing`이면 없는 id 하나를 곁들인다."""

    count: int
    with_missing: bool = False

    @override
    def describe(self) -> str:
        missing = ", 그리고 어떤 사용자도 아닌 id 하나" if self.with_missing else ""
        return f"도메인 하나와 슈퍼관리자 하나, 사용자 {self.count}명{missing}"

    @override
    async def lay(self, seeding: Any) -> ASuperadminAndUsers:
        domain = await seeding.creating(SeedDomain(name_hint="home", description=WAS_HERE))
        users = [await seeding.within(SomeoneOf(domain)) for _ in range(self.count)]
        caller = await seeding.within(SomeoneOf(domain, role=UserRole.SUPERADMIN))
        return ASuperadminAndUsers(
            seeding.made(caller),
            tuple(seeding.made(one) for one in users),
            uuid4() if self.with_missing else None,
        )


@dataclass(frozen=True)
class SomeoneGrantedOnTheDomain(Given[Any, ASuperadminAndUsers]):
    """한 도메인의 사용자 하나와, 도메인 스코프에서 사용자 HARD_DELETE를 받은 사람."""

    @override
    def describe(self) -> str:
        return "도메인 하나와 사용자 하나, 부르는 사람은 도메인 스코프의 사용자 HARD_DELETE 권한을 받았다"

    @override
    async def lay(self, seeding: Any) -> ASuperadminAndUsers:
        domain = await seeding.creating(SeedDomain(name_hint="home", description=WAS_HERE))
        user = await seeding.within(SomeoneOf(domain))
        caller = await seeding.within(SomeoneOf(domain))
        await seeding.within(AGrant.on_domain(domain, caller, Permission.HARD_DELETE))
        return ASuperadminAndUsers(seeding.made(caller), (seeding.made(user),), None)


@dataclass(frozen=True)
class DeletingTheTarget(When[ACallerAndATarget, UserAdapter, Answer]):
    """대상 사용자를 물린다. `then_reading`이면 뒤이어 그 사용자를 읽는다."""

    then_reading: bool = True

    @override
    def operation(self) -> str:
        return "delete_user_by_id"

    @override
    def describe(self, laid: ACallerAndATarget) -> str:
        after = " 뒤 다시 읽음" if self.then_reading else ""
        return f"{laid.caller.username}이 {laid.target.username}을 물림{after}"

    @override
    async def call(self, adapter: UserAdapter, laid: ACallerAndATarget) -> Answer:
        with ActingAs(laid.caller):
            payload = await adapter.delete_user_by_id(DeleteUserInput(user_id=laid.target.id))
            if not self.then_reading:
                return payload
            node = (await adapter.get(laid.target.id)).user
        return payload, node


@dataclass(frozen=True)
class RestoringTheTarget(When[ACallerAndATarget, UserAdapter, Answer]):
    """대상 사용자를 되살린다. `then_reading`이면 뒤이어 그 사용자를 읽는다."""

    then_reading: bool = True

    @override
    def operation(self) -> str:
        return "restore_user_by_id"

    @override
    def describe(self, laid: ACallerAndATarget) -> str:
        after = " 뒤 다시 읽음" if self.then_reading else ""
        return f"{laid.caller.username}이 {laid.target.username}을 되살림{after}"

    @override
    async def call(self, adapter: UserAdapter, laid: ACallerAndATarget) -> Answer:
        with ActingAs(laid.caller):
            payload = await adapter.restore_user_by_id(RestoreUserInput(user_id=laid.target.id))
            if not self.then_reading:
                return payload
            node = (await adapter.get(laid.target.id)).user
        return payload, node


@dataclass(frozen=True)
class PurgingTheTarget(When[ACallerAndATarget, UserAdapter, Answer]):
    """대상 사용자를 지운다. 넘겨받을 관리자는 부르는 사람이고, `to_nobody`면 없는 id다.

    지켜보는 슈퍼관리자가 있으면 뒤이어 그 사람이 대상을 일괄로 읽는다.
    """

    to_nobody: bool = False

    @override
    def operation(self) -> str:
        return "purge_user_by_id"

    @override
    def describe(self, laid: ACallerAndATarget) -> str:
        heir = "없는 관리자 id" if self.to_nobody else "자기"
        after = f", 뒤이어 {laid.overseer.username}이 일괄 읽음" if laid.overseer else ""
        return f"{laid.caller.username}이 {heir}에게 넘기며 {laid.target.username}을 지움{after}"

    @override
    async def call(self, adapter: UserAdapter, laid: ACallerAndATarget) -> Answer:
        heir = uuid4() if self.to_nobody else laid.caller.id
        with ActingAs(laid.caller):
            payload = await adapter.purge_user_by_id(
                PurgeUserInput(user_id=laid.target.id), admin_user_id=heir
            )
        if laid.overseer is None:
            return payload
        with ActingAs(laid.overseer):
            loaded = await adapter.batch_load_by_ids([UserID(laid.target.id)])
        return payload, loaded


@dataclass(frozen=True)
class PurgingInBulk(When[ASuperadminAndUsers, UserAdapter, Answer]):
    """사용자들을, 있으면 없는 id까지 함께 일괄로 지운다. 넘겨받는 사람은 부르는 사람이다."""

    @override
    def operation(self) -> str:
        return "bulk_purge_users"

    @override
    def describe(self, laid: ASuperadminAndUsers) -> str:
        names = ", ".join(one.username for one in laid.users)
        missing = "와 없는 id" if laid.missing is not None else ""
        return f"{laid.caller.username}이 {names}{missing}를 일괄로 지움"

    @override
    async def call(self, adapter: UserAdapter, laid: ASuperadminAndUsers) -> Answer:
        ids = [one.id for one in laid.users]
        if laid.missing is not None:
            ids.append(laid.missing)
        with ActingAs(laid.caller):
            return await adapter.bulk_purge_users(
                BulkPurgeUserAction(user_ids=ids, admin_user_id=laid.caller.id)
            )


@dataclass(frozen=True)
class DeletingInBulk(When[ASuperadminAndUsers, UserAdapter, Answer]):
    """사용자들을, 있으면 없는 id까지 함께 일괄로 지운다(soft delete)."""

    @override
    def operation(self) -> str:
        return "bulk_delete_users"

    @override
    def describe(self, laid: ASuperadminAndUsers) -> str:
        names = ", ".join(one.username for one in laid.users)
        if laid.missing is not None:
            return Says(
                f"{laid.caller.username}이 {names}와 없는 id 를 일괄로 삭제합니다",
                english=f"{laid.caller.username} bulk deletes {names} and an id that does not exist",
            )
        return Says(
            f"{laid.caller.username}이 {names}를 일괄로 삭제합니다",
            english=f"{laid.caller.username} bulk deletes {names}",
        )

    @override
    async def call(self, adapter: UserAdapter, laid: ASuperadminAndUsers) -> Answer:
        ids = [one.id for one in laid.users]
        if laid.missing is not None:
            ids.append(laid.missing)
        with ActingAs(laid.caller):
            return await adapter.bulk_delete_users(ids)


@dataclass(frozen=True)
class EveryoneIsDeleted(Then[ASuperadminAndUsers, Answer]):
    """성공이 오고, 지운 사용자 수가 심은 사용자 수와 같다."""

    @override
    def says(self) -> str:
        return Says(
            "지운 사용자 수가 응답으로 옵니다",
            english="the count of deleted users comes back",
        )

    @override
    def look(self, laid: ASuperadminAndUsers, answered: Answered[Answer]) -> list[Verdict]:
        payload = answered.response
        if not isinstance(payload, DeleteUsersPayload):
            return [Refused(InsufficientPrivilege, answered.raised)]
        return [Same("deleted_count", payload.deleted_count, len(laid.users))]


@dataclass(frozen=True)
class NoKey(Condition[str | None]):
    """기본 키가 비어 있다. 비활성 사용자의 기본 키는 활성이 아니다."""

    @override
    def says(self) -> str:
        return "활성 기본 키가 없어 비어 있다"

    @override
    def holds(self, got: str | None) -> bool:
        return got is None


@dataclass(frozen=True)
class TheTargetNowStands(Then[ACallerAndATarget, Answer]):
    """성공이 오고, 다시 읽은 대상은 `status` 상태다."""

    started: datetime
    status: str
    key_is_active: bool = True

    @override
    def says(self) -> str:
        return f"성공이 오고, 다시 읽은 사용자는 {self.status} 상태다"

    @override
    def look(self, laid: ACallerAndATarget, answered: Answered[Answer]) -> list[Verdict]:
        answer = answered.response
        if not isinstance(answer, tuple) or not isinstance(answer[1], UserNode):
            return [Refused(NotEnoughPermission, answered.raised)]
        payload, node = answer
        expected = dataclasses.replace(
            laid.target, status=self.status, status_info="admin-requested"
        )
        return [
            Same("success", payload.success, True),
            *UserNodeLook(self.started).verdicts(
                node,
                expected,
                main_access_key=None if self.key_is_active else NoKey(),
                at="뒤이은 읽기.",
            ),
        ]


@dataclass(frozen=True)
class TheTargetIsGone(Then[ACallerAndATarget, Answer]):
    """성공이 오고, 슈퍼관리자가 일괄로 읽으면 그 자리가 비어 온다."""

    @override
    def says(self) -> str:
        return "성공이 오고, 그 사용자를 더 찾을 수 없다"

    @override
    def look(self, laid: ACallerAndATarget, answered: Answered[Answer]) -> list[Verdict]:
        answer = answered.response
        if not isinstance(answer, tuple) or not isinstance(answer[1], list):
            return [Refused(NotEnoughPermission, answered.raised)]
        payload, loaded = answer
        return [
            Same("success", payload.success, True),
            Skipped("뒤이은 일괄 읽기", "없는 id에 superadmin이 받는 답은 아직 정해지지 않았다"),
        ]


@dataclass(frozen=True)
class EveryoneIsPurged(Then[ASuperadminAndUsers, Answer]):
    """심은 사용자가 모두 지워지고, 없는 id가 있으면 그것만 실패로 담긴다."""

    @override
    def says(self) -> str:
        return "지운 사용자 id와 개수, 그리고 실패가 온다"

    @override
    def look(self, laid: ASuperadminAndUsers, answered: Answered[Answer]) -> list[Verdict]:
        payload = answered.response
        if not isinstance(payload, BulkPurgeUsersPayload):
            return [Refused(InsufficientPrivilege, answered.raised)]
        seen: list[Verdict] = [
            Held(
                "successes",
                list(payload.successes),
                SameAs([one.id for one in laid.users], "심은 사용자 전부"),
            ),
            Same("purged_count", payload.purged_count, len(laid.users)),
        ]
        if laid.missing is None:
            seen.append(Same("failed", list(payload.failed), []))
        else:
            seen.append(
                Held(
                    "failed.user_id",
                    [one.user_id for one in payload.failed],
                    SameAs([laid.missing], "없는 id"),
                )
            )
            seen.append(Skipped("failed.message", "예외 문장은 바뀌어도 되는 값이다"))
        return seen


@dataclass(frozen=True)
class AGrantedUserDeletesAUser(Scenario[SeedingSession, ACallerAndATarget, UserAdapter, Answer]):
    started: datetime

    @override
    def summary(self) -> str:
        return "a-user-granted-soft-delete-marks-another-user-deleted"

    @override
    def describe(self) -> str:
        return "대상 사용자 스코프에서 SOFT_DELETE를 받은 사용자가 물리면, 성공이 오고 그 사용자 상태가 삭제로 바뀐다"

    @override
    def given(self) -> Given[SeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(permissions=(Permission.SOFT_DELETE, Permission.READ))

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return DeletingTheTarget()

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheTargetNowStands(started=self.started, status="deleted")


@dataclass(frozen=True)
class AUserGrantedNothingMayNotDelete(
    Scenario[SeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-user-granted-nothing-may-not-delete-another-user"

    @override
    def describe(self) -> str:
        return "역할 없이 물리려 하면, 엔티티 권한 문이 막는다"

    @override
    def given(self) -> Given[SeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone()

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return DeletingTheTarget(then_reading=False)

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheCallIsRefused(NotEnoughPermission)


@dataclass(frozen=True)
class AGrantedUserRestoresADeletedUser(
    Scenario[SeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    started: datetime

    @override
    def summary(self) -> str:
        return "a-user-granted-soft-delete-restores-a-deleted-user-to-active"

    @override
    def describe(self) -> str:
        return "대상 사용자 스코프에서 SOFT_DELETE를 받은 사용자가 삭제 상태 사용자를 되살리면, 성공이 오고 상태가 활성으로 바뀐다"

    @override
    def given(self) -> Given[SeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(
            permissions=(Permission.SOFT_DELETE, Permission.READ),
            target_status=UserStatus.DELETED,
        )

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return RestoringTheTarget()

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheTargetNowStands(started=self.started, status="active", key_is_active=False)


@dataclass(frozen=True)
class RestoringAnInactiveUserMakesThemActive(
    Scenario[SeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    started: datetime

    @override
    def summary(self) -> str:
        return "restoring-a-user-who-was-never-deleted-still-makes-them-active"

    @override
    def describe(self) -> str:
        return "권한 받은 사용자가 비활성 사용자를 되살리면, 현재 상태와 무관하게 활성이 된다"

    @override
    def given(self) -> Given[SeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(
            permissions=(Permission.SOFT_DELETE, Permission.READ),
            target_status=UserStatus.INACTIVE,
        )

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return RestoringTheTarget()

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheTargetNowStands(started=self.started, status="active", key_is_active=False)


@dataclass(frozen=True)
class AUserGrantedNothingMayNotRestore(
    Scenario[SeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-user-granted-nothing-may-not-restore-another-user"

    @override
    def describe(self) -> str:
        return "역할 없이 되살리려 하면, 엔티티 권한 문이 막는다"

    @override
    def given(self) -> Given[SeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(target_status=UserStatus.DELETED)

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return RestoringTheTarget(then_reading=False)

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheCallIsRefused(NotEnoughPermission)


@dataclass(frozen=True)
class AGrantedUserPurgesAUser(Scenario[SeedingSession, ACallerAndATarget, UserAdapter, Answer]):
    @override
    def summary(self) -> str:
        return "a-user-granted-hard-delete-purges-a-user-with-no-folders-or-sessions"

    @override
    def describe(self) -> str:
        return "대상 사용자 스코프에서 HARD_DELETE를 받은 사용자가 물리지 않은 사용자를 지워도, 성공이 오고 그 사용자를 더 찾을 수 없다"

    @override
    def given(self) -> Given[SeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(permissions=(Permission.HARD_DELETE,), overseer=True)

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return PurgingTheTarget()

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheTargetIsGone()


@dataclass(frozen=True)
class AUserGrantedNothingMayNotPurge(
    Scenario[SeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-user-granted-nothing-may-not-purge-another-user"

    @override
    def describe(self) -> str:
        return "역할 없이 지우려 하면, 엔티티 권한 문이 막는다"

    @override
    def given(self) -> Given[SeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone()

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return PurgingTheTarget()

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheCallIsRefused(NotEnoughPermission)


@dataclass(frozen=True)
class PurgingToNobodyIsRefused(Scenario[SeedingSession, ACallerAndATarget, UserAdapter, Answer]):
    @override
    def summary(self) -> str:
        return "purging-a-user-to-an-admin-who-does-not-exist-is-refused"

    @override
    def describe(self) -> str:
        return "권한 받은 사용자가 넘겨받을 관리자로 없는 id를 주면, 입력 검증이 막는다"

    @override
    def given(self) -> Given[SeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(permissions=(Permission.HARD_DELETE,))

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return PurgingTheTarget(to_nobody=True)

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheCallIsRefused(UserNotFound)


@dataclass(frozen=True)
class TheSuperadminPurgesTwoInBulk(
    Scenario[SeedingSession, ASuperadminAndUsers, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "the-superadmin-bulk-purge-answers-the-purged-ids-and-count"

    @override
    def describe(self) -> str:
        return (
            "전역 역할이 문인 일괄 지우기에서 슈퍼관리자가 사용자 둘을 주면, 두 id와 개수 둘이 온다"
        )

    @override
    def given(self) -> Given[SeedingSession, ASuperadminAndUsers]:
        return ASuperadminAndSomeUsers(count=2)

    @override
    def when(self) -> When[ASuperadminAndUsers, UserAdapter, Answer]:
        return PurgingInBulk()

    @override
    def then(self) -> Then[ASuperadminAndUsers, Answer]:
        return EveryoneIsPurged()


@dataclass(frozen=True)
class ABulkPurgeRecordsAMissingIdAsAFailure(
    Scenario[SeedingSession, ASuperadminAndUsers, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-bulk-purge-records-a-missing-id-as-a-failure"

    @override
    def describe(self) -> str:
        return "슈퍼관리자가 있는 사용자와 없는 id를 함께 주면, 하나는 지워지고 없는 id는 실패로 담긴다"

    @override
    def given(self) -> Given[SeedingSession, ASuperadminAndUsers]:
        return ASuperadminAndSomeUsers(count=1, with_missing=True)

    @override
    def when(self) -> When[ASuperadminAndUsers, UserAdapter, Answer]:
        return PurgingInBulk()

    @override
    def then(self) -> Then[ASuperadminAndUsers, Answer]:
        return EveryoneIsPurged()


@dataclass(frozen=True)
class AUserWhoIsNotTheSuperadminMayNotPurgeInBulk(
    Scenario[SeedingSession, ASuperadminAndUsers, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-user-who-is-not-the-superadmin-may-not-purge-in-bulk"

    @override
    def describe(self) -> str:
        return "도메인 스코프에서 HARD_DELETE를 받은 사용자라도 일괄 지우기를 하려 하면, 전역 역할 문이 막는다"

    @override
    def given(self) -> Given[SeedingSession, ASuperadminAndUsers]:
        return SomeoneGrantedOnTheDomain()

    @override
    def when(self) -> When[ASuperadminAndUsers, UserAdapter, Answer]:
        return PurgingInBulk()

    @override
    def then(self) -> Then[ASuperadminAndUsers, Answer]:
        return TheCallIsRefused(InsufficientPrivilege)


<<<<<<< HEAD
SCENARIOS: list[Scenario[SeedingSession, Any, UserAdapter, Answer]] = [
=======
@dataclass(frozen=True)
class TheSuperadminDeletesTwoInBulk(
    Scenario[TestSeedingSession, ASuperadminAndUsers, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "the-superadmin-bulk-delete-answers-the-deleted-count"

    @override
    def describe(self) -> str:
        return Says(
            "superadmin 이 사용자 둘을 일괄 삭제하면, 지운 사용자 수 둘이 응답으로 옵니다",
            english="when the superadmin bulk deletes two users, a count of two comes back",
        )

    @override
    def given(self) -> Given[TestSeedingSession, ASuperadminAndUsers]:
        return ASuperadminAndSomeUsers(count=2)

    @override
    def when(self) -> When[ASuperadminAndUsers, UserAdapter, Answer]:
        return DeletingInBulk()

    @override
    def then(self) -> Then[ASuperadminAndUsers, Answer]:
        return EveryoneIsDeleted()


@dataclass(frozen=True)
class ABulkDeleteWithAMissingIdIsRefusedAsAWhole(
    Scenario[TestSeedingSession, ASuperadminAndUsers, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-bulk-delete-with-a-missing-id-is-refused-as-a-whole"

    @override
    def describe(self) -> str:
        return Says(
            "superadmin 이 있는 사용자와 없는 id 를 함께 일괄 삭제하면, 요청 전체가 거부됩니다",
            english=(
                "when the superadmin bulk deletes an existing user and a missing id together, "
                "the whole request is refused"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ASuperadminAndUsers]:
        return ASuperadminAndSomeUsers(count=1, with_missing=True)

    @override
    def when(self) -> When[ASuperadminAndUsers, UserAdapter, Answer]:
        return DeletingInBulk()

    @override
    def then(self) -> Then[ASuperadminAndUsers, Answer]:
        return TheCallIsRefused(UserNotFound)


@dataclass(frozen=True)
class AUserWhoIsNotTheSuperadminMayNotDeleteInBulk(
    Scenario[TestSeedingSession, ASuperadminAndUsers, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "a-user-who-is-not-the-superadmin-may-not-delete-in-bulk"

    @override
    def describe(self) -> str:
        return Says(
            "도메인 스코프에서 권한을 받은 사용자라도 일괄 삭제를 하려 하면, "
            "전역 역할 문이 막습니다",
            english=(
                "even a user granted permissions in the domain scope is rejected by the global "
                "role gate when deleting in bulk"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ASuperadminAndUsers]:
        return SomeoneGrantedOnTheDomain()

    @override
    def when(self) -> When[ASuperadminAndUsers, UserAdapter, Answer]:
        return DeletingInBulk()

    @override
    def then(self) -> Then[ASuperadminAndUsers, Answer]:
        return TheCallIsRefused(InsufficientPrivilege)


@dataclass(frozen=True)
class ASuperadminAndThreeTargets:
    """일괄로 고치는 슈퍼관리자와, 활성 사용자 하나, 삭제 상태 사용자 둘."""

    caller: UserData
    active: UserData
    deleted: UserData
    other_deleted: UserData


@dataclass(frozen=True)
class ASuperadminWithActiveAndDeleted(Given[Any, ASuperadminAndThreeTargets]):
    """한 도메인의 슈퍼관리자와, 활성 사용자 하나, 삭제 상태 사용자 둘."""

    @override
    def describe(self) -> str:
        return Says(
            "도메인 하나와 superadmin 하나, 활성 사용자 하나, 삭제 상태 사용자 둘",
            english=("one domain, one superadmin, one active user, and two deleted users"),
        )

    @override
    async def lay(self, seeding: Any) -> ASuperadminAndThreeTargets:
        domain = await seeding.creating(TestSeedDomain(name_hint="home", description=WAS_HERE))
        active = await seeding.within(SomeoneOf(domain))
        deleted = await seeding.within(SomeoneStandingAs(domain, UserStatus.DELETED))
        other_deleted = await seeding.within(SomeoneStandingAs(domain, UserStatus.DELETED))
        caller = await seeding.within(SomeoneOf(domain, role=UserRole.SUPERADMIN))
        return ASuperadminAndThreeTargets(
            seeding.made(caller),
            seeding.made(active),
            seeding.made(deleted),
            seeding.made(other_deleted),
        )


@dataclass(frozen=True)
class EditingTheTarget(When[ACallerAndATarget, UserAdapter, Answer]):
    """대상 사용자를 `input`으로 수정한다."""

    input: UpdateUserInput
    says_what: str

    @override
    def operation(self) -> str:
        return "update_user_by_id"

    @override
    def describe(self, laid: ACallerAndATarget) -> str:
        return Says(
            f"{laid.caller.username}이 {laid.target.username}의 {self.says_what}",
            english=(
                f"{laid.caller.username} edits {laid.target.username}: "
                f"{in_language(self.says_what, Language.ENGLISH)}"
            ),
        )

    @override
    async def call(self, adapter: UserAdapter, laid: ACallerAndATarget) -> Answer:
        with ActingAs(laid.caller):
            payload = await adapter.update_user_by_id(laid.target.id, self.input)
        return payload.user


@dataclass(frozen=True)
class BulkEditingTheStatuses(When[ASuperadminAndThreeTargets, UserAdapter, Answer]):
    """활성 사용자는 DELETED로, 삭제 상태 사용자 하나는 ACTIVE로, 다른 하나는 전체 이름만 고친다."""

    @override
    def operation(self) -> str:
        return "bulk_update_users"

    @override
    def describe(self, laid: ASuperadminAndThreeTargets) -> str:
        return Says(
            f"{laid.caller.username}이 {laid.active.username}에 DELETED, "
            f"{laid.deleted.username}에 ACTIVE, {laid.other_deleted.username}에 전체 이름을 "
            "일괄 수정으로 줍니다",
            english=(
                f"{laid.caller.username} bulk edits: DELETED for {laid.active.username}, "
                f"ACTIVE for {laid.deleted.username}, and a full name for "
                f"{laid.other_deleted.username}"
            ),
        )

    @override
    async def call(self, adapter: UserAdapter, laid: ASuperadminAndThreeTargets) -> Answer:
        input = BulkUpdateUsersInput(
            users=[
                BulkUpdateUserItemInput(
                    user_id=laid.active.id, input=UpdateUserInput(status=UserStatusDTO.DELETED)
                ),
                BulkUpdateUserItemInput(
                    user_id=laid.deleted.id, input=UpdateUserInput(status=UserStatusDTO.ACTIVE)
                ),
                BulkUpdateUserItemInput(
                    user_id=laid.other_deleted.id, input=UpdateUserInput(full_name=RENAMED)
                ),
            ]
        )
        with ActingAs(laid.caller):
            return await adapter.bulk_update_users(input)


@dataclass(frozen=True)
class TheEditedNodeStands(Then[ACallerAndATarget, Answer]):
    """수정의 답으로 `status` 상태의 사용자 전체가 온다."""

    started: datetime
    status: str
    key_is_active: bool = True

    @override
    def says(self) -> str:
        return Says(
            f"{self.status} 상태의 사용자 전체가 응답으로 옵니다",
            english=f"the whole user in the {self.status} state comes back",
        )

    @override
    def look(self, laid: ACallerAndATarget, answered: Answered[Answer]) -> list[Verdict]:
        node = answered.response
        if not isinstance(node, UserNode):
            return [Refused(NotEnoughPermission, answered.raised)]
        expected = dataclasses.replace(
            laid.target, status=self.status, status_info="admin-requested"
        )
        return UserNodeLook(self.started).verdicts(
            node, expected, main_access_key=None if self.key_is_active else NoKey()
        )


@dataclass(frozen=True)
class TheDeletedTargetIsUntouched(Then[ACallerAndATarget, Answer]):
    """이미 삭제 상태인 대상 사용자가 그대로 온다."""

    started: datetime

    @override
    def says(self) -> str:
        return Says(
            "삭제 상태 그대로인 사용자 전체가 응답으로 옵니다",
            english="the whole user still in the deleted state comes back",
        )

    @override
    def look(self, laid: ACallerAndATarget, answered: Answered[Answer]) -> list[Verdict]:
        node = answered.response
        if not isinstance(node, UserNode):
            return [Refused(NotEnoughPermission, answered.raised)]
        return UserNodeLook(self.started).verdicts(node, laid.target, main_access_key=NoKey())


@dataclass(frozen=True)
class DeletedAndRestoredOneRefused(Then[ASuperadminAndThreeTargets, Answer]):
    """물린 사용자와 되살린 사용자는 수정 목록에, 삭제 상태에서 이름만 고친 사용자는 실패로 온다."""

    started: datetime

    @override
    def says(self) -> str:
        return Says(
            "삭제한 사용자와 복원한 사용자가 수정 목록에, 나머지 하나가 실패 목록에 옵니다",
            english=(
                "the deleted user and the restored user come back in the updated list and the "
                "remaining one in the failed list"
            ),
        )

    @override
    def look(self, laid: ASuperadminAndThreeTargets, answered: Answered[Answer]) -> list[Verdict]:
        payload = answered.response
        if not isinstance(payload, BulkUpdateUsersPayload):
            return [Refused(InsufficientPrivilege, answered.raised)]
        by_id = {node.id: node for node in payload.updated_users}
        seen: list[Verdict] = [
            Held(
                "updated_users.id",
                sorted(str(node.id) for node in payload.updated_users),
                SameAs(
                    sorted([str(laid.active.id), str(laid.deleted.id)]),
                    Says(
                        "DELETED 와 ACTIVE 를 준 사용자",
                        english="the users given DELETED and ACTIVE",
                    ),
                ),
            ),
            Held(
                "failed.user_id",
                [one.user_id for one in payload.failed],
                SameAs(
                    [laid.other_deleted.id],
                    Says(
                        "삭제 상태에서 전체 이름만 변경한 사용자",
                        english="the deleted user whose full name alone was changed",
                    ),
                ),
            ),
            Skipped(
                "failed.message",
                Says(
                    "예외 메시지는 변경되어도 되는 값입니다",
                    english="the exception message may change",
                ),
            ),
        ]
        if laid.active.id in by_id:
            seen.extend(
                UserNodeLook(self.started).verdicts(
                    by_id[laid.active.id],
                    dataclasses.replace(
                        laid.active, status="deleted", status_info="admin-requested"
                    ),
                    at="updated_users[deleted user].",
                )
            )
        if laid.deleted.id in by_id:
            seen.extend(
                UserNodeLook(self.started).verdicts(
                    by_id[laid.deleted.id],
                    dataclasses.replace(
                        laid.deleted, status="active", status_info="admin-requested"
                    ),
                    main_access_key=NoKey(),
                    at="updated_users[restored user].",
                )
            )
        return seen


@dataclass(frozen=True)
class EditingToDeletedDeletes(Scenario[TestSeedingSession, ACallerAndATarget, UserAdapter, Answer]):
    started: datetime

    @override
    def summary(self) -> str:
        return "an-edit-to-deleted-soft-deletes-the-user"

    @override
    def describe(self) -> str:
        return Says(
            "대상 사용자 스코프에서 SOFT_DELETE 와 READ 를 받은 사용자가 수정으로 DELETED 를 주면, "
            "삭제와 같이 삭제 상태가 됩니다",
            english=(
                "when a user granted SOFT_DELETE and READ in the target user scope gives "
                "DELETED in an edit, the user enters the deleted state as with a delete"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(permissions=(Permission.SOFT_DELETE, Permission.READ))

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return EditingTheTarget(
            UpdateUserInput(status=UserStatusDTO.DELETED),
            Says("상태에 DELETED 를 줍니다", english="sets the status to DELETED"),
        )

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheEditedNodeStands(started=self.started, status="deleted")


@dataclass(frozen=True)
class EditingToDeletedNeedsSoftDelete(
    Scenario[TestSeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "an-edit-to-deleted-is-refused-without-soft-delete"

    @override
    def describe(self) -> str:
        return Says(
            "대상 사용자 스코프에서 UPDATE 와 READ 만 받은 사용자가 수정으로 DELETED 를 주면, "
            "삭제의 엔티티 권한 문이 막습니다",
            english=(
                "when a user granted only UPDATE and READ in the target user scope gives "
                "DELETED in an edit, the entity permission gate of the delete rejects it"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(permissions=(Permission.UPDATE, Permission.READ))

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return EditingTheTarget(
            UpdateUserInput(status=UserStatusDTO.DELETED),
            Says("상태에 DELETED 를 줍니다", english="sets the status to DELETED"),
        )

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheCallIsRefused(NotEnoughPermission)


@dataclass(frozen=True)
class EditingADeletedUserToDeletedChangesNothing(
    Scenario[TestSeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    started: datetime

    @override
    def summary(self) -> str:
        return "an-edit-to-deleted-on-a-deleted-user-changes-nothing"

    @override
    def describe(self) -> str:
        return Says(
            "삭제 상태 사용자에 수정으로 DELETED 만 주면, "
            "아무것도 변경되지 않고 그 사용자가 응답으로 옵니다",
            english=(
                "when only DELETED is given in an edit of a deleted user, nothing changes and "
                "that user comes back"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(
            permissions=(Permission.SOFT_DELETE, Permission.READ),
            target_status=UserStatus.DELETED,
        )

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return EditingTheTarget(
            UpdateUserInput(status=UserStatusDTO.DELETED),
            Says("상태에 DELETED 를 줍니다", english="sets the status to DELETED"),
        )

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheDeletedTargetIsUntouched(started=self.started)


@dataclass(frozen=True)
class EditingADeletedUserToActiveRestores(
    Scenario[TestSeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    started: datetime

    @override
    def summary(self) -> str:
        return "an-edit-to-active-on-a-deleted-user-restores-the-user"

    @override
    def describe(self) -> str:
        return Says(
            "대상 사용자 스코프에서 SOFT_DELETE 와 READ 를 받은 사용자가 삭제 상태 사용자에 "
            "수정으로 ACTIVE 를 주면, 복원과 같이 활성이 됩니다",
            english=(
                "when a user granted SOFT_DELETE and READ in the target user scope gives ACTIVE "
                "in an edit of a deleted user, the user becomes active as with a restore"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(
            permissions=(Permission.SOFT_DELETE, Permission.READ),
            target_status=UserStatus.DELETED,
        )

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return EditingTheTarget(
            UpdateUserInput(status=UserStatusDTO.ACTIVE),
            Says("상태에 ACTIVE 를 줍니다", english="sets the status to ACTIVE"),
        )

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheEditedNodeStands(started=self.started, status="active", key_is_active=False)


@dataclass(frozen=True)
class EditingADeletedUserIsRefused(
    Scenario[TestSeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "an-edit-of-another-field-on-a-deleted-user-is-refused"

    @override
    def describe(self) -> str:
        return Says(
            "대상 사용자 스코프에서 UPDATE 와 READ 를 받은 사용자가 삭제 상태 사용자의 "
            "전체 이름을 변경하면, 삭제된 사용자라 거부됩니다",
            english=(
                "when a user granted UPDATE and READ in the target user scope changes the full "
                "name of a deleted user, it is rejected because the user is deleted"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(
            permissions=(Permission.UPDATE, Permission.READ),
            target_status=UserStatus.DELETED,
        )

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return EditingTheTarget(
            UpdateUserInput(full_name=RENAMED),
            Says("전체 이름을 변경합니다", english="changes the full name"),
        )

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheCallIsRefused(UserDeleted)


@dataclass(frozen=True)
class EditingToAnotherStatusIsRefused(
    Scenario[TestSeedingSession, ACallerAndATarget, UserAdapter, Answer]
):
    @override
    def summary(self) -> str:
        return "an-edit-to-a-status-other-than-active-or-inactive-is-refused"

    @override
    def describe(self) -> str:
        return Says(
            "대상 사용자 스코프에서 UPDATE 와 READ 를 받은 사용자가 수정으로 "
            "BEFORE_VERIFICATION 을 주면, 입력 검증이 막습니다",
            english=(
                "when a user granted UPDATE and READ in the target user scope gives "
                "BEFORE_VERIFICATION in an edit, input validation rejects it"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ACallerAndATarget]:
        return ATargetAndSomeone(permissions=(Permission.UPDATE, Permission.READ))

    @override
    def when(self) -> When[ACallerAndATarget, UserAdapter, Answer]:
        return EditingTheTarget(
            UpdateUserInput(status=UserStatusDTO.BEFORE_VERIFICATION),
            Says(
                "상태에 BEFORE_VERIFICATION 을 줍니다",
                english="sets the status to BEFORE_VERIFICATION",
            ),
        )

    @override
    def then(self) -> Then[ACallerAndATarget, Answer]:
        return TheCallIsRefused(UserModificationBadRequest)


@dataclass(frozen=True)
class ABulkEditDeletesAndRestoresPerItem(
    Scenario[TestSeedingSession, ASuperadminAndThreeTargets, UserAdapter, Answer]
):
    started: datetime

    @override
    def summary(self) -> str:
        return "a-bulk-edit-deletes-and-restores-per-item-and-refuses-a-deleted-user-edit"

    @override
    def describe(self) -> str:
        return Says(
            "superadmin 이 일괄 수정으로 활성 사용자에 DELETED, 삭제 상태 사용자에 ACTIVE, "
            "다른 삭제 상태 사용자에 전체 이름을 주면, 둘은 삭제와 복원을 거쳐 수정 목록에, "
            "하나는 실패로 담깁니다",
            english=(
                "when the superadmin bulk edits with DELETED for an active user, ACTIVE for a "
                "deleted user, and a full name for another deleted user, the first two are "
                "deleted and restored and come back in the updated list, and the third comes "
                "back as failed"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, ASuperadminAndThreeTargets]:
        return ASuperadminWithActiveAndDeleted()

    @override
    def when(self) -> When[ASuperadminAndThreeTargets, UserAdapter, Answer]:
        return BulkEditingTheStatuses()

    @override
    def then(self) -> Then[ASuperadminAndThreeTargets, Answer]:
        return DeletedAndRestoredOneRefused(started=self.started)


SCENARIOS: list[Scenario[TestSeedingSession, Any, UserAdapter, Answer]] = [
>>>>>>> fe5e4635 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
    AGrantedUserDeletesAUser(started=datetime.now(UTC)),
    AUserGrantedNothingMayNotDelete(),
    AGrantedUserRestoresADeletedUser(started=datetime.now(UTC)),
    RestoringAnInactiveUserMakesThemActive(started=datetime.now(UTC)),
    AUserGrantedNothingMayNotRestore(),
    AGrantedUserPurgesAUser(),
    AUserGrantedNothingMayNotPurge(),
    PurgingToNobodyIsRefused(),
    TheSuperadminPurgesTwoInBulk(),
    ABulkPurgeRecordsAMissingIdAsAFailure(),
    AUserWhoIsNotTheSuperadminMayNotPurgeInBulk(),
<<<<<<< HEAD
=======
    TheSuperadminDeletesTwoInBulk(),
    ABulkDeleteWithAMissingIdIsRefusedAsAWhole(),
    AUserWhoIsNotTheSuperadminMayNotDeleteInBulk(),
    EditingToDeletedDeletes(started=datetime.now(UTC)),
    EditingToDeletedNeedsSoftDelete(),
    EditingADeletedUserToDeletedChangesNothing(started=datetime.now(UTC)),
    EditingADeletedUserToActiveRestores(started=datetime.now(UTC)),
    EditingADeletedUserIsRefused(),
    EditingToAnotherStatusIsRefused(),
    ABulkEditDeletesAndRestoresPerItem(started=datetime.now(UTC)),
>>>>>>> fe5e4635 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
]


@pytest.mark.parametrize("scenario", SCENARIOS, ids=lambda s: s.summary())
async def test_retiring(
    scenario: Scenario[SeedingSession, Any, UserAdapter, Answer],
    adapter: UserAdapter,
    engine: ExtendedAsyncSAEngine,
) -> None:
    await run_scenario(scenario, adapter, engine)
