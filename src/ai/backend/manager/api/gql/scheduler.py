from __future__ import annotations

import logging
import uuid
from collections.abc import AsyncGenerator
from enum import StrEnum

import strawberry
from strawberry import Info

from ai.backend.common.dto.manager.v2.scheduler import (
    ComputeScheduleInput,
    ComputeScheduleKernelResourceInput,
    ComputeScheduleKernelResultInfo,
    ComputeSchedulePayload,
    SchedulingBroadcastEventPayloadNode,
    SchedulingStatusDTO,
    UnschedulableReasonHintInfo,
)
from ai.backend.common.events.event_types.session.broadcast import SchedulingBroadcastEvent
from ai.backend.common.events.hub.propagators.bypass import AsyncBypassPropagator
from ai.backend.common.events.types import EventDomain
from ai.backend.common.types import SessionId
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.api.gql.common_types import (
    ResourceSlotEntryGQL,
    ResourceSlotEntryInputGQL,
)
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    PydanticInputMixin,
    gql_enum,
    gql_field,
    gql_pydantic_input,
    gql_pydantic_type,
    gql_resolver,
    gql_root_field,
    gql_subscription,
)
from ai.backend.manager.api.gql.session.types import SessionClusterModeGQL
from ai.backend.manager.api.gql.session_options.types import AgentSelectionPolicyGQL
from ai.backend.manager.api.gql.types import StrawberryGQLContext
from ai.backend.manager.errors.kernel import InvalidSessionId

from .session_federation import Session

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


@gql_enum(
    BackendAIGQLMeta(added_version="24.3.0", description="Status of session scheduling transitions")
)
class SchedulingStatus(StrEnum):
    """
    Enum representing session scheduling status transitions.
    Subset of SessionStatus focusing on scheduling-relevant states.
    """

    PENDING = "PENDING"
    SCHEDULED = "SCHEDULED"
    PREPARING = "PREPARING"
    PULLING = "PULLING"
    PREPARED = "PREPARED"
    CREATING = "CREATING"
    RUNNING = "RUNNING"
    TERMINATING = "TERMINATING"
    TERMINATED = "TERMINATED"
    CANCELLED = "CANCELLED"
    ERROR = "ERROR"


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="25.15.0",
        description="Scheduling event broadcast payload.",
    ),
    model=SchedulingBroadcastEventPayloadNode,
    name="SchedulingBroadcastEventPayload",
)
class SchedulingBroadcastEventPayloadGQL:
    """Payload for scheduling broadcast events.

    Represents a status transition during session scheduling.
    """

    session_id: strawberry.ID
    status_transition: SchedulingStatus
    reason: str

    @gql_resolver(
        description="The session ID associated with the replica. This can be null right after replica creation."
    )
    async def session(self, info: Info[StrawberryGQLContext]) -> Session | None:
        # The federated ComputeSessionNode stub is a relay.Node; pass the inner id so
        # Strawberry re-encodes the same global ID the graphene subgraph expects.
        return Session(id=strawberry.ID(str(self.session_id)))


@gql_subscription(
    BackendAIGQLMeta(
        added_version="25.15.0",
        description=(
            "Subscribe to real-time scheduling events for a specific session. "
            "Streams status transition events during the session lifecycle "
            "(PENDING → SCHEDULED → PREPARING → RUNNING → TERMINATED)."
        ),
    )
)
async def scheduling_events_by_session(
    session_id: strawberry.ID,
    info: Info[StrawberryGQLContext],
) -> AsyncGenerator[SchedulingBroadcastEventPayloadGQL]:
    """Subscribe to scheduling events for a specific session.

    Streams status transition events for a session during its lifecycle,
    such as PENDING -> SCHEDULED -> PREPARING -> RUNNING -> TERMINATED.

    Args:
        session_id: The UUID of the session to monitor
        info: GraphQL context containing user information and services

    Yields:
        SchedulingBroadcastEventPayloadGQL: Event payloads for each status transition

    Requires:
        - User must own the session or have admin/superadmin permissions
    """
    # Parse session_id
    try:
        session_uuid = SessionId(uuid.UUID(session_id))
    except (ValueError, AttributeError) as e:
        raise InvalidSessionId(f"Invalid session ID format: {session_id}") from e

    # Reading a session's scheduling events is reading the session, so the same
    # entity read answers whether this caller may subscribe at all.
    await info.context.adapters.session.get(session_uuid)

    event_hub = info.context.event_hub
    propagator = AsyncBypassPropagator()
    try:
        event_hub.register_event_propagator(
            propagator, aliases=[(EventDomain.SESSION, str(session_uuid))]
        )

        # Stream events from propagator
        async for event in propagator.receive():
            if isinstance(event, SchedulingBroadcastEvent):
                try:
                    status_dto = SchedulingStatusDTO(event.status_transition)
                except ValueError:
                    log.warning(
                        "unknown scheduling status transition",
                        status_transition=str(event.status_transition),
                    )
                    status_dto = SchedulingStatusDTO.ERROR
                dto = SchedulingBroadcastEventPayloadNode(
                    session_id=str(event.session_id),
                    status_transition=status_dto,
                    reason=event.reason,
                )
                yield SchedulingBroadcastEventPayloadGQL.from_pydantic(dto)  # ty: ignore[missing-attribute]
    finally:
        # Unregister propagator when subscription ends
        event_hub.unregister_event_propagator(propagator.id())


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description=(
            "Per-kernel resource request for a compute-schedule. The image is "
            "optional when a resource-group default supplies it downstream."
        ),
    ),
    name="ComputeScheduleKernelResourceInput",
)
class ComputeScheduleKernelResourceInputGQL(PydanticInputMixin[ComputeScheduleKernelResourceInput]):
    image_id: strawberry.ID | None = None
    resources: list[ResourceSlotEntryInputGQL] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Compute a session's scheduling against a resource group without provisioning.",
    ),
    name="ComputeScheduleInput",
)
class ComputeScheduleInputGQL(PydanticInputMixin[ComputeScheduleInput]):
    kernels: list[ComputeScheduleKernelResourceInputGQL]
    cluster_mode: SessionClusterModeGQL
    resource_group_id: strawberry.ID
    designated_agent_ids: list[str] | None = gql_field(
        default=None,
        description=(
            "Restrict the fitting check to these agents, with the same "
            "semantics as the scheduling path. Null means no restriction."
        ),
    )
    agent_selection_policy: AgentSelectionPolicyGQL | None = gql_field(
        default=None,
        description=(
            "How designated agents are enforced (STRICT fails without "
            "capacity, PREFERRED falls back). Null inherits the resource "
            "group default."
        ),
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description=(
            "What the caller could change so an unschedulable kernel would fit. "
            "Present only when the kernel could not be scheduled."
        ),
    ),
    model=UnschedulableReasonHintInfo,
    name="UnschedulableReasonHint",
)
class UnschedulableReasonHintGQL:
    required_reduction: list[ResourceSlotEntryGQL] | None


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description=(
            "Compute-schedule outcome for a single kernel. Results correspond positionally "
            "to the requested kernels."
        ),
    ),
    model=ComputeScheduleKernelResultInfo,
    name="ComputeScheduleKernelResult",
)
class ComputeScheduleKernelResultGQL:
    requested_slots: list[ResourceSlotEntryGQL]
    requested_architecture: str
    success: bool
    reason_hint: UnschedulableReasonHintGQL | None


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Result of a compute-schedule request.",
    ),
    model=ComputeSchedulePayload,
    name="ComputeSchedulePayload",
)
class ComputeSchedulePayloadGQL:
    results: list[ComputeScheduleKernelResultGQL]


@gql_root_field(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description=(
            "Compute whether a session could be created on a resource group, "
            "without actually provisioning it. Checks each kernel's resource "
            "request against the group's agents and returns per-kernel admission "
            "outcomes, with hints on what to reduce for kernels that do not fit."
        ),
    )
)
async def compute_schedule(
    input: ComputeScheduleInputGQL,
    info: Info[StrawberryGQLContext],
) -> ComputeSchedulePayloadGQL | None:
    payload = await info.context.adapters.session.compute_schedule(input.to_pydantic())
    result: ComputeSchedulePayloadGQL = ComputeSchedulePayloadGQL.from_pydantic(payload)  # ty: ignore[missing-attribute]
    return result
