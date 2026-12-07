import asyncio
import logging
import socket
from dataclasses import dataclass
from typing import Final, override

from ai.backend.appproxy.worker.types import WorkerMetricRegistry
from ai.backend.common.asyncio import run_in_executor_with_context
from ai.backend.common.cron import LocalCron
from ai.backend.common.dto.appproxy.v2.ingress.types import Ingress
from ai.backend.logging.structured import StructuredLogger

from .base import BaseBackend, BaseBackendArgs
from .last_access_marker import LastAccessMarkerTask
from .pool import RoutePool

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

MAX_BUFFER_SIZE: Final[int] = 1 * 1024 * 1024


@dataclass(frozen=True)
class TCPBackendArgs(BaseBackendArgs):
    metrics: WorkerMetricRegistry


class TCPBackend(BaseBackend):
    """TCP proxy backend that keeps the targets of its Ingress backend in a health-checked pool,
    so that targets with repeated connect failures are excluded from traffic.
    """

    _metrics: WorkerMetricRegistry
    _pool: RoutePool

    def __init__(self, args: TCPBackendArgs) -> None:
        super().__init__(args)
        self._metrics = args.metrics
        self._pool = RoutePool(args.ingress.backend)

    @override
    async def update_ingress(self, ingress: Ingress) -> None:
        await super().update_ingress(ingress)
        await self._pool.update(ingress.backend)

    @override
    async def close(self) -> None:
        await self._pool.close()

    async def bind(
        self, down_reader: asyncio.StreamReader, down_writer: asyncio.StreamWriter
    ) -> None:
        metrics = self._metrics
        total_bytes = 0
        stop_event = asyncio.Event()

        async def _pipe(
            reader: asyncio.StreamReader,
            writer: asyncio.StreamWriter,
            tag: str = "(unknown)",
        ) -> None:
            nonlocal total_bytes

            try:
                while True:
                    data = await reader.read(n=MAX_BUFFER_SIZE)
                    if not data:
                        break
                    total_bytes += len(data)
                    metrics.proxy.observe_upstream_tcp_traffic_chunk(len(data))
                    writer.write(data)
                    await writer.drain()
            except ConnectionResetError:
                log.trace("{}: connection reset", tag)
            finally:
                stop_event.set()

        target = await self._pool.select()
        log.trace(
            "proxying TCP connection to {}:{}",
            target.host,
            target.port,
            target_id=target.id,
        )

        marker_cron = LocalCron([LastAccessMarkerTask(self, target)])
        await marker_cron.start()
        await self.increase_request_counter()

        try:
            sock = socket.socket(family=socket.AF_INET, type=socket.SOCK_STREAM)
            sock.setsockopt(socket.SOL_SOCKET, socket.SO_KEEPALIVE, 1)
            # unlike .frontend.tcp this has a chance of being a blocking call since kernel host can be a domain
            try:
                await run_in_executor_with_context(None, sock.connect, (target.host, target.port))
            except OSError as e:
                self._pool.record_failure(target)
                log.trace("app refused the connection: {!r}", e, target_id=target.id)
                sock.close()
                return

            up_reader, up_writer = await asyncio.open_connection(sock=sock)
            self._pool.record_success(target)
            async with asyncio.TaskGroup() as group:
                group.create_task(_pipe(up_reader, down_writer, tag="up->down"))
                group.create_task(_pipe(down_reader, up_writer, tag="down->up"))
        finally:
            metrics.proxy.observe_upstream_tcp_traffic_chunk(total_bytes)
            await marker_cron.stop()
            down_writer.close()
            await down_writer.wait_closed()
        log.trace("TCP connection closed")
