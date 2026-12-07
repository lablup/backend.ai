"""Searcher implementations for the deployment revision preset repository."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any, override

import sqlalchemy as sa

from ai.backend.manager.data.deployment_preset.types import PresetResourceSlotData
from ai.backend.manager.data.deployment_revision_preset.types import DeploymentRevisionPresetData
from ai.backend.manager.models.deployment_revision_preset.row import DeploymentRevisionPresetRow
from ai.backend.manager.models.deployment_revision_preset.searchable_fields import (
    DeploymentPresetSearchableFields,
)
from ai.backend.manager.models.resource_slot.row import (
    PresetResourceSlotRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.models.resource_slot.searchable_fields import (
    PresetResourceSlotSearchableFields,
)
from ai.backend.manager.models.specs.searcher import Searcher

__all__ = (
    "DeploymentPresetSearcher",
    "PresetResourceSlotSearcher",
)


@dataclass
class DeploymentPresetSearcher(Searcher[DeploymentRevisionPresetRow, DeploymentRevisionPresetData]):
    @override
    def build_select(self) -> sa.sql.Select[Any]:
        return sa.select(DeploymentRevisionPresetRow)

    @override
    def to_data(self, row: DeploymentRevisionPresetRow) -> DeploymentRevisionPresetData:
        return DeploymentPresetSearchableFields.own.to_data(row)


@dataclass
class PresetResourceSlotSearcher(Searcher[PresetResourceSlotRow, PresetResourceSlotData]):
    """Slot rows in the slot catalog's own rank order.

    The order is built in rather than left to the caller: a slot list shown in any
    other order would disagree with every other place slots appear. Which preset's
    rows these are is the operation scope's to say.
    """

    @override
    def build_select(self) -> sa.sql.Select[Any]:
        return (
            sa
            .select(PresetResourceSlotRow)
            .join(
                ResourceSlotTypeRow,
                PresetResourceSlotRow.slot_name == ResourceSlotTypeRow.slot_name,
            )
            .order_by(ResourceSlotTypeRow.rank)
        )

    @override
    def to_data(self, row: PresetResourceSlotRow) -> PresetResourceSlotData:
        return PresetResourceSlotSearchableFields.own.to_data(row)
