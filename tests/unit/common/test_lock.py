from __future__ import annotations

import asyncio
import gc
from pathlib import Path

import pytest

from ai.backend.common.lock import FileLock


@pytest.fixture
def lock_path(tmp_path: Path) -> Path:
    return tmp_path / "lock"


class TestFileLockRemoveWhenUnlock:
    async def test_failed_acquire_keeps_holder_file(self, lock_path: Path) -> None:
        async with FileLock(lock_path, timeout=0.1, remove_when_unlock=True):
            holder_inode = lock_path.stat().st_ino
            contender = FileLock(lock_path, timeout=0.1, remove_when_unlock=True)
            with pytest.raises(TimeoutError):
                await contender.acquire()
            del contender
            gc.collect()

            assert lock_path.stat().st_ino == holder_inode

    async def test_release_removes_file(self, lock_path: Path) -> None:
        async with FileLock(lock_path, timeout=0.1, remove_when_unlock=True):
            assert lock_path.exists()

        assert not lock_path.exists()

    async def test_waiter_locks_file_at_path_after_holder_removes_it(self, lock_path: Path) -> None:
        holder = FileLock(lock_path, timeout=0.1, remove_when_unlock=True)
        await holder.acquire()
        waiter = FileLock(lock_path, timeout=3, remove_when_unlock=True)
        waiter_task = asyncio.create_task(waiter.acquire())
        await asyncio.sleep(0.1)

        holder.release()
        await waiter_task

        with pytest.raises(TimeoutError):
            await FileLock(lock_path, timeout=0.1, remove_when_unlock=True).acquire()
        waiter.release()

    async def test_cancelled_acquire_can_be_retried(self, lock_path: Path) -> None:
        holder = FileLock(lock_path, timeout=0.1, remove_when_unlock=True)
        await holder.acquire()
        waiter = FileLock(lock_path, timeout=0, remove_when_unlock=True)
        waiter_task = asyncio.create_task(waiter.acquire())
        await asyncio.sleep(0.1)
        waiter_task.cancel()
        with pytest.raises(asyncio.CancelledError):
            await waiter_task

        holder.release()
        await waiter.acquire()

        assert waiter.locked
        waiter.release()
