"""The SDK requests of the model deployment API follow the v2 OpenAPI schema."""

from __future__ import annotations

from decimal import Decimal
from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest
from yarl import URL

from ai.backend.client.v2.base_client import BackendAIAuthClient
from ai.backend.client.v2.config import ClientConfig
from ai.backend.client.v2.domains_v2.model_deployment import V2ModelDeploymentClient
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.dto.manager.v2.model_deployment.request import (
    CreateModelDeploymentInput,
    InitialModelRevisionInput,
    ModelFolderMountInput,
    ModelResourceSlotInput,
    TerminateModelDeploymentInput,
    UpdateModelDeploymentInput,
)
from ai.backend.common.dto.manager.v2.model_deployment.types import (
    ModelClusterMode,
    ModelFolderMountPermission,
)
from ai.backend.common.exception import BackendAISchemaValidationFailed

from .conftest import MockAuth

_ID = uuid4()
_PROJECT_ID = ProjectID(uuid4())
_VFOLDER_ID = VFolderUUID(uuid4())
_BASE = "https://api.example.com/v2/model-deployments"
_NODE = {"id": str(_ID), "created_at": "2026-01-01T00:00:00Z"}


@pytest.fixture
def session() -> MagicMock:
    response = AsyncMock()
    response.status = 200
    response.json = AsyncMock(return_value=_NODE)
    context = AsyncMock()
    context.__aenter__ = AsyncMock(return_value=response)
    context.__aexit__ = AsyncMock(return_value=False)
    mock = MagicMock()
    mock.request = MagicMock(return_value=context)
    return mock


@pytest.fixture
def client(session: MagicMock) -> V2ModelDeploymentClient:
    config = ClientConfig(endpoint=URL("https://api.example.com"))
    return V2ModelDeploymentClient(BackendAIAuthClient(config, MockAuth(), session))


def _last_request(session: MagicMock) -> tuple[str, str, Any]:
    args, kwargs = session.request.call_args
    return args[0], str(args[1]), kwargs.get("json")


async def test_create(client: V2ModelDeploymentClient, session: MagicMock) -> None:
    revision = InitialModelRevisionInput(
        cluster_mode=ModelClusterMode.SINGLE_NODE,
        resource_slots=[ModelResourceSlotInput(slot_name="cpu", quantity=Decimal("2"))],
        model_mount_config=ModelFolderMountInput(
            vfolder_id=_VFOLDER_ID, permission=ModelFolderMountPermission.READ_ONLY
        ),
    )

    await client.create(
        CreateModelDeploymentInput(project_id=_PROJECT_ID, name="m", initial_revision=revision)
    )

    assert _last_request(session) == (
        "POST",
        _BASE,
        {
            "project_id": str(_PROJECT_ID),
            "name": "m",
            "initial_revision": {
                "cluster_mode": "single_node",
                "resource_slots": [{"slot_name": "cpu", "quantity": "2"}],
                "model_mount_config": {
                    "vfolder_id": str(_VFOLDER_ID),
                    "permission": "read_only",
                },
            },
        },
    )


async def test_get(client: V2ModelDeploymentClient, session: MagicMock) -> None:
    await client.get(_ID)

    assert _last_request(session) == ("GET", f"{_BASE}/{_ID}", None)


async def test_update(client: V2ModelDeploymentClient, session: MagicMock) -> None:
    await client.update(_ID, UpdateModelDeploymentInput(name="n"))

    assert _last_request(session) == ("PATCH", f"{_BASE}/{_ID}", {"name": "n"})


@pytest.mark.parametrize(
    "field",
    [
        "name",
        "revision_history_limit",
        "deploying_timeout_seconds",
        "strategy",
        "strategy_settings",
    ],
)
def test_update_rejects_null(field: str) -> None:
    with pytest.raises(BackendAISchemaValidationFailed):
        UpdateModelDeploymentInput.model_validate({field: None})


async def test_terminate(client: V2ModelDeploymentClient, session: MagicMock) -> None:
    await client.terminate(_ID, TerminateModelDeploymentInput(force=True))

    assert _last_request(session) == ("POST", f"{_BASE}/{_ID}/terminate", {"force": True})


async def test_purge(client: V2ModelDeploymentClient, session: MagicMock) -> None:
    await client.purge(_ID)

    assert _last_request(session) == ("POST", f"{_BASE}/{_ID}/purge", None)
