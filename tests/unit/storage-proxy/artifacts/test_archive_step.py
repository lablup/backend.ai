from __future__ import annotations

from pathlib import Path
from typing import Any

import pytest

from ai.backend.common.artifact_storage import AbstractStorage
from ai.backend.common.data.storage.registries.types import ModelTarget
from ai.backend.common.data.storage.types import ArtifactStorageImportStep
from ai.backend.storage.config.unified import VFSStorageConfig
from ai.backend.storage.data.storage.types import ImportStepContext, StorageTarget
from ai.backend.storage.services.artifacts.common import ModelArchiveStep
from ai.backend.storage.services.artifacts.huggingface import HuggingFaceArchiveStep
from ai.backend.storage.services.artifacts.reservoir import ReservoirArchiveStep
from ai.backend.storage.services.artifacts.storage_transfer import StorageTransferManager
from ai.backend.storage.services.artifacts.types import DownloadStepResult
from ai.backend.storage.storages.storage_pool import StoragePool
from ai.backend.storage.storages.vfs_storage import VFSStorage


class TestArchiveWithoutVerifyStep:
    """The VERIFY step is optional, so the DOWNLOAD and ARCHIVE storages may be the only ones"""

    @pytest.fixture
    def storage_pool(self, tmp_path: Path) -> StoragePool:
        storages: dict[str, AbstractStorage] = {}
        for name in ("download", "archive"):
            (tmp_path / name).mkdir()
            config = VFSStorageConfig.model_validate({"base-path": str(tmp_path / name)})
            storages[name] = VFSStorage(name, config)
        return StoragePool(storages)

    @pytest.fixture
    def downloaded_file(self, tmp_path: Path, storage_pool: StoragePool) -> Path:
        """Path of a downloaded file, relative to its storage"""
        path = Path("org/model/main/config.json")
        (tmp_path / "download" / path).parent.mkdir(parents=True)
        (tmp_path / "download" / path).write_text("{}")
        return path

    @pytest.fixture
    def context(self, storage_pool: StoragePool) -> ImportStepContext:
        return ImportStepContext(
            model=ModelTarget(model_id="org/model", revision="main"),
            registry_name="registry",
            storage_pool=storage_pool,
            storage_step_mappings={
                ArtifactStorageImportStep.DOWNLOAD: StorageTarget.from_storage_name("download"),
                ArtifactStorageImportStep.ARCHIVE: StorageTarget.from_storage_name("archive"),
            },
            step_metadata={},
        )

    @pytest.mark.parametrize("step_class", [HuggingFaceArchiveStep, ReservoirArchiveStep])
    async def test_files_are_archived_from_the_download_storage(
        self,
        step_class: type[ModelArchiveStep],
        context: ImportStepContext,
        storage_pool: StoragePool,
        downloaded_file: Path,
        tmp_path: Path,
    ) -> None:
        step = step_class(StorageTransferManager(storage_pool))
        # ImportPipeline passes on the result of whichever step ran before
        previous_result: Any = DownloadStepResult([], "download", 0)

        await step.execute(context, previous_result)

        assert (tmp_path / "archive" / downloaded_file).read_text() == "{}"
