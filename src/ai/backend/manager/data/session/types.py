from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from datetime import datetime
from enum import StrEnum
from functools import lru_cache
from typing import TYPE_CHECKING, Any, override
from uuid import UUID

import yarl

from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.session_dependency import SessionDependencyID
from ai.backend.common.data.entity.session_designated_agent import SessionDesignatedAgentID
from ai.backend.common.data.entity.session_group import SessionGroupID
from ai.backend.common.data.entity.types import EntityData, FieldData
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.vfolder.types import VFolderMountData
from ai.backend.common.types import (
    AccessKey,
    AgentId,
    BackendAISchema,
    CIStrEnum,
    ClusterMode,
    KernelId,
    SessionId,
    SessionResult,
    SessionTypes,
    VFolderMount,
)
from ai.backend.manager.data.network.types import NetworkType
from ai.backend.manager.data.session.options import SessionStoredOptions
from ai.backend.manager.data.user.types import UserData

if TYPE_CHECKING:
    from ai.backend.manager.data.kernel.types import KernelStatus
    from ai.backend.manager.data.network.types import NetworkType
    from ai.backend.manager.data.session.options import SessionHandlerOptions


class SessionStatus(CIStrEnum):
    # values are only meaningful inside the manager
    PENDING = "PENDING"
    DEPRIORITIZING = "DEPRIORITIZING"  # transient: lower priority and go back to PENDING
    # holds a resource reservation (preemption plan) and waits for the
    # victims' resources to free before becoming SCHEDULED
    RESERVED = "RESERVED"
    # ---
    SCHEDULED = "SCHEDULED"
    PREPARING = "PREPARING"
    # manager can set PENDING, SCHEDULED and PREPARING independently
    # ---
    PULLING = "PULLING"
    PREPARED = "PREPARED"
    CREATING = "CREATING"
    # ---
    RUNNING = "RUNNING"
    RESTARTING = "RESTARTING"
    RUNNING_DEGRADED = "RUNNING_DEGRADED"
    # transient: confirmed preemption victim; branches by PreemptionMode to
    # TERMINATING (terminate) or RESCHEDULING (reschedule)
    PREEMPTED = "PREEMPTED"
    # transient: kernels are being torn down to put the session back in the
    # queue; becomes PENDING once they are all gone
    RESCHEDULING = "RESCHEDULING"
    # ---
    TERMINATING = "TERMINATING"
    TERMINATED = "TERMINATED"
    ERROR = "ERROR"
    CANCELLED = "CANCELLED"

    @classmethod
    @lru_cache(maxsize=1)
    def kernel_awaiting_statuses(cls) -> frozenset[SessionStatus]:
        return frozenset((
            cls.PREPARING,
            cls.PULLING,
            cls.CREATING,
            cls.TERMINATING,
        ))

    @classmethod
    @lru_cache(maxsize=1)
    def resource_occupied_statuses(cls) -> frozenset[SessionStatus]:
        return frozenset(
            status
            for status in cls
            if status
            not in (
                cls.PENDING,
                cls.DEPRIORITIZING,
                cls.PREEMPTED,
                cls.RESCHEDULING,
                cls.TERMINATED,
                cls.CANCELLED,
                cls.ERROR,
            )
        )

    @classmethod
    @lru_cache(maxsize=1)
    def terminatable_statuses(cls) -> frozenset[SessionStatus]:
        """Return statuses that can transition to TERMINATING."""
        return frozenset(
            status
            for status in cls
            if status
            not in (
                cls.TERMINATING,
                cls.TERMINATED,
                cls.CANCELLED,
                cls.ERROR,
            )
        )

    @classmethod
    @lru_cache(maxsize=1)
    def cancellable_statuses(cls) -> frozenset[SessionStatus]:
        """Return statuses whose kernels are not yet on an agent, so termination cancels them."""
        return frozenset((
            cls.PENDING,
            cls.DEPRIORITIZING,
        ))

    @classmethod
    @lru_cache(maxsize=1)
    def force_terminatable_statuses(cls) -> frozenset[SessionStatus]:
        """Return statuses that can transition directly to TERMINATED."""
        return frozenset(
            status
            for status in cls
            if status
            not in (
                cls.TERMINATED,
                cls.CANCELLED,
                cls.ERROR,
            )
        )

    @classmethod
    @lru_cache(maxsize=1)
    def preemption_victim_statuses(cls) -> frozenset[SessionStatus]:
        """Return statuses eligible as preemption victim candidates (BEP-1055).

        Still occupying resources and able to transition to termination —
        strips TERMINATING, whose resources free without preemption, and
        RESERVED, whose hold belongs to another preemption plan.
        """
        return (cls.resource_occupied_statuses() & cls.terminatable_statuses()) - {cls.RESERVED}

    @classmethod
    @lru_cache(maxsize=1)
    def terminal_statuses(cls) -> frozenset[SessionStatus]:
        return frozenset((
            cls.ERROR,
            cls.TERMINATED,
            cls.CANCELLED,
        ))

    @classmethod
    @lru_cache(maxsize=1)
    def retriable_statuses(cls) -> frozenset[SessionStatus]:
        return frozenset(
            status
            for status in cls
            if status
            not in (
                cls.RUNNING,
                cls.TERMINATING,
                cls.TERMINATED,
                cls.CANCELLED,
            )
        )

    def is_terminal(self) -> bool:
        return self in self.terminal_statuses()


class KernelMatchType(StrEnum):
    """Kernel status matching type for promotion handlers.

    Used by SessionPromotionHandler to define how kernel statuses
    should be evaluated when determining session promotion eligibility.
    """

    ALL = "ALL"  # All kernels must match target statuses
    ANY = "ANY"  # At least one kernel must match target statuses
    NOT_ANY = "NOT_ANY"  # No kernel should match target statuses


# TODO: Add proper types
@dataclass
class SessionData(EntityData):
    id: UUID
    session_type: SessionTypes
    priority: int
    job_priority: int
    is_preemptible: bool
    cluster_mode: ClusterMode
    cluster_size: int
    domain_name: str
    group_id: UUID
    user_uuid: UUID | None
    use_host_network: bool
    created_at: datetime = field(compare=False)
    status: SessionStatus
    result: SessionResult
    num_queries: int
    creation_id: str | None
    name: str | None
    access_key: AccessKey | None
    agent_ids: list[str] | None
    images: list[str] | None
    image_ids: list[UUID] | None
    tag: str | None
    vfolder_mounts: list[VFolderMountData] | None
    environ: dict[str, Any] | None
    bootstrap_script: str | None
    target_sgroup_names: list[str] | None
    timeout: int | None
    batch_timeout: int | None
    terminated_at: datetime | None = field(compare=False)
    resource_group_name: str | None
    starts_at: datetime | None = field(compare=False)
    status_info: str | None = field(compare=False)
    status_data: dict[str, Any] | None = field(compare=False)
    status_history: dict[str, Any] | None = field(compare=False)
    callback_url: str | None
    startup_command: str | None
    last_stat: dict[str, Any] | None = field(compare=False)
    network_type: NetworkType | None
    network_id: str | None
    owner: UserData | None = field(compare=False)

    # Loaded from relationship
    service_ports: str | None

    # The routing replica (RoutingRow.id) this session serves, if any.
    replica_id: UUID | None = None
    requested_starts_at: datetime | None = field(default=None, compare=False)
    session_group_id: SessionGroupID | None = None

    @override
    def entity_id(self) -> SessionID:
        return SessionID(self.id)


class SessionTerminationStatus(StrEnum):
    """What a termination request did to one session.

    Session-only, so it stays here rather than beside the bulk result: what a bulk
    run's per-entity value means is the domain's to declare.
    """

    CANCELLED = "cancelled"
    TERMINATING = "terminating"
    FORCE_TERMINATED = "force-terminated"
    SKIPPED = "skipped"


@dataclass(frozen=True)
class SessionEntityData(EntityData):
    """A session as its own row states it.

    Every field is a column of ``sessions``; nothing here is read from another table,
    so building one never loads a relationship. What a caller needs from the kernels
    or the owner is asked for separately.
    """

    id: SessionID
    creation_id: str | None
    name: str | None
    session_type: SessionTypes
    priority: int
    is_preemptible: bool
    job_priority: int
    cluster_mode: str
    cluster_size: int
    options: SessionStoredOptions
    agent_ids: list[str] | None
    session_group_id: SessionGroupID | None
    resource_group_id: ResourceGroupID
    resource_group_name: str
    target_sgroup_names: list[str] | None
    domain_name: str
    domain_id: DomainID
    group_id: ProjectID
    user_uuid: UserID | None
    access_key: AccessKey | None
    images: list[str] | None
    image_ids: list[UUID] | None
    tag: str | None
    vfolder_mounts: list[VFolderMount] | None
    environ: dict[str, Any] | None
    bootstrap_script: str | None
    use_host_network: bool
    timeout: int | None
    batch_timeout: int | None
    terminated_at: datetime | None = field(compare=False)
    starts_at: datetime | None = field(compare=False)
    requested_starts_at: datetime | None = field(compare=False)
    status: SessionStatus
    status_info: str | None = field(compare=False)
    status_data: dict[str, Any] | None = field(compare=False)
    status_history: dict[str, Any] | None = field(compare=False)
    callback_url: yarl.URL | None
    startup_command: str | None
    result: SessionResult
    num_queries: int | None
    last_stat: dict[str, Any] | None = field(compare=False)
    network_type: NetworkType | None
    network_id: str | None
    replica_id: ReplicaID | None
    created_at: datetime = field(compare=False)

    @override
    def entity_id(self) -> SessionID:
        return self.id

    def to_session_data(self, owner: UserData | None = None) -> SessionData:
        """The same session as the shape the API layer reports.

        ``service_ports`` is left empty: it is a kernel column, and nothing reads it
        off a session.
        """
        return SessionData(
            id=self.id,
            session_type=self.session_type,
            priority=self.priority,
            job_priority=self.job_priority,
            is_preemptible=self.is_preemptible,
            cluster_mode=ClusterMode(self.cluster_mode),
            cluster_size=self.cluster_size,
            domain_name=self.domain_name,
            group_id=self.group_id,
            user_uuid=self.user_uuid,
            use_host_network=self.use_host_network,
            created_at=self.created_at,
            status=self.status,
            result=self.result,
            num_queries=self.num_queries or 0,
            creation_id=self.creation_id,
            name=self.name,
            access_key=self.access_key,
            agent_ids=self.agent_ids,
            session_group_id=self.session_group_id,
            images=self.images,
            image_ids=self.image_ids,
            tag=self.tag,
            vfolder_mounts=[mount.to_dataclass() for mount in self.vfolder_mounts]
            if self.vfolder_mounts
            else None,
            environ=self.environ,
            bootstrap_script=self.bootstrap_script,
            target_sgroup_names=self.target_sgroup_names,
            timeout=self.timeout,
            batch_timeout=self.batch_timeout,
            terminated_at=self.terminated_at,
            resource_group_name=self.resource_group_name,
            starts_at=self.starts_at,
            requested_starts_at=self.requested_starts_at,
            status_info=self.status_info,
            status_data=self.status_data,
            status_history=self.status_history,
            callback_url=str(self.callback_url) if self.callback_url else None,
            startup_command=self.startup_command,
            last_stat=self.last_stat,
            network_type=self.network_type,
            network_id=self.network_id,
            replica_id=self.replica_id,
            owner=owner,
            service_ports=None,
        )


@dataclass(frozen=True)
class SessionDependencyData(FieldData):
    """One edge of the dependency graph: the session and what it waits for."""

    id: SessionDependencyID
    session_id: SessionID
    depends_on: SessionID


@dataclass(frozen=True)
class SessionDesignatedAgentData(FieldData):
    """One agent a session designates for its placement."""

    id: SessionDesignatedAgentID
    session_id: SessionID
    agent_uuid: AgentUUID


@dataclass(frozen=True)
class SessionRoutingInfo:
    """Minimal session data needed to start an app service in a session.

    Carries the session metadata (for the action result) together with the main
    kernel's routing fields, so the repository never exposes a SessionRow to callers.
    """

    session: SessionData
    main_kernel_id: KernelId
    agent_id: AgentId | None
    kernel_host: str | None
    agent_addr: str | None
    service_ports: list[dict[str, Any]]


@dataclass
class SessionIdentity:
    id: SessionId
    creation_id: str
    name: str
    session_type: SessionTypes
    priority: int


@dataclass
class SessionMetadata:
    name: str
    domain_name: str
    group_id: UUID
    user_uuid: UUID | None
    access_key: str
    session_type: SessionTypes
    priority: int
    created_at: datetime | None
    tag: str | None


@dataclass
class ResourceSpec:
    cluster_mode: str
    cluster_size: int
    resource_group_name: str | None
    target_sgroup_names: list[str] | None
    agent_ids: list[str] | None


@dataclass
class ImageSpec:
    images: list[str] | None
    tag: str | None


@dataclass
class MountSpec:
    vfolder_mounts: list[dict[str, Any]] | None


@dataclass
class SessionExecution:
    environ: dict[str, Any] | None
    bootstrap_script: str | None
    startup_command: str | None
    use_host_network: bool
    callback_url: str | None


@dataclass
class SessionLifecycle:
    status: SessionStatus
    result: SessionResult
    created_at: datetime | None
    terminated_at: datetime | None
    starts_at: datetime | None
    status_changed: datetime | None
    batch_timeout: int | None
    status_info: str | None
    status_data: Mapping[str, Any] | None
    status_history: dict[str, Any] | None


@dataclass
class SessionMetrics:
    num_queries: int
    last_stat: dict[str, Any] | None


@dataclass
class SessionNetwork:
    network_type: NetworkType | None
    network_id: str | None


@dataclass
class SessionInfo:
    identity: SessionIdentity
    metadata: SessionMetadata
    resource: ResourceSpec
    image: ImageSpec
    mounts: MountSpec
    execution: SessionExecution
    lifecycle: SessionLifecycle
    metrics: SessionMetrics
    network: SessionNetwork
    handler_options: SessionHandlerOptions
    """Frozen handler-keyed scheduler policy snapshot. Sourced from
    ``SessionRow.options.handler_options``. Coordinator resolves
    per-handler timeout / max_retry_count from this field at failure
    classification time."""


# ========== Scheduling History Types ==========

# Error code of a skip record for a session whose kernels another attempt is creating. Such a
# record stays out of the attempt count, so it neither raises nor resets the retry count.
KERNEL_CREATION_IN_PROGRESS_HISTORY_CODE = "session-start_kernel-creation-in-progress"


class SchedulingResult(StrEnum):
    SUCCESS = "SUCCESS"
    FAILURE = "FAILURE"  # Deprecated: use NEED_RETRY or GIVE_UP
    STALE = "STALE"  # Deprecated: use EXPIRED
    NEED_RETRY = "NEED_RETRY"  # Failed but will retry
    EXPIRED = "EXPIRED"  # Gave up due to time elapsed
    GIVE_UP = "GIVE_UP"  # Gave up due to retry count exceeded
    SKIPPED = "SKIPPED"  # Not attempted (e.g., resource shortage)


@dataclass(frozen=True)
class TransitionStatus:
    """Status transition for session and kernel.

    Attributes:
        session: Target session status, None means no change
        kernel: Target kernel status, None means no change
    """

    session: SessionStatus | None = None
    kernel: KernelStatus | None = None


@dataclass(frozen=True)
class StatusTransitions:
    """Defines state transitions for different handler outcomes.

    Used by SessionLifecycleHandler for session and kernel status changes.

    Attributes:
        success: Transition when handler succeeds
        need_retry: Transition when handler fails but will retry (None = no change)
        expired: Transition when time elapsed in current state
        give_up: Transition when retry count exceeded

    Note:
        - None in TransitionStatus field: Don't change that entity's status
        - None in StatusTransitions field: No status change at all, only record history
    """

    success: TransitionStatus | None = None
    need_retry: TransitionStatus | None = None
    expired: TransitionStatus | None = None
    give_up: TransitionStatus | None = None


@dataclass(frozen=True)
class PromotionStatusTransitions:
    """Defines state transitions for promotion handlers.

    Used by SessionPromotionHandler - only changes session status, not kernel status.
    Promotion handlers typically only have success transition (no retry/expired/give_up).

    Attributes:
        success: Target session status when promotion succeeds (None = no change)
    """

    success: SessionStatus | None = None


class SubStepResult(BackendAISchema):
    """Sub-step result for scheduling history."""

    step: str
    result: SchedulingResult
    error_code: str | None = None
    message: str | None = None
    started_at: datetime
    ended_at: datetime


@dataclass
class SessionSchedulingHistoryData(FieldData):
    """Domain model for session scheduling history."""

    id: UUID
    session_id: SessionId

    phase: str  # ScheduleType value
    from_status: SessionStatus | None
    to_status: SessionStatus | None

    result: SchedulingResult
    error_code: str | None
    message: str

    sub_steps: list[SubStepResult]

    attempts: int
    created_at: datetime
    updated_at: datetime


@dataclass
class SessionSchedulingHistoryListResult:
    """Search result with pagination for session scheduling history."""

    items: list[SessionSchedulingHistoryData]
    total_count: int
    has_next_page: bool
    has_previous_page: bool
