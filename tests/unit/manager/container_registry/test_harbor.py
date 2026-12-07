"""Tests for removing an image from a Harbor v2 registry."""

from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from dataclasses import dataclass
from unittest.mock import MagicMock, patch

import pytest
import yarl

from ai.backend.common.docker import ImageRef
from ai.backend.manager.container_registry.harbor import HarborRegistry_v2


@dataclass(frozen=True)
class _NestedRepositoryUntag:
    registry: HarborRegistry_v2
    image: ImageRef
    client_session: MagicMock


class TestHarborRegistryV2Untag:
    @pytest.fixture
    def nested_repository_untag(self) -> _NestedRepositoryUntag:
        delete_response = MagicMock(status=200)
        client_session = MagicMock()
        client_session.delete.return_value.__aenter__.return_value = delete_response
        return _NestedRepositoryUntag(
            registry=HarborRegistry_v2(
                MagicMock(),
                "harbor.example.com",
                MagicMock(url="https://harbor.example.com", username=None, password=None),
            ),
            image=ImageRef(
                name="ngc/pytorch",
                project="stable",
                tag="24.07-py3",
                registry="harbor.example.com",
                architecture="x86_64",
                is_local=False,
            ),
            client_session=client_session,
        )

    async def test_a_nested_repository_is_addressed_as_one_path_segment(
        self, nested_repository_untag: _NestedRepositoryUntag
    ) -> None:
        @asynccontextmanager
        async def mocked_client_session() -> AsyncGenerator[tuple[yarl.URL, MagicMock]]:
            yield (
                nested_repository_untag.registry.registry_url,
                nested_repository_untag.client_session,
            )

        with patch.object(
            nested_repository_untag.registry, "prepare_client_session", mocked_client_session
        ):
            await nested_repository_untag.registry.untag(nested_repository_untag.image)

        (artifact_url,) = nested_repository_untag.client_session.delete.call_args.args
        assert artifact_url.raw_path == (
            "/api/v2.0/projects/stable/repositories/ngc%252Fpytorch/artifacts/24.07-py3"
        )
