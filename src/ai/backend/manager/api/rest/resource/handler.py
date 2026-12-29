"""Resource preset API handler using constructor dependency injection.

All handlers use the new ApiHandler pattern: typed parameters
(``BodyParam``, ``QueryParam``, ``UserContext``) are automatically
extracted by ``_wrap_api_handler`` and responses are returned as
``APIResponse`` objects.
"""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import TYPE_CHECKING, Any, Final

from ai.backend.common.api_handlers import APIResponse, BodyParam, QueryParam
from ai.backend.common.data.entity.domain import DomainName
from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.dto.manager.resource.request import (
    CheckPresetsRequest,
    ListPresetsQuery,
    UsagePerMonthQuery,
    UsagePerPeriodQuery,
    WatcherAgentRequest,
    WatcherStatusQuery,
)
from ai.backend.common.dto.manager.resource.response import (
    CheckPresetsResponse,
    ContainerRegistriesResponse,
    EmptyResponse,
    ListPresetsResponse,
    RawListResponse,
    WatcherDataResponse,
)
from ai.backend.common.types import AgentId
from ai.backend.common.types import (
    LegacyResourceSlotState as ResourceSlotState,  # ty: ignore[deprecated]
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.dto.context import UserContext
from ai.backend.manager.models.resource_preset.scopes import (
    PublicResourcePresetTarget,
    ResourceGroupResourcePresetTarget,
    ResourcePresetTarget,
)
from ai.backend.manager.repositories.resource_slot.types import quantities_to_dict
from ai.backend.manager.services.agent.actions.get_watcher_status import GetWatcherStatusAction
from ai.backend.manager.services.agent.actions.recalculate_usage import RecalculateUsageAction
from ai.backend.manager.services.agent.actions.watcher_agent_restart import (
    WatcherAgentRestartAction,
)
from ai.backend.manager.services.agent.actions.watcher_agent_start import WatcherAgentStartAction
from ai.backend.manager.services.agent.actions.watcher_agent_stop import WatcherAgentStopAction
from ai.backend.manager.services.container_registry.actions.get_container_registries import (
    GetContainerRegistriesAction,
)
from ai.backend.manager.services.project.actions.lookup import LookupProjectAction
from ai.backend.manager.services.project.actions.usage_per_month import UsagePerMonthAction
from ai.backend.manager.services.project.actions.usage_per_period import UsagePerPeriodAction
from ai.backend.manager.services.resource_group.actions.lookup import LookupResourceGroupAction
from ai.backend.manager.services.resource_preset.actions.check_presets import (
    CheckResourcePresetsAction,
)
from ai.backend.manager.services.resource_preset.actions.list_presets import (
    ListResourcePresetsAction,
)
from ai.backend.manager.services.user.actions.admin_month_stats import AdminMonthStatsAction
from ai.backend.manager.services.user.actions.user_month_stats import UserMonthStatsAction

if TYPE_CHECKING:
    from ai.backend.manager.services.agent.processors import AgentProcessors
    from ai.backend.manager.services.container_registry.processors import (
        ContainerRegistryProcessors,
    )
    from ai.backend.manager.services.project.processors import ProjectProcessors
    from ai.backend.manager.services.resource_group.processors import ResourceGroupProcessors
    from ai.backend.manager.services.resource_preset.processors import ResourcePresetProcessors
    from ai.backend.manager.services.user.processors import UserProcessors

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class ResourceHandler:
    """Resource preset API handler with constructor-injected dependencies."""

    def __init__(
        self,
        *,
        resource_preset: ResourcePresetProcessors,
        resource_group: ResourceGroupProcessors,
        agent: AgentProcessors,
        project: ProjectProcessors,
        user: UserProcessors,
        container_registry: ContainerRegistryProcessors,
    ) -> None:
        self._resource_preset = resource_preset
        self._resource_group = resource_group
        self._agent = agent
        self._project = project
        self._user = user
        self._container_registry = container_registry

    async def _preset_targets(self, resource_group: str | None) -> list[ResourcePresetTarget]:
        """The scopes a preset read is answered from: public, and the resource group the
        caller named. Naming a group the caller holds no permission at refuses the read."""
        targets: list[ResourcePresetTarget] = [PublicResourcePresetTarget()]
        if resource_group is not None:
            lookup = await self._resource_group.lookup.run(
                LookupResourceGroupAction(name=ResourceGroupName(resource_group))
            )
            targets.append(
                ResourceGroupResourcePresetTarget(resource_group_id=lookup.resolved_entity_id)
            )
        return targets

    # ------------------------------------------------------------------
    # list_presets (GET /resource/presets)
    # ------------------------------------------------------------------

    async def list_presets(
        self,
        query: QueryParam[ListPresetsQuery],
        ctx: UserContext,
    ) -> APIResponse:
        params = query.parsed
        result = await self._resource_preset.list_presets.run(
            ListResourcePresetsAction(
                targets=await self._preset_targets(params.scaling_group),
                access_key=ctx.access_key,
                resource_group=params.scaling_group,
            )
        )
        return APIResponse.build(HTTPStatus.OK, ListPresetsResponse(presets=result.presets))

    # ------------------------------------------------------------------
    # check_presets (POST /resource/check-presets)
    # ------------------------------------------------------------------

    async def check_presets(
        self,
        body: BodyParam[CheckPresetsRequest],
        ctx: UserContext,
    ) -> APIResponse:
        params = body.parsed
        project_id = params.project_id
        if project_id is None:
            found = await self._project.lookup.run(
                LookupProjectAction(
                    domain_name=DomainName(ctx.user_domain), project_name=str(params.group)
                )
            )
            project_id = found.entity_id()
        result = await self._resource_preset.check_presets.run(
            CheckResourcePresetsAction(
                targets=await self._preset_targets(params.scaling_group),
                user_id=ctx.user_uuid,
                project_id=project_id,
                is_superadmin=ctx.is_superadmin,
                resource_group=params.scaling_group,
            )
        )
        resource_groups_json: dict[str, Any] = {}
        for sgname, sg_data in result.resource_groups.items():
            resource_groups_json[sgname] = {
                ResourceSlotState.OCCUPIED: quantities_to_dict(sg_data[ResourceSlotState.OCCUPIED]),  # ty: ignore[deprecated]
                ResourceSlotState.AVAILABLE: quantities_to_dict(  # ty: ignore[deprecated]
                    sg_data[ResourceSlotState.AVAILABLE]  # ty: ignore[deprecated]
                ),
            }
        resp = CheckPresetsResponse(
            presets=result.presets,
            keypair_limits=quantities_to_dict(result.keypair_limits),
            keypair_using=quantities_to_dict(result.keypair_using),
            keypair_remaining=quantities_to_dict(result.keypair_remaining),
            group_limits=quantities_to_dict(result.group_limits),
            group_using=quantities_to_dict(result.group_using),
            group_remaining=quantities_to_dict(result.group_remaining),
            scaling_group_remaining=quantities_to_dict(result.resource_group_remaining),
            scaling_groups=resource_groups_json,
        )
        return APIResponse.build(HTTPStatus.OK, resp)

    # ------------------------------------------------------------------
    # recalculate_usage (POST /resource/recalculate-usage)
    # ------------------------------------------------------------------

    async def recalculate_usage(self, ctx: UserContext) -> APIResponse:
        await self._agent.recalculate_usage.run(RecalculateUsageAction())
        return APIResponse.build(HTTPStatus.OK, EmptyResponse())

    # ------------------------------------------------------------------
    # usage_per_month (GET /resource/usage/month)
    # ------------------------------------------------------------------

    async def usage_per_month(
        self,
        query: QueryParam[UsagePerMonthQuery],
        ctx: UserContext,
    ) -> APIResponse:
        params = query.parsed
        result = await self._project.usage_per_month.run(
            UsagePerMonthAction(
                group_ids=params.group_ids,
                month=params.month,
            )
        )
        return APIResponse.build(HTTPStatus.OK, RawListResponse(root=result.result))

    # ------------------------------------------------------------------
    # usage_per_period (GET /resource/usage/period)
    # ------------------------------------------------------------------

    async def usage_per_period(
        self,
        query: QueryParam[UsagePerPeriodQuery],
        ctx: UserContext,
    ) -> APIResponse:
        params = query.parsed
        result = await self._project.usage_per_period.run(
            UsagePerPeriodAction(
                project_id=params.project_id,
                start_date=params.start_date,
                end_date=params.end_date,
            )
        )
        return APIResponse.build(HTTPStatus.OK, RawListResponse(root=result.result))

    # ------------------------------------------------------------------
    # user_month_stats (GET /resource/stats/user/month)
    # ------------------------------------------------------------------

    async def user_month_stats(self, ctx: UserContext) -> APIResponse:
        result = await self._user.user_month_stats.run(
            UserMonthStatsAction(user_id=UserID(ctx.user_uuid))
        )
        return APIResponse.build(HTTPStatus.OK, RawListResponse(root=result.stats))

    # ------------------------------------------------------------------
    # admin_month_stats (GET /resource/stats/admin/month)
    # ------------------------------------------------------------------

    async def admin_month_stats(self, ctx: UserContext) -> APIResponse:
        result = await self._user.admin_month_stats.run(AdminMonthStatsAction())
        return APIResponse.build(HTTPStatus.OK, RawListResponse(root=result.stats))

    # ------------------------------------------------------------------
    # get_watcher_status (GET /resource/watcher)
    # ------------------------------------------------------------------

    async def get_watcher_status(
        self,
        query: QueryParam[WatcherStatusQuery],
        ctx: UserContext,
    ) -> APIResponse:
        params = query.parsed
        result = await self._agent.get_watcher_status.run(
            GetWatcherStatusAction(agent_id=AgentId(params.agent_id))
        )
        return APIResponse.build(HTTPStatus.OK, WatcherDataResponse(root=result.data))

    # ------------------------------------------------------------------
    # watcher_agent_start (POST /resource/watcher/agent/start)
    # ------------------------------------------------------------------

    async def watcher_agent_start(
        self,
        body: BodyParam[WatcherAgentRequest],
        ctx: UserContext,
    ) -> APIResponse:
        params = body.parsed
        result = await self._agent.watcher_agent_start.run(
            WatcherAgentStartAction(agent_id=AgentId(params.agent_id))
        )
        return APIResponse.build(HTTPStatus.OK, WatcherDataResponse(root=result.data))

    # ------------------------------------------------------------------
    # watcher_agent_stop (POST /resource/watcher/agent/stop)
    # ------------------------------------------------------------------

    async def watcher_agent_stop(
        self,
        body: BodyParam[WatcherAgentRequest],
        ctx: UserContext,
    ) -> APIResponse:
        params = body.parsed
        result = await self._agent.watcher_agent_stop.run(
            WatcherAgentStopAction(agent_id=AgentId(params.agent_id))
        )
        return APIResponse.build(HTTPStatus.OK, WatcherDataResponse(root=result.data))

    # ------------------------------------------------------------------
    # watcher_agent_restart (POST /resource/watcher/agent/restart)
    # ------------------------------------------------------------------

    async def watcher_agent_restart(
        self,
        body: BodyParam[WatcherAgentRequest],
        ctx: UserContext,
    ) -> APIResponse:
        params = body.parsed
        result = await self._agent.watcher_agent_restart.run(
            WatcherAgentRestartAction(agent_id=AgentId(params.agent_id))
        )
        return APIResponse.build(HTTPStatus.OK, WatcherDataResponse(root=result.data))

    # ------------------------------------------------------------------
    # get_container_registries (GET /resource/container-registries)
    # ------------------------------------------------------------------

    async def get_container_registries(self, ctx: UserContext) -> APIResponse:
        result = await self._container_registry.get_container_registries.run(
            GetContainerRegistriesAction()
        )
        return APIResponse.build(HTTPStatus.OK, ContainerRegistriesResponse(root=result.registries))
