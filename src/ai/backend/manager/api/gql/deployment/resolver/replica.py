"""Replica resolver functions."""

from __future__ import annotations

from collections.abc import AsyncGenerator

from strawberry import ID, Info
from strawberry.relay import PageInfo

from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.dto.manager.v2.deployment.request import SearchReplicasInput
from ai.backend.common.events.event_types.schedule.broadcast import (
    ReplicaStatusChangedBroadcastEvent,
)
from ai.backend.common.events.hub.propagators.bypass import AsyncBypassPropagator
from ai.backend.common.events.types import EventDomain
from ai.backend.manager.api.gql.base import encode_cursor, resolve_field_id
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    gql_root_field,
    gql_subscription,
)
from ai.backend.manager.api.gql.deployment.types.replica import (
    ModelReplica,
    ModelReplicaConnection,
    ModelReplicaEdge,
    ReplicaFilter,
    ReplicaOrderBy,
    ReplicaStatusChangedPayload,
)
from ai.backend.manager.api.gql.types import StrawberryGQLContext

# Query resolvers


@gql_root_field(
    BackendAIGQLMeta(
        added_version="25.16.0",
        description="List replicas with optional filtering and pagination (admin, all deployments).",
    )
)
async def replicas(
    info: Info[StrawberryGQLContext],
    filter: ReplicaFilter | None = None,
    order_by: list[ReplicaOrderBy] | None = None,
    before: str | None = None,
    after: str | None = None,
    first: int | None = None,
    last: int | None = None,
    limit: int | None = None,
    offset: int | None = None,
) -> ModelReplicaConnection | None:
    """List replicas with optional filtering and pagination (admin, all deployments)."""
    pydantic_filter = filter.to_pydantic() if filter else None
    pydantic_order = [o.to_pydantic() for o in order_by] if order_by else None
    payload = await info.context.adapters.deployment.admin_search_replicas(
        SearchReplicasInput(
            filter=pydantic_filter,
            order=pydantic_order,
            first=first,
            after=after,
            last=last,
            before=before,
            limit=limit,
            offset=offset,
        )
    )
    nodes = [ModelReplica.from_pydantic(item) for item in payload.items]
    edges = [ModelReplicaEdge(node=node, cursor=encode_cursor(node.id)) for node in nodes]
    return ModelReplicaConnection(
        count=payload.total_count,
        edges=edges,
        page_info=PageInfo(
            has_next_page=payload.has_next_page,
            has_previous_page=payload.has_previous_page,
            start_cursor=edges[0].cursor if edges else None,
            end_cursor=edges[-1].cursor if edges else None,
        ),
    )


@gql_root_field(
    BackendAIGQLMeta(added_version="25.16.0", description="Get a specific replica by ID.")
)
async def replica(id: ID, info: Info[StrawberryGQLContext]) -> ModelReplica | None:
    """Get a specific replica by ID."""
    replica_id = resolve_field_id(id, ReplicaID)
    node = await info.context.adapters.deployment.get_replica(replica_id)
    if node is None:
        return None
    return ModelReplica.from_pydantic(node)


# Subscription resolvers


@gql_subscription(
    BackendAIGQLMeta(added_version="25.16.0", description="Subscribe to replica status changes.")
)
async def replica_status_changed(
    revision_id: ID,
    info: Info[StrawberryGQLContext],
) -> AsyncGenerator[ReplicaStatusChangedPayload]:
    """Subscribe to status changes of the replicas of a revision.

    Requires the caller to be able to read the revision.
    """
    revision_uuid = resolve_field_id(revision_id, DeploymentRevisionID)
    # Reading a revision's replicas is reading the revision, so the same
    # entity read answers whether this caller may subscribe at all.
    await info.context.adapters.deployment.get_revision(revision_uuid)

    event_hub = info.context.event_hub
    propagator = AsyncBypassPropagator()
    try:
        event_hub.register_event_propagator(
            propagator, aliases=[(EventDomain.MODEL_ROUTE, str(revision_uuid))]
        )
        async for event in propagator.receive():
            if not isinstance(event, ReplicaStatusChangedBroadcastEvent):
                continue
            node = await info.context.adapters.deployment.get_replica(event.replica_id)
            if node is None:
                continue
            yield ReplicaStatusChangedPayload(replica=ModelReplica.from_pydantic(node))
    finally:
        event_hub.unregister_event_propagator(propagator.id())
