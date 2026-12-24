"""
Bind-mount a checked vfolder subpath at an agent-owned path, so Docker mounts that directory
even if the subpath is replaced after the check. Pins live beside the scratch directory.
"""

from __future__ import annotations

import errno
import logging
import os
import subprocess
import sys
import uuid
from contextlib import ExitStack
from pathlib import Path
from typing import Final

from ai.backend.agent.errors.agent import VFolderMountPinError
from ai.backend.common.exception import InvalidVFolderMountSourceError
from ai.backend.common.storage.vfolder.subpath import VFolderSubpath, resolve_vfolder_subpath
from ai.backend.common.types import KernelId
from ai.backend.logging.structured import StructuredLogger

__all__ = (
    "pin_vfolder_subpath",
    "release_vfolder_pins",
    "vfolder_pin_root",
)

log = StructuredLogger(logging.getLogger(__name__))

_PIN_ROOT_SUFFIX: Final[str] = "_vfolder_pins"

# O_PATH holds a directory without needing read permission on it. It is Linux-only, and the
# agent pins only on Linux; the fallback lets the module load elsewhere.
if sys.platform == "linux":
    _DIR_OPEN_FLAGS = os.O_PATH | os.O_DIRECTORY
else:
    _DIR_OPEN_FLAGS = os.O_RDONLY | os.O_DIRECTORY


def vfolder_pin_root(scratch_root: Path, kernel_id: KernelId) -> Path:
    return scratch_root / f"{kernel_id}{_PIN_ROOT_SUFFIX}"


def pin_vfolder_subpath(target: VFolderSubpath, pin_root: Path) -> Path:
    """
    Check the subpath, then bind-mount the checked directory at a new path under ``pin_root``.
    A directory replaced after the check fails the pin instead of being followed.
    """
    resolved_path = resolve_vfolder_subpath(target)
    pin_path = pin_root / uuid.uuid4().hex
    with ExitStack() as stack:
        try:
            resolved_base = target.base_path.resolve(strict=True)
            parts = resolved_path.relative_to(resolved_base).parts
            dir_fd = os.open(resolved_base, _DIR_OPEN_FLAGS)
            stack.callback(os.close, dir_fd)
            for part in parts:
                dir_fd = os.open(part, _DIR_OPEN_FLAGS | os.O_NOFOLLOW, dir_fd=dir_fd)
                stack.callback(os.close, dir_fd)
        except (FileNotFoundError, NotADirectoryError) as e:
            raise InvalidVFolderMountSourceError(
                f"The subpath {target.subpath} under {target.base_path} changed after the check"
            ) from e
        except OSError as e:
            # A symlink fails with ENOTDIR under O_PATH, and with ELOOP otherwise.
            if e.errno != errno.ELOOP:
                raise VFolderMountPinError(
                    f"Cannot open the subpath {target.subpath} under {target.base_path}: {e}"
                ) from e
            raise InvalidVFolderMountSourceError(
                f"The subpath {target.subpath} under {target.base_path} changed after the check"
            ) from e
        try:
            pin_root.mkdir(mode=0o700, exist_ok=True)
            pin_path.mkdir(mode=0o700)
        except OSError as e:
            raise VFolderMountPinError(f"Cannot create the pin directory {pin_path}: {e}") from e
        # --no-canonicalize keeps mount(8) from turning the fd link back into a path.
        cmd = [
            "mount",
            "--no-canonicalize",
            "--bind",
            f"/proc/{os.getpid()}/fd/{dir_fd}",
            str(pin_path),
        ]
        try:
            subprocess.run(cmd, check=True, capture_output=True)
        except subprocess.CalledProcessError as e:
            try:
                pin_path.rmdir()
            except OSError as rmdir_error:
                log.warning(
                    "vfolder pin removal failed", pin_path=str(pin_path), error=str(rmdir_error)
                )
            raise VFolderMountPinError(
                f"Cannot pin the subpath {target.subpath} under {target.base_path}: "
                f"{e.stderr.decode(errors='replace').strip()}"
            ) from e
        except OSError as e:
            try:
                pin_path.rmdir()
            except OSError as rmdir_error:
                log.warning(
                    "vfolder pin removal failed", pin_path=str(pin_path), error=str(rmdir_error)
                )
            raise VFolderMountPinError(
                f"Cannot pin the subpath {target.subpath} under {target.base_path}: {e}"
            ) from e
    return pin_path


def release_vfolder_pins(pin_root: Path) -> None:
    """
    Unmount and remove every pin under ``pin_root``. Removal is ``rmdir``, which refuses a
    pin still mounted, so a pin that fails to unmount keeps its vfolder contents.
    """
    try:
        pin_paths = list(pin_root.iterdir())
    except FileNotFoundError:
        return
    except OSError as e:
        log.warning("vfolder pin directory listing failed", pin_root=str(pin_root), error=str(e))
        return
    for pin_path in pin_paths:
        # Unmount without asking os.path.ismount, which misses a bind mount within one filesystem.
        try:
            subprocess.run(["umount", str(pin_path)], check=True, capture_output=True)
        except subprocess.CalledProcessError as e:
            log.warning(
                "vfolder pin unmount failed",
                pin_path=str(pin_path),
                error=e.stderr.decode(errors="replace"),
            )
        except OSError as e:
            log.warning("vfolder pin unmount failed", pin_path=str(pin_path), error=str(e))
        try:
            pin_path.rmdir()
        except OSError as e:
            log.warning("vfolder pin removal failed", pin_path=str(pin_path), error=str(e))
    try:
        pin_root.rmdir()
    except OSError as e:
        log.warning("vfolder pin directory removal failed", pin_root=str(pin_root), error=str(e))
