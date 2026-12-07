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
from ai.backend.common.asyncio import run_in_executor_with_context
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
    scratch_dir = (scratch_root / f"{kernel_id}").resolve()
    scratch_file = (scratch_root / f"{kernel_id}.img").resolve()
    await run_in_executor_with_context(None, partial(os.makedirs, str(scratch_dir), exist_ok=True))
    await run_in_executor_with_context(None, create_sparse_file, str(scratch_file), scratch_size)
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
    scratch_dir = (scratch_root / f"{kernel_id}").resolve()
    scratch_file = (scratch_root / f"{kernel_id}.img").resolve()
    # Not mounted means an earlier clean already unmounted it; only a live mount needs umount.
    if await run_in_executor_with_context(None, os.path.ismount, scratch_dir):
        umount = await asyncio.create_subprocess_exec("umount", str(scratch_dir))
        exit_code = await umount.wait()
        if exit_code != 0:
            raise RuntimeError("umount failed")
    await run_in_executor_with_context(None, partial(scratch_file.unlink, missing_ok=True))
    if await run_in_executor_with_context(None, scratch_dir.exists):
        await run_in_executor_with_context(None, shutil.rmtree, str(scratch_dir))


def remove_kernel_scratch_tree(scratch_dir: Path) -> None:
    """
    Remove a kernel's scratch directory, including the read-only directories the kernel
    left in it (a Go module cache keeps its directories at 0555).
    """
    shutil.rmtree(scratch_dir, onexc=partial(_grant_owner_access_and_remove, scratch_dir))


def _grant_owner_access_and_remove(
    scratch_dir: Path,
    _failed_func: Callable[..., object],
    failed_path: str,
    exc: BaseException,
) -> None:
    path = Path(failed_path)
    if not isinstance(exc, PermissionError) or path == scratch_dir:
        raise exc
    path.parent.chmod(S_IMODE(path.parent.stat().st_mode) | S_IRWXU)
    if path.is_dir() and not path.is_symlink():
        path.chmod(S_IMODE(path.stat().st_mode) | S_IRWXU)
        remove_kernel_scratch_tree(path)
    else:
        path.unlink()


class ScratchUtils:
    @staticmethod
    def get_scratch_kernel_config_dir(scratch_root: Path, kernel_id: KernelId) -> Path:
        return scratch_root / str(kernel_id) / "config"


class RestartStateStore:
    """
    Keeps the files needed to restart a kernel under its scratch directory, outside the
    container mounts. Reads fall back to the config directory used by earlier versions.
    """

    _state_dir: Path
    _legacy_dir: Path

    def __init__(self, scratch_root: Path, kernel_id: KernelId) -> None:
        scratch_dir = (scratch_root / str(kernel_id)).resolve()
        self._state_dir = scratch_dir / "restart-state"
        self._legacy_dir = scratch_dir / "config"

    def _read(self, name: str) -> bytes:
        try:
            return (self._state_dir / name).read_bytes()
        except FileNotFoundError:
            return (self._legacy_dir / name).read_bytes()

    def _write(self, name: str, data: bytes) -> None:
        self._state_dir.mkdir(mode=0o700, exist_ok=True)
        self._state_dir.chmod(0o700)
        tmp_path = self._state_dir / f"{name}.tmp"
        fd = os.open(tmp_path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        with os.fdopen(fd, "wb") as file:
            file.write(data)
        tmp_path.replace(self._state_dir / name)
        (self._legacy_dir / name).unlink(missing_ok=True)

    async def load(self, name: str) -> bytes:
        return await run_in_executor_with_context(None, self._read, name)

    async def store(self, name: str, data: bytes) -> None:
        await run_in_executor_with_context(None, self._write, name, data)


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
