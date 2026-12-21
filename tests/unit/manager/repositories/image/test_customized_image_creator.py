"""What a customized image records about the user it was committed for.

Covers what the scan writes — the creator column and the graph edge to that user's
personal project — and the two readers that used to parse the owner label: the
per-user image quota and the availability check a session start makes. Also covers
scanning a single image in its registry.
"""

from __future__ import annotations

from collections.abc import AsyncGenerator, AsyncIterator, Iterator
from contextlib import asynccontextmanager
from dataclasses import dataclass, field
from typing import Any, Self, override
from unittest.mock import patch
from uuid import UUID, uuid4

import aiohttp
import pytest
import sqlalchemy as sa
import yarl

from ai.backend.common.auth.password import PasswordHashAlgorithm, PasswordInfo
from ai.backend.common.container_registry import ContainerRegistryType
from ai.backend.common.data.entity.container_registry import (
    ContainerRegistryEntityType,
    ContainerRegistryID,
)
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.docker import LabelName
from ai.backend.common.json import dump_json_str
from ai.backend.common.types import ResourceSlot
from ai.backend.manager.container_registry.base import (
    BaseContainerRegistry,
    RescanCounts,
    all_updates,
    rescan_counts,
)
from ai.backend.manager.data.image.types import ImageData, ImageIdentifier, ImageStatus, ImageType
from ai.backend.manager.data.project.types import ProjectType
from ai.backend.manager.data.secret.types import KeyProviderType
from ai.backend.manager.errors.common import InternalServerError
from ai.backend.manager.errors.image import ImageNotFound, RegistryNotFoundForImage
from ai.backend.manager.errors.kernel import QuotaExceeded
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.association_container_registries_groups.row import (
    AssociationContainerRegistriesGroupsRow,
)
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.domain_container_registry_relation.row import (
    DomainContainerRegistryRelationRow,
)
from ai.backend.manager.models.image.creators import ImageCreator
from ai.backend.manager.models.image.row import ImageAliasRow, ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import AssocGroupUserRow, ProjectRow
from ai.backend.manager.models.resource_group.row import ResourceGroupForDomainRow, ResourceGroupRow
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.user.row import UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.entity_membership_cap import (
    EntityMembershipCapRow,
)
from ai.backend.manager.models.virtual_entity.entity_membership_field import (
    EntityMembershipFieldRow,
)
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.image.db_source.db_source import ImageDBSource
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.repositories.ops.v2.reconciler.provider import ReconcileOpsProvider
from ai.backend.manager.repositories.scheduler.db_source.db_source import ScheduleDBSource
from ai.backend.manager.repositories.session.db_source.db_source import SessionDBSource
from ai.backend.manager.secret.pool import KeyProviderPool
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.virtual_entity import VirtualEntitySeeder

DOMAIN_NAME = "test-domain"
REGISTRY_NAME = "cr.test.io"
REGISTRY_PROJECT = "stable"
USER_RESOURCE_POLICY_NAME = "test-user-policy"
PROJECT_RESOURCE_POLICY_NAME = "test-project-policy"
KEYPAIR_RESOURCE_POLICY_NAME = "test-keypair-policy"

# ORM cluster registration: string relationships resolve against the registry when
# mappers configure, so rows reachable only through them are kept live here.
_ORM_CLUSTER = (
    AgentRow,
    AssociationContainerRegistriesGroupsRow,
    ImageAliasRow,
    KeyPairRow,
    ResourceGroupForDomainRow,
)


@dataclass(frozen=True)
class _Reply:
    status: int = 200
    payload: Any = None
    headers: dict[str, str] = field(default_factory=dict)

    async def __aenter__(self) -> Self:
        return self

    async def __aexit__(self, *_: object) -> None:
        return None

    async def read(self) -> bytes:
        return dump_json_str(self.payload).encode()

    async def json(self) -> Any:
        return self.payload

    def raise_for_status(self) -> None:
        if self.status >= 400:
            raise aiohttp.ClientError(f"HTTP {self.status}")


class _RegistrySession:
    """Answers GETs by path, 404 for any other path, and records what was asked."""

    requested: list[str]
    _replies: dict[str, _Reply]

    def __init__(self, replies: dict[str, _Reply]) -> None:
        self.requested = []
        self._replies = replies

    def get(self, url: yarl.URL | str, **_: Any) -> _Reply:
        path = yarl.URL(url).path
        self.requested.append(path)
        return self._replies.get(path, _Reply(status=404))


def _serving(session: _RegistrySession) -> Any:
    """Hand ``session`` to every scanner in place of the HTTP session it opens."""

    @asynccontextmanager
    async def prepare_client_session(
        registry: BaseContainerRegistry,
    ) -> AsyncGenerator[tuple[yarl.URL, _RegistrySession]]:
        yield registry.registry_url, session

    return patch.object(BaseContainerRegistry, "prepare_client_session", prepare_client_session)


class _FakeRegistryScanner(BaseContainerRegistry):
    """The rescan commit alone; nothing here reaches the registry over HTTP."""

    @override
    async def fetch_repositories(self, sess: aiohttp.ClientSession) -> AsyncIterator[str]:
        names: list[str] = []
        for name in names:
            yield name
        raise NotImplementedError


@pytest.fixture
async def db_with_cleanup(
    global_entity_ids: ExtendedAsyncSAEngine,
) -> AsyncGenerator[ExtendedAsyncSAEngine]:
    """The global entities come with it: an image of a global registry joins
    `public`, which needs that singleton's id."""
    async with with_tables(
        global_entity_ids,
        [
            DomainRow,
            ResourceGroupRow,
            AgentRow,
            UserResourcePolicyRow,
            ProjectResourcePolicyRow,
            KeyPairResourcePolicyRow,
            UserRow,
            KeyPairRow,
            ProjectRow,
            AssocGroupUserRow,
            ContainerRegistryRow,
            AssociationContainerRegistriesGroupsRow,
            DomainContainerRegistryRelationRow,
            ImageRow,
            ImageAliasRow,
            SessionRow,
            KernelRow,
            VirtualEntityRow,
            EntityMembershipRow,
            EntityMembershipCapRow,
            EntityMembershipFieldRow,
            ScopeBindingRow,
        ],
    ):
        yield global_entity_ids


@pytest.fixture
async def domain_id(db_with_cleanup: ExtendedAsyncSAEngine) -> DomainID:
    domain_id = DomainID(uuid4())
    async with db_with_cleanup.begin_session() as sess:
        sess.add(
            DomainRow(
                id=domain_id,
                name=DOMAIN_NAME,
                is_active=True,
                total_resource_slots=ResourceSlot(),
                allowed_vfolder_hosts={},
                allowed_docker_registries=[REGISTRY_NAME],
                dotfiles=b"\x90",
            )
        )
        sess.add(
            UserResourcePolicyRow(
                name=USER_RESOURCE_POLICY_NAME,
                max_vfolder_count=0,
                max_quota_scope_size=0,
                max_session_count_per_model_session=0,
                max_customized_image_count=10,
            )
        )
        sess.add(
            ProjectResourcePolicyRow(
                name=PROJECT_RESOURCE_POLICY_NAME,
                max_vfolder_count=0,
                max_quota_scope_size=0,
                max_network_count=0,
            )
        )
        await sess.commit()
    return domain_id


@pytest.fixture
async def registry_id(
    db_with_cleanup: ExtendedAsyncSAEngine, domain_id: DomainID
) -> ContainerRegistryID:
    registry_id = ContainerRegistryID(uuid4())
    async with db_with_cleanup.begin_session() as sess:
        sess.add(
            ContainerRegistryRow(
                id=registry_id,
                url=f"https://{REGISTRY_NAME}",
                registry_name=REGISTRY_NAME,
                type=ContainerRegistryType.DOCKER,
                project=REGISTRY_PROJECT,
                is_global=True,
            )
        )
        await VirtualEntitySeeder().get_or_create_node(
            sess, ContainerRegistryEntityType(), registry_id
        )
        await sess.flush()
        sess.add(
            DomainContainerRegistryRelationRow(
                domain_id=domain_id, container_registry_id=registry_id
            )
        )
        await sess.commit()
    return registry_id


class TestImageOwnershipGraph:
    # -- helpers -----------------------------------------------------------------------

    async def _create_user(
        self, db: ExtendedAsyncSAEngine, domain_id: DomainID, email: str
    ) -> UserID:
        user_id = UserID(uuid4())
        async with db.begin_session() as sess:
            sess.add(
                UserRow(
                    uuid=user_id,
                    username=email,
                    email=email,
                    password=PasswordInfo(
                        password="dummy",
                        algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                        rounds=600_000,
                        salt_size=32,
                    ),
                    need_password_change=False,
                    domain_name=DOMAIN_NAME,
                    domain_id=domain_id,
                    role=UserRole.USER,
                    status=UserStatus.ACTIVE,
                    resource_policy=USER_RESOURCE_POLICY_NAME,
                )
            )
            await sess.commit()
        return user_id

    async def _create_personal_project(
        self, db: ExtendedAsyncSAEngine, user_id: UserID, name: str
    ) -> ProjectID:
        project_id = ProjectID(uuid4())
        async with db.begin_session() as sess:
            sess.add(
                ProjectRow(
                    id=project_id,
                    name=name,
                    domain_name=DOMAIN_NAME,
                    is_active=True,
                    type=ProjectType.PERSONAL,
                    creator_id=user_id,
                    resource_policy=PROJECT_RESOURCE_POLICY_NAME,
                )
            )
            await VirtualEntitySeeder().get_or_create_node(sess, ProjectEntityType(), project_id)
            await sess.commit()
        return project_id

    async def _create_image(
        self,
        db: ExtendedAsyncSAEngine,
        registry_id: ContainerRegistryID,
        tag: str,
        *,
        owner_user_id: UserID | None = None,
        created_in_project_id: ProjectID | None = None,
        customized: bool | None = None,
        status: ImageStatus = ImageStatus.ALIVE,
    ) -> tuple[ImageID, str]:
        canonical = f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:{tag}"
        async with V2DBOpsProvider(db).write_ops() as w:
            created = await w.atomic_create_entities([
                ImageCreator(
                    name=canonical,
                    project=REGISTRY_PROJECT,
                    architecture="x86_64",
                    registry_id=registry_id,
                    registry=REGISTRY_NAME,
                    image="python",
                    tag=tag,
                    config_digest=f"sha256:{uuid4().hex}",
                    size_bytes=1000,
                    type=ImageType.COMPUTE,
                    labels=self._customized_labels(owner_user_id),
                    status=status,
                    customized=customized if customized is not None else owner_user_id is not None,
                    creator_id=owner_user_id,
                    created_in_project_id=created_in_project_id,
                )
            ])
        image_id = created[0].id
        if status is not ImageStatus.ALIVE:
            async with db.begin_session() as sess:
                await sess.execute(
                    sa.update(ImageRow).where(ImageRow.id == image_id).values(status=status)
                )
                await sess.commit()
        return image_id, canonical

    def _customized_labels(self, owner_user_id: UserID | None) -> dict[str, Any]:
        if owner_user_id is None:
            return {}
        return {
            LabelName.CUSTOMIZED_OWNER.value: f"user:{owner_user_id}",
            LabelName.CUSTOMIZED_NAME.value: "my-image",
        }

    async def _kind_and_creator(
        self, db: ExtendedAsyncSAEngine, image_id: ImageID
    ) -> tuple[bool, UUID | None]:
        async with db.begin_readonly_session() as sess:
            row = (
                await sess.execute(
                    sa.select(ImageRow.customized, ImageRow.creator_id).where(
                        ImageRow.id == image_id
                    )
                )
            ).one()
            return row.customized, row.creator_id

    async def _owning_projects(self, db: ExtendedAsyncSAEngine, image_id: ImageID) -> list[UUID]:
        async with V2DBOpsProvider(db).read_ops() as r:
            return list(await r.scopes_owning(ProjectEntityType(), image_id))

    async def _owning_registries(self, db: ExtendedAsyncSAEngine, image_id: ImageID) -> list[UUID]:
        async with V2DBOpsProvider(db).read_ops() as r:
            return list(await r.scopes_owning(ContainerRegistryEntityType(), image_id))

    async def _commit_rescan(
        self,
        db: ExtendedAsyncSAEngine,
        registry_id: ContainerRegistryID,
        updates: dict[ImageIdentifier, dict[str, Any]],
    ) -> list[ImageData]:
        async with db.begin_readonly_session() as sess:
            registry_row = await sess.get(ContainerRegistryRow, registry_id)
            assert registry_row is not None
            sess.expunge(registry_row)
        scanner = _FakeRegistryScanner(db, REGISTRY_NAME, registry_row)
        updates_token = all_updates.set(updates)
        counts_token = rescan_counts.set(RescanCounts())
        try:
            return await scanner.commit_rescan_result()
        finally:
            all_updates.reset(updates_token)
            rescan_counts.reset(counts_token)

    def _scan_payload(self, owner_user_id: UserID | None) -> dict[str, Any]:
        return {
            "config_digest": f"sha256:{uuid4().hex}",
            "size_bytes": 2000,
            "labels": self._customized_labels(owner_user_id),
        }

    # -- the per-user image quota ------------------------------------------------------

    async def _registered_count(self, db_source: SessionDBSource, user_id: UserID) -> int:
        """The `current` of a commit start that a limit of 0 always rejects."""
        with pytest.raises(QuotaExceeded) as exc_info:
            await db_source.start_customized_image_commit(
                user_id, SessionID(uuid4()), uuid4(), limit=0
            )
        extra_data = exc_info.value.extra_data
        assert extra_data is not None
        return extra_data["current"]

    async def test_quota_counts_what_the_personal_project_owns(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        for tag in ("a", "b"):
            await self._create_image(
                db_with_cleanup,
                registry_id,
                tag,
                owner_user_id=user_id,
            )

        db_source = SessionDBSource(db_with_cleanup, V2DBOpsProvider(db_with_cleanup))

        assert await self._registered_count(db_source, user_id) == 2

    async def test_quota_ignores_what_another_project_owns(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        other_id = await self._create_user(db_with_cleanup, domain_id, "other@test.io")
        await self._create_image(
            db_with_cleanup,
            registry_id,
            "a",
            owner_user_id=other_id,
        )

        db_source = SessionDBSource(db_with_cleanup, V2DBOpsProvider(db_with_cleanup))

        assert await self._registered_count(db_source, user_id) == 0

    async def test_quota_ignores_a_deleted_image(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        await self._create_image(
            db_with_cleanup,
            registry_id,
            "a",
            owner_user_id=user_id,
            status=ImageStatus.DELETED,
        )

        db_source = SessionDBSource(db_with_cleanup, V2DBOpsProvider(db_with_cleanup))

        assert await self._registered_count(db_source, user_id) == 0

    async def test_quota_ignores_an_image_that_is_not_customized(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        await self._create_image(db_with_cleanup, registry_id, "a")

        db_source = SessionDBSource(db_with_cleanup, V2DBOpsProvider(db_with_cleanup))

        assert await self._registered_count(db_source, user_id) == 0

    # -- the availability check --------------------------------------------------------

    async def test_the_owning_user_reaches_their_image(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        image_id, _ = await self._create_image(
            db_with_cleanup,
            registry_id,
            "a",
            owner_user_id=user_id,
        )

        await ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        ).check_available_image(image_id, DOMAIN_NAME, user_id)

    async def test_another_users_image_reads_as_absent(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        other_id = await self._create_user(db_with_cleanup, domain_id, "other@test.io")
        image_id, _ = await self._create_image(
            db_with_cleanup,
            registry_id,
            "a",
            owner_user_id=other_id,
        )

        with pytest.raises(ImageNotFound):
            await ScheduleDBSource(
                db_with_cleanup,
                ReconcileOpsProvider(db_with_cleanup),
                KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
            ).check_available_image(image_id, DOMAIN_NAME, user_id)

    async def test_an_image_that_is_not_customized_is_reachable_by_anyone(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        image_id, _ = await self._create_image(db_with_cleanup, registry_id, "a")

        await ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        ).check_available_image(image_id, DOMAIN_NAME, user_id)

    async def test_a_customized_image_with_no_creator_is_reachable_by_nobody(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        image_id, _ = await self._create_image(db_with_cleanup, registry_id, "a", customized=True)

        with pytest.raises(ImageNotFound):
            await ScheduleDBSource(
                db_with_cleanup,
                ReconcileOpsProvider(db_with_cleanup),
                KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
            ).check_available_image(image_id, DOMAIN_NAME, user_id)

    async def test_purging_the_creator_leaves_the_image_reachable_by_nobody(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        owner_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        onlooker_id = await self._create_user(db_with_cleanup, domain_id, "other@test.io")
        image_id, _ = await self._create_image(
            db_with_cleanup, registry_id, "a", owner_user_id=owner_id
        )
        async with db_with_cleanup.begin_session() as sess:
            await sess.execute(sa.delete(UserRow).where(UserRow.uuid == owner_id))
            await sess.commit()

        db_source = ScheduleDBSource(
            db_with_cleanup,
            ReconcileOpsProvider(db_with_cleanup),
            KeyProviderPool(providers=[], write_provider_type=KeyProviderType.PLAIN),
        )

        with pytest.raises(ImageNotFound):
            await db_source.check_available_image(image_id, DOMAIN_NAME, onlooker_id)

    # -- what the scan writes ----------------------------------------------------------

    async def test_a_scanned_customized_image_joins_its_personal_project(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        project_id = await self._create_personal_project(db_with_cleanup, user_id, "owner")
        canonical = f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:a"

        scanned = await self._commit_rescan(
            db_with_cleanup,
            registry_id,
            {ImageIdentifier(canonical, "x86_64"): self._scan_payload(user_id)},
        )

        assert [(image.customized, image.creator_id) for image in scanned] == [(True, user_id)]
        assert await self._owning_registries(db_with_cleanup, scanned[0].id) == [registry_id]
        assert await self._owning_projects(db_with_cleanup, scanned[0].id) == [project_id]

    async def test_a_scanned_image_stays_unowned_without_a_personal_project(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        canonical = f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:a"

        scanned = await self._commit_rescan(
            db_with_cleanup,
            registry_id,
            {ImageIdentifier(canonical, "x86_64"): self._scan_payload(user_id)},
        )

        assert [(image.customized, image.creator_id) for image in scanned] == [(True, user_id)]
        assert await self._owning_projects(db_with_cleanup, scanned[0].id) == []

    async def test_rescanning_an_image_on_file_leaves_the_graph_alone(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        await self._create_personal_project(db_with_cleanup, user_id, "owner")
        image_id, canonical = await self._create_image(
            db_with_cleanup, registry_id, "a", owner_user_id=user_id
        )

        await self._commit_rescan(
            db_with_cleanup,
            registry_id,
            {ImageIdentifier(canonical, "x86_64"): self._scan_payload(user_id)},
        )

        assert await self._owning_projects(db_with_cleanup, image_id) == []

    async def test_rescanning_refreshes_the_kind_and_the_creator_from_the_labels(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        user_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        image_id, canonical = await self._create_image(db_with_cleanup, registry_id, "a")

        await self._commit_rescan(
            db_with_cleanup,
            registry_id,
            {ImageIdentifier(canonical, "x86_64"): self._scan_payload(user_id)},
        )

        assert await self._kind_and_creator(db_with_cleanup, image_id) == (True, user_id)

    async def test_rescanning_an_unreadable_owner_label_marks_it_customized_alone(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        image_id, canonical = await self._create_image(db_with_cleanup, registry_id, "a")
        payload = self._scan_payload(None)
        payload["labels"] = {LabelName.CUSTOMIZED_OWNER.value: "user:not-a-uuid"}

        await self._commit_rescan(
            db_with_cleanup,
            registry_id,
            {ImageIdentifier(canonical, "x86_64"): payload},
        )

        assert await self._kind_and_creator(db_with_cleanup, image_id) == (True, None)

    async def test_a_scanned_image_owned_by_an_unknown_user_is_created_without_a_creator(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        canonical = f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:a"

        scanned = await self._commit_rescan(
            db_with_cleanup,
            registry_id,
            {ImageIdentifier(canonical, "x86_64"): self._scan_payload(UserID(uuid4()))},
        )

        assert [(image.customized, image.creator_id) for image in scanned] == [(True, None)]
        assert await self._owning_projects(db_with_cleanup, scanned[0].id) == []

    async def test_an_unknown_owner_leaves_the_other_scanned_images_registered(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        unknown = f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:a"
        plain = f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:b"

        scanned = await self._commit_rescan(
            db_with_cleanup,
            registry_id,
            {
                ImageIdentifier(unknown, "x86_64"): self._scan_payload(UserID(uuid4())),
                ImageIdentifier(plain, "x86_64"): self._scan_payload(None),
            },
        )

        assert {(str(image.name), image.customized, image.creator_id) for image in scanned} == {
            (unknown, True, None),
            (plain, False, None),
        }

    async def test_rescanning_an_image_whose_creator_was_purged_clears_the_creator(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        domain_id: DomainID,
        registry_id: ContainerRegistryID,
    ) -> None:
        owner_id = await self._create_user(db_with_cleanup, domain_id, "owner@test.io")
        image_id, canonical = await self._create_image(
            db_with_cleanup, registry_id, "a", owner_user_id=owner_id
        )
        async with db_with_cleanup.begin_session() as sess:
            await sess.execute(sa.delete(UserRow).where(UserRow.uuid == owner_id))
            await sess.commit()

        await self._commit_rescan(
            db_with_cleanup,
            registry_id,
            {ImageIdentifier(canonical, "x86_64"): self._scan_payload(owner_id)},
        )

        assert await self._kind_and_creator(db_with_cleanup, image_id) == (True, None)


class TestScanImage:
    @pytest.fixture
    def source(self, db_with_cleanup: ExtendedAsyncSAEngine) -> ImageDBSource:
        return ImageDBSource(db_with_cleanup, V2DBOpsProvider(db_with_cleanup))

    @pytest.fixture
    def registry_manifests(self) -> Iterator[_RegistrySession]:
        repository = "/v2/stable/python"
        replies = {
            "/v2/": _Reply(),
            f"{repository}/manifests/latest": _Reply(
                payload={
                    "manifests": [
                        {
                            "digest": f"sha256:{arch}",
                            "platform": {"os": "linux", "architecture": arch},
                        }
                        for arch in ("amd64", "arm64")
                    ]
                },
                headers={"Content-Type": BaseContainerRegistry.MEDIA_TYPE_DOCKER_MANIFEST_LIST},
            ),
        }
        for arch in ("amd64", "arm64"):
            replies[f"{repository}/manifests/sha256:{arch}"] = _Reply(
                payload={"config": {"digest": f"sha256:config-{arch}", "size": 10}, "layers": []}
            )
            replies[f"{repository}/blobs/sha256:config-{arch}"] = _Reply(
                payload={"architecture": arch, "config": {"Labels": {}}}
            )
        session = _RegistrySession(replies)
        with _serving(session):
            yield session

    @pytest.mark.parametrize(
        "architecture, expected_architecture",
        [("x86_64", "x86_64"), ("aarch64", "aarch64"), ("arm64", "aarch64")],
    )
    async def test_scan_registers_new_image_and_returns_requested_architecture(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        registry_id: ContainerRegistryID,
        source: ImageDBSource,
        registry_manifests: _RegistrySession,
        architecture: str,
        expected_architecture: str,
    ) -> None:
        canonical = f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python"

        image = await source.scan_image(canonical, architecture)

        assert image.architecture == expected_architecture
        assert str(image.name) == canonical + ":latest"
        async with db_with_cleanup.begin_readonly_session() as session:
            rows = (await session.scalars(sa.select(ImageRow))).all()
            assert {row.architecture for row in rows} == {"x86_64", "aarch64"}
            assert any(
                row.id == image.id and row.architecture == expected_architecture for row in rows
            )

    async def test_scan_existing_image_preserves_id_without_duplicates(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        registry_id: ContainerRegistryID,
        source: ImageDBSource,
        registry_manifests: _RegistrySession,
    ) -> None:
        canonical = f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:latest"
        first = await source.scan_image(canonical, "x86_64")

        second = await source.scan_image(canonical, "x86_64")

        assert second.id == first.id
        assert second.architecture == "x86_64"
        async with db_with_cleanup.begin_readonly_session() as session:
            assert await session.scalar(sa.select(sa.func.count()).select_from(ImageRow)) == 2

    @pytest.mark.parametrize("canonical", ["unknown.example/stable/python:latest", REGISTRY_NAME])
    async def test_canonical_scan_never_falls_back_to_registry_scan(
        self,
        registry_id: ContainerRegistryID,
        source: ImageDBSource,
        canonical: str,
    ) -> None:
        session = _RegistrySession({})
        with _serving(session):
            with pytest.raises(RegistryNotFoundForImage):
                await source.scan_image(canonical, "x86_64")
        assert not session.requested

    async def test_canonical_scan_rejects_duplicate_registry_rows(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        registry_id: ContainerRegistryID,
        source: ImageDBSource,
    ) -> None:
        async with db_with_cleanup.begin_session() as session:
            session.add(
                ContainerRegistryRow(
                    id=ContainerRegistryID(uuid4()),
                    url=f"https://{REGISTRY_NAME}",
                    registry_name=REGISTRY_NAME,
                    type=ContainerRegistryType.DOCKER,
                    project=REGISTRY_PROJECT,
                    is_global=True,
                )
            )
        with pytest.raises(InternalServerError):
            await source.scan_image(f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:latest", "x86_64")

    @pytest.mark.parametrize("tag, architecture", [("latest", "s390x"), ("removed", "x86_64")])
    async def test_scan_missing_image_raises_image_not_found(
        self,
        registry_id: ContainerRegistryID,
        source: ImageDBSource,
        registry_manifests: _RegistrySession,
        tag: str,
        architecture: str,
    ) -> None:
        with pytest.raises(ImageNotFound):
            await source.scan_image(
                f"{REGISTRY_NAME}/{REGISTRY_PROJECT}/python:{tag}", architecture
            )
