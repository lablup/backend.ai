from __future__ import annotations

from collections.abc import Mapping
from datetime import UTC, datetime
from typing import Any, override
from unittest.mock import MagicMock
from uuid import uuid4

import aiohttp
import pytest
from yarl import URL

from ai.backend.client.v2.auth import AuthStrategy
from ai.backend.client.v2.base_client import BackendAIAuthClient
from ai.backend.client.v2.config import ClientConfig
from ai.backend.client.v2.domains_v2.entity_share import V2EntityShareClient
from ai.backend.common.data.entity.entity_share import EntityShareID
from ai.backend.common.data.entity.vfolder import VFolderEntityType
from ai.backend.common.dto.manager.v2.entity_share.request import (
    CreateEntityShareInput,
    EntityShareRecipientInput,
)
from ai.backend.common.dto.manager.v2.entity_share.response import (
    EntityShareNode,
    EntitySharePayload,
)
from ai.backend.common.dto.manager.v2.entity_share.types import EntityShareStatusDTO

_NOW = datetime(2026, 12, 1, tzinfo=UTC)


class FakeAuth(AuthStrategy):
    @override
    def sign(
        self,
        method: str,
        version: str,
        endpoint: URL,
        date: datetime,
        rel_url: str,
        content_type: str,
    ) -> Mapping[str, str]:
        return {"Authorization": "Fake fake-key:fake-sig"}


class _FakeResponse:
    def __init__(self, payload: dict[str, Any]) -> None:
        self.status = 200
        self.reason = "OK"
        self._payload = payload

    async def json(self) -> dict[str, Any]:
        return self._payload

    async def __aenter__(self) -> _FakeResponse:
        return self

    async def __aexit__(self, *args: object) -> bool:
        return False


class TestCreate:
    @pytest.fixture
    def create_input(self) -> CreateEntityShareInput:
        return CreateEntityShareInput(
            target_entity_type=VFolderEntityType(),
            target_entity_id=uuid4(),
            recipient=EntityShareRecipientInput(user_id=uuid4()),
        )

    @pytest.fixture
    def captured_session(self, create_input: CreateEntityShareInput) -> aiohttp.ClientSession:
        payload = EntitySharePayload(
            share=EntityShareNode(
                id=EntityShareID(uuid4()),
                entity_id=uuid4(),
                target_entity_type=create_input.target_entity_type,
                target_entity_id=create_input.target_entity_id,
                permissions=[],
                status=EntityShareStatusDTO.PENDING,
                created_at=_NOW,
                updated_at=_NOW,
            )
        )
        session = MagicMock(spec=aiohttp.ClientSession)
        session.request = MagicMock(return_value=_FakeResponse(payload.model_dump(mode="json")))
        return session

    @pytest.fixture
    def entity_share_client(self, captured_session: aiohttp.ClientSession) -> V2EntityShareClient:
        config = ClientConfig(endpoint=URL("http://localhost:8090"))
        return V2EntityShareClient(BackendAIAuthClient(config, FakeAuth(), captured_session))

    async def test_posts_to_the_path_the_manager_registers(
        self,
        entity_share_client: V2EntityShareClient,
        captured_session: aiohttp.ClientSession,
        create_input: CreateEntityShareInput,
    ) -> None:
        await entity_share_client.create(create_input)

        method, url = captured_session.request.call_args.args
        assert method == "POST"
        assert URL(str(url)).path == "/v2/entity-shares"
