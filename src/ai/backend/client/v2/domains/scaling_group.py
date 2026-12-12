from __future__ import annotations

from ai.backend.client.v2.base_domain import BaseDomainClient
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.dto.manager.scaling_group import (
    GetWsproxyVersionResponse,
    ListScalingGroupsResponse,
)

API_PREFIX = "/scaling-groups"


class ScalingGroupClient(BaseDomainClient):
    """Client for scaling group endpoints."""

    async def list_scaling_groups(
        self,
        group: str | None = None,
        *,
        project_id: ProjectID | None = None,
    ) -> ListScalingGroupsResponse:
        """Give exactly one of `group` (a project name in the caller's domain) and `project_id`."""
        params = {"group": group} if group is not None else {}
        if project_id is not None:
            params["project_id"] = str(project_id)
        return await self._client.typed_request(
            "GET",
            API_PREFIX,
            params=params,
            response_model=ListScalingGroupsResponse,
        )

    async def get_wsproxy_version(
        self,
        scaling_group: str,
    ) -> GetWsproxyVersionResponse:
        return await self._client.typed_request(
            "GET",
            f"{API_PREFIX}/{scaling_group}/wsproxy-version",
            response_model=GetWsproxyVersionResponse,
        )
