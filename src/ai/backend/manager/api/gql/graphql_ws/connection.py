"""WebSocket connection wrapper for the graphql-transport-ws protocol.

Encapsulates ``aiohttp.web.WebSocketResponse`` and exposes typed
send/receive methods so that the handler never touches the raw WS object.

The connection is split into :class:`WSReceiver` (read) and
:class:`WSSender` (write/close), accessible via ``conn.receiver``
and ``conn.sender``.
"""

from __future__ import annotations

import asyncio
import enum
import logging
from collections.abc import AsyncIterator
from typing import Any, Final

from aiohttp import WSMsgType, web
from pydantic import TypeAdapter, ValidationError
from strawberry.types.execution import ExecutionResult, PreExecutionError

from ai.backend.logging.structured import StructuredLogger

from .types import (
    ClientMessage,
    ConnectionAckMessage,
    ErrorMessage,
    GQLWSMessageType,
    NextMessage,
    NextPayload,
    PongMessage,
    ServerCompleteMessage,
    ServerMessage,
)

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

_PROTOCOL: Final = "graphql-transport-ws"
_client_message_adapter: Final[TypeAdapter[ClientMessage]] = TypeAdapter(ClientMessage)


class InitResult(enum.Enum):
    """Outcome of waiting for the first message of a connection."""

    ACCEPTED = enum.auto()
    TIMEOUT = enum.auto()
    UNAUTHORIZED = enum.auto()
    BAD_REQUEST = enum.auto()


class WSReceiver:
    """Read-side view of a graphql-transport-ws connection."""

    def __init__(self, ws: web.WebSocketResponse) -> None:
        self._ws = ws

    async def receive_init(self, *, wait_seconds: float) -> InitResult:
        """Wait for a ``connection_init`` message within the timeout.

        Returns ``TIMEOUT`` if nothing arrived in time, ``BAD_REQUEST`` if the
        first message is not a JSON object, ``UNAUTHORIZED`` if it is another
        message, and ``ACCEPTED`` for ``connection_init``.
        """
        try:
            msg = await asyncio.wait_for(self._ws.receive(), timeout=wait_seconds)
        except TimeoutError:
            return InitResult.TIMEOUT
        if msg.type != WSMsgType.TEXT:
            return InitResult.UNAUTHORIZED
        try:
            data = msg.json()
        except ValueError:
            return InitResult.BAD_REQUEST
        if not isinstance(data, dict):
            return InitResult.BAD_REQUEST
        if data.get("type") == GQLWSMessageType.CONNECTION_INIT:
            return InitResult.ACCEPTED
        return InitResult.UNAUTHORIZED

    async def __aiter__(self) -> AsyncIterator[ClientMessage]:
        """Yield validated Pydantic client messages until the connection closes.

        Unknown or malformed messages are logged and skipped. A frame that is
        not valid JSON closes the connection with 4400.
        """
        async for msg in self._ws:
            if msg.type == WSMsgType.TEXT:
                try:
                    data: Any = msg.json()
                except ValueError:
                    log.trace("non-JSON graphql-ws frame, closing connection")
                    await self._ws.close(code=4400, message=b"Invalid JSON")
                    break
                try:
                    yield _client_message_adapter.validate_python(data)
                except ValidationError:
                    log.trace(
                        "malformed graphql-ws client message ignored", client_message=str(data)
                    )
            elif msg.type in (WSMsgType.ERROR, WSMsgType.CLOSE):
                break


class WSSender:
    """Write-side view of a graphql-transport-ws connection."""

    def __init__(self, ws: web.WebSocketResponse) -> None:
        self._ws = ws

    @property
    def closed(self) -> bool:
        return self._ws.closed

    # ------------------------------------------------------------------
    # Send — Server → Client messages
    # ------------------------------------------------------------------

    async def send_ack(self) -> None:
        await self._send(ConnectionAckMessage())

    async def send_next(self, sub_id: str, result: ExecutionResult) -> None:
        payload = NextPayload(
            data=result.data,
            errors=[dict(e.formatted) for e in result.errors] if result.errors else None,
        )
        await self._send(NextMessage(id=sub_id, payload=payload))

    async def send_pre_execution_error(self, sub_id: str, error: PreExecutionError) -> None:
        errors = [dict(e.formatted) for e in error.errors] if error.errors else []
        await self._send(ErrorMessage(id=sub_id, payload=errors))

    async def send_internal_error(self, sub_id: str) -> None:
        await self._send(ErrorMessage(id=sub_id, payload=[{"message": "Internal server error"}]))

    async def send_complete(self, sub_id: str) -> None:
        await self._send(ServerCompleteMessage(id=sub_id))

    async def send_pong(self) -> None:
        await self._send(PongMessage())

    async def _send(self, msg: ServerMessage) -> None:
        await self._ws.send_json(msg.model_dump(exclude_none=True))

    # ------------------------------------------------------------------
    # Close — one method per protocol close reason
    # ------------------------------------------------------------------

    async def close(self) -> None:
        """Normal close."""
        if not self._ws.closed:
            await self._ws.close()

    async def close_init_timeout(self) -> None:
        """Close: client did not send ``connection_init`` in time (4408)."""
        if not self._ws.closed:
            await self._ws.close(code=4408, message=b"Connection initialisation timeout")

    async def close_unauthorized(self) -> None:
        """Close: first message was not ``connection_init`` (4401)."""
        if not self._ws.closed:
            await self._ws.close(code=4401, message=b"Unauthorized")

    async def close_bad_request(self) -> None:
        """Close: first message was not a JSON object (4400)."""
        if not self._ws.closed:
            await self._ws.close(code=4400, message=b"Invalid message")

    async def close_duplicate_subscriber(self) -> None:
        """Close: client reused an existing subscription ID (4409)."""
        if not self._ws.closed:
            await self._ws.close(code=4409, message=b"Subscriber already exists")


class GraphQLWSConnection:
    """Lifecycle owner for a graphql-transport-ws WebSocket connection.

    Provides ``receiver`` and ``sender`` views for reading and writing.
    """

    def __init__(self, ws: web.WebSocketResponse) -> None:
        self._ws = ws
        self.receiver = WSReceiver(ws)
        self.sender = WSSender(ws)

    @classmethod
    async def open(
        cls,
        request: web.Request,
        *,
        max_msg_size: int,
    ) -> GraphQLWSConnection:
        ws = web.WebSocketResponse(
            protocols=[_PROTOCOL],
            max_msg_size=max_msg_size,
        )
        await ws.prepare(request)
        return cls(ws)

    async def wait_connection_init(self, *, wait_seconds: float) -> bool:
        """Wait for ``connection_init`` and send ``connection_ack``.

        Returns ``True`` on success. Otherwise the connection is closed
        (4408 on timeout, 4401 on another first message, 4400 on invalid
        JSON) and ``False`` is returned.
        """
        try:
            result = await self.receiver.receive_init(wait_seconds=wait_seconds)
            match result:
                case InitResult.TIMEOUT:
                    await self.sender.close_init_timeout()
                    return False
                case InitResult.UNAUTHORIZED:
                    await self.sender.close_unauthorized()
                    return False
                case InitResult.BAD_REQUEST:
                    await self.sender.close_bad_request()
                    return False
            await self.sender.send_ack()
            return True
        except Exception:
            log.exception("graphql-ws connection initialization failed")
            await self.sender.close()
            return False

    @property
    def handler_return(self) -> web.WebSocketResponse:
        """Access the underlying ``WebSocketResponse`` (for returning from aiohttp handlers)."""
        return self._ws
