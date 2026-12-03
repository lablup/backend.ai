"""Mount destination validator: no mount of a revision may target a path reserved for the
container's internal use (``verify_mount_destination``), as session creation also requires."""

from __future__ import annotations

from collections.abc import Sequence
from typing import override

from ai.backend.common.types import MountInfoEntry
from ai.backend.manager.data.deployment.types import ModelRevisionSpec
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.models.vfolder.row import verify_mount_destination
from ai.backend.manager.repositories.deployment.creators.revision import (
    DeploymentRevisionCreatorSpec,
)
from ai.backend.manager.sokovan.deployment.validators.base import (
    DeploymentRevisionValidationContext,
    DeploymentRevisionValidatorRule,
)


class MountDestinationRule(DeploymentRevisionValidatorRule):
    """No mount of a finalized revision spec may target a reserved path."""

    @override
    def name(self) -> str:
        return "mount_destination"

    @override
    def validate(
        self,
        spec: DeploymentRevisionCreatorSpec,
        context: DeploymentRevisionValidationContext,
    ) -> None:
        self._check_mount_destinations(spec.model_mount_destination, spec.extra_mounts)

    @override
    def validate_legacy_revision_spec(
        self,
        spec: ModelRevisionSpec,
        context: DeploymentRevisionValidationContext,
    ) -> None:
        self._check_mount_destinations(
            spec.mounts.model_mount_destination, spec.mounts.extra_mounts
        )

    def _check_mount_destinations(
        self,
        model_mount_destination: str,
        extra_mounts: Sequence[MountInfoEntry],
    ) -> None:
        if not verify_mount_destination(model_mount_destination):
            raise InvalidAPIParameters(
                extra_msg=(
                    f"model_mount_destination '{model_mount_destination}' "
                    "is reserved for internal paths."
                )
            )
        for mount in extra_mounts:
            if mount.mount_destination is None:
                continue
            if not verify_mount_destination(mount.mount_destination):
                raise InvalidAPIParameters(
                    extra_msg=(
                        f"extra_mounts mount_destination '{mount.mount_destination}' of vfolder "
                        f"{mount.vfolder_id} is reserved for internal paths."
                    )
                )
