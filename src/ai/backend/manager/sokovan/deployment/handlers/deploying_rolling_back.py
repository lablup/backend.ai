from __future__ import annotations

import logging
from collections.abc import Sequence
from typing import override

from ai.backend.common.identifier.deployment_revision import DeploymentRevisionID
from ai.backend.common.identifier.replica_group import ReplicaGroupID
from ai.backend.logging import BraceStyleAdapter
from ai.backend.manager.data.deployment.types import (
    DeploymentHandlerCategory,
    DeploymentLifecycleStatus,
    DeploymentLifecycleSubStep,
    DeploymentStatusTransitions,
    DeploymentTargetStatuses,
    ReplicaGroupLifecycle,
)
from ai.backend.manager.data.model_serving.types import EndpointLifecycle
from ai.backend.manager.defs import LockID
from ai.backend.manager.models.endpoint import EndpointRow
from ai.backend.manager.models.replica_group import ReplicaGroupRow
from ai.backend.manager.models.replica_group.conditions import ReplicaGroupConditions
from ai.backend.manager.repositories.base.pagination import NoPagination
from ai.backend.manager.repositories.base.querier import BatchQuerier
from ai.backend.manager.repositories.base.updater import Updater
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.deployment.updaters.deployment import (
    EndpointReplicaGroupUpdaterSpec,
)
from ai.backend.manager.repositories.deployment.updaters.replica_group import (
    ReplicaGroupDeployUpdaterSpec,
    ReplicaGroupLifecycleUpdaterSpec,
)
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
from ai.backend.manager.views.replica_group import ReplicaGroupServingView

from .base import DeploymentHandler

log = BraceStyleAdapter(logging.getLogger(__name__))


class DeployingRollingBackHandler(DeploymentHandler):
    """DEPLOYING / ROLLING_BACK: abandon the failed rollout, restore the current revision and go
    READY. An initial deploy has none to restore: a rolling one keeps the deploying revision while
    replicas of it are serving, and any other goes to DESTROYING."""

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
        group_updaters: list[Updater[ReplicaGroupRow]] = []
        endpoint_updaters: list[Updater[EndpointRow]] = []

        initial_deployment_ids = [
            d.deployment_info.id for d in deployments if d.deployment_info.current_revision is None
        ]
        groups_by_id: dict[ReplicaGroupID, ReplicaGroupServingView] = {}
        if initial_deployment_ids:
            views = await self._replica_group_repository.search_serving_views(
                BatchQuerier(
                    pagination=NoPagination(),
                    conditions=[ReplicaGroupConditions.by_deployment_ids(initial_deployment_ids)],
                )
            )
            groups_by_id = {view.group_id: view for view in views}

        for deployment in deployments:
            info = deployment.deployment_info
            target_group_id = info.target_replica_group_id
            if info.current_revision is None:
                target = groups_by_id.get(target_group_id) if target_group_id is not None else None
                if target is None or target.group_id != info.primary_replica_group_id:
                    # Only a rolling deploy brings its replicas up in the primary group; a
                    # blue-green or canary initial deploy has no serving group to keep.
                    failures.append(
                        DeploymentExecutionError(
                            deployment_info=deployment,
                            reason="No current revision to roll back to",
                            error_detail=(
                                "Initial deployment failed; current_revision is None. "
                                "Transitioning to DESTROYING."
                            ),
                        )
                    )
                    continue
                # The group holds the revision as its target until its rollout converges, and as
                # its current one after, which can happen between the deployment's read and here.
                revision_id: DeploymentRevisionID | None
                if target.target_revision_id is not None:
                    revision_id = target.target_revision_id
                    serving_replica_count = target.target_serving_replica_count
                else:
                    revision_id = target.current_revision_id
                    serving_replica_count = target.current_serving_replica_count
                recorder = DeploymentRecorderContext.current_pool().recorder(info.id)
                with (
                    recorder.phase("initial_deploy_rollback"),
                    recorder.step(
                        "check_serving_replicas",
                        success_detail=(
                            f"{serving_replica_count} of {info.replica.target_replica_count} "
                            "replicas serving"
                        ),
                    ),
                ):
                    if revision_id is None or serving_replica_count == 0:
                        failures.append(
                            DeploymentExecutionError(
                                deployment_info=deployment,
                                reason="Initial deployment has no serving replica",
                                error_detail=(
                                    "No current revision to roll back to, and no replica of the "
                                    "deploying revision is serving. Transitioning to DESTROYING."
                                ),
                            )
                        )
                        continue
                # Replicas of the initial deploy are serving: end the rollout on its revision as a
                # completed one would. The desired count stays, and a replica still coming up
                # counts toward it until its session ends or its warming-up times out.
                group_updaters.append(
                    Updater(
                        pk_value=target.group_id,
                        spec=ReplicaGroupLifecycleUpdaterSpec.for_ended_rollout(
                            desired_replica_count=info.replica.target_replica_count,
                            current_revision_id=revision_id,
                        ),
                    )
                )
                endpoint_updaters.append(
                    Updater(
                        pk_value=info.id,
                        spec=EndpointReplicaGroupUpdaterSpec(
                            target_replica_group_id=TriState.nullify(),
                        ),
                    )
                )
                successes.append(deployment)
                continue
            if target_group_id is not None:
                if target_group_id == info.primary_replica_group_id:
                    # Rolling: drop the in-place target and refill the current revision to the goal.
                    group_updaters.append(
                        Updater(
                            pk_value=target_group_id,
                            spec=ReplicaGroupLifecycleUpdaterSpec.for_ended_rollout(
                                desired_replica_count=info.replica.target_replica_count,
                            ),
                        )
                    )
                else:
                    # Blue-green/canary: drain the failed target group (emptied by the reconcile).
                    group_updaters.append(
                        Updater(
                            pk_value=target_group_id,
                            spec=ReplicaGroupDeployUpdaterSpec(
                                lifecycle=OptionalState.update(ReplicaGroupLifecycle.DRAINING),
                            ),
                        )
                    )
                endpoint_updaters.append(
                    Updater(
                        pk_value=info.id,
                        spec=EndpointReplicaGroupUpdaterSpec(
                            target_replica_group_id=TriState.nullify(),
                        ),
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
