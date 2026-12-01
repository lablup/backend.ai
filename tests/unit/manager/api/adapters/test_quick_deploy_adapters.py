"""The vfolder and model card quick deploys leave the model mount destination unset."""

from __future__ import annotations

from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.contexts.user import with_user_context
from ai.backend.common.data.entity.deployment_preset import DeploymentPresetID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.user.types import UserData, UserRole
from ai.backend.common.dto.manager.v2.model_card.request import DeployModelCardInput
from ai.backend.common.dto.manager.v2.vfolder.request import DeployVFolderInput
from ai.backend.manager.api.adapters.model_card.adapter import ModelCardAdapter
from ai.backend.manager.api.adapters.vfolder.adapter import VFolderAdapter
from ai.backend.manager.data.vfolder.types import VFolderUsageMode
from ai.backend.manager.services.deployment.actions.create_deployment import (
    CreateDeploymentAction,
)


class _Reached(Exception):
    """Stops a call at the processor so the action it was given can be read."""


@pytest.fixture
def user() -> UserData:
    return UserData(
        user_id=uuid4(),
        is_authorized=True,
        is_admin=False,
        is_superadmin=False,
        role=UserRole.USER,
        domain_name="default",
        domain_id=DomainID(uuid4()),
    )


@pytest.fixture
def deployment() -> MagicMock:
    deployment = MagicMock()
    deployment.create_deployment.run = AsyncMock(side_effect=_Reached)
    return deployment


def _created_action(deployment: MagicMock) -> CreateDeploymentAction:
    action: CreateDeploymentAction = deployment.create_deployment.run.await_args.args[0]
    return action


class TestVFolderDeploy:
    async def test_model_mount_destination_is_left_unset(
        self, user: UserData, deployment: MagicMock
    ) -> None:
        vfolder = MagicMock(id=VFolderUUID(uuid4()), usage_mode=VFolderUsageMode.MODEL)
        vfolder_processors = MagicMock()
        vfolder_processors.get_v2.run = AsyncMock(return_value=MagicMock(vfolder=vfolder))
        adapter = VFolderAdapter(
            vfolder_processors, MagicMock(), MagicMock(), deployment, MagicMock()
        )
        input = DeployVFolderInput(
            project_id=uuid4(),
            revision_preset_id=DeploymentPresetID(uuid4()),
            resource_group="default",
        )

        with with_user_context(user), pytest.raises(_Reached):
            await adapter.deploy(vfolder.id, input)

        revision = _created_action(deployment).creator.model_revision
        assert revision is not None
        assert revision.mounts.model_mount_destination is None


class TestModelCardDeploy:
    async def test_model_mount_destination_is_left_unset(
        self, user: UserData, deployment: MagicMock
    ) -> None:
        adapter = ModelCardAdapter(MagicMock(), deployment, MagicMock())
        model_card = MagicMock(vfolder_id=VFolderUUID(uuid4()), domain="default")
        model_card.name = "card"
        adapter._get_model_card_data = AsyncMock(return_value=model_card)  # type: ignore[method-assign]
        input = DeployModelCardInput(
            project_id=uuid4(),
            revision_preset_id=DeploymentPresetID(uuid4()),
            resource_group="default",
        )

        with with_user_context(user), pytest.raises(_Reached):
            await adapter.deploy(uuid4(), input)

        revision = _created_action(deployment).creator.model_revision
        assert revision is not None
        assert revision.mounts.model_mount_destination is None
