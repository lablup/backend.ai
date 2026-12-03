"""Unit tests for deployment revision validator rules."""

from __future__ import annotations

from collections.abc import Sequence
from uuid import uuid4

import pytest

<<<<<<< HEAD
from ai.backend.common.identifier.deployment import DeploymentID
from ai.backend.common.identifier.image import ImageID
from ai.backend.common.identifier.runtime_variant import RuntimeVariantID
from ai.backend.common.identifier.vfolder import VFolderUUID
from ai.backend.common.types import ClusterMode, MountPermission, ResourceSlot, SlotName
=======
from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.types import (
    ClusterMode,
    MountInfoEntry,
    MountPermission,
    ResourceSlot,
    SlotName,
)
>>>>>>> 1d23a755c (fix(BAI-1742): reject a deployment revision mounting at a reserved path (#17470))
from ai.backend.manager.data.deployment.types import (
    ExecutionSpec,
    ModelRevisionSpec,
    MountMetadata,
    ResourceSpec,
)
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.repositories.deployment.creators.revision import (
    DeploymentRevisionCreatorSpec,
)
from ai.backend.manager.sokovan.deployment.validators import (
    DeploymentRevisionValidationContext,
<<<<<<< HEAD
=======
)
from ai.backend.manager.sokovan.deployment.validators.mount_destination_rule import (
    MountDestinationRule,
)
from ai.backend.manager.sokovan.deployment.validators.required_resource_slot_rule import (
>>>>>>> 1d23a755c (fix(BAI-1742): reject a deployment revision mounting at a reserved path (#17470))
    RequiredResourceSlotRule,
)


<<<<<<< HEAD
def _creator_spec(resource_slots: dict[str, int]) -> DeploymentRevisionCreatorSpec:
    return DeploymentRevisionCreatorSpec(
        deployment_id=DeploymentID(uuid4()),
=======
def _creator_spec(
    resource_slots: dict[str, int],
    model_mount_destination: str = "/models",
    extra_mounts: Sequence[MountInfoEntry] = (),
) -> DeploymentRevisionCreator:
    return DeploymentRevisionCreator(
>>>>>>> 1d23a755c (fix(BAI-1742): reject a deployment revision mounting at a reserved path (#17470))
        image_id=ImageID(uuid4()),
        resource_group="default",
        resource_slots=ResourceSlot(resource_slots),
        resource_opts={},
        cluster_mode=ClusterMode.SINGLE_NODE.value,
        cluster_size=1,
        model_vfolder_id=VFolderUUID(uuid4()),
        model_mount_destination=model_mount_destination,
        model_mount_perm=MountPermission.READ_ONLY,
        vfolder_subpath=None,
        model_definition_path=None,
        model_definition=None,
        startup_command=None,
        bootstrap_script=None,
        environ={},
        callback_url=None,
        runtime_variant_id=RuntimeVariantID(uuid4()),
        extra_mounts=list(extra_mounts),
    )


def _legacy_spec(
    resource_slots: dict[str, int],
    model_mount_destination: str = "/models",
    extra_mounts: Sequence[MountInfoEntry] = (),
) -> ModelRevisionSpec:
    return ModelRevisionSpec(
        image_id=ImageID(uuid4()),
        resource_spec=ResourceSpec(
            cluster_mode=ClusterMode.SINGLE_NODE,
            cluster_size=1,
            resource_slots=resource_slots,
            resource_opts=None,
        ),
        mounts=MountMetadata(
            model_vfolder_id=VFolderUUID(uuid4()),
            model_definition_path=None,
            model_mount_destination=model_mount_destination,
            extra_mounts=list(extra_mounts),
            model_mount_perm=None,
        ),
        execution=ExecutionSpec(runtime_variant_id=RuntimeVariantID(uuid4())),
        model_definition=None,
    )


class TestRequiredResourceSlotRule:
    @pytest.fixture
    def validation_context(self) -> DeploymentRevisionValidationContext:
        return DeploymentRevisionValidationContext(
            required_slot_names=frozenset({SlotName("cpu"), SlotName("mem")})
        )

    @pytest.fixture
    def rule(self) -> RequiredResourceSlotRule:
        return RequiredResourceSlotRule()

    def test_v2_passes_with_required_slots(
        self,
        validation_context: DeploymentRevisionValidationContext,
        rule: RequiredResourceSlotRule,
    ) -> None:
        spec = _creator_spec({"cpu": 1, "mem": 1024})
        rule.validate(spec, validation_context)

    @pytest.mark.parametrize(
        ("resource_slots", "expected_missing_slot"),
        [
            ({"cpu": 1}, "mem"),
            ({"cpu": 0, "mem": 1024}, "cpu"),
        ],
    )
    def test_v2_rejects_missing_or_zero_slots(
        self,
        resource_slots: dict[str, int],
        expected_missing_slot: str,
        validation_context: DeploymentRevisionValidationContext,
        rule: RequiredResourceSlotRule,
    ) -> None:
        spec = _creator_spec(resource_slots)

        with pytest.raises(InvalidAPIParameters, match=expected_missing_slot):
            rule.validate(spec, validation_context)

    def test_legacy_passes_with_required_slots(
        self,
        validation_context: DeploymentRevisionValidationContext,
        rule: RequiredResourceSlotRule,
    ) -> None:
        spec = _legacy_spec({"cpu": 1, "mem": 1024})

        rule.validate_legacy_revision_spec(spec, validation_context)

    @pytest.mark.parametrize(
        ("resource_slots", "expected_missing_slot"),
        [
            ({"cpu": 1}, "mem"),
            ({"cpu": 0, "mem": 1024}, "cpu"),
        ],
    )
    def test_legacy_rejects_missing_or_zero_slots(
        self,
        resource_slots: dict[str, int],
        expected_missing_slot: str,
        validation_context: DeploymentRevisionValidationContext,
        rule: RequiredResourceSlotRule,
    ) -> None:
        spec = _legacy_spec(resource_slots)

        with pytest.raises(InvalidAPIParameters, match=expected_missing_slot):
            rule.validate_legacy_revision_spec(spec, validation_context)


class TestMountDestinationRule:
    @pytest.fixture
    def validation_context(self) -> DeploymentRevisionValidationContext:
        return DeploymentRevisionValidationContext()

    @pytest.fixture
    def rule(self) -> MountDestinationRule:
        return MountDestinationRule()

    @pytest.mark.parametrize(
        ("model_mount_destination", "extra_mount_destination"),
        [
            ("/models", None),
            ("/models", "/home/work/data"),
            ("models", "data"),
        ],
        ids=["defaults", "under-home-work", "relative"],
    )
    def test_v2_passes_with_unreserved_paths(
        self,
        validation_context: DeploymentRevisionValidationContext,
        rule: MountDestinationRule,
        model_mount_destination: str,
        extra_mount_destination: str | None,
    ) -> None:
        spec = _creator_spec(
            {},
            model_mount_destination=model_mount_destination,
            extra_mounts=[
                MountInfoEntry(
                    vfolder_id=VFolderUUID(uuid4()), mount_destination=extra_mount_destination
                )
            ],
        )

        rule.validate(spec, validation_context)

    @pytest.mark.parametrize(
        ("model_mount_destination", "extra_mount_destination"),
        [
            ("/opt/container/x", None),
            ("/models", "/opt/kernel"),
        ],
        ids=["model-mount", "extra-mount"],
    )
    def test_v2_rejects_a_reserved_path(
        self,
        validation_context: DeploymentRevisionValidationContext,
        rule: MountDestinationRule,
        model_mount_destination: str,
        extra_mount_destination: str | None,
    ) -> None:
        spec = _creator_spec(
            {},
            model_mount_destination=model_mount_destination,
            extra_mounts=[
                MountInfoEntry(
                    vfolder_id=VFolderUUID(uuid4()), mount_destination=extra_mount_destination
                )
            ],
        )

        with pytest.raises(InvalidAPIParameters, match="reserved for internal paths"):
            rule.validate(spec, validation_context)

    def test_legacy_passes_with_unreserved_paths(
        self,
        validation_context: DeploymentRevisionValidationContext,
        rule: MountDestinationRule,
    ) -> None:
        spec = _legacy_spec(
            {},
            extra_mounts=[
                MountInfoEntry(vfolder_id=VFolderUUID(uuid4()), mount_destination="data")
            ],
        )

        rule.validate_legacy_revision_spec(spec, validation_context)

    @pytest.mark.parametrize(
        ("model_mount_destination", "extra_mount_destination"),
        [
            ("/opt/container/x", None),
            ("/models", "/opt/kernel"),
        ],
        ids=["model-mount", "extra-mount"],
    )
    def test_legacy_rejects_a_reserved_path(
        self,
        validation_context: DeploymentRevisionValidationContext,
        rule: MountDestinationRule,
        model_mount_destination: str,
        extra_mount_destination: str | None,
    ) -> None:
        spec = _legacy_spec(
            {},
            model_mount_destination=model_mount_destination,
            extra_mounts=[
                MountInfoEntry(
                    vfolder_id=VFolderUUID(uuid4()), mount_destination=extra_mount_destination
                )
            ],
        )

        with pytest.raises(InvalidAPIParameters, match="reserved for internal paths"):
            rule.validate_legacy_revision_spec(spec, validation_context)
