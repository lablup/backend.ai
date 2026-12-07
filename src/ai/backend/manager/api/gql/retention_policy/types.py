from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from enum import StrEnum
from typing import Any, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.retention_policy import RetentionPolicyID
from ai.backend.common.dto.manager.v2.common import PartialBulkPayload
from ai.backend.common.dto.manager.v2.retention_policy.request import (
    CreateRetentionPolicyInput as CreateInputDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.request import (
    PartialBulkPurgeRetentionPoliciesInput as PartialBulkPurgeInputDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.request import (
    PartialBulkUpdateRetentionPoliciesInput as PartialBulkUpdateInputDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.request import (
    RetentionPolicyFilter as FilterDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.request import (
    RetentionPolicyOrder as OrderDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.request import (
    UpdateRetentionPolicyInput as UpdateInputDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.response import (
    CreateRetentionPolicyPayload as CreatePayloadDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.response import (
    DeleteRetentionPolicyPayload as DeletePayloadDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.response import (
    PurgeRetentionPolicyPayload as PurgePayloadDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.response import (
    RetentionPolicyNode as NodeDTO,
)
from ai.backend.common.dto.manager.v2.retention_policy.response import (
    UpdateRetentionPolicyPayload as UpdatePayloadDTO,
)
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.base import UUIDFilter
from ai.backend.manager.api.gql.common_types import PartialBulkFailureGQL
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    PydanticInputMixin,
    gql_added_field,
    gql_connection_type,
    gql_enum,
    gql_field,
    gql_node_type,
    gql_pydantic_input,
    gql_pydantic_type,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin, PydanticOutputMixin
from ai.backend.manager.api.gql.types import StrawberryGQLContext


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Retention category identifying a code-side cleanup procedure.",
    ),
    name="RetentionCategory",
)
class RetentionCategoryGQL(StrEnum):
    LOGS = "logs"
    LOGIN = "login"
    RECONCILE_HISTORY = "reconcile_history"
    ROLES_INVITATIONS = "roles_invitations"
    DEPLOYMENTS = "deployments"
    SESSIONS = "sessions"
    USAGE_RECORDS = "usage_records"
    USAGE_BUCKETS = "usage_buckets"
    PROJECTS = "projects"


@gql_enum(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Order fields for retention policies.",
    ),
    name="RetentionPolicyOrderField",
)
class RetentionPolicyOrderFieldGQL(StrEnum):
    CATEGORY = "category"
    CREATED_AT = "created_at"
    LAST_SWEPT_AT = "last_swept_at"


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="A per-category retention policy: admin-tunable cleanup settings for accumulating DB records.",
    ),
    name="RetentionPolicy",
)
class RetentionPolicyGQL(PydanticNodeMixin[NodeDTO]):
    id: NodeID[str] = gql_field(description="Relay-style global node identifier.")
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the retention policy.",
        ),
    )
    category: RetentionCategoryGQL = gql_field(description="Retention category.")
    retention_period_days: int = gql_field(
        description="Retention period in days; records older than now - period are purged."
    )
    enabled: bool = gql_field(description="Whether this policy is active.")
    last_swept_at: datetime | None = gql_field(
        description="When this policy was last swept (read-only observability field)."
    )
    created_at: datetime = gql_field(description="Timestamp when this policy was created.")
    updated_at: datetime = gql_field(description="Timestamp of the last modification.")

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[RetentionPolicyGQL | None]:
        return await info.context.data_loaders.retention_policy_loader.load_many([
            RetentionPolicyID(UUID(nid)) for nid in node_ids
        ])


RetentionPolicyEdge = Edge[RetentionPolicyGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.8.0",
        description="Paginated list of retention policies.",
    )
)
class RetentionPolicyConnection(Connection[RetentionPolicyGQL]):
    count: int

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.8.0", description="Filter for retention policies."),
    name="RetentionPolicyFilter",
)
class RetentionPolicyFilterGQL(PydanticInputMixin[FilterDTO]):
    category: RetentionCategoryGQL | None = gql_field(default=None, description="Category filter.")
    enabled: bool | None = gql_field(default=None, description="Enabled filter.")
    entity_id: UUIDFilter | None = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="Filter by retention policy ID."
        ),
        default=None,
    )


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.8.0", description="Order specification."),
    name="RetentionPolicyOrderBy",
)
class RetentionPolicyOrderByGQL(PydanticInputMixin[OrderDTO]):
    field: RetentionPolicyOrderFieldGQL = gql_field(description="Field to order by.")
    direction: str = gql_field(default="ASC", description="ASC or DESC.")


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.8.0", description="Create retention policy input."),
    name="CreateRetentionPolicyInput",
)
class CreateRetentionPolicyInputGQL(PydanticInputMixin[CreateInputDTO]):
    category: RetentionCategoryGQL = gql_field(
        description="Retention category, validated against the fixed catalog."
    )
    retention_period_days: int = gql_field(description="Retention period in days.")
    enabled: bool = gql_field(default=True, description="Whether this policy is active.")


@gql_pydantic_input(
    BackendAIGQLMeta(added_version="26.8.0", description="Update retention policy input."),
    name="UpdateRetentionPolicyInput",
)
class UpdateRetentionPolicyInputGQL(PydanticInputMixin[UpdateInputDTO]):
    id: UUID = gql_field(description="Retention policy ID.")
    category: RetentionCategoryGQL | None = gql_field(default=None, description="New category.")
    retention_period_days: int | None = gql_field(
        default=None, description="New retention period in days."
    )
    enabled: bool | None = gql_field(default=None, description="Toggle enabled.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for updating several retention policies, each answered for separately.",
    ),
    name="PartialBulkUpdateRetentionPoliciesInput",
)
class PartialBulkUpdateRetentionPoliciesInputGQL(PydanticInputMixin[PartialBulkUpdateInputDTO]):
    items: list[UpdateRetentionPolicyInputGQL] = gql_field(
        description="The retention policies to update, each with its ID and fields."
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description="Input for purging several retention policies, each answered for separately.",
    ),
    name="PartialBulkPurgeRetentionPoliciesInput",
)
class PartialBulkPurgeRetentionPoliciesInputGQL(PydanticInputMixin[PartialBulkPurgeInputDTO]):
    ids: list[UUID] = gql_field(description="IDs of the retention policies to purge.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.8.0", description="Create retention policy payload."),
    model=CreatePayloadDTO,
    name="CreateRetentionPolicyPayload",
)
class CreateRetentionPolicyPayloadGQL(PydanticOutputMixin[CreatePayloadDTO]):
    policy: RetentionPolicyGQL = gql_field(description="The created retention policy.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.8.0", description="Update retention policy payload."),
    model=UpdatePayloadDTO,
    name="UpdateRetentionPolicyPayload",
)
class UpdateRetentionPolicyPayloadGQL(PydanticOutputMixin[UpdatePayloadDTO]):
    policy: RetentionPolicyGQL = gql_field(description="The updated retention policy.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.8.0", description="Delete retention policy payload."),
    model=DeletePayloadDTO,
    name="DeleteRetentionPolicyPayload",
)
class DeleteRetentionPolicyPayloadGQL(PydanticOutputMixin[DeletePayloadDTO]):
    id: UUID = gql_field(description="ID of the deleted retention policy.")


@gql_pydantic_type(
    BackendAIGQLMeta(added_version="26.8.0", description="Purge retention policy payload."),
    model=PurgePayloadDTO,
    name="PurgeRetentionPolicyPayload",
)
class PurgeRetentionPolicyPayloadGQL(PydanticOutputMixin[PurgePayloadDTO]):
    id: UUID = gql_field(
        description="ID of the purged retention policy.",
        deprecation_reason=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `purgedId` or `entityId`.",
    )
    purged_id: strawberry.ID = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Global ID of the purged retention policy.",
        ),
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION, description="UUID of the purged retention policy."
        ),
    )


@gql_pydantic_type(
    BackendAIGQLMeta(
        added_version=NEXT_RELEASE_VERSION,
        description=(
            "Result of a partial bulk retention policy operation: the policies processed and "
            "the ones that failed."
        ),
    ),
    model=PartialBulkPayload[NodeDTO],
    name="PartialBulkRetentionPoliciesPayload",
)
class PartialBulkRetentionPoliciesPayloadGQL(PydanticOutputMixin[PartialBulkPayload[NodeDTO]]):
    """Payload for partial bulk retention policy mutations."""

    successes: list[RetentionPolicyGQL] = gql_field(
        description="The retention policies processed, as they now stand."
    )
    failed: list[PartialBulkFailureGQL] = gql_field(
        description="The retention policies not processed, each with the reason."
    )
