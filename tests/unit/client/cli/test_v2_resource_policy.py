from __future__ import annotations

from collections.abc import Iterator
from unittest.mock import AsyncMock, MagicMock, patch

import pytest
from click.testing import CliRunner

from ai.backend.client.cli.v2.admin.resource_policy import (
    project_create,
    project_update,
    user_create,
    user_update,
)
from ai.backend.common.api_handlers import SENTINEL
from ai.backend.common.dto.manager.v2.common import BinarySizeInput

_MODULE = "ai.backend.client.cli.v2.admin.resource_policy"
_USER_CREATE_ARGS = [
    "--name",
    "p",
    "--max-vfolder-count",
    "1",
    "--max-session-count-per-model-session",
    "1",
    "--max-customized-image-count",
    "1",
]


@pytest.fixture
def resource_policy_client() -> Iterator[MagicMock]:
    client = MagicMock()
    for method in (
        "admin_create_user_resource_policy",
        "admin_update_user_resource_policy",
        "admin_create_project_resource_policy",
        "admin_update_project_resource_policy",
    ):
        setattr(client, method, AsyncMock(return_value=MagicMock()))
    registry = MagicMock(resource_policy=client, close=AsyncMock())
    with (
        patch(f"{_MODULE}.load_v2_config"),
        patch(f"{_MODULE}.create_v2_registry", AsyncMock(return_value=registry)),
        patch(f"{_MODULE}.print_result"),
    ):
        yield client


class TestUserResourcePolicy:
    @pytest.mark.parametrize(
        ("size", "expr"),
        [("0", "0"), ("10g", "10737418240"), ("1073741824", "1073741824")],
        ids=["zero", "unit", "bytes"],
    )
    def test_create_sends_the_quota_scope_size_in_bytes(
        self, resource_policy_client: MagicMock, size: str, expr: str
    ) -> None:
        result = CliRunner().invoke(
            user_create, [*_USER_CREATE_ARGS, "--max-quota-scope-size", size]
        )

        assert result.exit_code == 0, result.output
        dto = resource_policy_client.admin_create_user_resource_policy.await_args.args[0]
        assert dto.max_quota_scope_size == BinarySizeInput(expr=expr)

    def test_create_reports_a_size_it_cannot_read_as_a_usage_error(
        self, resource_policy_client: MagicMock
    ) -> None:
        result = CliRunner().invoke(
            user_create, [*_USER_CREATE_ARGS, "--max-quota-scope-size", "abc"]
        )

        assert result.exit_code == 2
        assert "Invalid value for '--max-quota-scope-size'" in result.output
        resource_policy_client.admin_create_user_resource_policy.assert_not_awaited()

    def test_update_sends_the_quota_scope_size_in_bytes(
        self, resource_policy_client: MagicMock
    ) -> None:
        result = CliRunner().invoke(user_update, ["p", "--max-quota-scope-size", "10g"])

        assert result.exit_code == 0, result.output
        _, dto = resource_policy_client.admin_update_user_resource_policy.await_args.args
        assert dto.max_quota_scope_size == BinarySizeInput(expr="10737418240")

    def test_update_without_the_option_leaves_the_quota_scope_size_unset(
        self, resource_policy_client: MagicMock
    ) -> None:
        result = CliRunner().invoke(user_update, ["p", "--max-vfolder-count", "2"])

        assert result.exit_code == 0, result.output
        _, dto = resource_policy_client.admin_update_user_resource_policy.await_args.args
        assert dto.max_quota_scope_size is SENTINEL


class TestProjectResourcePolicy:
    def test_create_sends_the_quota_scope_size_in_bytes(
        self, resource_policy_client: MagicMock
    ) -> None:
        result = CliRunner().invoke(
            project_create,
            [
                "--name",
                "p",
                "--max-vfolder-count",
                "1",
                "--max-network-count",
                "1",
                "--max-quota-scope-size",
                "512m",
            ],
        )

        assert result.exit_code == 0, result.output
        dto = resource_policy_client.admin_create_project_resource_policy.await_args.args[0]
        assert dto.max_quota_scope_size == BinarySizeInput(expr="536870912")

    def test_update_sends_the_quota_scope_size_in_bytes(
        self, resource_policy_client: MagicMock
    ) -> None:
        result = CliRunner().invoke(project_update, ["p", "--max-quota-scope-size", "1g"])

        assert result.exit_code == 0, result.output
        _, dto = resource_policy_client.admin_update_project_resource_policy.await_args.args
        assert dto.max_quota_scope_size == BinarySizeInput(expr="1073741824")
