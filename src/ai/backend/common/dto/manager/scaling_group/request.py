"""Request DTOs for scaling group API."""

from __future__ import annotations

from typing import Self

from pydantic import AliasChoices, Field, model_validator

from ai.backend.common.api_handlers import BaseRequestModel
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION

__all__ = (
    "ListScalingGroupsRequest",
    "WsproxyVersionPathParam",
    "WsproxyVersionQueryParam",
)


class ListScalingGroupsRequest(BaseRequestModel):
    """Query parameters for listing available scaling groups."""

    group: str | None = Field(
        default=None,
        deprecated=True,
        description=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `project_id`. Project name in the caller's domain, or a project id",
        validation_alias=AliasChoices("group", "group_id", "group_name"),
    )
    project_id: ProjectID | None = Field(
        default=None,
        description=f"Added in {NEXT_RELEASE_VERSION}. Project ID, in any domain.",
    )

    @model_validator(mode="after")
    def _check_exactly_one_project_ref(self) -> Self:
        if (self.group is None) == (self.project_id is None):
            raise ValueError("Give exactly one of group and project_id.")
        return self


class WsproxyVersionPathParam(BaseRequestModel):
    """Path parameters for getting wsproxy version."""

    scaling_group: str = Field(description="Scaling group name")


class WsproxyVersionQueryParam(BaseRequestModel):
    """Query parameters for getting wsproxy version."""

    group: str | None = Field(
        default=None,
        deprecated=True,
        description=f"Deprecated since {NEXT_RELEASE_VERSION}. Use `project_id`. Project name in the caller's domain, or a project id",
        validation_alias=AliasChoices("group", "group_id", "group_name"),
    )
    project_id: ProjectID | None = Field(
        default=None,
        description=f"Added in {NEXT_RELEASE_VERSION}. Project ID, in any domain.",
    )

    @model_validator(mode="after")
    def _check_at_most_one_project_ref(self) -> Self:
        if self.group is not None and self.project_id is not None:
            raise ValueError("Give only one of group and project_id.")
        return self
