"""GraphQL types for login client type."""

from __future__ import annotations

from collections.abc import Iterable
from enum import StrEnum
from typing import Any, Self, override
from uuid import UUID

import strawberry
from strawberry import UNSET, Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.login_client_type import LoginClientTypeID
from ai.backend.common.dto.manager.v2.common import PartialBulkPayload
from ai.backend.common.dto.manager.v2.login_client_type.request import (
    CreateLoginClientTypeInput as CreateLoginClientTypeInputDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.request import (
    LoginClientTypeFilter as LoginClientTypeFilterDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.request import (
    LoginClientTypeOrder as LoginClientTypeOrderDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.request import (
    PartialBulkPurgeLoginClientTypesInput as PartialBulkPurgeLoginClientTypesInputDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.request import (
    PartialBulkUpdateLoginClientTypeItemInput as PartialBulkUpdateLoginClientTypeItemInputDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.request import (
    PartialBulkUpdateLoginClientTypesInput as PartialBulkUpdateLoginClientTypesInputDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.request import (
    UpdateLoginClientTypeInput as UpdateLoginClientTypeInputDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.response import (
    CreateLoginClientTypePayload as CreateLoginClientTypePayloadDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.response import (
    DeleteLoginClientTypePayload as DeleteLoginClientTypePayloadDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.response import (
    LoginClientTypeNode,
)
from ai.backend.common.dto.manager.v2.login_client_type.response import (
    PurgeLoginClientTypePayload as PurgeLoginClientTypePayloadDTO,
)
from ai.backend.common.dto.manager.v2.login_client_type.response import (
    UpdateLoginClientTypePayload as UpdateLoginClientTypePayloadDTO,
)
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
    "CreateLoginClientTypeInputGQL",
    "CreateLoginClientTypePayloadGQL",
    "DeleteLoginClientTypePayloadGQL",
    "LoginClientTypeConnection",
    "LoginClientTypeEdge",
    "LoginClientTypeFilterGQL",
    "LoginClientTypeGQL",
    "LoginClientTypeOrderByGQL",
    "LoginClientTypeOrderFieldGQL",
    "PartialBulkLoginClientTypesPayloadGQL",
    "PartialBulkPurgeLoginClientTypesInputGQL",
    "PartialBulkUpdateLoginClientTypeItemInputGQL",
    "PartialBulkUpdateLoginClientTypesInputGQL",
    "PurgeLoginClientTypePayloadGQL",
    "UpdateLoginClientTypeInputGQL",
    "UpdateLoginClientTypePayloadGQL",
)


# ---------------------------------------------------------------------------
# Node / Edge / Connection
# ---------------------------------------------------------------------------


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="A registered login client type that the auth flow can attribute sessions to.",
    ),
    name="LoginClientType",
)
class LoginClientTypeGQL(PydanticNodeMixin[LoginClientTypeNode]):
    id: NodeID[str] = gql_field(
        description="Relay-style global node identifier for the login client type."
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the login client type.",
        ),
    )
    name: str = gql_field(description="Unique login client type name (e.g. 'core', 'webui').")
    description: str | None = gql_field(description="Optional administrator-facing description.")

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[LoginClientTypeGQL | None]:
        return await info.context.data_loaders.login_client_type_loader.load_many([
            LoginClientTypeID(UUID(nid)) for nid in node_ids
        ])


LoginClientTypeEdge = Edge[LoginClientTypeGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Paginated connection for login client type records.",
    ),
)
class LoginClientTypeConnection(Connection[LoginClientTypeGQL]):
    count: int = gql_field(
        description="Total number of login client type records matching the query criteria."
    )

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


# ---------------------------------------------------------------------------
# Filter / OrderBy
# ---------------------------------------------------------------------------


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Filter input for querying login client types.",
        added_version="26.4.2",
    ),
    name="LoginClientTypeFilter",
)
class LoginClientTypeFilterGQL(PydanticInputMixin[LoginClientTypeFilterDTO]):
    name: StringFilter | None = gql_field(description="Filter by name.", default=None)
    description: StringFilter | None = gql_field(description="Filter by description.", default=None)
    created_at: DateTimeFilter | None = gql_field(
        description="Filter by creation datetime.", default=None
    )
    modified_at: DateTimeFilter | None = gql_field(
        description="Filter by last modification datetime.", default=None
    )
    entity_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by login client type ID."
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
        added_version="26.4.2",
        description="Fields available for ordering login client type results.",
    ),
    name="LoginClientTypeOrderField",
)
class LoginClientTypeOrderFieldGQL(StrEnum):
    NAME = "name"
    CREATED_AT = "created_at"
    MODIFIED_AT = "modified_at"


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Specifies ordering for login client type results.",
        added_version="26.4.2",
    ),
    name="LoginClientTypeOrderBy",
)
class LoginClientTypeOrderByGQL(PydanticInputMixin[LoginClientTypeOrderDTO]):
    field: LoginClientTypeOrderFieldGQL = gql_field(description="The field to order by.")
    direction: OrderDirection = gql_field(
        description="Sort direction.", default=OrderDirection.DESC
    )


# ---------------------------------------------------------------------------
# Mutation inputs / payloads
# ---------------------------------------------------------------------------


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for creating a new login client type.",
        added_version="26.4.2",
    ),
    name="CreateLoginClientTypeInput",
)
class CreateLoginClientTypeInputGQL(PydanticInputMixin[CreateLoginClientTypeInputDTO]):
    name: str = gql_field(description="Unique login client type name.")
    description: str | None = gql_field(
        default=None, description="Optional description shown to administrators."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Payload for login client type creation.",
    ),
    model=CreateLoginClientTypePayloadDTO,
    name="CreateLoginClientTypePayload",
)
class CreateLoginClientTypePayloadGQL(PydanticOutputMixin[CreateLoginClientTypePayloadDTO]):
    login_client_type: LoginClientTypeGQL = gql_field(description="The created login client type.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description=(
            "Input for updating a login client type. Both fields are optional for partial update."
        ),
        added_version="26.4.2",
    ),
    name="UpdateLoginClientTypeInput",
)
class UpdateLoginClientTypeInputGQL(PydanticInputMixin[UpdateLoginClientTypeInputDTO]):
    name: str | None = gql_field(default=UNSET, description="Updated name.")
    description: str | None = gql_field(
        default=UNSET,
        description="Updated description. Pass null to clear, omit to leave unchanged.",
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Payload for login client type update.",
    ),
    model=UpdateLoginClientTypePayloadDTO,
    name="UpdateLoginClientTypePayload",
)
class UpdateLoginClientTypePayloadGQL(PydanticOutputMixin[UpdateLoginClientTypePayloadDTO]):
    login_client_type: LoginClientTypeGQL = gql_field(description="The updated login client type.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Payload for login client type deletion.",
    ),
    model=DeleteLoginClientTypePayloadDTO,
    name="DeleteLoginClientTypePayload",
)
class DeleteLoginClientTypePayloadGQL(PydanticOutputMixin[DeleteLoginClientTypePayloadDTO]):
    id: str = gql_field(description="UUID of the deleted login client type.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Payload for login client type purge.",
    ),
    model=PurgeLoginClientTypePayloadDTO,
    name="PurgeLoginClientTypePayload",
)
class PurgeLoginClientTypePayloadGQL(PydanticOutputMixin[PurgeLoginClientTypePayloadDTO]):
    id: UUID = gql_field(
        description="UUID of the purged login client type.",
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `purgedId` or `entityId`.",
    )
    purged_id: strawberry.ID = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Global ID of the purged login client type.",
        ),
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="UUID of the purged login client type."
        ),
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="One login client type of a partial bulk update and the fields to update on it.",
    ),
    name="PartialBulkUpdateLoginClientTypeItemInput",
)
class PartialBulkUpdateLoginClientTypeItemInputGQL(
    PydanticInputMixin[PartialBulkUpdateLoginClientTypeItemInputDTO]
):
    id: UUID = gql_field(description="ID of the login client type to update.")
    input: UpdateLoginClientTypeInputGQL = gql_field(
        description="Fields to update on the login client type."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for updating several login client types, each answered for separately.",
    ),
    name="PartialBulkUpdateLoginClientTypesInput",
)
class PartialBulkUpdateLoginClientTypesInputGQL(
    PydanticInputMixin[PartialBulkUpdateLoginClientTypesInputDTO]
):
    items: list[PartialBulkUpdateLoginClientTypeItemInputGQL] = gql_field(
        description="The login client types to update, each with its fields."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for purging several login client types, each answered for separately.",
    ),
    name="PartialBulkPurgeLoginClientTypesInput",
)
class PartialBulkPurgeLoginClientTypesInputGQL(
    PydanticInputMixin[PartialBulkPurgeLoginClientTypesInputDTO]
):
    ids: list[UUID] = gql_field(description="IDs of the login client types to purge.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Result of a partial bulk login client type operation: the login client types "
            "processed and the ones that failed."
        ),
    ),
    model=PartialBulkPayload[LoginClientTypeNode],
    name="PartialBulkLoginClientTypesPayload",
)
class PartialBulkLoginClientTypesPayloadGQL(
    PydanticOutputMixin[PartialBulkPayload[LoginClientTypeNode]]
):
    """Payload for partial bulk login client type mutations."""

    successes: list[LoginClientTypeGQL] = gql_field(
        description="The login client types processed, as they were left."
    )
    failed: list[PartialBulkFailureGQL] = gql_field(
        description="The login client types not processed, each with the reason."
    )
