from __future__ import annotations

from collections.abc import AsyncIterator
from pathlib import Path
from typing import override

import pytest

from ai.backend.common.types import StreamReader
from ai.backend.storage.config.unified import VFSStorageConfig
from ai.backend.storage.storages.vfs_storage import VFSStorage


class _FileStream(StreamReader):
    @override
    async def read(self) -> AsyncIterator[bytes]:
        yield b"{}"

    @override
    def content_type(self) -> str | None:
        return None


class TestSubpathThroughSymlink:
    """The files of a storage live where its symlinked subpath points"""

    @pytest.fixture
    def models_dir(self, tmp_path: Path) -> Path:
        """Directory outside the base path that `{base_path}/linked` points to"""
        models_dir = tmp_path / "other-disk"
        models_dir.mkdir()
        (tmp_path / "base").mkdir()
        (tmp_path / "base" / "linked").symlink_to(models_dir)
        return models_dir

    @pytest.mark.parametrize(
        ("subpath", "stored_in"),
        [
            ("linked", "."),
            ("linked/models", "models"),
        ],
    )
    async def test_files_are_stored_listed_and_deleted(
        self, tmp_path: Path, models_dir: Path, subpath: str, stored_in: str
    ) -> None:
        config = VFSStorageConfig.model_validate({
            "base-path": str(tmp_path / "base"),
            "subpath": subpath,
        })
        storage = VFSStorage("vfs", config)
        stored_file = models_dir / stored_in / "org/model/main/config.json"

        await storage.stream_upload("org/model/main/config.json", _FileStream())
        assert stored_file.read_text() == "{}"

        listed = await storage.list_files_recursive("org/model/main")
        assert [file.path for file in listed.files] == ["org/model/main/config.json"]

        await storage.delete_file("org/model/main")
        assert not stored_file.exists()

    def test_missing_link_target_is_not_created(self, tmp_path: Path, models_dir: Path) -> None:
        models_dir.rmdir()
        config = VFSStorageConfig.model_validate({
            "base-path": str(tmp_path / "base"),
            "subpath": "linked",
        })

        with pytest.raises(FileExistsError):
            VFSStorage("vfs", config)

        assert not models_dir.exists()
