from __future__ import annotations

import uuid
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.endpoint.types import EndpointLifecycle
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.manager.data.vfolder.types import VFolderMountAvailability
from ai.backend.manager.sokovan.deployment.deployment_controller import (
    DeploymentController,
    DeploymentControllerArgs,
)
from ai.backend.manager.sokovan.deployment.exceptions import InvalidEndpointState

_DEPLOYMENT_ID = DeploymentID(uuid.uuid4())
_REVISION_ID = DeploymentRevisionID(uuid.uuid4())


class TestActivateRevisionLifecycle:
    @pytest.fixture
    def deployment_repository(self, lifecycle: EndpointLifecycle) -> MagicMock:
        """Holds a deployment in ``lifecycle`` with a revision that can be activated."""
        repository = MagicMock()
        repository.get_revision = AsyncMock(
            return_value=MagicMock(
                model_mount_config=MagicMock(vfolder_id=VFolderUUID(uuid.uuid4()), extra_mounts=[])
            )
        )
        repository.vfolder_mount_availability = AsyncMock(
            return_value=VFolderMountAvailability(
                missing=frozenset(), trashed=frozenset(), deleted=frozenset(), not_ready=frozenset()
            )
        )
        repository.get_endpoint_info = AsyncMock(
            return_value=MagicMock(
                state=MagicMock(lifecycle=lifecycle),
                current_revision_id=DeploymentRevisionID(uuid.uuid4()),
            )
        )
        repository.activate_revision = AsyncMock(return_value=(None, True))
        repository.get_deployment_policy = AsyncMock(return_value=MagicMock())
        return repository

    @pytest.fixture
    def deployment_controller(self, deployment_repository: MagicMock) -> DeploymentController:
        return DeploymentController(
            DeploymentControllerArgs(
                scheduling_controller=MagicMock(),
                deployment_repository=deployment_repository,
                config_provider=MagicMock(),
                storage_manager=MagicMock(),
                event_producer=MagicMock(),
                valkey_schedule=MagicMock(mark_deployment_needed=AsyncMock()),
                revision_draft_reader=MagicMock(),
                deployment_revision_preset_repository=MagicMock(),
            )
        )

    @pytest.mark.parametrize(
        "lifecycle", [EndpointLifecycle.DESTROYING, EndpointLifecycle.DESTROYED]
    )
    async def test_refuses_a_deleted_deployment(
        self,
        deployment_controller: DeploymentController,
        deployment_repository: MagicMock,
    ) -> None:
        with pytest.raises(InvalidEndpointState):
            await deployment_controller.activate_revision(_DEPLOYMENT_ID, _REVISION_ID)

        deployment_repository.activate_revision.assert_not_awaited()
