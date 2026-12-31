from __future__ import annotations

import uuid
from collections.abc import Awaitable, Callable, Mapping
from pathlib import Path
from typing import Any, override
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.artifact_storage import AbstractStorage
from ai.backend.common.data.artifact.types import ArtifactRegistryType, VerifierResult
from ai.backend.common.data.storage.registries.types import ModelTarget
from ai.backend.common.data.storage.types import ArtifactStorageImportStep
from ai.backend.common.events.event_types.artifact.anycast import ModelImportDoneEvent
from ai.backend.storage.config.unified import HuggingfaceConfig, VFSStorageConfig
from ai.backend.storage.context_types import ArtifactVerifierContext
from ai.backend.storage.data.storage.types import ImportStepContext, StorageTarget
from ai.backend.storage.errors import ArtifactVerificationFailedError, HuggingFaceAPIError
from ai.backend.storage.plugin import AbstractArtifactVerifierPlugin, VerifierPluginResult
from ai.backend.storage.services.artifacts.huggingface import (
    HuggingFaceService,
    HuggingFaceServiceArgs,
    HuggingFaceVerifyStep,
)
from ai.backend.storage.services.artifacts.reservoir import (
    ReservoirService,
    ReservoirServiceArgs,
    ReservoirVerifyStep,
)
from ai.backend.storage.services.artifacts.storage_transfer import StorageTransferManager
from ai.backend.storage.services.artifacts.types import (
    DownloadStepResult,
    ImportPipeline,
    ImportStep,
)
from ai.backend.storage.storages.storage_pool import StoragePool
from ai.backend.storage.storages.vfs_storage import VFSStorage

MODEL = ModelTarget(model_id="org/model", revision="main")
STORAGES = {
    ArtifactStorageImportStep.DOWNLOAD: "download",
    ArtifactStorageImportStep.VERIFY: "verify",
}

type ImportModel = Callable[[], Awaitable[None]]


class _Verifier(AbstractArtifactVerifierPlugin):
    @override
    async def init(self, context: Any = None) -> None:
        pass

    @override
    async def cleanup(self) -> None:
        pass

    @override
    async def update_plugin_config(self, plugin_config: Mapping[str, Any]) -> None:
        pass

    @override
    async def verify(self, artifact_path: Path, context: ImportStepContext) -> VerifierPluginResult:
        content = (artifact_path / "model.bin").read_text()
        if content == "unreadable":
            raise RuntimeError("scanner is not available")
        return VerifierPluginResult(
            infected_count=int(content == "infected"), scanned_count=1, metadata={}
        )


class _DownloadStep(ImportStep[None]):
    def __init__(self, base_path: Path, content: str | None) -> None:
        self._base_path = base_path
        self._content = content

    @property
    @override
    def step_type(self) -> ArtifactStorageImportStep:
        return ArtifactStorageImportStep.DOWNLOAD

    @property
    @override
    def registry_type(self) -> ArtifactRegistryType:
        return ArtifactRegistryType.HUGGINGFACE

    @override
    def stage_storage(self, context: ImportStepContext) -> AbstractStorage:
        return context.storage_pool.get_storage("download")

    @override
    async def execute(self, context: ImportStepContext, input_data: None) -> DownloadStepResult:
        if self._content is None:
            raise RuntimeError("connection reset")
        directory = self._base_path / "org/model/main"
        directory.mkdir(parents=True)
        (directory / "model.bin").write_text(self._content)
        return DownloadStepResult([], "download", len(self._content))


class TestVerificationResultOfFailedImport:
    @pytest.fixture
    def storage_pool(self, tmp_path: Path) -> StoragePool:
        return StoragePool({
            name: VFSStorage(
                name,
                VFSStorageConfig(
                    base_path=tmp_path / name,
                    subpath=None,
                    temporary=False,
                    upload_chunk_size=65536,
                    download_chunk_size=65536,
                    max_file_size=None,
                ),
            )
            for name in STORAGES.values()
        })

    @pytest.fixture
    def verifier_context(self) -> ArtifactVerifierContext:
        context = ArtifactVerifierContext()
        context.load_verifiers({"scanner": _Verifier({}, {})})
        return context

    @pytest.fixture
    def event_producer(self) -> MagicMock:
        return MagicMock(anycast_event=AsyncMock())

    @pytest.fixture
    def content(self, request: pytest.FixtureRequest) -> str | None:
        """Content of the downloaded file. The download fails when it is None."""
        content: str | None = request.param
        return content

    @pytest.fixture(params=[ArtifactRegistryType.HUGGINGFACE, ArtifactRegistryType.RESERVOIR])
    def import_model(
        self,
        request: pytest.FixtureRequest,
        storage_pool: StoragePool,
        verifier_context: ArtifactVerifierContext,
        event_producer: MagicMock,
        tmp_path: Path,
        content: str | None,
    ) -> ImportModel:
        download_step = _DownloadStep(tmp_path / "download", content)
        transfer_manager = StorageTransferManager(storage_pool)
        mappings = {step: StorageTarget.from_storage_name(name) for step, name in STORAGES.items()}
        if request.param is ArtifactRegistryType.HUGGINGFACE:
            huggingface = HuggingFaceService(
                HuggingFaceServiceArgs(
                    registry_configs={
                        "registry": HuggingfaceConfig(
                            endpoint="https://huggingface.co",
                            token=None,
                            download_chunk_size=8192,
                        )
                    },
                    background_task_manager=MagicMock(),
                    storage_pool=storage_pool,
                    event_producer=event_producer,
                    artifact_verifier_ctx=verifier_context,
                    redis_client=MagicMock(),
                )
            )
            verify_step = HuggingFaceVerifyStep(verifier_context, transfer_manager, event_producer)
            return lambda: huggingface.import_model(
                registry_name="registry",
                model=MODEL,
                storage_step_mappings=mappings,
                pipeline=ImportPipeline([download_step, verify_step]),
            )
        reservoir = ReservoirService(
            ReservoirServiceArgs(
                background_task_manager=MagicMock(),
                event_producer=event_producer,
                storage_pool=storage_pool,
                reservoir_registry_configs={},
                artifact_verifier_ctx=verifier_context,
                manager_client_pool=MagicMock(),
                redis_client=MagicMock(),
            )
        )
        return lambda: reservoir.import_model(
            registry_name="registry",
            model=MODEL,
            reporter=MagicMock(),
            storage_step_mappings=mappings,
            pipeline=ImportPipeline([
                download_step,
                ReservoirVerifyStep(verifier_context, transfer_manager, event_producer),
            ]),
            artifact_revision_id=uuid.uuid4(),
        )

    def _import_done_event(self, event_producer: MagicMock) -> ModelImportDoneEvent:
        [event] = [
            call.args[0]
            for call in event_producer.anycast_event.await_args_list
            if isinstance(call.args[0], ModelImportDoneEvent)
        ]
        return event

    @pytest.mark.parametrize(
        ("content", "infected_count", "error"),
        [("infected", 1, None), ("unreadable", 0, "scanner is not available")],
        ids=["infected file", "verifier error"],
        indirect=["content"],
    )
    async def test_event_has_the_result_that_failed_the_import(
        self,
        import_model: ImportModel,
        event_producer: MagicMock,
        infected_count: int,
        error: str | None,
    ) -> None:
        with pytest.raises((ArtifactVerificationFailedError, HuggingFaceAPIError)):
            await import_model()

        event = self._import_done_event(event_producer)
        assert event.success is False
        assert event.verification_result is not None
        result: VerifierResult = event.verification_result.verifiers["scanner"]
        assert (result.success, result.infected_count, result.error) == (
            False,
            infected_count,
            error,
        )

    @pytest.mark.parametrize("content", [None], ids=["download error"], indirect=True)
    async def test_event_has_no_result_when_the_download_fails(
        self, import_model: ImportModel, event_producer: MagicMock
    ) -> None:
        with pytest.raises((RuntimeError, HuggingFaceAPIError)):
            await import_model()

        event = self._import_done_event(event_producer)
        assert event.success is False
        assert event.verification_result is None
