"""
Request DTOs for deployment system.
Shared between Client SDK and Manager API.

Deprecated: they back the deprecated REST v1 deployment API.
Use ``ai.backend.common.dto.manager.v2.deployment``.
"""

from __future__ import annotations

from collections.abc import Mapping
from pathlib import PurePosixPath
from typing import Any
from uuid import UUID

from pydantic import Field, field_validator

from ai.backend.common.api_handlers import BaseRequestModel
from ai.backend.common.config import ModelDefinitionDraft
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.model_deployment.types import (
    DeploymentStrategy,
    ModelDeploymentStatus,
    RouteStatus,
    RouteTrafficStatus,
)
from ai.backend.common.dto.manager.defs import DEFAULT_PAGE_LIMIT
from ai.backend.common.dto.manager.query import IntFilter, StringFilter
from ai.backend.common.types import ClusterMode, MountPermission, RuntimeVariant

from .types import DeploymentOrder, RevisionOrder, RouteOrder

__all__ = (
    # Filters
    "DeploymentFilter",
    "RevisionFilter",
    "RouteFilter",
    # Search/List requests
    "SearchDeploymentsRequest",
    "SearchRevisionsRequest",
    "SearchRoutesRequest",
    # Create requests
    "CreateDeploymentRequest",
    "UpsertDeploymentPolicyRequest",
    "AddRevisionRequest",
    "SearchDeploymentPoliciesRequest",
    # Update requests
    "UpdateDeploymentRequest",
    "UpdateRouteTrafficStatusRequest",
    # Path params
    "DeploymentPathParam",
    "DeploymentPolicyPathParam",
    "RevisionPathParam",
    "RoutePathParam",
    # Nested input types
    "DeploymentMetadataInput",
    "NetworkAccessInput",
    "DeploymentStrategyInput",
    "RollingUpdateConfigInput",
    "BlueGreenConfigInput",
    "ImageInput",
    "ClusterConfigInput",
    "ResourceConfigInput",
    "ModelMountConfigInput",
    "ModelRuntimeConfigInput",
    "ExtraVFolderMountInput",
    "RevisionInput",
)


class DeploymentFilter(BaseRequestModel):
    """Filter for deployments."""

    name: StringFilter | None = Field(default=None, description="Filter by name")
    project_id: UUID | None = Field(default=None, description="Filter by project ID")
    domain_name: StringFilter | None = Field(default=None, description="Filter by domain name")
    status: list[ModelDeploymentStatus] | None = Field(
        default=None, description="Filter by deployment status"
    )


class RevisionFilter(BaseRequestModel):
    """Filter for revisions."""

    revision_number: IntFilter | None = Field(default=None, description="Filter by revision number")
    deployment_id: UUID | None = Field(default=None, description="Filter by deployment ID")


class SearchDeploymentsRequest(BaseRequestModel):
    """Request body for searching deployments with filters, orders, and pagination."""

    filter: DeploymentFilter | None = Field(default=None, description="Filter conditions")
    order: DeploymentOrder | None = Field(default=None, description="Order specification")
    limit: int = Field(
        default=DEFAULT_PAGE_LIMIT, ge=1, le=1000, description="Maximum items to return"
    )
    offset: int = Field(default=0, ge=0, description="Number of items to skip")


class SearchRevisionsRequest(BaseRequestModel):
    """Request body for searching revisions with filters, orders, and pagination."""

    filter: RevisionFilter | None = Field(default=None, description="Filter conditions")
    order: RevisionOrder | None = Field(default=None, description="Order specification")
    limit: int = Field(
        default=DEFAULT_PAGE_LIMIT, ge=1, le=1000, description="Maximum items to return"
    )
    offset: int = Field(default=0, ge=0, description="Number of items to skip")


class UpdateDeploymentRequest(BaseRequestModel):
    """Request to update a deployment."""

    name: str | None = Field(default=None, description="Updated deployment name")
    replica_count: int | None = Field(default=None, ge=0, description="Updated replica count")


class DeploymentPathParam(BaseRequestModel):
    """Path parameter for deployment ID."""

    deployment_id: UUID = Field(description="Deployment ID")


class RevisionPathParam(BaseRequestModel):
    """Path parameter for revision ID."""

    deployment_id: UUID = Field(description="Deployment ID")
    revision_id: UUID = Field(description="Revision ID")


class RouteFilter(BaseRequestModel):
    """Filter for routes."""

    deployment_id: UUID | None = Field(default=None, description="Filter by deployment ID")
    statuses: list[RouteStatus] | None = Field(default=None, description="Filter by route status")
    traffic_statuses: list[RouteTrafficStatus] | None = Field(
        default=None, description="Filter by traffic status"
    )


class SearchRoutesRequest(BaseRequestModel):
    """Request body for searching routes with filters, orders, and pagination."""

    filter: RouteFilter | None = Field(default=None, description="Filter conditions")
    order: RouteOrder | None = Field(default=None, description="Order specification")
    limit: int = Field(
        default=DEFAULT_PAGE_LIMIT, ge=1, le=1000, description="Maximum items to return"
    )
    offset: int = Field(default=0, ge=0, description="Number of items to skip")
    # Cursor-based pagination (optional, for forward/backward navigation)
    cursor: str | None = Field(default=None, description="Cursor for pagination")
    cursor_direction: str | None = Field(
        default=None, description="Cursor direction: 'forward' or 'backward'"
    )


class UpdateRouteTrafficStatusRequest(BaseRequestModel):
    """Request to update route traffic status."""

    traffic_status: RouteTrafficStatus = Field(description="New traffic status")


class RoutePathParam(BaseRequestModel):
    """Path parameter for route ID."""

    deployment_id: UUID = Field(description="Deployment ID")
    route_id: UUID = Field(description="Route ID")


# ========== Nested Input Types for Create ==========


class RollingUpdateConfigInput(BaseRequestModel):
    """Configuration for rolling update strategy."""

    max_surge: int = Field(default=1, description="Maximum additional replicas during update")
    max_unavailable: int = Field(
        default=0, description="Maximum unavailable replicas during update"
    )


class BlueGreenConfigInput(BaseRequestModel):
    """Configuration for blue-green deployment strategy."""

    auto_promote: bool = Field(default=False, description="Automatically promote new version")
    promote_delay_seconds: int = Field(
        default=0, description="Delay in seconds before auto promotion"
    )


class DeploymentMetadataInput(BaseRequestModel):
    """Deployment metadata input."""

    project_id: UUID = Field(description="Project ID")
    domain_name: str = Field(description="Domain name")
    resource_group_name: ResourceGroupName = Field(description="Resource group name")
    name: str | None = Field(default=None, description="Deployment name")
    tags: list[str] | None = Field(default=None, description="Tags for the deployment")


class NetworkAccessInput(BaseRequestModel):
    """Network access configuration input."""

    open_to_public: bool = Field(default=False, description="Whether the deployment is public")
    preferred_domain_name: str | None = Field(
        default=None, description="Preferred domain name for the deployment"
    )


class DeploymentStrategyInput(BaseRequestModel):
    """Deployment strategy input."""

    type: DeploymentStrategy = Field(description="Strategy type (ROLLING or BLUE_GREEN)")
    rolling_update: RollingUpdateConfigInput | None = Field(
        default=None, description="Rolling update configuration"
    )
    blue_green: BlueGreenConfigInput | None = Field(
        default=None, description="Blue-green deployment configuration"
    )


class ImageInput(BaseRequestModel):
    """Container image input."""

    id: ImageID = Field(description="Image ID")


class ClusterConfigInput(BaseRequestModel):
    """Cluster configuration input."""

    mode: ClusterMode = Field(description="Cluster mode")
    size: int = Field(default=1, ge=1, description="Cluster size")


class ResourceConfigInput(BaseRequestModel):
    """Resource configuration input."""

    resource_slots: Mapping[str, Any] = Field(
        description='Resource slots (e.g., {"cpu": "1", "mem": "1073741824"})'
    )
    resource_opts: Mapping[str, Any] | None = Field(
        default=None, description='Resource options (e.g., {"shmem": "64m"})'
    )


class ModelMountConfigInput(BaseRequestModel):
    """Model mount configuration input."""

    vfolder_id: VFolderUUID = Field(description="Model vfolder ID")
    mount_destination: str | None = Field(
        default=None,
        description=(
            "Mount destination path. ``null`` (default) mounts at ``/{deployment_id}-models`` "
            "so the model path is unique per deployment."
        ),
    )
    definition_path: str | None = Field(
        default=None,
        description=(
            "Optional model definition file path within vfolder. "
            "When omitted, the server auto-detects `model-definition.yaml` or "
            "`model-definition.yml`."
        ),
    )
    subpath: str | None = Field(
        default=None,
        description=(
            "Subpath within the model vfolder to mount. ``null`` (default) mounts the vfolder root."
        ),
    )

    @field_validator("mount_destination")
    @classmethod
    def mount_destination_must_not_contain_parent_segment(cls, v: str | None) -> str | None:
        if v is not None and ".." in PurePosixPath(v).parts:
            raise ValueError("mount_destination must not contain a '..' segment")
        return v


class ModelRuntimeConfigInput(BaseRequestModel):
    """Model runtime configuration input."""

    runtime_variant: RuntimeVariant = Field(
        default=RuntimeVariant("custom"), description="Runtime variant"
    )
    inference_runtime_config: Mapping[str, Any] | None = Field(
        default=None, description="Inference runtime configuration"
    )
    environ: Mapping[str, str] | None = Field(default=None, description="Environment variables")


class ExtraVFolderMountInput(BaseRequestModel):
    """Extra vfolder mount input."""

    vfolder_id: VFolderUUID = Field(description="VFolder ID to mount")
    mount_destination: str | None = Field(default=None, description="Mount destination path")
    mount_perm: MountPermission | None = Field(
        default=None,
        description=(
            "Optional permission override. ``null`` (default) uses the vfolder's own "
            "stored permission; a concrete value (e.g. ``ro``) forces that permission "
            "regardless of what the vfolder grants."
        ),
    )
    subpath: str | None = Field(
        default=None,
        description=(
            "Subpath within the vfolder to mount. ``null`` (default) mounts the vfolder root."
        ),
    )

    @field_validator("mount_destination")
    @classmethod
    def mount_destination_must_not_contain_parent_segment(cls, v: str | None) -> str | None:
        if v is not None and ".." in PurePosixPath(v).parts:
            raise ValueError("mount_destination must not contain a '..' segment")
        return v


class RevisionInput(BaseRequestModel):
    """Revision input for creating a new revision."""

    cluster_config: ClusterConfigInput = Field(description="Cluster configuration")
    resource_config: ResourceConfigInput = Field(description="Resource configuration")
    image: ImageInput = Field(description="Container image")
    model_runtime_config: ModelRuntimeConfigInput = Field(description="Model runtime configuration")
    model_mount_config: ModelMountConfigInput = Field(description="Model mount configuration")
    model_definition: ModelDefinitionDraft | None = Field(
        default=None,
        description="Model definition to override the generated definition",
    )
    extra_mounts: list[ExtraVFolderMountInput] | None = Field(
        default=None, description="Extra vfolder mounts"
    )


# ========== Create Requests ==========


class CreateDeploymentRequest(BaseRequestModel):
    """Request to create a new deployment."""

    metadata: DeploymentMetadataInput = Field(description="Deployment metadata")
    network_access: NetworkAccessInput = Field(description="Network access configuration")
    default_deployment_strategy: DeploymentStrategyInput = Field(
        description="Default deployment strategy"
    )
    replica_count: int = Field(ge=0, description="Number of replicas")
    initial_revision: RevisionInput = Field(description="Initial revision configuration")


# ========== Deployment Policy Requests ==========


class UpsertDeploymentPolicyRequest(BaseRequestModel):
    """Request to create or update a deployment policy that governs how new revisions are rolled out.

    If a policy already exists for the deployment, it is updated; otherwise a new one is created.
    Exactly one of rolling_update or blue_green must be provided depending on the chosen strategy.
    """

    strategy: DeploymentStrategy = Field(
        description="Rollout strategy: ROLLING replaces replicas gradually with configurable concurrency limits; BLUE_GREEN runs two parallel environments and switches traffic atomically"
    )
    rolling_update: RollingUpdateConfigInput | None = Field(
        default=None,
        description="Concurrency limits for rolling updates (max_surge, max_unavailable); required when strategy is ROLLING, ignored otherwise",
    )
    blue_green: BlueGreenConfigInput | None = Field(
        default=None,
        description="Promotion settings for blue-green rollouts (auto_promote, promote_delay_seconds); required when strategy is BLUE_GREEN, ignored otherwise",
    )


class SearchDeploymentPoliciesRequest(BaseRequestModel):
    """Request body for searching deployment policies with pagination."""

    limit: int = Field(
        default=DEFAULT_PAGE_LIMIT, ge=1, le=1000, description="Maximum items to return"
    )
    offset: int = Field(default=0, ge=0, description="Number of items to skip")


class DeploymentPolicyPathParam(BaseRequestModel):
    """Path parameters for deployment policy endpoints.

    Identifies the deployment whose rollout policy is being managed.
    """

    deployment_id: UUID = Field(
        description="UUID of the deployment whose policy is being read or modified"
    )


class AddRevisionOptions(BaseRequestModel):
    """Options for the add revision operation."""

    auto_activate: bool = Field(
        default=False,
        description="When true, automatically activate the newly added revision immediately after creation.",
    )


class AddRevisionRequest(BaseRequestModel):
    """Request to add a new revision to an existing deployment."""

    revision: RevisionInput = Field(description="Revision configuration")
    options: AddRevisionOptions = Field(
        default_factory=AddRevisionOptions,
        description="Additional options for the add revision operation.",
    )
