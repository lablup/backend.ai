"""The deployment memory estimate adapter: DTO to action, estimate to DTO, and GraphQL parity."""

from __future__ import annotations

from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import strawberry

from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.data.model_deployment.memory_estimate import (
    AssignedMemory,
    EngineSettings,
    EstimateReason,
    EstimateReasonCode,
    MemoryEstimate,
    MemoryVerdict,
    RequiredMemory,
)
from ai.backend.common.dto.manager.v2.deployment.request import CreateRevisionInput
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.request import (
    EstimateDeploymentMemoryInput,
)
from ai.backend.manager.api.adapters.deployment_memory_estimate.adapter import (
    DeploymentMemoryEstimateAdapter,
)
from ai.backend.manager.api.gql.deployment_memory_estimate.types import (
    DeploymentMemoryEstimateGQL,
)
from ai.backend.manager.services.deployment.actions.estimate_memory import (
    EstimateDeploymentMemoryAction,
    EstimateDeploymentMemoryActionResult,
)

GiB = 1024**3


def _revision() -> CreateRevisionInput:
    return CreateRevisionInput.model_validate({
        "cluster_config": {"mode": "single-node", "size": 1},
        "resource_config": {
            "resource_slots": {"entries": [{"resource_type": "cuda.device", "quantity": "1"}]}
        },
        "image": {"id": str(uuid4())},
        "model_runtime_config": {"runtime_variant_id": str(uuid4())},
        "model_mount_config": {"vfolder_id": str(uuid4()), "mount_destination": "/models"},
    })


def _estimate() -> MemoryEstimate:
    return MemoryEstimate(
        engine=EngineSettings(
            model_path="/models",
            gpu_memory_utilization=0.9,
            tensor_parallel=1,
            pipeline_parallel=1,
            data_parallel=1,
            max_length=None,
            dtype="auto",
            kv_cache_dtype="auto",
            quantization=None,
        ),
        required=RequiredMemory(per_gpu_bytes=10 * GiB, total_bytes=10 * GiB),
        assigned=AssignedMemory(
            requested_gpu_count=2, per_gpu_min_bytes=24 * GiB, per_gpu_max_bytes=40 * GiB
        ),
        usable_per_gpu_bytes=int(24 * GiB * 0.9),
        verdict=MemoryVerdict.SUFFICIENT,
        reasons=(
            EstimateReason(
                EstimateReasonCode.UNUSED_GPUS,
                {"requested_gpu_count": "2", "engine_gpu_count": "1"},
            ),
        ),
    )


class TestDeploymentMemoryEstimateAdapter:
    async def test_input_is_sent_to_the_action_like_deployment_creation(self) -> None:
        processors = MagicMock()
        processors.estimate_memory.run = AsyncMock(
            return_value=EstimateDeploymentMemoryActionResult(estimate=_estimate())
        )
        adapter = DeploymentMemoryEstimateAdapter(processors)
        agent_id = uuid4()
        project_id = uuid4()
        requester = uuid4()
        revision = _revision()

        await adapter.estimate(
            EstimateDeploymentMemoryInput(
                project_id=project_id,
                resource_group_name=ResourceGroupName("default"),
                designated_agent_ids=[agent_id],
                revision=revision,
            ),
            requester,
        )

        action = processors.estimate_memory.run.await_args.args[0]
        assert isinstance(action, EstimateDeploymentMemoryAction)
        assert action.project_id == project_id
        assert action.requester_id == requester
        assert action.resource_group_name == "default"
        assert set(action.designated_agents) == {agent_id}
        assert action.revision.mounts.model_vfolder_id == revision.model_mount_config.vfolder_id
        assert action.revision.mounts.model_mount_destination == "/models"
        assert action.revision.resource_spec is not None
        assert action.revision.resource_spec.resource_slots == {"cuda.device": "1"}
        assert action.revision.execution is not None
        assert (
            action.revision.execution.runtime_variant_id
            == revision.model_runtime_config.runtime_variant_id
        )

    async def test_estimate_is_shaped_into_the_node(self) -> None:
        processors = MagicMock()
        processors.estimate_memory.run = AsyncMock(
            return_value=EstimateDeploymentMemoryActionResult(estimate=_estimate())
        )
        node = await DeploymentMemoryEstimateAdapter(processors).estimate(
            EstimateDeploymentMemoryInput(
                project_id=uuid4(),
                resource_group_name=ResourceGroupName("default"),
                revision=_revision(),
            ),
            uuid4(),
        )

        assert node.verdict == MemoryVerdict.SUFFICIENT
        assert node.required.per_gpu_bytes is not None
        assert node.required.per_gpu_bytes.expr == str(10 * GiB)
        assert node.required.weights_bytes is None
        assert node.gpu_count.requested == 2
        assert node.gpu_count.engine == 1
        assert node.assigned.per_gpu_min_bytes is not None
        assert node.assigned.per_gpu_min_bytes.expr == str(24 * GiB)
        assert node.assigned.usable_per_gpu_bytes is not None
        assert node.assigned.usable_per_gpu_bytes.expr == str(int(24 * GiB * 0.9))
        assert [r.code for r in node.reasons] == [EstimateReasonCode.UNUSED_GPUS]
        assert {v.key: v.value for v in node.reasons[0].values} == {
            "requested_gpu_count": "2",
            "engine_gpu_count": "1",
        }

    async def test_graphql_type_carries_the_same_values_as_the_rest_node(self) -> None:
        processors = MagicMock()
        processors.estimate_memory.run = AsyncMock(
            return_value=EstimateDeploymentMemoryActionResult(estimate=_estimate())
        )
        node = await DeploymentMemoryEstimateAdapter(processors).estimate(
            EstimateDeploymentMemoryInput(
                project_id=uuid4(),
                resource_group_name=ResourceGroupName("default"),
                revision=_revision(),
            ),
            uuid4(),
        )

        gql = DeploymentMemoryEstimateGQL.from_pydantic(node)

        assert gql.verdict == node.verdict
        assert gql.gpu_count.requested == node.gpu_count.requested
        assert gql.gpu_count.engine == node.gpu_count.engine
        assert gql.required.per_gpu_bytes is not None
        assert node.required.per_gpu_bytes is not None
        assert (
            strawberry.asdict(gql.required.per_gpu_bytes)["expr"]
            == node.required.per_gpu_bytes.expr
        )
        assert gql.assigned.usable_per_gpu_bytes is not None
        assert node.assigned.usable_per_gpu_bytes is not None
        assert (
            strawberry.asdict(gql.assigned.usable_per_gpu_bytes)["expr"]
            == node.assigned.usable_per_gpu_bytes.expr
        )
        assert [r.code for r in gql.reasons] == [r.code for r in node.reasons]
        assert gql.engine_settings.gpu_memory_utilization == 0.9
