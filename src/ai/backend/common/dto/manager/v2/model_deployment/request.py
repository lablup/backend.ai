"""Request DTOs of the model deployment REST v2 API."""

from __future__ import annotations

from decimal import Decimal
from typing import Annotated, Any
from uuid import UUID

from pydantic import Field

from ai.backend.common.api_handlers import BaseRequestModel
from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.resource_group import ResourceGroupID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.tristate.unset import UNSET, Unset

from .types import ModelClusterMode, ModelFolderMountPermission


class ModelFolderMountInput(BaseRequestModel):
    """The model folder and where it is mounted."""

    vfolder_id: VFolderUUID
    mount_destination: str | None = Field(default=None, max_length=1024)
    definition_path: str | None = Field(default=None, max_length=128)
    subpath: str | None = Field(default=None, max_length=1024)
    permission: ModelFolderMountPermission | None = None


class ModelRevisionMountInput(BaseRequestModel):
    """An extra folder to mount."""

    vfolder_id: VFolderUUID
    mount_destination: str | None = Field(default=None, max_length=1024)
    subpath: str | None = Field(default=None, max_length=1024)
    mount_permission: ModelFolderMountPermission | None = None


class ModelResourceSlotInput(BaseRequestModel):
    """A quantity of one resource slot."""

    slot_name: str = Field(min_length=1, max_length=64)
    quantity: Decimal


class ModelPresetValueInput(BaseRequestModel):
    """A value of a runtime variant preset."""

    runtime_variant_preset_id: UUID
    value: str


class ModelRecipeStartInput(BaseRequestModel):
    """The recipe a model deployment starts from."""

    recipe_id: UUID
    revision_id: UUID | None = None
    configuration_id: UUID | None = None
    device_model_id: UUID | None = None
    inputs: dict[str, Any] | None = None


class InitialModelRevisionInput(BaseRequestModel):
    """The first model revision of a model deployment."""

    revision_preset_id: UUID | None = None
    runtime_variant_id: UUID | None = None
    image_id: ImageID | None = None
    cluster_mode: ModelClusterMode | None = None
    cluster_size: int | None = Field(default=None, ge=1)
    resource_slots: list[ModelResourceSlotInput] | None = None
    resource_opts: dict[str, Any] | None = None
    device_model_id: UUID | None = None
    environ: dict[str, Any] | None = None
    preset_values: list[ModelPresetValueInput] | None = None
    model_mount_config: ModelFolderMountInput | None = None
    mounts: list[ModelRevisionMountInput] | None = None
    model_definition: dict[str, Any] | None = None


class CreateModelDeploymentInput(BaseRequestModel):
    """Input of the creation of a model deployment."""

    project_id: ProjectID
    name: str = Field(min_length=1, max_length=256)
    resource_group_id: ResourceGroupID | None = None
    initial_revision: InitialModelRevisionInput | None = None
    recipe: ModelRecipeStartInput | None = None
    agent_ids: list[AgentUUID] | None = None
    open_to_public: bool | None = None
    replica_count: int | None = Field(default=None, ge=0)
    revision_history_limit: int | None = Field(default=None, ge=1)
    route_port: int | None = Field(default=None, ge=1, le=65535)
    strategy: str | None = Field(default=None, min_length=1, max_length=64)
    strategy_settings: dict[str, Any] | None = None
    tags: list[str] | None = None


class UpdateModelDeploymentInput(BaseRequestModel):
    """Input of the update of a model deployment. A field left out stays as it is.

    No field accepts null: the API schema has no nullable one.
    """

    name: Annotated[str, Field(min_length=1, max_length=256)] | Unset = Field(default=UNSET)
    revision_history_limit: Annotated[int, Field(ge=1)] | Unset = Field(default=UNSET)
    deploying_timeout_seconds: Annotated[int, Field(ge=1)] | Unset = Field(default=UNSET)
    strategy: Annotated[str, Field(min_length=1, max_length=64)] | Unset = Field(default=UNSET)
    strategy_settings: dict[str, Any] | Unset = Field(default=UNSET)


class TerminateModelDeploymentInput(BaseRequestModel):
    """Input of the termination of a model deployment."""

    force: bool = False
