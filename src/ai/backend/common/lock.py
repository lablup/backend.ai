from __future__ import annotations

import abc
import asyncio
import fcntl
import logging
import os
import uuid
from collections.abc import Mapping
from io import IOBase
from pathlib import Path
from types import TracebackType
from typing import Any, ClassVar, override

import trafaret as t
from etcd_client import Client as EtcdClient
from etcd_client import Communicator as EtcdCommunicator
from etcd_client import EtcdLockOption
from tenacity import (
    AsyncRetrying,
    RetryError,
    retry_if_exception_type,
    stop_after_delay,
    stop_never,
    wait_exponential,
    wait_random,
)

from ai.backend.common.clients.valkey_client.valkey_lock.client import ValkeyLockClient
from ai.backend.logging.structured import StructuredLogger

from .etcd import AsyncEtcd

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class AbstractDistributedLock(metaclass=abc.ABCMeta):
    default_config: ClassVar[Mapping[str, Any]] = {}
    config_iv: ClassVar[t.Trafaret] = t.Dict().allow_extra("*")

    def __init__(self, *, lifetime: float | None = None) -> None:
        if lifetime is not None and lifetime < 0.0:
            raise ValueError("Lifetime must be non-negative")
        self._lifetime = lifetime

    @abc.abstractmethod
    async def __aenter__(self) -> Any:
        raise NotImplementedError

    @abc.abstractmethod
    async def __aexit__(
        self,
        exc_type: type[BaseException] | None,
        exc_val: BaseException | None,
        exc_tb: TracebackType | None,
    ) -> bool | None:
        raise NotImplementedError


class FileLock(AbstractDistributedLock):
    default_timeout: float = 3  # not allow infinite timeout for safety

    _file: IOBase | None
    _locked: bool = False

    def __init__(
        self,
        path: Path,
        *,
        timeout: float | None = None,
        lifetime: float | None = None,
        remove_when_unlock: bool = False,
        debug: bool = False,
    ) -> None:
        super().__init__(lifetime=lifetime)
        self._file = None
        self._path = path
        self._timeout = timeout if timeout is not None else self.default_timeout
        self._debug = debug
        self._remove_when_unlock = remove_when_unlock
        self._watchdog_task: asyncio.Task[Any] | None = None

    @property
    def locked(self) -> bool:
        return self._locked

    def __del__(self) -> None:
        if self._file is not None:
            self._debug = False
            self.release()
            log.debug("file lock implicitly released", lock_path=self._path)

    async def acquire(self) -> None:
        if self._file is not None:
            raise RuntimeError("File is already opened")
        if self._locked:
            raise RuntimeError("Lock is already acquired")
        stop_func = stop_never if self._timeout <= 0 else stop_after_delay(self._timeout)
        try:
            async for attempt in AsyncRetrying(
                retry=retry_if_exception_type(BlockingIOError),
                wait=wait_exponential(multiplier=0.02, min=0.02, max=1.0) + wait_random(0, 0.05),
                stop=stop_func,
            ):
                with attempt:
                    if self._file is None:
                        self._file = self._path.open("wb")
                    fcntl.flock(self._file.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
                    try:
                        path_stat = self._path.stat()
                    except FileNotFoundError:
                        path_stat = None
                    if path_stat is None or not os.path.samestat(
                        path_stat, os.fstat(self._file.fileno())
                    ):
                        # The holder removed the file while this one waited: lock the file now at the path.
                        self._file.close()
                        self._file = None
                        raise BlockingIOError(f"lock file was replaced: {self._path}")
                    self._locked = True
                    if self._lifetime is not None:
                        self._watchdog_task = asyncio.create_task(
                            self._watchdog_timer(ttl=self._lifetime),
                        )
                    if self._debug:
                        log.debug("file lock acquired", lock_path=self._path)
        except RetryError as e:
            raise TimeoutError(f"failed to lock file: {self._path}") from e
        finally:
            # Close the file of a failed attempt so the instance can try again.
            if not self._locked and self._file is not None:
                self._file.close()
                self._file = None

    def release(self) -> None:
        if self._file is None:
            raise RuntimeError("No file to release")
        if task := self._watchdog_task:
            if not task.done():
                task.cancel()
        if self._locked:
            # Remove the file while still holding the lock, so no one locks a removed file.
            if self._remove_when_unlock:
                self._path.unlink(missing_ok=True)
            fcntl.flock(self._file.fileno(), fcntl.LOCK_UN)
            self._locked = False
            if self._debug:
                log.debug("file lock explicitly released", lock_path=self._path)
        self._file.close()
        self._file = None

    @override
    async def __aenter__(self) -> FileLock:
        await self.acquire()
        return self

    @override
    async def __aexit__(
        self,
        exc_type: type[BaseException] | None,
        exc_val: BaseException | None,
        exc_tb: TracebackType | None,
    ) -> bool | None:
        self.release()
        return None

    async def _watchdog_timer(self, ttl: float) -> None:
        await asyncio.sleep(ttl)
        if self._locked:
            if self._file is None:
                raise RuntimeError("File is not opened but lock is marked as acquired")
            fcntl.flock(self._file.fileno(), fcntl.LOCK_UN)
            self._locked = False
            if self._debug:
                log.debug("file lock implicitly released by watchdog", lock_path=self._path)

    @property
    def is_locked(self) -> bool:
        return self._locked


class EtcdLock(AbstractDistributedLock):
    _etcd_client: EtcdClient | None
    _debug: bool

    lock_name: str
    etcd: AsyncEtcd
    timeout: float

    default_timeout: float = 9600  # not allow infinite timeout for safety

    def __init__(
        self,
        lock_name: str,
        etcd: AsyncEtcd,
        *,
        timeout: float | None = None,
        lifetime: float | None = None,
        debug: bool = False,
    ) -> None:
        super().__init__(lifetime=lifetime)
        self.lock_name = lock_name
        self.etcd = etcd
        self._timeout = timeout if timeout is not None else self.default_timeout
        self._debug = debug
        self._etcd_client = None

    @override
    async def __aenter__(self) -> EtcdCommunicator:
        self._etcd_client = self.etcd.etcd.with_lock(
            EtcdLockOption(
                lock_name=self.lock_name.encode("utf-8"),
                timeout=self._timeout,
                ttl=int(self._lifetime) if self._lifetime is not None else None,
            ),
        )

        etcd_communicator = await self._etcd_client.__aenter__()

        if self._debug:
            log.debug("etcd lock acquired")

        return etcd_communicator

    @override
    async def __aexit__(
        self,
        exc_type: type[BaseException] | None,
        exc_val: BaseException | None,
        exc_tb: TracebackType | None,
    ) -> bool | None:
        if self._etcd_client is None:
            raise RuntimeError("Etcd client is not initialized")
        await self._etcd_client.__aexit__(exc_type, exc_val, exc_tb)

        if self._debug:
            log.debug("etcd lock released")

        self._etcd_client = None
        return None


class RedisLock(AbstractDistributedLock):
    debug: bool
    _client: ValkeyLockClient
    _timeout: float
    _token: str | None

    default_timeout = 9600
    default_lock_retry_interval = 1.0

    default_config: ClassVar[Mapping[str, Any]] = {
        "lock_retry_interval": default_lock_retry_interval
    }
    config_iv: ClassVar[t.Trafaret] = t.Dict({
        t.Key("lock_retry_interval", default=None): t.Null | t.ToFloat[0:],
    }).allow_extra("*")

    def __init__(
        self,
        lock_name: str,
        client: ValkeyLockClient,
        *,
        timeout: float | None = None,
        lifetime: float | None = None,
        debug: bool = False,
        lock_retry_interval: float | None = None,
    ) -> None:
        super().__init__(lifetime=lifetime)
        self.lock_name = lock_name
        self._client = client
        self._timeout = timeout if timeout is not None else self.default_timeout
        self._debug = debug
        self._lock_retry_interval = (
            lock_retry_interval
            if lock_retry_interval is not None
            else self.default_lock_retry_interval
        )
        self._token = None

    @override
    async def __aenter__(self) -> None:
        token = uuid.uuid1().hex
        lifetime_ms = int(self._lifetime * 1000) if self._lifetime else None
        loop = asyncio.get_running_loop()
        stop_trying_at = loop.time() + self._timeout
        while not await self._client.acquire(self.lock_name, token, lifetime_ms):
            if loop.time() + self._lock_retry_interval > stop_trying_at:
                raise TimeoutError(
                    f"Unable to acquire lock {self.lock_name} within {self._timeout}s"
                )
            await asyncio.sleep(self._lock_retry_interval)
        self._token = token
        if self._debug:
            log.debug("redis lock acquired")

    @override
    async def __aexit__(
        self,
        exc_type: type[BaseException] | None,
        exc_val: BaseException | None,
        exc_tb: TracebackType | None,
    ) -> bool | None:
        if self._token is None:
            raise RuntimeError("Lock is not initialized")
        token, self._token = self._token, None
        if not await self._client.release(self.lock_name, token):
            log.warning("redis lock no longer owned, skipped release", lock_name=self.lock_name)
            return True
        if self._debug:
            log.debug("redis lock released")
        return None
