"""Keypair GraphQL Node, Edge, and Connection types."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from typing import TYPE_CHECKING, Annotated, Any, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.user import UserID
from ai.backend.common.dto.manager.v2.keypair.response import KeypairNode
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    gql_added_field,
    gql_added_resolver,
    gql_connection_type,
    gql_field,
    gql_node_type,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin
from ai.backend.manager.api.gql.types import StrawberryGQLContext

if TYPE_CHECKING:
    from ai.backend.manager.api.gql.user.types.node import UserV2GQL


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description=(
            "Keypair entity representing an API access key. "
            "The access_key field serves as the unique identifier. "
            "Secret key and private SSH key are excluded for security reasons."
        ),
    ),
    name="KeyPairV2",
)
class KeyPairGQL(PydanticNodeMixin[KeypairNode]):
    """Keypair entity accessible via Relay Node interface."""

    id: NodeID[str] = gql_field(description="Access key (primary key, used as the Relay Node ID).")
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the keypair.",
        ),
    )
    access_key: str = gql_field(description="The access key string.")
    is_active: bool | None = gql_field(description="Whether the keypair is currently active.")
    is_admin: bool | None = gql_field(description="Whether the keypair has admin privileges.")
    is_default: bool = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Whether this is the owner's default keypair.",
        ),
        default=False,
    )
    created_at: datetime | None = gql_field(description="Timestamp when the keypair was created.")
    modified_at: datetime | None = gql_field(
        description="Timestamp when the keypair was last modified."
    )
    last_used: datetime | None = gql_field(
        description="Timestamp when the keypair was last used for an API call."
    )
    rate_limit: int = gql_field(description="API rate limit (requests per minute).")
    num_queries: int = gql_field(description="Total number of API queries made with this keypair.")
    resource_policy: str = gql_field(
        description="Name of the resource policy assigned to this keypair."
    )
    ssh_public_key: str | None = gql_field(
        description=(
            "The public key of the owner's default SSH keypair, the same for every keypair "
            "of one user."
        ),
        deprecation_reason=(
            f"Deprecated since {NEXT_RELEASE_VERSION}. An SSH keypair belongs to the user, "
            "not to a keypair."
        ),
    )
    user_id: UUID = gql_field(description="UUID of the user who owns this keypair.")

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The user who owns this keypair.",
        )
    )
    async def user(
        self,
        info: Info[StrawberryGQLContext],
    ) -> (
        Annotated[
            UserV2GQL,
            strawberry.lazy("ai.backend.manager.api.gql.user.types.node"),
        ]
        | None
    ):
        return await info.context.data_loaders.user_loader.load(UserID(self.user_id))

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[KeyPairGQL | None]:
        loaders = info.context.data_loaders
        ids = await loaders.keypair_id_by_access_key_loader.load_many(list(node_ids))
        found = [node_id for node_id in ids if node_id is not None]
        by_id = dict(zip(found, await loaders.keypair_by_id_loader.load_many(found), strict=True))
        return [by_id[node_id] if node_id is not None else None for node_id in ids]


KeyPairEdge = Edge[KeyPairGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description=(
            "Paginated connection for keypair records. "
            "Provides relay-style cursor-based pagination. "
            "Use 'edges' to access individual records with cursor information."
        ),
    )
)
class KeyPairConnection(Connection[KeyPairGQL]):
    """Paginated connection for keypair records."""

    count: int = gql_field(
        description="Total number of keypair records matching the query criteria."
    )

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count
