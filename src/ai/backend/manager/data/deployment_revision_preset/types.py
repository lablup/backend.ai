from __future__ import annotations

from dataclasses import dataclass, field
from datetime import datetime
from typing import Any, override

from ai.backend.common.config import PresetModelDefinition
from ai.backend.common.data.entity.deployment_preset import DeploymentPresetID
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.types import EntityData, FieldData
from ai.backend.common.data.model_deployment.types import DeploymentStrategy
from ai.backend.manager.data.runtime_variant_preset.types import RuntimeVariantPresetValueData


@dataclass(frozen=True)
class ResourceSlotEntryData(FieldData):
    resource_type: str
    quantity: str


@dataclass(frozen=True)
class ResourceOptsEntryData:
    name: str
    value: str


@dataclass(frozen=True)
class EnvironEntryData:
    key: str
    value: str


@dataclass(frozen=True)
class DeploymentRevisionPresetData(EntityData):
    id: DeploymentPresetID
    runtime_variant_id: RuntimeVariantID
    name: str
    description: str | None
    rank: int
    image_id: ImageID
    model_definition: PresetModelDefinition | None
    resource_opts: list[ResourceOptsEntryData]
    cluster_mode: str
    cluster_size: int
    startup_command: str | None
    bootstrap_script: str | None
    environ: list[EnvironEntryData]
    runtime_variant_preset_values: list[RuntimeVariantPresetValueData]
    replica_count: int
    deployment_strategy: DeploymentStrategy
    deployment_strategy_spec: dict[str, Any]
    # Deployment-level preset fields with system defaults at deployment-create
    # time; ``None`` means the preset does not specify this value.
    open_to_public: bool | None = None
    revision_history_limit: int | None = None
    created_at: datetime = field(default=None)  # ty: ignore[invalid-assignment]
    updated_at: datetime | None = None

    @override
    def entity_id(self) -> DeploymentPresetID:
        return self.id
