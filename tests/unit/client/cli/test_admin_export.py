from __future__ import annotations

from collections.abc import Iterator
from unittest.mock import MagicMock, patch

import click
import pytest
from click.testing import CliRunner

from ai.backend.client.cli.admin.export import (
    export_audit_logs,
    export_projects,
    export_sessions,
    export_users,
)
from ai.backend.client.cli.types import CLIContext
from ai.backend.common.dto.manager.v2.export import OrderDirection


@pytest.fixture
def export_client() -> Iterator[MagicMock]:
    client = MagicMock()
    for method in (
        "stream_users_csv",
        "stream_sessions_csv",
        "stream_projects_csv",
        "stream_audit_logs_csv",
    ):
        getattr(client, method).return_value = iter([b"csv"])
    with patch("ai.backend.client.session.Session") as session_cls:
        session_cls.return_value.__enter__.return_value.Export = client
        yield client


class TestExportOrder:
    @pytest.mark.parametrize(
        ("spec", "direction"),
        [
            ("created_at", OrderDirection.ASC),
            ("created_at:asc", OrderDirection.ASC),
            ("created_at:DESC", OrderDirection.DESC),
        ],
        ids=["omitted", "lowercase", "uppercase"],
    )
    @pytest.mark.parametrize(
        ("command", "method"),
        [
            (export_users, "stream_users_csv"),
            (export_sessions, "stream_sessions_csv"),
            (export_projects, "stream_projects_csv"),
            (export_audit_logs, "stream_audit_logs_csv"),
        ],
        ids=["users", "sessions", "projects", "audit-logs"],
    )
    def test_order_direction_reaches_the_request(
        self,
        export_client: MagicMock,
        command: click.Command,
        method: str,
        spec: str,
        direction: OrderDirection,
    ) -> None:
        result = CliRunner().invoke(command, ["--order", spec], obj=MagicMock(spec=CLIContext))

        assert result.exit_code == 0, result.output
        (order,) = getattr(export_client, method).call_args.kwargs["order"]
        assert order.field.value == "created_at"
        assert order.direction is direction
