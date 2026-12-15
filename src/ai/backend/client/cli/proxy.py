from __future__ import annotations

import asyncio
import json
import re
from collections.abc import AsyncIterator
from http import HTTPStatus

import aiohttp
import click
from aiohttp import web

from ai.backend.cli.main import main
from ai.backend.client.exceptions import BackendAPIError, BackendClientError
from ai.backend.client.request import Request
from ai.backend.client.session import AsyncSession

from .pretty import print_error, print_fail, print_info


class WebSocketProxy:
    __slots__ = (
        "down_conn",
        "downstream_task",
        "up_conn",
        "upstream_buffer",
        "upstream_buffer_task",
    )

    upstream_buffer: asyncio.Queue[tuple[str | bytes, aiohttp.WSMsgType]]
    downstream_task: asyncio.Future[None] | None

    def __init__(
        self, up_conn: aiohttp.ClientWebSocketResponse, down_conn: web.WebSocketResponse
    ) -> None:
        self.up_conn = up_conn
        self.down_conn = down_conn
        self.upstream_buffer = asyncio.Queue()
        self.upstream_buffer_task = None
        self.downstream_task = None

    async def proxy(self) -> None:
        self.downstream_task = asyncio.ensure_future(self.downstream())
        await self.upstream()

    async def upstream(self) -> None:
        try:
            async for msg in self.down_conn:
                if msg.type in (aiohttp.WSMsgType.TEXT, aiohttp.WSMsgType.BINARY):
                    await self.send(msg.data, msg.type)
                elif msg.type == aiohttp.WSMsgType.ERROR:
                    print_fail(f"ws connection closed with exception {self.up_conn.exception()}")
                    break
                elif msg.type == aiohttp.WSMsgType.CLOSE:
                    break
            # here, client gracefully disconnected
        except asyncio.CancelledError:
            # here, client forcibly disconnected
            pass
        finally:
            await self.close_downstream()

    async def downstream(self) -> None:
        try:
            self.upstream_buffer_task = asyncio.ensure_future(self.consume_upstream_buffer())
            print_info("websocket proxy started")
            async for msg in self.up_conn:
                if msg.type == aiohttp.WSMsgType.TEXT:
                    await self.down_conn.send_str(msg.data)
                elif msg.type == aiohttp.WSMsgType.BINARY:
                    await self.down_conn.send_bytes(msg.data)
                elif msg.type == aiohttp.WSMsgType.CLOSED or msg.type == aiohttp.WSMsgType.ERROR:
                    break
            # here, server gracefully disconnected
        except asyncio.CancelledError:
            pass
        except Exception as e:
            print_fail(f"unexpected error: {e}")
        finally:
            await self.close_upstream()
            print_info("websocket proxy terminated")

    async def consume_upstream_buffer(self) -> None:
        try:
            while True:
                data, tp = await self.upstream_buffer.get()
                if not self.up_conn.closed:
                    if tp == aiohttp.WSMsgType.BINARY:
                        await self.up_conn.send_bytes(data)
                    elif tp == aiohttp.WSMsgType.TEXT:
                        await self.up_conn.send_str(data)
        except asyncio.CancelledError:
            pass

    async def send(self, msg: str, tp: aiohttp.WSMsgType) -> None:
        await self.upstream_buffer.put((msg, tp))

    async def close_downstream(self) -> None:
        if not self.down_conn.closed:
            await self.down_conn.close()

    async def close_upstream(self) -> None:
        if self.upstream_buffer_task is not None and not self.upstream_buffer_task.done():
            self.upstream_buffer_task.cancel()
            await self.upstream_buffer_task
        if not self.up_conn.closed:
            await self.up_conn.close()


def _translate_headers(upstream_request: Request, client_request: Request) -> None:
    for k, v in client_request.headers.items():
        upstream_request.headers[k] = v
    api_endpoint = upstream_request.config.endpoint
    if api_endpoint.host is None:
        raise RuntimeError("API endpoint host is not configured")
    if api_endpoint.is_default_port():
        upstream_request.headers["Host"] = api_endpoint.host
    else:
        upstream_request.headers["Host"] = f"{api_endpoint.host}:{api_endpoint.port}"


async def web_handler(request: web.Request) -> web.StreamResponse:
    path = re.sub(r"^/?v(\d+)/", "/", request.path)
    try:
        # We treat all requests and responses as streaming universally
        # to be a transparent proxy.
        api_request = Request(
            request.method,
            path,
            request.content,
            params=request.query,
        )
        _translate_headers(api_request, request)
        if "Content-Type" in request.headers:
            api_request.content_type = request.content_type  # set for signing
        # Uploading request body happens at the entering of the block,
        # and downloading response body happens in the read loop inside.
        async with api_request.fetch() as up_resp:
            down_resp = web.StreamResponse()
            down_resp.set_status(up_resp.status, up_resp.reason)
            down_resp.headers.update(up_resp.headers)
            down_resp.headers["Access-Control-Allow-Origin"] = "*"
            await down_resp.prepare(request)
            while True:
                chunk = await up_resp.read(8192)
                if not chunk:
                    break
                await down_resp.write(chunk)
            return down_resp
    except BackendAPIError as e:
        return web.Response(body=json.dumps(e.data), status=e.status, reason=e.reason)
    except BackendClientError:
        return web.Response(
            body="The proxy target server is inaccessible.",
            status=HTTPStatus.BAD_GATEWAY,
            reason="Bad Gateway",
        )
    except asyncio.CancelledError:
        return web.Response(
            body="The proxy is being shut down.",
            status=HTTPStatus.SERVICE_UNAVAILABLE,
            reason="Service Unavailable",
        )
    except Exception as e:
        print_error(e)
        return web.Response(
            body="Something has gone wrong.",
            status=HTTPStatus.INTERNAL_SERVER_ERROR,
            reason="Internal Server Error",
        )


async def websocket_handler(request: web.Request) -> web.WebSocketResponse | web.Response:
    path = re.sub(r"^/?v(\d+)/", "/", request.path)
    try:
        api_request = Request(
            request.method,
            path,
            request.content,
            params=request.query,
            content_type=request.content_type,
        )
        _translate_headers(api_request, request)
        async with api_request.connect_websocket() as up_conn:
            down_conn = web.WebSocketResponse()
            await down_conn.prepare(request)
            web_socket_proxy = WebSocketProxy(up_conn, down_conn)
            await web_socket_proxy.proxy()
            return down_conn
    except BackendAPIError as e:
        return web.Response(body=json.dumps(e.data), status=e.status, reason=e.reason)
    except BackendClientError:
        return web.Response(
            body="The proxy target server is inaccessible.",
            status=HTTPStatus.BAD_GATEWAY,
            reason="Bad Gateway",
        )
    except asyncio.CancelledError:
        return web.Response(
            body="The proxy is being shut down.",
            status=HTTPStatus.SERVICE_UNAVAILABLE,
            reason="Service Unavailable",
        )
    except Exception as e:
        print_error(e)
        return web.Response(
            body="Something has gone wrong.",
            status=HTTPStatus.INTERNAL_SERVER_ERROR,
            reason="Internal Server Error",
        )


async def proxy_context(app: web.Application) -> AsyncIterator[None]:
    app["client_session"] = AsyncSession()
    async with app["client_session"]:
        yield


def create_proxy_app() -> web.Application:
    app = web.Application()
    app.cleanup_ctx.append(proxy_context)

    app.router.add_route("GET", r"/stream/{path:.*$}", websocket_handler)
    app.router.add_route("GET", r"/wsproxy/{path:.*$}", websocket_handler)
    app.router.add_route("*", r"/{path:.*$}", web_handler)
    return app


@main.command(context_settings=dict(allow_extra_args=True))
@click.option(
    "--bind", type=str, default="localhost", help="The IP/host address to bind this proxy."
)
@click.option(
    "-p",
    "--port",
    type=int,
    default=8084,
    help="The TCP port to accept non-encrypted non-authorized API requests.",
)
@click.pass_context
def proxy(_ctx: click.Context, bind: str, port: int) -> None:
    """
    Run a non-encrypted non-authorized API proxy server.
    Use this only for development and testing!
    """
    app = create_proxy_app()
    web.run_app(app, host=bind, port=port)
