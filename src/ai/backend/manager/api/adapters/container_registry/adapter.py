"""Container registry adapter bridging DTOs and Processors."""

from __future__ import annotations

import uuid
from collections.abc import Sequence
from typing import Any, Final

from ai.backend.common.container_registry import AllowedGroupsModel
from ai.backend.common.contexts.user import current_user
from ai.backend.common.data.entity.container_registry import (
    ContainerRegistryID,
    ContainerRegistryName,
    ContainerRegistryProjectName,
)
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.dto.manager.v2.common import PartialBulkFailure, PartialBulkPayload
from ai.backend.common.dto.manager.v2.container_registry.request import (
    AdminSearchContainerRegistriesInput,
    ContainerRegistryFilter,
    ContainerRegistryOrder,
    CreateContainerRegistryInput,
    PartialBulkPurgeContainerRegistriesInput,
    ScopedSearchContainerRegistriesInput,
    UpdateContainerRegistryInput,
)
from ai.backend.common.dto.manager.v2.container_registry.response import (
    AdminSearchContainerRegistriesPayload,
    ContainerRegistryNode,
    CreateContainerRegistryPayload,
    PurgeContainerRegistryPayload,
    ScopedSearchContainerRegistriesPayload,
    UpdateContainerRegistryPayload,
)
from ai.backend.common.dto.manager.v2.container_registry.types import (
    ContainerRegistryOrderField,
    ContainerRegistryTypeFilter,
    OrderDirection,
)
from ai.backend.manager.actions.v2.bulk.result import PartialBulkResult
from ai.backend.manager.api.adapter_options.pagination.pagination import PaginationSpec
from ai.backend.manager.api.adapters.base import BaseAdapter
from ai.backend.manager.data.container_registry.types import ContainerRegistryData
from ai.backend.manager.errors.image import (
    ContainerRegistryGroupsAssociationNotFound,
    ProjectDefaultContainerRegistryConflict,
)
from ai.backend.manager.models.clauses import QueryCondition, QueryOrder
from ai.backend.manager.models.condition_utils import (
    combine_conditions_and,
    combine_conditions_or,
    negate_conditions,
)
from ai.backend.manager.models.container_registry.creators import (
    ContainerRegistryCreator,
    ContainerRegistryProjectCreator,
)
from ai.backend.manager.models.container_registry.purgers import (
    ContainerRegistryProjectPurger,
    ContainerRegistryPurger,
)
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.container_registry.scopes import (
    DomainContainerRegistryTarget,
    ProjectContainerRegistryTarget,
)
from ai.backend.manager.models.container_registry.searchable_fields import (
    ContainerRegistrySearchableFields,
)
from ai.backend.manager.models.container_registry.searchers import ContainerRegistrySearcher
from ai.backend.manager.models.container_registry.updaters import ContainerRegistryUpdater
from ai.backend.manager.models.specs.searcher import GlobalSearcher, ScopedSearcher
from ai.backend.manager.placeholders import SECRET_KEY_PLACEHOLDER
from ai.backend.manager.repositories.base.querier import BatchQuerier
from ai.backend.manager.services.container_registry.actions.bulk_get import (
    BulkGetContainerRegistriesAction,
)
from ai.backend.manager.services.container_registry.actions.create_container_registry import (
    CreateContainerRegistryAction,
)
from ai.backend.manager.services.container_registry.actions.delete_container_registry import (
    DeleteContainerRegistryAction,
)
from ai.backend.manager.services.container_registry.actions.lookup import (
    LookupContainerRegistryAction,
)
from ai.backend.manager.services.container_registry.actions.partial_bulk_purge_container_registries import (
    PartialBulkPurgeContainerRegistriesAction,
)
from ai.backend.manager.services.container_registry.actions.scoped_search_container_registries import (
    ScopedSearchContainerRegistriesAction,
)
from ai.backend.manager.services.container_registry.actions.search_container_registries import (
    SearchContainerRegistriesAction,
)
from ai.backend.manager.services.container_registry.actions.set_container_registry_global import (
    SetContainerRegistryGlobalAction,
)
from ai.backend.manager.services.container_registry.actions.update_container_registry import (
    UpdateContainerRegistryAction,
)
from ai.backend.manager.services.container_registry.processors import ContainerRegistryProcessors
from ai.backend.manager.services.rbac.actions.relation.base import RelationPair
from ai.backend.manager.services.rbac.actions.relation.create import CreateRelationAction
from ai.backend.manager.services.rbac.actions.relation.purge import PurgeRelationAction
from ai.backend.manager.services.rbac.processors import RbacProcessors
from ai.backend.manager.types import OptionalState, TriState

# The `extra` keys that hold a secret: the ECR keys, also under the names of the example fixture,
# and the Harbor webhook auth header. Add a new secret key here, or every reader receives it.
_SECRET_EXTRA_KEYS: Final[frozenset[str]] = frozenset({
    "access_key",
    "secret_access_key",
    "access_token",
    "secret_access_token",
    "webhook_auth_header",
})


def _pagination_spec() -> PaginationSpec:
    """How a page of registries is cut, in either mode. The order runs by id."""
    return PaginationSpec(
        forward_order=ContainerRegistrySearchableFields.own.id.order.apply(ascending=False),
        cursor_column=ContainerRegistryRow.id,
    )


class ContainerRegistryAdapter(BaseAdapter):
    """Adapter for container registry domain operations."""

    _container_registry: ContainerRegistryProcessors
    _rbac: RbacProcessors

    def __init__(
        self,
        container_registry: ContainerRegistryProcessors,
        rbac: RbacProcessors,
    ) -> None:
        self._container_registry = container_registry
        self._rbac = rbac

    async def admin_search(
        self,
        input: AdminSearchContainerRegistriesInput,
    ) -> AdminSearchContainerRegistriesPayload:
        """Search container registries (admin, no scope) with filters, orders, and pagination.

        Args:
            input: Pydantic DTO with filter, order, and pagination parameters.

        Returns:
            Pydantic payload with items and pagination info.
        """
        querier = self.build_querier(input)

        action_result = await self._container_registry.search_container_registries.run(
            SearchContainerRegistriesAction(
                searcher=GlobalSearcher(
                    used_by=(),
                    searcher=ContainerRegistrySearcher(
                        pagination=querier.pagination,
                        conditions=querier.conditions,
                        orders=querier.orders,
                    ),
                )
            )
        )

        return AdminSearchContainerRegistriesPayload(
            items=[self._data_to_dto(item) for item in action_result.items],
            total_count=action_result.total_count,
            has_next_page=action_result.has_next_page,
            has_previous_page=action_result.has_previous_page,
        )

    async def scoped_search(
        self, input: ScopedSearchContainerRegistriesInput
    ) -> ScopedSearchContainerRegistriesPayload:
        """Search the container registries the named domains and projects are related to,
        combined with OR."""
        querier = self._build_querier(
            conditions=self._convert_filter(input.filter) if input.filter else [],
            orders=self._convert_orders(input.order) if input.order else [],
            pagination_spec=_pagination_spec(),
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )
        action_result = await self._container_registry.scoped_search_container_registries.run(
            ScopedSearchContainerRegistriesAction(
                searcher=ScopedSearcher(
                    scopes=[
                        *(
                            DomainContainerRegistryTarget(DomainID(entry.value))
                            for entry in input.scope.domain or ()
                        ),
                        *(
                            ProjectContainerRegistryTarget(ProjectID(entry.value))
                            for entry in input.scope.project or ()
                        ),
                    ],
                    used_by=(),
                    searcher=ContainerRegistrySearcher(
                        pagination=querier.pagination,
                        conditions=querier.conditions,
                        orders=querier.orders,
                    ),
                )
            )
        )
        return ScopedSearchContainerRegistriesPayload(
            items=[self._data_to_dto(item) for item in action_result.items],
            total_count=action_result.total_count,
            has_next_page=action_result.has_next_page,
            has_previous_page=action_result.has_previous_page,
        )

    async def admin_create(
        self,
        input: CreateContainerRegistryInput,
    ) -> CreateContainerRegistryPayload:
        """Create a new container registry (superadmin only)."""
        creator = ContainerRegistryCreator(
            url=input.url,
            type=input.type,
            registry_name=input.registry_name,
            is_global=input.is_global,
            project=input.project,
            username=input.username,
            password=input.password,
            ssl_verify=input.ssl_verify,
            extra=input.extra,
        )
        result = await self._container_registry.create_container_registry.run(
            CreateContainerRegistryAction(creator=creator)
        )
        if input.allowed_groups is not None:
            await self.apply_allowed_groups(
                ContainerRegistryID(result.data.id),
                AllowedGroupsModel(
                    add=input.allowed_groups.add,
                    remove=input.allowed_groups.remove,
                ),
            )
        return CreateContainerRegistryPayload(registry=self._data_to_dto(result.data))

    async def admin_update(
        self,
        input: UpdateContainerRegistryInput,
    ) -> UpdateContainerRegistryPayload:
        """Update an existing container registry (superadmin only)."""
        if input.allowed_groups is not None:
            await self.apply_allowed_groups(
                ContainerRegistryID(input.id),
                AllowedGroupsModel(
                    add=input.allowed_groups.add,
                    remove=input.allowed_groups.remove,
                ),
            )
        updater = ContainerRegistryUpdater(
            registry_id=ContainerRegistryID(input.id),
            url=(OptionalState.update(input.url) if input.url is not None else OptionalState.nop()),
            type=(
                OptionalState.update(input.type) if input.type is not None else OptionalState.nop()
            ),
            registry_name=(
                OptionalState.update(input.registry_name)
                if input.registry_name is not None
                else OptionalState.nop()
            ),
            project=(
                TriState.update(input.project) if input.project is not None else TriState.nop()
            ),
            username=(
                TriState.update(input.username) if input.username is not None else TriState.nop()
            ),
            password=(
                TriState.update(input.password) if input.password is not None else TriState.nop()
            ),
            ssl_verify=(
                TriState.update(input.ssl_verify)
                if input.ssl_verify is not None
                else TriState.nop()
            ),
            extra=(TriState.update(input.extra) if input.extra is not None else TriState.nop()),
        )
        result = await self._container_registry.update_container_registry.run(
            UpdateContainerRegistryAction(updater=updater)
        )
        data = result.data
        if input.is_global is not None:
            data = await self.apply_global(ContainerRegistryID(input.id), input.is_global)
        return UpdateContainerRegistryPayload(registry=self._data_to_dto(data))

    async def apply_global(
        self, registry_id: ContainerRegistryID, is_global: bool | None
    ) -> ContainerRegistryData:
        """Put the registry in the `public` scope or take it out, as its own run: that
        changes who reads it, which a settings update does not.

        ``None`` is the caller naming no value, which means global, as it does on create.
        """
        result = await self._container_registry.set_container_registry_global.run(
            SetContainerRegistryGlobalAction(
                registry_id=registry_id, is_global=True if is_global is None else is_global
            )
        )
        return result.data

    async def apply_allowed_groups(
        self,
        registry_id: ContainerRegistryID,
        allowed_groups: AllowedGroupsModel,
    ) -> None:
        """Link the registry to the projects named to add and unlink it from the ones
        named to remove.

        One run per direction, carrying every pair it names: the permission is asked of
        the registry and of every project, and a project already allowed is left as it
        stands. Removing where no named project was linked raises, as it did while the
        repository wrote these rows beside the update.
        """
        if allowed_groups.add:
            await self._rbac.create_relation.run(
                CreateRelationAction(
                    pairs=[
                        RelationPair(scope=ProjectID(uuid.UUID(raw)), target=registry_id)
                        for raw in allowed_groups.add
                    ],
                    creator=ContainerRegistryProjectCreator(),
                )
            )
        if not allowed_groups.remove:
            return
        result = await self._rbac.purge_relation.run(
            PurgeRelationAction(
                pairs=[
                    RelationPair(scope=ProjectID(uuid.UUID(raw)), target=registry_id)
                    for raw in allowed_groups.remove
                ],
                purger=ContainerRegistryProjectPurger(),
            )
        )
        if not any(unlink.unlinked for unlink in result.results):
            raise ContainerRegistryGroupsAssociationNotFound(
                f"Tried to remove non-existing associations for registry_id: {registry_id}, "
                f"group_ids: {allowed_groups.remove}"
            )

    async def link_project_as_default(
        self, project_id: ProjectID, registry_id: ContainerRegistryID
    ) -> None:
        """Link the registry to a project without a default registry, as its default.
        The permission is asked of both. A pair already linked keeps its row, so it is
        refused rather than left without the default."""
        result = await self._rbac.create_relation.run(
            CreateRelationAction(
                pairs=[RelationPair(scope=project_id, target=registry_id)],
                creator=ContainerRegistryProjectCreator(is_default=True),
            )
        )
        if not result.results[0].linked:
            raise ProjectDefaultContainerRegistryConflict(
                f"Project {project_id} is already allowed on container registry {registry_id}"
            )

    async def admin_purge(self, registry_id: ContainerRegistryID) -> PurgeContainerRegistryPayload:
        """Purge a container registry (superadmin only)."""
        await self._container_registry.delete_container_registry.run(
            DeleteContainerRegistryAction(purger=ContainerRegistryPurger(registry_id=registry_id))
        )
        return PurgeContainerRegistryPayload(id=registry_id, entity_id=registry_id)

    async def admin_partial_bulk_purge(
        self, input: PartialBulkPurgeContainerRegistriesInput
    ) -> PartialBulkPayload[ContainerRegistryNode]:
        """Purge several container registries (superadmin only), answering for each one."""
        result = await self._container_registry.partial_bulk_purge_container_registries.run(
            PartialBulkPurgeContainerRegistriesAction(
                ids=[ContainerRegistryID(registry_id) for registry_id in input.ids]
            )
        )
        return self._to_partial_bulk_payload(result)

    def _to_partial_bulk_payload(
        self, result: PartialBulkResult[ContainerRegistryData]
    ) -> PartialBulkPayload[ContainerRegistryNode]:
        return PartialBulkPayload[ContainerRegistryNode](
            successes=[
                self._data_to_dto(item.value) for item in result.items if item.value is not None
            ],
            failed=[
                PartialBulkFailure(id=item.entity_id, message=str(item.error))
                for item in result.items
                if item.error is not None
            ],
        )

    def build_querier(self, input: AdminSearchContainerRegistriesInput) -> BatchQuerier:
        """Build a BatchQuerier from the search input DTO.

        Both pagination modes the request type carries are read here. Reading only
        the offset pair dropped a caller's cursor without saying so.
        """
        conditions = self._convert_filter(input.filter) if input.filter else []
        orders = self._convert_orders(input.order) if input.order else []

        return self._build_querier(
            conditions=conditions,
            orders=orders,
            pagination_spec=_pagination_spec(),
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )

    def _convert_filter(self, filter: ContainerRegistryFilter) -> list[QueryCondition]:
        fields = ContainerRegistrySearchableFields.own
        conditions: list[QueryCondition] = [
            *self.apply_string_filter(filter.registry_name, fields.registry_name.filter),
            *self.apply_uuid_filter(filter.entity_id, fields.id.filter),
        ]
        if filter.type is not None:
            conditions.extend(self._convert_type_filter(filter.type))
        if filter.is_global is not None:
            conditions.append(fields.is_global.filter.equals(filter.is_global))
        if filter.AND:
            for sub_filter in filter.AND:
                conditions.extend(self._convert_filter(sub_filter))
        if filter.OR:
            or_conditions: list[QueryCondition] = []
            for sub_filter in filter.OR:
                sub_conditions = self._convert_filter(sub_filter)
                if sub_conditions:
                    or_conditions.append(combine_conditions_and(sub_conditions))
            if or_conditions:
                conditions.append(combine_conditions_or(or_conditions))
        if filter.NOT:
            for sub_filter in filter.NOT:
                sub_conditions = self._convert_filter(sub_filter)
                if sub_conditions:
                    conditions.append(negate_conditions(sub_conditions))
        return conditions

    @staticmethod
    def _convert_type_filter(tf: ContainerRegistryTypeFilter) -> list[QueryCondition]:
        conditions = ContainerRegistrySearchableFields.own.type.filter
        result: list[QueryCondition] = []
        if tf.equals is not None:
            result.append(conditions.equals(tf.equals))
        if tf.in_ is not None:
            result.append(conditions.in_(tf.in_))
        if tf.not_equals is not None:
            result.append(conditions.not_equals(tf.not_equals))
        if tf.not_in is not None:
            result.append(conditions.not_in(tf.not_in))
        return result

    @staticmethod
    def _convert_orders(order: list[ContainerRegistryOrder]) -> list[QueryOrder]:
        fields = ContainerRegistrySearchableFields.own
        columns = {
            ContainerRegistryOrderField.REGISTRY_NAME: fields.registry_name.order,
            ContainerRegistryOrderField.URL: fields.url.order,
            ContainerRegistryOrderField.TYPE: fields.type.order,
            ContainerRegistryOrderField.IS_GLOBAL: fields.is_global.order,
        }
        return [columns[o.field].apply(ascending=o.direction != OrderDirection.DESC) for o in order]

    async def batch_load_by_ids(
        self, ids: Sequence[ContainerRegistryID]
    ) -> list[ContainerRegistryNode | Exception | None]:
        """Batch load container registries by IDs for DataLoader use, checked per registry."""
        if not ids:
            return []
        result = await self._container_registry.bulk_get.run(
            BulkGetContainerRegistriesAction(ids=list(ids))
        )
        return [
            self._data_to_dto(item.value)
            if item.value is not None
            else self.batch_load_failure(item.error)
            for item in result.items
        ]

    @classmethod
    def _data_to_dto(cls, data: ContainerRegistryData) -> ContainerRegistryNode:
        """Convert data layer type to Pydantic DTO; only a superadmin gets `extra` as stored."""
        user = current_user()
        return ContainerRegistryNode(
            id=data.id,
            entity_id=data.entity_id(),
            url=data.url,
            registry_name=data.registry_name,
            type=data.type,
            project=data.project,
            username=data.username,
            ssl_verify=data.ssl_verify,
            is_global=data.is_global,
            extra=(
                data.extra
                if user is not None and user.is_superadmin
                else cls._with_extra_secrets_masked(data.extra)
            ),
        )

    @staticmethod
    def _with_extra_secrets_masked(extra: dict[str, Any] | None) -> dict[str, Any] | None:
        """Mask the values of the `extra` keys that hold a secret."""
        if extra is None:
            return None
        return {
            key: (
                SECRET_KEY_PLACEHOLDER if key in _SECRET_EXTRA_KEYS and value is not None else value
            )
            for key, value in extra.items()
        }

    async def lookup_by_name_and_registry_project(
        self,
        registry_name: ContainerRegistryName,
        registry_project_name: ContainerRegistryProjectName | None,
    ) -> ContainerRegistryID:
        result = await self._container_registry.lookup_by_name_and_registry_project.run(
            LookupContainerRegistryAction(registry_name, registry_project_name)
        )
        return result.entity_id()
