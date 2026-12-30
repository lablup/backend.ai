"""The import of a HuggingFace model always reports its completion."""

from __future__ import annotations

from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.storage.registries.types import ModelTarget
from ai.backend.common.events.event_types.artifact.anycast import ModelImportDoneEvent
from ai.backend.storage.client.huggingface import HuggingFaceClient
from ai.backend.storage.config.unified import HuggingfaceConfig
from ai.backend.storage.errors import HuggingFaceAPIError
from ai.backend.storage.services.artifacts.huggingface import (
    HuggingFaceService,
    HuggingFaceServiceArgs,
)


@pytest.fixture
def event_producer() -> MagicMock:
    producer = MagicMock()
    producer.anycast_event = AsyncMock()
    return producer


@pytest.fixture
def service(event_producer: MagicMock) -> HuggingFaceService:
    return HuggingFaceService(
        HuggingFaceServiceArgs(
            registry_configs={
                "hf": HuggingfaceConfig.model_validate({"endpoint": "http://mirror", "token": None})
            },
            background_task_manager=MagicMock(),
            storage_pool=MagicMock(),
            event_producer=event_producer,
            artifact_verifier_ctx=MagicMock(),
            redis_client=MagicMock(),
        )
    )


@pytest.mark.parametrize(
    ("commit_hash", "expected_digest"),
    [("abc123", "abc123"), (HuggingFaceAPIError("503"), None)],
    ids=["hash-fetched", "hash-fetch-failed"],
)
async def test_stored_model_is_reported_as_imported(
    service: HuggingFaceService,
    event_producer: MagicMock,
    monkeypatch: pytest.MonkeyPatch,
    commit_hash: str | Exception,
    expected_digest: str | None,
) -> None:
    monkeypatch.setattr(
        HuggingFaceClient, "get_model_commit_hash", AsyncMock(side_effect=[commit_hash])
    )

    await service.import_model(
        registry_name="hf",
        model=ModelTarget(model_id="org/m", revision="main"),
        storage_step_mappings={},
        pipeline=MagicMock(execute=AsyncMock()),
    )

    event_producer.anycast_event.assert_awaited_once()
    event = event_producer.anycast_event.await_args.args[0]
    assert isinstance(event, ModelImportDoneEvent)
    assert event.success is True
    assert event.digest == expected_digest


async def test_failed_import_is_reported_as_failed(
    service: HuggingFaceService, event_producer: MagicMock
) -> None:
    with pytest.raises(HuggingFaceAPIError):
        await service.import_model(
            registry_name="hf",
            model=ModelTarget(model_id="org/m", revision="main"),
            storage_step_mappings={},
            pipeline=MagicMock(execute=AsyncMock(side_effect=RuntimeError("disk full"))),
        )

    event_producer.anycast_event.assert_awaited_once()
    assert event_producer.anycast_event.await_args.args[0].success is False
