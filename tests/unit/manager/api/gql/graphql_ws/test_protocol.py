from __future__ import annotations

import asyncio
import json
from collections.abc import AsyncIterator
from typing import Any
from unittest.mock import AsyncMock, MagicMock, patch

import pytest
from aiohttp import WSMessage, WSMsgType
from graphql import GraphQLError
from strawberry.types.execution import PreExecutionError

from ai.backend.manager.api.gql.graphql_ws.connection import GraphQLWSConnection
from ai.backend.manager.api.gql.graphql_ws.handler import GraphQLTransportWSHandler

_MAKE_CTX = (
    "ai.backend.manager.api.gql.graphql_ws.subscriptions.SubscriptionExecutor._make_gql_context"
)
_INIT = {"type": "connection_init"}
_SUBSCRIBE = {"type": "subscribe", "id": "1", "payload": {"query": "subscription { a }"}}


def _text(payload: Any) -> WSMessage:
    data = payload if isinstance(payload, str) else json.dumps(payload)
    return WSMessage(WSMsgType.TEXT, data, None)


class FakeWS:
    def __init__(
        self, frames: list[WSMessage], *, hang: bool = False, until: str | None = None
    ) -> None:
        self._until = until
        self._until_sent = asyncio.Event()
        self._frames = list(frames)
        self._hang = hang
        self.closed = False
        self.close_code: int | None = None
        self.sent: list[dict[str, Any]] = []

    async def receive(self) -> WSMessage:
        if self._hang:
            await asyncio.sleep(3600)
        return self._frames.pop(0)

    def __aiter__(self) -> AsyncIterator[WSMessage]:
        return self._iter()

    async def _iter(self) -> AsyncIterator[WSMessage]:
        while self._frames:
            yield self._frames.pop(0)
        if self._until is not None:
            await asyncio.wait_for(self._until_sent.wait(), timeout=2)

    async def send_json(self, data: dict[str, Any]) -> None:
        self.sent.append(data)
        if data["type"] == self._until:
            self._until_sent.set()

    async def close(self, *, code: int = 1000, message: bytes = b"") -> None:
        self.closed = True
        self.close_code = code

    def types(self) -> list[str]:
        return [m["type"] for m in self.sent]


def _handler(schema: Any = None) -> GraphQLTransportWSHandler:
    return GraphQLTransportWSHandler(
        schema or MagicMock(),
        MagicMock(),
        max_msg_size=1024,
        connection_init_timeout=0.05,
    )


async def _run(handler: GraphQLTransportWSHandler, ws: FakeWS) -> None:
    conn = GraphQLWSConnection(ws)  # ty: ignore[invalid-argument-type]
    with patch.object(GraphQLWSConnection, "open", AsyncMock(return_value=conn)):
        await handler.handle(MagicMock())


class TestSubscriptionErrors:
    async def test_pre_execution_error_is_not_followed_by_complete(self) -> None:
        async def stream() -> AsyncIterator[Any]:
            yield PreExecutionError(data=None, errors=[GraphQLError("bad")])

        schema = MagicMock()
        schema.subscribe = AsyncMock(return_value=stream())
        ws = FakeWS([_text(_INIT), _text(_SUBSCRIBE)], until="error")
        with patch(_MAKE_CTX):
            await _run(_handler(schema), ws)
        assert ws.types() == ["connection_ack", "error"]

    async def test_internal_error_is_not_followed_by_complete(self) -> None:
        schema = MagicMock()
        schema.subscribe = AsyncMock(side_effect=RuntimeError("boom"))
        ws = FakeWS([_text(_INIT), _text(_SUBSCRIBE)], until="error")
        with patch(_MAKE_CTX):
            await _run(_handler(schema), ws)
        assert ws.types() == ["connection_ack", "error"]


class TestPingPong:
    async def test_pong_gets_no_response(self) -> None:
        ws = FakeWS([_text(_INIT), _text({"type": "pong"})])
        await _run(_handler(), ws)
        assert ws.types() == ["connection_ack"]

    async def test_ping_gets_pong(self) -> None:
        ws = FakeWS([_text(_INIT), _text({"type": "ping"})])
        await _run(_handler(), ws)
        assert ws.types() == ["connection_ack", "pong"]


class TestConnectionInit:
    @pytest.mark.parametrize("first", [_SUBSCRIBE, {"type": "ping"}])
    async def test_message_before_init_closes_4401(self, first: dict[str, Any]) -> None:
        ws = FakeWS([_text(first)])
        await _run(_handler(), ws)
        assert ws.close_code == 4401
        assert ws.sent == []

    async def test_init_timeout_closes_4408(self) -> None:
        ws = FakeWS([], hang=True)
        await _run(_handler(), ws)
        assert ws.close_code == 4408

    @pytest.mark.parametrize("first", ["[]", "not json", '"str"'])
    async def test_non_object_first_message_closes_4400(self, first: str) -> None:
        ws = FakeWS([_text(first)])
        await _run(_handler(), ws)
        assert ws.close_code == 4400


class TestInvalidJsonFrame:
    async def test_non_json_frame_closes_4400_without_raising(self) -> None:
        ws = FakeWS([_text(_INIT), _text("{not json")])
        await _run(_handler(), ws)
        assert ws.close_code == 4400
        assert ws.types() == ["connection_ack"]
