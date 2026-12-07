import asyncio
import os
import shutil
import subprocess
from collections.abc import Callable, Mapping
from functools import partial
from pathlib import Path
from stat import S_IMODE, S_IRWXU

import aiofiles

from ai.backend.agent.resources import KernelResourceSpec
from ai.backend.common.json import load_json
from ai.backend.common.types import KernelId

from .types import KernelRecoveryScratchData


def create_sparse_file(name: str, size: int) -> None:
    filepath = Path(name)
    filepath.touch(mode=0o644, exist_ok=True)
    os.truncate(name, size)
    # Check that no space was allocated
    stat = filepath.stat()
    if stat.st_blocks != 0:
        raise RuntimeError("could not create sparse file")


async def create_loop_filesystem(
    scratch_root: Path, scratch_size: int, kernel_id: KernelId
) -> None:
    loop = asyncio.get_running_loop()
    scratch_dir = (scratch_root / f"{kernel_id}").resolve()
    scratch_file = (scratch_root / f"{kernel_id}.img").resolve()
    await loop.run_in_executor(None, partial(os.makedirs, str(scratch_dir), exist_ok=True))
    await loop.run_in_executor(None, create_sparse_file, str(scratch_file), scratch_size)
    mkfs = await asyncio.create_subprocess_exec(
        "/sbin/mkfs.ext4", str(scratch_file), stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL
    )
    exit_code = await mkfs.wait()
    if exit_code != 0:
        raise RuntimeError("mkfs failed")
    mount = await asyncio.create_subprocess_exec("mount", str(scratch_file), str(scratch_dir))
    exit_code = await mount.wait()
    if exit_code != 0:
        raise RuntimeError("mount failed")


async def destroy_loop_filesystem(scratch_root: Path, kernel_id: KernelId) -> None:
    loop = asyncio.get_running_loop()
    scratch_dir = (scratch_root / f"{kernel_id}").resolve()
    scratch_file = (scratch_root / f"{kernel_id}.img").resolve()
    umount = await asyncio.create_subprocess_exec("umount", str(scratch_dir))
    exit_code = await umount.wait()
    if exit_code != 0:
        raise RuntimeError("umount failed")
    await loop.run_in_executor(None, scratch_file.unlink)
    await loop.run_in_executor(None, shutil.rmtree, str(scratch_dir))


def force_rmtree(top_dir: Path) -> None:
    """
    Remove a directory tree, including the read-only directories a kernel left in it
    (a Go module cache keeps its directories at 0555).
    """
    shutil.rmtree(top_dir, onexc=partial(_grant_owner_access_and_remove, top_dir))


def _grant_owner_access_and_remove(
    top_dir: Path,
    _failed_func: Callable[..., object],
    failed_path: str,
    exc: BaseException,
) -> None:
    path = Path(failed_path)
    if not isinstance(exc, PermissionError) or path == top_dir:
        raise exc
    path.parent.chmod(S_IMODE(path.parent.stat().st_mode) | S_IRWXU)
    if path.is_dir() and not path.is_symlink():
        path.chmod(S_IMODE(path.stat().st_mode) | S_IRWXU)
        force_rmtree(path)
    else:
        path.unlink()


class ScratchUtils:
    @staticmethod
    def get_scratch_kernel_config_dir(scratch_root: Path, kernel_id: KernelId) -> Path:
        return scratch_root / str(kernel_id) / "config"


class ScratchConfig:
    def __init__(self, config_path: Path) -> None:
        self._config_path = config_path

    def _json_recovery_file_path(self) -> Path:
        return self._config_path / "recovery.json"

    def _environ_file_path(self) -> Path:
        return self._config_path / "environ.txt"

    def _resource_file_path(self) -> Path:
        return self._config_path / "resource.txt"

    def recovery_file_exists(self) -> bool:
        return self._json_recovery_file_path().is_file()

    async def get_json_recovery_data(self) -> KernelRecoveryScratchData | None:
        filepath = self._json_recovery_file_path()
        if not filepath.is_file():
            return None
        async with aiofiles.open(filepath) as file:
            text = await file.read()
        raw_data = load_json(text)
        return KernelRecoveryScratchData.model_validate(raw_data)

    async def get_kernel_environ(self) -> Mapping[str, str]:
        result: dict[str, str] = {}
        filepath = self._environ_file_path()
        raw_data = filepath.read_text()
        for line in raw_data.splitlines():
            k, _, v = line.partition("=")
            result[k] = v
        return result

    async def get_kernel_resource_spec(self) -> KernelResourceSpec:
        filepath = self._resource_file_path()
        raw_data = filepath.read_text()
        return KernelResourceSpec.read_from_string(raw_data)

    async def save_json_recovery_data(self, data: KernelRecoveryScratchData) -> None:
        filepath = self._json_recovery_file_path()
        filepath.parent.mkdir(parents=True, exist_ok=True)
        serialized = data.model_dump_json()
        async with aiofiles.open(filepath, "w") as file:
            await file.write(serialized)
