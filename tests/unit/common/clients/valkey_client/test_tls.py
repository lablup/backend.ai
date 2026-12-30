from __future__ import annotations

import asyncio
import contextlib
import socket
from collections.abc import AsyncIterator, Awaitable, Iterator
from dataclasses import dataclass
from unittest.mock import AsyncMock

import pytest
from glide import ClosingError

from ai.backend.common.clients.valkey_client.client import (
    ValkeySentinelClient,
    ValkeySentinelTarget,
    ValkeyStandaloneClient,
    ValkeyStandaloneTarget,
)
from ai.backend.common.clients.valkey_client.sentinel_monitor.base import AbstractSentinelMonitor
from ai.backend.common.clients.valkey_client.sentinel_monitor.client import SentinelClient
from ai.backend.common.clients.valkey_client.sentinel_monitor.types import SentinelConnectionConfig
from ai.backend.common.types import HostPortPair

SERVICE_NAME = "mymaster"
# The first byte of a TLS handshake record, and of a RESP array.
TLS_HANDSHAKE = b"\x16"
RESP_ARRAY = b"*"
WAIT_TIMEOUT = 5.0


@dataclass(frozen=True)
class _TLSCase:
    use_tls: bool
    tls_skip_verify: bool
    first_byte: bytes


@dataclass
class _Listener:
    """A TCP server that hangs up after the first byte a client sends."""

    server: socket.socket

    @property
    def address(self) -> HostPortPair:
        host, port = self.server.getsockname()
        return HostPortPair(host, port)

    def _read_first_byte(self) -> bytes:
        connection, _ = self.server.accept()
        # A retry of the client is refused at once.
        self.server.close()
        with connection:
            return connection.recv(1)

    async def first_byte_during(self, connect: Awaitable[None]) -> bytes:
        # A thread reads the byte, as glide blocks the event loop while it connects.
        first_byte = asyncio.get_running_loop().run_in_executor(None, self._read_first_byte)
        with contextlib.suppress(ClosingError):
            await connect
        return await first_byte


@pytest.fixture(
    params=[
        _TLSCase(use_tls=True, tls_skip_verify=True, first_byte=TLS_HANDSHAKE),
        _TLSCase(use_tls=False, tls_skip_verify=True, first_byte=RESP_ARRAY),
    ],
    ids=["tls", "no-tls"],
)
def tls_case(request: pytest.FixtureRequest) -> _TLSCase:
    case: _TLSCase = request.param
    return case


@pytest.fixture
def listener() -> Iterator[_Listener]:
    with socket.create_server(("127.0.0.1", 0)) as server:
        server.settimeout(WAIT_TIMEOUT)
        yield _Listener(server)


@pytest.fixture
def standalone_client(listener: _Listener, tls_case: _TLSCase) -> ValkeyStandaloneClient:
    return ValkeyStandaloneClient(
        ValkeyStandaloneTarget(
            address=str(listener.address),
            use_tls=tls_case.use_tls,
            tls_skip_verify=tls_case.tls_skip_verify,
        ),
        db_id=0,
        human_readable_name="test",
    )


@pytest.fixture
def sentinel_master_client(listener: _Listener, tls_case: _TLSCase) -> ValkeySentinelClient:
    monitor = AsyncMock(spec=AbstractSentinelMonitor)
    monitor.get_master.return_value = listener.address
    return ValkeySentinelClient(
        ValkeySentinelTarget(
            sentinel_addresses=["127.0.0.1:26379"],
            service_name=SERVICE_NAME,
            use_tls=tls_case.use_tls,
            tls_skip_verify=tls_case.tls_skip_verify,
        ),
        db_id=0,
        human_readable_name="test",
        sentinel_monitor=monitor,
    )


@pytest.fixture
async def sentinel_client(listener: _Listener, tls_case: _TLSCase) -> AsyncIterator[SentinelClient]:
    client = SentinelClient(
        listener.address,
        SERVICE_NAME,
        SentinelConnectionConfig(
            use_tls=tls_case.use_tls, tls_skip_verify=tls_case.tls_skip_verify
        ),
    )
    try:
        yield client
    finally:
        await client.close()


class TestValkeyClientTLS:
    """`use_tls` alone decides the protocol; `tls_skip_verify` without it is ignored."""

    async def test_standalone_client(
        self, listener: _Listener, standalone_client: ValkeyStandaloneClient, tls_case: _TLSCase
    ) -> None:
        first_byte = await listener.first_byte_during(standalone_client.connect())

        assert first_byte == tls_case.first_byte

    async def test_sentinel_master_client(
        self,
        listener: _Listener,
        sentinel_master_client: ValkeySentinelClient,
        tls_case: _TLSCase,
    ) -> None:
        first_byte = await listener.first_byte_during(sentinel_master_client.connect())

        assert first_byte == tls_case.first_byte

    async def test_sentinel_client(
        self, listener: _Listener, sentinel_client: SentinelClient, tls_case: _TLSCase
    ) -> None:
        first_byte = await listener.first_byte_during(sentinel_client.start())

        assert first_byte == tls_case.first_byte
