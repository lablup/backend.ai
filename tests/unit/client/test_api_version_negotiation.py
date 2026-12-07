from __future__ import annotations

import re
from dataclasses import dataclass
from typing import Final
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.client.config import API_VERSION, APIConfig
from ai.backend.client.session import AsyncSession

_SERVER_API_VERSION: Final = (8, "20240915")
_ACCESS_KEY: Final = "AKIAIOSFODNN7EXAMPLE"
_SECRET_KEY: Final = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
_CREDENTIAL_PATTERN: Final = re.compile(r"credential=([^:]+):")


@dataclass(frozen=True)
class _VersionProbeCase:
    access_key: str
    expected_api_version: tuple[int, str]
    expected_probe_credentials: list[str | None]


@dataclass(frozen=True)
class _ClientAgainstManagerAnsweringVersions:
    config: APIConfig
    http_session: MagicMock


class TestAPIVersionNegotiation:
    @pytest.fixture
    def client_against_manager_answering_versions(
        self, case: _VersionProbeCase
    ) -> _ClientAgainstManagerAnsweringVersions:
        versions_response = MagicMock(status=200)
        versions_response.json = AsyncMock(
            return_value={
                "version": f"v{_SERVER_API_VERSION[0]}.{_SERVER_API_VERSION[1]}",
                "manager": "26.4.0",
            }
        )
        http_session = MagicMock(_base_url=None)
        http_session.request.return_value.__aenter__.return_value = versions_response
        return _ClientAgainstManagerAnsweringVersions(
            config=APIConfig(
                endpoint="http://127.0.0.1:8081",
                access_key=case.access_key,
                secret_key=_SECRET_KEY,
            ),
            http_session=http_session,
        )

    @pytest.mark.parametrize(
        "case",
        [
            _VersionProbeCase(
                access_key=_ACCESS_KEY,
                expected_api_version=_SERVER_API_VERSION,
                expected_probe_credentials=[_ACCESS_KEY],
            ),
            _VersionProbeCase(
                access_key="",
                expected_api_version=API_VERSION,
                expected_probe_credentials=[],
            ),
        ],
        ids=lambda case: case.access_key or "anonymous",
    )
    async def test_open_negotiates_api_version_with_signed_probe(
        self,
        case: _VersionProbeCase,
        client_against_manager_answering_versions: _ClientAgainstManagerAnsweringVersions,
    ) -> None:
        async with AsyncSession(
            config=client_against_manager_answering_versions.config,
            aiohttp_session=client_against_manager_answering_versions.http_session,
        ) as session:
            assert session.api_version == case.expected_api_version
        probe_credentials = [
            credential.group(1) if credential else None
            for credential in (
                _CREDENTIAL_PATTERN.search(call.kwargs["headers"].get("Authorization", ""))
                for call in client_against_manager_answering_versions.http_session.request.call_args_list
            )
        ]
        assert probe_credentials == case.expected_probe_credentials
