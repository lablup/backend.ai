from __future__ import annotations

from collections.abc import Mapping
from pathlib import Path, PurePosixPath
from typing import Any, override
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.data.storage.registries.types import ModelTarget
from ai.backend.common.data.storage.types import ArtifactStorageImportStep
from ai.backend.storage.context_types import ArtifactVerifierContext
from ai.backend.storage.data.storage.types import ImportStepContext, StorageTarget
from ai.backend.storage.errors import ArtifactVerificationFailedError
from ai.backend.storage.plugin import AbstractArtifactVerifierPlugin, VerifierPluginResult
from ai.backend.storage.services.artifacts.huggingface import HuggingFaceVerifyStep
from ai.backend.storage.services.artifacts.storage_transfer import StorageTransferManager
from ai.backend.storage.services.artifacts.types import DownloadStepResult
from ai.backend.storage.storages.storage_pool import StoragePool
from ai.backend.storage.storages.vfolder_storage import VFolderStorage

INFECTED = "infected"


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
        files = [path for path in artifact_path.rglob("*") if path.is_file()]
        return VerifierPluginResult(
            infected_count=sum(path.read_text() == INFECTED for path in files),
            scanned_count=len(files),
            metadata={},
        )


class TestVerifyStep:
    @pytest.fixture
    def storage_pool(self) -> StoragePool:
        return StoragePool()

    @pytest.fixture
    def verify_step(self, storage_pool: StoragePool) -> HuggingFaceVerifyStep:
        verifier_context = ArtifactVerifierContext()
        verifier_context.load_verifiers({"verifier": _Verifier({}, {})})
        return HuggingFaceVerifyStep(
            verifier_context,
            StorageTransferManager(storage_pool),
            MagicMock(anycast_event=AsyncMock()),
        )

    @pytest.mark.parametrize(
        ("storage_prefix", "stored_at"),
        [("/", "model.bin"), (None, "org/model/main/model.bin")],
        ids=["vfolder root", "model directory"],
    )
    async def test_verifies_where_the_files_are_stored(
        self,
        verify_step: HuggingFaceVerifyStep,
        storage_pool: StoragePool,
        tmp_path: Path,
        storage_prefix: str | None,
        stored_at: str,
    ) -> None:
        file = tmp_path / stored_at
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(INFECTED)
        volume = MagicMock()
        volume.sanitize_vfpath = lambda _vfolder_id, relpath: tmp_path / PurePosixPath(relpath)
        target = StorageTarget.from_storage(VFolderStorage("vfolder", volume, MagicMock()))
        context = ImportStepContext(
            model=ModelTarget(model_id="org/model", revision="main"),
            registry_name="huggingface",
            storage_pool=storage_pool,
            storage_step_mappings=dict.fromkeys(ArtifactStorageImportStep, target),
            step_metadata={},
            custom_storage_prefix=storage_prefix,
        )

        with pytest.raises(ArtifactVerificationFailedError):
            await verify_step.execute(context, DownloadStepResult([], "vfolder", 0))
