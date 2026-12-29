from __future__ import annotations

from collections.abc import Sequence
from typing import Any, assert_never
from uuid import UUID

from ai.backend.common.config import (
    ModelHealthCheck,
    ModelMetadata,
    PresetModelConfig,
    PresetModelDefinition,
    PresetModelDefinitionDraft,
    PresetModelServiceConfig,
    PreStartAction,
)
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_preset import DeploymentPresetID
from ai.backend.common.data.entity.model_card import ModelCardID
from ai.backend.common.data.model_deployment.types import DeploymentStrategy
from ai.backend.common.dto.manager.v2.common import (
    PartialBulkFailure,
    PartialBulkPayload,
)
from ai.backend.common.dto.manager.v2.deployment.request import DeploymentStrategyInput
from ai.backend.common.dto.manager.v2.deployment.types import (
    ModelHealthCheckInfoDTO,
    ModelMetadataInfoDTO,
    PreStartActionInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment_revision_preset.request import (
    CreateDeploymentRevisionPresetInput,
    DeploymentRevisionPresetFilter,
    DeploymentRevisionPresetOrder,
    PartialBulkPurgeDeploymentRevisionPresetsInput,
    PartialBulkUpdateDeploymentRevisionPresetsInput,
    SearchDeploymentRevisionPresetsInput,
    UpdateDeploymentRevisionPresetInput,
    UpdatePresetModelDefinitionInput,
)
from ai.backend.common.dto.manager.v2.deployment_revision_preset.response import (
    CreateDeploymentRevisionPresetPayload,
    DeleteDeploymentRevisionPresetPayload,
    DeploymentRevisionPresetNode,
    EnvironEntryInfo,
    PresetClusterSpec,
    PresetDeploymentDefaults,
    PresetExecutionSpec,
    PresetResourceAllocation,
    PresetValueInfo,
    ResourceOptsEntryInfo,
    SearchDeploymentRevisionPresetsPayload,
    UpdateDeploymentRevisionPresetPayload,
)
from ai.backend.common.dto.manager.v2.deployment_revision_preset.types import (
    DeploymentRevisionPresetOrderField,
    DeploymentRevisionPresetUsage,
    PresetModelConfigInfoDTO,
    PresetModelDefinitionInfoDTO,
    PresetModelServiceConfigInfoDTO,
)
from ai.backend.common.dto.manager.v2.resource_slot.request import (
    AllocatedResourceSlotFilter,
    AllocatedResourceSlotOrder,
    SearchAllocatedResourceSlotsInput,
)
from ai.backend.common.dto.manager.v2.resource_slot.response import (
    AllocatedResourceSlotNode,
    SearchAllocatedResourceSlotsPayload,
)
from ai.backend.common.dto.manager.v2.resource_slot.types import (
    AllocatedResourceSlotOrderField,
    OrderDirection,
)
from ai.backend.common.exception import BackendAIError
from ai.backend.common.model_service_start_command_compat import to_legacy_start_command
from ai.backend.common.tristate.unset import Unset
from ai.backend.manager.actions.v2.bulk.result import PartialBulkResult
from ai.backend.manager.api.adapter_options.pagination.pagination import PaginationSpec
from ai.backend.manager.api.adapters.base import BaseAdapter
from ai.backend.manager.data.deployment_revision_preset.types import (
    DeploymentRevisionPresetData,
    ResourceSlotEntryData,
)
from ai.backend.manager.models.base import ResourceOptsEntry
from ai.backend.manager.models.clauses import QueryCondition, QueryOrder
from ai.backend.manager.models.condition_utils import (
    combine_conditions_and,
    combine_conditions_or,
    negate_conditions,
)
from ai.backend.manager.models.deployment_revision_preset.creators import (
    DeploymentPresetCreator,
    PresetResourceSlotCreator,
)
from ai.backend.manager.models.deployment_revision_preset.row import DeploymentRevisionPresetRow
from ai.backend.manager.models.deployment_revision_preset.scopes import (
    PublicDeploymentPresetTarget,
)
from ai.backend.manager.models.deployment_revision_preset.searchable_fields import (
    DeploymentPresetSearchableFields,
)
from ai.backend.manager.models.deployment_revision_preset.searchers import (
    DeploymentPresetSearcher,
    PresetResourceSlotSearcher,
)
from ai.backend.manager.models.deployment_revision_preset.updaters import DeploymentPresetUpdater
from ai.backend.manager.models.resource_slot.row import PresetResourceSlotRow
from ai.backend.manager.models.resource_slot.searchable_fields import (
    PresetResourceSlotSearchableFields,
    ResourceSlotTypeSearchableFields,
)
from ai.backend.manager.models.runtime_variant_preset.types import (
    RuntimeVariantPresetValueEntry,
)
from ai.backend.manager.models.specs.search.usage import UsedBy
from ai.backend.manager.models.specs.searcher import ScopedSearcher
from ai.backend.manager.services.deployment_revision_preset.actions.bulk_get import (
    BulkGetDeploymentPresetsAction,
)
from ai.backend.manager.services.deployment_revision_preset.actions.create import (
    CreateDeploymentPresetAction,
)
from ai.backend.manager.services.deployment_revision_preset.actions.get import (
    GetDeploymentPresetAction,
)
from ai.backend.manager.services.deployment_revision_preset.actions.partial_bulk_purge import (
    PartialBulkPurgeDeploymentPresetsAction,
)
from ai.backend.manager.services.deployment_revision_preset.actions.partial_bulk_update import (
    PartialBulkUpdateDeploymentPresetsAction,
)
from ai.backend.manager.services.deployment_revision_preset.actions.purge import (
    PurgeDeploymentPresetAction,
)
from ai.backend.manager.services.deployment_revision_preset.actions.scoped_search import (
    ScopedSearchDeploymentPresetsAction,
)
from ai.backend.manager.services.deployment_revision_preset.actions.search_resource_slots import (
    SearchPresetResourceSlotsAction,
)
from ai.backend.manager.services.deployment_revision_preset.actions.update import (
    UpdateDeploymentPresetAction,
)
from ai.backend.manager.services.deployment_revision_preset.processors import (
    DeploymentPresetProcessors,
)
from ai.backend.manager.types import OptionalState, TriState


def _preset_pagination_spec() -> PaginationSpec:
    return PaginationSpec(
        forward_order=DeploymentPresetSearchableFields.own.created_at.order.apply(ascending=False),
        cursor_column=DeploymentRevisionPresetRow.id,
    )


def _preset_resource_slot_pagination_spec() -> PaginationSpec:
    return PaginationSpec(
        forward_order=ResourceSlotTypeSearchableFields.own.rank.order.apply(ascending=True),
        cursor_column=PresetResourceSlotRow.id,
    )


def _pre_start_action_to_dto(action: PreStartAction) -> PreStartActionInfoDTO:
    return PreStartActionInfoDTO(action=action.action, args=action.args)


def _model_health_check_to_dto(check: ModelHealthCheck) -> ModelHealthCheckInfoDTO:
    return ModelHealthCheckInfoDTO(
        enable=check.enable,
        interval=check.interval,
        path=check.path,
        max_retries=check.max_retries,
        max_wait_time=check.max_wait_time,
        expected_status_code=check.expected_status_code,
        initial_delay=check.initial_delay,
    )


def _model_service_config_to_dto(
    service: PresetModelServiceConfig,
) -> PresetModelServiceConfigInfoDTO:
    return PresetModelServiceConfigInfoDTO(
        pre_start_actions=[_pre_start_action_to_dto(a) for a in (service.pre_start_actions or [])],
        command=service.start_command,
        start_command=to_legacy_start_command(service.start_command),
        shell=service.shell,
        port=service.port,
        health_check=(
            # Resolve fills the strict defaults so the response shows effective values.
            _model_health_check_to_dto(service.health_check.to_resolved())
            if service.health_check is not None
            else None
        ),
    )


def _model_metadata_to_dto(metadata: ModelMetadata) -> ModelMetadataInfoDTO:
    return ModelMetadataInfoDTO(
        author=metadata.author,
        title=metadata.title,
        version=metadata.version,
        created=metadata.created,
        last_modified=metadata.last_modified,
        description=metadata.description,
        task=metadata.task,
        category=metadata.category,
        architecture=metadata.architecture,
        framework=metadata.framework,
        label=metadata.label,
        license=metadata.license,
        min_resource=metadata.min_resource,
    )


def _model_config_to_dto(config: PresetModelConfig) -> PresetModelConfigInfoDTO:
    return PresetModelConfigInfoDTO(
        name=config.name,
        model_path=config.model_path,
        service=(
            _model_service_config_to_dto(config.service) if config.service is not None else None
        ),
        metadata=(_model_metadata_to_dto(config.metadata) if config.metadata is not None else None),
    )


def _model_definition_to_dto(
    definition: PresetModelDefinition | None,
) -> PresetModelDefinitionInfoDTO | None:
    if definition is None:
        return None
    return PresetModelDefinitionInfoDTO(
        models=[_model_config_to_dto(m) for m in definition.models],
    )


class DeploymentRevisionPresetAdapter(BaseAdapter):
    _deployment_revision_preset: DeploymentPresetProcessors

    def __init__(self, deployment_revision_preset: DeploymentPresetProcessors) -> None:
        self._deployment_revision_preset = deployment_revision_preset

    async def search(
        self,
        input: SearchDeploymentRevisionPresetsInput,
    ) -> SearchDeploymentRevisionPresetsPayload:
        return await self._search_in_public(input, self._usage(input.usage))

    async def available_presets(
        self,
        model_card_id: ModelCardID,
        input: SearchDeploymentRevisionPresetsInput,
    ) -> SearchDeploymentRevisionPresetsPayload:
        """The presets meeting every minimum the card requires.

        The card narrows the search as a use, so the caller has to be able to read it.
        """
        return await self._search_in_public(
            input,
            [
                *self._usage(input.usage),
                DeploymentPresetSearchableFields.linked.usage.model_cards.used_by(model_card_id),
            ],
        )

    async def _search_in_public(
        self,
        input: SearchDeploymentRevisionPresetsInput,
        used_by: list[UsedBy],
    ) -> SearchDeploymentRevisionPresetsPayload:
        conditions = self._convert_filter(input.filter) if input.filter else []
        orders = self._convert_orders(input.order) if input.order else []
        searcher = self._build_searcher(
            DeploymentPresetSearcher,
            conditions=conditions,
            orders=orders,
            pagination_spec=_preset_pagination_spec(),
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )
        result = await self._deployment_revision_preset.scoped_search.run(
            ScopedSearchDeploymentPresetsAction(
                searcher=ScopedSearcher(
                    scopes=[PublicDeploymentPresetTarget()],
                    used_by=used_by,
                    searcher=searcher,
                )
            )
        )
        return SearchDeploymentRevisionPresetsPayload(
            items=[self._data_to_node(d) for d in result.items],
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def batch_load_by_ids(
        self, preset_ids: Sequence[DeploymentPresetID]
    ) -> list[DeploymentRevisionPresetNode | Exception | None]:
        """Batch load presets by their IDs for DataLoader use, checked per preset."""
        if not preset_ids:
            return []
        result = await self._deployment_revision_preset.bulk_get.run(
            BulkGetDeploymentPresetsAction(ids=list(preset_ids))
        )
        return [
            self._data_to_node(item.value)
            if item.value is not None
            else self.batch_load_failure(item.error)
            for item in result.items
        ]

    async def get(self, preset_id: UUID) -> DeploymentRevisionPresetNode:
        result = await self._deployment_revision_preset.get.run(
            GetDeploymentPresetAction(preset_id=DeploymentPresetID(preset_id))
        )
        return self._data_to_node(result.data)

    async def create(
        self,
        input: CreateDeploymentRevisionPresetInput,
    ) -> CreateDeploymentRevisionPresetPayload:
        resource_slots = self._convert_resource_slots_input(input.resource_slots)
        slot_creators = [PresetResourceSlotCreator(entry=entry) for entry in resource_slots]
        resource_opts = self._convert_resource_opts_input(input.resource_opts)
        environ = self._convert_environ_input(input.environ)
        preset_values = self._convert_preset_values_input(input.preset_values)
        model_def = (
            input.model_definition.to_model_definition()
            if input.model_definition is not None
            else None
        )
        strategy = input.deployment_strategy.type
        strategy_spec = self._convert_strategy_spec(input.deployment_strategy)

        creator = DeploymentPresetCreator(
            runtime_variant_id=input.runtime_variant_id,
            name=input.name,
            description=input.description,
            image_id=input.image_id,
            model_definition=model_def,
            resource_opts=resource_opts,
            cluster_mode=input.cluster_mode,
            cluster_size=input.cluster_size,
            startup_command=input.startup_command,
            bootstrap_script=input.bootstrap_script,
            environ=environ,
            runtime_variant_preset_values=preset_values,
            open_to_public=input.open_to_public,
            replica_count=input.replica_count,
            revision_history_limit=input.revision_history_limit,
            deployment_strategy=strategy,
            deployment_strategy_spec=strategy_spec,
        )
        result = await self._deployment_revision_preset.create.run(
            CreateDeploymentPresetAction(creator=creator, slot_creators=slot_creators)
        )
        return CreateDeploymentRevisionPresetPayload(preset=self._data_to_node(result.data))

    async def update(
        self,
        input: UpdateDeploymentRevisionPresetInput,
    ) -> UpdateDeploymentRevisionPresetPayload:
        result = await self._deployment_revision_preset.update.run(
            await self._to_update_action(input)
        )
        return UpdateDeploymentRevisionPresetPayload(preset=self._data_to_node(result.data))

    async def purge(self, preset_id: UUID) -> DeleteDeploymentRevisionPresetPayload:
        result = await self._deployment_revision_preset.purge.run(
            PurgeDeploymentPresetAction(preset_id=DeploymentPresetID(preset_id))
        )
        return DeleteDeploymentRevisionPresetPayload(id=result.data.id, entity_id=result.data.id)

    async def partial_bulk_update(
        self, input: PartialBulkUpdateDeploymentRevisionPresetsInput
    ) -> PartialBulkPayload[DeploymentRevisionPresetNode]:
        """Update several presets, answering for each one.

        A preset whose model definition patch cannot read the stored one fails alone.
        """
        updates: list[UpdateDeploymentPresetAction] = []
        failed: list[PartialBulkFailure] = []
        for item in input.items:
            try:
                updates.append(await self._to_update_action(item))
            except BackendAIError as e:
                failed.append(PartialBulkFailure(id=item.id, message=str(e)))
        payload = self._to_partial_bulk_payload(
            await self._deployment_revision_preset.partial_bulk_update.run(
                PartialBulkUpdateDeploymentPresetsAction(updates=updates)
            )
            if updates
            else PartialBulkResult(items=[])
        )
        return PartialBulkPayload[DeploymentRevisionPresetNode](
            successes=payload.successes, failed=[*failed, *payload.failed]
        )

    async def partial_bulk_purge(
        self, input: PartialBulkPurgeDeploymentRevisionPresetsInput
    ) -> PartialBulkPayload[DeploymentRevisionPresetNode]:
        """Purge several presets, answering for each one."""
        result = await self._deployment_revision_preset.partial_bulk_purge.run(
            PartialBulkPurgeDeploymentPresetsAction(
                ids=[DeploymentPresetID(preset_id) for preset_id in input.ids]
            )
        )
        return self._to_partial_bulk_payload(result)

    async def _to_update_action(
        self, input: UpdateDeploymentRevisionPresetInput
    ) -> UpdateDeploymentPresetAction:
        # A model_definition patch merges onto the currently stored preset, so fetch it
        # upfront when it's being patched (unset/None need no current value).
        current: DeploymentRevisionPresetNode | None = None
        if isinstance(input.model_definition, UpdatePresetModelDefinitionInput):
            current = await self.get(input.id)

        slot_creators: list[PresetResourceSlotCreator] | None = None
        if isinstance(input.resource_slots, list):
            resource_slots = self._convert_resource_slots_input(input.resource_slots)
            slot_creators = [PresetResourceSlotCreator(entry=entry) for entry in resource_slots]
        model_def_state: TriState[PresetModelDefinition] = self._convert_model_definition_state(
            input.model_definition,
            current.model_definition if current is not None else None,
        )

        updater = DeploymentPresetUpdater(
            preset_id=DeploymentPresetID(input.id),
            runtime_variant=OptionalState.from_unset(input.runtime_variant_id),
            name=OptionalState.from_unset(input.name),
            description=TriState.from_unset(input.description),
            rank=OptionalState.from_unset(input.rank),
            image_id=TriState.from_unset(input.image_id),
            model_definition=model_def_state,
            resource_opts=OptionalState.from_unset(input.resource_opts).map(
                self._convert_resource_opts_input
            ),
            cluster_mode=OptionalState.from_unset(input.cluster_mode),
            cluster_size=OptionalState.from_unset(input.cluster_size),
            startup_command=TriState.from_unset(input.startup_command),
            bootstrap_script=TriState.from_unset(input.bootstrap_script),
            environ=OptionalState.from_unset(input.environ).map(self._convert_environ_input),
            runtime_variant_preset_values=OptionalState.from_unset(input.preset_values).map(
                self._convert_preset_values_input
            ),
            open_to_public=TriState.from_unset(input.open_to_public),
            replica_count=TriState.from_unset(input.replica_count),
            revision_history_limit=TriState.from_unset(input.revision_history_limit),
            deployment_strategy=OptionalState.from_unset(input.deployment_strategy).map(
                lambda si: si.type
            ),
            deployment_strategy_spec=OptionalState.from_unset(input.deployment_strategy).map(
                self._convert_strategy_spec
            ),
        )
        return UpdateDeploymentPresetAction(updater=updater, slot_creators=slot_creators)

    def _to_partial_bulk_payload(
        self, result: PartialBulkResult[DeploymentRevisionPresetData]
    ) -> PartialBulkPayload[DeploymentRevisionPresetNode]:
        return PartialBulkPayload[DeploymentRevisionPresetNode](
            successes=[
                self._data_to_node(item.value) for item in result.items if item.value is not None
            ],
            failed=[
                PartialBulkFailure(id=item.entity_id, message=str(item.error))
                for item in result.items
                if item.error is not None
            ],
        )

    async def search_resource_slots(
        self,
        preset_id: UUID,
        input: SearchAllocatedResourceSlotsInput,
    ) -> SearchAllocatedResourceSlotsPayload:
        """Search resource slots allocated to a deployment revision preset."""
        searcher = self._build_preset_resource_slot_searcher(input)
        action_result = await self._deployment_revision_preset.search_resource_slots.run(
            SearchPresetResourceSlotsAction(
                preset_ids=[DeploymentPresetID(preset_id)],
                searcher=searcher,
            )
        )
        return SearchAllocatedResourceSlotsPayload(
            items=[
                AllocatedResourceSlotNode(slot_name=slot.slot_name, quantity=slot.quantity)
                for slot in action_result.items
            ],
            total_count=action_result.total_count,
            has_next_page=action_result.has_next_page,
            has_previous_page=action_result.has_previous_page,
        )

    def _build_preset_resource_slot_searcher(
        self,
        input: SearchAllocatedResourceSlotsInput,
    ) -> PresetResourceSlotSearcher:
        conditions: list[QueryCondition] = []
        if input.filter:
            conditions.extend(self._convert_allocated_slot_filter(input.filter))
        orders: list[QueryOrder] = (
            self._convert_allocated_slot_orders(input.order) if input.order else []
        )
        return self._build_searcher(
            PresetResourceSlotSearcher,
            conditions=conditions,
            orders=orders,
            pagination_spec=_preset_resource_slot_pagination_spec(),
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )

    @staticmethod
    def _convert_allocated_slot_orders(
        orders: list[AllocatedResourceSlotOrder],
    ) -> list[QueryOrder]:
        fields = PresetResourceSlotSearchableFields.own
        converted: list[QueryOrder] = []
        for o in orders:
            ascending = o.direction == OrderDirection.ASC
            match o.field:
                case AllocatedResourceSlotOrderField.SLOT_NAME:
                    converted.append(fields.slot_name.order.apply(ascending))
                case AllocatedResourceSlotOrderField.QUANTITY:
                    converted.append(fields.quantity.order.apply(ascending))
                case AllocatedResourceSlotOrderField.RANK:
                    # The searcher joins the slot catalog, so its own rank order applies.
                    converted.append(
                        ResourceSlotTypeSearchableFields.own.rank.order.apply(ascending)
                    )
                case _:
                    assert_never(o.field)
        return converted

    def _convert_allocated_slot_filter(
        self,
        filter_: AllocatedResourceSlotFilter,
    ) -> list[QueryCondition]:
        fields = PresetResourceSlotSearchableFields.own
        conditions = [*self.apply_string_filter(filter_.slot_name, fields.slot_name.filter)]
        if filter_.AND:
            for sub in filter_.AND:
                conditions.extend(self._convert_allocated_slot_filter(sub))
        if filter_.OR:
            or_conds: list[QueryCondition] = []
            for sub in filter_.OR:
                sub_conditions = self._convert_allocated_slot_filter(sub)
                if sub_conditions:
                    or_conds.append(combine_conditions_and(sub_conditions))
            if or_conds:
                conditions.append(combine_conditions_or(or_conds))
        if filter_.NOT:
            for sub in filter_.NOT:
                sub_conditions = self._convert_allocated_slot_filter(sub)
                if sub_conditions:
                    conditions.append(negate_conditions(sub_conditions))
        return conditions

    def _usage(self, usage: DeploymentRevisionPresetUsage | None) -> list[UsedBy]:
        """The uses the request named, each of which the caller must be able to read."""
        if usage is None or usage.used_by is None:
            return []
        linked = DeploymentPresetSearchableFields.linked.usage
        return [
            linked.deployments.used_by(DeploymentID(entity_id))
            for entity_id in usage.used_by.deployment or ()
        ]

    def _convert_filter(self, filter_: DeploymentRevisionPresetFilter) -> list[QueryCondition]:
        fields = DeploymentPresetSearchableFields.own
        conditions: list[QueryCondition] = [
            *self.apply_uuid_filter(filter_.id, fields.id.filter),
            *self.apply_uuid_filter(filter_.entity_id, fields.id.filter),
            *self.apply_uuid_filter(filter_.runtime_variant_id, fields.runtime_variant_id.filter),
            *self.apply_string_filter(filter_.name, fields.name.filter),
            *self.apply_to_many_filter(
                filter_.labels,
                DeploymentPresetSearchableFields.nested.labels.correlation,
                self._convert_entity_label_filter,
            ),
        ]
        if filter_.AND:
            for sub in filter_.AND:
                conditions.extend(self._convert_filter(sub))
        if filter_.OR:
            or_conds: list[QueryCondition] = []
            for sub in filter_.OR:
                sub_conditions = self._convert_filter(sub)
                if sub_conditions:
                    or_conds.append(combine_conditions_and(sub_conditions))
            if or_conds:
                conditions.append(combine_conditions_or(or_conds))
        if filter_.NOT:
            for sub in filter_.NOT:
                sub_conditions = self._convert_filter(sub)
                if sub_conditions:
                    conditions.append(negate_conditions(sub_conditions))
        return conditions

    def _convert_orders(self, orders: list[DeploymentRevisionPresetOrder]) -> list[QueryOrder]:
        fields = DeploymentPresetSearchableFields.own
        result: list[QueryOrder] = []
        for order in orders:
            ascending = order.direction.value == "ASC"
            match order.field:
                case DeploymentRevisionPresetOrderField.NAME:
                    result.append(fields.name.order.apply(ascending))
                case DeploymentRevisionPresetOrderField.RANK:
                    result.append(fields.rank.order.apply(ascending))
                case DeploymentRevisionPresetOrderField.CREATED_AT:
                    result.append(fields.created_at.order.apply(ascending))
        return result

    @staticmethod
    def _convert_resource_slots_input(
        slots: list[Any] | None,
    ) -> list[ResourceSlotEntryData]:
        if not slots:
            return []
        return [
            ResourceSlotEntryData(resource_type=s.resource_type, quantity=s.quantity) for s in slots
        ]

    @staticmethod
    def _convert_environ_input(
        environ: list[Any] | None,
    ) -> dict[str, str]:
        if not environ:
            return {}
        return {e.key: e.value for e in environ}

    @staticmethod
    def _convert_resource_opts_input(
        resource_opts: list[Any] | None,
    ) -> list[ResourceOptsEntry]:
        if not resource_opts:
            return []
        return [ResourceOptsEntry(name=o.name, value=o.value) for o in resource_opts]

    @staticmethod
    def _convert_preset_values_input(
        preset_values: list[Any] | None,
    ) -> list[RuntimeVariantPresetValueEntry]:
        if not preset_values:
            return []
        return [
            RuntimeVariantPresetValueEntry(preset_id=pv.preset_id, value=pv.value)
            for pv in preset_values
        ]

    @staticmethod
    def _convert_model_definition_state(
        value: UpdatePresetModelDefinitionInput | Unset | None,
        current: PresetModelDefinitionInfoDTO | None,
    ) -> TriState[PresetModelDefinition]:
        if isinstance(value, Unset):
            return TriState.nop()
        if value is None:
            return TriState.nullify()
        base_draft = PresetModelDefinitionDraft()
        if current is not None:
            base_draft = PresetModelDefinitionDraft.model_validate(current.model_dump())
        merged = base_draft.merge(value.to_draft()).to_resolved()
        return TriState.update(merged)

    def _convert_strategy_spec(
        self,
        strategy_input: DeploymentStrategyInput,
    ) -> dict[str, Any]:
        """Convert a non-null DeploymentStrategyInput to its strategy_spec dict."""
        match strategy_input.type:
            case DeploymentStrategy.ROLLING:
                rolling = strategy_input.rolling_update
                return rolling.model_dump(mode="json") if rolling is not None else {}
            case DeploymentStrategy.BLUE_GREEN:
                bg = strategy_input.blue_green
                return bg.model_dump(mode="json") if bg is not None else {}

    @staticmethod
    def _data_to_node(
        data: DeploymentRevisionPresetData,
    ) -> DeploymentRevisionPresetNode:
        environ_entries = [EnvironEntryInfo(key=e.key, value=e.value) for e in (data.environ or [])]
        resource_opts_entries = [
            ResourceOptsEntryInfo(name=o.name, value=o.value) for o in (data.resource_opts or [])
        ]
        preset_value_entries = [
            PresetValueInfo(preset_id=pv.preset_id, value=pv.value)
            for pv in (data.runtime_variant_preset_values or [])
        ]
        return DeploymentRevisionPresetNode(
            id=data.id,
            entity_id=data.entity_id(),
            runtime_variant_id=data.runtime_variant_id,
            name=data.name,
            description=data.description,
            rank=data.rank,
            cluster=PresetClusterSpec(
                cluster_mode=data.cluster_mode,
                cluster_size=data.cluster_size,
            ),
            resource=PresetResourceAllocation(
                resource_opts=resource_opts_entries,
            ),
            execution=PresetExecutionSpec(
                image_id=data.image_id,
                startup_command=data.startup_command,
                bootstrap_script=data.bootstrap_script,
                environ=environ_entries,
            ),
            deployment_defaults=PresetDeploymentDefaults(
                open_to_public=data.open_to_public,
                replica_count=data.replica_count,
                revision_history_limit=data.revision_history_limit,
                deployment_strategy=data.deployment_strategy,
                deployment_strategy_spec=data.deployment_strategy_spec,
            ),
            model_definition=_model_definition_to_dto(data.model_definition),
            preset_values=preset_value_entries,
            created_at=data.created_at,
            updated_at=data.updated_at,
        )
