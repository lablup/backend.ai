from __future__ import annotations

import subprocess
from dataclasses import dataclass
from functools import partial
from pathlib import Path, PurePosixPath
from typing import Any
from unittest.mock import MagicMock
from uuid import uuid4

import pytest
from pytest_mock import MockerFixture

from ai.backend.agent.agent import AbstractKernelCreationContext
from ai.backend.agent.docker.agent import DockerKernelCreationContext, _clean_scratch
from ai.backend.agent.docker.vfolder_pin import vfolder_pin_root
from ai.backend.common.types import (
    KernelId,
    MountPermission,
    QuotaScopeID,
    QuotaScopeType,
    VFolderID,
    VFolderMount,
    VFolderUsageMode,
)


@dataclass(frozen=True)
class _MountSourceSituation:
    ctx: MagicMock
    vfolder_base: Path
    pin_root: Path
    pinned_path: Path
    pin: MagicMock


def _vfolder_mount(host_path: Path, subpath: str) -> VFolderMount:
    return VFolderMount(
        name="my-data",
        vfid=VFolderID(QuotaScopeID(QuotaScopeType.USER, uuid4()), uuid4()),
        vfsubpath=PurePosixPath(subpath),
        host_path=PurePosixPath(host_path),
        kernel_path=PurePosixPath("/home/work/my-data"),
        mount_perm=MountPermission.READ_WRITE,
        usage_mode=VFolderUsageMode.GENERAL,
    )


class TestDockerResolveVFolderMountSource:
    @pytest.fixture
    def situation(self, tmp_path: Path, mocker: MockerFixture) -> _MountSourceSituation:
        vfolder_base = tmp_path / "vfroot" / "vfolder"
        (vfolder_base / "train").mkdir(parents=True)
        scratch_root = tmp_path / "scratches"
        kernel_id = KernelId(uuid4())
        pinned_path = vfolder_pin_root(scratch_root, kernel_id) / "pin"
        pin = mocker.patch(
            "ai.backend.agent.docker.agent.pin_vfolder_subpath", return_value=pinned_path
        )
        ctx = MagicMock(spec=DockerKernelCreationContext)
        ctx.kernel_id = kernel_id
        ctx.local_config = MagicMock()
        ctx.local_config.container.scratch_root = scratch_root
        ctx._vfolder_subpath_target = partial(
            AbstractKernelCreationContext._vfolder_subpath_target, ctx
        )
        return _MountSourceSituation(
            ctx=ctx,
            vfolder_base=vfolder_base,
            pin_root=vfolder_pin_root(scratch_root, kernel_id),
            pinned_path=pinned_path,
            pin=pin,
        )

    @pytest.fixture
    def root_on_linux(self, mocker: MockerFixture) -> None:
        mocker.patch("ai.backend.agent.docker.agent.sys.platform", "linux")
        mocker.patch("ai.backend.agent.docker.agent.os.geteuid", return_value=0)

    @pytest.fixture
    def non_root_on_linux(self, mocker: MockerFixture) -> None:
        mocker.patch("ai.backend.agent.docker.agent.sys.platform", "linux")
        mocker.patch("ai.backend.agent.docker.agent.os.geteuid", return_value=1000)

    @pytest.mark.usefixtures("root_on_linux")
    async def test_root_agent_on_linux_mounts_the_pinned_path(
        self, situation: _MountSourceSituation
    ) -> None:
        vfolder = _vfolder_mount(situation.vfolder_base / "train", "train")

        source = await DockerKernelCreationContext._resolve_vfolder_mount_source(
            situation.ctx, vfolder
        )

        assert source == situation.pinned_path
        (target, pin_root), _ = situation.pin.call_args
        assert target.base_path == situation.vfolder_base
        assert pin_root == situation.pin_root

    @pytest.mark.usefixtures("non_root_on_linux")
    async def test_non_root_agent_mounts_the_checked_path_without_pinning(
        self, situation: _MountSourceSituation
    ) -> None:
        vfolder = _vfolder_mount(situation.vfolder_base / "train", "train")

        source = await DockerKernelCreationContext._resolve_vfolder_mount_source(
            situation.ctx, vfolder
        )

        assert source == (situation.vfolder_base / "train").resolve()
        situation.pin.assert_not_called()

    @pytest.mark.usefixtures("root_on_linux")
    async def test_whole_folder_mount_is_not_pinned(
        self, situation: _MountSourceSituation
    ) -> None:
        vfolder = _vfolder_mount(situation.vfolder_base, ".")

        source = await DockerKernelCreationContext._resolve_vfolder_mount_source(
            situation.ctx, vfolder
        )

        assert source == situation.vfolder_base
        situation.pin.assert_not_called()


@dataclass
class _UnmountRecorder:
    unmounted: list[str]


class TestCleanScratchReleasesVFolderPins:
    @pytest.fixture
    def kernel_id(self) -> KernelId:
        return KernelId(uuid4())

    @pytest.fixture
    def pin_path(self, tmp_path: Path, kernel_id: KernelId) -> Path:
        pin_path = vfolder_pin_root(tmp_path, kernel_id) / "pin"
        pin_path.mkdir(parents=True)
        return pin_path

    @pytest.fixture
    def unmount_recorder(self, mocker: MockerFixture) -> _UnmountRecorder:
        recorder = _UnmountRecorder(unmounted=[])

        def _run(cmd: list[str], **kwargs: Any) -> subprocess.CompletedProcess[bytes]:
            recorder.unmounted.append(cmd[-1])
            return subprocess.CompletedProcess(cmd, 0)

        mocker.patch("ai.backend.agent.docker.vfolder_pin.subprocess.run", side_effect=_run)
        return recorder

    async def test_cleaning_the_scratch_unmounts_and_removes_the_pins(
        self,
        tmp_path: Path,
        kernel_id: KernelId,
        pin_path: Path,
        unmount_recorder: _UnmountRecorder,
    ) -> None:
        await _clean_scratch("hostdir", tmp_path, kernel_id)

        assert unmount_recorder.unmounted == [str(pin_path)]
        assert not vfolder_pin_root(tmp_path, kernel_id).exists()
