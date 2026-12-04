"""GraphQL types for app config fragments."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from enum import StrEnum
from typing import Any, Self, cast, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID
from strawberry.scalars import JSON

from ai.backend.common.data.app_config.types import AppConfigScopeType
from ai.backend.common.data.entity.app_config_fragment import AppConfigFragmentID
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    AppConfigFragmentEntry as AppConfigFragmentEntryDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    AppConfigFragmentFilter as AppConfigFragmentFilterDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    AppConfigFragmentOrder as AppConfigFragmentOrderDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    AppConfigFragmentPatch as AppConfigFragmentPatchDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    AppConfigFragmentUpsertItem as AppConfigFragmentUpsertItemDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    AppConfigScopeRef as AppConfigScopeRefDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    MyPatchAppConfigFragmentsInput as MyPatchAppConfigFragmentsInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    MyUpsertAppConfigFragmentsInput as MyUpsertAppConfigFragmentsInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    PartialBulkPurgeAppConfigFragmentsInput as PartialBulkPurgeAppConfigFragmentsInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    ScopedPatchAppConfigFragmentsInput as ScopedPatchAppConfigFragmentsInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.request import (
    ScopedUpsertAppConfigFragmentsInput as ScopedUpsertAppConfigFragmentsInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.response import (
    AppConfigFragmentNode,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.response import (
    AppConfigFragmentUpsertErrorInfo as AppConfigFragmentUpsertErrorInfoDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.response import (
    AtomicBulkUpsertAppConfigFragmentsPayload as AtomicBulkUpsertAppConfigFragmentsPayloadDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.response import (
    PurgeAppConfigFragmentPayload as PurgeAppConfigFragmentPayloadDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.response import (
    UpsertAppConfigFragmentsPayload as UpsertAppConfigFragmentsPayloadDTO,
)
from ai.backend.common.dto.manager.v2.app_config_fragment.types import (
    AppConfigScopeTypeFilter as AppConfigScopeTypeFilterDTO,
)
from ai.backend.common.dto.manager.v2.common import PartialBulkPayload
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.base import DateTimeFilter, OrderDirection, StringFilter, UUIDFilter
from ai.backend.manager.api.gql.common_types import PartialBulkFailureGQL
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    PydanticInputMixin,
    gql_added_field,
    gql_connection_type,
    gql_enum,
    gql_field,
    gql_node_type,
    gql_pydantic_input,
    gql_pydantic_type,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin, PydanticOutputMixin
from ai.backend.manager.api.gql.types import StrawberryGQLContext

__all__ = (
    "AppConfigFragmentConnection",
    "AppConfigFragmentEdge",
    "AppConfigFragmentEntryGQL",
    "AppConfigFragmentFilterGQL",
    "AppConfigFragmentGQL",
    "AppConfigFragmentOrderByGQL",
    "AppConfigFragmentOrderFieldGQL",
    "AppConfigFragmentPatchGQL",
    "AppConfigFragmentUpsertErrorGQL",
    "AppConfigFragmentUpsertItemGQL",
    "AppConfigScopeRefGQL",
    "AppConfigScopeTypeFilterGQL",
    "AtomicBulkUpsertAppConfigFragmentsPayloadGQL",
    "MyPatchAppConfigFragmentsInputGQL",
    "MyUpsertAppConfigFragmentsInputGQL",
    "PartialBulkAppConfigFragmentsPayloadGQL",
    "PartialBulkPurgeAppConfigFragmentsInputGQL",
    "PurgeAppConfigFragmentPayloadGQL",
    "ScopedPatchAppConfigFragmentsInputGQL",
    "ScopedUpsertAppConfigFragmentsInputGQL",
    "UpsertAppConfigFragmentsPayloadGQL",
)


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="One (config_name, config) pair to upsert at the request's scope.",
    ),
    name="AppConfigFragmentUpsertItem",
)
class AppConfigFragmentUpsertItemGQL(PydanticInputMixin[AppConfigFragmentUpsertItemDTO]):
    config_name: str = gql_field(description="Registered config name.")
    config: JSON = gql_field(description="The fragment's JSON config document.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="One app config scope: its kind, and its owner id for the kinds that have one.",
    ),
    name="AppConfigScopeRef",
)
class AppConfigScopeRefGQL(PydanticInputMixin[AppConfigScopeRefDTO]):
    scope_type: AppConfigScopeType = gql_field(
        description="Scope the fragments are written at (public | domain | user)."
    )
    scope_id: UUID | None = gql_field(
        description="Scope identifier: the domain id or user id; null for public scope.",
        default=None,
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Upsert many fragments at one scope; the scope is named once for all items.",
    ),
    name="ScopedUpsertAppConfigFragmentsInput",
)
class ScopedUpsertAppConfigFragmentsInputGQL(
    PydanticInputMixin[ScopedUpsertAppConfigFragmentsInputDTO]
):
    scope: AppConfigScopeRefGQL = gql_field(description="Scope the fragments are written at.")
    items: list[AppConfigFragmentUpsertItemGQL] = gql_field(
        description="The (config_name, config) pairs to upsert."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Upsert many fragments at the current user's own user scope.",
    ),
    name="MyUpsertAppConfigFragmentsInput",
)
class MyUpsertAppConfigFragmentsInputGQL(PydanticInputMixin[MyUpsertAppConfigFragmentsInputDTO]):
    items: list[AppConfigFragmentUpsertItemGQL] = gql_field(
        description="The (config_name, config) pairs to upsert."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="One top-level key of a fragment document and the value it is set to.",
    ),
    name="AppConfigFragmentEntry",
)
class AppConfigFragmentEntryGQL(PydanticInputMixin[AppConfigFragmentEntryDTO]):
    key: str = gql_field(description="Top-level key; never read as a path.")
    value: JSON = gql_field(description="The value the key is set to, as a whole.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Set and unset top-level keys of one fragment, leaving its other keys as they are. "
            "A patch names at least one key; a key appears once across `set` and `unset`."
        ),
    ),
    name="AppConfigFragmentPatch",
)
class AppConfigFragmentPatchGQL(PydanticInputMixin[AppConfigFragmentPatchDTO]):
    config_name: str = gql_field(description="Registered config name.")
    set: list[AppConfigFragmentEntryGQL] | None = gql_field(
        description="Keys to set, each replacing its whole value.", default=None
    )
    unset: list[str] | None = gql_field(description="Keys to remove.", default=None)


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Patch many fragments at one scope; the scope is named once for all items.",
    ),
    name="ScopedPatchAppConfigFragmentsInput",
)
class ScopedPatchAppConfigFragmentsInputGQL(
    PydanticInputMixin[ScopedPatchAppConfigFragmentsInputDTO]
):
    scope: AppConfigScopeRefGQL = gql_field(description="Scope the fragments are written at.")
    items: list[AppConfigFragmentPatchGQL] = gql_field(
        description="The fragment patches, one per config name."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Patch many fragments at the current user's own user scope.",
    ),
    name="MyPatchAppConfigFragmentsInput",
)
class MyPatchAppConfigFragmentsInputGQL(PydanticInputMixin[MyPatchAppConfigFragmentsInputDTO]):
    items: list[AppConfigFragmentPatchGQL] = gql_field(
        description="The fragment patches, one per config name."
    )


# ---------------------------------------------------------------------------
# Node / Edge / Connection
# ---------------------------------------------------------------------------


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="One config document written at a single scope, merged by rank at resolve time.",
    ),
    name="AppConfigFragment",
)
class AppConfigFragmentGQL(PydanticNodeMixin[AppConfigFragmentNode]):
    id: NodeID[str] = gql_field(
        description="Relay-style global node identifier for the app config fragment."
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the app config fragment.",
        ),
    )
    config_name: str = gql_field(description="Config name the fragment belongs to.")
    scope_type: AppConfigScopeType = gql_field(
        description="Scope the fragment is written at (public | domain | user)."
    )
    scope_id: UUID | None = gql_field(
        description="Scope identifier: the domain id or user id; null for public scope."
    )
    config: JSON = gql_field(description="The fragment's JSON config document.")
    created_at: datetime = gql_field(description="Creation timestamp (UTC).")
    updated_at: datetime = gql_field(description="Last update timestamp (UTC).")

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[Self | None]:
        results = await info.context.data_loaders.app_config_fragment_loader.load_many([
            AppConfigFragmentID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


AppConfigFragmentEdge = Edge[AppConfigFragmentGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Paginated connection for app config fragments.",
    ),
)
class AppConfigFragmentConnection(Connection[AppConfigFragmentGQL]):
    count: int = gql_field(
        description="Total number of app config fragments matching the query criteria."
    )

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


# ---------------------------------------------------------------------------
# Mutation payloads
# ---------------------------------------------------------------------------


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description=(
            "One failed item of a partial bulk fragment upsert, named by its config name — "
            "the batch shares one scope, and a rejected insert never had a fragment id."
        ),
    ),
    model=AppConfigFragmentUpsertErrorInfoDTO,
    name="AppConfigFragmentUpsertError",
)
class AppConfigFragmentUpsertErrorGQL(PydanticOutputMixin[AppConfigFragmentUpsertErrorInfoDTO]):
    config_name: str = gql_field(description="Config name of the item that failed.")
    message: str = gql_field(description="Reason the item failed.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description=(
            "Partial-success payload for a bulk fragment upsert "
            "(not in effect yet: still all-or-nothing)."
        ),
    ),
    model=UpsertAppConfigFragmentsPayloadDTO,
    name="UpsertAppConfigFragmentsPayload",
)
class UpsertAppConfigFragmentsPayloadGQL(PydanticOutputMixin[UpsertAppConfigFragmentsPayloadDTO]):
    items: list[AppConfigFragmentGQL] = gql_field(description="The upserted app config fragments.")
    failed: list[AppConfigFragmentUpsertErrorGQL] = gql_field(
        description="Per-item failures, each naming the config name it targeted."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Payload for an all-or-nothing upsert of many fragments at one scope.",
    ),
    model=AtomicBulkUpsertAppConfigFragmentsPayloadDTO,
    name="AtomicBulkUpsertAppConfigFragmentsPayload",
)
class AtomicBulkUpsertAppConfigFragmentsPayloadGQL(
    PydanticOutputMixin[AtomicBulkUpsertAppConfigFragmentsPayloadDTO]
):
    items: list[AppConfigFragmentGQL] = gql_field(description="The upserted app config fragments.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Payload for app config fragment purge.",
    ),
    model=PurgeAppConfigFragmentPayloadDTO,
    name="PurgeAppConfigFragmentPayload",
)
class PurgeAppConfigFragmentPayloadGQL(PydanticOutputMixin[PurgeAppConfigFragmentPayloadDTO]):
    id: UUID = gql_field(
        description="Id of the purged app config fragment.",
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `purgedId` or `entityId`.",
    )
    purged_id: strawberry.ID = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Global ID of the purged app config fragment.",
        ),
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="UUID of the purged app config fragment.",
        ),
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for purging several fragments, each answered for separately.",
    ),
    name="PartialBulkPurgeAppConfigFragmentsInput",
)
class PartialBulkPurgeAppConfigFragmentsInputGQL(
    PydanticInputMixin[PartialBulkPurgeAppConfigFragmentsInputDTO]
):
    ids: list[UUID] = gql_field(description="IDs of the fragments to purge.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Result of a partial bulk fragment operation: the fragments processed and the ones "
            "that failed."
        ),
    ),
    model=PartialBulkPayload[AppConfigFragmentNode],
    name="PartialBulkAppConfigFragmentsPayload",
)
class PartialBulkAppConfigFragmentsPayloadGQL(
    PydanticOutputMixin[PartialBulkPayload[AppConfigFragmentNode]]
):
    """Payload for partial bulk fragment mutations."""

    successes: list[AppConfigFragmentGQL] = gql_field(
        description="The fragments processed, as they stood when processed."
    )
    failed: list[PartialBulkFailureGQL] = gql_field(
        description="The fragments not processed, each with the reason."
    )


# ---------------------------------------------------------------------------
# Filter / OrderBy
# ---------------------------------------------------------------------------


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Filter input for the fragment scope_type enum field.",
    ),
    name="AppConfigFragmentScopeTypeFilter",
)
class AppConfigScopeTypeFilterGQL(PydanticInputMixin[AppConfigScopeTypeFilterDTO]):
    equals: AppConfigScopeType | None = gql_field(
        description="Exact scope type match.", default=None
    )
    in_: list[AppConfigScopeType] | None = gql_field(
        description="Match any of the provided scope types.", name="in", default=None
    )
    not_equals: AppConfigScopeType | None = gql_field(
        description="Exclude exact scope type match.", default=None
    )
    not_in: list[AppConfigScopeType] | None = gql_field(
        description="Exclude any of the provided scope types.", default=None
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Filter input for querying app config fragments.",
    ),
    name="AppConfigFragmentFilter",
)
class AppConfigFragmentFilterGQL(PydanticInputMixin[AppConfigFragmentFilterDTO]):
    config_name: StringFilter | None = gql_field(description="Filter by config name.", default=None)
    scope_type: AppConfigScopeTypeFilterGQL | None = gql_field(
        description="Filter by scope type.", default=None
    )
    created_at: DateTimeFilter | None = gql_field(
        description="Filter by creation datetime.", default=None
    )
    updated_at: DateTimeFilter | None = gql_field(
        description="Filter by last update datetime.", default=None
    )
    entity_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(added_version=NEXT_RELEASE_VERSION, description="Filter by fragment ID."),
        default=None,
    )
    AND: list[Self] | None = gql_field(
        description="Match all of the given sub-filters.", default=None
    )
    OR: list[Self] | None = gql_field(
        description="Match any of the given sub-filters.", default=None
    )
    NOT: list[Self] | None = gql_field(description="Negate the given sub-filters.", default=None)


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Fields available for ordering app config fragment results.",
    ),
    name="AppConfigFragmentOrderField",
)
class AppConfigFragmentOrderFieldGQL(StrEnum):
    CONFIG_NAME = "config_name"
    SCOPE_TYPE = "scope_type"
    CREATED_AT = "created_at"
    UPDATED_AT = "updated_at"


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Specifies ordering for app config fragment results.",
    ),
    name="AppConfigFragmentOrderBy",
)
class AppConfigFragmentOrderByGQL(PydanticInputMixin[AppConfigFragmentOrderDTO]):
    field: AppConfigFragmentOrderFieldGQL = gql_field(description="The field to order by.")
    direction: OrderDirection = gql_field(description="Sort direction.", default=OrderDirection.ASC)
