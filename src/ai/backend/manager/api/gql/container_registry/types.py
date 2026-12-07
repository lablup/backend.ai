"""GraphQL types for container registry."""

from __future__ import annotations

from collections.abc import Iterable
from enum import StrEnum
from typing import TYPE_CHECKING, Annotated, Any, Self, cast, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID
from strawberry.scalars import JSON

from ai.backend.common.data.entity.container_registry import ContainerRegistryID
from ai.backend.common.dto.manager.v2.container_registry.response import ContainerRegistryNode
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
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
    from ai.backend.manager.api.gql.domain_v2.types.filters import (
        DomainV2Filter,
        DomainV2OrderBy,
    )
    from ai.backend.manager.api.gql.domain_v2.types.node import DomainV2Connection
    from ai.backend.manager.api.gql.project_v2.types.filters import (
        ProjectV2Filter,
        ProjectV2OrderBy,
    )
    from ai.backend.manager.api.gql.project_v2.types.node import ProjectV2Connection


@gql_enum(
    BackendAIGQLMeta(added_version="26.4.0", description="Container registry type."),
    name="ContainerRegistryType",
)
class ContainerRegistryTypeGQL(StrEnum):
    DOCKER = "docker"
    HARBOR = "harbor"
    HARBOR2 = "harbor2"
    GITHUB = "github"
    GITLAB = "gitlab"
    ECR = "ecr"
    ECR_PUB = "ecr-public"
    LOCAL = "local"
    OCP = "ocp"


@gql_node_type(
    BackendAIGQLMeta(
        added_version="26.4.0",
        description="Container registry node.",
    ),
    name="ContainerRegistryV2",
)
class ContainerRegistryGQL(PydanticNodeMixin[ContainerRegistryNode]):
    id: NodeID[str] = gql_field(
        description="Relay-style global node identifier for the container registry"
    )
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the container registry.",
        ),
    )
    url: str = gql_field(description="URL of the container registry")
    registry_name: str = gql_field(description="Name of the container registry")
    type: ContainerRegistryTypeGQL = gql_field(description="Type of the container registry")
    project: str | None = gql_field(
        description="Project or namespace within the registry", default=None
    )
    username: str | None = gql_field(
        description="Username for registry authentication", default=None
    )
    password: str | None = gql_field(
        description="Masked password for registry authentication", default=None
    )
    ssl_verify: bool | None = gql_field(
        description="Whether SSL verification is enabled", default=None
    )
    is_global: bool | None = gql_field(
        description="Whether this registry is globally accessible", default=None
    )
    extra: JSON | None = gql_field(
        description="Extra metadata for the container registry", default=None
    )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Domains this container registry is related to.",
        )
    )
    async def domains(
        self,
        info: Info[StrawberryGQLContext],
        filter: Annotated[
            DomainV2Filter, strawberry.lazy("ai.backend.manager.api.gql.domain_v2.types.filters")
        ]
        | None = None,
        order_by: list[
            Annotated[
                DomainV2OrderBy,
                strawberry.lazy("ai.backend.manager.api.gql.domain_v2.types.filters"),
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
            DomainV2Connection, strawberry.lazy("ai.backend.manager.api.gql.domain_v2.types.node")
        ]
        | None
    ):
        from strawberry.relay import PageInfo

        from ai.backend.common.dto.manager.v2.domain.request import ScopedSearchDomainsInput
        from ai.backend.common.dto.manager.v2.domain.types import DomainScope
        from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.domain_v2.types.node import (
            DomainV2Connection,
            DomainV2GQL,
        )

        payload = await info.context.adapters.domain.scoped_search(
            ScopedSearchDomainsInput(
                scope=DomainScope(container_registry=[UUIDScope(value=self.entity_id)]),
                filter=filter.to_pydantic() if filter else None,
                order=[o.to_pydantic() for o in order_by] if order_by else None,
                first=first,
                after=after,
                last=last,
                before=before,
                limit=limit,
                offset=offset,
            )
        )
        nodes = [DomainV2GQL.from_pydantic(node) for node in payload.items]
        edges = [Edge(node=node, cursor=encode_cursor(str(node.id))) for node in nodes]
        return DomainV2Connection(
            edges=edges,
            page_info=PageInfo(
                has_next_page=payload.has_next_page,
                has_previous_page=payload.has_previous_page,
                start_cursor=edges[0].cursor if edges else None,
                end_cursor=edges[-1].cursor if edges else None,
            ),
            count=payload.total_count,
        )

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="Projects this container registry is related to.",
        )
    )
    async def projects(
        self,
        info: Info[StrawberryGQLContext],
        filter: Annotated[
            ProjectV2Filter,
            strawberry.lazy("ai.backend.manager.api.gql.project_v2.types.filters"),
        ]
        | None = None,
        order_by: list[
            Annotated[
                ProjectV2OrderBy,
                strawberry.lazy("ai.backend.manager.api.gql.project_v2.types.filters"),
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
            ProjectV2Connection,
            strawberry.lazy("ai.backend.manager.api.gql.project_v2.types.node"),
        ]
        | None
    ):
        from strawberry.relay import PageInfo

        from ai.backend.common.dto.manager.v2.group.request import ScopedSearchProjectsInput
        from ai.backend.common.dto.manager.v2.group.types import ProjectScope
        from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.project_v2.types.node import (
            ProjectV2Connection,
            ProjectV2Edge,
            ProjectV2GQL,
        )

        payload = await info.context.adapters.project.scoped_search(
            ScopedSearchProjectsInput(
                scope=ProjectScope(container_registry=[UUIDScope(value=self.entity_id)]),
                filter=filter.to_pydantic() if filter else None,
                order=[o.to_pydantic() for o in order_by] if order_by else None,
                first=first,
                after=after,
                last=last,
                before=before,
                limit=limit,
                offset=offset,
            )
        )
        nodes = [ProjectV2GQL.from_pydantic(node) for node in payload.items]
        edges = [ProjectV2Edge(node=node, cursor=encode_cursor(str(node.id))) for node in nodes]
        return ProjectV2Connection(
            edges=edges,
            page_info=PageInfo(
                has_next_page=payload.has_next_page,
                has_previous_page=payload.has_previous_page,
                start_cursor=edges[0].cursor if edges else None,
                end_cursor=edges[-1].cursor if edges else None,
            ),
            count=payload.total_count,
        )

    @classmethod
    @override
    async def resolve_nodes(  # ty: ignore[incompatible-method-override]  # Strawberry Node uses AwaitableOrValue overloads incompatible with async def
        cls,
        *,
        info: Info[StrawberryGQLContext],
        node_ids: Iterable[str],
        required: bool = False,
    ) -> Iterable[Self | None]:
        results = await info.context.data_loaders.container_registry_loader.load_many([
            ContainerRegistryID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


ContainerRegistryV2Edge = Edge[ContainerRegistryGQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.4.2",
        description="Paginated connection for container registries.",
    )
)
class ContainerRegistryV2Connection(Connection[ContainerRegistryGQL]):
    count: int = gql_field(description="Total number of matching registries.")

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count
