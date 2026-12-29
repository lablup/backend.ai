"""Label GQL Node, Edge, and Connection types."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from typing import TYPE_CHECKING, Annotated, Any, Self, cast, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.entity_label import EntityLabelID
from ai.backend.common.data.entity.types import EntityType, RuntimeEntityID
from ai.backend.common.dto.manager.v2.entity_label.response import EntityLabelNode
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
    from ai.backend.manager.api.gql.rbac.types.entity_node import EntityNodeGQL

__all__ = (
    "EntityLabelConnection",
    "EntityLabelEdge",
    "EntityLabelGQL",
)


@gql_node_type(
    BackendAIGQLMeta(
        description="One `key=value` label and the entity carrying it.",
        added_version="26.9.0",
    ),
    name="EntityLabel",
)
class EntityLabelGQL(PydanticNodeMixin[EntityLabelNode]):
    id: NodeID[str] = gql_field(description="Label UUID (primary key).")
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the entity label.",
        ),
    )
    entity_type: str = gql_field(description="Type of the labeled entity.")
    entity_id: UUID = gql_field(description="ID of the labeled entity.")
    key: str = gql_field(description="Label key.")
    value: str = gql_field(description="Label value.")
    created_at: datetime = gql_field(description="When the label was first put on the entity.")
    updated_at: datetime = gql_field(description="When the label's value was last replaced.")

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="The labeled entity.",
        )
    )
    async def entity(
        self,
        *,
        info: Info[StrawberryGQLContext],
    ) -> (
        Annotated[
            EntityNodeGQL,
            strawberry.lazy("ai.backend.manager.api.gql.rbac.types.entity_node"),
        ]
        | None
    ):
        return await info.context.data_loaders.entity_node_loader.load(
            RuntimeEntityID(EntityType(self.entity_type), self.entity_id)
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
        results = await info.context.data_loaders.entity_label_loader.load_many([
            EntityLabelID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


EntityLabelEdge = Edge[EntityLabelGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        description="Paginated connection for label records.",
        added_version="26.9.0",
    ),
)
class EntityLabelConnection(Connection[EntityLabelGQL]):
    count: int = gql_field(description="Total number of label records matching the query criteria.")

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count
