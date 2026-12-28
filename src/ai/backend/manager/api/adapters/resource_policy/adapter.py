"""Resource policy adapter bridging v2 DTOs and Processors.

Unified adapter handling keypair, user, and project resource policies.
"""

from __future__ import annotations

from collections.abc import Sequence
from decimal import Decimal
from typing import Any

from ai.backend.common.contexts.user import current_user
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_policy import (
    KeyPairResourcePolicyUUID,
    ProjectResourcePolicyUUID,
    UserResourcePolicyUUID,
)
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.dto.manager.v2.common import (
    PartialBulkFailure,
    PartialBulkPayload,
    ResourceLimitEntryInfo,
    ResourceSlotEntryInfo,
    ResourceSlotEntryInput,
    VFolderHostPermissionEntryInfo,
    VFolderHostPermissionEntryInput,
)
from ai.backend.common.dto.manager.v2.resource_policy.request import (
    AdminSearchKeypairResourcePoliciesInput,
    AdminSearchProjectResourcePoliciesInput,
    AdminSearchUserResourcePoliciesInput,
    CreateKeypairResourcePolicyInput,
    CreateProjectResourcePolicyInput,
    CreateUserResourcePolicyInput,
    KeypairResourcePolicyFilter,
    KeypairResourcePolicyKeypairNestedFilter,
    KeypairResourcePolicyOrder,
    PartialBulkPurgeKeypairResourcePoliciesInput,
    PartialBulkPurgeProjectResourcePoliciesInput,
    PartialBulkPurgeUserResourcePoliciesInput,
    PartialBulkUpdateKeypairResourcePoliciesInput,
    PartialBulkUpdateProjectResourcePoliciesInput,
    PartialBulkUpdateUserResourcePoliciesInput,
    ProjectResourcePolicyFilter,
    ProjectResourcePolicyOrder,
    UpdateKeypairResourcePolicyInput,
    UpdateProjectResourcePolicyInput,
    UpdateUserResourcePolicyInput,
    UserResourcePolicyFilter,
    UserResourcePolicyOrder,
)
from ai.backend.common.dto.manager.v2.resource_policy.response import (
    CreateKeypairResourcePolicyPayload,
    CreateProjectResourcePolicyPayload,
    CreateUserResourcePolicyPayload,
    DeleteKeypairResourcePolicyPayload,
    DeleteProjectResourcePolicyPayload,
    DeleteUserResourcePolicyPayload,
    KeypairResourcePolicyNode,
    ProjectResourcePolicyNode,
    SearchKeypairResourcePoliciesPayload,
    SearchProjectResourcePoliciesPayload,
    SearchUserResourcePoliciesPayload,
    UpdateKeypairResourcePolicyPayload,
    UpdateProjectResourcePolicyPayload,
    UpdateUserResourcePolicyPayload,
    UserResourcePolicyNode,
)
from ai.backend.common.dto.manager.v2.resource_policy.types import (
    KeypairResourcePolicyOrderField,
    OrderDirection,
    ProjectResourcePolicyOrderField,
    UserResourcePolicyOrderField,
)
from ai.backend.common.exception import (
    UnreachableError,
)
from ai.backend.common.types import BinarySize, ResourceSlot, VFolderHostPermission
from ai.backend.manager.actions.v2.bulk.result import PartialBulkResult
from ai.backend.manager.api.adapter_options.pagination.pagination import PaginationSpec
from ai.backend.manager.api.adapters.base import BaseAdapter
from ai.backend.manager.data.resource.types import (
    KeyPairResourcePolicyData,
    ProjectResourcePolicyData,
    UserResourcePolicyData,
)
from ai.backend.manager.errors.keypair import KeypairResourcePolicyNotFound
from ai.backend.manager.errors.resource import ProjectResourcePolicyNotFound
from ai.backend.manager.errors.user import UserResourcePolicyNotFound
from ai.backend.manager.models.clauses import QueryCondition, QueryOrder
from ai.backend.manager.models.condition_utils import (
    combine_conditions_and,
    combine_conditions_or,
    negate_conditions,
)
from ai.backend.manager.models.keypair.searchable_fields import KeyPairSearchableFields
from ai.backend.manager.models.resource_policy.creators import (
    KeyPairResourcePolicyCreator,
    ProjectResourcePolicyCreator,
    UserResourcePolicyCreator,
)
from ai.backend.manager.models.resource_policy.deprecated_search import (
    DeprecatedKeyPairResourcePolicyConditions,
)
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_policy.scopes import (
    ProjectResourcePolicyTarget,
    UserKeypairResourcePolicyTarget,
    UserResourcePolicyTarget,
)
from ai.backend.manager.models.resource_policy.searchable_fields import (
    KeyPairResourcePolicySearchableFields,
    ProjectResourcePolicySearchableFields,
    UserResourcePolicySearchableFields,
)
from ai.backend.manager.models.resource_policy.searchers import (
    KeyPairResourcePolicySearcher,
    ProjectResourcePolicySearcher,
    UserResourcePolicySearcher,
)
from ai.backend.manager.models.resource_policy.updaters import (
    KeyPairResourcePolicyUpdater,
    ProjectResourcePolicyUpdater,
    UserResourcePolicyUpdater,
)
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.models.specs.searcher import GlobalSearcher, ScopedSearcher
from ai.backend.manager.services.keypair_resource_policy.actions.bulk_get import (
    BulkGetKeypairResourcePoliciesAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.bulk_lookup import (
    BulkLookupKeypairResourcePoliciesAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.create_keypair_resource_policy import (
    CreateKeyPairResourcePolicyAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.get import (
    GetKeyPairResourcePolicyAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.global_search_keypair_resource_policies import (
    GlobalSearchKeypairResourcePoliciesAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.lookup import (
    LookupKeypairResourcePolicyAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.partial_bulk_purge_keypair_resource_policies import (
    PartialBulkPurgeKeypairResourcePoliciesAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.partial_bulk_update_keypair_resource_policies import (
    PartialBulkUpdateKeypairResourcePoliciesAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.purge_keypair_resource_policy import (
    PurgeKeyPairResourcePolicyAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.search_keypair_resource_policies import (
    SearchKeypairResourcePoliciesAction,
)
from ai.backend.manager.services.keypair_resource_policy.actions.update_keypair_resource_policy import (
    UpdateKeyPairResourcePolicyAction,
)
from ai.backend.manager.services.keypair_resource_policy.processors import (
    KeypairResourcePolicyProcessors,
)
from ai.backend.manager.services.project_resource_policy.actions.bulk_get import (
    BulkGetProjectResourcePoliciesAction,
)
from ai.backend.manager.services.project_resource_policy.actions.bulk_lookup import (
    BulkLookupProjectResourcePoliciesAction,
)
from ai.backend.manager.services.project_resource_policy.actions.create_project_resource_policy import (
    CreateProjectResourcePolicyAction,
)
from ai.backend.manager.services.project_resource_policy.actions.get import (
    GetProjectResourcePolicyAction,
)
from ai.backend.manager.services.project_resource_policy.actions.global_search_project_resource_policies import (
    GlobalSearchProjectResourcePoliciesAction,
)
from ai.backend.manager.services.project_resource_policy.actions.lookup import (
    LookupProjectResourcePolicyAction,
)
from ai.backend.manager.services.project_resource_policy.actions.partial_bulk_purge_project_resource_policies import (
    PartialBulkPurgeProjectResourcePoliciesAction,
)
from ai.backend.manager.services.project_resource_policy.actions.partial_bulk_update_project_resource_policies import (
    PartialBulkUpdateProjectResourcePoliciesAction,
)
from ai.backend.manager.services.project_resource_policy.actions.purge_project_resource_policy import (
    PurgeProjectResourcePolicyAction,
)
from ai.backend.manager.services.project_resource_policy.actions.search_project_resource_policies import (
    SearchProjectResourcePoliciesAction,
)
from ai.backend.manager.services.project_resource_policy.actions.update_project_resource_policy import (
    UpdateProjectResourcePolicyAction,
)
from ai.backend.manager.services.project_resource_policy.processors import (
    ProjectResourcePolicyProcessors,
)
from ai.backend.manager.services.user_resource_policy.actions.bulk_get import (
    BulkGetUserResourcePoliciesAction,
)
from ai.backend.manager.services.user_resource_policy.actions.bulk_lookup import (
    BulkLookupUserResourcePoliciesAction,
)
from ai.backend.manager.services.user_resource_policy.actions.create_user_resource_policy import (
    CreateUserResourcePolicyAction,
)
from ai.backend.manager.services.user_resource_policy.actions.get import GetUserResourcePolicyAction
from ai.backend.manager.services.user_resource_policy.actions.global_search_user_resource_policies import (
    GlobalSearchUserResourcePoliciesAction,
)
from ai.backend.manager.services.user_resource_policy.actions.lookup import (
    LookupUserResourcePolicyAction,
)
from ai.backend.manager.services.user_resource_policy.actions.partial_bulk_purge_user_resource_policies import (
    PartialBulkPurgeUserResourcePoliciesAction,
)
from ai.backend.manager.services.user_resource_policy.actions.partial_bulk_update_user_resource_policies import (
    PartialBulkUpdateUserResourcePoliciesAction,
)
from ai.backend.manager.services.user_resource_policy.actions.purge_user_resource_policy import (
    PurgeUserResourcePolicyAction,
)
from ai.backend.manager.services.user_resource_policy.actions.search_user_resource_policies import (
    SearchUserResourcePoliciesAction,
)
from ai.backend.manager.services.user_resource_policy.actions.update_user_resource_policy import (
    UpdateUserResourcePolicyAction,
)
from ai.backend.manager.services.user_resource_policy.processors import UserResourcePolicyProcessors
from ai.backend.manager.types import OptionalState, TriState

_KEYPAIR_RP_PAGINATION_SPEC = PaginationSpec(
    forward_order=KeyPairResourcePolicySearchableFields.own.created_at.order.apply(ascending=False),
    cursor_column=KeyPairResourcePolicyRow.uuid,
)

_USER_RP_PAGINATION_SPEC = PaginationSpec(
    forward_order=UserResourcePolicySearchableFields.own.created_at.order.apply(ascending=False),
    cursor_column=UserResourcePolicyRow.uuid,
)

_PROJECT_RP_PAGINATION_SPEC = PaginationSpec(
    forward_order=ProjectResourcePolicySearchableFields.own.created_at.order.apply(ascending=False),
    cursor_column=ProjectResourcePolicyRow.uuid,
)


class ResourcePolicyAdapter(BaseAdapter):
    """Unified adapter for keypair, user, and project resource policy operations."""

    _keypair_resource_policy: KeypairResourcePolicyProcessors
    _user_resource_policy: UserResourcePolicyProcessors
    _project_resource_policy: ProjectResourcePolicyProcessors

    def __init__(
        self,
        keypair_resource_policy: KeypairResourcePolicyProcessors,
        user_resource_policy: UserResourcePolicyProcessors,
        project_resource_policy: ProjectResourcePolicyProcessors,
    ) -> None:
        self._keypair_resource_policy = keypair_resource_policy
        self._user_resource_policy = user_resource_policy
        self._project_resource_policy = project_resource_policy

    # ── Keypair Resource Policy ──

    async def admin_get_keypair_resource_policy(self, name: str) -> KeypairResourcePolicyNode:
        resolved = await self._keypair_resource_policy.lookup.run(
            LookupKeypairResourcePolicyAction(name=name)
        )
        result = await self._keypair_resource_policy.get.run(
            GetKeyPairResourcePolicyAction(policy_id=resolved.entity_id())
        )
        return self._keypair_policy_data_to_node(result.data)

    async def bulk_lookup_keypair_resource_policy_names(
        self, names: Sequence[str]
    ) -> list[KeyPairResourcePolicyUUID | None]:
        """The id of the keypair resource policy each name names, ``None`` for a name matching none.

        Checks the login only: the read the ids are passed to checks the permission.
        """
        if not names:
            return []
        lookup = await self._keypair_resource_policy.bulk_lookup_names.run(
            BulkLookupKeypairResourcePoliciesAction(names=names)
        )
        return [lookup.resolved.get(name) for name in names]

    async def bulk_get_keypair_resource_policy_ids(
        self, ids: Sequence[KeyPairResourcePolicyUUID]
    ) -> list[KeypairResourcePolicyNode | Exception | None]:
        """Batch load keypair resource policies by id for DataLoader use."""
        if not ids:
            return []
        result = await self._keypair_resource_policy.bulk_get_ids.run(
            BulkGetKeypairResourcePoliciesAction(ids=list(ids))
        )
        return [
            self._keypair_policy_data_to_node(item.value)
            if item.value is not None
            else self.batch_load_failure(item.error)
            for item in result.items
        ]

    async def admin_search_keypair_resource_policies(
        self,
        input: AdminSearchKeypairResourcePoliciesInput,
    ) -> SearchKeypairResourcePoliciesPayload:
        conditions = self._convert_keypair_filter(input.filter) if input.filter else []
        orders = self._resolve_keypair_orders(input.order) if input.order else []
        searcher = self._build_searcher(
            KeyPairResourcePolicySearcher,
            conditions=conditions,
            orders=orders,
            pagination_spec=_KEYPAIR_RP_PAGINATION_SPEC,
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )
        result = await self._keypair_resource_policy.global_search.run(
            GlobalSearchKeypairResourcePoliciesAction(
                searcher=GlobalSearcher(used_by=(), searcher=searcher)
            )
        )
        items = [self._keypair_policy_data_to_node(d) for d in result.items]
        return SearchKeypairResourcePoliciesPayload(
            items=items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def admin_create_keypair_resource_policy(
        self, input: CreateKeypairResourcePolicyInput
    ) -> CreateKeypairResourcePolicyPayload:
        creator = KeyPairResourcePolicyCreator(
            name=input.name,
            default_for_unspecified=input.default_for_unspecified,
            total_resource_slots=self._entries_to_resource_slot(input.total_resource_slots),
            max_session_lifetime=input.max_session_lifetime,
            max_concurrent_sessions=input.max_concurrent_sessions,
            max_pending_session_count=input.max_pending_session_count,
            max_priority=input.max_priority,
            max_pending_session_resource_slots=(
                self._entries_to_resource_slot(input.max_pending_session_resource_slots)
                if input.max_pending_session_resource_slots is not None
                else None
            ),
            max_concurrent_sftp_sessions=input.max_concurrent_sftp_sessions,
            max_containers_per_session=input.max_containers_per_session,
            idle_timeout=input.idle_timeout,
            allowed_vfolder_hosts=self._entries_to_vfolder_hosts(input.allowed_vfolder_hosts),
        )
        result = await self._keypair_resource_policy.global_create.run(
            CreateKeyPairResourcePolicyAction(creator=creator)
        )
        return CreateKeypairResourcePolicyPayload(
            keypair_resource_policy=self._keypair_policy_data_to_node(result.data)
        )

    async def lookup_keypair_resource_policy(self, name: str) -> KeyPairResourcePolicyUUID:
        """The id of the keypair resource policy the name names."""
        result = await self._keypair_resource_policy.lookup.run(
            LookupKeypairResourcePolicyAction(name=name)
        )
        return result.entity_id()

    async def update_keypair_resource_policy(
        self, policy_id: KeyPairResourcePolicyUUID, input: UpdateKeypairResourcePolicyInput
    ) -> UpdateKeypairResourcePolicyPayload:
        result = await self._keypair_resource_policy.update.run(
            UpdateKeyPairResourcePolicyAction(updater=self._to_keypair_updater(policy_id, input))
        )
        return UpdateKeypairResourcePolicyPayload(
            keypair_resource_policy=self._keypair_policy_data_to_node(result.data)
        )

    async def partial_bulk_update_keypair_resource_policies(
        self, input: PartialBulkUpdateKeypairResourcePoliciesInput
    ) -> PartialBulkPayload[KeypairResourcePolicyNode]:
        """Update several keypair resource policies, answering for each one."""
        result = await self._keypair_resource_policy.partial_bulk_update.run(
            PartialBulkUpdateKeypairResourcePoliciesAction(
                updaters=[
                    self._to_keypair_updater(KeyPairResourcePolicyUUID(item.id), item.input)
                    for item in input.items
                ]
            )
        )
        return PartialBulkPayload[KeypairResourcePolicyNode](
            successes=[
                self._keypair_policy_data_to_node(item.value)
                for item in result.items
                if item.value is not None
            ],
            failed=self._partial_bulk_failures(result),
        )

    async def purge_keypair_resource_policy(
        self, policy_id: KeyPairResourcePolicyUUID
    ) -> DeleteKeypairResourcePolicyPayload:
        result = await self._keypair_resource_policy.purge.run(
            PurgeKeyPairResourcePolicyAction(policy_id=policy_id)
        )
        return DeleteKeypairResourcePolicyPayload(name=result.data.name, entity_id=result.data.uuid)

    async def partial_bulk_purge_keypair_resource_policies(
        self, input: PartialBulkPurgeKeypairResourcePoliciesInput
    ) -> PartialBulkPayload[KeypairResourcePolicyNode]:
        """Purge several keypair resource policies, answering for each one."""
        result = await self._keypair_resource_policy.partial_bulk_purge.run(
            PartialBulkPurgeKeypairResourcePoliciesAction(
                ids=[KeyPairResourcePolicyUUID(policy_id) for policy_id in input.ids]
            )
        )
        return PartialBulkPayload[KeypairResourcePolicyNode](
            successes=[
                self._keypair_policy_data_to_node(item.value)
                for item in result.items
                if item.value is not None
            ],
            failed=self._partial_bulk_failures(result),
        )

    async def get_my_keypair_resource_policy(self) -> KeypairResourcePolicyNode:
        me = current_user()
        if me is None:
            raise UnreachableError("User context is not available.")
        result = await self._keypair_resource_policy.search.run(
            SearchKeypairResourcePoliciesAction(
                searcher=ScopedSearcher(
                    scopes=[UserKeypairResourcePolicyTarget(user_id=UserID(me.user_id))],
                    used_by=(),
                    searcher=KeyPairResourcePolicySearcher(pagination=NoPagination()),
                )
            )
        )
        if not result.items:
            raise KeypairResourcePolicyNotFound("No keypair resource policy applies to the caller.")
        return self._keypair_policy_data_to_node(result.items[0])

    # ── User Resource Policy ──

    async def admin_get_user_resource_policy(self, name: str) -> UserResourcePolicyNode:
        resolved = await self._user_resource_policy.lookup.run(
            LookupUserResourcePolicyAction(name=name)
        )
        result = await self._user_resource_policy.get.run(
            GetUserResourcePolicyAction(policy_id=resolved.entity_id())
        )
        return self._user_policy_data_to_node(result.data)

    async def bulk_lookup_user_resource_policy_names(
        self, names: Sequence[str]
    ) -> list[UserResourcePolicyUUID | None]:
        """The id of the user resource policy each name names, ``None`` for a name matching none.

        Checks the login only: the read the ids are passed to checks the permission.
        """
        if not names:
            return []
        lookup = await self._user_resource_policy.bulk_lookup_names.run(
            BulkLookupUserResourcePoliciesAction(names=names)
        )
        return [lookup.resolved.get(name) for name in names]

    async def bulk_get_user_resource_policy_ids(
        self, ids: Sequence[UserResourcePolicyUUID]
    ) -> list[UserResourcePolicyNode | Exception | None]:
        """Batch load user resource policies by id for DataLoader use."""
        if not ids:
            return []
        result = await self._user_resource_policy.bulk_get_ids.run(
            BulkGetUserResourcePoliciesAction(ids=list(ids))
        )
        return [
            self._user_policy_data_to_node(item.value)
            if item.value is not None
            else self.batch_load_failure(item.error)
            for item in result.items
        ]

    async def admin_search_user_resource_policies(
        self,
        input: AdminSearchUserResourcePoliciesInput,
    ) -> SearchUserResourcePoliciesPayload:
        conditions = self._convert_user_filter(input.filter) if input.filter else []
        orders = self._resolve_user_orders(input.order) if input.order else []
        searcher = self._build_searcher(
            UserResourcePolicySearcher,
            conditions=conditions,
            orders=orders,
            pagination_spec=_USER_RP_PAGINATION_SPEC,
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )
        result = await self._user_resource_policy.global_search.run(
            GlobalSearchUserResourcePoliciesAction(
                searcher=GlobalSearcher(used_by=(), searcher=searcher)
            )
        )
        items = [self._user_policy_data_to_node(d) for d in result.items]
        return SearchUserResourcePoliciesPayload(
            items=items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def admin_create_user_resource_policy(
        self, input: CreateUserResourcePolicyInput
    ) -> CreateUserResourcePolicyPayload:
        creator = UserResourcePolicyCreator(
            name=input.name,
            max_vfolder_count=input.max_vfolder_count,
            max_concurrent_logins=input.max_concurrent_logins,
            max_quota_scope_size=input.max_quota_scope_size.bytes,
            max_session_count_per_model_session=input.max_session_count_per_model_session,
            max_customized_image_count=input.max_customized_image_count,
        )
        result = await self._user_resource_policy.global_create.run(
            CreateUserResourcePolicyAction(creator=creator)
        )
        return CreateUserResourcePolicyPayload(
            user_resource_policy=self._user_policy_data_to_node(result.data)
        )

    async def lookup_user_resource_policy(self, name: str) -> UserResourcePolicyUUID:
        """The id of the user resource policy the name names."""
        result = await self._user_resource_policy.lookup.run(
            LookupUserResourcePolicyAction(name=name)
        )
        return result.entity_id()

    async def update_user_resource_policy(
        self, policy_id: UserResourcePolicyUUID, input: UpdateUserResourcePolicyInput
    ) -> UpdateUserResourcePolicyPayload:
        result = await self._user_resource_policy.update.run(
            UpdateUserResourcePolicyAction(updater=self._to_user_updater(policy_id, input))
        )
        return UpdateUserResourcePolicyPayload(
            user_resource_policy=self._user_policy_data_to_node(result.data)
        )

    async def partial_bulk_update_user_resource_policies(
        self, input: PartialBulkUpdateUserResourcePoliciesInput
    ) -> PartialBulkPayload[UserResourcePolicyNode]:
        """Update several user resource policies, answering for each one."""
        result = await self._user_resource_policy.partial_bulk_update.run(
            PartialBulkUpdateUserResourcePoliciesAction(
                updaters=[
                    self._to_user_updater(UserResourcePolicyUUID(item.id), item.input)
                    for item in input.items
                ]
            )
        )
        return PartialBulkPayload[UserResourcePolicyNode](
            successes=[
                self._user_policy_data_to_node(item.value)
                for item in result.items
                if item.value is not None
            ],
            failed=self._partial_bulk_failures(result),
        )

    async def purge_user_resource_policy(
        self, policy_id: UserResourcePolicyUUID
    ) -> DeleteUserResourcePolicyPayload:
        result = await self._user_resource_policy.purge.run(
            PurgeUserResourcePolicyAction(policy_id=policy_id)
        )
        return DeleteUserResourcePolicyPayload(name=result.data.name, entity_id=result.data.uuid)

    async def partial_bulk_purge_user_resource_policies(
        self, input: PartialBulkPurgeUserResourcePoliciesInput
    ) -> PartialBulkPayload[UserResourcePolicyNode]:
        """Purge several user resource policies, answering for each one."""
        result = await self._user_resource_policy.partial_bulk_purge.run(
            PartialBulkPurgeUserResourcePoliciesAction(
                ids=[UserResourcePolicyUUID(policy_id) for policy_id in input.ids]
            )
        )
        return PartialBulkPayload[UserResourcePolicyNode](
            successes=[
                self._user_policy_data_to_node(item.value)
                for item in result.items
                if item.value is not None
            ],
            failed=self._partial_bulk_failures(result),
        )

    async def get_my_user_resource_policy(self) -> UserResourcePolicyNode:
        me = current_user()
        if me is None:
            raise UnreachableError("User context is not available.")
        result = await self._user_resource_policy.search.run(
            SearchUserResourcePoliciesAction(
                searcher=ScopedSearcher(
                    scopes=[UserResourcePolicyTarget(user_id=UserID(me.user_id))],
                    used_by=(),
                    searcher=UserResourcePolicySearcher(pagination=NoPagination()),
                )
            )
        )
        if not result.items:
            raise UserResourcePolicyNotFound("No user resource policy applies to the caller.")
        return self._user_policy_data_to_node(result.items[0])

    # ── Project Resource Policy ──

    async def admin_get_project_resource_policy(self, name: str) -> ProjectResourcePolicyNode:
        resolved = await self._project_resource_policy.lookup.run(
            LookupProjectResourcePolicyAction(name=name)
        )
        result = await self._project_resource_policy.get.run(
            GetProjectResourcePolicyAction(policy_id=resolved.entity_id())
        )
        return self._project_policy_data_to_node(result.data)

    async def bulk_lookup_project_resource_policy_names(
        self, names: Sequence[str]
    ) -> list[ProjectResourcePolicyUUID | None]:
        """The id of the project resource policy each name names, ``None`` for a name matching none.

        Checks the login only: the read the ids are passed to checks the permission.
        """
        if not names:
            return []
        lookup = await self._project_resource_policy.bulk_lookup_names.run(
            BulkLookupProjectResourcePoliciesAction(names=names)
        )
        return [lookup.resolved.get(name) for name in names]

    async def bulk_get_project_resource_policy_ids(
        self, ids: Sequence[ProjectResourcePolicyUUID]
    ) -> list[ProjectResourcePolicyNode | Exception | None]:
        """Batch load project resource policies by id for DataLoader use."""
        if not ids:
            return []
        result = await self._project_resource_policy.bulk_get_ids.run(
            BulkGetProjectResourcePoliciesAction(ids=list(ids))
        )
        return [
            self._project_policy_data_to_node(item.value)
            if item.value is not None
            else self.batch_load_failure(item.error)
            for item in result.items
        ]

    async def admin_search_project_resource_policies(
        self,
        input: AdminSearchProjectResourcePoliciesInput,
    ) -> SearchProjectResourcePoliciesPayload:
        conditions = self._convert_project_filter(input.filter) if input.filter else []
        orders = self._resolve_project_orders(input.order) if input.order else []
        searcher = self._build_searcher(
            ProjectResourcePolicySearcher,
            conditions=conditions,
            orders=orders,
            pagination_spec=_PROJECT_RP_PAGINATION_SPEC,
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )
        result = await self._project_resource_policy.global_search.run(
            GlobalSearchProjectResourcePoliciesAction(
                searcher=GlobalSearcher(used_by=(), searcher=searcher)
            )
        )
        items = [self._project_policy_data_to_node(d) for d in result.items]
        return SearchProjectResourcePoliciesPayload(
            items=items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def admin_create_project_resource_policy(
        self, input: CreateProjectResourcePolicyInput
    ) -> CreateProjectResourcePolicyPayload:
        creator = ProjectResourcePolicyCreator(
            name=input.name,
            max_vfolder_count=input.max_vfolder_count,
            max_quota_scope_size=input.max_quota_scope_size.bytes,
            max_network_count=input.max_network_count,
        )
        result = await self._project_resource_policy.global_create.run(
            CreateProjectResourcePolicyAction(creator=creator)
        )
        return CreateProjectResourcePolicyPayload(
            project_resource_policy=self._project_policy_data_to_node(result.data)
        )

    async def lookup_project_resource_policy(self, name: str) -> ProjectResourcePolicyUUID:
        """The id of the project resource policy the name names."""
        result = await self._project_resource_policy.lookup.run(
            LookupProjectResourcePolicyAction(name=name)
        )
        return result.entity_id()

    async def update_project_resource_policy(
        self, policy_id: ProjectResourcePolicyUUID, input: UpdateProjectResourcePolicyInput
    ) -> UpdateProjectResourcePolicyPayload:
        result = await self._project_resource_policy.update.run(
            UpdateProjectResourcePolicyAction(updater=self._to_project_updater(policy_id, input))
        )
        return UpdateProjectResourcePolicyPayload(
            project_resource_policy=self._project_policy_data_to_node(result.data)
        )

    async def partial_bulk_update_project_resource_policies(
        self, input: PartialBulkUpdateProjectResourcePoliciesInput
    ) -> PartialBulkPayload[ProjectResourcePolicyNode]:
        """Update several project resource policies, answering for each one."""
        result = await self._project_resource_policy.partial_bulk_update.run(
            PartialBulkUpdateProjectResourcePoliciesAction(
                updaters=[
                    self._to_project_updater(ProjectResourcePolicyUUID(item.id), item.input)
                    for item in input.items
                ]
            )
        )
        return PartialBulkPayload[ProjectResourcePolicyNode](
            successes=[
                self._project_policy_data_to_node(item.value)
                for item in result.items
                if item.value is not None
            ],
            failed=self._partial_bulk_failures(result),
        )

    async def get_project_resource_policy(self, project_id: ProjectID) -> ProjectResourcePolicyNode:
        """The policy the named project is subject to, read at that project's scope.

        The project is an argument rather than the caller's own: a caller belongs to
        several, and which one is asked about is theirs to say.
        """
        result = await self._project_resource_policy.search.run(
            SearchProjectResourcePoliciesAction(
                searcher=ScopedSearcher(
                    scopes=[ProjectResourcePolicyTarget(project_id=project_id)],
                    used_by=(),
                    searcher=ProjectResourcePolicySearcher(pagination=NoPagination()),
                )
            )
        )
        if not result.items:
            raise ProjectResourcePolicyNotFound(
                f"No project resource policy applies to project {project_id}."
            )
        return self._project_policy_data_to_node(result.items[0])

    async def purge_project_resource_policy(
        self, policy_id: ProjectResourcePolicyUUID
    ) -> DeleteProjectResourcePolicyPayload:
        result = await self._project_resource_policy.purge.run(
            PurgeProjectResourcePolicyAction(policy_id=policy_id)
        )
        return DeleteProjectResourcePolicyPayload(name=result.data.name, entity_id=result.data.uuid)

    async def partial_bulk_purge_project_resource_policies(
        self, input: PartialBulkPurgeProjectResourcePoliciesInput
    ) -> PartialBulkPayload[ProjectResourcePolicyNode]:
        """Purge several project resource policies, answering for each one."""
        result = await self._project_resource_policy.partial_bulk_purge.run(
            PartialBulkPurgeProjectResourcePoliciesAction(
                ids=[ProjectResourcePolicyUUID(policy_id) for policy_id in input.ids]
            )
        )
        return PartialBulkPayload[ProjectResourcePolicyNode](
            successes=[
                self._project_policy_data_to_node(item.value)
                for item in result.items
                if item.value is not None
            ],
            failed=self._partial_bulk_failures(result),
        )

    # ── Conversion helpers ──

    def _to_keypair_updater(
        self, policy_id: KeyPairResourcePolicyUUID, input: UpdateKeypairResourcePolicyInput
    ) -> KeyPairResourcePolicyUpdater:
        return KeyPairResourcePolicyUpdater(
            policy_id=policy_id,
            default_for_unspecified=OptionalState.from_unset(input.default_for_unspecified),
            total_resource_slots=OptionalState.from_unset(input.total_resource_slots).map(
                self._entries_to_resource_slot
            ),
            max_session_lifetime=OptionalState.from_unset(input.max_session_lifetime),
            max_concurrent_sessions=OptionalState.from_unset(input.max_concurrent_sessions),
            max_pending_session_count=TriState.from_unset(input.max_pending_session_count),
            max_pending_session_resource_slots=TriState.from_unset(
                input.max_pending_session_resource_slots
            ).map(self._entries_to_resource_slot),
            max_priority=TriState.from_unset(input.max_priority),
            max_concurrent_sftp_sessions=OptionalState.from_unset(
                input.max_concurrent_sftp_sessions
            ),
            max_containers_per_session=OptionalState.from_unset(input.max_containers_per_session),
            idle_timeout=OptionalState.from_unset(input.idle_timeout),
            allowed_vfolder_hosts=OptionalState.from_unset(input.allowed_vfolder_hosts).map(
                self._entries_to_vfolder_hosts
            ),
        )

    def _to_user_updater(
        self, policy_id: UserResourcePolicyUUID, input: UpdateUserResourcePolicyInput
    ) -> UserResourcePolicyUpdater:
        return UserResourcePolicyUpdater(
            policy_id=policy_id,
            max_vfolder_count=OptionalState.from_unset(input.max_vfolder_count),
            max_concurrent_logins=TriState.from_unset(input.max_concurrent_logins),
            max_quota_scope_size=OptionalState.from_unset(input.max_quota_scope_size).map(
                lambda x: x.bytes
            ),
            max_session_count_per_model_session=OptionalState.from_unset(
                input.max_session_count_per_model_session
            ),
            max_customized_image_count=OptionalState.from_unset(input.max_customized_image_count),
        )

    def _to_project_updater(
        self, policy_id: ProjectResourcePolicyUUID, input: UpdateProjectResourcePolicyInput
    ) -> ProjectResourcePolicyUpdater:
        return ProjectResourcePolicyUpdater(
            policy_id=policy_id,
            max_vfolder_count=OptionalState.from_unset(input.max_vfolder_count),
            max_quota_scope_size=OptionalState.from_unset(input.max_quota_scope_size).map(
                lambda x: x.bytes
            ),
            max_network_count=OptionalState.from_unset(input.max_network_count),
        )

    def _partial_bulk_failures(self, result: PartialBulkResult[Any]) -> list[PartialBulkFailure]:
        return [
            PartialBulkFailure(id=item.entity_id, message=str(item.error))
            for item in result.items
            if item.error is not None
        ]

    @staticmethod
    def _entries_to_resource_slot(
        entries: list[ResourceSlotEntryInput],
    ) -> ResourceSlot:
        return ResourceSlot({e.resource_type: Decimal(e.quantity) for e in entries})

    @staticmethod
    def _entries_to_resource_slot_dict(
        entries: list[ResourceSlotEntryInput],
    ) -> dict[str, Any]:
        return {e.resource_type: str(Decimal(e.quantity)) for e in entries}

    @staticmethod
    def _resource_slot_to_entries(
        slot: ResourceSlot,
    ) -> list[ResourceSlotEntryInfo]:
        return [ResourceSlotEntryInfo(resource_type=k, quantity=v) for k, v in slot.items()]

    @staticmethod
    def _resource_slot_to_limit_entries(
        slot: ResourceSlot,
    ) -> list[ResourceLimitEntryInfo]:
        return [
            ResourceLimitEntryInfo(
                resource_type=k,
                quantity=v if v.is_finite() else None,
                unlimited=not v.is_finite(),
            )
            for k, v in slot.items()
        ]

    @staticmethod
    def _entries_to_vfolder_hosts(
        entries: list[VFolderHostPermissionEntryInput],
    ) -> dict[str, Any]:
        return {e.host: {VFolderHostPermission(p) for p in e.permissions} for e in entries}

    @staticmethod
    def _vfolder_hosts_to_entries(
        hosts: dict[str, Any],
    ) -> list[VFolderHostPermissionEntryInfo]:
        return [
            VFolderHostPermissionEntryInfo(
                host=h,
                permissions=[p.value if hasattr(p, "value") else str(p) for p in perms],
            )
            for h, perms in hosts.items()
        ]

    @classmethod
    def _keypair_policy_data_to_node(
        cls, data: KeyPairResourcePolicyData
    ) -> KeypairResourcePolicyNode:
        return KeypairResourcePolicyNode(
            id=data.name,
            entity_id=data.uuid,
            name=data.name,
            created_at=data.created_at,
            default_for_unspecified=data.default_for_unspecified,
            total_resource_slots=cls._resource_slot_to_limit_entries(data.total_resource_slots),
            max_session_lifetime=data.max_session_lifetime,
            max_concurrent_sessions=data.max_concurrent_sessions,
            max_pending_session_count=data.max_pending_session_count,
            max_priority=data.max_priority,
            max_pending_session_resource_slots=(
                cls._resource_slot_to_limit_entries(data.max_pending_session_resource_slots)
                if data.max_pending_session_resource_slots is not None
                else None
            ),
            max_concurrent_sftp_sessions=data.max_concurrent_sftp_sessions,
            max_containers_per_session=data.max_containers_per_session,
            idle_timeout=data.idle_timeout,
            allowed_vfolder_hosts=cls._vfolder_hosts_to_entries(data.allowed_vfolder_hosts),
        )

    @staticmethod
    def _user_policy_data_to_node(
        data: UserResourcePolicyData,
    ) -> UserResourcePolicyNode:
        return UserResourcePolicyNode(
            id=data.name,
            entity_id=data.uuid,
            name=data.name,
            created_at=data.created_at,
            max_vfolder_count=data.max_vfolder_count,
            max_concurrent_logins=data.max_concurrent_logins,
            max_quota_scope_size=BinarySize.to_size_info(data.max_quota_scope_size),
            max_session_count_per_model_session=data.max_session_count_per_model_session,
            max_customized_image_count=data.max_customized_image_count,
        )

    @staticmethod
    def _project_policy_data_to_node(
        data: ProjectResourcePolicyData,
    ) -> ProjectResourcePolicyNode:
        return ProjectResourcePolicyNode(
            id=data.name,
            entity_id=data.uuid,
            name=data.name,
            created_at=data.created_at,
            max_vfolder_count=data.max_vfolder_count,
            max_quota_scope_size=BinarySize.to_size_info(data.max_quota_scope_size),
            max_network_count=data.max_network_count,
        )

    # ── Filter converters ──

    def _convert_keypair_filter(self, filter: KeypairResourcePolicyFilter) -> list[QueryCondition]:
        fields = KeyPairResourcePolicySearchableFields.own
        conditions = [
            *self.apply_string_filter(filter.name, fields.name.filter),
            *self.apply_datetime_filter(filter.created_at, fields.created_at.filter),
            *self.apply_int_filter(filter.max_session_lifetime, fields.max_session_lifetime.filter),
            *self.apply_int_filter(
                filter.max_concurrent_sessions, fields.max_concurrent_sessions.filter
            ),
            *self.apply_int_filter(
                filter.max_containers_per_session, fields.max_containers_per_session.filter
            ),
            *self.apply_int_filter(filter.idle_timeout, fields.idle_timeout.filter),
            *self.apply_int_filter(
                filter.max_concurrent_sftp_sessions, fields.max_concurrent_sftp_sessions.filter
            ),
            *self.apply_int_filter(
                filter.max_pending_session_count, fields.max_pending_session_count.filter
            ),
            *self.apply_int_filter(filter.max_priority, fields.max_priority.filter),
            *self.apply_uuid_filter(filter.entity_id, fields.uuid.filter),
        ]
        if filter.keypair is not None:
            cond = self._convert_keypair_nested_filter(filter.keypair)
            if cond is not None:
                conditions.append(cond)
        if filter.AND:
            for sub_filter in filter.AND:
                conditions.extend(self._convert_keypair_filter(sub_filter))
        if filter.OR:
            or_conditions: list[QueryCondition] = []
            for sub_filter in filter.OR:
                sub_conditions = self._convert_keypair_filter(sub_filter)
                if sub_conditions:
                    or_conditions.append(combine_conditions_and(sub_conditions))
            if or_conditions:
                conditions.append(combine_conditions_or(or_conditions))
        if filter.NOT:
            for sub_filter in filter.NOT:
                sub_conditions = self._convert_keypair_filter(sub_filter)
                if sub_conditions:
                    conditions.append(negate_conditions(sub_conditions))
        return conditions

    def _convert_keypair_nested_filter(
        self, filter: KeypairResourcePolicyKeypairNestedFilter
    ) -> QueryCondition | None:
        """Deprecated. Every condition lands in one EXISTS over one keypair the policy
        applies to."""
        conditions = self.apply_uuid_filter(
            filter.user_id, KeyPairSearchableFields.own.user_id.filter
        )
        if not conditions:
            return None
        return DeprecatedKeyPairResourcePolicyConditions.exists_keypair_combined(conditions)

    def _convert_user_filter(self, filter: UserResourcePolicyFilter) -> list[QueryCondition]:
        fields = UserResourcePolicySearchableFields.own
        conditions = [
            *self.apply_string_filter(filter.name, fields.name.filter),
            *self.apply_datetime_filter(filter.created_at, fields.created_at.filter),
            *self.apply_int_filter(filter.max_vfolder_count, fields.max_vfolder_count.filter),
            *self.apply_int_filter(
                filter.max_concurrent_logins, fields.max_concurrent_logins.filter
            ),
            *self.apply_int_filter(filter.max_quota_scope_size, fields.max_quota_scope_size.filter),
            *self.apply_int_filter(
                filter.max_session_count_per_model_session,
                fields.max_session_count_per_model_session.filter,
            ),
            *self.apply_int_filter(
                filter.max_customized_image_count, fields.max_customized_image_count.filter
            ),
            *self.apply_uuid_filter(filter.entity_id, fields.uuid.filter),
        ]
        if filter.AND:
            for sub_filter in filter.AND:
                conditions.extend(self._convert_user_filter(sub_filter))
        if filter.OR:
            or_conditions: list[QueryCondition] = []
            for sub_filter in filter.OR:
                sub_conditions = self._convert_user_filter(sub_filter)
                if sub_conditions:
                    or_conditions.append(combine_conditions_and(sub_conditions))
            if or_conditions:
                conditions.append(combine_conditions_or(or_conditions))
        if filter.NOT:
            for sub_filter in filter.NOT:
                sub_conditions = self._convert_user_filter(sub_filter)
                if sub_conditions:
                    conditions.append(negate_conditions(sub_conditions))
        return conditions

    def _convert_project_filter(self, filter: ProjectResourcePolicyFilter) -> list[QueryCondition]:
        fields = ProjectResourcePolicySearchableFields.own
        conditions = [
            *self.apply_string_filter(filter.name, fields.name.filter),
            *self.apply_datetime_filter(filter.created_at, fields.created_at.filter),
            *self.apply_int_filter(filter.max_vfolder_count, fields.max_vfolder_count.filter),
            *self.apply_int_filter(filter.max_quota_scope_size, fields.max_quota_scope_size.filter),
            *self.apply_int_filter(filter.max_network_count, fields.max_network_count.filter),
            *self.apply_uuid_filter(filter.entity_id, fields.uuid.filter),
        ]
        if filter.AND:
            for sub_filter in filter.AND:
                conditions.extend(self._convert_project_filter(sub_filter))
        if filter.OR:
            or_conditions: list[QueryCondition] = []
            for sub_filter in filter.OR:
                sub_conditions = self._convert_project_filter(sub_filter)
                if sub_conditions:
                    or_conditions.append(combine_conditions_and(sub_conditions))
            if or_conditions:
                conditions.append(combine_conditions_or(or_conditions))
        if filter.NOT:
            for sub_filter in filter.NOT:
                sub_conditions = self._convert_project_filter(sub_filter)
                if sub_conditions:
                    conditions.append(negate_conditions(sub_conditions))
        return conditions

    # ── Order resolvers ──

    @staticmethod
    def _resolve_keypair_orders(
        order: list[KeypairResourcePolicyOrder],
    ) -> list[QueryOrder]:
        return [_resolve_keypair_order(o.field, o.direction) for o in order]

    @staticmethod
    def _resolve_user_orders(
        order: list[UserResourcePolicyOrder],
    ) -> list[QueryOrder]:
        return [_resolve_user_order(o.field, o.direction) for o in order]

    @staticmethod
    def _resolve_project_orders(
        order: list[ProjectResourcePolicyOrder],
    ) -> list[QueryOrder]:
        return [_resolve_project_order(o.field, o.direction) for o in order]


def _resolve_keypair_order(
    field: KeypairResourcePolicyOrderField, direction: OrderDirection
) -> QueryOrder:
    ascending = direction == OrderDirection.ASC
    match field:
        case KeypairResourcePolicyOrderField.NAME:
            return KeyPairResourcePolicySearchableFields.own.name.order.apply(ascending)
        case KeypairResourcePolicyOrderField.CREATED_AT:
            return KeyPairResourcePolicySearchableFields.own.created_at.order.apply(ascending)
        case KeypairResourcePolicyOrderField.MAX_SESSION_LIFETIME:
            return KeyPairResourcePolicySearchableFields.own.max_session_lifetime.order.apply(
                ascending
            )
        case KeypairResourcePolicyOrderField.MAX_CONCURRENT_SESSIONS:
            return KeyPairResourcePolicySearchableFields.own.max_concurrent_sessions.order.apply(
                ascending
            )
        case KeypairResourcePolicyOrderField.MAX_CONTAINERS_PER_SESSION:
            return KeyPairResourcePolicySearchableFields.own.max_containers_per_session.order.apply(
                ascending
            )
        case KeypairResourcePolicyOrderField.IDLE_TIMEOUT:
            return KeyPairResourcePolicySearchableFields.own.idle_timeout.order.apply(ascending)
        case KeypairResourcePolicyOrderField.MAX_CONCURRENT_SFTP_SESSIONS:
            return (
                KeyPairResourcePolicySearchableFields.own.max_concurrent_sftp_sessions.order.apply(
                    ascending
                )
            )
        case KeypairResourcePolicyOrderField.MAX_PENDING_SESSION_COUNT:
            return KeyPairResourcePolicySearchableFields.own.max_pending_session_count.order.apply(
                ascending
            )
        case KeypairResourcePolicyOrderField.MAX_PRIORITY:
            return KeyPairResourcePolicySearchableFields.own.max_priority.order.apply(ascending)


def _resolve_user_order(
    field: UserResourcePolicyOrderField, direction: OrderDirection
) -> QueryOrder:
    ascending = direction == OrderDirection.ASC
    match field:
        case UserResourcePolicyOrderField.NAME:
            return UserResourcePolicySearchableFields.own.name.order.apply(ascending)
        case UserResourcePolicyOrderField.CREATED_AT:
            return UserResourcePolicySearchableFields.own.created_at.order.apply(ascending)
        case UserResourcePolicyOrderField.MAX_VFOLDER_COUNT:
            return UserResourcePolicySearchableFields.own.max_vfolder_count.order.apply(ascending)
        case UserResourcePolicyOrderField.MAX_CONCURRENT_LOGINS:
            return UserResourcePolicySearchableFields.own.max_concurrent_logins.order.apply(
                ascending
            )
        case UserResourcePolicyOrderField.MAX_QUOTA_SCOPE_SIZE:
            return UserResourcePolicySearchableFields.own.max_quota_scope_size.order.apply(
                ascending
            )
        case UserResourcePolicyOrderField.MAX_SESSION_COUNT_PER_MODEL_SESSION:
            return UserResourcePolicySearchableFields.own.max_session_count_per_model_session.order.apply(
                ascending
            )
        case UserResourcePolicyOrderField.MAX_CUSTOMIZED_IMAGE_COUNT:
            return UserResourcePolicySearchableFields.own.max_customized_image_count.order.apply(
                ascending
            )


def _resolve_project_order(
    field: ProjectResourcePolicyOrderField, direction: OrderDirection
) -> QueryOrder:
    ascending = direction == OrderDirection.ASC
    match field:
        case ProjectResourcePolicyOrderField.NAME:
            return ProjectResourcePolicySearchableFields.own.name.order.apply(ascending)
        case ProjectResourcePolicyOrderField.CREATED_AT:
            return ProjectResourcePolicySearchableFields.own.created_at.order.apply(ascending)
        case ProjectResourcePolicyOrderField.MAX_VFOLDER_COUNT:
            return ProjectResourcePolicySearchableFields.own.max_vfolder_count.order.apply(
                ascending
            )
        case ProjectResourcePolicyOrderField.MAX_QUOTA_SCOPE_SIZE:
            return ProjectResourcePolicySearchableFields.own.max_quota_scope_size.order.apply(
                ascending
            )
        case ProjectResourcePolicyOrderField.MAX_NETWORK_COUNT:
            return ProjectResourcePolicySearchableFields.own.max_network_count.order.apply(
                ascending
            )
