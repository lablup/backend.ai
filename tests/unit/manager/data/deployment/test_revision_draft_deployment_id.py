from __future__ import annotations

from uuid import uuid4

from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.manager.data.deployment.types import MountMetadata, RevisionDraft


def _mounts(model_mount_destination: str) -> MountMetadata:
    return MountMetadata(
        model_vfolder_id=VFolderUUID(uuid4()),
        model_definition_path=None,
        model_mount_destination=model_mount_destination,
        extra_mounts=[],
        model_mount_perm=None,
    )


class TestMountMetadataWithDeploymentId:
    def test_default_destination_embeds_the_deployment_id(self) -> None:
        deployment_id = DeploymentID(uuid4())
        mounts = _mounts(MountMetadata.DEFAULT_MODEL_MOUNT_DESTINATION)

        assert mounts.with_deployment_id(deployment_id).model_mount_destination == (
            f"/{deployment_id}-models"
        )

    def test_explicit_destination_is_kept(self) -> None:
        mounts = _mounts("/models")

        assert mounts.with_deployment_id(DeploymentID(uuid4())).model_mount_destination == (
            "/models"
        )

    def test_other_fields_are_kept(self) -> None:
        mounts = _mounts(MountMetadata.DEFAULT_MODEL_MOUNT_DESTINATION)

        filled = mounts.with_deployment_id(DeploymentID(uuid4()))

        assert filled.model_vfolder_id == mounts.model_vfolder_id
        assert filled.extra_mounts == mounts.extra_mounts

    def test_the_original_is_not_changed(self) -> None:
        mounts = _mounts(MountMetadata.DEFAULT_MODEL_MOUNT_DESTINATION)

        mounts.with_deployment_id(DeploymentID(uuid4()))

        assert mounts.model_mount_destination == MountMetadata.DEFAULT_MODEL_MOUNT_DESTINATION


class TestRevisionDraftWithDeploymentId:
    def test_mounts_get_the_deployment_id(self) -> None:
        deployment_id = DeploymentID(uuid4())
        draft = RevisionDraft(mounts=_mounts(MountMetadata.DEFAULT_MODEL_MOUNT_DESTINATION))

        filled = draft.with_deployment_id(deployment_id)

        assert filled.mounts is not None
        assert filled.mounts.model_mount_destination == f"/{deployment_id}-models"

    def test_draft_without_mounts_is_returned_as_is(self) -> None:
        draft = RevisionDraft()

        assert draft.with_deployment_id(DeploymentID(uuid4())) is draft
