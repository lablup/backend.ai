"""Internal read-projections of a replica group for coordinators/scheduling."""

from __future__ import annotations

from dataclasses import dataclass

from ai.backend.common.config import ModelHealthCheck
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.replica_group import ReplicaGroupID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.schema.deployment import ReplicaGroupRolloutSpec
from ai.backend.manager.data.deployment.types import (
    DeploymentHandlerOptions,
    ReplicaGroupLifecycle,
    ReplicaGroupScalingStatus,
)
from ai.backend.manager.data.reconciler.types import LastHistory


@dataclass
class RevisionReplicaCount:
    """Active route counts for one (group, revision): warming+serving vs serving only."""

    live: int
    serving: int


@dataclass
class RevisionRouteConfig:
    """Per-revision settings copied onto each route at creation."""

    health_check: ModelHealthCheck | None
    termination_grace_period: float


@dataclass
class DeploymentRolloutContext:
    """What a rollout needs of the deployment it sets a target group up for."""

    deployment_id: DeploymentID
    primary_replica_group_id: ReplicaGroupID | None
    domain_name: str
    project_id: ProjectID
    session_owner_id: UserID


@dataclass
class ReplicaGroupDeploySchedulingView:
    """Replica group deploy-axis information (revision pointers + rollout lifecycle)."""

    group_id: ReplicaGroupID
    deployment_id: DeploymentID
    current_revision_id: DeploymentRevisionID | None
    target_revision_id: DeploymentRevisionID | None
    lifecycle: ReplicaGroupLifecycle
    traffic_weight: int


@dataclass
class ReplicaGroupServingView:
    """A replica group's revision pointers with the serving replica count of each revision."""

    group_id: ReplicaGroupID
    deployment_id: DeploymentID
    current_revision_id: DeploymentRevisionID | None
    target_revision_id: DeploymentRevisionID | None
    current_serving_replica_count: int
    target_serving_replica_count: int


@dataclass
class ReplicaGroupScalingSchedulingView:
    """Replica group scaling-axis information (desired replica counts + scaling status)."""

    group_id: ReplicaGroupID
    deployment_id: DeploymentID
    desired_current_replica_count: int
    desired_target_replica_count: int
    scaling_status: ReplicaGroupScalingStatus


@dataclass
class ReplicaGroupScalingReconcileView:
    """Scaling-reconcile decision slice for one group: desired vs actual replica counts
    (split by revision), the revision pointers, the current scaling status, and the prior
    scaling-history descriptor the coordinator uses to classify retries/timeouts."""

    group_id: ReplicaGroupID
    deployment_id: DeploymentID
    current_revision_id: DeploymentRevisionID | None
    target_revision_id: DeploymentRevisionID | None
    scaling_status: ReplicaGroupScalingStatus
    desired_current_replica_count: int
    desired_target_replica_count: int
    # live = warming (PROVISIONING) or serving (RUNNING & ACTIVE); decides "create more".
    # serving = RUNNING & traffic ACTIVE; decides "scaling complete".
    current_live_replica_count: int
    current_serving_replica_count: int
    target_live_replica_count: int
    target_serving_replica_count: int
    # Latest scaling-history row for this group (None when there is none yet).
    last_history: LastHistory | None
    # The group's deployment handler-keyed policy (timeout/retry), resolved at classify time.
    handler_options: DeploymentHandlerOptions


@dataclass
class ReplicaGroupAutoscaleReconcileView:
    """Autoscale-reconcile decision slice for one STABLE group: the desired count, the
    deployment's desired replica count (the goal), and the actual live/serving counts of
    the current revision so the handler can detect drift between desired and reality.
    A STABLE group never holds a target revision (rollout promotion clears it), so only
    the current revision is projected."""

    group_id: ReplicaGroupID
    deployment_id: DeploymentID
    current_revision_id: DeploymentRevisionID | None
    lifecycle: ReplicaGroupLifecycle
    scaling_status: ReplicaGroupScalingStatus
    desired_current_replica_count: int
    deployment_desired_replica_count: int
    # live = warming (PROVISIONING) or serving (RUNNING & ACTIVE); serving = RUNNING & ACTIVE.
    current_live_replica_count: int
    current_serving_replica_count: int
    last_history: LastHistory | None
    handler_options: DeploymentHandlerOptions


@dataclass
class ReplicaGroupLifecycleReconcileView:
    """Lifecycle-reconcile decision slice for one group: revision pointers, the current
    desired counts, the rollout step config, the deployment's desired replica count (the
    rollout goal), and the prior lifecycle-history descriptor.

    The stage only runs at scaling_status STABLE, so the desired counts are already realized;
    the rolling/draining handlers step ``desired_*`` toward the goal (bounded by ``rollout``)
    and the scaling reconcile then fills routes to the new desired counts."""

    group_id: ReplicaGroupID
    deployment_id: DeploymentID
    current_revision_id: DeploymentRevisionID | None
    target_revision_id: DeploymentRevisionID | None
    lifecycle: ReplicaGroupLifecycle
    scaling_status: ReplicaGroupScalingStatus
    desired_current_replica_count: int
    desired_target_replica_count: int
    # Live routes of the current revision. During a rollout the current side is
    # drain-only (never refilled), so dead replicas free rollout budget: the
    # rolling step sizes the target side against this live count, not the
    # desired count.
    current_live_replica_count: int
    # The rollout goal: the deployment's desired replica count the target revision rolls to.
    deployment_desired_replica_count: int
    rollout: ReplicaGroupRolloutSpec
    last_history: LastHistory | None
    handler_options: DeploymentHandlerOptions
