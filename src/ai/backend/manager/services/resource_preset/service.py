import logging
from collections.abc import Mapping
from typing import Any

from ai.backend.common.exception import InvalidAPIParameters
from ai.backend.common.types import (
    LegacyResourceSlotState as ResourceSlotState,  # ty: ignore[deprecated]
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.models.resource_preset.updaters import (
    ResourcePresetResourceGroupUpdater,
)
from ai.backend.manager.repositories.resource_preset.repository import ResourcePresetRepository
from ai.backend.manager.services.resource_preset.actions.check_presets import (
    CheckResourcePresetsAction,
    CheckResourcePresetsActionResult,
)
from ai.backend.manager.services.resource_preset.actions.create_preset import (
    CreateResourcePresetAction,
    CreateResourcePresetActionResult,
)
from ai.backend.manager.services.resource_preset.actions.delete_preset import (
    DeleteResourcePresetAction,
    DeleteResourcePresetActionResult,
)
from ai.backend.manager.services.resource_preset.actions.list_presets import (
    ListResourcePresetsAction,
    ListResourcePresetsResult,
)
from ai.backend.manager.services.resource_preset.actions.set_preset_resource_group import (
    SetResourcePresetResourceGroupAction,
    SetResourcePresetResourceGroupActionResult,
)
from ai.backend.manager.services.resource_preset.actions.update_preset import (
    UpdateResourcePresetAction,
    UpdateResourcePresetActionResult,
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class ResourcePresetService:
    _resource_preset_repository: ResourcePresetRepository

    def __init__(
        self,
        resource_preset_repository: ResourcePresetRepository,
    ) -> None:
        self._resource_preset_repository = resource_preset_repository

    async def create_preset(
        self, action: CreateResourcePresetAction
    ) -> CreateResourcePresetActionResult:
        creator = action.creator
        if not creator.resource_slots.has_intrinsic_slots():
            raise InvalidAPIParameters("ResourceSlot must have all intrinsic resource slots.")

        preset_data = await self._resource_preset_repository.create_preset_validated(creator)
        return CreateResourcePresetActionResult(resource_preset=preset_data)

    async def update_preset(
        self, action: UpdateResourcePresetAction
    ) -> UpdateResourcePresetActionResult:
        if resource_slots := action.updater.resource_slots.optional_value():
            if not resource_slots.has_intrinsic_slots():
                raise InvalidAPIParameters("ResourceSlot must have all intrinsic resource slots.")

        preset_data = await self._resource_preset_repository.modify_preset_validated(action.updater)
        return UpdateResourcePresetActionResult(resource_preset=preset_data)

    async def set_preset_resource_group(
        self, action: SetResourcePresetResourceGroupAction
    ) -> SetResourcePresetResourceGroupActionResult:
        preset_data = await self._resource_preset_repository.set_preset_resource_group(
            ResourcePresetResourceGroupUpdater(
                preset_id=action.preset_id, resource_group_name=action.resource_group_name
            )
        )
        return SetResourcePresetResourceGroupActionResult(resource_preset=preset_data)

    async def delete_preset(
        self, action: DeleteResourcePresetAction
    ) -> DeleteResourcePresetActionResult:
        preset_data = await self._resource_preset_repository.delete_preset_validated(
            action.preset_id
        )
        return DeleteResourcePresetActionResult(resource_preset=preset_data)

    async def list_presets(self, action: ListResourcePresetsAction) -> ListResourcePresetsResult:
        preset_data_list = await self._resource_preset_repository.list_presets(
            action.resource_group
        )
        known_slot_types = await self._resource_preset_repository.known_slot_types()

        presets = []
        for preset_data in preset_data_list:
            preset_slots = preset_data.resource_slots.normalize_slots_by_known_slots(
                known_slot_types, ignore_unknown=True
            )
            presets.append({
                "id": str(preset_data.id),
                "name": preset_data.name,
                "shared_memory": str(preset_data.shared_memory)
                if preset_data.shared_memory
                else None,
                "resource_slots": preset_slots.to_json(),
            })

        return ListResourcePresetsResult(presets=presets)

    async def check_presets(
        self, action: CheckResourcePresetsAction
    ) -> CheckResourcePresetsActionResult:
        result = await self._resource_preset_repository.check_presets(
            user_id=action.user_id,
            project_id=action.project_id,
            resource_group=action.resource_group,
            is_superadmin=action.is_superadmin,
        )

        known_slot_types = await self._resource_preset_repository.known_slot_types()

        # Convert repository result to action result
        # Process presets to JSON format
        presets: list[Mapping[str, Any]] = []
        for preset_data in result.presets:
            preset_slots = preset_data.preset.resource_slots.normalize_slots_by_known_slots(
                known_slot_types, ignore_unknown=True
            )
            presets.append({
                "id": str(preset_data.preset.id),
                "name": preset_data.preset.name,
                "resource_slots": preset_slots.to_json(),
                "shared_memory": (
                    str(preset_data.preset.shared_memory)
                    if preset_data.preset.shared_memory is not None
                    else None
                ),
                "allocatable": preset_data.allocatable,
            })

        # Convert per scaling group data to appropriate format
        per_sgroup_dict = {}
        for sgname, sg_data in result.resource_groups.items():
            per_sgroup_dict[sgname] = {
                ResourceSlotState.OCCUPIED: sg_data.using,  # ty: ignore[deprecated]
                ResourceSlotState.AVAILABLE: sg_data.remaining,  # ty: ignore[deprecated]
            }

        return CheckResourcePresetsActionResult(
            presets=presets,
            keypair_limits=result.keypair_limits,
            keypair_using=result.keypair_using,
            keypair_remaining=result.keypair_remaining,
            group_limits=result.group_limits,
            group_using=result.group_using,
            group_remaining=result.group_remaining,
            resource_group_remaining=result.resource_group_remaining,
            resource_groups=per_sgroup_dict,
        )
