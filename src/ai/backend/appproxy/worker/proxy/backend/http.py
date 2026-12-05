from __future__ import annotations

import asyncio
import logging
import time
from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from dataclasses import dataclass
from functools import partial
from typing import Final, override

import aiohttp
from aiohttp import ClientConnectorError, web
from multidict import CIMultiDict
from yarl import URL

from ai.backend.appproxy.common.defs import (
    FORWARDED_HEADER,
    HOST_HEADER,
    X_FORWARDED_FOR_HEADER,
    X_FORWARDED_HOST_HEADER,
    X_FORWARDED_PORT_HEADER,
    X_FORWARDED_PROTO_HEADER,
    X_RSTUDIO_PROTO_HEADER,
    X_RSTUDIO_REQUEST_HEADER,
)
from ai.backend.appproxy.common.errors import ContainerConnectionRefused
from ai.backend.appproxy.common.utils import strip_permit_cookie
from ai.backend.appproxy.worker.config import ProxyWorkerConfig
from ai.backend.appproxy.worker.types import (
    WorkerMetricRegistry,
)
from ai.backend.common.clients.http_client.client_pool import (
    ClientKey,
    ClientPool,
    tcp_client_session_factory,
)
from ai.backend.common.cron import LocalCron
from ai.backend.common.dto.appproxy.v2.ingress.types import Ingress, IngressTarget
from ai.backend.logging.structured import StructuredLogger

from .base import BaseBackend, BaseBackendArgs, HttpRequest
from .last_access_marker import LastAccessMarkerTask
from .pool import RoutePool

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

HOP_ONLY_HEADERS: Final[CIMultiDict[int]] = CIMultiDict([
    ("Connection", 1),
    ("Keep-Alive", 1),
    ("Proxy-Authenticate", 1),
    ("Proxy-Authorization", 1),
    ("TE", 1),
    ("Trailers", 1),
    ("Transfer-Encoding", 1),
    ("Upgrade", 1),
])

_FORWARDING_HEADERS: Final[CIMultiDict[int]] = CIMultiDict([
    (FORWARDED_HEADER, 1),
    (X_FORWARDED_FOR_HEADER, 1),
    (X_FORWARDED_HOST_HEADER, 1),
    (X_FORWARDED_PORT_HEADER, 1),
    (X_FORWARDED_PROTO_HEADER, 1),
    (X_RSTUDIO_PROTO_HEADER, 1),
    (X_RSTUDIO_REQUEST_HEADER, 1),
])


@dataclass(frozen=True)
class HTTPBackendArgs(BaseBackendArgs):
    worker_config: ProxyWorkerConfig
    metrics: WorkerMetricRegistry


class HTTPBackend(BaseBackend):
    """HTTP proxy backend that keeps the targets of its Ingress backend in a health-checked pool.

    Target selection defers to the pool so targets with repeated
    connect failures are excluded from traffic. Connection-level errors
    observed while proxying real requests feed back into the pool via
    ``record_failure`` so that hot-path failures count toward the
    failure threshold (the background TCP probe complements this).
    """

    _worker_config: ProxyWorkerConfig
    _metrics: WorkerMetricRegistry
    _pool: RoutePool
    _client_pool: ClientPool

    def __init__(self, args: HTTPBackendArgs) -> None:
        super().__init__(args)
        self._worker_config = args.worker_config
        self._metrics = args.metrics
        self._pool = RoutePool(args.ingress.backend)
        client_timeout = aiohttp.ClientTimeout(
            total=None,
            connect=10.0,
            sock_connect=10.0,
            sock_read=None,
        )
        self._client_pool = ClientPool(
            partial(
                tcp_client_session_factory,
                timeout=client_timeout,
                auto_decompress=False,  # transparently pass the response body
            ),
            cleanup_interval_seconds=self._worker_config.client_pool_cleanup_interval,
            keep_inflight_sessions=self._worker_config.client_pool_keep_inflight_sessions,
        )

    @override
    async def update_ingress(self, ingress: Ingress) -> None:
        await super().update_ingress(ingress)
        await self._pool.update(ingress.backend)

    @override
    async def close(self) -> None:
        await self._pool.close()
        await self._client_pool.close()

    def get_x_forwarded_proto(self, request: web.Request) -> str:
        use_tls = self._worker_config.tls_advertised or self._worker_config.tls_listen
        configured_proto = "https" if use_tls else "http"
        if self._worker_config.trusted_proxies:
            return request.headers.get(X_FORWARDED_PROTO_HEADER) or configured_proto
        return configured_proto

    def get_x_forwarded_host(self, request: web.Request) -> str | None:
        if self._worker_config.trusted_proxies:
            return request.headers.get(X_FORWARDED_HOST_HEADER) or request.headers.get(HOST_HEADER)
        return request.headers.get(HOST_HEADER)

    @asynccontextmanager
    async def request_http(
        self, target: IngressTarget, request: HttpRequest
    ) -> AsyncGenerator[aiohttp.ClientResponse]:
        metrics = self._metrics
        remote = f"{target.host}:{target.port}"
        metrics.proxy.observe_upstream_http_request(remote=remote, total_bytes_size=0)
        client_key = ClientKey(
            endpoint=f"http://{target.host}:{target.port}",
            domain=str(target.id),
        )
        client_session = self._client_pool.load_client_session(client_key)
        async with client_session.request(
            request.method,
            request.path,
            headers=request.headers,
            allow_redirects=False,
            data=request.body,
            auto_decompress=False,  # transparently pass the response body
            compress=None,  # transparently pass the request body
        ) as response:
            metrics.proxy.observe_upstream_http_response(remote=remote, total_bytes_size=0)
            yield response

    @asynccontextmanager
    async def connect_websocket(
        self, target: IngressTarget, request: web.Request, protocols: list[str] | None = None
    ) -> AsyncGenerator[aiohttp.ClientWebSocketResponse]:
        if protocols is None:
            protocols = []
        client_key = ClientKey(
            endpoint=f"http://{target.host}:{target.port}",
            domain=str(target.id),
        )
        client_session = self._client_pool.load_client_session(client_key)
        log.trace("connecting to {}", URL(client_key.endpoint).with_path(request.path))
        async with client_session.ws_connect(request.rel_url, protocols=protocols) as ws:
            yield ws

    async def proxy_http(self, frontend_request: web.Request) -> web.StreamResponse:
        protocol = self.get_x_forwarded_proto(frontend_request)
        host = self.get_x_forwarded_host(frontend_request)
        peername = (
            frontend_request.transport.get_extra_info("peername")
            if frontend_request.transport
            else None
        )
        remote_host: tuple[str, int] | None
        remote_port: str | None
        if peername:
            remote_host = peername
            remote_port = str(peername[1])
        else:
            remote_host = None
            remote_port = None
        backend_rqst_hdrs: CIMultiDict[str] = CIMultiDict()
        # copy frontend request headers without hop-by-hop headers,
        # preserving repeated headers (multidict add(), not dict assignment)
        for key, value in frontend_request.headers.items():
            if key in HOP_ONLY_HEADERS or key in _FORWARDING_HEADERS:
                continue
            if key.lower() == "cookie":
                cookie_value = strip_permit_cookie(value)
                if cookie_value is None:
                    continue
                value = cookie_value
            backend_rqst_hdrs.add(key, value)
        # TODO: Read the app from the ingress once an ingress carries it.
        serves_rstudio = self._circuit is not None and self._circuit.app == "rstudio"
        # overwrite proxy-related headers
        backend_rqst_hdrs[X_FORWARDED_PROTO_HEADER] = protocol
        if serves_rstudio:
            backend_rqst_hdrs[X_RSTUDIO_PROTO_HEADER] = protocol
        if host:
            backend_rqst_hdrs[FORWARDED_HEADER] = f"host={host};proto={protocol}"
            backend_rqst_hdrs[X_FORWARDED_HOST_HEADER] = host
            if serves_rstudio:
                backend_rqst_hdrs[X_RSTUDIO_REQUEST_HEADER] = (
                    f"{protocol}://{host}{frontend_request.path or ''}"
                )
            split = host.split(":")
            if len(split) >= 2:
                backend_rqst_hdrs[X_FORWARDED_PORT_HEADER] = split[1]
            elif remote_port:
                backend_rqst_hdrs[X_FORWARDED_PORT_HEADER] = remote_port
        if remote_host:
            backend_rqst_hdrs[X_FORWARDED_FOR_HEADER] = f"{remote_host[0]}:{remote_host[1]}"
        if frontend_request.body_exists:
            backend_rqst_body = frontend_request.content.iter_any()
        else:
            backend_rqst_body = None
        backend_request = HttpRequest(
            frontend_request.method,
            frontend_request.rel_url,
            backend_rqst_hdrs,
            backend_rqst_body,
        )
        target = await self._pool.select()
        await self.mark_last_used_time(target)
        await self.increase_request_counter()
        log.trace(
            "proxying {} {} HTTP request to {}:{}",
            frontend_request.method,
            frontend_request.rel_url,
            target.host,
            target.port,
            target_id=target.id,
        )
        try:
            async with self.request_http(target, backend_request) as backend_response:
                # Use a multidict and add() so that repeated response headers
                # (e.g. multiple Set-Cookie entries) are all preserved; a plain
                # dict would keep only the last occurrence, breaking cookie-based
                # auth flows such as RStudio Server's sign-in.
                frontend_resp_hdrs: CIMultiDict[str] = CIMultiDict()
                for key, value in backend_response.headers.items():
                    if key not in HOP_ONLY_HEADERS:
                        frontend_resp_hdrs.add(key, value)
                frontend_resp_hdrs["Access-Control-Allow-Origin"] = "*"
                frontend_response = web.StreamResponse(
                    status=backend_response.status,
                    reason=backend_response.reason,
                    headers=frontend_resp_hdrs,
                )
                if "Content-Length" not in backend_response.headers:
                    frontend_response.enable_chunked_encoding()
                await frontend_response.prepare(frontend_request)
                recv_len = 0
                try:
                    async for data in backend_response.content.iter_any():
                        recv_len += len(data)
                        await frontend_response.write(data)
                except aiohttp.ClientPayloadError as e:
                    log.trace(
                        "app response payload broken: {!r} (recv-len: {}, content-length: {})",
                        e,
                        recv_len,
                        backend_response.content_length,
                        target_id=target.id,
                    )
                finally:
                    await frontend_response.write_eof()
                self._pool.record_success(target)
                return frontend_response
        except aiohttp.ServerDisconnectedError as e:
            self._pool.record_failure(target)
            log.trace(
                "app disconnected unexpectedly: {} {} ({!r})",
                frontend_request.method,
                frontend_request.rel_url,
                e,
                target_id=target.id,
            )
            raise
        except ConnectionResetError as e:
            self._pool.record_failure(target)
            raise asyncio.CancelledError() from e
        except aiohttp.ClientOSError as e:
            self._pool.record_failure(target)
            log.trace("app refused the connection: {!r}", e, target_id=target.id)
            raise ContainerConnectionRefused from e
        except Exception:
            log.exception("failed to proxy an HTTP request", target_id=target.id)
            raise

    async def proxy_ws(self, request: web.Request) -> web.WebSocketResponse:
        metrics = self._metrics
        stop_event = asyncio.Event()
        total_bytes = 0

        async def _proxy_task(
            left: web.WebSocketResponse | aiohttp.ClientWebSocketResponse,
            right: web.WebSocketResponse | aiohttp.ClientWebSocketResponse,
            tag: str = "(unknown)",
        ) -> None:
            nonlocal total_bytes

            try:
                async for msg in left:
                    match msg.type:
                        case aiohttp.WSMsgType.TEXT:
                            total_bytes += len(msg.data)
                            metrics.proxy.observe_upstream_ws_traffic_chunk(
                                total_bytes_size=total_bytes
                            )
                            await right.send_str(msg.data)
                        case aiohttp.WSMsgType.BINARY:
                            total_bytes += len(msg.data)
                            metrics.proxy.observe_upstream_ws_traffic_chunk(
                                total_bytes_size=total_bytes
                            )
                            await right.send_bytes(msg.data)
                        case aiohttp.WSMsgType.PING:
                            await right.ping(msg.data)
                        case aiohttp.WSMsgType.PONG:
                            await right.pong(msg.data)
                        case aiohttp.WSMsgType.CLOSE:
                            log.trace("{}: websocket closed", tag)
                            await right.close(code=msg.data)
                        case aiohttp.WSMsgType.ERROR:
                            log.trace("{}: websocket closed with error", tag)
                            await right.close()
                        case _:
                            log.trace("{}: unhandled message type {}", tag, msg.type)
            except ConnectionResetError:
                pass
            except Exception:
                log.exception("failed to relay websocket messages", target_id=target.id)
                raise
            finally:
                stop_event.set()

        target = await self._pool.select()
        log.trace(
            "proxying {} {} websocket request to {}:{}",
            request.method,
            request.path or "/",
            target.host,
            target.port,
            target_id=target.id,
        )

        if "Sec-WebSocket-Protocol" in request.headers:
            protocols = list(request.headers["Sec-WebSocket-Protocol"].split(","))
        else:
            protocols = []

        downstream_ws = web.WebSocketResponse(protocols=protocols)
        await downstream_ws.prepare(request)

        metrics.proxy.observe_upstream_ws_connection_start()
        start = time.monotonic()

        marker_cron = LocalCron([LastAccessMarkerTask(self, target)])
        await marker_cron.start()
        await self.increase_request_counter()

        try:
            async with self.connect_websocket(target, request, protocols=protocols) as upstream_ws:
                try:
                    async with asyncio.TaskGroup() as group:
                        group.create_task(
                            _proxy_task(upstream_ws, downstream_ws, tag="(up -> down)")
                        )
                        group.create_task(
                            _proxy_task(downstream_ws, upstream_ws, tag="(down -> up)")
                        )
                        await stop_event.wait()
                finally:
                    await marker_cron.stop()
                    if not downstream_ws.closed:
                        await downstream_ws.close()
                    if not upstream_ws.closed:
                        await upstream_ws.close()
            log.trace("websocket connection closed")
        except ClientConnectorError as e:
            self._pool.record_failure(target)
            log.trace("app refused the websocket connection: {!r}", e, target_id=target.id)
            if not downstream_ws.closed:
                await downstream_ws.close()
        finally:
            end = time.monotonic()
            metrics.proxy.observe_upstream_ws_connection_end(
                duration=int(end - start), total_bytes_size=total_bytes
            )

        return downstream_ws
