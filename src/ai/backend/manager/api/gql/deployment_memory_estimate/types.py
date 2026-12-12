"""GraphQL types of the deployment memory estimate."""

from __future__ import annotations

from uuid import UUID

from strawberry import ID

from ai.backend.common.data.model_deployment.memory_estimate import (
    EstimateReasonCode,
    MemoryVerdict,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.request import (
    EstimateDeploymentMemoryInput as EstimateDeploymentMemoryInputDTO,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.response import (
    DeploymentMemoryEstimateNode as DeploymentMemoryEstimateNodeDTO,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.types import (
    AssignedMemoryInfo as AssignedMemoryInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.types import (
    EngineSettingsInfo as EngineSettingsInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.types import (
    EstimateReasonInfo as EstimateReasonInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.types import (
    EstimateReasonValueInfo as EstimateReasonValueInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.types import (
    GpuCountInfo as GpuCountInfoDTO,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.types import (
    RequiredMemoryInfo as RequiredMemoryInfoDTO,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.common_types import BinarySizeInfoGQL
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    PydanticInputMixin,
    gql_enum,
    gql_field,
    gql_pydantic_input,
    gql_pydantic_type,
)
from ai.backend.manager.api.gql.deployment.types.revision import CreateRevisionInput
from ai.backend.manager.api.gql.pydantic_compat import PydanticOutputMixin

MemoryVerdictGQL: type[MemoryVerdict] = gql_enum(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Whether the memory a replica gets fits the model: sufficient, tight (the engine can"
            " fail on its runtime memory), insufficient, or unknown (a value could not be"
            " computed)."
        ),
    ),
    MemoryVerdict,
    name="DeploymentMemoryVerdict",
)

EstimateReasonCodeGQL: type[EstimateReasonCode] = gql_enum(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Why a deployment memory verdict is what it is. Pick the text by code.",
    ),
    EstimateReasonCode,
    name="DeploymentMemoryEstimateReasonCode",
)


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Input of the deployment memory estimate: the deployment information and the"
            " revision, the same input as deployment creation."
        ),
    ),
    name="EstimateDeploymentMemoryInput",
)
class EstimateDeploymentMemoryInputGQL(PydanticInputMixin[EstimateDeploymentMemoryInputDTO]):
    project_id: ID = gql_field(description="Project ID the deployment is created in.")
    resource_group_name: str = gql_field(description="Resource group the replicas run in.")
    designated_agent_ids: list[UUID] | None = gql_field(
        description=(
            "UUIDs of the agents the route sessions are placed on. Each must belong to the"
            " resource group."
        ),
        default=None,
    )
    revision: CreateRevisionInput = gql_field(
        description="The revision to estimate, the same input as deployment creation."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="The engine settings the deployment memory estimate read.",
    ),
    model=EngineSettingsInfoDTO,
    name="DeploymentMemoryEngineSettings",
)
class EngineSettingsGQL(PydanticOutputMixin[EngineSettingsInfoDTO]):
    model_path: str | None = gql_field(description="Model path the engine loads.")
    gpu_memory_utilization: float = gql_field(
        description="Share of the GPU memory the engine uses (0 to 1)."
    )
    tensor_parallel: int = gql_field(description="Tensor parallel size.")
    pipeline_parallel: int = gql_field(description="Pipeline parallel size.")
    data_parallel: int = gql_field(description="Data parallel size.")
    max_length: int | None = gql_field(description="Maximum sequence length, if set.")
    dtype: str = gql_field(description="Data type of the weights.")
    kv_cache_dtype: str = gql_field(description="Data type of the KV cache.")
    quantization: str | None = gql_field(description="Quantization method, if set.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Memory the model needs. A null value could not be computed.",
    ),
    model=RequiredMemoryInfoDTO,
    name="DeploymentRequiredMemory",
)
class RequiredMemoryGQL(PydanticOutputMixin[RequiredMemoryInfoDTO]):
    weights_bytes: BinarySizeInfoGQL | None = gql_field(description="Memory for the weights.")
    kv_cache_bytes: BinarySizeInfoGQL | None = gql_field(description="Memory for the KV cache.")
    total_bytes: BinarySizeInfoGQL | None = gql_field(description="Total memory the model needs.")
    per_gpu_bytes: BinarySizeInfoGQL | None = gql_field(
        description="Memory the model needs on each GPU."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Memory a replica gets per GPU. A null value could not be computed.",
    ),
    model=AssignedMemoryInfoDTO,
    name="DeploymentAssignedMemory",
)
class AssignedMemoryGQL(PydanticOutputMixin[AssignedMemoryInfoDTO]):
    per_gpu_min_bytes: BinarySizeInfoGQL | None = gql_field(
        description="Smallest GPU memory a replica gets, across the candidate agents."
    )
    per_gpu_max_bytes: BinarySizeInfoGQL | None = gql_field(
        description="Largest GPU memory a replica gets, across the candidate agents."
    )
    usable_per_gpu_bytes: BinarySizeInfoGQL | None = gql_field(
        description="Smallest assigned memory per GPU multiplied by the utilization."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Requested GPUs and the GPUs the engine uses.",
    ),
    model=GpuCountInfoDTO,
    name="DeploymentGpuCount",
)
class GpuCountGQL(PydanticOutputMixin[GpuCountInfoDTO]):
    requested: int | None = gql_field(
        description="GPUs the resource request names. Null for a fractional (shares) request."
    )
    engine: int = gql_field(
        description="GPUs the engine uses: tensor parallel x pipeline parallel x data parallel."
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="A value a reason carries.",
    ),
    model=EstimateReasonValueInfoDTO,
    name="DeploymentMemoryEstimateReasonValue",
)
class EstimateReasonValueGQL(PydanticOutputMixin[EstimateReasonValueInfoDTO]):
    key: str = gql_field(description="Name of the value.")
    value: str = gql_field(description="The value.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="A reason of the verdict, as a code with values.",
    ),
    model=EstimateReasonInfoDTO,
    name="DeploymentMemoryEstimateReason",
)
class EstimateReasonGQL(PydanticOutputMixin[EstimateReasonInfoDTO]):
    code: EstimateReasonCodeGQL = gql_field(
        description="Reason code. The client picks the text by code."
    )
    values: list[EstimateReasonValueGQL] = gql_field(description="Values the reason carries.")


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "The memory a deployment revision needs, what a replica gets and the verdict,"
            " computed before the deployment is created."
        ),
    ),
    model=DeploymentMemoryEstimateNodeDTO,
    name="DeploymentMemoryEstimate",
)
class DeploymentMemoryEstimateGQL(PydanticOutputMixin[DeploymentMemoryEstimateNodeDTO]):
    engine_settings: EngineSettingsGQL = gql_field(
        description="The engine settings the estimate read."
    )
    required: RequiredMemoryGQL = gql_field(description="Memory the model needs.")
    gpu_count: GpuCountGQL = gql_field(description="Requested GPUs and GPUs the engine uses.")
    assigned: AssignedMemoryGQL = gql_field(description="Memory a replica gets per GPU.")
    verdict: MemoryVerdictGQL = gql_field(description="Whether the assigned memory fits the model.")
    reasons: list[EstimateReasonGQL] = gql_field(description="Reasons of the verdict, as codes.")
