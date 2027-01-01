"""GraphQL resolver of the deployment memory estimate."""

from __future__ import annotations

from strawberry import Info

from ai.backend.common.contexts.user import current_user
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.decorators import BackendAIGQLMeta, gql_root_field
from ai.backend.manager.api.gql.deployment_memory_estimate.types import (
    DeploymentMemoryEstimateGQL,
    EstimateDeploymentMemoryInputGQL,
)
from ai.backend.manager.api.gql.types import StrawberryGQLContext
from ai.backend.manager.errors.user import UserNotFound


@gql_root_field(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Estimate the memory a model deployment needs, what a replica gets and the verdict,"
            " before the deployment is created. The permission checks are those of deployment"
            " creation."
        ),
    )
)
async def estimate_model_deployment_memory(
    input: EstimateDeploymentMemoryInputGQL, info: Info[StrawberryGQLContext]
) -> DeploymentMemoryEstimateGQL:
    user_data = current_user()
    if user_data is None:
        raise UserNotFound("User not found in context")
    node = await info.context.adapters.deployment_memory_estimate.estimate(
        input.to_pydantic(), user_data.user_id
    )
    return DeploymentMemoryEstimateGQL.from_pydantic(node)
