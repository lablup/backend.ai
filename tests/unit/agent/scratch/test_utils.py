from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path
from stat import S_IMODE

import pytest

from ai.backend.agent.scratch.utils import force_rmtree

pytestmark = pytest.mark.skipif(
    os.geteuid() == 0, reason="root bypasses the directory permission checks"
)


@dataclass(frozen=True)
class _TreeWithLinkToOutsideDir:
    top_dir: Path
    outside_dir: Path


class TestForceRmtree:
    @pytest.fixture
    def tree_with_locked_module_dirs(self, tmp_path: Path, locked_dir_mode: int) -> Path:
        top_dir = tmp_path / "kernel"
        module_dir = top_dir / "work" / ".cache" / "go-mod" / "yaml" / "v3@v3.0.5"
        sub_dir = module_dir / "sub"
        sub_dir.mkdir(parents=True)
        for file_path in (module_dir / "yaml.go", sub_dir / "decode.go"):
            file_path.write_text("package yaml\n")
            file_path.chmod(0o444)
        sub_dir.chmod(locked_dir_mode)
        module_dir.chmod(locked_dir_mode)
        return top_dir

    @pytest.fixture
    def tree_with_link_to_outside_readonly_dir(self, tmp_path: Path) -> _TreeWithLinkToOutsideDir:
        outside_dir = tmp_path / "outside"
        outside_dir.mkdir()
        (outside_dir / "kept.txt").write_text("kept\n")
        outside_dir.chmod(0o555)
        top_dir = tmp_path / "kernel"
        locked_dir = top_dir / "locked"
        locked_dir.mkdir(parents=True)
        (locked_dir / "link").symlink_to(outside_dir)
        locked_dir.chmod(0o555)
        return _TreeWithLinkToOutsideDir(top_dir=top_dir, outside_dir=outside_dir)

    @pytest.fixture
    def top_dir_in_readonly_parent(self, tmp_path: Path) -> Path:
        parent_dir = tmp_path / "scratches"
        top_dir = parent_dir / "kernel"
        top_dir.mkdir(parents=True)
        (top_dir / "file.txt").write_text("file\n")
        parent_dir.chmod(0o555)
        return top_dir

    @pytest.mark.parametrize("locked_dir_mode", [0o555, 0o000], ids=lambda mode: f"{mode:04o}")
    def test_removes_tree_with_locked_dirs(self, tree_with_locked_module_dirs: Path) -> None:
        force_rmtree(tree_with_locked_module_dirs)

        assert not tree_with_locked_module_dirs.exists()

    def test_removes_link_without_touching_its_target(
        self, tree_with_link_to_outside_readonly_dir: _TreeWithLinkToOutsideDir
    ) -> None:
        force_rmtree(tree_with_link_to_outside_readonly_dir.top_dir)

        assert not tree_with_link_to_outside_readonly_dir.top_dir.exists()
        outside_dir = tree_with_link_to_outside_readonly_dir.outside_dir
        assert S_IMODE(outside_dir.stat().st_mode) == 0o555
        assert (outside_dir / "kept.txt").read_text() == "kept\n"

    def test_raises_without_touching_the_parent_of_top_dir(
        self, top_dir_in_readonly_parent: Path
    ) -> None:
        with pytest.raises(PermissionError):
            force_rmtree(top_dir_in_readonly_parent)

        assert S_IMODE(top_dir_in_readonly_parent.parent.stat().st_mode) == 0o555
