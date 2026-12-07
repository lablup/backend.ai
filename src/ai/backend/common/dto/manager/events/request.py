from __future__ import annotations

import uuid
from typing import Self

from pydantic import Field, model_validator

from ai.backend.common.api_handlers import BaseRequestModel
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION


class PushSessionEventsRequest(BaseRequestModel):
    """Query parameters for the session events SSE endpoint."""

    session_name: str = Field(
        default="*",
        validation_alias="sessionName",
    )
    owner_access_key: str | None = Field(
        default=None,
        validation_alias="ownerAccessKey",
    )
    session_id: uuid.UUID | None = Field(
        default=None,
        validation_alias="sessionId",
    )
    group_name: str = Field(
        default="*",
        validation_alias="groupName",
    )
    project_id: ProjectID | None = Field(
        default=None,
        validation_alias="projectId",
        description=f"Added in {NEXT_RELEASE_VERSION}. Project ID, in any domain.",
    )
    scope: str = Field(default="*")

    @model_validator(mode="after")
    def _check_not_both_group_name_and_project_id(self) -> Self:
        if self.project_id is not None and "group_name" in self.model_fields_set:
            raise ValueError("Give only one of groupName and projectId.")
        return self


class PushBackgroundTaskEventsRequest(BaseRequestModel):
    """Query parameters for the background task events SSE endpoint."""

    task_id: uuid.UUID = Field(validation_alias="taskId")
