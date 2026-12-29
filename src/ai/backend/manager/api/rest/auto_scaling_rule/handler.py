"""Auto-scaling rule handler class using constructor dependency injection.

All handlers use the new ApiHandler pattern: typed parameters
(``BodyParam``, ``PathParam``, ``UserContext``) are automatically
extracted by ``_wrap_api_handler`` and responses are returned as
``APIResponse`` objects.
"""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import Final
from uuid import UUID

from ai.backend.common.api_handlers import APIResponse, BodyParam, PathParam
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.dto.manager.auto_scaling_rule import (
    CreateAutoScalingRuleRequest,
    CreateAutoScalingRuleResponse,
    DeleteAutoScalingRuleRequest,
    DeleteAutoScalingRuleResponse,
    GetAutoScalingRuleResponse,
    PaginationInfo,
    SearchAutoScalingRulesRequest,
    SearchAutoScalingRulesResponse,
    UpdateAutoScalingRuleRequest,
    UpdateAutoScalingRuleResponse,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.deployment.scale import ModelDeploymentAutoScalingRuleCreator
from ai.backend.manager.dto.auto_scaling_rule_request import (
    GetAutoScalingRulePathParam,
    UpdateAutoScalingRulePathParam,
)
from ai.backend.manager.dto.context import UserContext
from ai.backend.manager.models.endpoint.searchers import AutoScalingRuleSearcher
from ai.backend.manager.models.specs.searcher import GlobalSearcher
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.create_auto_scaling_rule import (
    CreateAutoScalingRuleAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.delete_auto_scaling_rule import (
    DeleteAutoScalingRuleAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.get_auto_scaling_rule import (
    GetAutoScalingRuleAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.global_search_auto_scaling_rules import (
    GlobalSearchAutoScalingRulesAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.search_auto_scaling_rules import (
    SearchAutoScalingRulesAction,
)
from ai.backend.manager.services.deployment.actions.auto_scaling_rule.update_auto_scaling_rule import (
    UpdateAutoScalingRuleAction,
)
from ai.backend.manager.services.deployment.actions.lookup_owner import (
    LookupAutoScalingRuleDeploymentAction,
)
from ai.backend.manager.services.deployment.processors import DeploymentProcessors

from .adapter import AutoScalingRuleAdapter

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class AutoScalingRuleHandler:
    """Auto-scaling rule API handler with constructor-injected dependencies."""

    def __init__(self, *, deployment: DeploymentProcessors) -> None:
        self._deployment = deployment
        self._adapter = AutoScalingRuleAdapter()

    async def _resolve_deployment_id(self, rule_id: UUID) -> DeploymentID:
        """Resolve the deployment an auto-scaling rule belongs to."""
        result = await self._deployment.lookup_auto_scaling_rule_deployment.run(
            LookupAutoScalingRuleDeploymentAction(rule_id=rule_id)
        )
        return DeploymentID(result.entity_id())

    async def create(
        self,
        body: BodyParam[CreateAutoScalingRuleRequest],
        ctx: UserContext,
    ) -> APIResponse:
        """Create a new auto-scaling rule."""

        creator = ModelDeploymentAutoScalingRuleCreator(
            model_deployment_id=body.parsed.model_deployment_id,
            metric_source=body.parsed.metric_source,
            metric_name=body.parsed.metric_name,
            min_threshold=body.parsed.min_threshold,
            max_threshold=body.parsed.max_threshold,
            step_size=body.parsed.step_size,
            time_window=body.parsed.time_window,
            min_replicas=body.parsed.min_replicas,
            max_replicas=body.parsed.max_replicas,
            prometheus_query_preset_id=body.parsed.prometheus_query_preset_id,
        )

        action_result = await self._deployment.create_auto_scaling_rule.run(
            CreateAutoScalingRuleAction(
                deployment_id=DeploymentID(body.parsed.model_deployment_id), creator=creator
            )
        )

        resp = CreateAutoScalingRuleResponse(
            auto_scaling_rule=self._adapter.convert_to_dto(action_result.data)
        )
        return APIResponse.build(status_code=HTTPStatus.CREATED, response_model=resp)

    async def get(
        self,
        path: PathParam[GetAutoScalingRulePathParam],
        ctx: UserContext,
    ) -> APIResponse:
        """Get a specific auto-scaling rule."""

        action_result = await self._deployment.get_auto_scaling_rule.run(
            GetAutoScalingRuleAction(
                deployment_id=await self._resolve_deployment_id(path.parsed.rule_id),
                auto_scaling_rule_id=path.parsed.rule_id,
            )
        )

        resp = GetAutoScalingRuleResponse(
            auto_scaling_rule=self._adapter.convert_to_dto(action_result.data)
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def search(
        self,
        body: BodyParam[SearchAutoScalingRulesRequest],
        ctx: UserContext,
    ) -> APIResponse:
        """Search auto-scaling rules with filters, orders, and pagination."""

        querier = self._adapter.build_querier(body.parsed)
        searcher = AutoScalingRuleSearcher(
            pagination=querier.pagination,
            conditions=querier.conditions,
            orders=querier.orders,
        )

        deployment_id = body.parsed.filter.model_deployment_id if body.parsed.filter else None
        if deployment_id is not None:
            scoped_result = await self._deployment.search_auto_scaling_rules.run(
                SearchAutoScalingRulesAction(
                    deployment_ids=[DeploymentID(deployment_id)], searcher=searcher
                )
            )
            rules = scoped_result.items
            total_count = scoped_result.total_count
        else:
            global_result = await self._deployment.global_search_auto_scaling_rules.run(
                GlobalSearchAutoScalingRulesAction(
                    searcher=GlobalSearcher(used_by=(), searcher=searcher)
                )
            )
            rules = global_result.items
            total_count = global_result.total_count

        resp = SearchAutoScalingRulesResponse(
            auto_scaling_rules=[self._adapter.convert_to_dto(rule) for rule in rules],
            pagination=PaginationInfo(
                total=total_count,
                offset=body.parsed.offset,
                limit=body.parsed.limit,
            ),
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def update(
        self,
        path: PathParam[UpdateAutoScalingRulePathParam],
        body: BodyParam[UpdateAutoScalingRuleRequest],
        ctx: UserContext,
    ) -> APIResponse:
        """Update an existing auto-scaling rule."""

        rule_id = path.parsed.rule_id
        modifier = self._adapter.build_modifier(body.parsed)

        action_result = await self._deployment.update_auto_scaling_rule.run(
            UpdateAutoScalingRuleAction(
                deployment_id=await self._resolve_deployment_id(rule_id),
                auto_scaling_rule_id=rule_id,
                modifier=modifier,
            )
        )

        resp = UpdateAutoScalingRuleResponse(
            auto_scaling_rule=self._adapter.convert_to_dto(action_result.data)
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def delete(
        self,
        body: BodyParam[DeleteAutoScalingRuleRequest],
        ctx: UserContext,
    ) -> APIResponse:
        """Delete an auto-scaling rule."""

        action_result = await self._deployment.delete_auto_scaling_rule.run(
            DeleteAutoScalingRuleAction(
                deployment_id=await self._resolve_deployment_id(body.parsed.rule_id),
                auto_scaling_rule_id=body.parsed.rule_id,
            )
        )

        resp = DeleteAutoScalingRuleResponse(deleted=action_result.success)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)
