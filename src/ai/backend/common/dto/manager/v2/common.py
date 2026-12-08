"""Shared types used across all v2 DTO domains."""

from __future__ import annotations

import posixpath
from decimal import Decimal
from enum import StrEnum
from functools import cached_property
from pathlib import PurePosixPath
from typing import Annotated
from uuid import UUID

from pydantic import Field, StringConstraints, field_validator

from ai.backend.common.api_handlers import BaseRequestModel, BaseResponseModel
from ai.backend.common.types import MountPermission

__all__ = (
    "SEM_VERSION_PATTERN",
    "BinarySizeInfo",
    "BinarySizeInput",
    "EnvironmentVariableEntryInfo",
    "EnvironmentVariableEntryInput",
    "EnvironmentVariablesInfo",
    "EnvironmentVariablesInput",
    "OrderDirection",
    "PartialBulkFailure",
    "PartialBulkPayload",
    "ResourceLimitEntryInfo",
    "ResourceSlotEntryInfo",
    "ResourceSlotEntryInput",
    "ResourceSlotInfo",
    "ServiceArgumentInterpolationDelimiterInfoDTO",
    "ServiceArgumentInterpolationDelimiterInput",
    "ServiceArgumentInterpolationInfoDTO",
    "ServiceArgumentInterpolationInput",
    "VFolderHostPermissionEntryInfo",
    "String64",
    "String128",
    "NonEmptyList",
    "SemVersion",
    "VFolderHostPermissionEntryInput",
)

SEM_VERSION_PATTERN = r"^[0-9]{1,9}([.][0-9]{1,9}){0,2}$"

SemVersion = Annotated[str, StringConstraints(pattern=SEM_VERSION_PATTERN)]
"""A version as one to three dot-separated numbers, each of at most nine digits.

Neither a prerelease suffix nor build metadata is accepted, so this is narrower than
semver proper.
"""

String64 = Annotated[str, StringConstraints(min_length=1, max_length=64)]
String128 = Annotated[str, StringConstraints(min_length=1, max_length=128)]
type NonEmptyList[T] = Annotated[list[T], Field(min_length=1)]


class BinarySizeInput(BaseRequestModel):
    """Binary size input accepting bytes integer or human-readable string.

    Examples: '536870912', '512m', '1g', '2048k'
    """

    model_config = {"frozen": True}

    expr: str = Field(
        description="Size as bytes integer or human-readable format (e.g., '536870912', '512m', '1g').",
    )

    @cached_property
    def bytes(self) -> int:
        """Parse the expression to bytes integer."""
        from ai.backend.common.types import BinarySize

        return int(BinarySize.finite_from_str(self.expr))


class BinarySizeInfo(BaseResponseModel):
    """Binary size output with both the exact byte count and a human-readable form.

    ``expr`` mirrors the ``expr`` input field: an exact decimal byte-count string
    (e.g. '1073741824') that can be fed back into any ``BinarySizeInput``. It is a
    string so sizes beyond the GraphQL ``Int`` range (2 GiB) serialize correctly.
    """

    expr: str = Field(
        description="Exact size in bytes as a decimal string (e.g., '1073741824'); accepted as BinarySizeInput.expr.",
    )
    display: str = Field(description="Size in human-readable format (e.g., '1g', '512m').")


class OrderDirection(StrEnum):
    """Order direction for sorting. Shared across all v2 DTO domains."""

    ASC = "ASC"
    DESC = "DESC"


class ResourceSlotEntryInput(BaseRequestModel):
    """Single resource slot entry with resource type and quantity.

    Shared across all domains that accept resource allocations (session, deployment, etc.).
    """

    resource_type: str = Field(description="Resource type identifier (e.g., 'cpu', 'mem').")
    quantity: str = Field(description="Quantity of the resource as a decimal string.")


class ResourceSlotEntryInfo(BaseResponseModel):
    """A single resource slot entry with resource type and quantity."""

    resource_type: str = Field(description="Resource type identifier (e.g., cpu, mem, cuda.shares)")
    quantity: Decimal = Field(description="Quantity of the resource")


class ResourceLimitEntryInfo(BaseResponseModel):
    """A single resource limit entry that may be unlimited.

    When unlimited=True, quantity is null (no limit for this resource type).
    When unlimited=False, quantity holds the finite limit value.
    """

    resource_type: str = Field(description="Resource type identifier (e.g., cpu, mem, cuda.shares)")
    quantity: Decimal | None = Field(
        default=None, description="Limit quantity. Null when unlimited."
    )
    unlimited: bool = Field(default=False, description="Whether this resource type has no limit.")


class ResourceSlotInfo(BaseResponseModel):
    """Collection of compute resource allocations."""

    entries: list[ResourceSlotEntryInfo] = Field(description="List of resource allocations")


class VFolderHostPermissionEntryInfo(BaseResponseModel):
    """A single vfolder host with its granted permissions."""

    host: str = Field(description="Virtual folder host name (e.g., 'default', 'nfs-vol1').")
    permissions: list[str] = Field(
        description="List of permission values (e.g., 'mount-in-session', 'upload-file')."
    )


class VFolderHostPermissionEntryInput(BaseRequestModel):
    """A single vfolder host with its granted permissions (for create/update input)."""

    host: str = Field(description="Virtual folder host name (e.g., 'default', 'nfs-vol1').")
    permissions: list[str] = Field(
        description="List of permission values (e.g., 'mount-in-session', 'upload-file')."
    )


class MountItemInput(BaseRequestModel):
    """A single virtual folder mount specification.

    Shared by the session enqueue input and the session-options kernel
    execution spec (lives here to avoid a session <-> session_options
    circular import).
    """

    vfolder_id: UUID = Field(description="Virtual folder UUID to mount.")
    mount_path: str | None = Field(
        default=None, description="Custom mount path. Uses default path if omitted."
    )
    permission: str | None = Field(
        default=None, description="Mount permission override ('rw' or 'ro')."
    )
    subpath: str | None = Field(
        default=None,
        min_length=1,
        description=(
            "Subpath within the vfolder to mount. Omit (null) to mount the vfolder root."
            " Empty string is rejected."
        ),
    )

    @field_validator("mount_path")
    @classmethod
    def mount_path_must_not_contain_parent_segment(cls, v: str | None) -> str | None:
        if v is not None and ".." in PurePosixPath(v).parts:
            raise ValueError("mount_path must not contain a '..' segment")
        return v

    @field_validator("permission")
    @classmethod
    def permission_must_be_a_mount_permission(cls, v: str | None) -> str | None:
        allowed = [p.value for p in MountPermission]
        if v is not None and v not in allowed:
            raise ValueError(f"permission must be one of {allowed}")
        return v

    @field_validator("subpath")
    @classmethod
    def subpath_must_stay_in_vfolder(cls, v: str | None) -> str | None:
        if v is None:
            return v
        normed = posixpath.normpath(v)
        if normed == ".." or normed.startswith("../") or PurePosixPath(normed).is_absolute():
            raise ValueError("subpath must not escape the vfolder root")
        return v


class EnvironmentVariableEntryInput(BaseRequestModel):
    """A single environment variable entry with key and value.

    Shared across all domains that accept environment variable lists (session, deployment, etc.).
    """

    key: str = Field(description="Environment variable key.")
    value: str = Field(description="Environment variable value.")


class EnvironmentVariablesInput(BaseRequestModel):
    """A collection of environment variable entries."""

    entries: list[EnvironmentVariableEntryInput] = Field(
        description="List of environment variable entries."
    )


class EnvironmentVariableEntryInfo(BaseResponseModel):
    """A single environment variable entry with key and value."""

    key: str = Field(description="Environment variable key.")
    value: str = Field(description="Environment variable value.")


class EnvironmentVariablesInfo(BaseResponseModel):
    """A collection of environment variable entries."""

    entries: list[EnvironmentVariableEntryInfo] = Field(
        description="List of environment variable entries."
    )


class PartialBulkFailure(BaseResponseModel):
    """One entity a partial bulk operation named and did not process."""

    id: UUID = Field(description="ID of the entity the failed item named.")
    message: str = Field(description="Reason the item failed.")


class PartialBulkPayload[TNode: BaseResponseModel](BaseResponseModel):
    """Result of a partial bulk operation: the entities processed and the ones that failed."""

    successes: list[TNode] = Field(description="The entities processed, as they now stand.")
    failed: list[PartialBulkFailure] = Field(
        description="The entities not processed, each with the reason."
    )


class ServiceArgumentInterpolationDelimiterInput(BaseRequestModel):
    start: str = Field(min_length=1, description="Opening delimiter, e.g. `{{`.")
    end: str = Field(min_length=1, description="Closing delimiter, e.g. `}}`.")


class ServiceArgumentInterpolationInput(BaseRequestModel):
    delimiters: list[ServiceArgumentInterpolationDelimiterInput] = Field(
        min_length=1,
        description="Delimiters that mark the variables to fill in the service arguments.",
    )


class ServiceArgumentInterpolationDelimiterInfoDTO(BaseResponseModel):
    start: str = Field(description="Opening delimiter.")
    end: str = Field(description="Closing delimiter.")


class ServiceArgumentInterpolationInfoDTO(BaseResponseModel):
    delimiters: list[ServiceArgumentInterpolationDelimiterInfoDTO] = Field(
        default_factory=lambda: [
            ServiceArgumentInterpolationDelimiterInfoDTO(start="${{", end="}}"),
        ],
        description="Delimiters that mark the variables to fill in the service arguments.",
    )
