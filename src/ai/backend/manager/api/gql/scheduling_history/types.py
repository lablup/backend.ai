"""GraphQL types, filters, and inputs for scheduling history."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from enum import StrEnum
from typing import TYPE_CHECKING, Annotated, Self, cast, override
from uuid import UUID

import strawberry
from strawberry import ID, Info
from strawberry.relay import NodeID

from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_history import DeploymentHistoryID
from ai.backend.common.data.entity.kernel_scheduling_history import KernelSchedulingHistoryID
from ai.backend.common.data.entity.replica_group_history import ReplicaGroupHistoryID
from ai.backend.common.data.entity.route_history import RouteHistoryID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.session_scheduling_history import (
    SessionSchedulingHistoryID,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    DeploymentHistoryFilter as DeploymentHistoryFilterDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    DeploymentHistoryOrder as DeploymentHistoryOrderDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    KernelHistoryFilter as KernelHistoryFilterDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    KernelHistoryOrder as KernelHistoryOrderDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    ReplicaGroupHistoryFilter as ReplicaGroupHistoryFilterDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    ReplicaGroupHistoryOrder as ReplicaGroupHistoryOrderDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    RouteHistoryFilter as RouteHistoryFilterDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    RouteHistoryOrder as RouteHistoryOrderDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    SchedulingResultFilter as SchedulingResultFilterDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    SessionHistoryFilter as SessionHistoryFilterDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.request import (
    SessionHistoryOrder as SessionHistoryOrderDTO,
)
from ai.backend.common.dto.manager.v2.scheduling_history.response import (
    DeploymentHistoryNode,
    KernelHistoryNode,
    ReplicaGroupHistoryNode,
    RouteHistoryNode,
    SessionHistoryNode,
)
from ai.backend.common.dto.manager.v2.scheduling_history.types import (
    DeploymentHistoryScopeDTO,
    KernelHistoryScopeDTO,
    ReplicaGroupHistoryScopeDTO,
    RouteHistoryScopeDTO,
    SessionHistoryScopeDTO,
    SubStepResultInfo,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.base import (
    DateTimeFilter,
    OrderDirection,
    StringFilter,
    UUIDFilter,
    UUIDScopeGQL,
)
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    gql_added_field,
    gql_added_resolver,
    gql_enum,
    gql_field,
    gql_node_type,
    gql_pydantic_input,
    gql_pydantic_type,
    gql_resolver,
)
from ai.backend.manager.api.gql.pydantic_compat import (
    PydanticInputMixin,
    PydanticNodeMixin,
    PydanticOutputMixin,
)
from ai.backend.manager.api.gql.types import StrawberryGQLContext

if TYPE_CHECKING:
    from ai.backend.manager.api.gql.deployment.types.deployment import ModelDeployment
    from ai.backend.manager.api.gql.deployment.types.route import Route
    from ai.backend.manager.api.gql.session.types import SessionV2GQL

__all__ = (
    # Enums
    "SchedulingResultGQL",
    # Filter wrappers
    "SchedulingResultFilterGQL",
    "SessionSchedulingHistoryOrderField",
    "KernelSchedulingHistoryOrderFieldGQL",
    "DeploymentHistoryOrderField",
    "ReplicaGroupHistoryCategoryGQL",
    "ReplicaGroupHistoryOrderFieldGQL",
    "RouteHistoryOrderField",
    # Types
    "SubStepResultGQL",
    "SessionSchedulingHistory",
    "KernelSchedulingHistoryGQL",
    "DeploymentHistory",
    "ReplicaGroupHistoryGQL",
    "RouteHistory",
    # Filters
    "SessionSchedulingHistoryFilter",
    "SessionSchedulingHistoryOrderBy",
    "KernelSchedulingHistoryFilterGQL",
    "KernelSchedulingHistoryOrderByGQL",
    "DeploymentHistoryFilter",
    "DeploymentHistoryOrderBy",
    "ReplicaGroupHistoryFilterGQL",
    "ReplicaGroupHistoryOrderByGQL",
    "RouteHistoryFilter",
    "RouteHistoryOrderBy",
    # Scope types (added in 26.2.0)
    "SessionScope",
    "KernelScopeGQL",
    "DeploymentScope",
    "ReplicaGroupHistoryScopeGQL",
    "RouteScope",
)


# Enums


@gql_enum(
    BackendAIGQLMeta(added_version="26.3.0", description="Scheduling result status"),
    name="SchedulingResult",
)
class SchedulingResultGQL(StrEnum):
    SUCCESS = "SUCCESS"
    FAILURE = "FAILURE"
    STALE = "STALE"
    NEED_RETRY = "NEED_RETRY"
    EXPIRED = "EXPIRED"
    GIVE_UP = "GIVE_UP"
    SKIPPED = "SKIPPED"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Fields available for ordering session scheduling history",
    )
)
class SessionSchedulingHistoryOrderField(StrEnum):
    CREATED_AT = "created_at"
    UPDATED_AT = "updated_at"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Fields available for ordering kernel scheduling history",
    ),
    name="KernelSchedulingHistoryOrderField",
)
class KernelSchedulingHistoryOrderFieldGQL(StrEnum):
    CREATED_AT = "created_at"
    UPDATED_AT = "updated_at"
    PHASE = "phase"
    FROM_STATUS = "from_status"
    TO_STATUS = "to_status"
    RESULT = "result"
    ATTEMPTS = "attempts"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Fields available for ordering deployment history",
    )
)
class DeploymentHistoryOrderField(StrEnum):
    CREATED_AT = "created_at"
    UPDATED_AT = "updated_at"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.3.0", description="Fields available for ordering route history"
    )
)
class RouteHistoryOrderField(StrEnum):
    CREATED_AT = "created_at"
    UPDATED_AT = "updated_at"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Handler category that produced a replica-group history row",
    ),
    name="ReplicaGroupHistoryCategory",
)
class ReplicaGroupHistoryCategoryGQL(StrEnum):
    LIFECYCLE = "lifecycle"
    SCALING = "scaling"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Fields available for ordering replica-group scheduling history",
    ),
    name="ReplicaGroupHistoryOrderField",
)
class ReplicaGroupHistoryOrderFieldGQL(StrEnum):
    CREATED_AT = "created_at"
    UPDATED_AT = "updated_at"
    PHASE = "phase"
    FROM_STATUS = "from_status"
    TO_STATUS = "to_status"
    RESULT = "result"
    ATTEMPTS = "attempts"


# Types


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Sub-step result in scheduling history.",
    ),
    model=SubStepResultInfo,
    # Keep the original GQL type name to avoid breaking existing clients.
    # Before the Pydantic migration (34af67f180), @strawberry.type without
    # an explicit name exposed the class name "SubStepResultGQL" as-is.
    name="SubStepResultGQL",
)
class SubStepResultGQL(PydanticOutputMixin[SubStepResultInfo]):
    step: str
    result: SchedulingResultGQL
    error_code: str | None
    message: str | None
    started_at: datetime | None
    ended_at: datetime | None


@gql_node_type(
    BackendAIGQLMeta(added_version="26.3.0", description="Session scheduling history record.")
)
class SessionSchedulingHistory(PydanticNodeMixin[SessionHistoryNode]):
    id: NodeID[str]
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the session scheduling history record.",
        ),
    )
    session_id: ID
    phase: str
    from_status: str | None
    to_status: str | None
    result: SchedulingResultGQL
    error_code: str | None
    message: str | None
    sub_steps: list[SubStepResultGQL]
    attempts: int
    created_at: datetime
    updated_at: datetime

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The session this history record belongs to.",
        )
    )
    async def session(
        self,
        info: Info[StrawberryGQLContext],
    ) -> (
        Annotated[
            SessionV2GQL,
            strawberry.lazy("ai.backend.manager.api.gql.session.types"),
        ]
        | None
    ):
        return await info.context.data_loaders.session_loader.load(
            SessionID(UUID(str(self.session_id)))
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
        # DataLoader returns GQL type instances directly via from_pydantic adapter.
        results = await info.context.data_loaders.session_history_loader.load_many([
            SessionSchedulingHistoryID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


@gql_node_type(
    BackendAIGQLMeta(added_version="26.8.0", description="Kernel scheduling history record."),
    name="KernelSchedulingHistory",
)
class KernelSchedulingHistoryGQL(PydanticNodeMixin[KernelHistoryNode]):
    id: NodeID[str]
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the kernel scheduling history record.",
        ),
    )
    kernel_id: ID
    session_id: ID
    phase: str
    from_status: str | None
    to_status: str | None
    result: SchedulingResultGQL
    error_code: str | None
    message: str | None
    attempts: int
    created_at: datetime
    updated_at: datetime

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[Self | None]:
        # DataLoader returns GQL type instances directly via from_pydantic adapter.
        results = await info.context.data_loaders.kernel_history_loader.load_many([
            KernelSchedulingHistoryID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


@gql_node_type(BackendAIGQLMeta(added_version="26.3.0", description="Deployment history record."))
class DeploymentHistory(PydanticNodeMixin[DeploymentHistoryNode]):
    id: NodeID[str]
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the deployment history record.",
        ),
    )
    deployment_id: ID
    phase: str
    from_status: str | None
    to_status: str | None
    result: SchedulingResultGQL
    error_code: str | None
    message: str | None
    sub_steps: list[SubStepResultGQL]
    attempts: int
    created_at: datetime
    updated_at: datetime
    category: str = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description=(
                "Handler category that produced this row. ``lifecycle``"
                " for monotonic lifecycle transitions; ``scaling`` for"
                " replica-reconcile transitions; ``health`` is reserved."
            ),
        )
    )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The deployment this history record belongs to.",
        )
    )
    async def deployment(
        self,
        info: Info[StrawberryGQLContext],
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
        # DataLoader returns GQL type instances directly via from_pydantic adapter.
        results = await info.context.data_loaders.deployment_history_loader.load_many([
            DeploymentHistoryID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Replica-group scheduling history record.",
    ),
    name="ReplicaGroupHistory",
)
class ReplicaGroupHistoryGQL(PydanticNodeMixin[ReplicaGroupHistoryNode]):
    id: NodeID[str]
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the replica group history record.",
        ),
    )
    deployment_id: ID
    category: ReplicaGroupHistoryCategoryGQL
    phase: str
    from_status: str | None
    to_status: str | None
    result: SchedulingResultGQL
    error_code: str | None
    message: str | None
    sub_steps: list[SubStepResultGQL]
    attempts: int
    created_at: datetime
    updated_at: datetime

    @gql_resolver(
        description="The deployment the replica group belongs to.",
    )
    async def deployment(
        self,
        info: Info[StrawberryGQLContext],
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
        results = await info.context.data_loaders.replica_group_history_loader.load_many([
            ReplicaGroupHistoryID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


@gql_node_type(BackendAIGQLMeta(added_version="26.3.0", description="Route history record."))
class RouteHistory(PydanticNodeMixin[RouteHistoryNode]):
    id: NodeID[str]
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the route history record.",
        ),
    )
    route_id: ID
    deployment_id: ID
    category: str
    phase: str
    from_status: str | None
    to_status: str | None
    result: SchedulingResultGQL
    error_code: str | None
    message: str | None
    sub_steps: list[SubStepResultGQL]
    attempts: int
    created_at: datetime
    updated_at: datetime

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The route this history record belongs to.",
        )
    )
    async def route(
        self,
        info: Info[StrawberryGQLContext],
    ) -> (
        Annotated[
            Route,
            strawberry.lazy("ai.backend.manager.api.gql.deployment.types.route"),
        ]
        | None
    ):
        return await info.context.data_loaders.route_loader.load(UUID(str(self.route_id)))

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The deployment this history record belongs to.",
        )
    )
    async def deployment(
        self,
        info: Info[StrawberryGQLContext],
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
        # DataLoader returns GQL type instances directly via from_pydantic adapter.
        results = await info.context.data_loaders.route_history_loader.load_many([
            RouteHistoryID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


# Scope input types (added in 26.2.0)


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Scope for session scheduling history query", added_version="24.09.0"
    ),
    name="SessionScope",
)
class SessionScope(PydanticInputMixin[SessionHistoryScopeDTO]):
    """Scope for session-level scheduling history queries."""

    session_id: UUID = gql_field(description="Session ID to get history for")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description=(
            "Scope for kernel scheduling history query. "
            "All items are OR'd; raises an error if every field is empty."
        ),
        added_version="26.8.0",
    ),
    name="KernelScope",
)
class KernelScopeGQL(PydanticInputMixin[KernelHistoryScopeDTO]):
    """Scope for kernel-level scheduling history queries."""

    kernel: list[UUIDScopeGQL] | None = gql_field(
        description=(
            "Kernel IDs to get history for. "
            "The scoped search is single-target for now, so exactly one item is accepted "
            "across all fields."
        ),
        default=None,
    )
    session: list[UUIDScopeGQL] | None = gql_field(
        description=(
            "Session IDs to get the history of every owned kernel for. "
            "The scoped search is single-target for now, so exactly one item is accepted "
            "across all fields."
        ),
        default=None,
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Scope for deployment scheduling history query", added_version="24.09.0"
    ),
    name="DeploymentScope",
)
class DeploymentScope(PydanticInputMixin[DeploymentHistoryScopeDTO]):
    """Scope for deployment-level scheduling history queries."""

    deployment_id: UUID = gql_field(description="Deployment ID to get history for")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Scope for route scheduling history query", added_version="24.09.0"
    ),
    name="RouteScope",
)
class RouteScope(PydanticInputMixin[RouteHistoryScopeDTO]):
    """Scope for route-level scheduling history queries."""

    route_id: UUID = gql_field(description="Route ID to get history for")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description=(
            "Scope for replica-group scheduling history query. "
            "All items are OR'd; raises an error if every field is empty."
        ),
        added_version="26.8.0",
    ),
    name="ReplicaGroupHistoryScope",
)
class ReplicaGroupHistoryScopeGQL(PydanticInputMixin[ReplicaGroupHistoryScopeDTO]):
    """Scope for replica-group scheduling history queries."""

    deployment: list[UUIDScopeGQL] | None = gql_field(
        description=(
            "Deployment IDs to get the history of every owned replica group for. "
            "The scoped search is single-target for now, so exactly one item is accepted "
            "across all fields."
        ),
        default=None,
    )


# Filters and orders (pydantic-backed inputs)


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Filter for scheduling result with equality and membership operators.",
        added_version="26.3.0",
    ),
    name="SchedulingResultFilter",
)
class SchedulingResultFilterGQL(PydanticInputMixin[SchedulingResultFilterDTO]):
    equals: SchedulingResultGQL | None = None
    in_: list[SchedulingResultGQL] | None = gql_field(
        description="The in  field.", name="in", default=None
    )
    not_equals: SchedulingResultGQL | None = None
    not_in: list[SchedulingResultGQL] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for session scheduling history", added_version="24.09.0"),
    name="SessionSchedulingHistoryFilter",
)
class SessionSchedulingHistoryFilter(PydanticInputMixin[SessionHistoryFilterDTO]):
    id: UUIDFilter | None = gql_field(
        description="Filter by history record ID.",
        default=None,
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `fieldId`.",
    )
    field_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by history record ID."
        ),
        default=None,
    )
    session_id: UUIDFilter | None = None
    phase: StringFilter | None = None
    from_status: list[str] | None = None
    to_status: list[str] | None = None
    result: SchedulingResultFilterGQL | None = None
    error_code: StringFilter | None = None
    message: StringFilter | None = None
    created_at: DateTimeFilter | None = None
    updated_at: DateTimeFilter | None = None
    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Order by specification for session scheduling history", added_version="24.09.0"
    ),
    name="SessionSchedulingHistoryOrderBy",
)
class SessionSchedulingHistoryOrderBy(PydanticInputMixin[SessionHistoryOrderDTO]):
    field: SessionSchedulingHistoryOrderField
    direction: OrderDirection = OrderDirection.DESC


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for kernel scheduling history", added_version="26.8.0"),
    name="KernelSchedulingHistoryFilter",
)
class KernelSchedulingHistoryFilterGQL(PydanticInputMixin[KernelHistoryFilterDTO]):
    id: UUIDFilter | None = gql_field(
        description="Filter by history record ID.",
        default=None,
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `fieldId`.",
    )
    field_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by history record ID."
        ),
        default=None,
    )
    kernel_id: UUIDFilter | None = None
    session_id: UUIDFilter | None = None
    phase: StringFilter | None = None
    from_status: list[str] | None = None
    to_status: list[str] | None = None
    result: SchedulingResultFilterGQL | None = None
    error_code: StringFilter | None = None
    message: StringFilter | None = None
    created_at: DateTimeFilter | None = None
    updated_at: DateTimeFilter | None = None
    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Order by specification for kernel scheduling history",
        added_version="26.8.0",
    ),
    name="KernelSchedulingHistoryOrderBy",
)
class KernelSchedulingHistoryOrderByGQL(PydanticInputMixin[KernelHistoryOrderDTO]):
    field: KernelSchedulingHistoryOrderFieldGQL
    direction: OrderDirection = OrderDirection.DESC


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for deployment history", added_version="24.09.0"),
    name="DeploymentHistoryFilter",
)
class DeploymentHistoryFilter(PydanticInputMixin[DeploymentHistoryFilterDTO]):
    id: UUIDFilter | None = gql_field(
        description="Filter by history record ID.",
        default=None,
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `fieldId`.",
    )
    field_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by history record ID."
        ),
        default=None,
    )
    deployment_id: UUIDFilter | None = None
    phase: StringFilter | None = None
    from_status: list[str] | None = None
    to_status: list[str] | None = None
    result: SchedulingResultFilterGQL | None = None
    error_code: StringFilter | None = None
    message: StringFilter | None = None
    created_at: DateTimeFilter | None = None
    updated_at: DateTimeFilter | None = None
    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Order by specification for deployment history", added_version="24.09.0"
    ),
    name="DeploymentHistoryOrderBy",
)
class DeploymentHistoryOrderBy(PydanticInputMixin[DeploymentHistoryOrderDTO]):
    field: DeploymentHistoryOrderField
    direction: OrderDirection = OrderDirection.DESC


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Filter for replica-group scheduling history",
        added_version="26.8.0",
    ),
    name="ReplicaGroupHistoryFilter",
)
class ReplicaGroupHistoryFilterGQL(PydanticInputMixin[ReplicaGroupHistoryFilterDTO]):
    id: UUIDFilter | None = gql_field(
        description="Filter by history record ID.",
        default=None,
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `fieldId`.",
    )
    field_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by history record ID."
        ),
        default=None,
    )
    deployment_id: UUIDFilter | None = None
    category: list[ReplicaGroupHistoryCategoryGQL] | None = None
    phase: StringFilter | None = None
    from_status: list[str] | None = None
    to_status: list[str] | None = None
    result: SchedulingResultFilterGQL | None = None
    error_code: StringFilter | None = None
    message: StringFilter | None = None
    created_at: DateTimeFilter | None = None
    updated_at: DateTimeFilter | None = None
    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Order by specification for replica-group scheduling history",
        added_version="26.8.0",
    ),
    name="ReplicaGroupHistoryOrderBy",
)
class ReplicaGroupHistoryOrderByGQL(PydanticInputMixin[ReplicaGroupHistoryOrderDTO]):
    field: ReplicaGroupHistoryOrderFieldGQL
    direction: OrderDirection = OrderDirection.DESC


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for route history", added_version="24.09.0"),
    name="RouteHistoryFilter",
)
class RouteHistoryFilter(PydanticInputMixin[RouteHistoryFilterDTO]):
    id: UUIDFilter | None = gql_field(
        description="Filter by history record ID.",
        default=None,
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `fieldId`.",
    )
    field_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by history record ID."
        ),
        default=None,
    )
    route_id: UUIDFilter | None = None
    deployment_id: UUIDFilter | None = None
    phase: StringFilter | None = None
    from_status: list[str] | None = None
    to_status: list[str] | None = None
    result: SchedulingResultFilterGQL | None = None
    error_code: StringFilter | None = None
    message: StringFilter | None = None
    created_at: DateTimeFilter | None = None
    updated_at: DateTimeFilter | None = None
    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Order by specification for route history", added_version="24.09.0"
    ),
    name="RouteHistoryOrderBy",
)
class RouteHistoryOrderBy(PydanticInputMixin[RouteHistoryOrderDTO]):
    field: RouteHistoryOrderField
    direction: OrderDirection = OrderDirection.DESC
