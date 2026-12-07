from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from enum import StrEnum
from typing import TYPE_CHECKING, Annotated, Any, Self, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.runtime_variant_preset import RuntimeVariantPresetID
from ai.backend.common.dto.manager.v2.common import PartialBulkPayload
from ai.backend.common.dto.manager.v2.runtime_variant_preset.request import (
    CreateRuntimeVariantPresetInput as CreateInputDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.request import (
    PartialBulkPurgeRuntimeVariantPresetsInput as PartialBulkPurgeInputDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.request import (
    PartialBulkUpdateRuntimeVariantPresetsInput as PartialBulkUpdateInputDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.request import (
    RuntimeVariantPresetFilter as FilterDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.request import (
    RuntimeVariantPresetOrder as OrderDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.request import (
    UpdateRuntimeVariantPresetInput as UpdateInputDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.response import (
    CreateRuntimeVariantPresetPayload as CreatePayloadDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.response import (
    DeleteRuntimeVariantPresetPayload as DeletePayloadDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.response import (
    PresetTargetSpec as PresetTargetSpecDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.response import (
    RuntimeVariantPresetNode as NodeDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.response import (
    UpdateRuntimeVariantPresetPayload as UpdatePayloadDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    ChoiceItem as ChoiceItemDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    ChoiceOption as ChoiceOptionDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    NumberOption as NumberOptionDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    SliderOption as SliderOptionDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    TextOption as TextOptionDTO,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    UIOption as UIOptionDTO,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.base import StringFilter as StringFilterGQL
from ai.backend.manager.api.gql.base import UUIDFilter as UUIDFilterGQL
from ai.backend.manager.api.gql.common_types import PartialBulkFailureGQL
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    PydanticInputMixin,
    gql_added_field,
    gql_added_resolver,
    gql_connection_type,
    gql_enum,
    gql_field,
    gql_node_type,
    gql_pydantic_input,
    gql_pydantic_type,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin, PydanticOutputMixin
from ai.backend.manager.api.gql.types import StrawberryGQLContext

if TYPE_CHECKING:
    from ai.backend.manager.api.gql.runtime_variant.types import RuntimeVariantGQL


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Target for applying a preset value: environment variable or command-line argument.",
    ),
    name="PresetTarget",
)
class PresetTargetGQL(StrEnum):
    ENV = "env"
    ARGS = "args"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Data type for preset value validation.",
    ),
    name="PresetValueType",
)
class PresetValueTypeGQL(StrEnum):
    STR = "str"
    INT = "int"
    FLOAT = "float"
    BOOL = "bool"
    FLAG = "flag"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="UI control type for a runtime variant preset.",
    ),
    name="RuntimeVariantPresetUIType",
)
class UITypeGQL(StrEnum):
    SLIDER = "slider"
    NUMBER_INPUT = "number_input"
    SELECT = "select"
    CHECKBOX = "checkbox"
    TEXT_INPUT = "text_input"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Order fields for runtime variant presets.",
    ),
    name="RuntimeVariantPresetOrderField",
)
class RuntimeVariantPresetOrderFieldGQL(StrEnum):
    NAME = "name"
    RANK = "rank"
    CREATED_AT = "created_at"
    ADDED_VERSION = "added_version"
    DEPRECATED_VERSION = "deprecated_version"


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="Slider UI config."),
    model=SliderOptionDTO,
    name="SliderOption",
)
class SliderOptionGQL(PydanticOutputMixin[SliderOptionDTO]):
    min: float = gql_field(description="Minimum value.")
    max: float = gql_field(description="Maximum value.")
    step: float = gql_field(description="Increment step.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="Number input UI config."),
    model=NumberOptionDTO,
    name="NumberOption",
)
class NumberOptionGQL(PydanticOutputMixin[NumberOptionDTO]):
    min: float | None = gql_field(description="Minimum value.")
    max: float | None = gql_field(description="Maximum value.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="Choice item."),
    model=ChoiceItemDTO,
    name="ChoiceItem",
)
class ChoiceItemGQL(PydanticOutputMixin[ChoiceItemDTO]):
    value: str = gql_field(description="Option value.")
    label: str = gql_field(description="Display label.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="Select/radio UI config."),
    model=ChoiceOptionDTO,
    name="ChoiceOption",
)
class ChoiceOptionGQL(PydanticOutputMixin[ChoiceOptionDTO]):
    items: list[ChoiceItemGQL] = gql_field(description="List of choices.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="Text input UI config."),
    model=TextOptionDTO,
    name="TextOption",
)
class TextOptionGQL(PydanticOutputMixin[TextOptionDTO]):
    placeholder: str | None = gql_field(description="Placeholder text.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="UI rendering options."),
    model=UIOptionDTO,
    name="UIOption",
)
class UIOptionGQL(PydanticOutputMixin[UIOptionDTO]):
    ui_type: str = gql_field(description="UI render type.")
    slider: SliderOptionGQL | None = gql_field(description="Slider config.")
    number: NumberOptionGQL | None = gql_field(description="Number input config.")
    choices: ChoiceOptionGQL | None = gql_field(description="Select/radio config.")
    text: TextOptionGQL | None = gql_field(description="Text input config.")


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.9.0", description="Slider UI config input."),
    name="RuntimeVariantPresetSliderOptionInput",
)
class SliderOptionInputGQL(PydanticInputMixin[SliderOptionDTO]):
    min: float = gql_field(description="Minimum value.")
    max: float = gql_field(description="Maximum value.")
    step: float = gql_field(default=1, description="Increment step.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Number input UI config input.",
    ),
    name="RuntimeVariantPresetNumberOptionInput",
)
class NumberOptionInputGQL(PydanticInputMixin[NumberOptionDTO]):
    min: float | None = gql_field(default=None, description="Minimum value.")
    max: float | None = gql_field(default=None, description="Maximum value.")


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.9.0", description="Choice item input."),
    name="RuntimeVariantPresetChoiceItemInput",
)
class ChoiceItemInputGQL(PydanticInputMixin[ChoiceItemDTO]):
    value: str = gql_field(description="Option value.")
    label: str = gql_field(description="Display label.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Select UI config input.",
    ),
    name="RuntimeVariantPresetChoiceOptionInput",
)
class ChoiceOptionInputGQL(PydanticInputMixin[ChoiceOptionDTO]):
    items: list[ChoiceItemInputGQL] = gql_field(description="List of choices.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Text input UI config input.",
    ),
    name="RuntimeVariantPresetTextOptionInput",
)
class TextOptionInputGQL(PydanticInputMixin[TextOptionDTO]):
    placeholder: str | None = gql_field(default=None, description="Placeholder text.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="UI rendering options input.",
    ),
    name="RuntimeVariantPresetUIOptionInput",
)
class UIOptionInputGQL(PydanticInputMixin[UIOptionDTO]):
    ui_type: UITypeGQL = gql_field(description="UI render type.")
    slider: SliderOptionInputGQL | None = gql_field(default=None, description="Slider config.")
    number: NumberOptionInputGQL | None = gql_field(
        default=None, description="Number input config."
    )
    choices: ChoiceOptionInputGQL | None = gql_field(default=None, description="Select config.")
    text: TextOptionInputGQL | None = gql_field(default=None, description="Text input config.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Specifies how a runtime variant preset value is applied to the inference container, either as an environment variable or a command-line argument.",
    ),
    model=PresetTargetSpecDTO,
    name="PresetTargetSpec",
)
class PresetTargetSpecGQL(PydanticOutputMixin[PresetTargetSpecDTO]):
    preset_target: PresetTargetGQL = gql_field(
        description="How the value is applied to the container: 'env' sets it as an environment variable, 'args' appends it as a command-line argument."
    )
    value_type: PresetValueTypeGQL = gql_field(
        description="Data type used for input validation (e.g., 'str', 'int', 'float', 'bool', 'flag')."
    )
    default_value: str | None = gql_field(
        description="The default value shown to users when they create a deployment using this preset."
    )
    key: str = gql_field(
        description="For 'env' target, the environment variable name (e.g., VLLM_TENSOR_PARALLEL_SIZE); for 'args' target, the CLI flag name (e.g., --tensor-parallel)."
    )


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Defines a configurable parameter for a runtime variant. Each preset maps a user-facing setting (e.g., tensor parallelism, quantization) to either an environment variable or a command-line argument that is applied to the inference container.",
    ),
    name="RuntimeVariantPreset",
)
class RuntimeVariantPresetGQL(PydanticNodeMixin[NodeDTO]):
    id: NodeID[str] = gql_field(description="Relay-style global node identifier.")
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the runtime variant preset.",
        ),
    )
    runtime_variant_id: UUID = gql_field(description="The runtime variant this preset belongs to.")
    name: str = gql_field(
        description="Human-readable name of the configurable parameter (e.g., 'Tensor Parallel Size', 'Quantization')."
    )
    description: str | None = gql_field(
        description="Detailed explanation of what this parameter controls and how it affects inference behavior."
    )
    rank: int = gql_field(
        description="Display ordering among presets of the same runtime variant, with lower values shown first."
    )
    target_spec: PresetTargetSpecGQL = gql_field(
        description="Specification defining how the user-provided value is applied to the inference container."
    )
    required: bool = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="Whether this preset parameter must be supplied when building a deployment revision.",
        )
    )
    added_version: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Runtime version this preset became available in; null means it always was.",
        )
    )
    deprecated_version: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Runtime version this preset was removed in, exclusive; null means it is still offered.",
        )
    )
    category: str | None = gql_field(description="UI category group for organizing parameters.")
    display_name: str | None = gql_field(description="Human-readable display label for the UI.")
    ui_option: UIOptionGQL | None = gql_field(description="UI rendering options.")
    created_at: datetime = gql_field(description="Timestamp when this preset was created.")
    updated_at: datetime | None = gql_field(
        description="Timestamp of the last modification to this preset."
    )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.8.0",
            description="The runtime variant this preset belongs to. Fetch its name and other attributes in a single query alongside the preset list.",
        )
    )
    async def runtime_variant(
        self,
        info: Info[StrawberryGQLContext],
    ) -> (
        Annotated[
            RuntimeVariantGQL,
            strawberry.lazy("ai.backend.manager.api.gql.runtime_variant.types"),
        ]
        | None
    ):
        return await info.context.data_loaders.runtime_variant_loader.load(
            RuntimeVariantID(self.runtime_variant_id)
        )

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[RuntimeVariantPresetGQL | None]:
        return await info.context.data_loaders.runtime_variant_preset_loader.load_many([
            RuntimeVariantPresetID(UUID(nid)) for nid in node_ids
        ])


RuntimeVariantPresetEdge = Edge[RuntimeVariantPresetGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Paginated list of runtime variant presets.",
    )
)
class RuntimeVariantPresetConnection(Connection[RuntimeVariantPresetGQL]):
    count: int

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.4.2", description="Filter for presets."),
    name="RuntimeVariantPresetFilter",
)
class RuntimeVariantPresetFilterGQL(PydanticInputMixin[FilterDTO]):
    name: StringFilterGQL | None = gql_field(default=None, description="Name filter.")
    runtime_variant_id: UUIDFilterGQL | None = gql_field(
        default=None, description="Variant ID filter."
    )
    runtime_version: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description=(
                "Keep only presets valid at this runtime version, that is "
                "added_version <= version < deprecated_version. Dot-separated numbers."
            ),
        ),
        default=None,
    )
    entity_id: UUIDFilterGQL | None = gql_added_field(
        BackendAIGQLMeta(added_version=NEXT_RELEASE_VERSION, description="Filter by preset ID."),
        default=None,
    )
    AND: list[Self] | None = gql_added_field(
        BackendAIGQLMeta(added_version="26.7.0", description="Match all of the given sub-filters."),
        default=None,
    )
    OR: list[Self] | None = gql_added_field(
        BackendAIGQLMeta(added_version="26.7.0", description="Match any of the given sub-filters."),
        default=None,
    )
    NOT: list[Self] | None = gql_added_field(
        BackendAIGQLMeta(added_version="26.7.0", description="Negate the given sub-filters."),
        default=None,
    )


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.4.2", description="Order specification."),
    name="RuntimeVariantPresetOrderBy",
)
class RuntimeVariantPresetOrderByGQL(PydanticInputMixin[OrderDTO]):
    field: RuntimeVariantPresetOrderFieldGQL = gql_field(description="Field to order by.")
    direction: str = gql_field(default="ASC", description="ASC or DESC.")


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.4.2", description="Create preset input."),
    name="CreateRuntimeVariantPresetInput",
)
class CreateRuntimeVariantPresetInputGQL(PydanticInputMixin[CreateInputDTO]):
    runtime_variant_id: UUID = gql_field(description="The runtime variant this preset belongs to.")
    name: str = gql_field(description="Human-readable name of the configurable parameter.")
    description: str | None = gql_field(
        default=None, description="Detailed explanation of what this parameter controls."
    )
    preset_target: PresetTargetGQL = gql_field(
        description="How the value is applied: 'env' for environment variable, 'args' for command-line argument."
    )
    value_type: PresetValueTypeGQL = gql_field(
        description=(
            "Data type for validation (e.g., 'str', 'int', 'float', 'bool', 'flag'). "
            "'flag' is only valid when preset_target is 'args'."
        )
    )
    default_value: str | None = gql_field(
        default=None, description="The default value shown to users when creating a deployment."
    )
    key: str = gql_field(
        description="For 'env' target, the environment variable name; for 'args' target, the CLI flag name."
    )
    required: bool = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="Whether this preset parameter must be supplied when building a deployment revision.",
        ),
        default=False,
    )
    added_version: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Runtime version this preset becomes available in. Dot-separated numbers.",
        )
    )
    deprecated_version: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Runtime version this preset is removed in, exclusive. Dot-separated numbers.",
        )
    )
    category: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UI category group for organizing parameters.",
        )
    )
    display_name: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Human-readable display label for the UI.",
        )
    )
    ui_option: UIOptionInputGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UI rendering options.",
        )
    )


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.4.2", description="Update preset input."),
    name="UpdateRuntimeVariantPresetInput",
)
class UpdateRuntimeVariantPresetInputGQL(PydanticInputMixin[UpdateInputDTO]):
    id: UUID = gql_field(description="Preset ID.")
    name: str | None = gql_field(description="New name.")
    description: str | None = gql_field(description="New description.")
    rank: int | None = gql_field(description="New rank.")
    preset_target: PresetTargetGQL | None = gql_field(description="New target.")
    value_type: PresetValueTypeGQL | None = gql_field(
        description=(
            "New value type. 'flag' is only valid when the effective preset_target is 'args' "
            "(the stored target applies when preset_target is omitted)."
        ),
    )
    default_value: str | None = gql_field(description="New default value.")
    key: str | None = gql_field(description="New key.")
    required: bool | None = gql_added_field(
        BackendAIGQLMeta(added_version="26.4.4", description="New required flag."),
    )
    added_version: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="New version this preset becomes available in.",
        )
    )
    deprecated_version: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="New version this preset is removed in, exclusive.",
        )
    )
    category: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="New UI category group.",
        )
    )
    display_name: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="New human-readable display label.",
        )
    )
    ui_option: UIOptionInputGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="New UI rendering options.",
        )
    )


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="Create preset payload."),
    model=CreatePayloadDTO,
    name="CreateRuntimeVariantPresetPayload",
)
class CreateRuntimeVariantPresetPayloadGQL(PydanticOutputMixin[CreatePayloadDTO]):
    preset: RuntimeVariantPresetGQL = gql_field(description="The created preset.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="Update preset payload."),
    model=UpdatePayloadDTO,
    name="UpdateRuntimeVariantPresetPayload",
)
class UpdateRuntimeVariantPresetPayloadGQL(PydanticOutputMixin[UpdatePayloadDTO]):
    preset: RuntimeVariantPresetGQL = gql_field(description="The updated preset.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.2", description="Delete preset payload."),
    model=DeletePayloadDTO,
    name="DeleteRuntimeVariantPresetPayload",
)
class DeleteRuntimeVariantPresetPayloadGQL(PydanticOutputMixin[DeletePayloadDTO]):
    id: UUID = gql_field(description="ID of the deleted preset.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Payload for runtime variant preset purge.",
    ),
    model=DeletePayloadDTO,
    name="PurgeRuntimeVariantPresetPayload",
)
class PurgeRuntimeVariantPresetPayloadGQL(PydanticOutputMixin[DeletePayloadDTO]):
    purged_id: strawberry.ID = gql_field(
        description="Global ID of the purged runtime variant preset."
    )
    entity_id: UUID = gql_field(description="UUID of the purged runtime variant preset.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Input for updating several runtime variant presets, each answered for separately."
        ),
    ),
    name="PartialBulkUpdateRuntimeVariantPresetsInput",
)
class PartialBulkUpdateRuntimeVariantPresetsInputGQL(PydanticInputMixin[PartialBulkUpdateInputDTO]):
    items: list[UpdateRuntimeVariantPresetInputGQL] = gql_field(
        description="The presets to update, each with its fields."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Input for purging several runtime variant presets, each answered for separately."
        ),
    ),
    name="PartialBulkPurgeRuntimeVariantPresetsInput",
)
class PartialBulkPurgeRuntimeVariantPresetsInputGQL(PydanticInputMixin[PartialBulkPurgeInputDTO]):
    ids: list[UUID] = gql_field(description="IDs of the presets to purge.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Result of a partial bulk runtime variant preset operation: the presets processed "
            "and the ones that failed."
        ),
    ),
    model=PartialBulkPayload[NodeDTO],
    name="PartialBulkRuntimeVariantPresetsPayload",
)
class PartialBulkRuntimeVariantPresetsPayloadGQL(PydanticOutputMixin[PartialBulkPayload[NodeDTO]]):
    """Payload for partial bulk runtime variant preset mutations."""

    successes: list[RuntimeVariantPresetGQL] = gql_field(
        description="The presets processed, as they stood when processed."
    )
    failed: list[PartialBulkFailureGQL] = gql_field(
        description="The presets not processed, each with the reason."
    )
