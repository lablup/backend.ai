"""Following the cursors of the fair share lists, page by page."""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator, Awaitable, Callable
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.auth.password import PasswordInfo
from ai.backend.common.data.entity.domain import DomainEntityType, DomainID
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.dto.manager.v2.fair_share.request import (
    SearchDomainFairSharesInput,
    SearchProjectFairSharesInput,
    SearchUserFairSharesInput,
)
from ai.backend.common.dto.manager.v2.fair_share.response import (
    SearchDomainFairSharesPayload,
    SearchProjectFairSharesPayload,
    SearchUserFairSharesPayload,
)
from ai.backend.manager.api.adapter_options.cursor.cursor import encode_cursor
from ai.backend.manager.api.adapters.fair_share.adapter import FairShareAdapter
from ai.backend.manager.errors.api import InvalidCursor
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.fair_share.row import (
    DomainFairShareRow,
    ProjectFairShareRow,
    UserFairShareRow,
)
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.project.row import AssocGroupUserRow, ProjectRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.resource_group.row import (
    ResourceGroupForDomainRow,
    ResourceGroupForProjectRow,
    ResourceGroupRow,
)
from ai.backend.manager.models.resource_group.types import ResourceGroupOpts
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_slot.row import AgentResourceRow, ResourceSlotTypeRow
from ai.backend.manager.models.user.row import PasswordHashAlgorithm, UserRole, UserRow, UserStatus
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.virtual_entity.entity_membership import EntityMembershipRow
from ai.backend.manager.models.virtual_entity.scope_binding import ScopeBindingRow
from ai.backend.manager.models.virtual_entity.virtual_entity import VirtualEntityRow
from ai.backend.manager.repositories.fair_share.repository import FairShareRepository
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.services.fair_share.service import FairShareService
from ai.backend.testutils.db import with_tables
from ai.backend.testutils.virtual_entity import VirtualEntitySeeder

type _FairSharesPayload = (
    SearchDomainFairSharesPayload | SearchProjectFairSharesPayload | SearchUserFairSharesPayload
)

_PAGE_SIZE = 2
_RESOURCE_GROUP = "default"
_SCOPE_COUNT = 5
_NOW = datetime(2026, 1, 1, tzinfo=UTC)
# Newest first, with the second and third scope created at the same time.
_CREATED_AT = [_NOW - timedelta(days=days) for days in (0, 1, 1, 2, 3)]


@dataclass(frozen=True)
class _FairShareLists:
    """Five domains, five projects of the first domain and five users of its first project.

    Only the first three of each have a fair share row in the resource group.
    """

    adapter: FairShareAdapter
    domain_names: list[str]
    project_ids: list[ProjectID]
    user_ids: list[UserID]


@dataclass(frozen=True)
class _FairShareListCase:
    name: str
    search: Callable[[_FairShareLists, dict[str, Any]], Awaitable[_FairSharesPayload]]
    node_id: Callable[[_FairShareLists, int], str]
    """The node id of the scope at the index."""
    cursor_order: list[int]
    default_order: list[int]


@dataclass(frozen=True)
class _PageDirection:
    name: str
    size_argument: str
    cursor_argument: str
    order_step: int


@pytest.mark.parametrize(
    "case",
    [
        _FairShareListCase(
            name="domain",
            search=lambda lists, page: lists.adapter.search_domain(
                SearchDomainFairSharesInput(**page)
            ),
            node_id=lambda lists, index: f"{_RESOURCE_GROUP}:{lists.domain_names[index]}",
            cursor_order=[0, 1, 2],
            default_order=[0, 1, 2],
        ),
        _FairShareListCase(
            name="rg_domain",
            search=lambda lists, page: lists.adapter.search_rg_domain(
                SearchDomainFairSharesInput(**page), resource_group=_RESOURCE_GROUP
            ),
            node_id=lambda lists, index: f"{_RESOURCE_GROUP}:{lists.domain_names[index]}",
            cursor_order=[0, 1, 2, 3, 4],
            default_order=[3, 4, 0, 1, 2],
        ),
        _FairShareListCase(
            name="project",
            search=lambda lists, page: lists.adapter.search_project(
                SearchProjectFairSharesInput(**page)
            ),
            node_id=lambda lists, index: f"{_RESOURCE_GROUP}:{lists.project_ids[index]}",
            cursor_order=[0, 1, 2],
            default_order=[0, 1, 2],
        ),
        _FairShareListCase(
            name="rg_project",
            search=lambda lists, page: lists.adapter.search_rg_project(
                SearchProjectFairSharesInput(**page),
                resource_group=_RESOURCE_GROUP,
                domain_name=lists.domain_names[0],
            ),
            node_id=lambda lists, index: f"{_RESOURCE_GROUP}:{lists.project_ids[index]}",
            cursor_order=[0, 1, 2, 3, 4],
            default_order=[3, 4, 0, 1, 2],
        ),
        _FairShareListCase(
            name="user",
            search=lambda lists, page: lists.adapter.search_user(SearchUserFairSharesInput(**page)),
            node_id=lambda lists, index: (
                f"{_RESOURCE_GROUP}:{lists.user_ids[index]}:{lists.project_ids[0]}"
            ),
            cursor_order=[0, 1, 2],
            default_order=[0, 1, 2],
        ),
        _FairShareListCase(
            name="rg_user",
            search=lambda lists, page: lists.adapter.search_rg_user(
                SearchUserFairSharesInput(**page),
                resource_group=_RESOURCE_GROUP,
                domain_name=lists.domain_names[0],
                project_id=lists.project_ids[0],
            ),
            node_id=lambda lists, index: (
                f"{_RESOURCE_GROUP}:{lists.user_ids[index]}:{lists.project_ids[0]}"
            ),
            cursor_order=[0, 1, 2, 3, 4],
            default_order=[3, 4, 0, 1, 2],
        ),
    ],
    ids=lambda case: case.name,
)
class TestFairShareCursorPagination:
    @pytest.fixture
    async def database(
        self, database_connection: ExtendedAsyncSAEngine
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        async with with_tables(
            database_connection,
            [
                DomainRow,
                ResourceGroupRow,
                ResourceGroupForDomainRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                KeyPairRow,
                ProjectRow,
                ResourceGroupForProjectRow,
                AssocGroupUserRow,
                AgentRow,
                ResourceSlotTypeRow,
                AgentResourceRow,
                DomainFairShareRow,
                ProjectFairShareRow,
                UserFairShareRow,
                VirtualEntityRow,
                EntityMembershipRow,
                ScopeBindingRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    async def fair_share_lists(self, database: ExtendedAsyncSAEngine) -> _FairShareLists:
        resource_group_id = ResourceGroupID(uuid.uuid4())
        domain_ids = sorted(DomainID(uuid.uuid4()) for _ in range(_SCOPE_COUNT))
        project_ids = sorted(ProjectID(uuid.uuid4()) for _ in range(_SCOPE_COUNT))
        user_ids = sorted(UserID(uuid.uuid4()) for _ in range(_SCOPE_COUNT))
        fair_share_row_ids = sorted(uuid.uuid4() for _ in range(_SCOPE_COUNT))
        domain_names = [f"domain-{index}" for index in range(_SCOPE_COUNT)]
        async with database.begin_session() as db_sess:
            db_sess.add_all([
                ResourceGroupRow(
                    id=resource_group_id,
                    name=_RESOURCE_GROUP,
                    driver="static",
                    driver_opts={},
                    scheduler="fifo",
                    scheduler_opts=ResourceGroupOpts(),
                ),
                ProjectResourcePolicyRow(
                    name="default",
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_network_count=10,
                ),
                UserResourcePolicyRow(
                    name="default",
                    max_vfolder_count=10,
                    max_quota_scope_size=-1,
                    max_session_count_per_model_session=10,
                    max_customized_image_count=10,
                ),
            ])
            for index, created_at in enumerate(_CREATED_AT):
                db_sess.add(
                    DomainRow(id=domain_ids[index], name=domain_names[index], created_at=created_at)
                )
            await db_sess.flush()
            for index, created_at in enumerate(_CREATED_AT):
                db_sess.add_all([
                    ProjectRow(
                        id=project_ids[index],
                        name=f"project-{index}",
                        domain_name=domain_names[0],
                        resource_policy="default",
                        created_at=created_at,
                    ),
                    UserRow(
                        uuid=user_ids[index],
                        username=f"user-{index}",
                        email=f"user-{index}@example.com",
                        password=PasswordInfo(
                            password="test_password",
                            algorithm=PasswordHashAlgorithm.PBKDF2_SHA256,
                            rounds=1,
                            salt_size=32,
                        ),
                        domain_name=domain_names[0],
                        domain_id=domain_ids[0],
                        role=UserRole.USER,
                        status=UserStatus.ACTIVE,
                        resource_policy="default",
                        created_at=created_at,
                    ),
                ])
            await db_sess.flush()
            for project_id in project_ids:
                await VirtualEntitySeeder().create_in(
                    db_sess, ProjectEntityType(), project_id, [(DomainEntityType(), domain_ids[0])]
                )
            for user_id in user_ids:
                await VirtualEntitySeeder().enroll_user_in_project(db_sess, project_ids[0], user_id)
            for index in range(3):
                shared_columns = {
                    "id": fair_share_row_ids[index],
                    "resource_group": _RESOURCE_GROUP,
                    "resource_group_id": resource_group_id,
                    "created_at": _CREATED_AT[index],
                }
                db_sess.add_all([
                    DomainFairShareRow(
                        **shared_columns,
                        domain_name=domain_names[index],
                    ),
                    ProjectFairShareRow(
                        **shared_columns,
                        domain_name=domain_names[0],
                        project_id=project_ids[index],
                    ),
                    UserFairShareRow(
                        **shared_columns,
                        domain_name=domain_names[0],
                        project_id=project_ids[0],
                        user_uuid=user_ids[index],
                    ),
                ])

        service = FairShareService(FairShareRepository(database, V2DBOpsProvider(database)))
        fair_share = MagicMock()
        fair_share.search_domain_fair_shares.run = service.search_domain_fair_shares
        fair_share.search_rg_domain_fair_shares.run = service.search_rg_domain_fair_shares
        fair_share.search_project_fair_shares.run = service.search_project_fair_shares
        fair_share.search_rg_project_fair_shares.run = service.search_rg_project_fair_shares
        fair_share.search_user_fair_shares.run = service.search_user_fair_shares
        fair_share.search_rg_user_fair_shares.run = service.search_rg_user_fair_shares
        resource_group = MagicMock()
        resource_group.lookup.run = AsyncMock()
        resource_group.lookup.run.return_value.entity_id = MagicMock(return_value=resource_group_id)
        return _FairShareLists(
            adapter=FairShareAdapter(fair_share, resource_group),
            domain_names=domain_names,
            project_ids=project_ids,
            user_ids=user_ids,
        )

    @pytest.mark.parametrize(
        "direction",
        [
            _PageDirection(
                name="forward", size_argument="first", cursor_argument="after", order_step=1
            ),
            _PageDirection(
                name="backward", size_argument="last", cursor_argument="before", order_step=-1
            ),
        ],
        ids=lambda direction: direction.name,
    )
    async def test_pages_visit_every_node_once(
        self,
        fair_share_lists: _FairShareLists,
        case: _FairShareListCase,
        direction: _PageDirection,
    ) -> None:
        visited: list[str] = []
        page = await case.search(fair_share_lists, {direction.size_argument: _PAGE_SIZE})
        while page.items:
            visited.extend(item.id for item in page.items)
            page = await case.search(
                fair_share_lists,
                {
                    direction.size_argument: _PAGE_SIZE,
                    direction.cursor_argument: encode_cursor(visited[-1]),
                },
            )

        in_order = [case.node_id(fair_share_lists, index) for index in case.cursor_order]
        assert visited == in_order[:: direction.order_step]

    async def test_offset_page_without_order_follows_the_default_order(
        self, fair_share_lists: _FairShareLists, case: _FairShareListCase
    ) -> None:
        page = await case.search(fair_share_lists, {"limit": _SCOPE_COUNT, "offset": 0})

        assert [item.id for item in page.items] == [
            case.node_id(fair_share_lists, index) for index in case.default_order
        ]

    async def test_cursor_not_naming_a_node_is_rejected(
        self, fair_share_lists: _FairShareLists, case: _FairShareListCase
    ) -> None:
        with pytest.raises(InvalidCursor):
            await case.search(
                fair_share_lists, {"first": _PAGE_SIZE, "after": encode_cursor("not-a-node-id")}
            )
