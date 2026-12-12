from __future__ import annotations

import json
from uuid import uuid4

import pytest
from click.testing import CliRunner

from ai.backend.client.cli.v2.admin.container_registry import create, update


class TestCreate:
    @pytest.mark.parametrize(
        ("body", "message"),
        [
            (
                {"url": "ftp://registry.example.com", "registry_name": "r", "type": "docker"},
                "Invalid URL format: ftp://registry.example.com",
            ),
            (
                {"url": "https://registry.example.com", "type": "docker"},
                "registry_name: Field required",
            ),
        ],
        ids=["non-http-url", "missing-registry-name"],
    )
    def test_reports_an_invalid_body_as_a_usage_error(
        self, body: dict[str, str], message: str
    ) -> None:
        result = CliRunner().invoke(create, [json.dumps(body)])

        assert result.exit_code == 2
        assert "Invalid value for BODY:" in result.output
        assert message in result.output


class TestUpdate:
    @pytest.mark.parametrize(
        ("body", "message"),
        [
            ({"id": str(uuid4()), "url": "not a url"}, "Invalid URL format: not a url"),
            ({"url": "https://registry.example.com"}, "id: Field required"),
        ],
        ids=["url-with-whitespace", "missing-id"],
    )
    def test_reports_an_invalid_body_as_a_usage_error(
        self, body: dict[str, str], message: str
    ) -> None:
        result = CliRunner().invoke(update, [json.dumps(body)])

        assert result.exit_code == 2
        assert "Invalid value for BODY:" in result.output
        assert message in result.output
