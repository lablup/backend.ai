"""Shared contexts, inputs, and assertions for container registry scenarios."""

from __future__ import annotations

import uuid
from abc import ABC, abstractmethod
from collections.abc import Callable
from dataclasses import dataclass
from typing import Any, override

import sqlalchemy as sa

from ai.backend.common.container_registry import AllowedGroupsModel, ContainerRegistryType
from ai.backend.common.data.entity.container_registry import (
    ContainerRegistryEntityType,
    ContainerRegistryID,
)
from ai.backend.common.data.entity.domain import DomainEntityType, DomainID
from ai.backend.common.data.entity.global_entity import GlobalEntityName
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.types import EntityIdentifier, EntityType, GlobalEntityType
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.user.types import UserRole
from ai.backend.common.dto.manager.v2.container_registry.request import AllowedGroupsInput
from ai.backend.common.dto.manager.v2.container_registry.response import (
    ContainerRegistryNode,
    ScopedSearchContainerRegistriesPayload,
)
from ai.backend.manager.data.container_registry.types import ContainerRegistryData
from ai.backend.manager.data.domain.types import DomainData
from ai.backend.manager.data.permission.global_entity import global_entity_id
from ai.backend.manager.data.permission.types import Permission
from ai.backend.manager.data.project.types import ProjectData
from ai.backend.manager.data.user.types import UserData
from ai.backend.manager.models.association_container_registries_groups.row import (
    AssociationContainerRegistriesGroupsRow,
)
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.placeholders import SECRET_KEY_PLACEHOLDER
from ai.backend.testutils.scenario_steps import (
    Answered,
    Given,
    Held,
    Same,
    SameAs,
    Says,
    Skipped,
    Then,
    Verdict,
)
from bai_scenario.components.answers import MissingResponse
from bai_scenario.components.domain import SomeoneOf
from bai_scenario.runner.planting import TestSeedingSession
from bai_scenario.seeds.domain.domain import TestSeedDomain
from bai_scenario.seeds.image.registry import (
    AllowDomain,
    AllowProject,
    AllowProjectAsDefault,
    TestSeedContainerRegistry,
)
from bai_scenario.seeds.project.project import TestSeedProject
from bai_scenario.seeds.rbac.role import TestSeedPermission, TestSeedRole
from bai_scenario.seeds.resource_policy.project import TestSeedProjectPolicy
from bai_scenario.seeds.seeder import Laid, TestSeeder, TestSeedNest

MISSING_ENTITY_ID = uuid.UUID("00000000-0000-0000-0000-0000000000ff")
"""어떤 행에도 대응하지 않는 ID."""

EXTRA_WITH_CREDENTIALS = {
    "access_key": "scenario-access-key",
    "secret_access_key": "scenario-secret-access-key",
    "webhook_auth_header": "scenario-webhook-auth-header",
    "region": "us-east-1",
}
"""자격증명과 비밀이 아닌 설정이 함께 든 extra."""

EXTRA_WITH_CREDENTIALS_MASKED = {
    "access_key": SECRET_KEY_PLACEHOLDER,
    "secret_access_key": SECRET_KEY_PLACEHOLDER,
    "webhook_auth_header": SECRET_KEY_PLACEHOLDER,
    "region": "us-east-1",
}
"""superadmin 이 아닌 호출자가 `EXTRA_WITH_CREDENTIALS` 대신 받는 값."""


@dataclass(frozen=True)
class AProjectAndACaller:
    project: ProjectData
    caller: UserData


@dataclass(frozen=True)
class ARegistryAndACaller:
    registry: ContainerRegistryData
    caller: UserData
    project: ProjectData | None = None


@dataclass(frozen=True)
class ManyRegistriesAndACaller:
    """레지스트리 여러 개와 호출자. `matching_registry`는 검색 필터와 일치한다."""

    registries: tuple[ContainerRegistryData, ...]
    matching_registry: ContainerRegistryData
    caller: UserData


@dataclass(frozen=True)
class ARegistryToAllowAndACaller:
    registry: ContainerRegistryData
    project: ProjectData
    caller: UserData


@dataclass(frozen=True)
class NoRegistryYet(Given[TestSeedingSession, AProjectAndACaller]):
    role: UserRole = UserRole.USER

    @override
    def describe(self) -> str:
        return Says(
            f"레지스트리 없음, 프로젝트 하나, 도메인 하나에 속한 {self.role.value} 한 명",
            english=f"no registry, one project, and one {self.role.value} in one domain",
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> AProjectAndACaller:
        domain = await seeding.creating(TestSeedDomain(name_hint="home"))
        policy = await seeding.once(TestSeedProjectPolicy())
        project = await seeding.creating_from_two(TestSeedProject(), domain, policy)
        caller = await seeding.within(SomeoneOf(domain, role=self.role))
        return AProjectAndACaller(seeding.made(project), seeding.made(caller))


@dataclass(frozen=True)
class ARegistryAndSomeone(Given[TestSeedingSession, ARegistryAndACaller]):
    role: UserRole = UserRole.USER
    name_hint: str = "host"
    with_project: bool = False
    allowed: bool = False
    keeps_registry: bool = False
    keeps_public: bool = False

    @override
    def describe(self) -> str:
        project_ko = ", 프로젝트 하나" if self.with_project or self.allowed else ""
        project_en = ", one project" if self.with_project or self.allowed else ""
        allowed_ko = "가 이미 허용돼 있음" if self.allowed else ""
        allowed_en = " already allowed to it" if self.allowed else ""
        kept_ko = [
            place
            for place, given in (("레지스트리", self.keeps_registry), ("public", self.keeps_public))
            if given
        ]
        missed_ko = [
            place
            for place, given in (("레지스트리", self.keeps_registry), ("public", self.keeps_public))
            if not given
        ]
        kept_en = [
            place
            for place, given in (
                ("the registry", self.keeps_registry),
                ("public", self.keeps_public),
            )
            if given
        ]
        missed_en = [
            place
            for place, given in (
                ("the registry", self.keeps_registry),
                ("public", self.keeps_public),
            )
            if not given
        ]
        if not kept_ko:
            keeping_ko = ""
            keeping_en = ""
        elif not missed_ko:
            keeping_ko = ", 레지스트리와 public 두 범위에 수정 권한을 받은"
            keeping_en = ", granted update on the registry and on public"
        else:
            keeping_ko = f", {kept_ko[0]}에 수정 권한을 받고 {missed_ko[0]}에는 받지 않은"
            keeping_en = f", granted update on {kept_en[0]} and not on {missed_en[0]}"
        return Says(
            f"레지스트리 하나{project_ko}{allowed_ko}, {self.role.value} 한 명{keeping_ko}",
            english=(
                f"one registry{project_en}{allowed_en}, and one {self.role.value}{keeping_en}"
            ),
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> ARegistryAndACaller:
        domain = await seeding.creating(TestSeedDomain(name_hint="home"))
        registry = await seeding.creating(TestSeedContainerRegistry(name_hint=self.name_hint))
        project_data: ProjectData | None = None
        if self.with_project or self.allowed:
            policy = await seeding.once(TestSeedProjectPolicy())
            project = await seeding.creating_from_two(TestSeedProject(), domain, policy)
            project_data = seeding.made(project)
            if self.allowed:
                await seeding.linking(AllowProject(), project, registry)
        caller = await seeding.within(SomeoneOf(domain, role=self.role))
        if self.keeps_registry or self.keeps_public:
            await seeding.within(
                SomeoneKeepingRegistries(
                    registry, caller, on_registry=self.keeps_registry, on_public=self.keeps_public
                )
            )
        return ARegistryAndACaller(
            registry=seeding.made(registry),
            caller=seeding.made(caller),
            project=project_data,
        )


@dataclass(frozen=True)
class SomeoneKeepingRegistries(TestSeedNest[Laid[None]]):
    """그 사용자에게 지정한 범위에서 레지스트리 수정 권한을 준다."""

    registry: Laid[ContainerRegistryData]
    someone: Laid[UserData]
    on_registry: bool = True
    on_public: bool = True

    @override
    def kind(self) -> str:
        held_ko = [
            place
            for place, given in (("레지스트리", self.on_registry), ("public", self.on_public))
            if given
        ]
        held_en = [
            place
            for place, given in (
                ("the registry", self.on_registry),
                ("public", self.on_public),
            )
            if given
        ]
        return Says(
            f"{', '.join(held_ko)} 범위에 수정 권한을 받은 사용자 준비",
            english=f"Prepare a user granted update permission on {', '.join(held_en)}",
        )

    @override
    def lay(self, seed: TestSeeder) -> Laid[None]:
        granted: Laid[None] | None = None
        if self.on_registry:
            on_registry = seed.creating_from(
                TestSeedRole(lambda one: ContainerRegistryID(one.id), name_hint="registry-keeper"),
                self.registry,
            )
            seed.adding(
                TestSeedPermission(
                    entity_type=ContainerRegistryEntityType(), permission=Permission.UPDATE
                ),
                on_registry,
            )
            granted = seed.granting(
                on_registry, self.someone, role_id=lambda r: r.id, user_id=lambda u: UserID(u.id)
            )
        if self.on_public:
            in_public = seed.creating_from(
                TestSeedRole(
                    lambda _: global_entity_id(GlobalEntityName.PUBLIC),
                    name_hint="public-registry-keeper",
                ),
                self.someone,
            )
            seed.adding(
                TestSeedPermission(entity_type=GlobalEntityType(), permission=Permission.UPDATE),
                in_public,
            )
            granted = seed.granting(
                in_public, self.someone, role_id=lambda r: r.id, user_id=lambda u: UserID(u.id)
            )
        assert granted is not None
        return granted


@dataclass(frozen=True)
class ManyRegistriesAndSomeone(Given[TestSeedingSession, ManyRegistriesAndACaller]):
    role: UserRole = UserRole.SUPERADMIN

    @override
    def describe(self) -> str:
        return Says(
            f"레지스트리 2개, {self.role.value} 한 명",
            english=f"two registries and one {self.role.value}",
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> ManyRegistriesAndACaller:
        domain = await seeding.creating(TestSeedDomain(name_hint="home"))
        wanted = await seeding.creating(
            TestSeedContainerRegistry(name_hint="wanted", extra=EXTRA_WITH_CREDENTIALS)
        )
        other = await seeding.creating(
            TestSeedContainerRegistry(
                name_hint="other",
                registry_type=ContainerRegistryType.HARBOR2,
                is_global=False,
            )
        )
        caller = await seeding.within(SomeoneOf(domain, role=self.role))
        return ManyRegistriesAndACaller(
            registries=(seeding.made(wanted), seeding.made(other)),
            matching_registry=seeding.made(wanted),
            caller=seeding.made(caller),
        )


ALLOWING = (Permission.CREATE, Permission.SOFT_DELETE)


@dataclass(frozen=True)
class ARegistryAndAProjectToAllow(Given[TestSeedingSession, ARegistryToAllowAndACaller]):
    """관계 연산은 지정한 스코프 모두에 권한이 있어야 실행된다. 그래서 한쪽에만 권한을 주는 상황이 필요하다."""

    role: UserRole = UserRole.USER
    on_registry: bool = True
    on_project: bool = True
    allowed: bool = False
    allowed_as_default: bool = False
    other_default: bool = False
    permissions: tuple[Permission, ...] = ALLOWING

    @override
    def describe(self) -> str:
        held_ko = [
            place
            for place, given in (("레지스트리", self.on_registry), ("프로젝트", self.on_project))
            if given
        ]
        held_en = [
            place
            for place, given in (
                ("the registry", self.on_registry),
                ("the project", self.on_project),
            )
            if given
        ]
        holds_ko = ", ".join(held_ko) + "에 권한 있음" if held_ko else "아무 권한도 없음"
        holds_en = (
            "holding permission on " + " and ".join(held_en) if held_en else "holding no permission"
        )
        already_ko = ""
        already_en = ""
        if self.allowed:
            already_ko = ", 프로젝트는 이미 허용돼 있음"
            already_en = ", and the project is already allowed"
        if self.allowed_as_default:
            already_ko = ", 프로젝트는 이미 이 레지스트리를 default 로 허용돼 있음"
            already_en = ", and the project already has this registry as its default"
        if self.other_default:
            already_ko += ", 프로젝트에는 다른 default 레지스트리가 있음"
            already_en += ", and the project has another default registry"
        return Says(
            f"레지스트리 하나, 프로젝트 하나, {holds_ko}인 사용자 한 명{already_ko}",
            english=f"one registry, one project, and one user {holds_en}{already_en}",
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> ARegistryToAllowAndACaller:
        domain = await seeding.creating(TestSeedDomain(name_hint="home"))
        policy = await seeding.once(TestSeedProjectPolicy())
        project = await seeding.creating_from_two(TestSeedProject(), domain, policy)
        registry = await seeding.creating(TestSeedContainerRegistry(name_hint="host"))
        if self.allowed:
            await seeding.linking(AllowProject(), project, registry)
        if self.allowed_as_default:
            await seeding.linking(AllowProjectAsDefault(), project, registry)
        if self.other_default:
            other = await seeding.creating(TestSeedContainerRegistry(name_hint="other"))
            await seeding.linking(AllowProjectAsDefault(), project, other)
        caller = await seeding.within(SomeoneOf(domain, role=self.role))
        if self.on_registry:
            await seeding.within(
                SomeoneAllowingIn(
                    registry,
                    caller,
                    scope_of=lambda one: ContainerRegistryID(one.id),
                    entity_type=ContainerRegistryEntityType(),
                    name_hint="allow-on-registry",
                    permissions=self.permissions,
                )
            )
        if self.on_project:
            await seeding.within(
                SomeoneAllowingIn(
                    project,
                    caller,
                    scope_of=lambda one: ProjectID(one.id),
                    entity_type=ProjectEntityType(),
                    name_hint="allow-on-project",
                    permissions=self.permissions,
                )
            )
        return ARegistryToAllowAndACaller(
            registry=seeding.made(registry),
            project=seeding.made(project),
            caller=seeding.made(caller),
        )


@dataclass(frozen=True)
class SomeoneAllowingIn[ScopeData](TestSeedNest[Laid[None]]):
    """스코프 안에서 레지스트리 허용 목록을 수정할 역할을 사용자에게 부여한다."""

    scope: Laid[ScopeData]
    someone: Laid[UserData]
    scope_of: Callable[[ScopeData], EntityIdentifier]
    entity_type: EntityType
    name_hint: str
    permissions: tuple[Permission, ...]

    @override
    def kind(self) -> str:
        return Says(
            f"{self.name_hint} 권한을 받은 사용자 준비",
            english=f"Prepare a user granted the {self.name_hint} permission",
        )

    @override
    def lay(self, seed: TestSeeder) -> Laid[None]:
        role = seed.creating_from(TestSeedRole(self.scope_of, name_hint=self.name_hint), self.scope)
        for allowed in self.permissions:
            seed.adding(TestSeedPermission(entity_type=self.entity_type, permission=allowed), role)
        return seed.granting(
            role, self.someone, role_id=lambda r: r.id, user_id=lambda u: UserID(u.id)
        )


@dataclass(frozen=True)
class ADomainAndARegistryToAllowAndACaller:
    domain: DomainData
    registry: ContainerRegistryData
    caller: UserData


@dataclass(frozen=True)
class ADomainAndARegistryToAllow(Given[TestSeedingSession, ADomainAndARegistryToAllowAndACaller]):
    """관계 연산은 지정한 스코프 모두에 권한이 있어야 실행된다. 그래서 한쪽에만 권한을 주는 상황이 필요하다."""

    on_domain: bool = True
    allowed: bool = False
    permissions: tuple[Permission, ...] = ALLOWING
    role: UserRole = UserRole.USER

    @override
    def describe(self) -> str:
        if self.role == UserRole.SUPERADMIN:
            return Says(
                "도메인 하나, 레지스트리 하나, 슈퍼관리자 한 명",
                english="one domain, one registry, and one superadmin",
            )
        holds_ko = "도메인과 레지스트리에" if self.on_domain else "레지스트리에만"
        holds_en = "the domain and the registry" if self.on_domain else "the registry alone"
        already_ko = ", 도메인과 그 레지스트리 사이에 relation이 이미 있음" if self.allowed else ""
        already_en = (
            ", and a relation between the domain and the registry already exists"
            if self.allowed
            else ""
        )
        return Says(
            f"도메인 하나, 레지스트리 하나, {holds_ko} 권한이 있는 사용자 한 명{already_ko}",
            english=(
                f"one domain, one registry, and one user holding permission on "
                f"{holds_en}{already_en}"
            ),
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> ADomainAndARegistryToAllowAndACaller:
        domain = await seeding.creating(TestSeedDomain(name_hint="home"))
        registry = await seeding.creating(TestSeedContainerRegistry(name_hint="host"))
        if self.allowed:
            await seeding.linking(AllowDomain(), domain, registry)
        caller = await seeding.within(SomeoneOf(domain, role=self.role))
        await seeding.within(
            SomeoneAllowingIn(
                registry,
                caller,
                scope_of=lambda one: ContainerRegistryID(one.id),
                entity_type=ContainerRegistryEntityType(),
                name_hint="allow-on-registry",
                permissions=self.permissions,
            )
        )
        if self.on_domain:
            await seeding.within(
                SomeoneAllowingIn(
                    domain,
                    caller,
                    scope_of=lambda one: DomainID(one.id),
                    entity_type=DomainEntityType(),
                    name_hint="allow-on-domain",
                    permissions=self.permissions,
                )
            )
        return ADomainAndARegistryToAllowAndACaller(
            domain=seeding.made(domain),
            registry=seeding.made(registry),
            caller=seeding.made(caller),
        )


@dataclass(frozen=True)
class RelationsAndACaller:
    """`home`과 `wanted` 사이의 relation이 검색이 찾는 행이다.

    `wanted`는 만든 순서와 이름순이 어긋나게 심어, 이름순이 id의 어느 방향과도 다르다.

    `outside`는 `home`과 relation이 없어, `home`에서 받은 권한으로는 읽히지 않는다.
    """

    home: DomainData
    other_domain: DomainData
    wanted: tuple[ContainerRegistryData, ...]
    other_registry: ContainerRegistryData
    outside: ContainerRegistryData
    caller: UserData


@dataclass(frozen=True)
class RelationsInTwoDomains(Given[TestSeedingSession, RelationsAndACaller]):
    """도메인 둘과 레지스트리 다섯 사이에 relation 여섯.

    relation은 도메인이 그 레지스트리를 READ로 govern하게 하므로, 검색할 도메인에서 레지스트리
    조회 권한을 받은 사용자는 그 도메인과 relation이 있는 레지스트리만 읽는다.
    """

    role: UserRole = UserRole.USER
    reads_in_domain: bool = True

    @override
    def describe(self) -> str:
        if self.reads_in_domain:
            holds_ko = "그 도메인에서 레지스트리 조회 권한을 받은"
            holds_en = "granted permission to read registries in that domain"
        else:
            holds_ko = "아무 권한도 받지 않은"
            holds_en = "granted nothing"
        return Says(
            "도메인 둘과 레지스트리 다섯 사이에 relation 여섯이 있고, 한 도메인에 속해 "
            f"{holds_ko} {self.role.value} 한 명이 있습니다. 레지스트리 하나는 그 도메인과 "
            "relation이 없습니다",
            english=(
                "six relations between two domains and five registries, and one "
                f"{self.role.value} in one of the domains {holds_en}. One registry is not "
                "related to that domain"
            ),
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> RelationsAndACaller:
        home = await seeding.creating(TestSeedDomain(name_hint="home"))
        other_domain = await seeding.creating(TestSeedDomain(name_hint="other"))
        wanted = [
            await seeding.creating(TestSeedContainerRegistry(name_hint=hint))
            for hint in ("beta", "alpha", "gamma")
        ]
        other_registry = await seeding.creating(TestSeedContainerRegistry(name_hint="other"))
        outside = await seeding.creating(TestSeedContainerRegistry(name_hint="outside"))
        for registry in wanted:
            await seeding.linking(AllowDomain(), home, registry)
        await seeding.linking(AllowDomain(), home, other_registry)
        await seeding.linking(AllowDomain(), other_domain, wanted[0])
        await seeding.linking(AllowDomain(), other_domain, outside)
        caller = await seeding.within(SomeoneOf(home, role=self.role))
        if self.reads_in_domain:
            await seeding.within(
                SomeoneAllowingIn(
                    home,
                    caller,
                    scope_of=lambda one: DomainID(one.id),
                    entity_type=ContainerRegistryEntityType(),
                    name_hint="read-registries-in-domain",
                    permissions=(Permission.READ,),
                )
            )
        return RelationsAndACaller(
            home=seeding.made(home),
            other_domain=seeding.made(other_domain),
            wanted=tuple(seeding.made(registry) for registry in wanted),
            other_registry=seeding.made(other_registry),
            outside=seeding.made(outside),
            caller=seeding.made(caller),
        )


async def allowed_project_count(engine: ExtendedAsyncSAEngine) -> int:
    async with engine.begin_readonly_session() as session:
        query = sa.select(sa.func.count()).select_from(AssociationContainerRegistriesGroupsRow)
        return int(await session.scalar(query) or 0)


async def default_link_count(engine: ExtendedAsyncSAEngine) -> int:
    async with engine.begin_readonly_session() as session:
        query = (
            sa
            .select(sa.func.count())
            .select_from(AssociationContainerRegistriesGroupsRow)
            .where(AssociationContainerRegistriesGroupsRow.is_default.is_(True))
        )
        return int(await session.scalar(query) or 0)


@dataclass(frozen=True)
class TheNewRegistryNode(Then[AProjectAndACaller, ContainerRegistryNode]):
    url: str
    registry_name: str
    registry_type: ContainerRegistryType = ContainerRegistryType.DOCKER
    project: str | None = None
    username: str | None = None
    ssl_verify: bool | None = True
    is_global: bool | None = True
    extra: dict[str, Any] | None = None

    @override
    def says(self) -> str:
        return Says(
            "생성한 레지스트리 전체가 반환됩니다",
            english="the whole created registry comes back",
        )

    @override
    def look(
        self, laid: AProjectAndACaller, answered: Answered[ContainerRegistryNode]
    ) -> list[Verdict]:
        node = answered.response
        if node is None:
            return [MissingResponse(answered.raised)]
        return [
            Held[uuid.UUID](
                "entity_id",
                node.entity_id,
                SameAs(
                    node.id,
                    Says("응답의 id", english="the id in the response"),
                ),
            ),
            Same("url", node.url, self.url),
            Same("registry_name", node.registry_name, self.registry_name),
            Same("type", node.type, self.registry_type),
            Same("project", node.project, self.project),
            Same("username", node.username, self.username),
            Same("ssl_verify", node.ssl_verify, self.ssl_verify),
            Same("is_global", node.is_global, self.is_global),
            Same("extra", node.extra, self.extra),
            Skipped(
                "id",
                Says("데이터베이스가 생성합니다", english="the database generates it"),
            ),
        ]


@dataclass(frozen=True)
class TheUpdatedRegistryNode(Then[ARegistryAndACaller, ContainerRegistryNode]):
    url: str | None = None

    @override
    def says(self) -> str:
        return Says(
            "미리 저장한 레지스트리 전체가 반환됩니다",
            english="the whole registry made in advance comes back",
        )

    @override
    def look(
        self, laid: ARegistryAndACaller, answered: Answered[ContainerRegistryNode]
    ) -> list[Verdict]:
        node = answered.response
        if node is None:
            return [MissingResponse(answered.raised)]
        if node.id != laid.registry.id:
            return [Same("id_matches_seeded_registry", node.id == laid.registry.id, True)]
        return [
            Held[uuid.UUID](
                "entity_id",
                node.entity_id,
                SameAs(
                    laid.registry.id,
                    Says(
                        "미리 저장한 레지스트리의 id",
                        english="the id of the registry seeded in advance",
                    ),
                ),
            ),
            Same("url", node.url, self.url if self.url is not None else laid.registry.url),
            Same("registry_name", node.registry_name, laid.registry.registry_name),
            Same("type", node.type, laid.registry.type),
            Same("project", node.project, laid.registry.project),
            Same("username", node.username, laid.registry.username),
            Same("ssl_verify", node.ssl_verify, laid.registry.ssl_verify),
            Same("is_global", node.is_global, laid.registry.is_global),
            Same("extra", node.extra, laid.registry.extra),
            Skipped(
                "id",
                Says("데이터베이스가 생성합니다", english="the database generates it"),
            ),
        ]


class RegistryTarget(ABC):
    """요청이 지정하는 레지스트리."""

    @abstractmethod
    def says(self) -> str:
        raise NotImplementedError

    @abstractmethod
    def id_of(self, laid: ARegistryAndACaller) -> uuid.UUID:
        raise NotImplementedError


@dataclass(frozen=True)
class TestSeededRegistry(RegistryTarget):
    __test__ = False

    @override
    def says(self) -> str:
        return Says(
            "미리 저장한 레지스트리",
            english="the registry made in advance",
        )

    @override
    def id_of(self, laid: ARegistryAndACaller) -> uuid.UUID:
        return laid.registry.id


@dataclass(frozen=True)
class MissingRegistry(RegistryTarget):
    @override
    def says(self) -> str:
        return Says("존재하지 않는 id", english="an id that does not exist")

    @override
    def id_of(self, laid: ARegistryAndACaller) -> uuid.UUID:
        return MISSING_ENTITY_ID


class AllowedProjects(ABC):
    """생성 요청의 허용 목록 필드에 담는 값."""

    @abstractmethod
    def says(self) -> str:
        raise NotImplementedError

    @abstractmethod
    def of(self, laid: AProjectAndACaller) -> AllowedGroupsInput | None:
        raise NotImplementedError


@dataclass(frozen=True)
class NoProjects(AllowedProjects):
    @override
    def says(self) -> str:
        return Says("허용 목록 없이", english="with no allow list")

    @override
    def of(self, laid: AProjectAndACaller) -> AllowedGroupsInput | None:
        return None


@dataclass(frozen=True)
class TestSeededProject(AllowedProjects):
    __test__ = False

    @override
    def says(self) -> str:
        return Says(
            "미리 저장한 프로젝트를 허용 목록에 넣고",
            english="adding the project made in advance to the allow list",
        )

    @override
    def of(self, laid: AProjectAndACaller) -> AllowedGroupsInput:
        return AllowedGroupsInput(add=[str(laid.project.id)], remove=[])


@dataclass(frozen=True)
class MissingProject(AllowedProjects):
    @override
    def says(self) -> str:
        return Says(
            "존재하지 않는 프로젝트를 허용 목록에 넣고",
            english="adding a project that does not exist to the allow list",
        )

    @override
    def of(self, laid: AProjectAndACaller) -> AllowedGroupsInput:
        return AllowedGroupsInput(add=[str(MISSING_ENTITY_ID)], remove=[])


class AllowedProjectChange(ABC):
    """허용 목록 수정 요청에 담는 값. 추가와 제거 중 한쪽만 담는다."""

    @abstractmethod
    def says(self) -> str:
        raise NotImplementedError

    @abstractmethod
    def of(self, laid: ARegistryToAllowAndACaller) -> AllowedGroupsModel:
        raise NotImplementedError


@dataclass(frozen=True)
class AddProject(AllowedProjectChange):
    @override
    def says(self) -> str:
        return Says("허용 목록에 넣음", english="added to the allow list")

    @override
    def of(self, laid: ARegistryToAllowAndACaller) -> AllowedGroupsModel:
        return AllowedGroupsModel(add=[str(laid.project.id)], remove=[])


@dataclass(frozen=True)
class RemoveProject(AllowedProjectChange):
    @override
    def says(self) -> str:
        return Says("허용 목록에서 뺌", english="removed from the allow list")

    @override
    def of(self, laid: ARegistryToAllowAndACaller) -> AllowedGroupsModel:
        return AllowedGroupsModel(add=[], remove=[str(laid.project.id)])


@dataclass(frozen=True)
class AddMissingProject(AllowedProjectChange):
    @override
    def says(self) -> str:
        return Says(
            "존재하지 않는 프로젝트를 허용 목록에 넣음",
            english="a project that does not exist added to the allow list",
        )

    @override
    def of(self, laid: ARegistryToAllowAndACaller) -> AllowedGroupsModel:
        return AllowedGroupsModel(add=[str(MISSING_ENTITY_ID)], remove=[])


@dataclass(frozen=True)
class TheWantedRegistriesAreListedByName(
    Then[RelationsAndACaller, ScopedSearchContainerRegistriesPayload]
):
    """검색할 도메인과 relation이 있는 레지스트리 가운데 필터에 맞는 셋이 이름순으로 온다."""

    @override
    def says(self) -> str:
        return Says(
            "검색할 도메인과 relation이 있는 레지스트리 가운데 필터에 맞는 셋이 이름순으로 각각 "
            "전체가 반환되고, 필터에 맞지 않는 레지스트리와 검색할 도메인과 relation이 없는 "
            "레지스트리는 반환되지 않습니다",
            english=(
                "the three registries related to the domain to search that match the filter come "
                "back whole in name order, and neither the registry the filter excludes nor the "
                "registry not related to the domain to search does"
            ),
        )

    @override
    def look(
        self,
        laid: RelationsAndACaller,
        answered: Answered[ScopedSearchContainerRegistriesPayload],
    ) -> list[Verdict]:
        payload = answered.response
        if payload is None:
            return [MissingResponse(answered.raised)]
        expected = sorted(laid.wanted, key=lambda one: one.registry_name)
        seen: list[Verdict] = [
            Same("total_count", payload.total_count, len(expected)),
            Same("items count", len(payload.items), len(expected)),
            Same("has_next_page", payload.has_next_page, False),
            Same("has_previous_page", payload.has_previous_page, False),
        ]
        came_from = Says(
            "이름순으로 읽은 찾는 레지스트리", english="the wanted registry in name order"
        )
        for i, (node, registry) in enumerate(zip(payload.items, expected, strict=False)):
            seen += [
                Held[uuid.UUID](f"items[{i}].id", node.id, SameAs(registry.id, came_from)),
                Held[uuid.UUID](
                    f"items[{i}].entity_id", node.entity_id, SameAs(registry.id, came_from)
                ),
                Held[str](f"items[{i}].url", node.url, SameAs(registry.url, came_from)),
                Held[str](
                    f"items[{i}].registry_name",
                    node.registry_name,
                    SameAs(registry.registry_name, came_from),
                ),
                Same(f"items[{i}].type", node.type, registry.type),
                Same(f"items[{i}].project", node.project, registry.project),
                Same(f"items[{i}].username", node.username, registry.username),
                Same(f"items[{i}].ssl_verify", node.ssl_verify, registry.ssl_verify),
                Same(f"items[{i}].is_global", node.is_global, registry.is_global),
                Same(f"items[{i}].extra", node.extra, registry.extra),
            ]
        return seen


@dataclass(frozen=True)
class DomainsOfARegistryAndACaller:
    """레지스트리 하나, 그 레지스트리와 relation이 있는 도메인들, 그리고 부를 사람."""

    registry: ContainerRegistryData
    related: tuple[DomainData, ...]
    caller: UserData


@dataclass(frozen=True)
class DomainsOfARegistryAndSomeone(Given[TestSeedingSession, DomainsOfARegistryAndACaller]):
    """레지스트리 하나와 도메인 셋. ``related`` 개만 그 레지스트리와 relation이 있다.

    호출자는 그 레지스트리 범위에서 ``entity_type`` 에 대한 읽기 역할을 받는다.
    """

    related: int = 2
    entity_type: EntityType = DomainEntityType()

    @override
    def describe(self) -> str:
        what_ko = "도메인" if self.entity_type == DomainEntityType() else "레지스트리"
        what_en = "domain" if self.entity_type == DomainEntityType() else "registry"
        return Says(
            f"레지스트리 하나, 그 레지스트리와 relation이 있는 도메인 {self.related}개와 없는 도메인 하나, "
            f"그리고 그 레지스트리 범위의 {what_ko} 읽기 역할을 받은 사용자 한 명",
            english=(
                f"one registry, {self.related} domains related to it and one that is not, and one "
                f"user granted the {what_en} read role in the registry scope"
            ),
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> DomainsOfARegistryAndACaller:
        home = await seeding.creating(TestSeedDomain(name_hint="home"))
        registry = await seeding.creating(TestSeedContainerRegistry(name_hint="host"))
        related = [
            await seeding.creating(TestSeedDomain(name_hint="related")) for _ in range(self.related)
        ]
        for one in related:
            await seeding.linking(AllowDomain(), one, registry)
        await seeding.linking(
            AllowDomain(),
            home,
            await seeding.creating(TestSeedContainerRegistry(name_hint="other")),
        )
        caller = await seeding.within(SomeoneOf(home, role=UserRole.USER))
        await seeding.within(
            SomeoneAllowingIn(
                registry,
                caller,
                scope_of=lambda one: ContainerRegistryID(one.id),
                entity_type=self.entity_type,
                name_hint="read-in-registry",
                permissions=(Permission.READ,),
            )
        )
        return DomainsOfARegistryAndACaller(
            registry=seeding.made(registry),
            related=tuple(seeding.made(one) for one in related),
            caller=seeding.made(caller),
        )


@dataclass(frozen=True)
class ProjectsOfARegistryAndACaller:
    """레지스트리 하나, 그 레지스트리와 relation이 있는 프로젝트들, 그리고 부를 사람."""

    registry: ContainerRegistryData
    related: tuple[ProjectData, ...]
    caller: UserData


@dataclass(frozen=True)
class ProjectsOfARegistryAndSomeone(Given[TestSeedingSession, ProjectsOfARegistryAndACaller]):
    """레지스트리 하나와 프로젝트 셋. ``related`` 개만 그 레지스트리와 relation이 있다.

    호출자는 그 레지스트리 범위에서 ``entity_type`` 에 대한 읽기 역할을 받는다.
    """

    related: int = 2
    entity_type: EntityType = ProjectEntityType()

    @override
    def describe(self) -> str:
        what_ko = "프로젝트" if self.entity_type == ProjectEntityType() else "레지스트리"
        what_en = "project" if self.entity_type == ProjectEntityType() else "registry"
        return Says(
            f"레지스트리 하나, 그 레지스트리와 relation이 있는 프로젝트 {self.related}개와 없는 프로젝트 하나, "
            f"그리고 그 레지스트리 범위의 {what_ko} 읽기 역할을 받은 사용자 한 명",
            english=(
                f"one registry, {self.related} projects related to it and one that is not, and one "
                f"user granted the {what_en} read role in the registry scope"
            ),
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> ProjectsOfARegistryAndACaller:
        home = await seeding.creating(TestSeedDomain(name_hint="home"))
        policy = await seeding.once(TestSeedProjectPolicy())
        registry = await seeding.creating(TestSeedContainerRegistry(name_hint="host"))
        related = [
            await seeding.creating_from_two(TestSeedProject(name_hint="related"), home, policy)
            for _ in range(self.related)
        ]
        for one in related:
            await seeding.linking(AllowProject(), one, registry)
        await seeding.linking(
            AllowProject(),
            await seeding.creating_from_two(TestSeedProject(name_hint="unrelated"), home, policy),
            await seeding.creating(TestSeedContainerRegistry(name_hint="other")),
        )
        caller = await seeding.within(SomeoneOf(home, role=UserRole.USER))
        await seeding.within(
            SomeoneAllowingIn(
                registry,
                caller,
                scope_of=lambda one: ContainerRegistryID(one.id),
                entity_type=self.entity_type,
                name_hint="read-in-registry",
                permissions=(Permission.READ,),
            )
        )
        return ProjectsOfARegistryAndACaller(
            registry=seeding.made(registry),
            related=tuple(seeding.made(one) for one in related),
            caller=seeding.made(caller),
        )


@dataclass(frozen=True)
class RegistriesOfAProjectAndACaller:
    """프로젝트 하나, 그 프로젝트와 relation이 있는 레지스트리들, 그리고 부를 사람."""

    project: ProjectData
    related: tuple[ContainerRegistryData, ...]
    caller: UserData


@dataclass(frozen=True)
class RegistriesOfAProjectAndSomeone(Given[TestSeedingSession, RegistriesOfAProjectAndACaller]):
    """프로젝트 하나와 레지스트리 셋. ``related`` 개만 그 프로젝트와 relation이 있다.

    호출자는 그 프로젝트 범위에서 ``entity_type`` 에 대한 읽기 역할을 받는다.
    """

    related: int = 2
    entity_type: EntityType = ContainerRegistryEntityType()

    @override
    def describe(self) -> str:
        what_ko = "레지스트리" if self.entity_type == ContainerRegistryEntityType() else "프로젝트"
        what_en = "registry" if self.entity_type == ContainerRegistryEntityType() else "project"
        return Says(
            f"프로젝트 하나, 그 프로젝트와 relation이 있는 레지스트리 {self.related}개와 없는 레지스트리 하나, "
            f"그리고 그 프로젝트 범위의 {what_ko} 읽기 역할을 받은 사용자 한 명",
            english=(
                f"one project, {self.related} registries related to it and one that is not, and "
                f"one user granted the {what_en} read role in the project scope"
            ),
        )

    @override
    async def lay(self, seeding: TestSeedingSession) -> RegistriesOfAProjectAndACaller:
        home = await seeding.creating(TestSeedDomain(name_hint="home"))
        policy = await seeding.once(TestSeedProjectPolicy())
        project = await seeding.creating_from_two(TestSeedProject(name_hint="team"), home, policy)
        related = [
            await seeding.creating(
                TestSeedContainerRegistry(name_hint="related", extra=EXTRA_WITH_CREDENTIALS)
            )
            for _ in range(self.related)
        ]
        for one in related:
            await seeding.linking(AllowProject(), project, one)
        await seeding.linking(
            AllowProject(),
            await seeding.creating_from_two(TestSeedProject(name_hint="other"), home, policy),
            await seeding.creating(TestSeedContainerRegistry(name_hint="unrelated")),
        )
        caller = await seeding.within(SomeoneOf(home, role=UserRole.USER))
        await seeding.within(
            SomeoneAllowingIn(
                project,
                caller,
                scope_of=lambda one: ProjectID(one.id),
                entity_type=self.entity_type,
                name_hint="read-in-project",
                permissions=(Permission.READ,),
            )
        )
        return RegistriesOfAProjectAndACaller(
            project=seeding.made(project),
            related=tuple(seeding.made(one) for one in related),
            caller=seeding.made(caller),
        )
