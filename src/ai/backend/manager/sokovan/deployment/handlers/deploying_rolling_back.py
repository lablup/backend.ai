from __future__ import annotations

import logging
from collections.abc import Sequence
from typing import override

from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.replica_group import ReplicaGroupID
from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.deployment.types import (
    DeploymentHandlerCategory,
    DeploymentInfo,
    DeploymentLifecycleStatus,
    DeploymentLifecycleSubStep,
    DeploymentStatusTransitions,
    DeploymentTargetStatuses,
    ReplicaGroupData,
    ReplicaGroupHandlerCategory,
    ReplicaGroupLifecycle,
    ReplicaGroupScalingStatus,
)
from ai.backend.manager.data.model_serving.types import EndpointLifecycle
from ai.backend.manager.defs import LockID
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.endpoint.updaters import EndpointReplicaGroupUpdater
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.replica_group.searchable_fields import (
    ReplicaGroupSearchableFields,
)
from ai.backend.manager.models.replica_group.updaters import (
    ReplicaGroupDeployUpdater,
    ReplicaGroupLifecycleUpdater,
)
from ai.backend.manager.models.specs.updater import GuardedDataUpdater
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.replica_group.repository import ReplicaGroupRepository
from ai.backend.manager.sokovan.deployment.recorder.context import DeploymentRecorderContext
from ai.backend.manager.sokovan.deployment.route.route_controller import RouteController
from ai.backend.manager.sokovan.deployment.route.types import RouteLifecycleType
from ai.backend.manager.sokovan.deployment.types import (
    DeploymentExecutionError,
    DeploymentExecutionResult,
    DeploymentWithHistory,
)
from ai.backend.manager.types import OptionalState, TriState
from ai.backend.manager.views.replica_group import ReplicaGroupScalingReconcileView

from .base import DeploymentHandler

log = StructuredLogger(logging.getLogger(__name__))


class DeployingRollingBackHandler(DeploymentHandler):
    """DEPLOYING / ROLLING_BACK: abandon the failed rollout, restore the current revision and go
    READY. An initial deploy has none to restore: it keeps the target revision while replicas of it
    are serving, and goes to DESTROYING when none is (`sokovan/KNOWLEDGE.md`)."""

    def __init__(
        self,
        route_controller: RouteController,
        deployment_repo: DeploymentRepository,
        replica_group_repository: ReplicaGroupRepository,
    ) -> None:
        self._route_controller = route_controller
        self._deployment_repo = deployment_repo
        self._replica_group_repository = replica_group_repository

    @classmethod
    @override
    def name(cls) -> str:
        return "deploying-rolling-back"

    @classmethod
    @override
    def category(cls) -> DeploymentHandlerCategory:
        return DeploymentHandlerCategory.LIFECYCLE

    @property
    @override
    def lock_id(self) -> LockID | None:
        return LockID.LOCKID_DEPLOYMENT_DEPLOYING

    @classmethod
    @override
    def target_statuses(cls) -> DeploymentTargetStatuses:
        return DeploymentTargetStatuses(
            lifecycle_stages=[EndpointLifecycle.DEPLOYING],
            sub_steps=[DeploymentLifecycleSubStep.DEPLOYING_ROLLING_BACK],
        )

    @classmethod
    @override
    def status_transitions(cls) -> DeploymentStatusTransitions:
        destroying = DeploymentLifecycleStatus(
            lifecycle=EndpointLifecycle.DESTROYING,
            sub_step=None,
        )
        return DeploymentStatusTransitions(
            success=DeploymentLifecycleStatus(
                lifecycle=EndpointLifecycle.READY,
                sub_step=None,
            ),
            need_retry=destroying,
            expired=destroying,
            give_up=destroying,
        )

    @override
    async def execute(
        self, deployments: Sequence[DeploymentWithHistory]
    ) -> DeploymentExecutionResult:
        successes: list[DeploymentWithHistory] = []
        failures: list[DeploymentExecutionError] = []
        group_updaters: list[GuardedDataUpdater[ReplicaGroupRow, ReplicaGroupData]] = []
        endpoint_updaters: list[GuardedDataUpdater[EndpointRow, DeploymentInfo]] = []

        initial_deployment_ids = [
            d.deployment_info.id for d in deployments if d.deployment_info.current_revision is None
        ]
        groups_by_id: dict[ReplicaGroupID, ReplicaGroupScalingReconcileView] = {}
        if initial_deployment_ids:
            fetch = await self._replica_group_repository.fetch_scaling_reconcile_views(
                [
                    ReplicaGroupSearchableFields.own.deployment_id.filter.in_(
                        UUIDInMatchSpec(values=initial_deployment_ids, negated=False)
                    )
                ],
                ReplicaGroupHandlerCategory.SCALING,
            )
            groups_by_id = {view.group_id: view for view in fetch.views}

        for deployment in deployments:
            info = deployment.deployment_info
            target_group_id = info.target_replica_group_id
            if info.current_revision is None:
                target = groups_by_id.get(target_group_id) if target_group_id is not None else None
                # The group holds the revision as its target until its rollout converges, and
                # as its current one after.
                revision_id: DeploymentRevisionID | None = None
                serving_replica_count = 0
                if target is not None and target.target_revision_id is not None:
                    revision_id = target.target_revision_id
                    serving_replica_count = target.target_serving_replica_count
                elif target is not None:
                    revision_id = target.current_revision_id
                    serving_replica_count = target.current_serving_replica_count
                if target is None or revision_id is None or serving_replica_count == 0:
                    failures.append(
                        DeploymentExecutionError(
                            deployment_info=deployment,
                            reason="No current revision to roll back to",
                            error_detail=(
                                "Initial deployment failed with no replica serving; "
                                "current_revision is None. Transitioning to DESTROYING."
                            ),
                        )
                    )
                    continue
                # Replicas of the initial deploy are serving: end the rollout on its revision as a
                # completed one would. The desired count stays, and a replica still coming up
                # counts toward it, so it is replaced only after its session ends.
                recorder = DeploymentRecorderContext.current_pool().recorder(info.id)
                with (
                    recorder.phase("keep_initial_deploy"),
                    recorder.step(
                        "settle_on_serving_replicas",
                        success_detail=(
                            f"{serving_replica_count} of {info.replica.target_replica_count} "
                            "replicas serving"
                        ),
                    ),
                ):
                    group_updaters.append(
                        ReplicaGroupLifecycleUpdater(
                            replica_group_id=target.group_id,
                            lifecycle=OptionalState.update(ReplicaGroupLifecycle.STABLE),
                            desired_current_replica_count=OptionalState.update(
                                info.replica.target_replica_count
                            ),
                            desired_target_replica_count=OptionalState.update(0),
                            scaling_status=OptionalState.update(ReplicaGroupScalingStatus.SCALING),
                            current_revision_id=TriState.update(revision_id),
                            target_revision_id=TriState.nullify(),
                        )
                    )
                    primary_group_id = info.primary_replica_group_id
                    if primary_group_id == target.group_id:
                        endpoint_updaters.append(
                            EndpointReplicaGroupUpdater(
                                deployment_id=info.id, target_replica_group_id=TriState.nullify()
                            )
                        )
                    else:
                        # Blue-green/canary: the target takes all traffic and becomes the primary;
                        # the primary it replaces holds no revision and drains.
                        group_updaters.append(
                            ReplicaGroupDeployUpdater(
                                replica_group_id=target.group_id,
                                traffic_weight=OptionalState.update(100),
                            )
                        )
                        if primary_group_id is not None:
                            group_updaters.append(
                                ReplicaGroupDeployUpdater(
                                    replica_group_id=primary_group_id,
                                    lifecycle=OptionalState.update(ReplicaGroupLifecycle.DRAINING),
                                    traffic_weight=OptionalState.update(0),
                                )
                            )
                        endpoint_updaters.append(
                            EndpointReplicaGroupUpdater(
                                deployment_id=info.id,
                                primary_replica_group_id=OptionalState.update(target.group_id),
                                target_replica_group_id=TriState.nullify(),
                            )
                        )
                successes.append(deployment)
                continue
            if target_group_id is not None:
                if target_group_id == info.primary_replica_group_id:
                    # Rolling: drop the in-place target and refill the current revision to the goal.
                    group_updaters.append(
                        ReplicaGroupLifecycleUpdater(
                            replica_group_id=target_group_id,
                            lifecycle=OptionalState.update(ReplicaGroupLifecycle.STABLE),
                            desired_current_replica_count=OptionalState.update(
                                info.replica.target_replica_count
                            ),
                            desired_target_replica_count=OptionalState.update(0),
                            scaling_status=OptionalState.update(ReplicaGroupScalingStatus.SCALING),
                            target_revision_id=TriState.nullify(),
                        )
                    )
                else:
                    # Blue-green/canary: drain the failed target group (emptied by the reconcile).
                    group_updaters.append(
                        ReplicaGroupDeployUpdater(
                            replica_group_id=target_group_id,
                            lifecycle=OptionalState.update(ReplicaGroupLifecycle.DRAINING),
                        )
                    )
                endpoint_updaters.append(
                    EndpointReplicaGroupUpdater(
                        deployment_id=info.id, target_replica_group_id=TriState.nullify()
                    )
                )
            successes.append(deployment)

        if group_updaters or endpoint_updaters:
            await self._replica_group_repository.apply_writes(
                group_updaters=group_updaters,
                endpoint_updaters=endpoint_updaters,
            )
        if successes:
            await self._deployment_repo.clear_deploying_revision({
                d.deployment_info.id for d in successes
            })

        return DeploymentExecutionResult(successes=successes, failures=failures)

    @override
    async def post_process(self, result: DeploymentExecutionResult) -> None:
        if result.successes:
            await self._route_controller.mark_lifecycle_needed(RouteLifecycleType.PROVISIONING)
