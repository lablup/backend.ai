"""Access token GraphQL types for model deployment."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from typing import Any, Self, cast, override
from uuid import UUID

from strawberry import ID, Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.deployment_token import DeploymentTokenID
from ai.backend.common.dto.manager.v2.common import PartialBulkPayload
from ai.backend.common.dto.manager.v2.deployment.request import (
    AccessTokenFilter as AccessTokenFilterDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    AccessTokenOrder as AccessTokenOrderDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    CreateAccessTokenInput as CreateAccessTokenInputDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    DeleteAccessTokenInput as DeleteAccessTokenInputDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    PartialBulkPurgeAccessTokensInput as PartialBulkPurgeAccessTokensInputDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    AccessTokenNode as AccessTokenNodeDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    CreateAccessTokenPayload as CreateAccessTokenPayloadDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    DeleteAccessTokenPayload as DeleteAccessTokenPayloadDTO,
)
from ai.backend.common.dto.manager.v2.deployment.types import (
    AccessTokenOrderField,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.base import (
    DateTimeFilter,
    OrderDirection,
    UUIDFilter,
)
from ai.backend.manager.api.gql.common_types import PartialBulkFailureGQL
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    PydanticInputMixin,
    gql_added_field,
    gql_connection_type,
    gql_field,
    gql_node_type,
    gql_pydantic_input,
    gql_pydantic_type,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin, PydanticOutputMixin
from ai.backend.manager.api.gql.types import StrawberryGQLContext


@gql_pydantic_input(
    BackendAIGQLMeta(description="", added_version="25.16.0"),
    name="AccessTokenFilter",
)
class AccessTokenFilter(PydanticInputMixin[AccessTokenFilterDTO]):
    """Filter for access tokens."""

    expires_at: DateTimeFilter | None = None
    created_at: DateTimeFilter | None = None

    field_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(added_version="26.9.0", description="Filter by access token ID."),
        default=None,
    )
    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(description="", added_version="25.16.0"),
)
class AccessTokenOrderBy(PydanticInputMixin[AccessTokenOrderDTO]):
    field: AccessTokenOrderField
    direction: OrderDirection = OrderDirection.DESC


@gql_node_type(
    BackendAIGQLMeta(added_version="25.16.0", description="An access token for model deployment.")
)
class AccessToken(PydanticNodeMixin[AccessTokenNodeDTO]):
    id: NodeID[str]
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the access token.",
        ),
    )
    token: str = gql_field(description="The access token.")
    created_at: datetime = gql_field(description="The creation timestamp of the access token.")
    expires_at: datetime | None = gql_field(
        description="The expiration timestamp of the access token."
    )

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[Self | None]:
        results = await info.context.data_loaders.access_token_loader.load_many([
            DeploymentTokenID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


AccessTokenEdge = Edge[AccessToken]


@gql_connection_type(
    BackendAIGQLMeta(added_version="25.16.0", description="Connection for access tokens.")
)
class AccessTokenConnection(Connection[AccessToken]):
    count: int

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for creating an access token for a model deployment.",
        added_version="25.16.0",
    ),
)
class CreateAccessTokenInput(PydanticInputMixin[CreateAccessTokenInputDTO]):
    model_deployment_id: ID = gql_field(
        description="The ID of the model deployment for which the access token is created."
    )
    expires_at: datetime = gql_field(
        description=(
            "The expiration timestamp of the access token. Required — callers must "
            "decide the token lifetime themselves."
        )
    )


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="25.16.0", description="Payload for creating an access token."),
    model=CreateAccessTokenPayloadDTO,
)
class CreateAccessTokenPayload:
    access_token: AccessToken


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for deleting an access token.",
        added_version="26.4.4",
    ),
)
class DeleteAccessTokenInput(PydanticInputMixin[DeleteAccessTokenInputDTO]):
    id: ID = gql_field(description="The ID of the access token to delete.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.4.4", description="Payload for deleting an access token."),
    model=DeleteAccessTokenPayloadDTO,
)
class DeleteAccessTokenPayload:
    id: UUID


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION, description="Payload for access token purge."
    ),
    model=DeleteAccessTokenPayloadDTO,
    name="PurgeAccessTokenPayload",
)
class PurgeAccessTokenPayload(PydanticOutputMixin[DeleteAccessTokenPayloadDTO]):
    purged_id: ID = gql_field(description="Global ID of the purged access token.")
    field_id: UUID = gql_field(description="UUID of the purged access token.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Input for permanently removing several access tokens, each answered for separately."
        ),
    ),
    name="PartialBulkPurgeAccessTokensInput",
)
class PartialBulkPurgeAccessTokensInput(PydanticInputMixin[PartialBulkPurgeAccessTokensInputDTO]):
    ids: list[UUID] = gql_field(description="IDs of the access tokens to purge.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Result of a partial bulk access token operation: the tokens processed and the ones "
            "that failed."
        ),
    ),
    model=PartialBulkPayload[AccessTokenNodeDTO],
    name="PartialBulkAccessTokensPayload",
)
class PartialBulkAccessTokensPayload(PydanticOutputMixin[PartialBulkPayload[AccessTokenNodeDTO]]):
    successes: list[AccessToken] = gql_field(
        description="The tokens processed, as they stood before removal."
    )
    failed: list[PartialBulkFailureGQL] = gql_field(
        description="The tokens not processed, each with the reason."
    )
