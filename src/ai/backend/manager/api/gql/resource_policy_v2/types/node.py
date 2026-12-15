"""Resource Policy V2 GraphQL Node, Edge, and Connection types."""

from __future__ import annotations

from collections.abc import Iterable
from datetime import datetime
from typing import TYPE_CHECKING, Annotated, Any, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.dto.manager.v2.resource_policy.response import (
    KeypairResourcePolicyNode,
    ProjectResourcePolicyNode,
    UserResourcePolicyNode,
)
from ai.backend.manager.api.gql.common_types import (
    BinarySizeInfoGQL,
    ResourceLimitEntryGQL,
    VFolderHostPermissionEntryGQL,
)
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    gql_added_field,
    gql_added_resolver,
    gql_connection_type,
    gql_field,
    gql_node_type,
)
from ai.backend.manager.api.gql.pydantic_compat import PydanticNodeMixin
from ai.backend.manager.api.gql.types import StrawberryGQLContext

if TYPE_CHECKING:
    from ai.backend.manager.api.gql.keypair.types.filters import (
        KeypairFilterGQL,
        KeypairOrderByGQL,
    )
    from ai.backend.manager.api.gql.keypair.types.node import KeyPairConnection

# ── Keypair Resource Policy ──


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Keypair resource policy defining session and storage limits for API keypairs.",
    ),
    name="KeypairResourcePolicyV2",
)
class KeypairResourcePolicyV2GQL(PydanticNodeMixin[KeypairResourcePolicyNode]):
    id: NodeID[str] = gql_field(description="Policy name (primary key).")
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the policy.",
        ),
    )
    name: str = gql_field(description="Policy name.")
    created_at: datetime | None = gql_field(description="Timestamp when the policy was created.")
    default_for_unspecified: str = gql_field(
        description="Default resource allocation for unspecified slots (LIMITED or UNLIMITED)."
    )
    total_resource_slots: list[ResourceLimitEntryGQL] = gql_field(
        description="Total resource slot limits for sessions."
    )
    max_session_lifetime: int = gql_field(description="Maximum session lifetime in seconds.")
    max_concurrent_sessions: int = gql_field(description="Maximum concurrent sessions allowed.")
    max_pending_session_count: int | None = gql_field(
        description="Maximum pending sessions. Null means unlimited."
    )
    max_priority: int | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.8.0",
            description=(
                "Highest scheduling priority a session created with this policy may declare."
                " Null means uncapped."
            ),
        ),
    )
    max_pending_session_resource_slots: list[ResourceLimitEntryGQL] | None = gql_field(
        description="Maximum resource slots for pending sessions. Null means unlimited."
    )
    max_concurrent_sftp_sessions: int = gql_field(
        description="Maximum concurrent SFTP sessions allowed."
    )
    max_containers_per_session: int = gql_field(
        description="Maximum containers allowed per session."
    )
    idle_timeout: int = gql_field(description="Idle timeout for sessions in seconds.")
    allowed_vfolder_hosts: list[VFolderHostPermissionEntryGQL] = gql_field(
        description="Allowed vfolder host permissions."
    )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.4",
            description=(
                "Keypairs assigned to this resource policy. Superadmin only — the policy "
                "node itself is readable by its own holder."
            ),
        )
    )
    async def keypairs(
        self,
        info: Info[StrawberryGQLContext],
        filter: Annotated[
            KeypairFilterGQL,
            strawberry.lazy("ai.backend.manager.api.gql.keypair.types.filters"),
        ]
        | None = None,
        order_by: list[
            Annotated[
                KeypairOrderByGQL,
                strawberry.lazy("ai.backend.manager.api.gql.keypair.types.filters"),
            ]
        ]
        | None = None,
        before: str | None = None,
        after: str | None = None,
        first: int | None = None,
        last: int | None = None,
        limit: int | None = None,
        offset: int | None = None,
    ) -> (
        Annotated[
            KeyPairConnection,
            strawberry.lazy("ai.backend.manager.api.gql.keypair.types.node"),
        ]
        | None
    ):
        from strawberry.relay import PageInfo

        from ai.backend.common.dto.manager.v2.keypair.request import AdminSearchKeypairsInput
        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.keypair.types.node import (
            KeyPairConnection,
            KeyPairEdge,
            KeyPairGQL,
        )

        # The node this field hangs off is also returned by `my_keypair_resource_policy_v2`,
        # which any authenticated user may call. So this reads through the admin keypair
        # action narrowed to one policy rather than a path of its own: the SUPERADMIN
        # check sits on that action's processor, where no resolver can miss it.
        result = await info.context.adapters.user.gql_admin_search_keypairs(
            resource_policy_name=self.name,
            input=AdminSearchKeypairsInput(
                filter=filter.to_pydantic() if filter is not None else None,
                order=[o.to_pydantic() for o in order_by] if order_by is not None else None,
                first=first,
                after=after,
                last=last,
                before=before,
                limit=limit,
                offset=offset,
            ),
        )
        edges = [
            KeyPairEdge(node=KeyPairGQL.from_pydantic(item), cursor=encode_cursor(item.field_id))
            for item in result.items
        ]
        return KeyPairConnection(
            edges=edges,
            page_info=PageInfo(
                has_next_page=result.has_next_page,
                has_previous_page=result.has_previous_page,
                start_cursor=edges[0].cursor if edges else None,
                end_cursor=edges[-1].cursor if edges else None,
            ),
            count=result.total_count,
        )

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[KeypairResourcePolicyV2GQL | None]:
        loaders = info.context.data_loaders
        ids = await loaders.keypair_resource_policy_id_by_name_loader.load_many(list(node_ids))
        found = [node_id for node_id in ids if node_id is not None]
        by_id = dict(
            zip(
                found,
                await loaders.keypair_resource_policy_by_id_loader.load_many(found),
                strict=True,
            )
        )
        return [by_id[node_id] if node_id is not None else None for node_id in ids]


KeypairResourcePolicyV2Edge = Edge[KeypairResourcePolicyV2GQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Paginated connection for keypair resource policies.",
    )
)
class KeypairResourcePolicyV2Connection(Connection[KeypairResourcePolicyV2GQL]):
    count: int = gql_field(description="Total number of matching policies.")

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


# ── User Resource Policy ──


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="User resource policy defining vfolder and quota limits per user.",
    ),
    name="UserResourcePolicyV2",
)
class UserResourcePolicyV2GQL(PydanticNodeMixin[UserResourcePolicyNode]):
    id: NodeID[str] = gql_field(description="Policy name (primary key).")
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the policy.",
        ),
    )
    name: str = gql_field(description="Policy name.")
    created_at: datetime | None = gql_field(description="Timestamp when the policy was created.")
    max_vfolder_count: int = gql_field(description="Maximum vfolders a user can create.")
    max_concurrent_logins: int | None = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.4.2",
            description=(
                "Maximum number of concurrent authenticated login sessions per user."
                " Null means unlimited."
                " Distinct from keypair_resource_policies.max_concurrent_sessions"
                " which caps compute sessions."
            ),
        ),
    )
    max_quota_scope_size: BinarySizeInfoGQL = gql_field(description="Maximum quota scope size.")
    max_session_count_per_model_session: int = gql_field(
        description="Maximum sessions per model session."
    )
    max_customized_image_count: int = gql_field(
        description="Maximum customized images a user can create."
    )

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[UserResourcePolicyV2GQL | None]:
        loaders = info.context.data_loaders
        ids = await loaders.user_resource_policy_id_by_name_loader.load_many(list(node_ids))
        found = [node_id for node_id in ids if node_id is not None]
        by_id = dict(
            zip(
                found,
                await loaders.user_resource_policy_by_id_loader.load_many(found),
                strict=True,
            )
        )
        return [by_id[node_id] if node_id is not None else None for node_id in ids]


UserResourcePolicyV2Edge = Edge[UserResourcePolicyV2GQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Paginated connection for user resource policies.",
    )
)
class UserResourcePolicyV2Connection(Connection[UserResourcePolicyV2GQL]):
    count: int = gql_field(description="Total number of matching policies.")

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count


# ── Project Resource Policy ──


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Project resource policy defining vfolder, quota, and network limits per project.",
    ),
    name="ProjectResourcePolicyV2",
)
class ProjectResourcePolicyV2GQL(PydanticNodeMixin[ProjectResourcePolicyNode]):
    id: NodeID[str] = gql_field(description="Policy name (primary key).")
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the policy.",
        ),
    )
    name: str = gql_field(description="Policy name.")
    created_at: datetime | None = gql_field(description="Timestamp when the policy was created.")
    max_vfolder_count: int = gql_field(description="Maximum vfolders a project can have.")
    max_quota_scope_size: BinarySizeInfoGQL = gql_field(description="Maximum quota scope size.")
    max_network_count: int = gql_field(
        description="Maximum networks a project can create. -1 means unlimited."
    )

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[ProjectResourcePolicyV2GQL | None]:
        loaders = info.context.data_loaders
        ids = await loaders.project_resource_policy_id_by_name_loader.load_many(list(node_ids))
        found = [node_id for node_id in ids if node_id is not None]
        by_id = dict(
            zip(
                found,
                await loaders.project_resource_policy_by_id_loader.load_many(found),
                strict=True,
            )
        )
        return [by_id[node_id] if node_id is not None else None for node_id in ids]


ProjectResourcePolicyV2Edge = Edge[ProjectResourcePolicyV2GQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Paginated connection for project resource policies.",
    )
)
class ProjectResourcePolicyV2Connection(Connection[ProjectResourcePolicyV2GQL]):
    count: int = gql_field(description="Total number of matching policies.")

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count
