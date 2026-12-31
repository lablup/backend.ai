"""The size of a scanned HuggingFace model is reported whether or not it has a README."""

from __future__ import annotations

from unittest.mock import AsyncMock, MagicMock, patch

import pytest

from ai.backend.common.data.storage.registries.types import ModelData
from ai.backend.common.events.event_types.artifact.anycast import ModelMetadataFetchDoneEvent
from ai.backend.storage.client.huggingface import HuggingFaceScanner


@pytest.fixture
def scanner() -> HuggingFaceScanner:
    return HuggingFaceScanner(MagicMock())


@pytest.fixture
def model() -> MagicMock:
    model = MagicMock(spec=ModelData, revision="main")
    model.id = "org/model"
    return model


@pytest.mark.parametrize("readme", ["# Model", None])
async def test_size_is_reported(
    scanner: HuggingFaceScanner, model: MagicMock, readme: str | None
) -> None:
    event_producer = AsyncMock()

    with (
        patch.object(scanner, "_calculate_model_size", AsyncMock(return_value=100)),
        patch.object(scanner, "_download_readme", AsyncMock(return_value=readme)),
    ):
        await scanner.download_metadata_batch([model], "huggingface", event_producer)

    event_producer.anycast_event.assert_awaited_once()
    event = event_producer.anycast_event.await_args.args[0]
    assert isinstance(event, ModelMetadataFetchDoneEvent)
    assert event.model.size == 100
    assert event.model.readme_content == readme


async def test_nothing_is_reported_when_both_requests_fail(
    scanner: HuggingFaceScanner, model: MagicMock
) -> None:
    event_producer = AsyncMock()

    with (
        patch.object(scanner, "_calculate_model_size", AsyncMock(return_value=0)),
        patch.object(scanner, "_download_readme", AsyncMock(return_value=None)),
    ):
        await scanner.download_metadata_batch([model], "huggingface", event_producer)

    event_producer.anycast_event.assert_not_awaited()
