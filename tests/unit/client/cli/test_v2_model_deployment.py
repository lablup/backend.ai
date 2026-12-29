from __future__ import annotations

import json
from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest
from click.testing import CliRunner

from ai.backend.client.cli.v2 import helpers
from ai.backend.client.cli.v2.model_deployment.commands import model_deployment
from ai.backend.client.exceptions import BackendAPIError

_ID = str(uuid4())
_PROJECT_ID = str(uuid4())
_VFOLDER_ID = str(uuid4())
_AGENT_ID = str(uuid4())
_RECIPE_ID = str(uuid4())


@pytest.fixture
def registry(monkeypatch: pytest.MonkeyPatch) -> MagicMock:
    mock = MagicMock()
    mock.close = AsyncMock()
    for name in ("create", "get", "update", "terminate", "purge"):
        setattr(mock.model_deployment, name, AsyncMock(return_value={}))
    monkeypatch.setattr(helpers, "load_v2_config", MagicMock())
    monkeypatch.setattr(helpers, "create_v2_registry", AsyncMock(return_value=mock))
    return mock


@pytest.mark.parametrize(
    ("args", "expected"),
    [
        (
            [
                "create",
                "--project-id",
                _PROJECT_ID,
                "--name",
                "m",
                "--initial-revision",
                json.dumps({"model_mount_config": {"vfolder_id": _VFOLDER_ID}}),
                "--agent-id",
                _AGENT_ID,
                "--no-open-to-public",
                "--replica-count",
                "0",
                "--strategy-settings",
                '{"max_surge": 1}',
                "--tag",
                "a",
            ],
            {
                "project_id": _PROJECT_ID,
                "name": "m",
                "initial_revision": {"model_mount_config": {"vfolder_id": _VFOLDER_ID}},
                "agent_ids": [_AGENT_ID],
                "open_to_public": False,
                "replica_count": 0,
                "strategy_settings": {"max_surge": 1},
                "tags": ["a"],
            },
        ),
        (
            [
                "create",
                "--project-id",
                _PROJECT_ID,
                "--name",
                "m",
                "--recipe",
                json.dumps({"recipe_id": _RECIPE_ID}),
            ],
            {"project_id": _PROJECT_ID, "name": "m", "recipe": {"recipe_id": _RECIPE_ID}},
        ),
        (
            ["update", _ID, "--name", "n", "--revision-history-limit", "3"],
            {"name": "n", "revision_history_limit": 3},
        ),
        (["terminate", _ID, "--force"], {"force": True}),
        (["terminate", _ID], {}),
    ],
    ids=["create", "create-from-recipe", "update", "force-terminate", "terminate"],
)
def test_options_become_the_request_body(
    registry: MagicMock, args: list[str], expected: dict[str, Any]
) -> None:
    result = CliRunner().invoke(model_deployment, args)

    assert result.exit_code == 0, result.output
    body = getattr(registry.model_deployment, args[0]).call_args.args[-1]
    assert body.model_dump(mode="json", exclude_none=True, exclude_unset=True) == expected


@pytest.mark.parametrize("command", ["get", "purge"])
def test_passes_the_id(registry: MagicMock, command: str) -> None:
    result = CliRunner().invoke(model_deployment, [command, _ID])

    assert result.exit_code == 0, result.output
    getattr(registry.model_deployment, command).assert_awaited_once_with(UUID(_ID))


@pytest.mark.parametrize(
    "args",
    [
        ["create", "--project-id", _PROJECT_ID, "--name", "m"],
        ["get", _ID],
        ["update", _ID, "--name", "n"],
        ["terminate", _ID],
        ["purge", _ID],
    ],
    ids=["create", "get", "update", "terminate", "purge"],
)
def test_shows_a_server_error_and_fails(registry: MagicMock, args: list[str]) -> None:
    getattr(registry.model_deployment, args[0]).side_effect = BackendAPIError(
        404, "Not Found", {"title": "Not Found", "msg": "no such model deployment"}
    )

    result = CliRunner().invoke(model_deployment, args)

    assert result.exit_code == 1
    assert "Error (404): Not Found: no such model deployment" in result.output


def test_joins_a_title_that_ends_with_a_period(registry: MagicMock) -> None:
    registry.model_deployment.get.side_effect = BackendAPIError(
        400,
        "Bad Request",
        {"title": "Missing or invalid API parameters.", "msg": "limit must be positive"},
    )

    result = CliRunner().invoke(model_deployment, ["get", _ID])

    assert result.exit_code == 1
    assert (
        result.output == "Error (400): Missing or invalid API parameters: limit must be positive\n"
    )


def test_shows_the_title_of_an_error_without_a_reason(registry: MagicMock) -> None:
    registry.model_deployment.get.side_effect = BackendAPIError(
        500, "Internal Server Error", {"title": "Internal Server Error"}
    )

    result = CliRunner().invoke(model_deployment, ["get", _ID])

    assert result.exit_code == 1
    assert result.output == "Error (500): Internal Server Error\n"
