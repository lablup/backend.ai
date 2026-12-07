"""LoginHistory GraphQL Node, Edge, and Connection types."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from enum import StrEnum
from typing import TYPE_CHECKING, Annotated, Any, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.login_history import LoginHistoryID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.dto.manager.v2.login_history.response import LoginHistoryNode
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    gql_added_field,
    gql_added_resolver,
    gql_connection_type,
    gql_enum,
    gql_field,
    gql_node_type,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin
from ai.backend.manager.api.gql.types import StrawberryGQLContext

if TYPE_CHECKING:
    from ai.backend.manager.api.gql.domain_v2.types.node import DomainV2GQL
    from ai.backend.manager.api.gql.user.types.node import UserV2GQL


@gql_enum(
    BackendAIGQLMeta(added_version="26.4.2", description="Result of a login attempt."),
    name="LoginAttemptResult",
)
class LoginAttemptResultGQL(StrEnum):
    SUCCESS = "success"
    FAILED_INVALID_CREDENTIALS = "failed_invalid_credentials"
    FAILED_USER_INACTIVE = "failed_user_inactive"
    FAILED_BLOCKED = "failed_blocked"
    FAILED_PASSWORD_EXPIRED = "failed_password_expired"
    FAILED_REJECTED_BY_HOOK = "failed_rejected_by_hook"
    FAILED_SESSION_ALREADY_EXISTS = "failed_session_already_exists"
    LOGOUT = "logout"
    REVOKED_BY_ADMIN = "revoked_by_admin"
    REVOKED_BY_USER = "revoked_by_user"
    EVICTED = "evicted"
    EXPIRED = "expired"


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Represents a login history entry tracking user authentication attempts.",
    ),
    name="LoginHistoryV2",
)
class LoginHistoryV2GQL(PydanticNodeMixin[LoginHistoryNode]):
    id: NodeID[str] = gql_field(description="Unique identifier of the login history entry (UUID).")
    field_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the login history record.",
        ),
    )

    user_id: UUID = gql_field(description="UUID of the user who attempted to log in.")
    domain_name: str = gql_field(description="Domain name of the user at the time of the attempt.")
    result: LoginAttemptResultGQL = gql_field(description="Result of the login attempt.")
    fail_reason: str | None = gql_field(description="Detailed reason for the login failure.")
    client_ip: str | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description=(
                "IP address of the request that produced this entry, masked per the client "
                "IP masking policy. Null when the policy records none, or when the address "
                "was unavailable or unusable."
            ),
        )
    )
    created_at: datetime = gql_field(description="Timestamp when the login attempt occurred.")

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The user who attempted to log in.",
        )
    )
    async def user(
        self,
        info: Info[StrawberryGQLContext],
    ) -> (
        Annotated[
            UserV2GQL,
            strawberry.lazy("ai.backend.manager.api.gql.user.types.node"),
        ]
        | None
    ):
        return await info.context.data_loaders.user_loader.load(UserID(self.user_id))

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.3",
            description="The domain at the time of the login attempt.",
        )
    )
    async def domain(
        self,
        info: Info[StrawberryGQLContext],
    ) -> (
        Annotated[
            DomainV2GQL,
            strawberry.lazy("ai.backend.manager.api.gql.domain_v2.types.node"),
        ]
        | None
    ):
        domain_id = await info.context.data_loaders.domain_id_by_name_loader.load(self.domain_name)
        if domain_id is None:
            return None
        return await info.context.data_loaders.domain_by_id_loader.load(domain_id)

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[LoginHistoryV2GQL | None]:
        return await info.context.data_loaders.login_history_loader.load_many([
            LoginHistoryID(UUID(nid)) for nid in node_ids
        ])


LoginHistoryV2EdgeGQL = Edge[LoginHistoryV2GQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Connection type for paginated login history results.",
    ),
    name="LoginHistoryV2Connection",
)
class LoginHistoryV2ConnectionGQL(Connection[LoginHistoryV2GQL]):
    count: int = gql_field(description="Total number of login history entries matching the query.")

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count
