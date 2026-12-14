from __future__ import annotations

from datetime import datetime
from typing import Any, cast
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest
from dateutil.tz import tzutc

from ai.backend.common.data.endpoint.types import EndpointLifecycle, ScalingState
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.replica_group import ReplicaGroupID
from ai.backend.manager.data.deployment.types import (
    DeploymentInfo,
    DeploymentLifecycleSubStep,
    DeploymentMetadata,
    DeploymentNetworkData,
    DeploymentOptions,
    DeploymentState,
    ModelRevisionData,
    ReplicaData,
    ReplicaGroupLifecycle,
    ReplicaGroupScalingStatus,
)
from ai.backend.manager.sokovan.deployment.handlers.deploying_rolling_back import (
    DeployingRollingBackHandler,
)
from ai.backend.manager.sokovan.deployment.recorder.context import DeploymentRecorderContext
from ai.backend.manager.sokovan.deployment.types import (
    DeploymentExecutionResult,
    DeploymentWithHistory,
)
from ai.backend.manager.views.replica_group import ReplicaGroupServingView


def _build_deployment(
    *,
    has_current_revision: bool,
    primary_replica_group_id: ReplicaGroupID | None = None,
    target_replica_group_id: ReplicaGroupID | None = None,
    replica_count: int = 1,
    has_primary_group: bool = True,
) -> DeploymentWithHistory:
    current_revision: ModelRevisionData | None = None
    if has_current_revision:
        current_mock = MagicMock()
        current_mock.id = DeploymentRevisionID(uuid4())
        current_revision = cast(ModelRevisionData, current_mock)

    deploying_mock = MagicMock()
    deploying_mock.id = DeploymentRevisionID(uuid4())
    if has_primary_group and primary_replica_group_id is None:
        primary_replica_group_id = ReplicaGroupID(uuid4())

    return DeploymentWithHistory(
        deployment_info=DeploymentInfo(
            primary_replica_group_id=primary_replica_group_id,
            id=DeploymentID(uuid4()),
            metadata=DeploymentMetadata(
                name="test-deployment",
                domain="default",
                project=uuid4(),
                resource_group="default",
                created_user=uuid4(),
                session_owner=uuid4(),
                created_at=datetime.now(tzutc()),
                revision_history_limit=10,
            ),
            state=DeploymentState(
                lifecycle=EndpointLifecycle.DEPLOYING,
                scaling_state=ScalingState.STABLE,
                retry_count=0,
            ),
            replica=ReplicaData(
                replica_count=replica_count,
                desired_replica_count=replica_count,
            ),
            network=DeploymentNetworkData(
                open_to_public=False,
                access_token_ids=None,
                url="http://endpoint/v1",
                preferred_domain_name=None,
            ),
            current_revision=current_revision,
            deploying_revision=cast(ModelRevisionData, deploying_mock),
            sub_step=DeploymentLifecycleSubStep.DEPLOYING_ROLLING_BACK,
            options=DeploymentOptions(),
            target_replica_group_id=target_replica_group_id,
        ),
        last_history=None,
    )


def _target_group(
    deployment: DeploymentWithHistory,
    *,
    group_id: ReplicaGroupID,
    serving: int,
    converged: bool = False,
    has_revision: bool = True,
) -> ReplicaGroupServingView:
    """The target group of an initial deploy. Its rollout holds the revision as the target one
    until it converges, and as the current one after (``converged``)."""
    info = deployment.deployment_info
    assert info.deploying_revision is not None
    revision_id = info.deploying_revision.id if has_revision else None
    return ReplicaGroupServingView(
        group_id=group_id,
        deployment_id=info.id,
        current_revision_id=revision_id if converged else None,
        target_revision_id=None if converged else revision_id,
        current_serving_replica_count=serving if converged else 0,
        target_serving_replica_count=0 if converged else serving,
    )


def _group_writes(repo: AsyncMock) -> dict[ReplicaGroupID, dict[str, Any]]:
    """The column values written per replica group, merged over the updaters."""
    written: dict[ReplicaGroupID, dict[str, Any]] = {}
    for updater in repo.apply_writes.await_args.kwargs["group_updaters"]:
        written.setdefault(updater.replica_group_id, {}).update(updater.build_values())
    return written


def _endpoint_writes(repo: AsyncMock) -> dict[DeploymentID, dict[str, Any]]:
    """The column values written per endpoint."""
    return {
        updater.deployment_id: updater.build_values()
        for updater in repo.apply_writes.await_args.kwargs["endpoint_updaters"]
    }


async def _execute(
    handler: DeployingRollingBackHandler, deployments: list[DeploymentWithHistory]
) -> DeploymentExecutionResult:
    """Run the handler inside the recorder scope the coordinator opens around it."""
    with DeploymentRecorderContext.scope(
        handler.name(), entity_ids=[d.deployment_info.id for d in deployments]
    ):
        return await handler.execute(deployments)


@pytest.fixture
def mock_deployment_repo() -> AsyncMock:
    return AsyncMock()


@pytest.fixture
def mock_replica_group_repo() -> AsyncMock:
    repo = AsyncMock()
    repo.search_serving_views = AsyncMock(return_value=[])
    return repo


@pytest.fixture
def handler(
    mock_deployment_repo: AsyncMock,
    mock_replica_group_repo: AsyncMock,
) -> DeployingRollingBackHandler:
    return DeployingRollingBackHandler(
        route_controller=AsyncMock(),
        deployment_repo=mock_deployment_repo,
        replica_group_repository=mock_replica_group_repo,
    )


class TestDeployingRollingBackHandler:
    """Tests for DeployingRollingBackHandler."""

    async def test_with_current_revision_clears_and_marks_success(
        self,
        handler: DeployingRollingBackHandler,
        mock_deployment_repo: AsyncMock,
    ) -> None:
        deployment = _build_deployment(has_current_revision=True)

        result = await _execute(handler, [deployment])

        assert len(result.successes) == 1
        assert result.successes[0] is deployment
        assert result.failures == []
        mock_deployment_repo.clear_deploying_revision.assert_awaited_once_with({
            deployment.deployment_info.id
        })

    async def test_rolling_redeploy_drops_the_target_and_refills_the_current_revision(
        self,
        handler: DeployingRollingBackHandler,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        group_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=True,
            primary_replica_group_id=group_id,
            target_replica_group_id=group_id,
            replica_count=3,
        )

        result = await _execute(handler, [deployment])

        assert result.successes == [deployment]
        # The current revision is not written: the group stays on the one it had.
        assert _group_writes(mock_replica_group_repo) == {
            group_id: {
                "lifecycle": ReplicaGroupLifecycle.STABLE,
                "desired_current_replica_count": 3,
                "desired_target_replica_count": 0,
                "scaling_status": ReplicaGroupScalingStatus.SCALING,
                "target_revision_id": None,
            }
        }
        assert _endpoint_writes(mock_replica_group_repo) == {
            deployment.deployment_info.id: {"target_replica_group_id": None}
        }

    async def test_without_current_revision_is_failure(
        self,
        handler: DeployingRollingBackHandler,
        mock_deployment_repo: AsyncMock,
    ) -> None:
        deployment = _build_deployment(has_current_revision=False)

        result = await _execute(handler, [deployment])

        assert result.successes == []
        assert len(result.failures) == 1
        assert result.failures[0].deployment_info is deployment
        mock_deployment_repo.clear_deploying_revision.assert_not_awaited()

    async def test_mixed_batch_separates_successes_and_failures(
        self,
        handler: DeployingRollingBackHandler,
        mock_deployment_repo: AsyncMock,
    ) -> None:
        with_revision = _build_deployment(has_current_revision=True)
        without_revision = _build_deployment(has_current_revision=False)

        result = await _execute(handler, [with_revision, without_revision])

        assert [d.deployment_info.id for d in result.successes] == [
            with_revision.deployment_info.id
        ]
        assert [e.deployment_info.deployment_info.id for e in result.failures] == [
            without_revision.deployment_info.id
        ]
        mock_deployment_repo.clear_deploying_revision.assert_awaited_once_with({
            with_revision.deployment_info.id
        })

    def test_status_transitions_route_failures_to_destroying(self) -> None:
        transitions = DeployingRollingBackHandler.status_transitions()

        assert transitions.success is not None
        assert transitions.success.lifecycle == EndpointLifecycle.READY
        for failure_transition in (
            transitions.need_retry,
            transitions.expired,
            transitions.give_up,
        ):
            assert failure_transition is not None
            assert failure_transition.lifecycle == EndpointLifecycle.DESTROYING


class TestInitialDeployRollback:
    """An initial deploy has no revision to restore, so what it does depends on its replicas."""

    async def test_with_no_replica_serving_is_a_failure(
        self,
        handler: DeployingRollingBackHandler,
        mock_deployment_repo: AsyncMock,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        group_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=group_id,
            target_replica_group_id=group_id,
            replica_count=3,
        )
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(deployment, group_id=group_id, serving=0)
        ]

        result = await _execute(handler, [deployment])

        assert result.successes == []
        assert [(e.deployment_info, e.reason) for e in result.failures] == [
            (deployment, "Initial deployment has no serving replica")
        ]
        mock_replica_group_repo.apply_writes.assert_not_awaited()
        mock_deployment_repo.clear_deploying_revision.assert_not_awaited()

    async def test_with_its_target_group_gone_is_a_failure(
        self,
        handler: DeployingRollingBackHandler,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        deployment = _build_deployment(
            has_current_revision=False, target_replica_group_id=ReplicaGroupID(uuid4())
        )

        result = await _execute(handler, [deployment])

        assert result.successes == []
        assert [e.deployment_info for e in result.failures] == [deployment]
        mock_replica_group_repo.apply_writes.assert_not_awaited()

    async def test_with_a_target_group_holding_no_revision_is_a_failure(
        self,
        handler: DeployingRollingBackHandler,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        group_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=group_id,
            target_replica_group_id=group_id,
        )
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(
                deployment, group_id=group_id, serving=1, converged=True, has_revision=False
            )
        ]

        result = await _execute(handler, [deployment])

        assert result.successes == []
        assert [e.deployment_info for e in result.failures] == [deployment]
        mock_replica_group_repo.apply_writes.assert_not_awaited()

    async def test_rolling_with_replicas_serving_keeps_the_target_revision(
        self,
        handler: DeployingRollingBackHandler,
        mock_deployment_repo: AsyncMock,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        group_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=group_id,
            target_replica_group_id=group_id,
            replica_count=3,
        )
        info = deployment.deployment_info
        assert info.deploying_revision is not None
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(deployment, group_id=group_id, serving=2)
        ]

        result = await _execute(handler, [deployment])

        assert result.successes == [deployment]
        assert result.failures == []
        assert _group_writes(mock_replica_group_repo) == {
            group_id: {
                "lifecycle": ReplicaGroupLifecycle.STABLE,
                "desired_current_replica_count": 3,
                "desired_target_replica_count": 0,
                "scaling_status": ReplicaGroupScalingStatus.SCALING,
                "current_revision_id": info.deploying_revision.id,
                "target_revision_id": None,
            }
        }
        assert _endpoint_writes(mock_replica_group_repo) == {
            info.id: {"target_replica_group_id": None}
        }
        mock_deployment_repo.clear_deploying_revision.assert_awaited_once_with({info.id})

    async def test_blue_green_with_replicas_serving_makes_the_target_primary(
        self,
        handler: DeployingRollingBackHandler,
        mock_deployment_repo: AsyncMock,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        primary_id = ReplicaGroupID(uuid4())
        target_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=primary_id,
            target_replica_group_id=target_id,
            replica_count=3,
        )
        info = deployment.deployment_info
        assert info.deploying_revision is not None
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(deployment, group_id=target_id, serving=1)
        ]

        result = await _execute(handler, [deployment])

        assert result.successes == [deployment]
        assert _group_writes(mock_replica_group_repo) == {
            target_id: {
                "lifecycle": ReplicaGroupLifecycle.STABLE,
                "desired_current_replica_count": 3,
                "desired_target_replica_count": 0,
                "scaling_status": ReplicaGroupScalingStatus.SCALING,
                "current_revision_id": info.deploying_revision.id,
                "target_revision_id": None,
                "traffic_weight": 100,
            },
            primary_id: {"lifecycle": ReplicaGroupLifecycle.DRAINING, "traffic_weight": 0},
        }
        assert _endpoint_writes(mock_replica_group_repo) == {
            info.id: {"primary_replica_group_id": target_id, "target_replica_group_id": None}
        }
        mock_deployment_repo.clear_deploying_revision.assert_awaited_once_with({info.id})

    async def test_a_batch_keeps_only_the_initial_deploys_that_serve(
        self,
        handler: DeployingRollingBackHandler,
        mock_deployment_repo: AsyncMock,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        serving_group = ReplicaGroupID(uuid4())
        idle_group = ReplicaGroupID(uuid4())
        serving = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=serving_group,
            target_replica_group_id=serving_group,
        )
        idle = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=idle_group,
            target_replica_group_id=idle_group,
        )
        rolled_back = _build_deployment(has_current_revision=True)
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(serving, group_id=serving_group, serving=1),
            _target_group(idle, group_id=idle_group, serving=0),
        ]

        result = await _execute(handler, [serving, idle, rolled_back])

        assert result.successes == [serving, rolled_back]
        assert [e.deployment_info for e in result.failures] == [idle]
        assert set(_group_writes(mock_replica_group_repo)) == {serving_group}
        mock_deployment_repo.clear_deploying_revision.assert_awaited_once_with({
            serving.deployment_info.id,
            rolled_back.deployment_info.id,
        })

    async def test_blue_green_whose_target_group_converged_makes_it_primary(
        self,
        handler: DeployingRollingBackHandler,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        primary_id = ReplicaGroupID(uuid4())
        target_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=primary_id,
            target_replica_group_id=target_id,
            replica_count=2,
        )
        info = deployment.deployment_info
        assert info.deploying_revision is not None
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(deployment, group_id=target_id, serving=2, converged=True)
        ]

        result = await _execute(handler, [deployment])

        assert result.successes == [deployment]
        assert _group_writes(mock_replica_group_repo) == {
            target_id: {
                "lifecycle": ReplicaGroupLifecycle.STABLE,
                "desired_current_replica_count": 2,
                "desired_target_replica_count": 0,
                "scaling_status": ReplicaGroupScalingStatus.SCALING,
                "current_revision_id": info.deploying_revision.id,
                "target_revision_id": None,
                "traffic_weight": 100,
            },
            primary_id: {"lifecycle": ReplicaGroupLifecycle.DRAINING, "traffic_weight": 0},
        }
        assert _endpoint_writes(mock_replica_group_repo) == {
            info.id: {"primary_replica_group_id": target_id, "target_replica_group_id": None}
        }

    async def test_blue_green_with_no_primary_group_writes_only_the_target(
        self,
        handler: DeployingRollingBackHandler,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        target_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=False,
            target_replica_group_id=target_id,
            has_primary_group=False,
        )
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(deployment, group_id=target_id, serving=1)
        ]

        result = await _execute(handler, [deployment])

        assert result.successes == [deployment]
        assert set(_group_writes(mock_replica_group_repo)) == {target_id}
        assert _endpoint_writes(mock_replica_group_repo) == {
            deployment.deployment_info.id: {
                "primary_replica_group_id": target_id,
                "target_replica_group_id": None,
            }
        }

    async def test_rolling_whose_group_converged_meanwhile_stays_on_its_revision(
        self,
        handler: DeployingRollingBackHandler,
        mock_replica_group_repo: AsyncMock,
    ) -> None:
        group_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=group_id,
            target_replica_group_id=group_id,
            replica_count=2,
        )
        info = deployment.deployment_info
        assert info.deploying_revision is not None
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(deployment, group_id=group_id, serving=2, converged=True)
        ]

        result = await _execute(handler, [deployment])

        assert result.successes == [deployment]
        assert _group_writes(mock_replica_group_repo) == {
            group_id: {
                "lifecycle": ReplicaGroupLifecycle.STABLE,
                "desired_current_replica_count": 2,
                "desired_target_replica_count": 0,
                "scaling_status": ReplicaGroupScalingStatus.SCALING,
                "current_revision_id": info.deploying_revision.id,
                "target_revision_id": None,
            }
        }
        assert _endpoint_writes(mock_replica_group_repo) == {
            info.id: {"target_replica_group_id": None}
        }

    @pytest.mark.parametrize(
        ("serving", "expected_detail"),
        [(2, "2 of 3 replicas serving"), (0, "0 of 3 replicas serving")],
        ids=["kept", "destroyed"],
    )
    async def test_the_serving_count_goes_on_the_record_either_way(
        self,
        handler: DeployingRollingBackHandler,
        mock_replica_group_repo: AsyncMock,
        serving: int,
        expected_detail: str,
    ) -> None:
        group_id = ReplicaGroupID(uuid4())
        deployment = _build_deployment(
            has_current_revision=False,
            primary_replica_group_id=group_id,
            target_replica_group_id=group_id,
            replica_count=3,
        )
        mock_replica_group_repo.search_serving_views.return_value = [
            _target_group(deployment, group_id=group_id, serving=serving)
        ]

        with DeploymentRecorderContext.scope(
            handler.name(), entity_ids=[deployment.deployment_info.id]
        ) as pool:
            await handler.execute([deployment])
            record = pool.build_all_records()[deployment.deployment_info.id]

        assert [(step.name, step.detail) for phase in record.phases for step in phase.steps] == [
            ("check_serving_replicas", expected_detail)
        ]
