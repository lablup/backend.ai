import uuid
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from typing import Any, override

from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.types import EntityIdentifier
from ai.backend.common.types import (
    LegacyResourceSlotState as ResourceSlotState,
)
from ai.backend.common.types import SlotQuantity
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.actions.v2.scope.result import BaseScopeActionResult
from ai.backend.manager.services.resource_preset.actions.scope_base import (
    ResourcePresetScopeAction,
)


@dataclass
class CheckResourcePresetsAction(ResourcePresetScopeAction):
    """List the presets the named scopes offer, against the caller's own limits.

    The project is `group` (a name in `domain_name`) or `project_id` (any domain), exactly one.
    The user occupancy is the caller's own; the group and domain are the project's.
    A superadmin needs no membership in the project.
    """

    domain_name: str
    user_id: uuid.UUID
    group: str | None
    project_id: ProjectID | None
    resource_group: str | None
    is_superadmin: bool = False

    @override
    @classmethod
    def action_name(cls) -> str:
        return "check_resource_presets"

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.SEARCH


@dataclass
class CheckResourcePresetsActionResult(BaseScopeActionResult):
    presets: list[Mapping[str, Any]]
    keypair_limits: list[SlotQuantity]
    keypair_using: list[SlotQuantity]
    keypair_remaining: list[SlotQuantity]
    group_limits: list[SlotQuantity]
    group_using: list[SlotQuantity]
    group_remaining: list[SlotQuantity]
    resource_group_remaining: list[SlotQuantity]
    resource_groups: Mapping[str, Mapping[ResourceSlotState, list[SlotQuantity]]]

    # TODO: Should return preset row ids after changing to batching.

    @override
    def entity_ids(self) -> Sequence[EntityIdentifier]:
        return ()
