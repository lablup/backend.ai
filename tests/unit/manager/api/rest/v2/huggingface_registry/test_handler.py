from __future__ import annotations

import uuid
from unittest.mock import AsyncMock

import pytest

from ai.backend.common.api_handlers import BodyParam, PathParam
from ai.backend.common.dto.manager.v2.huggingface_registry.request import (
    UpdateHuggingFaceRegistryInput,
)
from ai.backend.manager.api.rest.v2.huggingface_registry.handler import (
    V2HuggingFaceRegistryHandler,
)
from ai.backend.manager.api.rest.v2.path_params import RegistryIdPathParam

_PATH_REGISTRY_ID = uuid.uuid4()
_BODY_REGISTRY_ID = uuid.uuid4()


class TestV2HuggingFaceRegistryHandler:
    @pytest.fixture
    def adapter(self) -> AsyncMock:
        return AsyncMock()

    async def test_the_registry_named_in_the_path_is_updated(self, adapter: AsyncMock) -> None:
        await V2HuggingFaceRegistryHandler(adapter=adapter).update(
            path=PathParam(RegistryIdPathParam).from_path({"registry_id": str(_PATH_REGISTRY_ID)}),
            body=BodyParam(UpdateHuggingFaceRegistryInput).from_body({
                "id": str(_BODY_REGISTRY_ID),
                "name": "renamed",
            }),
        )

        adapter.update.assert_awaited_once_with(
            UpdateHuggingFaceRegistryInput(id=_PATH_REGISTRY_ID, name="renamed")
        )
