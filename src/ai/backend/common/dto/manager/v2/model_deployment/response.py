"""Response DTOs of the model deployment REST v2 API."""

from __future__ import annotations

from datetime import datetime
from uuid import UUID

from ai.backend.common.api_handlers import BaseResponseModel
from ai.backend.common.data.entity.deployment import DeploymentID


class ModelDeploymentNode(BaseResponseModel):
    """A model served by the deployment of the same id."""

    id: DeploymentID
    created_at: datetime
    deployment_id: DeploymentID | None = None
    current_revision_id: UUID | None = None
