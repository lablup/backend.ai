"""GraphQL types for session management."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from enum import StrEnum
from typing import TYPE_CHECKING, Annotated, Any, Self, cast, override
from uuid import UUID

import strawberry
from strawberry import ID, Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.contexts.user import current_user
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.entity.session import SessionEntityType, SessionID
from ai.backend.common.data.entity.session_group import SessionGroupID
from ai.backend.common.data.entity.types import RuntimeEntityID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.dto.manager.v2.common import PartialBulkPayload
from ai.backend.common.dto.manager.v2.common import (
    ResourceSlotEntryInput as ResourceSlotEntryInputDTO,
)
from ai.backend.common.dto.manager.v2.kernel.request import AdminSearchKernelsInput
from ai.backend.common.dto.manager.v2.kernel_group.request import ScopedSearchKernelGroupsInput
from ai.backend.common.dto.manager.v2.kernel_group.types import KernelGroupScope
from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
from ai.backend.common.dto.manager.v2.session.request import (
    BatchConfigInput as BatchConfigInputDTO,
)
from ai.backend.common.dto.manager.v2.session.request import (
    EnqueueSessionInput as EnqueueSessionInputDTO,
)
from ai.backend.common.dto.manager.v2.session.request import (
    ExcludeSessionIdleChecksInput as ExcludeSessionIdleChecksInputDTO,
)
from ai.backend.common.dto.manager.v2.session.request import (
    IncludeSessionIdleChecksInput as IncludeSessionIdleChecksInputDTO,
)
from ai.backend.common.dto.manager.v2.session.request import (
    MountItemInput as MountItemInputDTO,
)
from ai.backend.common.dto.manager.v2.session.request import (
    PartialBulkTerminateSessionsInput as PartialBulkTerminateSessionsInputDTO,
)
from ai.backend.common.dto.manager.v2.session.request import (
    ResourceOptsInput as ResourceOptsInputDTO,
)
from ai.backend.common.dto.manager.v2.session.request import (
    SessionFilter,
    SessionOrder,
)
from ai.backend.common.dto.manager.v2.session.request import (
    SessionIdleCheckTargetInput as SessionIdleCheckTargetInputDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    EnqueueSessionPayload as EnqueueSessionPayloadDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    ExcludeSessionIdleChecksFailureInfo as ExcludeSessionIdleChecksFailureInfoDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    ExcludeSessionIdleChecksPayload as ExcludeSessionIdleChecksPayloadDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    IncludeSessionIdleChecksFailureInfo as IncludeSessionIdleChecksFailureInfoDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    IncludeSessionIdleChecksPayload as IncludeSessionIdleChecksPayloadDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    SessionIdleCheckTargetInfo as SessionIdleCheckTargetInfoDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    SessionLifecycleInfoGQLDTO,
    SessionMetadataInfoGQLDTO,
    SessionNetworkInfo,
    SessionNode,
    SessionResourceInfoGQLDTO,
    SessionRuntimeInfoGQLDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    SessionTerminationInfo as SessionTerminationInfoDTO,
)
from ai.backend.common.dto.manager.v2.session.response import (
    TerminateSessionsPayload as TerminateSessionsPayloadDTO,
)
from ai.backend.common.dto.manager.v2.session.types import (
    NetworkTypeFilter,
    ProjectSessionScope,
    SessionResultFilter,
    SessionScope,
    SessionStatusFilter,
    SessionTypeFilter,
    SessionUsage,
    SessionUsedBy,
    SessionUses,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.common.types import ImageID, SessionId
from ai.backend.manager.api.gql.base import (
    DateTimeFilter,
    IntFilter,
    OrderDirection,
    StringFilter,
    UUIDFilter,
    UUIDScopeGQL,
    encode_cursor,
)
from ai.backend.manager.api.gql.common.types import (
    ClusterModeGQL,
    SessionV2ResultGQL,
    SessionV2TypeGQL,
)
from ai.backend.manager.api.gql.common_types import BinarySizeInputGQL, PartialBulkFailureGQL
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
)
from ai.backend.manager.api.gql.deployment.types.revision import (
    EnvironmentVariablesGQL,
    ServiceArgumentInterpolationInputGQL,
)
from ai.backend.manager.api.gql.domain_v2.types.node import DomainV2GQL
from ai.backend.manager.api.gql.entity_label.types.field import resolve_entity_labels
from ai.backend.manager.api.gql.entity_label.types.filters import (
    EntityLabelFilterGQL,
    EntityLabelNestedFilterGQL,
    EntityLabelOrderByGQL,
)
from ai.backend.manager.api.gql.entity_label.types.node import EntityLabelConnection
from ai.backend.manager.api.gql.image.types import ImageV2ConnectionGQL
from ai.backend.manager.api.gql.kernel.types import (
    KernelV2ConnectionGQL,
    KernelV2EdgeGQL,
    KernelV2GQL,
    ResourceAllocationGQL,
)
from ai.backend.manager.api.gql.kernel_group.types import (
    KernelGroupConnectionGQL,
    KernelGroupEdgeGQL,
    KernelGroupEnvironNestedFilterGQL,
    KernelGroupFilterGQL,
    KernelGroupGQL,
    KernelGroupOrderByGQL,
    KernelGroupResourceSlotNestedFilterGQL,
)
from ai.backend.manager.api.gql.project_v2.types.node import ProjectV2GQL
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin, PydanticOutputMixin
from ai.backend.manager.api.gql.resource_group.types import ResourceGroupGQL
from ai.backend.manager.api.gql.session_options.types import AgentSelectionPolicyGQL
from ai.backend.manager.api.gql.types import StrawberryGQLContext
from ai.backend.manager.api.gql.user.types.node import UserV2GQL
from ai.backend.manager.errors.user import UserNotFound

if TYPE_CHECKING:
    from ai.backend.manager.api.gql.deployment.types.replica import ModelReplica
    from ai.backend.manager.api.gql.session_group.types import SessionGroupGQL


@gql_enum(
    BackendAIGQLMeta(added_version="26.3.0", description="Status of a session in its lifecycle."),
    name="SessionV2Status",
)
class SessionV2StatusGQL(StrEnum):
    """GraphQL enum for session status."""

    PENDING = "PENDING"
    SCHEDULED = "SCHEDULED"
    PREPARING = "PREPARING"
    PREPARED = "PREPARED"
    CREATING = "CREATING"
    RUNNING = "RUNNING"
    DEPRIORITIZING = "DEPRIORITIZING"
    RESERVED = "RESERVED"
    PREEMPTED = "PREEMPTED"
    RESCHEDULING = "RESCHEDULING"
    TERMINATING = "TERMINATING"
    TERMINATED = "TERMINATED"
    CANCELLED = "CANCELLED"


# ========== Order and Filter Types ==========


_PRIORITY_RENAMED = (
    "Deprecated since 26.9.0. Renamed to `tier`; the value and its meaning are unchanged."
)


@gql_enum(
    BackendAIGQLMeta(added_version="26.3.0", description="Fields available for ordering sessions."),
    name="SessionV2OrderField",
    deprecated_values={
        "PRIORITY": _PRIORITY_RENAMED,
        "ACCESS_KEY": f"Deprecated since {NEXT_RELEASE_VERSION}. Order by `USER_ID`.",
    },
)
class SessionV2OrderFieldGQL(StrEnum):
    CREATED_AT = "created_at"
    TERMINATED_AT = "terminated_at"
    STATUS = "status"
    ID = "id"
    NAME = "name"
    CREATION_ID = "creation_id"
    SESSION_TYPE = "session_type"
    PRIORITY = "priority"
    TIER = "tier"
    JOB_PRIORITY = "job_priority"
    IS_PREEMPTIBLE = "is_preemptible"
    CLUSTER_SIZE = "cluster_size"
    RESOURCE_GROUP_NAME = "resource_group_name"
    DOMAIN_NAME = "domain_name"
    PROJECT_ID = "project_id"
    USER_ID = "user_id"
    ACCESS_KEY = "access_key"
    TAG = "tag"
    USE_HOST_NETWORK = "use_host_network"
    BATCH_TIMEOUT = "batch_timeout"
    STARTS_AT = "starts_at"
    RESULT = "result"
    NETWORK_TYPE = "network_type"
    NETWORK_ID = "network_id"
    REPLICA_ID = "replica_id"
    SESSION_GROUP_ID = "session_group_id"
    REQUESTED_STARTS_AT = "requested_starts_at"


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for session status.", added_version="26.3.0"),
    name="SessionV2StatusFilter",
)
class SessionV2StatusFilterGQL(PydanticInputMixin[SessionStatusFilter]):
    equals: SessionV2StatusGQL | None = None
    in_: list[SessionV2StatusGQL] | None = gql_field(
        description="The in  field.", name="in", default=None
    )
    not_equals: SessionV2StatusGQL | None = gql_field(
        description="Excludes exact status match.", name="notEquals", default=None
    )
    not_in: list[SessionV2StatusGQL] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for the session type.", added_version="26.9.0"),
    name="SessionV2TypeFilter",
)
class SessionV2TypeFilterGQL(PydanticInputMixin[SessionTypeFilter]):
    equals: SessionV2TypeGQL | None = gql_field(
        description="Exact session type match.", default=None
    )
    in_: list[SessionV2TypeGQL] | None = gql_field(
        description="Session types to match.", name="in", default=None
    )
    not_equals: SessionV2TypeGQL | None = gql_field(
        description="Excludes exact session type match.", name="notEquals", default=None
    )
    not_in: list[SessionV2TypeGQL] | None = gql_field(
        description="Excludes session types in the list.", name="notIn", default=None
    )


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for the session result.", added_version="26.9.0"),
    name="SessionV2ResultFilter",
)
class SessionV2ResultFilterGQL(PydanticInputMixin[SessionResultFilter]):
    equals: SessionV2ResultGQL | None = gql_field(description="Exact result match.", default=None)
    in_: list[SessionV2ResultGQL] | None = gql_field(
        description="Results to match.", name="in", default=None
    )
    not_equals: SessionV2ResultGQL | None = gql_field(
        description="Excludes exact result match.", name="notEquals", default=None
    )
    not_in: list[SessionV2ResultGQL] | None = gql_field(
        description="Excludes results in the list.", name="notIn", default=None
    )


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Inter-container network type a session uses.",
    ),
    name="SessionV2NetworkType",
)
class SessionV2NetworkTypeGQL(StrEnum):
    VOLATILE = "volatile"
    PERSISTENT = "persistent"
    HOST = "host"


@gql_pydantic_input(
    BackendAIGQLMeta(description="Filter for the session network type.", added_version="26.9.0"),
    name="SessionV2NetworkTypeFilter",
)
class SessionV2NetworkTypeFilterGQL(PydanticInputMixin[NetworkTypeFilter]):
    equals: SessionV2NetworkTypeGQL | None = gql_field(
        description="Exact network type match.", default=None
    )
    in_: list[SessionV2NetworkTypeGQL] | None = gql_field(
        description="Network types to match.", name="in", default=None
    )
    not_equals: SessionV2NetworkTypeGQL | None = gql_field(
        description="Excludes exact network type match.", name="notEquals", default=None
    )
    not_in: list[SessionV2NetworkTypeGQL] | None = gql_field(
        description="Excludes network types in the list.", name="notIn", default=None
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Filter criteria for querying sessions.",
        added_version="26.3.0",
    ),
    name="SessionV2Filter",
)
class SessionV2FilterGQL(PydanticInputMixin[SessionFilter]):
    id: UUIDFilter | None = gql_field(
        description="Filter by session ID.",
        default=None,
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `entityId`.",
    )
    entity_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(added_version=NEXT_RELEASE_VERSION, description="Filter by session ID."),
        default=None,
    )
    status: SessionV2StatusFilterGQL | None = None
    name: StringFilter | None = None
    domain_name: StringFilter | None = None
    project_id: UUIDFilter | None = None
    user_uuid: UUIDFilter | None = None

    labels: EntityLabelNestedFilterGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Select entities by the labels on them.",
        ),
        default=None,
    )

    creation_id: StringFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the id the creating request carried.",
        ),
        default=None,
    )
    session_type: SessionV2TypeFilterGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by session type.",
        ),
        default=None,
    )
    tier: IntFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the scheduling tier of the pending queue.",
        ),
        default=None,
    )
    priority: IntFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the scheduling tier of the pending queue.",
        ),
        default=None,
        deprecation_reason=_PRIORITY_RENAMED,
    )
    job_priority: IntFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the preemption priority among the owner's sessions.",
        ),
        default=None,
    )
    is_preemptible: bool | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by whether the session may be preempted.",
        ),
        default=None,
    )
    cluster_size: IntFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the number of kernels in the session.",
        ),
        default=None,
    )
    resource_group_name: StringFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the resource group the session runs in.",
        ),
        default=None,
    )
    access_key: StringFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the access key the session was created with.",
        ),
        default=None,
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `userUuid`.",
    )
    tag: StringFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the user-supplied tag.",
        ),
        default=None,
    )
    use_host_network: bool | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by whether the session uses the host network.",
        ),
        default=None,
    )
    batch_timeout: IntFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the batch execution timeout in seconds.",
        ),
        default=None,
    )
    starts_at: DateTimeFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by when the session started running.",
        ),
        default=None,
    )
    terminated_at: DateTimeFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by when the session terminated.",
        ),
        default=None,
    )
    result: SessionV2ResultFilterGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the session result.",
        ),
        default=None,
    )
    network_type: SessionV2NetworkTypeFilterGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the inter-container network type.",
        ),
        default=None,
    )
    network_id: StringFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the network reference the session uses.",
        ),
        default=None,
    )
    replica_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Filter by the deployment replica the session serves.",
        ),
        default=None,
    )
    session_group_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Filter by the session group the session belongs to.",
        ),
        default=None,
    )
    requested_starts_at: DateTimeFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Filter by the reserved start time requested at creation.",
        ),
        default=None,
    )
    kernel_group_environ: KernelGroupEnvironNestedFilterGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Filter by the environ rows of the session's kernel groups.",
        ),
        default=None,
    )
    kernel_group_resource_slots: KernelGroupResourceSlotNestedFilterGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Filter by the resource slot rows of the session's kernel groups.",
        ),
        default=None,
    )

    AND: list[Self] | None = None
    OR: list[Self] | None = None
    NOT: list[Self] | None = None


@gql_pydantic_input(
    BackendAIGQLMeta(description="Ordering specification for sessions.", added_version="26.3.0"),
    name="SessionV2OrderBy",
)
class SessionV2OrderByGQL(PydanticInputMixin[SessionOrder]):
    field: SessionV2OrderFieldGQL
    direction: OrderDirection = OrderDirection.DESC


# ========== Scope Types ==========


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Scope for session operations within a specific project.",
        added_version="26.4.2",
    ),
    name="ProjectSessionV2Scope",
)
class ProjectSessionScopeGQL(PydanticInputMixin[ProjectSessionScope]):
    """Scope for project-level session operations."""

    project_id: UUID = gql_field(description="Project UUID to scope the session operation.")


# ========== Session Info Sub-Types ==========


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Metadata information for a session.",
    ),
    model=SessionMetadataInfoGQLDTO,
    name="SessionV2MetadataInfo",
)
class SessionV2MetadataInfoGQL:
    creation_id: str = gql_field(
        description="Server-generated unique token for tracking session creation."
    )
    name: str = gql_field(description="Human-readable name of the session.")
    session_type: SessionV2TypeGQL = gql_field(
        description="Type of the session (interactive, batch, inference)."
    )
    access_key: str = gql_field(
        description="Access key used to create this session.",
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `user` on the session.",
    )
    cluster_mode: ClusterModeGQL = gql_field(
        description="Cluster mode for distributed sessions (single-node, multi-node)."
    )
    cluster_size: int = gql_field(description="Number of nodes in the cluster.")
    tier: int = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Scheduling tier of the session.",
        )
    )
    priority: int = gql_field(
        description="Scheduling tier of the session.",
        deprecation_reason=_PRIORITY_RENAMED,
    )
    job_priority: int = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.8.0",
            description=(
                "Preemption priority among the owner's own sessions. A pending "
                "session may reclaim another session's resources only when both "
                "belong to the same user and the other session's value is "
                "strictly lower, so equal values never preempt each other; among "
                "the eligible sessions the lowest value is reclaimed first. "
                "Independent of `priority`, which orders the pending queue and "
                "takes no part in this comparison."
            ),
        )
    )
    is_preemptible: bool = gql_field(
        description="Whether this session is eligible for preemption by higher-priority sessions."
    )
    tag: str | None = gql_field(description="Optional user-provided tag for the session.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Resource allocation information for a session.",
    ),
    model=SessionResourceInfoGQLDTO,
    name="SessionV2ResourceInfo",
)
class SessionV2ResourceInfoGQL:
    allocation: ResourceAllocationGQL = gql_field(
        description="Resource allocation with requested and occupied slots."
    )
    resource_group_name: str | None = gql_field(
        description="The resource group (scaling group) this session is assigned to."
    )
    session_group_id: UUID | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Placement group ID. Null if the session does not belong to a session group.",
        )
    )
    designated_agent_ids: list[str] | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Agent IDs designated at session creation.",
        )
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Lifecycle status and timestamps for a session.",
    ),
    model=SessionLifecycleInfoGQLDTO,
    name="SessionV2LifecycleInfo",
)
class SessionV2LifecycleInfoGQL:
    status: SessionV2StatusGQL = gql_field(description="Current status of the session.")
    result: SessionV2ResultGQL = gql_field(
        description="Result of the session execution (success, failure, etc.)."
    )
    created_at: datetime | None = gql_field(description="Timestamp when the session was created.")
    terminated_at: datetime | None = gql_field(
        description="Timestamp when the session was terminated. Null if still active."
    )
    starts_at: datetime | None = gql_field(
        description="When the session started running. Null until it reaches RUNNING."
    )
    requested_starts_at: datetime | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Reserved start time requested at creation. The scheduler honors it only for batch sessions.",
        )
    )
    batch_timeout: int | None = gql_field(
        description="Batch execution timeout in seconds. Applicable to batch sessions."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Runtime execution configuration for a session.",
    ),
    model=SessionRuntimeInfoGQLDTO,
    name="SessionV2RuntimeInfo",
)
class SessionV2RuntimeInfoGQL:
    environ: EnvironmentVariablesGQL | None = gql_field(
        description="Environment variables for the session."
    )
    bootstrap_script: str | None = gql_field(
        description="Bootstrap script to run before the main process."
    )
    startup_command: str | None = gql_field(
        description="Startup command to execute when the session starts."
    )
    callback_url: str | None = gql_field(
        description="URL to call back when the session completes (e.g., for batch sessions)."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Network configuration for a session.",
    ),
    model=SessionNetworkInfo,
    name="SessionV2NetworkInfo",
)
class SessionV2NetworkInfoGQL:
    use_host_network: strawberry.auto
    network_type: strawberry.auto
    network_id: strawberry.auto


# ========== Main Session Type ==========


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Represents a compute session in Backend.AI.",
    ),
    name="SessionV2",
)
class SessionV2GQL(PydanticNodeMixin[SessionNode]):
    """Session type representing a compute session."""

    id: NodeID[str]
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the session.",
        ),
    )

    # Image IDs for this session (used by images resolver)
    image_ids: list[strawberry.ID] | None = gql_field(
        description=(
            "UUIDs of the images used by this session. "
            "Multiple images are possible in multi-kernel (cluster) sessions."
        ),
    )

    # Fields used as keys for dynamic resolvers
    domain_name: str
    user_id: ID | None
    project_id: ID
    replica_id: ID | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="UUID of the model deployment replica served by this session.",
        )
    )

    metadata: SessionV2MetadataInfoGQL = gql_field(
        description="Metadata including domain, project, and user information."
    )
    resource: SessionV2ResourceInfoGQL = gql_field(
        description="Resource allocation and cluster information."
    )
    lifecycle: SessionV2LifecycleInfoGQL = gql_field(description="Lifecycle status and timestamps.")
    runtime: SessionV2RuntimeInfoGQL = gql_field(description="Runtime execution configuration.")
    network: SessionV2NetworkInfoGQL = gql_field(description="Network configuration.")

    @gql_added_resolver(
        BackendAIGQLMeta(added_version="26.3.0", description="The domain this session belongs to.")
    )
    async def domain(self, info: Info[StrawberryGQLContext]) -> DomainV2GQL | None:
        domain_id = await info.context.data_loaders.domain_id_by_name_loader.load(self.domain_name)
        if domain_id is None:
            return None
        return await info.context.data_loaders.domain_by_id_loader.load(domain_id)

    @gql_added_resolver(
        BackendAIGQLMeta(added_version="26.3.0", description="The user who owns this session.")
    )
    async def user(self, info: Info[StrawberryGQLContext]) -> UserV2GQL | None:
        if self.user_id is None:
            return None
        user_data = await info.context.data_loaders.user_loader.load(
            UserID(UUID(str(self.user_id)))
        )
        if user_data is None:
            return None
        return user_data

    @gql_added_resolver(
        BackendAIGQLMeta(added_version="26.3.0", description="The project this session belongs to.")
    )
    async def project(self, info: Info[StrawberryGQLContext]) -> ProjectV2GQL | None:
        project_data = await info.context.data_loaders.project_loader.load(
            ProjectID(UUID(str(self.project_id)))
        )
        if project_data is None:
            return None
        return project_data

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.3.0", description="The resource group this session is assigned to."
        )
    )
    async def resource_group(self, info: Info[StrawberryGQLContext]) -> ResourceGroupGQL | None:
        if self.resource.resource_group_name is None:
            return None
        resource_group_data = await info.context.data_loaders.resource_group_loader.load(
            self.resource.resource_group_name
        )
        if resource_group_data is None:
            return None
        return resource_group_data

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The images used by this session. Multiple images are possible in multi-kernel (cluster) sessions.",
        )
    )
    async def images(self, info: Info[StrawberryGQLContext]) -> ImageV2ConnectionGQL | None:
        from ai.backend.manager.api.gql.image.types import ImageV2EdgeGQL

        if not self.image_ids:
            return ImageV2ConnectionGQL(
                edges=[],
                page_info=strawberry.relay.PageInfo(
                    has_next_page=False,
                    has_previous_page=False,
                    start_cursor=None,
                    end_cursor=None,
                ),
                count=0,
            )

        unique_ids = list(dict.fromkeys(ImageID(UUID(str(iid))) for iid in self.image_ids))
        results = await info.context.data_loaders.image_loader.load_many(unique_ids)
        nodes = [img for img in results if img is not None]
        edges = [ImageV2EdgeGQL(node=node, cursor=encode_cursor(node.id)) for node in nodes]
        return ImageV2ConnectionGQL(
            edges=edges,
            page_info=strawberry.relay.PageInfo(
                has_next_page=False,
                has_previous_page=False,
                start_cursor=edges[0].cursor if edges else None,
                end_cursor=edges[-1].cursor if edges else None,
            ),
            count=len(nodes),
        )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.3.0", description="The kernels belonging to this session."
        )
    )
    async def kernels(self, info: Info[StrawberryGQLContext]) -> KernelV2ConnectionGQL | None:
        user = current_user()
        if user is None:
            raise UserNotFound("User not found in context")

        session_id = SessionId(UUID(str(self.id)))
        payload = await info.context.adapters.session.search_kernels_by_session(
            session_id, AdminSearchKernelsInput()
        )
        nodes = [KernelV2GQL.from_pydantic(kernel) for kernel in payload.items]
        edges = [KernelV2EdgeGQL(node=node, cursor=encode_cursor(node.id)) for node in nodes]
        return KernelV2ConnectionGQL(
            edges=edges,
            page_info=strawberry.relay.PageInfo(
                has_next_page=payload.has_next_page,
                has_previous_page=payload.has_previous_page,
                start_cursor=edges[0].cursor if edges else None,
                end_cursor=edges[-1].cursor if edges else None,
            ),
            count=payload.total_count,
        )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="The main kernel group of this session.",
        )
    )
    async def main_kernel_group(self, info: Info[StrawberryGQLContext]) -> KernelGroupGQL | None:
        return await info.context.data_loaders.main_kernel_group_by_session_id_loader.load(
            SessionID(UUID(str(self.id)))
        )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="The kernel groups of this session, one per role.",
        )
    )
    async def kernel_groups(
        self,
        info: Info[StrawberryGQLContext],
        filter: KernelGroupFilterGQL | None = None,
        order_by: list[KernelGroupOrderByGQL] | None = None,
        before: str | None = None,
        after: str | None = None,
        first: int | None = None,
        last: int | None = None,
        limit: int | None = None,
        offset: int | None = None,
    ) -> KernelGroupConnectionGQL | None:
        payload = await info.context.adapters.session.scoped_search_kernel_groups(
            ScopedSearchKernelGroupsInput(
                scope=KernelGroupScope(session=[UUIDScope(value=UUID(str(self.id)))]),
                filter=filter.to_pydantic() if filter else None,
                order=[o.to_pydantic() for o in order_by] if order_by else None,
                first=first,
                after=after,
                last=last,
                before=before,
                limit=limit,
                offset=offset,
            )
        )
        nodes = [KernelGroupGQL.from_pydantic(item) for item in payload.items]
        edges = [KernelGroupEdgeGQL(node=node, cursor=encode_cursor(node.id)) for node in nodes]
        return KernelGroupConnectionGQL(
            edges=edges,
            page_info=strawberry.relay.PageInfo(
                has_next_page=payload.has_next_page,
                has_previous_page=payload.has_previous_page,
                start_cursor=edges[0].cursor if edges else None,
                end_cursor=edges[-1].cursor if edges else None,
            ),
            count=payload.total_count,
        )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description=(
                "The model deployment replica served by this session: a single replica "
                "instance of a model deployment that runs in this compute session and serves "
                "inference requests. Null for non-inference sessions."
            ),
        )
    )
    async def replica(
        self, info: Info[StrawberryGQLContext]
    ) -> (
        Annotated[
            ModelReplica,
            strawberry.lazy("ai.backend.manager.api.gql.deployment.types.replica"),
        ]
        | None
    ):
        if self.replica_id is None:
            return None
        return await info.context.data_loaders.replica_loader.load(
            ReplicaID(UUID(str(self.replica_id)))
        )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description=(
                "The session group whose placement policy this session follows. Null when the "
                "session belongs to no group or to a group a deployment's replica group holds."
            ),
        )
    )
    async def session_group(
        self, info: Info[StrawberryGQLContext]
    ) -> (
        Annotated[
            SessionGroupGQL,
            strawberry.lazy("ai.backend.manager.api.gql.session_group.types"),
        ]
        | None
    ):
        if self.resource.session_group_id is None:
            return None
        return await info.context.data_loaders.session_group_loader.load(
            SessionGroupID(self.resource.session_group_id)
        )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.8.0",
            description=(
                "Resource allocation (requested / used / allocated) computed on-demand "
                "from the resource_allocations table. Unlike the deprecated eager "
                "`resource.allocation`, `allocated` here persists after the session is "
                "freed or terminated (for statistics and billing)."
            ),
        )
    )
    async def resource_allocation(self, info: Info[StrawberryGQLContext]) -> ResourceAllocationGQL:
        return await info.context.data_loaders.session_resource_allocation_loader.load(
            SessionID(UUID(str(self.id)))
        )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="The labels on this session.",
        )
    )
    async def entity_labels(
        self,
        info: Info[StrawberryGQLContext],
        filter: EntityLabelFilterGQL | None = None,
        order_by: list[EntityLabelOrderByGQL] | None = None,
        before: str | None = None,
        after: str | None = None,
        first: int | None = None,
        last: int | None = None,
        limit: int | None = None,
        offset: int | None = None,
    ) -> EntityLabelConnection | None:
        return await resolve_entity_labels(
            info,
            RuntimeEntityID(SessionEntityType(), UUID(str(self.id))),
            filter=filter,
            order_by=order_by,
            before=before,
            after=after,
            first=first,
            last=last,
            limit=limit,
            offset=offset,
        )

    # TODO: Add `vfolder_mounts` dynamic field (VFolder connection type needed)

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[Self | None]:
        results = await info.context.data_loaders.session_loader.load_many([
            SessionID(SessionId(UUID(nid))) for nid in node_ids
        ])
        return cast(list[Self | None], results)


# ========== Connection Types ==========


SessionV2EdgeGQL = Edge[SessionV2GQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.3.0",
        description="Connection type for paginated session results.",
    ),
    name="SessionV2Connection",
)
class SessionV2ConnectionGQL(Connection[SessionV2GQL]):
    count: int

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


# ========== Create Session Input Types ==========


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Session types allowed for user-initiated creation.",
    ),
    name="CreateSessionType",
)
class CreateSessionTypeGQL(StrEnum):
    INTERACTIVE = "interactive"
    BATCH = "batch"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Cluster networking modes for session creation.",
    ),
    name="SessionClusterMode",
)
class SessionClusterModeGQL(StrEnum):
    SINGLE_NODE = "single-node"
    MULTI_NODE = "multi-node"


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="A single resource slot allocation entry.",
        added_version="26.4.2",
    ),
    name="SessionResourceSlotEntryInput",
)
class SessionResourceSlotEntryInputGQL(PydanticInputMixin[ResourceSlotEntryInputDTO]):
    resource_type: str = gql_field(description="Resource type identifier.")
    quantity: str = gql_field(description="Quantity as a decimal string.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Additional resource options for session creation.",
        added_version="26.4.2",
    ),
    name="SessionResourceOptsInput",
)
class SessionResourceOptsInputGQL(PydanticInputMixin[ResourceOptsInputDTO]):
    shmem: BinarySizeInputGQL | None = gql_field(
        default=None, description="Shared memory size (e.g., '1g')."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="A virtual folder mount specification.",
        added_version="26.4.2",
    ),
    name="SessionMountItemInput",
)
class SessionMountItemInputGQL(PydanticInputMixin[MountItemInputDTO]):
    vfolder_id: ID = gql_field(description="Virtual folder UUID.")
    mount_path: str | None = gql_field(default=None, description="Custom mount path.")
    permission: str | None = gql_field(default=None, description="Mount permission ('rw' or 'ro').")
    subpath: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description="Subpath within the vfolder to mount. Null mounts the vfolder root.",
        ),
        default=None,
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Batch session specific configuration.",
        added_version="26.4.2",
    ),
    name="SessionBatchConfigInput",
)
class SessionBatchConfigInputGQL(PydanticInputMixin[BatchConfigInputDTO]):
    startup_command: str = gql_field(description="Shell command to execute.")
    starts_at: str | None = gql_field(default=None, description="Scheduled start time (ISO 8601).")
    batch_timeout: int | None = gql_field(default=None, description="Execution timeout in seconds.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for creating a new compute session.",
        added_version="26.4.2",
    ),
    name="EnqueueSessionInput",
)
class EnqueueSessionInputGQL(PydanticInputMixin[EnqueueSessionInputDTO]):
    session_name: str = gql_field(description="Session name.")
    session_type: CreateSessionTypeGQL = gql_field(description="Session type.")
    image_id: ID = gql_field(description="Image UUID.")

    resource_entries: list[SessionResourceSlotEntryInputGQL] = gql_field(
        description="Resource slot allocations."
    )
    resource_group: str | None = gql_field(
        default=None,
        description="Deprecated since 26.8.0. Use resource_group_id instead. Resource group name.",
        deprecation_reason="Use resource_group_id instead.",
    )
    resource_group_id: ID | None = gql_added_field(
        BackendAIGQLMeta(
            description="Resource group UUID. Auto-selected if omitted.",
            added_version="26.8.0",
        ),
        default=None,
    )
    resource_opts: SessionResourceOptsInputGQL | None = gql_field(
        default=None, description="Additional resource options."
    )
    cluster_mode: SessionClusterModeGQL = gql_field(
        default=SessionClusterModeGQL.SINGLE_NODE, description="Cluster mode."
    )
    cluster_size: int = gql_field(default=1, description="Number of containers.")

    mounts: list[SessionMountItemInputGQL] | None = gql_field(
        default=None, description="Virtual folder mounts."
    )

    environ: strawberry.scalars.JSON | None = gql_field(
        default=None, description="Environment variables."
    )
    preopen_ports: list[int] | None = gql_field(default=None, description="Ports to pre-open.")
    bootstrap_script: str | None = gql_field(default=None, description="Bootstrap script.")

    tier: int | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="Scheduling tier (0-100).",
        ),
        default=None,
    )
    priority: int | None = gql_field(
        default=None,
        description="Scheduling tier (0-100).",
        deprecation_reason=_PRIORITY_RENAMED,
    )
    job_priority: int = gql_field(
        default=0,
        description="Scope-local preemption priority among the requester's own sessions.",
    )
    is_preemptible: bool = gql_field(default=True, description="Whether preemptible.")
    dependencies: list[ID] | None = gql_field(default=None, description="Dependent session IDs.")
    agent_list: list[str] | None = gql_field(default=None, description="Designated agent IDs.")
    agent_selection_policy: AgentSelectionPolicyGQL | None = gql_added_field(
        BackendAIGQLMeta(
            description=("How agent_list is enforced. null inherits the resource group default."),
            added_version="26.8.0",
        ),
        default=None,
    )
    attach_network: ID | None = gql_field(default=None, description="Network UUID to attach.")
    session_group_id: ID | None = gql_added_field(
        BackendAIGQLMeta(
            description=(
                "Session group UUID the session joins. The group must belong to the "
                "session's owner and project."
            ),
            added_version=NEXT_RELEASE_VERSION,
        ),
        default=None,
    )

    interpolation: ServiceArgumentInterpolationInputGQL | None = gql_added_field(
        BackendAIGQLMeta(
            description=(
                "Variable syntax of the service arguments, fixed for the session. "
                "Omit to use the resource group's `defaultSessionOptions`."
            ),
            added_version=NEXT_RELEASE_VERSION,
        ),
        default=None,
    )

    tag: str | None = gql_field(default=None, description="User-defined tag.")
    callback_url: str | None = gql_field(default=None, description="Webhook URL.")

    batch: SessionBatchConfigInputGQL | None = gql_field(
        default=None, description="Batch configuration."
    )
    project_id: ID | None = gql_field(default=None, description="Project UUID.")


# ========== Create Session Payload ==========


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Payload returned after creating a session.",
    ),
    model=EnqueueSessionPayloadDTO,
    name="EnqueueSessionPayload",
)
class EnqueueSessionPayloadGQL:
    session: SessionV2GQL = gql_field(description="Created session details.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Payload returned after terminating sessions.",
    ),
    model=TerminateSessionsPayloadDTO,
    name="TerminateSessionsPayload",
)
class TerminateSessionsPayloadGQL:
    cancelled: list[ID] = gql_field(description="Sessions cancelled from PENDING.")
    terminating: list[ID] = gql_field(description="Sessions marked TERMINATING.")
    force_terminated: list[ID] = gql_field(description="Sessions force-terminated.")
    skipped: list[ID] = gql_field(description="Sessions already terminated or not found.")


@gql_enum(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="What a termination request did to one session.",
    ),
    name="SessionTerminationStatus",
)
class SessionTerminationStatusGQL(StrEnum):
    CANCELLED = "cancelled"
    TERMINATING = "terminating"
    FORCE_TERMINATED = "force-terminated"
    SKIPPED = "skipped"


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for terminating several sessions, each answered for separately.",
    ),
    name="PartialBulkTerminateSessionsInput",
)
class PartialBulkTerminateSessionsInputGQL(
    PydanticInputMixin[PartialBulkTerminateSessionsInputDTO]
):
    ids: list[UUID] = gql_field(description="IDs of the sessions to terminate.")
    forced: bool = gql_field(
        default=False, description="Force-terminate without waiting for cleanup."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="What a termination request did to one session.",
    ),
    model=SessionTerminationInfoDTO,
    name="SessionTerminationInfo",
)
class SessionTerminationInfoGQL(PydanticOutputMixin[SessionTerminationInfoDTO]):
    id: UUID = gql_field(description="ID of the session.")
    status: SessionTerminationStatusGQL = gql_field(
        description="State the session ended in: cancelled, terminating, force-terminated, or skipped."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Result of a partial bulk session termination: the sessions processed, each with "
            "the state it ended in, and the ones that failed."
        ),
    ),
    model=PartialBulkPayload[SessionTerminationInfoDTO],
    name="PartialBulkTerminateSessionsPayload",
)
class PartialBulkTerminateSessionsPayloadGQL(
    PydanticOutputMixin[PartialBulkPayload[SessionTerminationInfoDTO]]
):
    successes: list[SessionTerminationInfoGQL] = gql_field(
        description="The sessions processed, each with the state it ended in."
    )
    failed: list[PartialBulkFailureGQL] = gql_field(
        description="The sessions not processed, each with the reason."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="One (checker, session) pair targeted by an idle-check exclusion or inclusion.",
        added_version="26.9.0",
    ),
    name="SessionIdleCheckTargetInput",
)
class SessionIdleCheckTargetInputGQL(PydanticInputMixin[SessionIdleCheckTargetInputDTO]):
    checker_id: ID = gql_field(description="Idle checker UUID of the pair.")
    session_id: ID = gql_field(description="Session UUID of the pair.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for excluding session pairs from idle checks.",
        added_version="26.9.0",
    ),
    name="ExcludeSessionIdleChecksInput",
)
class ExcludeSessionIdleChecksInputGQL(PydanticInputMixin[ExcludeSessionIdleChecksInputDTO]):
    targets: list[SessionIdleCheckTargetInputGQL] = gql_field(
        description="Checker-session pairs to exclude."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Input for including session pairs into idle checks.",
        added_version="26.9.0",
    ),
    name="IncludeSessionIdleChecksInput",
)
class IncludeSessionIdleChecksInputGQL(PydanticInputMixin[IncludeSessionIdleChecksInputDTO]):
    targets: list[SessionIdleCheckTargetInputGQL] = gql_field(
        description="Checker-session pairs to include; checks start from the initial grace period."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="One (checker, session) pair an idle-check exclusion or inclusion applied to.",
    ),
    model=SessionIdleCheckTargetInfoDTO,
    name="SessionIdleCheckTargetInfo",
)
class SessionIdleCheckTargetInfoGQL:
    checker_id: ID = gql_field(description="Idle checker UUID of the pair.")
    session_id: ID = gql_field(description="Session UUID of the pair.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Why one pair could not be excluded from idle checks.",
    ),
    model=ExcludeSessionIdleChecksFailureInfoDTO,
    name="ExcludeSessionIdleChecksFailureInfo",
)
class ExcludeSessionIdleChecksFailureInfoGQL:
    checker_id: ID = gql_field(description="Idle checker of the pair the failure applies to.")
    session_id: ID = gql_field(description="Session of the pair the failure applies to.")
    message: str = gql_field(description="Why the pair was not excluded.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Why one pair could not be included into idle checks.",
    ),
    model=IncludeSessionIdleChecksFailureInfoDTO,
    name="IncludeSessionIdleChecksFailureInfo",
)
class IncludeSessionIdleChecksFailureInfoGQL:
    checker_id: ID = gql_field(description="Idle checker of the pair the failure applies to.")
    session_id: ID = gql_field(description="Session of the pair the failure applies to.")
    message: str = gql_field(description="Why the pair was not included.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Payload returned after excluding session pairs from idle checks.",
    ),
    model=ExcludeSessionIdleChecksPayloadDTO,
    name="ExcludeSessionIdleChecksPayload",
)
class ExcludeSessionIdleChecksPayloadGQL:
    items: list[SessionIdleCheckTargetInfoGQL] = gql_field(
        description="Pairs successfully excluded."
    )
    failed: list[ExcludeSessionIdleChecksFailureInfoGQL] = gql_field(
        description="Pairs that could not be excluded."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.9.0",
        description="Payload returned after including session pairs into idle checks.",
    ),
    model=IncludeSessionIdleChecksPayloadDTO,
    name="IncludeSessionIdleChecksPayload",
)
class IncludeSessionIdleChecksPayloadGQL:
    items: list[SessionIdleCheckTargetInfoGQL] = gql_field(
        description="Pairs successfully included."
    )
    failed: list[IncludeSessionIdleChecksFailureInfoGQL] = gql_field(
        description="Pairs that could not be included."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description=(
            "Scope for the scoped session query. Each list is OR'd internally and "
            "across lists, and every scope named is authorized before the read runs."
        ),
        added_version="26.9.0",
    ),
    name="SessionSearchScope",
)
class SessionScopeGQL(PydanticInputMixin[SessionScope]):
    """The scopes a session read is answered for."""

    domain: list[UUIDScopeGQL] | None = gql_field(
        default=None, description="Domains whose sessions are being read."
    )
    project: list[UUIDScopeGQL] | None = gql_field(
        default=None, description="Projects whose sessions are being read."
    )
    user: list[UUIDScopeGQL] | None = gql_field(
        default=None, description="Users whose sessions are being read."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Entities whose use of a session narrows the read.",
        added_version="26.9.0",
    ),
    name="SessionUsedBy",
)
class SessionUsedByGQL(PydanticInputMixin[SessionUsedBy]):
    """The entities whose use of a session narrows the read."""

    deployment: list[UUID] | None = gql_field(
        default=None, description="Deployments whose route rows the session serves as a replica."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Entities a session uses, whose ids narrow the read.",
        added_version="26.9.0",
    ),
    name="SessionUses",
)
class SessionUsesGQL(PydanticInputMixin[SessionUses]):
    """The entities a session uses, whose ids narrow the read."""

    image: list[UUID] | None = gql_field(
        default=None, description="Images the session's kernels run."
    )
    agent: list[UUID] | None = gql_field(
        default=None, description="Agents running a kernel of the session."
    )
    resource_group: list[UUID] | None = gql_field(
        default=None, description="Resource groups the session runs in."
    )
    vfolder: list[UUID] | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Vfolders the session's kernel groups mount.",
        ),
        default=None,
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description=(
            "Uses narrowing a session query; every id is AND-ed. The caller must be able "
            "to read each listed entity, or the request is refused. Only sessions the caller "
            "can read are returned, even when a listed entity is tied to others."
        ),
        added_version="26.9.0",
    ),
    name="SessionUsage",
)
class SessionUsageGQL(PydanticInputMixin[SessionUsage]):
    """The uses that narrow a session read."""

    used_by: SessionUsedByGQL | None = gql_field(
        default=None, description="Entities whose use of the session narrows the read."
    )
    uses: SessionUsesGQL | None = gql_field(
        default=None, description="Entities the session uses, whose ids narrow the read."
    )
