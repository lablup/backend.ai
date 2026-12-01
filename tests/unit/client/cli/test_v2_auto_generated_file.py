from __future__ import annotations

from uuid import uuid4

import pytest
from click.testing import CliRunner

from ai.backend.client.cli.v2.auto_generated_file.commands import create


class TestCreate:
    @pytest.fixture
    def scope_args(self) -> list[str]:
        return ["--scope-type", "user", "--scope-id", str(uuid4())]

    @pytest.mark.parametrize(
        ("path", "permission", "data", "option", "message"),
        [
            ("/etc/passwd", "644", "x", "--path", "dotfile path must stay under /home/work."),
            (".bashrc", "999", "x", "--permission", "String should match pattern"),
            ("a" * 513, "644", "x", "--path", "String should have at most 512 characters"),
            (
                ".bashrc",
                "644",
                "x" * 65537,
                "--data",
                "String should have at most 65536 characters",
            ),
        ],
        ids=["path-outside-home", "permission-not-octal", "path-too-long", "data-too-large"],
    )
    def test_reports_an_invalid_input_as_a_usage_error(
        self,
        scope_args: list[str],
        path: str,
        permission: str,
        data: str,
        option: str,
        message: str,
    ) -> None:
        result = CliRunner().invoke(
            create,
            [*scope_args, "--path", path, "--permission", permission, "--data", data],
        )

        assert result.exit_code == 2
        assert f"Invalid value for {option}:" in result.output
        assert message in result.output
