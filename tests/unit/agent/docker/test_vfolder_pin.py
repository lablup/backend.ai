from __future__ import annotations

import os
import subprocess
import sys
from collections.abc import Iterator, Sequence
from dataclasses import dataclass
from pathlib import Path, PurePosixPath
from typing import Any

import pytest
from pytest_mock import MockerFixture

from ai.backend.agent.docker.vfolder_pin import pin_vfolder_subpath, release_vfolder_pins
from ai.backend.agent.errors.agent import VFolderMountPinError
from ai.backend.common.exception import InvalidVFolderMountSourceError
from ai.backend.common.storage.vfolder.subpath import VFolderSubpath, resolve_vfolder_subpath


@dataclass(frozen=True)
class _MountCall:
    cmd: list[str]
    source_inode: tuple[int, int]


@dataclass
class _MountRecorder:
    calls: list[_MountCall]


def _fd_inode(cmd: Sequence[str]) -> tuple[int, int]:
    fd = int(cmd[-2].rsplit("/", 1)[-1])
    st = os.fstat(fd)
    return st.st_dev, st.st_ino


def _path_inode(path: Path) -> tuple[int, int]:
    st = path.stat()
    return st.st_dev, st.st_ino


@pytest.fixture
def vfolder_base(tmp_path: Path) -> Path:
    base = tmp_path / "vfroot" / "vfolder"
    (base / "sub" / "nested").mkdir(parents=True)
    return base


@pytest.fixture
def outside_dir(tmp_path: Path) -> Path:
    outside = tmp_path / "outside"
    outside.mkdir()
    return outside


@pytest.fixture
def pin_root(tmp_path: Path) -> Path:
    scratch_root = tmp_path / "scratches"
    scratch_root.mkdir()
    return scratch_root / "kernel_vfolder_pins"


@pytest.fixture
def mount_recorder(mocker: MockerFixture) -> _MountRecorder:
    recorder = _MountRecorder(calls=[])

    def _run(cmd: list[str], **kwargs: Any) -> subprocess.CompletedProcess[bytes]:
        recorder.calls.append(_MountCall(cmd=cmd, source_inode=_fd_inode(cmd)))
        return subprocess.CompletedProcess(cmd, 0)

    mocker.patch("ai.backend.agent.docker.vfolder_pin.subprocess.run", side_effect=_run)
    return recorder


@pytest.fixture
def failing_mount(mocker: MockerFixture) -> None:
    def _run(cmd: list[str], **kwargs: Any) -> subprocess.CompletedProcess[bytes]:
        raise subprocess.CalledProcessError(32, cmd, stderr=b"mount: permission denied")

    mocker.patch("ai.backend.agent.docker.vfolder_pin.subprocess.run", side_effect=_run)


@pytest.fixture
def swap_after_check(vfolder_base: Path, outside_dir: Path, mocker: MockerFixture) -> None:
    """Replace ``sub/nested`` with a symlink to the outside right after the subpath check."""

    def _resolve_then_swap(target: VFolderSubpath) -> Path:
        resolved = resolve_vfolder_subpath(target)
        nested = vfolder_base / "sub" / "nested"
        nested.rename(vfolder_base / "sub" / "nested-real")
        nested.symlink_to(outside_dir)
        return resolved

    mocker.patch(
        "ai.backend.agent.docker.vfolder_pin.resolve_vfolder_subpath",
        side_effect=_resolve_then_swap,
    )


class TestPinVFolderSubpath:
    def test_mounts_the_checked_directory_at_a_pin_path(
        self, vfolder_base: Path, pin_root: Path, mount_recorder: _MountRecorder
    ) -> None:
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("sub/nested"))

        pin_path = pin_vfolder_subpath(target, pin_root)

        assert pin_path.parent == pin_root
        assert pin_path.is_dir()
        (call,) = mount_recorder.calls
        assert call.cmd[:3] == ["mount", "--no-canonicalize", "--bind"]
        assert call.cmd[-1] == str(pin_path)
        assert call.source_inode == _path_inode(vfolder_base / "sub" / "nested")

    def test_symlink_inside_vfolder_pins_its_target(
        self, vfolder_base: Path, pin_root: Path, mount_recorder: _MountRecorder
    ) -> None:
        (vfolder_base / "link").symlink_to(vfolder_base / "sub" / "nested")
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("link"))

        pin_vfolder_subpath(target, pin_root)

        (call,) = mount_recorder.calls
        assert call.source_inode == _path_inode(vfolder_base / "sub" / "nested")

    def test_symlink_to_outside_is_rejected_without_mounting(
        self,
        vfolder_base: Path,
        outside_dir: Path,
        pin_root: Path,
        mount_recorder: _MountRecorder,
    ) -> None:
        (vfolder_base / "link").symlink_to(outside_dir)
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("link"))

        with pytest.raises(InvalidVFolderMountSourceError):
            pin_vfolder_subpath(target, pin_root)

        assert mount_recorder.calls == []

    @pytest.mark.usefixtures("swap_after_check")
    def test_directory_swapped_after_check_is_rejected_without_mounting(
        self, vfolder_base: Path, pin_root: Path, mount_recorder: _MountRecorder
    ) -> None:
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("sub/nested"))

        with pytest.raises(InvalidVFolderMountSourceError):
            pin_vfolder_subpath(target, pin_root)

        assert mount_recorder.calls == []

    @pytest.fixture
    def unreadable_subpath(self, vfolder_base: Path) -> Iterator[Path]:
        nested = vfolder_base / "sub" / "nested"
        nested.chmod(0o000)
        yield nested
        nested.chmod(0o755)

    @pytest.fixture
    def unsearchable_parent(self, vfolder_base: Path, mocker: MockerFixture) -> Iterator[None]:
        sub = vfolder_base / "sub"
        # Only the walk to the directory is refused; the check before it still resolves.
        mocker.patch(
            "ai.backend.agent.docker.vfolder_pin.resolve_vfolder_subpath",
            return_value=(sub / "nested").resolve(),
        )
        sub.chmod(0o600)
        yield
        sub.chmod(0o755)

    @pytest.mark.skipif(not sys.platform.startswith("linux"), reason="O_PATH is Linux-only")
    def test_directory_without_read_permission_is_pinned(
        self,
        vfolder_base: Path,
        pin_root: Path,
        mount_recorder: _MountRecorder,
        unreadable_subpath: Path,
    ) -> None:
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("sub/nested"))

        pin_vfolder_subpath(target, pin_root)

        (call,) = mount_recorder.calls
        assert call.source_inode == _path_inode(unreadable_subpath)

    @pytest.mark.skipif(os.geteuid() == 0, reason="root bypasses the permission check")
    @pytest.mark.usefixtures("unsearchable_parent")
    def test_unopenable_subpath_raises_a_pin_error_without_mounting(
        self, vfolder_base: Path, pin_root: Path, mount_recorder: _MountRecorder
    ) -> None:
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("sub/nested"))

        with pytest.raises(VFolderMountPinError, match="Permission denied"):
            pin_vfolder_subpath(target, pin_root)

        assert mount_recorder.calls == []

    @pytest.mark.usefixtures("failing_mount")
    def test_mount_failure_raises_with_its_reason_and_leaves_no_pin(
        self, vfolder_base: Path, pin_root: Path
    ) -> None:
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("sub"))

        with pytest.raises(VFolderMountPinError, match="mount: permission denied"):
            pin_vfolder_subpath(target, pin_root)

        assert list(pin_root.iterdir()) == []

    @pytest.fixture
    def failing_pin_removal(self, mocker: MockerFixture) -> None:
        mocker.patch.object(Path, "rmdir", side_effect=OSError(16, "Device or resource busy"))

    @pytest.mark.usefixtures("failing_mount", "failing_pin_removal")
    def test_mount_failure_is_raised_even_when_the_pin_cannot_be_removed(
        self, vfolder_base: Path, pin_root: Path
    ) -> None:
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("sub"))

        with pytest.raises(VFolderMountPinError, match="mount: permission denied"):
            pin_vfolder_subpath(target, pin_root)

    def test_pin_directory_creation_failure_raises_a_pin_error_without_mounting(
        self, vfolder_base: Path, pin_root: Path, mount_recorder: _MountRecorder
    ) -> None:
        pin_root.write_text("not a directory")
        target = VFolderSubpath(base_path=vfolder_base, subpath=PurePosixPath("sub"))

        with pytest.raises(VFolderMountPinError, match="Cannot create the pin directory"):
            pin_vfolder_subpath(target, pin_root)

        assert mount_recorder.calls == []


@dataclass
class _UnmountRecorder:
    unmounted: list[str]


class TestReleaseVFolderPins:
    @pytest.fixture
    def pins(self, pin_root: Path) -> list[Path]:
        pins = [pin_root / "a", pin_root / "b"]
        for pin in pins:
            pin.mkdir(parents=True)
        return pins

    @pytest.fixture
    def unmount_recorder(self, mocker: MockerFixture) -> _UnmountRecorder:
        recorder = _UnmountRecorder(unmounted=[])

        def _run(cmd: list[str], **kwargs: Any) -> subprocess.CompletedProcess[bytes]:
            recorder.unmounted.append(cmd[-1])
            return subprocess.CompletedProcess(cmd, 0)

        mocker.patch("ai.backend.agent.docker.vfolder_pin.subprocess.run", side_effect=_run)
        return recorder

    @pytest.fixture
    def failing_unmount(self, mocker: MockerFixture) -> None:
        def _run(cmd: list[str], **kwargs: Any) -> subprocess.CompletedProcess[bytes]:
            raise subprocess.CalledProcessError(32, cmd, stderr=b"umount: target is busy")

        mocker.patch("ai.backend.agent.docker.vfolder_pin.subprocess.run", side_effect=_run)

    @pytest.fixture
    def pin_with_contents(self, pin_root: Path) -> Path:
        pin = pin_root / "a"
        pin.mkdir(parents=True)
        (pin / "data.txt").write_text("vfolder contents")
        return pin

    def test_unmounts_and_removes_every_pin(
        self, pin_root: Path, pins: list[Path], unmount_recorder: _UnmountRecorder
    ) -> None:
        release_vfolder_pins(pin_root)

        assert sorted(unmount_recorder.unmounted) == sorted(str(p) for p in pins)
        assert not pin_root.exists()

    @pytest.mark.usefixtures("failing_unmount")
    def test_pin_failing_to_unmount_keeps_its_contents(
        self, pin_root: Path, pin_with_contents: Path
    ) -> None:
        release_vfolder_pins(pin_root)

        assert (pin_with_contents / "data.txt").read_text() == "vfolder contents"

    @pytest.mark.usefixtures("failing_unmount")
    def test_unmounted_leftover_pin_is_removed(self, pin_root: Path, pins: list[Path]) -> None:
        release_vfolder_pins(pin_root)

        assert not pin_root.exists()

    def test_missing_pin_root_is_a_no_op(self, pin_root: Path) -> None:
        release_vfolder_pins(pin_root)

        assert not pin_root.exists()

    def test_unreadable_pin_root_is_logged_without_raising(self, pin_root: Path) -> None:
        pin_root.write_text("not a directory")

        release_vfolder_pins(pin_root)

        assert pin_root.read_text() == "not a directory"
