"""ProjectV2 GraphQL Node, Edge, and Connection types."""

from __future__ import annotations

from collections.abc import Iterable
from typing import TYPE_CHECKING, Annotated, Any, Self, cast, override
from uuid import UUID

import strawberry
from strawberry import Info
from strawberry.relay import Connection, Edge, NodeID

from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.dto.manager.v2.fair_share.types import (
    ProjectFairShareScopeDTO,
    ProjectUsageScopeDTO,
)
from ai.backend.common.dto.manager.v2.group.response import ProjectNode
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.manager.api.gql.decorators import (
    BackendAIGQLMeta,
    gql_added_field,
    gql_added_resolver,
    gql_connection_type,
    gql_federation_type,
    gql_field,
    gql_pydantic_input,
    gql_resolver,
)
from ai.backend.manager.api.gql.fair_share.types.project import ProjectFairShareGQL
from ai.backend.manager.api.gql.pydantic_compat import PydanticInputMixin, PydanticNodeMixin
from ai.backend.manager.api.gql.resource_slot.overview_types import ActiveResourceOverviewGQL
from ai.backend.manager.api.gql.resource_usage.types.project_usage import (
    ProjectUsageBucketConnection,
    ProjectUsageBucketFilter,
    ProjectUsageBucketOrderBy,
)
from ai.backend.manager.api.gql.types import StrawberryGQLContext

from .nested import (
    ProjectBasicInfoGQL,
    ProjectLifecycleInfoGQL,
    ProjectOrganizationInfoGQL,
    ProjectStorageInfoGQL,
)

if TYPE_CHECKING:
    from ai.backend.manager.api.gql.container_registry.filters import (
        ContainerRegistryV2Filter,
        ContainerRegistryV2OrderBy,
    )
    from ai.backend.manager.api.gql.container_registry.types import (
        ContainerRegistryV2Connection,
    )
    from ai.backend.manager.api.gql.domain_v2.types.node import DomainV2GQL
    from ai.backend.manager.api.gql.model_card.types import (
        ModelCardFilterGQL,
        ModelCardOrderByGQL,
        ModelCardV2Connection,
    )
    from ai.backend.manager.api.gql.resource_group.types import (
        ResourceGroupConnection,
        ResourceGroupFilterGQL,
        ResourceGroupOrderByGQL,
    )
    from ai.backend.manager.api.gql.system_session_environ.types import (
        SystemSessionEnvironConnectionGQL,
        SystemSessionEnvironFilterGQL,
        SystemSessionEnvironOrderByGQL,
    )
    from ai.backend.manager.api.gql.user.types.filters import UserFilterGQL, UserOrderByGQL
    from ai.backend.manager.api.gql.user.types.node import UserV2Connection
    from ai.backend.manager.api.gql.vfolder_auto_mount.types import (
        VFolderAutoMountConnectionGQL,
        VFolderAutoMountFilterGQL,
        VFolderAutoMountOrderByGQL,
    )


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Scope parameters for filtering project fair shares.", added_version="24.09.0"
    ),
    name="ProjectFairShareScope",
)
class ProjectFairShareScopeGQL(PydanticInputMixin[ProjectFairShareScopeDTO]):
    """Scope parameters for filtering project fair shares."""

    resource_group_name: str = gql_field(description="Resource group to filter fair shares by.")


@gql_pydantic_input(
    BackendAIGQLMeta(
        description="Scope parameters for filtering project usage buckets.", added_version="24.09.0"
    ),
    name="ProjectUsageScope",
)
class ProjectUsageScopeGQL(PydanticInputMixin[ProjectUsageScopeDTO]):
    """Scope parameters for filtering project usage buckets."""

    resource_group_name: str = gql_field(description="Resource group to filter usage buckets by.")


@gql_federation_type(
    BackendAIGQLMeta(
        added_version="26.2.0",
        description=(
            "Project entity with structured field groups. "
            "Formerly GroupNode. Provides comprehensive project information organized "
            "into logical categories: basic_info (identity), organization (domain/policy), "
            "storage (vfolders), and lifecycle (status/timestamps). "
            "All fields use typed structures instead of JSON scalars. "
            "Resource allocation and container registry are provided through separate dedicated APIs."
        ),
    ),
    name="ProjectV2",
    keys=["id"],
)
class ProjectV2GQL(PydanticNodeMixin[ProjectNode]):
    """Project entity with structured field groups."""

    id: NodeID[str] = gql_field(description="Unique identifier for the project (UUID).")
    entity_id: UUID = gql_added_field(
        BackendAIGQLMeta(
            added_version="26.9.0",
            description="UUID of the project.",
        ),
    )
    basic_info: ProjectBasicInfoGQL = gql_field(
        description="Basic project information including name, type, and description."
    )
    organization: ProjectOrganizationInfoGQL = gql_field(
        description="Organizational context including domain membership and resource policy."
    )
    storage: ProjectStorageInfoGQL = gql_field(
        description="Storage configuration and vfolder host permissions."
    )
    lifecycle: ProjectLifecycleInfoGQL = gql_field(
        description="Lifecycle information including activation status and timestamps."
    )

    @gql_resolver(
        description="Fair share record for this project in the specified resource group. Returns the scheduling priority configuration for this project. Always returns an object, even if no explicit configuration exists (in which case default values are used)."
    )
    async def fair_share(
        self,
        info: Info,
        scope: ProjectFairShareScopeGQL,
    ) -> ProjectFairShareGQL | None:
        from ai.backend.common.dto.manager.v2.fair_share.request import GetProjectFairShareInput

        payload = await info.context.adapters.fair_share.get_project(
            GetProjectFairShareInput(
                resource_group=scope.resource_group_name,
                project_id=UUID(str(self.id)),
            )
        )

        return ProjectFairShareGQL.from_pydantic(payload.item)

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version="26.4.0",
            description="Active resource usage overview for this project. Returns the currently occupied resource slots and the number of active sessions.",
        )
    )
    async def active_resource_overview(
        self,
        info: Info,
    ) -> ActiveResourceOverviewGQL | None:
        dto = await info.context.adapters.resource_slot.get_project_resource_overview(
            UUID(str(self.id))
        )
        return ActiveResourceOverviewGQL.from_pydantic(dto)

    @gql_resolver(
        description="Usage buckets for this project, filtered by resource group. Returns aggregated resource usage statistics over time."
    )
    async def usage_buckets(
        self,
        info: Info,
        scope: ProjectUsageScopeGQL,
        filter: ProjectUsageBucketFilter | None = None,
        order_by: list[ProjectUsageBucketOrderBy] | None = None,
        before: str | None = None,
        after: str | None = None,
        first: int | None = None,
        last: int | None = None,
        limit: int | None = None,
        offset: int | None = None,
    ) -> ProjectUsageBucketConnection | None:
        from strawberry.relay import PageInfo

        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.resource_usage.types.project_usage import (
            ProjectUsageBucketEdge,
            ProjectUsageBucketGQL,
        )

        payload = await info.context.adapters.resource_usage.gql_search_project_scoped(
            resource_group_name=scope.resource_group_name,
            domain_name=self.organization.domain_name,
            project_id=UUID(str(self.id)),
            filter=filter.to_pydantic() if filter else None,
            order=[o.to_pydantic() for o in order_by] if order_by else None,
            first=first,
            after=after,
            last=last,
            before=before,
            limit=limit,
            offset=offset,
        )
        nodes = [ProjectUsageBucketGQL.from_pydantic(item) for item in payload.items]
        edges = [
            ProjectUsageBucketEdge(node=node, cursor=encode_cursor(str(node.id))) for node in nodes
        ]
        return ProjectUsageBucketConnection(
            edges=edges,
            page_info=PageInfo(
                has_next_page=payload.has_next_page,
                has_previous_page=payload.has_previous_page,
                start_cursor=edges[0].cursor if edges else None,
                end_cursor=edges[-1].cursor if edges else None,
            ),
            count=payload.total_count,
        )

    @gql_resolver(description="The domain this project belongs to.")
    async def domain(
        self,
        info: Info,
    ) -> (
        Annotated[
            DomainV2GQL,
            strawberry.lazy("ai.backend.manager.api.gql.domain_v2.types.node"),
        ]
        | None
    ):
        from ai.backend.manager.errors.resource import DomainNotFound

        domain_id = await info.context.data_loaders.domain_id_by_name_loader.load(
            self.organization.domain_name
        )
        if domain_id is None:
            raise DomainNotFound(self.organization.domain_name)
        domain: DomainV2GQL | None = await info.context.data_loaders.domain_by_id_loader.load(
            domain_id
        )
        if domain is None:
            raise DomainNotFound(self.organization.domain_name)
        return domain

    @gql_resolver(description="Users who are members of this project.")
    async def users(
        self,
        info: Info,
        filter: Annotated[
            UserFilterGQL, strawberry.lazy("ai.backend.manager.api.gql.user.types.filters")
        ]
        | None = None,
        order_by: list[
            Annotated[
                UserOrderByGQL,
                strawberry.lazy("ai.backend.manager.api.gql.user.types.filters"),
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
            UserV2Connection,
            strawberry.lazy("ai.backend.manager.api.gql.user.types.node"),
        ]
        | None
    ):
        from strawberry.relay import PageInfo

        from ai.backend.common.dto.manager.v2.user.request import AdminSearchUsersInput
        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.user.types.node import (
            UserV2Connection,
            UserV2Edge,
            UserV2GQL,
        )

        payload = await info.context.adapters.user.gql_search_by_project(
            project_id=ProjectID(UUID(str(self.id))),
            input=AdminSearchUsersInput(
                filter=filter.to_pydantic() if filter else None,
                order=[o.to_pydantic() for o in order_by] if order_by else None,
                first=first,
                after=after,
                last=last,
                before=before,
                limit=limit,
                offset=offset,
            ),
        )
        nodes = [UserV2GQL.from_pydantic(item) for item in payload.items]
        edges = [UserV2Edge(node=node, cursor=encode_cursor(str(node.id))) for node in nodes]
        return UserV2Connection(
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
            added_version="26.9.0",
            description="Resource groups this project may schedule on.",
        )
    )
    async def resource_groups(
        self,
        info: Info[StrawberryGQLContext],
        filter: Annotated[
            ResourceGroupFilterGQL,
            strawberry.lazy("ai.backend.manager.api.gql.resource_group.types"),
        ]
        | None = None,
        order_by: list[
            Annotated[
                ResourceGroupOrderByGQL,
                strawberry.lazy("ai.backend.manager.api.gql.resource_group.types"),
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
            ResourceGroupConnection,
            strawberry.lazy("ai.backend.manager.api.gql.resource_group.types"),
        ]
        | None
    ):
        from strawberry.relay import PageInfo

        from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
        from ai.backend.common.dto.manager.v2.resource_group.request import (
            ScopedSearchResourceGroupsInput,
        )
        from ai.backend.common.dto.manager.v2.resource_group.types import ResourceGroupScope
        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.resource_group.types import (
            ResourceGroupConnection,
            ResourceGroupEdge,
            ResourceGroupGQL,
        )

        payload = await info.context.adapters.resource_group.scoped_search(
            ScopedSearchResourceGroupsInput(
                scope=ResourceGroupScope(project=[UUIDScope(value=UUID(str(self.id)))]),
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
        nodes = [ResourceGroupGQL.from_pydantic(data) for data in payload.items]
        edges = [ResourceGroupEdge(node=node, cursor=encode_cursor(node.id)) for node in nodes]
        return ResourceGroupConnection(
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
            added_version="26.9.0",
            description="Model cards belonging to this project.",
        )
    )
    async def model_cards(
        self,
        info: Info,
        filter: Annotated[
            ModelCardFilterGQL, strawberry.lazy("ai.backend.manager.api.gql.model_card.types")
        ]
        | None = None,
        order_by: list[
            Annotated[
                ModelCardOrderByGQL,
                strawberry.lazy("ai.backend.manager.api.gql.model_card.types"),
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
            ModelCardV2Connection, strawberry.lazy("ai.backend.manager.api.gql.model_card.types")
        ]
        | None
    ):
        from strawberry.relay import PageInfo

        from ai.backend.common.dto.manager.v2.model_card.request import (
            ScopedSearchModelCardsInput,
        )
        from ai.backend.common.dto.manager.v2.model_card.types import ModelCardScope
        from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.model_card.types import (
            ModelCardGQL,
            ModelCardV2Connection,
            ModelCardV2Edge,
        )

        payload = await info.context.adapters.model_card.scoped_search(
            ScopedSearchModelCardsInput(
                scope=ModelCardScope(project=[UUIDScope(value=UUID(str(self.id)))]),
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
        nodes = [ModelCardGQL.from_pydantic(node) for node in payload.items]
        edges = [ModelCardV2Edge(node=node, cursor=encode_cursor(str(node.id))) for node in nodes]
        return ModelCardV2Connection(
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
            description="VFolders auto-mounted into every session created in this project.",
        )
    )
    async def vfolder_auto_mounts(
        self,
        info: Info,
        filter: Annotated[
            VFolderAutoMountFilterGQL,
            strawberry.lazy("ai.backend.manager.api.gql.vfolder_auto_mount.types"),
        ]
        | None = None,
        order_by: list[
            Annotated[
                VFolderAutoMountOrderByGQL,
                strawberry.lazy("ai.backend.manager.api.gql.vfolder_auto_mount.types"),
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
            VFolderAutoMountConnectionGQL,
            strawberry.lazy("ai.backend.manager.api.gql.vfolder_auto_mount.types"),
        ]
        | None
    ):
        from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
        from ai.backend.common.dto.manager.v2.vfolder_auto_mount.request import (
            ScopedSearchVFolderAutoMountsInput,
        )
        from ai.backend.common.dto.manager.v2.vfolder_auto_mount.types import (
            VFolderAutoMountScope,
        )
        from ai.backend.manager.api.gql.vfolder_auto_mount.resolver import (
            build_vfolder_auto_mount_connection,
        )

        payload = await info.context.adapters.vfolder_auto_mount.scoped_search(
            ScopedSearchVFolderAutoMountsInput(
                scope=VFolderAutoMountScope(project=[UUIDScope(value=UUID(str(self.id)))]),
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
        return build_vfolder_auto_mount_connection(payload)

    @gql_added_resolver(
        BackendAIGQLMeta(
            added_version=NEXT_RELEASE_VERSION,
            description="System session environ rows registered in this project, soft-deleted ones included.",
        )
    )
    async def system_session_environs(
        self,
        info: Info[StrawberryGQLContext],
        filter: Annotated[
            SystemSessionEnvironFilterGQL,
            strawberry.lazy("ai.backend.manager.api.gql.system_session_environ.types"),
        ]
        | None = None,
        order_by: list[
            Annotated[
                SystemSessionEnvironOrderByGQL,
                strawberry.lazy("ai.backend.manager.api.gql.system_session_environ.types"),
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
            SystemSessionEnvironConnectionGQL,
            strawberry.lazy("ai.backend.manager.api.gql.system_session_environ.types"),
        ]
        | None
    ):
        from strawberry.relay import PageInfo

        from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
        from ai.backend.common.dto.manager.v2.system_session_environ.request import (
            ScopedSearchSystemSessionEnvironsInput,
        )
        from ai.backend.common.dto.manager.v2.system_session_environ.types import (
            SystemSessionEnvironScope,
        )
        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.system_session_environ.types import (
            SystemSessionEnvironConnectionGQL,
            SystemSessionEnvironEdgeGQL,
            SystemSessionEnvironGQL,
        )

        payload = await info.context.adapters.system_session_environ.scoped_search(
            ScopedSearchSystemSessionEnvironsInput(
                scope=SystemSessionEnvironScope(project=[UUIDScope(value=UUID(str(self.id)))]),
                filter=filter.to_pydantic() if filter else None,
                order=[order.to_pydantic() for order in order_by] if order_by else None,
                first=first,
                after=after,
                last=last,
                before=before,
                limit=limit,
                offset=offset,
            )
        )
        nodes = [
            SystemSessionEnvironGQL.from_pydantic(item, id_field="entity_id")
            for item in payload.items
        ]
        edges = [
            SystemSessionEnvironEdgeGQL(node=node, cursor=encode_cursor(str(node.entity_id)))
            for node in nodes
        ]
        return SystemSessionEnvironConnectionGQL(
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
            description="Container registries this project is allowed to use.",
        )
    )
    async def container_registries(
        self,
        info: Info[StrawberryGQLContext],
        filter: Annotated[
            ContainerRegistryV2Filter,
            strawberry.lazy("ai.backend.manager.api.gql.container_registry.filters"),
        ]
        | None = None,
        order_by: list[
            Annotated[
                ContainerRegistryV2OrderBy,
                strawberry.lazy("ai.backend.manager.api.gql.container_registry.filters"),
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
            ContainerRegistryV2Connection,
            strawberry.lazy("ai.backend.manager.api.gql.container_registry.types"),
        ]
        | None
    ):
        from strawberry.relay import PageInfo

        from ai.backend.common.dto.manager.v2.container_registry.request import (
            ScopedSearchContainerRegistriesInput,
        )
        from ai.backend.common.dto.manager.v2.container_registry.types import (
            ContainerRegistryScope,
        )
        from ai.backend.common.dto.manager.v2.rbac.types import UUIDScope
        from ai.backend.manager.api.gql.base import encode_cursor
        from ai.backend.manager.api.gql.container_registry.types import (
            ContainerRegistryGQL,
            ContainerRegistryV2Connection,
            ContainerRegistryV2Edge,
        )

        payload = await info.context.adapters.container_registry.scoped_search(
            ScopedSearchContainerRegistriesInput(
                scope=ContainerRegistryScope(project=[UUIDScope(value=UUID(str(self.id)))]),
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
        nodes = [ContainerRegistryGQL.from_pydantic(data) for data in payload.items]
        edges = [
            ContainerRegistryV2Edge(node=node, cursor=encode_cursor(node.id)) for node in nodes
        ]
        return ContainerRegistryV2Connection(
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
        results = await info.context.data_loaders.project_loader.load_many([
            ProjectID(UUID(nid)) for nid in node_ids
        ])
        return cast(list[Self | None], results)


ProjectV2Edge = Edge[ProjectV2GQL]


@gql_connection_type(
    BackendAIGQLMeta(
        added_version="26.2.0",
        description=(
            "Paginated connection for project records. "
            "Provides relay-style cursor-based pagination for efficient traversal of project data. "
            "Use 'edges' to access individual records with cursor information, "
            "or 'nodes' for direct data access."
        ),
    )
)
class ProjectV2Connection(Connection[ProjectV2GQL]):
    """Paginated connection for project records."""

    count: int = gql_field(
        description="Total number of project records matching the query criteria."
    )

    def __init__(self, *args: Any, count: int, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        self.count = count
