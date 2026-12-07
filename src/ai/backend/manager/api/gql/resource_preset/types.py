"""GraphQL types for resource preset."""

from __future__ import annotations

from collections.abc import Iterable
from enum import StrEnum
from typing import TYPE_CHECKING, Annotated, Any, Self, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.resource_preset import ResourcePresetID
from ai.backend.common.dto.manager.v2.common import PartialBulkPayload
from ai.backend.common.dto.manager.v2.resource_preset.request import (
    CreateResourcePresetInput as CreateResourcePresetInputDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.request import (
    PartialBulkPurgeResourcePresetsInput as PartialBulkPurgeResourcePresetsInputDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.request import (
    PartialBulkUpdateResourcePresetItemInput as PartialBulkUpdateResourcePresetItemInputDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.request import (
    PartialBulkUpdateResourcePresetsInput as PartialBulkUpdateResourcePresetsInputDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.request import (
    ResourcePresetFilter as ResourcePresetFilterDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.request import (
    ResourcePresetOrder as ResourcePresetOrderDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.request import (
    UpdateResourcePresetInput as UpdateResourcePresetInputDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.response import (
    CreateResourcePresetPayload as CreateResourcePresetPayloadDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.response import (
    DeleteResourcePresetPayload as DeleteResourcePresetPayloadDTO,
)
from ai.backend.common.dto.manager.v2.resource_preset.response import (
    ResourcePresetNode,
)
from ai.backend.common.dto.manager.v2.resource_preset.response import (
    UpdateResourcePresetPayload as UpdateResourcePresetPayloadDTO,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.base import OrderDirection, StringFilter, UUIDFilter
from ai.backend.manager.api.gql.common_types import (
    BinarySizeInfoGQL,
    BinarySizeInputGQL,
    PartialBulkFailureGQL,
    ResourceSlotEntryGQL,
    ResourceSlotEntryInputGQL,
)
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
    from ai.backend.manager.api.gql.resource_group.types import ResourceGroupGQL

__all__ = (
    "CreateResourcePresetInputGQL",
    "CreateResourcePresetPayloadGQL",
    "DeleteResourcePresetPayloadGQL",
    "PartialBulkPurgeResourcePresetsInputGQL",
    "PartialBulkResourcePresetsPayloadGQL",
    "PartialBulkUpdateResourcePresetItemInputGQL",
    "PartialBulkUpdateResourcePresetsInputGQL",
    "ResourcePresetConnection",
    "ResourcePresetFilterGQL",
    "ResourcePresetGQL",
    "ResourcePresetOrderByGQL",
    "ResourcePresetOrderFieldGQL",
    "UpdateResourcePresetInputGQL",
    "UpdateResourcePresetPayloadGQL",
)


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Fields available for ordering resource presets.",
    ),
    name="ResourcePresetOrderField",
)
class ResourcePresetOrderFieldGQL(StrEnum):
    """Resource preset order field enumeration for GraphQL."""

    NAME = "name"


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Resource preset with resource slot allocations.",
    ),
    name="ResourcePresetV2",
)
class ResourcePresetGQL(PydanticNodeMixin[ResourcePresetNode]):
    id: NodeID[str] = gql_field(
        description="Relay-style global node identifier for the resource preset."
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the resource preset.",
        ),
    )
    name: str = gql_field(description="Resource preset name.")
    resource_slots: list[ResourceSlotEntryGQL] = gql_field(
        description="Resource slot allocations for this preset."
    )
    shared_memory: BinarySizeInfoGQL | None = gql_field(
        description="Shared memory size with both bytes and human-readable format."
    )
    resource_group_name: str | None = gql_field(
        description="Resource group name. Null means global preset."
    )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The resource group this preset belongs to.",
        )
    )
    async def resource_group(
        self,
        info: Info[StrawberryGQLContext],
    ) -> (
        Annotated[
            ResourceGroupGQL,
            strawberry.lazy("ai.backend.manager.api.gql.resource_group.types"),
        ]
        | None
    ):
        if self.resource_group_name is None:
            return None
        return await info.context.data_loaders.resource_group_loader.load(self.resource_group_name)

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[ResourcePresetGQL | None]:
        return await info.context.data_loaders.resource_preset_loader.load_many([
            ResourcePresetID(UUID(nid)) for nid in node_ids
        ])


# Filter and OrderBy types


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for resource presets.", added_version="26.4.2"),
    name="ResourcePresetFilter",
)
class ResourcePresetFilterGQL(PydanticInputMixin[ResourcePresetFilterDTO]):
    name: StringFilter | None = None
    resource_group_name: StringFilter | None = None
    entity_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by resource preset ID."
        ),
        default=None,
    )

    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Order by specification for resource presets.",
        added_version="26.4.2",
    ),
    name="ResourcePresetOrderBy",
)
class ResourcePresetOrderByGQL(PydanticInputMixin[ResourcePresetOrderDTO]):
    field: ResourcePresetOrderFieldGQL
    direction: OrderDirection = OrderDirection.ASC


# Mutation Input/Payload types


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for creating a new resource preset.",
        added_version="26.4.2",
    ),
    name="CreateResourcePresetV2Input",
)
class CreateResourcePresetInputGQL(PydanticInputMixin[CreateResourcePresetInputDTO]):
    name: str = gql_field(description="Resource preset name.")
    resource_slots: list[ResourceSlotEntryInputGQL] = gql_field(
        description="Resource slot allocations."
    )
    shared_memory: BinarySizeInputGQL | None = gql_field(
        default=None,
        description="Shared memory size (e.g., expr: '512m' or '536870912').",
    )
    resource_group_name: str | None = gql_field(
        default=None,
        description="Resource group name. If null, the preset is global.",
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Payload for resource preset creation.",
    ),
    model=CreateResourcePresetPayloadDTO,
    name="CreateResourcePresetPayload",
)
class CreateResourcePresetPayloadGQL(PydanticOutputMixin[CreateResourcePresetPayloadDTO]):
    resource_preset: ResourcePresetGQL = gql_field(description="The created resource preset.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for updating a resource preset. All fields optional for partial update.",
        added_version="26.4.2",
    ),
    name="UpdateResourcePresetV2Input",
)
class UpdateResourcePresetInputGQL(PydanticInputMixin[UpdateResourcePresetInputDTO]):
    id: UUID = gql_field(description="UUID of the resource preset to update.")
    name: str | None = gql_field(default=strawberry.UNSET, description="Updated name.")
    resource_slots: list[ResourceSlotEntryInputGQL] | None = gql_field(
        default=strawberry.UNSET, description="Updated resource slot allocations."
    )
    shared_memory: BinarySizeInputGQL | None = gql_field(
        default=strawberry.UNSET,
        description="Updated shared memory. Use null to clear.",
    )
    resource_group_name: str | None = gql_field(
        default=strawberry.UNSET,
        description="Updated resource group name. Use null to make global.",
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Payload for resource preset update.",
    ),
    model=UpdateResourcePresetPayloadDTO,
    name="UpdateResourcePresetPayload",
)
class UpdateResourcePresetPayloadGQL(PydanticOutputMixin[UpdateResourcePresetPayloadDTO]):
    resource_preset: ResourcePresetGQL = gql_field(description="The updated resource preset.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Payload for resource preset deletion.",
    ),
    model=DeleteResourcePresetPayloadDTO,
    name="DeleteResourcePresetPayload",
)
class DeleteResourcePresetPayloadGQL(PydanticOutputMixin[DeleteResourcePresetPayloadDTO]):
    id: str = gql_field(description="UUID of the deleted resource preset.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Payload for resource preset purge.",
    ),
    model=DeleteResourcePresetPayloadDTO,
    name="PurgeResourcePresetPayload",
)
class PurgeResourcePresetPayloadGQL(PydanticOutputMixin[DeleteResourcePresetPayloadDTO]):
    purged_id: strawberry.ID = gql_field(description="Global ID of the purged resource preset.")
    entity_id: UUID = gql_field(description="UUID of the purged resource preset.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="One resource preset of a partial bulk update and the fields to update on it.",
    ),
    name="PartialBulkUpdateResourcePresetItemInput",
)
class PartialBulkUpdateResourcePresetItemInputGQL(
    PydanticInputMixin[PartialBulkUpdateResourcePresetItemInputDTO]
):
    id: UUID = gql_field(description="UUID of the resource preset to update.")
    name: str | None = gql_field(default=strawberry.UNSET, description="Updated name.")
    resource_slots: list[ResourceSlotEntryInputGQL] | None = gql_field(
        default=strawberry.UNSET, description="Updated resource slot allocations."
    )
    shared_memory: BinarySizeInputGQL | None = gql_field(
        default=strawberry.UNSET,
        description="Updated shared memory. Use null to clear.",
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for updating several resource presets, each answered for separately.",
    ),
    name="PartialBulkUpdateResourcePresetsInput",
)
class PartialBulkUpdateResourcePresetsInputGQL(
    PydanticInputMixin[PartialBulkUpdateResourcePresetsInputDTO]
):
    items: list[PartialBulkUpdateResourcePresetItemInputGQL] = gql_field(
        description="The resource presets to update, each with its fields."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Input for permanently deleting several resource presets, each answered for separately."
        ),
    ),
    name="PartialBulkPurgeResourcePresetsInput",
)
class PartialBulkPurgeResourcePresetsInputGQL(
    PydanticInputMixin[PartialBulkPurgeResourcePresetsInputDTO]
):
    ids: list[UUID] = gql_field(description="UUIDs of the resource presets to purge.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Result of a partial bulk resource preset operation: the resource presets "
            "processed and the ones that failed."
        ),
    ),
    model=PartialBulkPayload[ResourcePresetNode],
    name="PartialBulkResourcePresetsPayload",
)
class PartialBulkResourcePresetsPayloadGQL(
    PydanticOutputMixin[PartialBulkPayload[ResourcePresetNode]]
):
    """Payload for partial bulk resource preset mutations."""

    successes: list[ResourcePresetGQL] = gql_field(
        description="The resource presets processed, as they stood when processed."
    )
    failed: list[PartialBulkFailureGQL] = gql_field(
        description="The resource presets not processed, each with the reason."
    )


# Connection type


ResourcePresetEdge = Edge[ResourcePresetGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Resource preset connection.",
    )
)
class ResourcePresetConnection(Connection[ResourcePresetGQL]):
    count: int

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count
