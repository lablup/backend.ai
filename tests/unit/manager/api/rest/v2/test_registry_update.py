from __future__ import annotations

import uuid
from dataclasses import dataclass
from unittest.mock import AsyncMock

import pytest

from ai.backend.common.api_handlers import BodyParam, PathParam
from ai.backend.common.dto.manager.v2.huggingface_registry.request import (
    UpdateHuggingFaceRegistryInput,
)
from ai.backend.common.dto.manager.v2.reservoir_registry.request import (
    UpdateReservoirRegistryInput,
)
from ai.backend.manager.api.rest.v2.huggingface_registry.handler import (
    V2HuggingFaceRegistryHandler,
)
from ai.backend.manager.api.rest.v2.path_params import RegistryIdPathParam
from ai.backend.manager.api.rest.v2.reservoir_registry.handler import V2ReservoirRegistryHandler

_PATH_REGISTRY_ID = uuid.uuid4()
_BODY_REGISTRY_ID = uuid.uuid4()


@dataclass(frozen=True)
class _RegistryUpdateCase:
    registry_type: str
    handler_type: type[V2HuggingFaceRegistryHandler | V2ReservoirRegistryHandler]
    input_type: type[UpdateHuggingFaceRegistryInput | UpdateReservoirRegistryInput]


@pytest.fixture
def adapter() -> AsyncMock:
    return AsyncMock()


@pytest.mark.parametrize(
    "case",
    [
        _RegistryUpdateCase(
            registry_type="huggingface",
            handler_type=V2HuggingFaceRegistryHandler,
            input_type=UpdateHuggingFaceRegistryInput,
        ),
        _RegistryUpdateCase(
            registry_type="reservoir",
            handler_type=V2ReservoirRegistryHandler,
            input_type=UpdateReservoirRegistryInput,
        ),
    ],
    ids=lambda case: case.registry_type,
)
async def test_the_registry_named_in_the_path_is_updated(
    case: _RegistryUpdateCase, adapter: AsyncMock
) -> None:
    await case.handler_type(adapter=adapter).update(
        path=PathParam(RegistryIdPathParam).from_path({"registry_id": str(_PATH_REGISTRY_ID)}),
        body=BodyParam(case.input_type).from_body({
            "id": str(_BODY_REGISTRY_ID),
            "name": "renamed",
        }),
    )

    adapter.update.assert_awaited_once_with(case.input_type(id=_PATH_REGISTRY_ID, name="renamed"))
