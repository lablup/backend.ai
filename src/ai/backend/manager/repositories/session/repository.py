from __future__ import annotations

import uuid
from collections.abc import Sequence
from datetime import datetime
from typing import Any

from sqlalchemy.orm.strategy_options import _AbstractLoad

from ai.backend.common.data.entity.container_registry import (
    ContainerRegistryID,
    ContainerRegistryName,
    ContainerRegistryProjectName,
)
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.exception import BackendAIError
from ai.backend.common.metrics.metric import DomainType, LayerType
from ai.backend.common.resilience.policies.metrics import MetricArgs, MetricPolicy
from ai.backend.common.resilience.policies.retry import BackoffStrategy, RetryArgs, RetryPolicy
from ai.backend.common.resilience.resilience import Resilience
from ai.backend.common.types import AccessKey, AgentId, KernelId, SessionId
from ai.backend.manager.data.container_registry.types import ContainerRegistryData
from ai.backend.manager.data.image.types import ImageData
from ai.backend.manager.data.resource.types import ResourceGroupProxyConnectionInfo
from ai.backend.manager.data.resource_slot.types import ResourceAllocationAggregate
from ai.backend.manager.data.session.types import (
    SessionData,
    SessionEntityData,
    SessionRoutingInfo,
)
from ai.backend.manager.data.user.types import SessionOwnerContext, UserData
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.session.row import KernelLoadingStrategy, SessionRow
from ai.backend.manager.models.session.updaters import SessionUpdater
from ai.backend.manager.models.user.row import UserRole
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.container_registry.db_source import ContainerRegistryDBSource
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.manager.repositories.session.db_source.db_source import SessionDBSource

session_repository_resilience = Resilience(
    policies=[
        MetricPolicy(MetricArgs(domain=DomainType.REPOSITORY, layer=LayerType.SESSION_REPOSITORY)),
        RetryPolicy(
            RetryArgs(
                max_retries=10,
                retry_delay=0.1,
                backoff_strategy=BackoffStrategy.FIXED,
                non_retryable_exceptions=(BackendAIError,),
            )
        ),
    ]
)


class SessionRepository:
    _db_source: SessionDBSource
    _registry_db_source: ContainerRegistryDBSource

    def __init__(
        self,
        db: ExtendedAsyncSAEngine,
        ops_provider: V2DBOpsProvider,
        registry_db_source: ContainerRegistryDBSource,
    ) -> None:
        self._db_source = SessionDBSource(db, ops_provider)
        self._registry_db_source = registry_db_source

    @session_repository_resilience.apply()
    async def get_session_name(self, session_id: SessionId) -> str:
        """Return the canonical session name for a session id."""
        return await self._db_source.get_session_name(session_id)

    @session_repository_resilience.apply()
    async def get_session_owner(self, session_id: str | SessionId) -> UserData:
        return await self._db_source.get_session_owner(session_id)

    @session_repository_resilience.apply()
    async def resolve_session_id(
        self,
        session_name_or_id: str,
        user_id: uuid.UUID,
    ) -> SessionId:
        """Infer a session id from ``(session_name_or_id, user_id)`` for legacy callers.

        The goal is to derive a usable session id when only a name is known, not to return
        a validated one — ownership and state checks are the caller's job. A UUID-shaped
        input is already an id and is returned as-is; otherwise the live session owned by
        the user with that name is looked up. DO NOT USE FOR NEW DEVELOPMENT.

        Raises ``SessionNotFound`` when a name resolves to no live session and
        ``TooManySessionsMatched`` when more than one shares the name.
        """
        return await self._db_source.resolve_session_id(session_name_or_id, user_id)

    @session_repository_resilience.apply()
    async def get_session_validated(
        self,
        session_id: SessionId,
        kernel_loading_strategy: KernelLoadingStrategy = KernelLoadingStrategy.MAIN_KERNEL_ONLY,
        allow_stale: bool = False,
        eager_loading_op: Sequence[_AbstractLoad] | None = None,
    ) -> SessionRow:
        return await self._db_source.get_session_validated(
            session_id,
            kernel_loading_strategy,
            allow_stale,
            eager_loading_op,
        )

    @session_repository_resilience.apply()
    async def match_sessions(
        self,
        id_or_name_prefix: str,
        owner_access_key: AccessKey,
    ) -> list[SessionEntityData]:
        return await self._db_source.match_sessions(id_or_name_prefix, owner_access_key)

    @session_repository_resilience.apply()
    async def get_template_by_id(
        self,
        template_id: uuid.UUID,
    ) -> dict[str, Any] | None:
        return await self._db_source.get_template_by_id(template_id)

    @session_repository_resilience.apply()
    async def get_template_info_by_id(
        self,
        template_id: uuid.UUID,
    ) -> dict[str, Any] | None:
        return await self._db_source.get_template_info_by_id(template_id)

    @session_repository_resilience.apply()
    async def update_session_name(
        self,
        session_id: SessionId,
        new_name: str,
    ) -> SessionRow:
        return await self._db_source.update_session_name(session_id, new_name)

    @session_repository_resilience.apply()
    async def get_container_registry_by_id(
        self, registry_id: ContainerRegistryID
    ) -> ContainerRegistryData:
        return await self._registry_db_source.fetch_by_id(registry_id)

    @session_repository_resilience.apply()
    async def get_image_commit_registry(self, project_id: ProjectID) -> ContainerRegistryData:
        registry_id = await self._registry_db_source.lookup_image_commit_registry_id(project_id)
        return await self._registry_db_source.fetch_by_id(registry_id)

    @session_repository_resilience.apply()
    async def get_container_registry(
        self,
        registry_hostname: str,
        registry_project: str | None,
    ) -> ContainerRegistryData:
        registry_id = await self._registry_db_source.lookup_id_by_name_and_registry_project(
            ContainerRegistryName(registry_hostname),
            ContainerRegistryProjectName(registry_project)
            if registry_project is not None
            else None,
        )
        return await self._registry_db_source.fetch_by_id(registry_id)

    @session_repository_resilience.apply()
    async def resolve_image(self, reference: str, architecture: str) -> ImageData:
        """The live image the reference names as a canonical for the architecture, or as an
        alias."""
        return await self._db_source.resolve_image(reference, architecture)

    @session_repository_resilience.apply()
    async def resolve_image_by_canonical(
        self, canonical: str, architecture: str, alive_only: bool = True
    ) -> ImageData:
        """``alive_only=False`` also considers DELETED images, for a session whose base
        image was deleted while it ran."""
        return await self._db_source.resolve_image_by_canonical(canonical, architecture, alive_only)

    @session_repository_resilience.apply()
    async def start_customized_image_commit(
        self,
        user_id: UserID,
        session_id: SessionID,
        commit_id: uuid.UUID,
        limit: int,
    ) -> None:
        """Record an in-progress commit on the session's main kernel. Raises `QuotaExceeded`
        when the user's live customized images plus in-progress commits reach the limit."""
        await self._db_source.start_customized_image_commit(user_id, session_id, commit_id, limit)

    @session_repository_resilience.apply()
    async def finish_customized_image_commit(
        self, session_id: SessionID, commit_id: uuid.UUID
    ) -> None:
        await self._db_source.finish_customized_image_commit(session_id, commit_id)

    @session_repository_resilience.apply()
    async def get_existing_customized_image(
        self,
        new_canonical: str,
        user_id: uuid.UUID,
        image_name: str,
    ) -> ImageRow | None:
        return await self._db_source.get_existing_customized_image(
            new_canonical, user_id, image_name
        )

    @session_repository_resilience.apply()
    async def get_group_name_by_domain_and_id(
        self,
        domain_name: str,
        group_id: uuid.UUID,
    ) -> str | None:
        return await self._db_source.get_group_name_by_domain_and_id(domain_name, group_id)

    @session_repository_resilience.apply()
    async def resource_group_proxy_connection_info(
        self,
        resource_group_name: str,
    ) -> ResourceGroupProxyConnectionInfo | None:
        return await self._db_source.resource_group_proxy_connection_info(resource_group_name)

    @session_repository_resilience.apply()
    async def get_session_by_id(
        self,
        session_id: str | SessionId,
    ) -> SessionRow | None:
        return await self._db_source.get_session_by_id(session_id)

    @session_repository_resilience.apply()
    async def update_session(
        self,
        updater: SessionUpdater,
        session_name: str | None = None,
    ) -> SessionData:
        return await self._db_source.update_session(updater, session_name)

    @session_repository_resilience.apply()
    async def query_userinfo(
        self,
        user_id: uuid.UUID,
        requester_access_key: AccessKey,
        user_role: UserRole,
        domain_name: str,
        keypair_resource_policy: dict[str, Any] | None,
        query_domain_name: str,
        requesting_project: str | uuid.UUID | None,
        query_on_behalf_of: AccessKey | None = None,
    ) -> SessionOwnerContext:
        return await self._db_source.query_userinfo(
            user_id,
            requester_access_key,
            user_role,
            domain_name,
            keypair_resource_policy,
            query_domain_name,
            requesting_project,
            query_on_behalf_of,
        )

    @session_repository_resilience.apply()
    async def get_target_session_ids(
        self,
        session_id: SessionId,
        recursive: bool = False,
    ) -> list[SessionId]:
        """
        Get list of session IDs including dependent sessions if recursive.

        :param session_id: ID of the primary session
        :param recursive: If True, include dependent sessions
        :return: List of session IDs
        """
        return await self._db_source.get_target_session_ids(session_id, recursive)

    @session_repository_resilience.apply()
    async def batch_get_owner_id_by_session(
        self,
        session_ids: Sequence[SessionId],
    ) -> dict[SessionId, UserID]:
        """Read the user id owning each session; one not found is absent."""
        return await self._db_source.batch_get_owner_id_by_session(session_ids)

    @session_repository_resilience.apply()
    async def find_dependency_sessions(
        self,
        session_id: SessionId,
    ) -> dict[str, list[Any] | str]:
        return await self._db_source.find_dependency_sessions(session_id)

    @session_repository_resilience.apply()
    async def get_session_with_group(
        self,
        session_id: SessionId,
        kernel_loading_strategy: KernelLoadingStrategy = KernelLoadingStrategy.MAIN_KERNEL_ONLY,
        allow_stale: bool = False,
    ) -> SessionRow:
        return await self._db_source.get_session_with_group(
            session_id, kernel_loading_strategy, allow_stale
        )

    @session_repository_resilience.apply()
    async def get_session_with_routing_minimal(
        self,
        session_id: SessionID,
    ) -> SessionRoutingInfo:
        """Resolve a live session by ``session_id`` into its routing info.

        Pure lookup; session access authorization is the caller's responsibility.
        """
        return await self._db_source.get_session_with_routing_minimal(session_id)

    @session_repository_resilience.apply()
    async def bulk_get_designated_agent_ids_by_session(
        self,
        session_ids: Sequence[SessionID],
    ) -> dict[SessionID, list[AgentId]]:
        """Read the agent ids each session designates; one with none is absent."""
        return await self._db_source.bulk_get_designated_agent_ids_by_session(session_ids)

    @session_repository_resilience.apply()
    async def batch_get_resource_allocation_by_session(
        self,
        session_ids: Sequence[SessionId],
    ) -> dict[SessionId, ResourceAllocationAggregate]:
        """Aggregate resource_allocations per session (requested/used/allocated)."""
        return await self._db_source.batch_get_resource_allocation_by_session(session_ids)

    @session_repository_resilience.apply()
    async def batch_get_resource_allocation_by_kernel(
        self,
        kernel_ids: Sequence[KernelId],
    ) -> dict[KernelId, ResourceAllocationAggregate]:
        """Aggregate resource_allocations per kernel (requested/used/allocated)."""
        return await self._db_source.batch_get_resource_allocation_by_kernel(kernel_ids)

    @session_repository_resilience.apply()
    async def resolve_image_by_id(
        self,
        image_id: uuid.UUID,
    ) -> ImageRow:
        """Resolve an image by its UUID."""
        return await self._db_source.resolve_image_by_id(image_id)

    @session_repository_resilience.apply()
    async def get_session_data_by_id(
        self,
        session_id: SessionId,
    ) -> SessionData:
        """Get session data by session ID for response construction."""
        return await self._db_source.get_session_data_by_id(session_id)

    @session_repository_resilience.apply()
    async def update_image_last_used_at(
        self,
        image_id: uuid.UUID,
        timestamp: datetime,
    ) -> None:
        await self._db_source.update_image_last_used_at(image_id, timestamp)
