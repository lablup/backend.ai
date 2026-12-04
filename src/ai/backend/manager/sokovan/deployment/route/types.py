"""Types for route lifecycle management."""

from collections.abc import Mapping
from dataclasses import dataclass, field
from enum import StrEnum

from ai.backend.common.data.model_deployment.types import ReplicaFailureFixableBy
from ai.backend.common.types import AgentId
from ai.backend.manager.data.deployment.types import DeploymentInfo, RouteData


class RouteLifecycleType(StrEnum):
    """Types of route lifecycle operations."""

    PROVISIONING = "provisioning"
    CHECK_STARTING = "check_starting"
    CHECK_WARMING_UP = "check_warming_up"
    RUNNING = "running"
    HEALTH_CHECK = "health_check"
    ROUTE_EVICTION = "route_eviction"
    DRAINING = "draining"
    TERMINATING = "terminating"
    SERVICE_DISCOVERY_SYNC = "service_discovery_sync"
    APPPROXY_SYNC = "appproxy_sync"
    OBSERVE_HEALTH = "observe_health"
    PROBE_TARGET_SYNC = "probe_target_sync"


@dataclass
class RouteExecutionError:
    """Error information for failed route operations.

    When the failure transition takes the route out of the active statuses, the
    coordinator records these fields as the route's ``error_data.failure``.
    """

    route_info: RouteData
    reason: str
    error_detail: str
    error_code: str | None = None
    fixable_by: ReplicaFailureFixableBy | None = None
    hints: Mapping[str, str] | None = None
    log_tail: str | None = None


@dataclass
class RouteExecutionResult:
    """Result of a route execution operation."""

    successes: list[RouteData] = field(default_factory=list)
    errors: list[RouteExecutionError] = field(default_factory=list)
    stale: list[RouteData] = field(default_factory=list)


@dataclass(frozen=True)
class RouteProvisionTarget:
    """A deployment and the agents it designates, read together to provision its routes."""

    deployment: DeploymentInfo
    designated_agents: list[AgentId]
