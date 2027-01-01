"""Unit tests for DeploymentAdapter DTO conversions."""

from __future__ import annotations

from collections.abc import Sequence
from datetime import UTC, datetime
from typing import Any, override
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest

from ai.backend.common.config import ModelConfig, ModelDefinition, ModelServiceConfig
from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.auto_scaling_rule import AutoScalingRuleID
from ai.backend.common.data.entity.deployment import DeploymentEntityType, DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.deployment_token import DeploymentTokenID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.replica_group import ReplicaGroupID
from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.types import EntityIdentifier
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.model_deployment.types import (
    ActivenessStatus,
    DeploymentStrategy,
    LivenessStatus,
    ModelDeploymentStatus,
    ReadinessStatus,
)
from ai.backend.common.data.model_deployment.types import RouteSubStatus as CommonRouteSubStatus
from ai.backend.common.data.user.types import UserData, UserRole
from ai.backend.common.dto.manager.v2.deployment.request import (
    AdminSearchDeploymentsInput,
    CreateDeploymentInput,
    DeploymentStrategyInput,
    ModelDeploymentMetadataInput,
    ModelDeploymentNetworkAccessInput,
    ScopedSearchDeploymentsInput,
    UpdateDeploymentInput,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    ReplicaFailureHintInfo,
    ReplicaFailureInfo,
    ReplicaMissingResourceInfo,
    ReplicaWaitInfo,
)
from ai.backend.common.dto.manager.v2.deployment.types import DeploymentScope
from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
from ai.backend.common.schema.deployment import RollingUpdateSpec
from ai.backend.common.types import (
    AutoScalingMetricSource,
    ClusterMode,
    MountPermission,
    ResourceSlot,
)
from ai.backend.manager.actions.monitors.action_monitors import ActionMonitors
from ai.backend.manager.actions.registry.registry import ProcessorRegistry
from ai.backend.manager.actions.registry.types import GroupMeta, ProcessorDependencies
from ai.backend.manager.actions.v2.bulk.result import PartialBulkEntityResult, PartialBulkResult
from ai.backend.manager.actions.v2.global_scope.validator.refusing import (
    RefusingGlobalActionValidator,
)
from ai.backend.manager.actions.v2.ops.result import (
    BulkFieldOpsResult,
    OwnedFieldsOpsResult,
    ScopedBatchOpsResult,
)
from ai.backend.manager.actions.v2.scope.base import BaseScopeAction
from ai.backend.manager.actions.v2.scope.validator.base import ScopeActionValidator
from ai.backend.manager.actions.v2.trigger import ActionTriggerMeta
from ai.backend.manager.actions.v2.validators import ActionValidators
from ai.backend.manager.api.adapters.deployment.adapter import (
    DeploymentAdapter,
)
from ai.backend.manager.data.deployment.route_error import (
    ReplicaFailureData,
    ReplicaMissingResourceData,
    ReplicaWaitData,
    RouteErrorData,
)
from ai.backend.manager.data.deployment.types import (
    ClusterConfigData,
    DeploymentNetworkData,
    DeploymentOptions,
    DeploymentPolicyData,
    ExecutionData,
    ModelDeploymentAccessTokenData,
    ModelDeploymentAutoScalingRuleData,
    ModelDeploymentData,
    ModelDeploymentMetadataInfo,
    ModelMountConfigData,
    ModelReplicaData,
    ModelRevisionData,
    ModelRuntimeConfigData,
    PresetAttributionData,
    ReplicaStateData,
    ResourceConfigData,
    RouteHealthStatus,
    RouteStatus,
    RouteSubStatus,
    RouteTrafficStatus,
)
from ai.backend.manager.data.model_serving.types import ScalingState
from ai.backend.manager.errors.auth import InsufficientPrivilege
from ai.backend.manager.errors.base.field import FieldNotFoundError
from ai.backend.manager.errors.common import GenericForbidden
from ai.backend.manager.repositories.ops.repository import OpsRepository
from ai.backend.manager.services.deployment.actions.create_deployment import CreateDeploymentAction
from ai.backend.manager.services.deployment.actions.update_deployment import UpdateDeploymentAction
from ai.backend.manager.services.deployment.processors import DeploymentProcessors

DENIED_TOKEN = DeploymentTokenID(uuid4())


class TestRevisionDataToDTO:
    """Tests for DeploymentAdapter._revision_data_to_dto conversion."""

    def test_model_definition_is_mapped_to_revision_dto(self) -> None:
        revision = ModelRevisionData(
            id=DeploymentRevisionID(uuid4()),
            deployment_id=DeploymentID(uuid4()),
            revision_number=1,
            cluster_config=ClusterConfigData(
                mode=ClusterMode.SINGLE_NODE,
                size=1,
            ),
            resource_config=ResourceConfigData(
                resource_group_name="default",
                resource_slot=ResourceSlot({"cpu": "2"}),
            ),
            model_runtime_config=ModelRuntimeConfigData(
                runtime_variant_id=RuntimeVariantID(uuid4()),
            ),
            model_mount_config=ModelMountConfigData(
                vfolder_id=VFolderUUID(uuid4()),
                mount_destination="/models",
                definition_path="model-definition.yaml",
                extra_mounts=[],
                model_mount_perm=MountPermission.READ_ONLY,
            ),
            model_definition=ModelDefinition(
                models=[
                    ModelConfig(
                        name="demo-model",
                        model_path="/models/demo",
                        service=ModelServiceConfig(
                            start_command="python serve.py",
                            port=8000,
                        ),
                    ),
                ],
            ),
            created_at=datetime(2024, 1, 1, tzinfo=UTC),
            image_id=ImageID(uuid4()),
            execution=ExecutionData(
                startup_command=None,
                bootstrap_script=None,
                callback_url=None,
            ),
            revision_preset=PresetAttributionData(preset_id=None, values=[]),
        )

        dto = DeploymentAdapter._revision_data_to_dto(revision)

        assert dto.model_definition is not None
        assert dto.model_definition.models[0].name == "demo-model"
        service = dto.model_definition.models[0].service
        assert service is not None
        assert service.port == 8000
        assert service.command == "python serve.py"
        assert service.start_command == ["python", "serve.py"]


class _RecordingScopeValidator(ScopeActionValidator):
    """Lets every scoped read through and keeps the scopes it was asked about."""

    def __init__(self) -> None:
        self.seen: list[Sequence[EntityIdentifier]] = []

    @override
    async def validate(self, action: BaseScopeAction, meta: ActionTriggerMeta) -> None:
        self.seen.append(action.scope_targets())


class TestDeploymentSearchGates:
    """my/project searches are answered by the scope gate, not the global one.

    The processors come from the production wiring with the global gate replaced by a
    refusal and the scope gate by a recorder, so a regular user's search passing proves
    it left the global path and names the scope it is answered for.
    """

    @pytest.fixture
    def regular_user(self) -> UserData:
        return UserData(
            user_id=uuid4(),
            is_authorized=True,
            is_admin=False,
            is_superadmin=False,
            role=UserRole.USER,
            domain_name="default",
            domain_id=DomainID(uuid4()),
        )

    @pytest.fixture
    def scope_gate(self) -> _RecordingScopeValidator:
        return _RecordingScopeValidator()

    @pytest.fixture
    def adapter(self, scope_gate: _RecordingScopeValidator) -> DeploymentAdapter:
        repository: OpsRepository[Any] = OpsRepository(MagicMock())
        registry: ProcessorRegistry[Any] = ProcessorRegistry(
            ProcessorDependencies(
                monitors=ActionMonitors(),
                validators=ActionValidators(
                    scope=[scope_gate],
                    global_scope=[RefusingGlobalActionValidator()],
                ),
                repository=repository,
            )
        )
        service = MagicMock()
        service.scoped_search_deployments = AsyncMock(
            return_value=ScopedBatchOpsResult(
                items=[], total_count=0, has_next_page=False, has_previous_page=False
            )
        )
        processors = MagicMock()
        processors.deployment = DeploymentProcessors(
            registry.group(GroupMeta(DeploymentEntityType())), service
        )
        return DeploymentAdapter(processors.deployment, MagicMock())

    async def test_scoped_search_is_answered_for_the_user_scope(
        self,
        adapter: DeploymentAdapter,
        scope_gate: _RecordingScopeValidator,
        regular_user: UserData,
    ) -> None:
        with with_user_context(regular_user):
            payload = await adapter.scoped_search(
                ScopedSearchDeploymentsInput(
                    scope=DeploymentScope(user=[UUIDScope(value=regular_user.user_id)]),
                    limit=10,
                    offset=0,
                )
            )

        assert payload.total_count == 0
        assert scope_gate.seen == [[regular_user.user_id]]

    async def test_project_search_is_answered_for_the_project_scope(
        self,
        adapter: DeploymentAdapter,
        scope_gate: _RecordingScopeValidator,
        regular_user: UserData,
    ) -> None:
        project_id = uuid4()
        with with_user_context(regular_user):
            payload = await adapter.project_search(
                project_id, AdminSearchDeploymentsInput(limit=10, offset=0)
            )

        assert payload.total_count == 0
        assert scope_gate.seen == [[project_id]]

    async def test_admin_search_keeps_the_superadmin_gate(
        self,
        adapter: DeploymentAdapter,
        regular_user: UserData,
    ) -> None:
        with with_user_context(regular_user), pytest.raises(InsufficientPrivilege):
            await adapter.admin_search(AdminSearchDeploymentsInput(limit=10, offset=0))


class TestFieldBatchLoads:
    """The field DataLoaders answer per named row, each checked through its deployment."""

    @pytest.fixture
    def token(self) -> ModelDeploymentAccessTokenData:
        return ModelDeploymentAccessTokenData(
            id=uuid4(),
            token="tok",
            expires_at=None,
            created_at=datetime(2024, 1, 1, tzinfo=UTC),
        )

    @pytest.fixture
    def denial(self) -> GenericForbidden:
        return GenericForbidden("no read on this deployment")

    @pytest.fixture
    def adapter(
        self, token: ModelDeploymentAccessTokenData, denial: GenericForbidden
    ) -> tuple[DeploymentAdapter, MagicMock]:
        processors = MagicMock()
        processors.deployment.bulk_get_access_tokens.run = AsyncMock(
            return_value=BulkFieldOpsResult(
                successes={DeploymentTokenID(token.id): token},
                errors={DENIED_TOKEN: denial},
            )
        )
        return DeploymentAdapter(processors.deployment, MagicMock()), processors

    async def test_access_tokens_answer_per_id(
        self,
        adapter: tuple[DeploymentAdapter, MagicMock],
        token: ModelDeploymentAccessTokenData,
        denial: GenericForbidden,
    ) -> None:
        deployment_adapter, processors = adapter
        absent = DeploymentTokenID(uuid4())

        nodes = await deployment_adapter.batch_load_access_tokens_by_ids([
            DeploymentTokenID(token.id),
            DENIED_TOKEN,
            absent,
        ])

        node, refused, missing = nodes
        assert node is not None and not isinstance(node, Exception)
        assert node.id == token.id
        # A denial reaches the resolver; an id matching nothing stays None.
        assert refused is denial
        assert missing is None
        action = processors.deployment.bulk_get_access_tokens.run.await_args.args[0]
        assert list(action.field_ids()) == [
            DeploymentTokenID(token.id),
            DENIED_TOKEN,
            DeploymentTokenID(absent),
        ]

    async def test_a_batch_naming_no_row_is_every_id_missing(
        self, adapter: tuple[DeploymentAdapter, MagicMock]
    ) -> None:
        deployment_adapter, processors = adapter
        processors.deployment.bulk_get_access_tokens.run = AsyncMock(
            side_effect=FieldNotFoundError(
                field_type=DeploymentRevisionID.field_type(),
            )
        )

        assert await deployment_adapter.batch_load_access_tokens_by_ids([
            DeploymentTokenID(uuid4()),
            DeploymentTokenID(uuid4()),
        ]) == [
            None,
            None,
        ]

    async def test_no_ids_read_nothing(self, adapter: tuple[DeploymentAdapter, MagicMock]) -> None:
        deployment_adapter, processors = adapter
        assert await deployment_adapter.batch_load_access_tokens_by_ids([]) == []
        processors.deployment.bulk_get_access_tokens.run.assert_not_awaited()

    def _deployment(
        self, deployment_id: DeploymentID, group_id: ReplicaGroupID
    ) -> ModelDeploymentData:
        return ModelDeploymentData(
            id=deployment_id,
            metadata=ModelDeploymentMetadataInfo(
                name="deployment",
                status=ModelDeploymentStatus.READY,
                tags=[],
                project_id=uuid4(),
                domain_name="default",
                resource_group_name="default",
                created_at=datetime(2024, 1, 1, tzinfo=UTC),
                updated_at=datetime(2024, 1, 1, tzinfo=UTC),
            ),
            network_access=DeploymentNetworkData(
                open_to_public=False, access_token_ids=None, url=None, preferred_domain_name=None
            ),
            current_revision_id=None,
            deploying_revision_id=None,
            revision_history_ids=[],
            scaling_rule_ids=[],
            replica_state=ReplicaStateData(
                replica_count=1, desired_replica_count=1, replica_ids=[]
            ),
            default_deployment_strategy=DeploymentStrategy.ROLLING,
            created_user_id=uuid4(),
            options=DeploymentOptions(),
            scaling_state=ScalingState.STABLE,
            primary_replica_group_id=group_id,
        )

    async def test_deployments_answer_per_id_with_their_current_revision(self) -> None:
        readable = DeploymentID(uuid4())
        denied = DeploymentID(uuid4())
        absent = DeploymentID(uuid4())
        group_id = ReplicaGroupID(uuid4())
        current = DeploymentRevisionID(uuid4())
        denial = GenericForbidden("no read on this deployment")
        group = MagicMock(current_revision_id=current)
        processors = MagicMock()
        processors.deployment.bulk_get.run = AsyncMock(
            return_value=PartialBulkResult(
                items=[
                    PartialBulkEntityResult[ModelDeploymentData].succeeded(
                        readable, self._deployment(readable, group_id)
                    ),
                    PartialBulkEntityResult[ModelDeploymentData].denied(denied, denial),
                    PartialBulkEntityResult[ModelDeploymentData].nothing(absent),
                ]
            )
        )
        processors.deployment.bulk_get_replica_groups.run = AsyncMock(
            return_value=BulkFieldOpsResult(successes={group_id: group}, errors={})
        )
        deployment_adapter = DeploymentAdapter(processors.deployment, MagicMock())

        node, refused, missing = await deployment_adapter.batch_load_by_ids([
            readable,
            denied,
            absent,
        ])

        assert node is not None and not isinstance(node, Exception)
        assert node.id == readable
        assert node.current_revision_id == current
        assert refused is denial
        assert missing is None

    async def test_no_deployment_ids_read_nothing(self) -> None:
        processors = MagicMock()
        processors.deployment.bulk_get.run = AsyncMock()
        deployment_adapter = DeploymentAdapter(processors.deployment, MagicMock())

        assert await deployment_adapter.batch_load_by_ids([]) == []
        processors.deployment.bulk_get.run.assert_not_awaited()

    async def test_auto_scaling_rules_answer_per_id(self) -> None:
        rule = ModelDeploymentAutoScalingRuleData(
            id=uuid4(),
            model_deployment_id=uuid4(),
            metric_source=AutoScalingMetricSource.KERNEL,
            metric_name="cpu_util",
            min_threshold=None,
            max_threshold=None,
            step_size=1,
            time_window=60,
            min_replicas=None,
            max_replicas=None,
            created_at=datetime(2024, 1, 1, tzinfo=UTC),
            last_triggered_at=None,
        )
        denied = AutoScalingRuleID(uuid4())
        absent = AutoScalingRuleID(uuid4())
        denial = GenericForbidden("no read on this deployment")
        processors = MagicMock()
        processors.deployment.bulk_get_auto_scaling_rules.run = AsyncMock(
            return_value=BulkFieldOpsResult(
                successes={AutoScalingRuleID(rule.id): rule},
                errors={denied: denial},
            )
        )
        deployment_adapter = DeploymentAdapter(processors.deployment, MagicMock())

        node, refused, missing = await deployment_adapter.batch_load_auto_scaling_rules_by_ids([
            rule.id,
            denied,
            absent,
        ])

        assert node is not None and not isinstance(node, Exception)
        assert node.id == rule.id
        assert refused is denial
        assert missing is None

    async def test_no_auto_scaling_rule_ids_read_nothing(self) -> None:
        processors = MagicMock()
        processors.deployment.bulk_get_auto_scaling_rules.run = AsyncMock()
        deployment_adapter = DeploymentAdapter(processors.deployment, MagicMock())

        assert await deployment_adapter.batch_load_auto_scaling_rules_by_ids([]) == []
        processors.deployment.bulk_get_auto_scaling_rules.run.assert_not_awaited()

    async def test_policies_answer_per_deployment(self) -> None:
        deployment_id = DeploymentID(uuid4())
        policy = DeploymentPolicyData(
            id=uuid4(),
            endpoint=deployment_id,
            strategy=DeploymentStrategy.ROLLING,
            strategy_spec=RollingUpdateSpec(),
            created_at=datetime(2024, 1, 1, tzinfo=UTC),
            updated_at=datetime(2024, 1, 1, tzinfo=UTC),
        )
        processors = MagicMock()
        processors.deployment.bulk_get_deployment_policies.run = AsyncMock(
            return_value=OwnedFieldsOpsResult(designated={deployment_id: policy})
        )
        deployment_adapter = DeploymentAdapter(processors.deployment, MagicMock())
        without_policy = DeploymentID(uuid4())

        nodes = await deployment_adapter.batch_load_policies_by_endpoint_ids([
            deployment_id,
            without_policy,
        ])

        node, none = nodes
        assert node is not None and node.id == policy.id
        assert none is None
        assert processors.deployment.bulk_get_deployment_policies.run.await_args is not None
        action = processors.deployment.bulk_get_deployment_policies.run.await_args.args[0]
        assert list(action.owner_ids()) == [deployment_id, DeploymentID(without_policy)]


class _Reached(Exception):
    """Stops a call at the processor so the action it was given can be read."""


class TestDesignatedAgentInputs:
    """The create and update inputs reach their actions as a set of agent UUIDs."""

    @pytest.fixture
    def processors(self) -> MagicMock:
        processors = MagicMock()
        processors.deployment.create_deployment.run = AsyncMock(side_effect=_Reached)
        processors.deployment.update_deployment.run = AsyncMock(side_effect=_Reached)
        return processors

    @pytest.fixture
    def adapter(self, processors: MagicMock) -> DeploymentAdapter:
        return DeploymentAdapter(processors.deployment, MagicMock())

    def _creating(self, designated_agent_ids: list[UUID] | None) -> CreateDeploymentInput:
        return CreateDeploymentInput(
            metadata=ModelDeploymentMetadataInput(
                project_id=uuid4(),
                domain_name="default",
                resource_group_name=ResourceGroupName("default"),
                designated_agent_ids=designated_agent_ids,
            ),
            network_access=ModelDeploymentNetworkAccessInput(),
            default_deployment_strategy=DeploymentStrategyInput(type=DeploymentStrategy.ROLLING),
            replica_count=1,
        )

    async def _created_with(
        self, adapter: DeploymentAdapter, processors: MagicMock, input: CreateDeploymentInput
    ) -> frozenset[AgentUUID]:
        with pytest.raises(_Reached):
            await adapter.create(input, uuid4())
        action: CreateDeploymentAction = (
            processors.deployment.create_deployment.run.await_args.args[0]
        )
        return action.creator.designated_agents

    async def _updated_with(
        self, adapter: DeploymentAdapter, processors: MagicMock, input: UpdateDeploymentInput
    ) -> frozenset[AgentUUID] | None:
        with pytest.raises(_Reached):
            await adapter.update(input, DeploymentID(uuid4()))
        action: UpdateDeploymentAction = (
            processors.deployment.update_deployment.run.await_args.args[0]
        )
        return action.updater.designated_agents.optional_value()

    async def test_create_takes_each_agent_once(
        self, adapter: DeploymentAdapter, processors: MagicMock
    ) -> None:
        first, second = uuid4(), uuid4()

        designated = await self._created_with(
            adapter, processors, self._creating([first, second, first])
        )

        assert designated == frozenset({AgentUUID(first), AgentUUID(second)})

    async def test_create_without_agents_designates_none(
        self, adapter: DeploymentAdapter, processors: MagicMock
    ) -> None:
        assert await self._created_with(adapter, processors, self._creating(None)) == frozenset()

    async def test_update_omitting_the_agents_leaves_them(
        self, adapter: DeploymentAdapter, processors: MagicMock
    ) -> None:
        assert await self._updated_with(adapter, processors, UpdateDeploymentInput()) is None

    async def test_update_with_null_leaves_them(
        self, adapter: DeploymentAdapter, processors: MagicMock
    ) -> None:
        updating = UpdateDeploymentInput(designated_agent_ids=None)

        assert await self._updated_with(adapter, processors, updating) is None

    async def test_update_with_an_empty_list_clears_them(
        self, adapter: DeploymentAdapter, processors: MagicMock
    ) -> None:
        updating = UpdateDeploymentInput(designated_agent_ids=[])

        assert await self._updated_with(adapter, processors, updating) == frozenset()

    async def test_update_with_agents_replaces_them(
        self, adapter: DeploymentAdapter, processors: MagicMock
    ) -> None:
        agent = uuid4()
        updating = UpdateDeploymentInput(designated_agent_ids=[agent])

        assert await self._updated_with(adapter, processors, updating) == frozenset({
            AgentUUID(agent)
        })


_REPLICA_CREATED_AT = datetime(2026, 12, 1, 9, 0, tzinfo=UTC)
_REPLICA_TRANSITION_AT = datetime(2026, 12, 1, 9, 5, tzinfo=UTC)


def _replica_data(
    status: RouteStatus,
    sub_status: RouteSubStatus | None,
    error: RouteErrorData,
) -> ModelReplicaData:
    return ModelReplicaData(
        id=uuid4(),
        deployment_id=uuid4(),
        revision_id=uuid4(),
        session_id=None,
        readiness_status=ReadinessStatus.NOT_CHECKED,
        liveness_status=LivenessStatus.NOT_CHECKED,
        activeness_status=ActivenessStatus.INACTIVE,
        status=status,
        traffic_status=RouteTrafficStatus.INACTIVE,
        health_status=RouteHealthStatus.NOT_CHECKED,
        detail={},
        created_at=_REPLICA_CREATED_AT,
        sub_status=sub_status,
        last_transition_at=_REPLICA_TRANSITION_AT,
        error=error,
    )


@pytest.fixture
def waiting_error() -> RouteErrorData:
    return RouteErrorData(
        wait=ReplicaWaitData(
            reason="No agent has enough resources",
            missing_resources=(
                ReplicaMissingResourceData(slot_name="cuda.shares", requested="2", available="1"),
            ),
        )
    )


class TestReplicaDataToDTO:
    """Tests for DeploymentAdapter._replica_data_to_dto: sub-status, transition, failure, wait."""

    def test_starting_replica_carries_sub_status_and_transition_time(self) -> None:
        dto = DeploymentAdapter._replica_data_to_dto(
            _replica_data(RouteStatus.PROVISIONING, RouteSubStatus.WARMING_UP, RouteErrorData())
        )

        assert dto.sub_status == CommonRouteSubStatus.WARMING_UP
        assert dto.last_transition_at == _REPLICA_TRANSITION_AT
        assert dto.failure is None
        assert dto.wait is None

    def test_failed_replica_carries_failure(self) -> None:
        error = RouteErrorData(
            failure=ReplicaFailureData(
                phase="check-warming-up-routes",
                message="Route warming-up timed out waiting for healthy probe",
                occurred_at=_REPLICA_TRANSITION_AT,
                hints={"elapsed_seconds": "1805", "initial_delay_seconds": "1800"},
            )
        )

        dto = DeploymentAdapter._replica_data_to_dto(
            _replica_data(RouteStatus.TERMINATING, RouteSubStatus.DRAINING, error)
        )

        assert dto.failure == ReplicaFailureInfo(
            code=None,
            fixable_by=None,
            phase="check-warming-up-routes",
            message="Route warming-up timed out waiting for healthy probe",
            hints=[
                ReplicaFailureHintInfo(name="elapsed_seconds", value="1805"),
                ReplicaFailureHintInfo(name="initial_delay_seconds", value="1800"),
            ],
            log_tail=None,
            occurred_at=_REPLICA_TRANSITION_AT,
        )

    def test_provisioning_replica_carries_wait(self, waiting_error: RouteErrorData) -> None:
        dto = DeploymentAdapter._replica_data_to_dto(
            _replica_data(RouteStatus.PROVISIONING, RouteSubStatus.STARTING, waiting_error)
        )

        assert dto.wait == ReplicaWaitInfo(
            reason="No agent has enough resources",
            missing_resources=[
                ReplicaMissingResourceInfo(slot_name="cuda.shares", requested="2", available="1")
            ],
        )

    def test_wait_is_hidden_after_provisioning(self, waiting_error: RouteErrorData) -> None:
        dto = DeploymentAdapter._replica_data_to_dto(
            _replica_data(RouteStatus.RUNNING, None, waiting_error)
        )

        assert dto.wait is None
