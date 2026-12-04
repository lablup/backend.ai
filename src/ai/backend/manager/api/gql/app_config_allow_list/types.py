"""GraphQL types for app config allow-list."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from enum import StrEnum
from typing import Any, Self, cast, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.app_config.types import AppConfigScopeType
from ai.backend.common.data.entity.app_config_allow_list import AppConfigAllowListID
from ai.backend.common.dto.manager.v2.app_config_allow_list.request import (
    AppConfigAllowListFilter as AppConfigAllowListFilterDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.request import (
    AppConfigAllowListOrder as AppConfigAllowListOrderDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.request import (
    CreateAppConfigAllowListInput as CreateAppConfigAllowListInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.request import (
    PartialBulkPurgeAppConfigAllowListsInput as PartialBulkPurgeAppConfigAllowListsInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.request import (
    PartialBulkUpdateAppConfigAllowListsInput as PartialBulkUpdateAppConfigAllowListsInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.request import (
    PurgeAppConfigAllowListInput as PurgeAppConfigAllowListInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.request import (
    UpdateAppConfigAllowListInput as UpdateAppConfigAllowListInputDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.response import (
    AppConfigAllowListNode,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.response import (
    CreateAppConfigAllowListPayload as CreateAppConfigAllowListPayloadDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.response import (
    PurgeAppConfigAllowListPayload as PurgeAppConfigAllowListPayloadDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.response import (
    UpdateAppConfigAllowListPayload as UpdateAppConfigAllowListPayloadDTO,
)
from ai.backend.common.dto.manager.v2.app_config_allow_list.types import (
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
    "AppConfigAllowListConnection",
    "AppConfigAllowListEdge",
    "AppConfigAllowListFilterGQL",
    "AppConfigAllowListGQL",
    "AppConfigAllowListOrderByGQL",
    "AppConfigAllowListOrderFieldGQL",
    "AppConfigScopeTypeFilterGQL",
    "CreateAppConfigAllowListInputGQL",
    "CreateAppConfigAllowListPayloadGQL",
    "PurgeAppConfigAllowListInputGQL",
    "PurgeAppConfigAllowListPayloadGQL",
    "UpdateAppConfigAllowListInputGQL",
    "UpdateAppConfigAllowListPayloadGQL",
)


# ---------------------------------------------------------------------------
# Node / Edge / Connection
# ---------------------------------------------------------------------------


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.7.0",
        description="Permission to write config fragments for one config name at one scope type.",
    ),
    name="AppConfigAllowList",
)
class AppConfigAllowListGQL(PydanticNodeMixin[AppConfigAllowListNode]):
    id: NodeID[str] = gql_field(
        description="Relay-style global node identifier for the app config allow-list entry."
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the app config allow list.",
        ),
    )
    config_name: str = gql_field(description="The config name this entry permits writes for.")
    scope_type: AppConfigScopeType = gql_field(
        description="Scope type the entry permits writes at (public | domain | user)."
    )
    rank: int = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.8.0",
            description=(
                "Merge rank applied to fragments under this entry (low to high; higher wins)."
            ),
        ),
    )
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
        results = await info.context.data_loaders.app_config_allow_list_loader.load_many([
            AppConfigAllowListID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


AppConfigAllowListEdge = Edge[AppConfigAllowListGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.7.0",
        description="Paginated connection for app config allow-list records.",
    ),
)
class AppConfigAllowListConnection(Connection[AppConfigAllowListGQL]):
    count: int = gql_field(
        description="Total number of app config allow-list records matching the query criteria."
    )

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


# ---------------------------------------------------------------------------
# Filter / OrderBy
# ---------------------------------------------------------------------------


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Filter input for the scope_type enum field.",
        added_version="26.7.0",
    ),
    name="AppConfigScopeTypeFilter",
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
        description="Filter input for querying app config allow-list entries.",
        added_version="26.7.0",
    ),
    name="AppConfigAllowListFilter",
)
class AppConfigAllowListFilterGQL(PydanticInputMixin[AppConfigAllowListFilterDTO]):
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
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by allow-list entry ID."
        ),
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


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.7.0",
        description="Fields available for ordering app config allow-list results.",
    ),
    name="AppConfigAllowListOrderField",
)
class AppConfigAllowListOrderFieldGQL(StrEnum):
    CONFIG_NAME = "config_name"
    SCOPE_TYPE = "scope_type"
    RANK = "rank"
    CREATED_AT = "created_at"
    UPDATED_AT = "updated_at"


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Specifies ordering for app config allow-list results.",
        added_version="26.7.0",
    ),
    name="AppConfigAllowListOrderBy",
)
class AppConfigAllowListOrderByGQL(PydanticInputMixin[AppConfigAllowListOrderDTO]):
    field: AppConfigAllowListOrderFieldGQL = gql_field(description="The field to order by.")
    direction: OrderDirection = gql_field(description="Sort direction.", default=OrderDirection.ASC)


# ---------------------------------------------------------------------------
# Mutation inputs / payloads
# ---------------------------------------------------------------------------


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for registering a new app config allow-list entry.",
        added_version="26.7.0",
    ),
    name="CreateAppConfigAllowListInput",
)
class CreateAppConfigAllowListInputGQL(PydanticInputMixin[CreateAppConfigAllowListInputDTO]):
    config_name: str = gql_field(description="Registered config name to gate.")
    scope_type: AppConfigScopeType = gql_field(
        description="Scope at which fragments may be written (public | domain | user)."
    )
    rank: int | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.8.0",
            description=(
                "Merge rank applied to fragments under this entry (low to high; higher wins). "
                "Defaults to the scope type's default rank (public=100, domain=200, user=300)."
            ),
        ),
        default=None,
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.7.0",
        description="Payload for app config allow-list entry creation.",
    ),
    model=CreateAppConfigAllowListPayloadDTO,
    name="CreateAppConfigAllowListPayload",
)
class CreateAppConfigAllowListPayloadGQL(PydanticOutputMixin[CreateAppConfigAllowListPayloadDTO]):
    app_config_allow_list: AppConfigAllowListGQL = gql_field(
        description="The created app config allow-list entry."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for updating an app config allow-list entry (rank only).",
        added_version="26.8.0",
    ),
    name="UpdateAppConfigAllowListInput",
)
class UpdateAppConfigAllowListInputGQL(PydanticInputMixin[UpdateAppConfigAllowListInputDTO]):
    id: UUID = gql_field(description="App config allow-list entry id to update.")
    rank: int | None = gql_field(
        description=(
            "New merge rank applied to fragments under this entry (low to high; higher "
            "wins). Omit to leave unchanged."
        ),
        default=None,
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Payload for app config allow-list entry update.",
    ),
    model=UpdateAppConfigAllowListPayloadDTO,
    name="UpdateAppConfigAllowListPayload",
)
class UpdateAppConfigAllowListPayloadGQL(PydanticOutputMixin[UpdateAppConfigAllowListPayloadDTO]):
    app_config_allow_list: AppConfigAllowListGQL = gql_field(
        description="The updated app config allow-list entry."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for purging an app config allow-list entry.",
        added_version="26.7.0",
    ),
    name="PurgeAppConfigAllowListInput",
)
class PurgeAppConfigAllowListInputGQL(PydanticInputMixin[PurgeAppConfigAllowListInputDTO]):
    id: UUID = gql_field(description="App config allow-list entry id to purge.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.7.0",
        description="Payload for app config allow-list entry purge.",
    ),
    model=PurgeAppConfigAllowListPayloadDTO,
    name="PurgeAppConfigAllowListPayload",
)
class PurgeAppConfigAllowListPayloadGQL(PydanticOutputMixin[PurgeAppConfigAllowListPayloadDTO]):
    id: UUID = gql_field(
        description="UUID of the purged app config allow-list entry.",
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `purgedId` or `entityId`.",
    )
    purged_id: strawberry.ID = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Global ID of the purged app config allow-list entry.",
        ),
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="UUID of the purged app config allow-list entry.",
        ),
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for updating several allow-list entries, each answered for separately.",
    ),
    name="PartialBulkUpdateAppConfigAllowListsInput",
)
class PartialBulkUpdateAppConfigAllowListsInputGQL(
    PydanticInputMixin[PartialBulkUpdateAppConfigAllowListsInputDTO]
):
    items: list[UpdateAppConfigAllowListInputGQL] = gql_field(
        description="The allow-list entries to update, each with its id and fields."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for purging several allow-list entries, each answered for separately.",
    ),
    name="PartialBulkPurgeAppConfigAllowListsInput",
)
class PartialBulkPurgeAppConfigAllowListsInputGQL(
    PydanticInputMixin[PartialBulkPurgeAppConfigAllowListsInputDTO]
):
    ids: list[UUID] = gql_field(description="IDs of the allow-list entries to purge.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Result of a partial bulk allow-list operation: the entries processed and the ones "
            "that failed."
        ),
    ),
    model=PartialBulkPayload[AppConfigAllowListNode],
    name="PartialBulkAppConfigAllowListsPayload",
)
class PartialBulkAppConfigAllowListsPayloadGQL(
    PydanticOutputMixin[PartialBulkPayload[AppConfigAllowListNode]]
):
    """Payload for partial bulk allow-list mutations."""

    successes: list[AppConfigAllowListGQL] = gql_field(
        description="The allow-list entries processed, as they stood when processed."
    )
    failed: list[PartialBulkFailureGQL] = gql_field(
        description="The allow-list entries not processed, each with the reason."
    )
