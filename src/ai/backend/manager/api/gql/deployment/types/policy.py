"""GraphQL types for DeploymentPolicy."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from typing import Self, cast, override
from uuid import UUID

from strawberry import ID, UNSET, Info
from strawberry.relay import NodeID

from ai.backend.common.data.entity.deployment_policy import DeploymentPolicyID
from ai.backend.common.data.model_deployment.types import DeploymentStrategy
from ai.backend.common.dto.manager.v2.deployment.request import (
    BlueGreenConfigInput as BlueGreenConfigInputDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    RollingUpdateConfigInput as RollingUpdateConfigInputDTO,
)
from ai.backend.common.dto.manager.v2.deployment.request import (
    UpsertDeploymentPolicyInput as UpsertDeploymentPolicyInputDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    DeploymentPolicyNode as DeploymentPolicyNodeDTO,
)
from ai.backend.common.dto.manager.v2.deployment.response import (
    UpdateDeploymentPolicyPayloadDTO,
)
from ai.backend.common.dto.manager.v2.deployment.types import (
    BlueGreenStrategySpecInfo,
    DeploymentStrategySpecInfo,
    RollingUpdateStrategySpecInfo,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.common.schema.deployment import (
    IntOrPercent as IntOrPercentDTO,
)
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    PydanticInputMixin,
    gql_added_field,
    gql_enum,
    gql_node_type,
    gql_pydantic_input,
    gql_pydantic_type,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin, PydanticOutputMixin
from ai.backend.manager.api.gql.types import StrawberryGQLContext
from ai.backend.manager.api.gql.utils import dedent_strip

# Enum defined here to avoid circular import with deployment.py
DeploymentStrategyTypeGQL: type[DeploymentStrategy] = gql_enum(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description="This enum represents the deployment strategy type of a model deployment, indicating the strategy used for deployment.",
    ),
    DeploymentStrategy,
    name="DeploymentStrategyType",
)


# ========== IntOrPercent types ==========


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=dedent_strip("""
            A rolling-update budget value: either an absolute count or a percentage.
            Exactly one of 'count' or 'percent' is non-null.
        """),
    ),
    model=IntOrPercentDTO,
    name="IntOrPercent",
)
class IntOrPercentGQL:
    count: int | None
    percent: float | None


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description=dedent_strip("""
            Input for a rolling-update budget value (oneOf).
            Provide exactly one of 'count' (absolute replica count) or 'percent' (0.0-1.0 fraction).
        """),
    ),
    name="IntOrPercentInput",
    one_of=True,
)
class IntOrPercentInputGQL(PydanticInputMixin[IntOrPercentDTO]):
    count: int | None = UNSET
    percent: float | None = UNSET


# ========== Output Types (Response) ==========


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Rolling update strategy specification.",
    ),
    model=RollingUpdateStrategySpecInfo,
    name="RollingUpdateStrategySpec",
)
class RollingUpdateStrategySpecGQL:
    max_surge: IntOrPercentGQL
    max_unavailable: IntOrPercentGQL


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Blue-green deployment strategy specification.",
    ),
    model=BlueGreenStrategySpecInfo,
    name="BlueGreenStrategySpec",
)
class BlueGreenStrategySpecGQL:
    auto_promote: bool
    promote_delay_seconds: int


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="25.19.0",
        description=(
            "Deployment strategy specification. Exactly one of 'rollingUpdate' or 'blueGreen'"
            " is non-null, the one matching 'strategy'."
        ),
    ),
    model=DeploymentStrategySpecInfo,
    name="DeploymentStrategySpec",
)
class DeploymentStrategySpecGQL:
    strategy: DeploymentStrategyTypeGQL
    rolling_update: RollingUpdateStrategySpecGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Rolling update settings. Non-null for the ROLLING strategy.",
        ),
        default=None,
    )
    blue_green: BlueGreenStrategySpecGQL | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Blue-green settings. Non-null for the BLUE_GREEN strategy.",
        ),
        default=None,
    )


@gql_node_type(
    BackendAIGQLMeta(added_version="25.19.0", description="Deployment policy configuration."),
    name="DeploymentPolicy",
)
class DeploymentPolicyGQL(PydanticNodeMixin[DeploymentPolicyNodeDTO]):
    id: NodeID[str]
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the deployment policy.",
        ),
    )
    strategy_spec: DeploymentStrategySpecGQL
    created_at: datetime
    updated_at: datetime

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[Self | None]:
        results = await info.context.data_loaders.deployment_policy_loader.load_many([
            DeploymentPolicyID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


# ========== Input Types ==========


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Configuration for rolling update strategy. Defaults: max_surge=50%, max_unavailable=0%.",
        added_version="25.19.0",
    ),
    name="RollingUpdateConfigInput",
)
class RollingUpdateConfigInputGQL(PydanticInputMixin[RollingUpdateConfigInputDTO]):
    max_surge: IntOrPercentInputGQL | None = UNSET
    max_unavailable: IntOrPercentInputGQL | None = UNSET


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Configuration for blue-green deployment strategy.", added_version="25.19.0"
    ),
    name="BlueGreenConfigInput",
)
class BlueGreenConfigInputGQL(PydanticInputMixin[BlueGreenConfigInputDTO]):
    auto_promote: bool = False
    promote_delay_seconds: int = 0


# ========== Mutation Input/Payload Types ==========


@gql_pydantic_input(
    BackendAIGQLMeta(
        description=dedent_strip("""
            Input for creating or updating a deployment policy (upsert semantics).
            Specify the target deployment_id and the desired strategy type.
            Exactly one of rolling_update or blue_green must be provided,
            matching the chosen strategy type.
            If a policy already exists for the deployment, it is replaced entirely.
        """),
        added_version="26.4.2",
    ),
    name="UpdateDeploymentPolicyInput",
)
class UpdateDeploymentPolicyInputGQL(PydanticInputMixin[UpsertDeploymentPolicyInputDTO]):
    deployment_id: ID
    strategy: DeploymentStrategyTypeGQL
    rolling_update: RollingUpdateConfigInputGQL | None = None
    blue_green: BlueGreenConfigInputGQL | None = None


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Result payload returned after creating or updating a deployment policy. Contains the full deployment_policy object reflecting the applied configuration.",
    ),
    model=UpdateDeploymentPolicyPayloadDTO,
    name="UpdateDeploymentPolicyPayload",
)
class UpdateDeploymentPolicyPayloadGQL(PydanticOutputMixin[UpdateDeploymentPolicyPayloadDTO]):
    deployment_policy: DeploymentPolicyGQL
