"""GraphQL types for model replicas."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from typing import TYPE_CHECKING, Annotated, Any, Self, cast, override
from uuid import UUID

import strawberry
from strawberry import ID, Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.model_deployment.types import ActivenessStatus as CommonActivenessStatus
from ai.backend.common.data.model_deployment.types import LivenessStatus as CommonLivenessStatus
from ai.backend.common.data.model_deployment.types import ReadinessStatus as CommonReadinessStatus
from ai.backend.common.data.model_deployment.types import (
    ReplicaFailureFixableBy as CommonReplicaFailureFixableBy,
)
from ai.backend.common.data.model_deployment.types import RouteSubStatus as CommonRouteSubStatus
from ai.backend.common.dto.manager.v2.deployment.request import (
    ReplicaFilter as ReplicaFilterDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    ReplicaHealthStatusFilter as ReplicaHealthStatusFilterDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    ReplicaOrder as ReplicaOrderDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    ReplicaStatusFilter as ReplicaStatusFilterDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    ReplicaTrafficStatusFilter as ReplicaTrafficStatusFilterDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    ReplicaFailureHintInfo as ReplicaFailureHintInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    ReplicaFailureInfo as ReplicaFailureInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    ReplicaMissingResourceInfo as ReplicaMissingResourceInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    ReplicaNode as ReplicaNodeDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    ReplicaStatusChangedPayload as ReplicaStatusChangedPayloadDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    ReplicaWaitInfo as ReplicaWaitInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment.types import (
    ReplicaOrderField,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.base import (
    DateTimeFilter,
    OrderDirection,
    UUIDFilter,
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
    gql_resolver,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin
from ai.backend.manager.api.gql.session_federation import Session
from ai.backend.manager.api.gql.types import StrawberryGQLContext
from ai.backend.manager.data.deployment.types import (
    RouteHealthStatus,
    RouteStatus,
    RouteTrafficStatus,
)
from ai.backend.manager.errors.deployment import DeploymentRevisionNotFound

from .revision import ModelRevision

if TYPE_CHECKING:
    from ai.backend.manager.api.gql.deployment.types.deployment import ModelDeployment
    from ai.backend.manager.api.gql.session.types import SessionV2GQL

# ========== Enums ==========

ReadinessStatus: type[CommonReadinessStatus] = gql_enum(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description="This enum represents the readiness status of a replica, indicating whether the deployment has been checked and its health state.",
    ),
    CommonReadinessStatus,
    name="ReadinessStatus",
)

LivenessStatus: type[CommonLivenessStatus] = gql_enum(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description="This enum represents the liveness status of a replica, indicating whether the deployment is currently running and able to serve requests.",
    ),
    CommonLivenessStatus,
    name="LivenessStatus",
)

ActivenessStatus: type[CommonActivenessStatus] = gql_enum(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description="This enum represents the activeness status of a replica, indicating whether the deployment is currently active and able to serve requests.",
    ),
    CommonActivenessStatus,
    name="ActivenessStatus",
)

ReplicaStatus: type[RouteStatus] = gql_enum(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description="This enum represents the provisioning status of a replica.",
    ),
    RouteStatus,
    name="ReplicaStatus",
)

TrafficStatus: type[RouteTrafficStatus] = gql_enum(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description="This enum represents the traffic status of a replica.",
    ),
    RouteTrafficStatus,
    name="TrafficStatus",
)

ReplicaHealthStatusGQL: type[RouteHealthStatus] = gql_enum(
    BackendAIGQLMeta(
        added_version="26.4.4",
        description="This enum represents the health check status of a replica.",
    ),
    RouteHealthStatus,
    name="ReplicaHealthStatus",
)

ReplicaSubStatus: type[CommonRouteSubStatus] = gql_enum(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Progress of a replica within its status. PENDING, STARTING and WARMING_UP belong "
            "to PROVISIONING; DRAINING and COOLING_DOWN belong to TERMINATING."
        ),
    ),
    CommonRouteSubStatus,
    name="ReplicaSubStatus",
)

ReplicaFailureFixableBy: type[CommonReplicaFailureFixableBy] = gql_enum(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Who can fix the cause of a replica failure.",
    ),
    CommonReplicaFailureFixableBy,
    name="ReplicaFailureFixableBy",
)


# ========== Failure and Wait ==========


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="One value that explains a replica failure, such as a limit and the measured value.",
    ),
    model=ReplicaFailureHintInfoDTO,
    name="ReplicaFailureHint",
)
class ReplicaFailureHint:
    name: str = gql_field(description="Name of the value.")
    value: str = gql_field(description="The value as text.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Why a replica failed.",
    ),
    model=ReplicaFailureInfoDTO,
    name="ReplicaFailure",
)
class ReplicaFailure:
    code: str | None = gql_field(
        description="Failure code. Null when the failure is not classified."
    )
    fixable_by: ReplicaFailureFixableBy | None = gql_field(
        description="Who can fix the cause. Null when the failure is not classified."
    )
    phase: str = gql_field(description="The route lifecycle phase in which the replica failed.")
    message: str = gql_field(description="What failed.")
    hints: list[ReplicaFailureHint] = gql_field(description="Values that explain the failure.")
    log_tail: str | None = gql_field(
        description="The last lines of the replica container log, masked. Null when not kept."
    )
    occurred_at: datetime = gql_field(description="When the failure was recorded.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="A resource slot with too little capacity to place the replica.",
    ),
    model=ReplicaMissingResourceInfoDTO,
    name="ReplicaMissingResource",
)
class ReplicaMissingResource:
    slot_name: str = gql_field(description="Resource slot name.")
    requested: str = gql_field(description="Amount the replica requests.")
    available: str | None = gql_field(description="Largest amount available. Null when unknown.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Why a provisioning replica is waiting to be placed.",
    ),
    model=ReplicaWaitInfoDTO,
    name="ReplicaWait",
)
class ReplicaWait:
    reason: str = gql_field(description="Why the replica is waiting.")
    missing_resources: list[ReplicaMissingResource] = gql_field(
        description="Resource slots with too little capacity."
    )


# ========== Status Filters ==========


@gql_pydantic_input(
    BackendAIGQLMeta(description="", added_version="25.19.0"),
)
class ReplicaStatusFilter(PydanticInputMixin[ReplicaStatusFilterDTO]):
    in_: list[ReplicaStatus] | None = gql_field(
        description="The in  field.", name="in", default=None
    )
    equals: ReplicaStatus | None = None
    not_in: list[ReplicaStatus] | None = gql_field(
        description="Excludes statuses in the list.", name="notIn", default=None
    )
    not_equals: ReplicaStatus | None = gql_field(
        description="Excludes exact status match.", name="notEquals", default=None
    )


@gql_pydantic_input(
    BackendAIGQLMeta(description="", added_version="25.19.0"),
)
class TrafficStatusFilter(PydanticInputMixin[ReplicaTrafficStatusFilterDTO]):
    in_: list[TrafficStatus] | None = gql_field(
        description="The in  field.", name="in", default=None
    )
    equals: TrafficStatus | None = None
    not_in: list[TrafficStatus] | None = gql_field(
        description="Excludes traffic statuses in the list.", name="notIn", default=None
    )
    not_equals: TrafficStatus | None = gql_field(
        description="Excludes exact traffic status match.", name="notEquals", default=None
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Filter for replica health status.",
        added_version="26.8.0",
    ),
    name="ReplicaHealthStatusFilter",
)
class ReplicaHealthStatusFilterGQL(PydanticInputMixin[ReplicaHealthStatusFilterDTO]):
    in_: list[ReplicaHealthStatusGQL] | None = gql_field(
        description="Health status is in the list.", name="in", default=None
    )
    equals: ReplicaHealthStatusGQL | None = None
    not_in: list[ReplicaHealthStatusGQL] | None = gql_field(
        description="Excludes health statuses in the list.", name="notIn", default=None
    )
    not_equals: ReplicaHealthStatusGQL | None = gql_field(
        description="Excludes exact health status match.", name="notEquals", default=None
    )


# ========== ModelReplica Types ==========


@gql_pydantic_input(
    BackendAIGQLMeta(description="", added_version="25.19.0"),
    name="ReplicaFilter",
)
class ReplicaFilter(PydanticInputMixin[ReplicaFilterDTO]):
    status: ReplicaStatusFilter | None = None
    health_status: ReplicaHealthStatusFilterGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.8.0",
            description="Filter by replica health status.",
        ),
        default=None,
    )
    traffic_status: TrafficStatusFilter | None = None
    created_at: DateTimeFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by replica creation datetime.",
        ),
        default=None,
    )

    field_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(added_version="26.9.0", description="Filter by replica ID."),
        default=None,
    )
    session_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(added_version="26.9.0", description="Filter by session ID."),
        default=None,
    )
    revision_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(added_version="26.9.0", description="Filter by revision ID."),
        default=None,
    )
    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(description="", added_version="25.19.0"),
)
class ReplicaOrderBy(PydanticInputMixin[ReplicaOrderDTO]):
    field: ReplicaOrderField
    direction: OrderDirection = OrderDirection.DESC


@gql_node_type(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description="A single replica instance of a model deployment. Each replica runs in a separate compute session and serves inference requests. Replicas have health status indicators (readiness, liveness, activeness).",
    )
)
class ModelReplica(PydanticNodeMixin[ReplicaNodeDTO]):
    id: NodeID[str]
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the replica.",
        ),
    )
    session_id: ID | None
    revision_id: ID
    deployment_id: ID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="ID of the model deployment this replica belongs to.",
        )
    )
    readiness_status: ReadinessStatus = gql_field(
        description="Whether the replica has been checked and its health state."
    )
    liveness_status: LivenessStatus = gql_field(
        description="Whether the replica is currently running and able to serve requests."
    )
    activeness_status: ActivenessStatus = gql_field(
        description="Whether the replica is actively receiving traffic."
    )
    status: ReplicaStatus = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="Provisioning status of the replica (mirrors the underlying route status).",
        )
    )
    traffic_status: TrafficStatus = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="Traffic status of the replica.",
        )
    )
    health_status: ReplicaHealthStatusGQL = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="Health check status of the replica.",
        )
    )
    created_at: datetime = gql_field(description="Timestamp when the replica was created.")
    sub_status: ReplicaSubStatus | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Progress of the replica within its status.",
        )
    )
    last_transition_at: datetime | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description=(
                "When the replica entered its current status and sub-status. "
                "The creation time until its first transition."
            ),
        )
    )
    failure: ReplicaFailure | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Why the replica failed. Null unless the replica stopped on a failure.",
        )
    )
    wait: ReplicaWait | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Why the provisioning replica is waiting to be placed. Null otherwise.",
        )
    )

    @gql_resolver(
        description="The session associated with the replica. Can be null if the replica is still provisioning.",
        deprecation_reason="Use session_v2 instead.",
    )
    async def session(self, info: Info[StrawberryGQLContext]) -> Session | None:
        if self.session_id is None:
            return None
        # The federated ComputeSessionNode stub is a relay.Node; pass the inner id so
        # Strawberry re-encodes the same global ID the graphene subgraph expects.
        return Session(id=ID(str(UUID(str(self.session_id)))))

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The compute session running this replica.",
        )
    )
    async def session_v2(
        self, info: Info[StrawberryGQLContext]
    ) -> (
        Annotated[
            SessionV2GQL,
            strawberry.lazy("ai.backend.manager.api.gql.session.types"),
        ]
        | None
    ):
        if self.session_id is None:
            return None

        return await info.context.data_loaders.session_loader.load(
            SessionID(UUID(str(self.session_id)))
        )

    @gql_resolver(description="The revision of this entity.")
    async def revision(self, info: Info[StrawberryGQLContext]) -> ModelRevision | None:
        """Resolve revision by ID using DataLoader."""
        result = await info.context.data_loaders.revision_loader.load(
            DeploymentRevisionID(UUID(str(self.revision_id)))
        )
        if result is None:
            raise DeploymentRevisionNotFound(f"Revision not found: {self.revision_id}")
        return result

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="The model deployment this replica belongs to.",
        )
    )
    async def deployment(
        self, info: Info[StrawberryGQLContext]
    ) -> (
        Annotated[
            ModelDeployment,
            strawberry.lazy("ai.backend.manager.api.gql.deployment.types.deployment"),
        ]
        | None
    ):
        return await info.context.data_loaders.deployment_loader.load(
            DeploymentID(UUID(str(self.deployment_id)))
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
        results = await info.context.data_loaders.replica_loader.load_many([
            ReplicaID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


ModelReplicaEdge = Edge[ModelReplica]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description="A Relay-style connection for paginated access to model replicas. Includes total count for UI pagination display.",
    )
)
class ModelReplicaConnection(Connection[ModelReplica]):
    count: int

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="25.19.0", description="Payload for replica status changed event."
    ),
    model=ReplicaStatusChangedPayloadDTO,
)
class ReplicaStatusChangedPayload:
    replica: ModelReplica
