from __future__ import annotations

import asyncio
import ssl
from collections.abc import AsyncIterator
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from pathlib import Path
from unittest.mock import AsyncMock

import pytest
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID

from ai.backend.common import redis_helper
from ai.backend.common.types import HostPortPair, RedisConnectionInfo, RedisTarget


@dataclass(frozen=True)
class _TLSCase:
    use_tls: bool
    tls_skip_verify: bool


@pytest.fixture(
    params=[
        _TLSCase(use_tls=True, tls_skip_verify=True),
        _TLSCase(use_tls=False, tls_skip_verify=True),
    ],
    ids=["tls", "no-tls"],
)
def tls_case(request: pytest.FixtureRequest) -> _TLSCase:
    case: _TLSCase = request.param
    return case


@pytest.fixture
def self_signed_context(tmp_path: Path) -> ssl.SSLContext:
    key = ec.generate_private_key(ec.SECP256R1())
    name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "valkey.test")])
    now = datetime.now(UTC)
    cert = (
        x509.CertificateBuilder()
        .subject_name(name)
        .issuer_name(name)
        .public_key(key.public_key())
        .serial_number(x509.random_serial_number())
        .not_valid_before(now - timedelta(days=1))
        .not_valid_after(now + timedelta(days=1))
        .sign(key, hashes.SHA256())
    )
    pem = tmp_path / "server.pem"
    pem.write_bytes(
        key.private_bytes(
            serialization.Encoding.PEM,
            serialization.PrivateFormat.PKCS8,
            serialization.NoEncryption(),
        )
        + cert.public_bytes(serialization.Encoding.PEM)
    )
    context = ssl.create_default_context(ssl.Purpose.CLIENT_AUTH)
    context.load_cert_chain(pem)
    return context


@pytest.fixture
async def server_address(
    tls_case: _TLSCase, self_signed_context: ssl.SSLContext
) -> AsyncIterator[HostPortPair]:
    """A server that answers PING, over TLS only when the case uses TLS."""

    async def handle(reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        while request := await reader.read(1024):
            writer.write(b"+OK\r\n" if b"SELECT" in request else b"+PONG\r\n")
            await writer.drain()
        writer.close()

    server = await asyncio.start_server(
        handle, "127.0.0.1", 0, ssl=self_signed_context if tls_case.use_tls else None
    )
    host, port = server.sockets[0].getsockname()
    try:
        yield HostPortPair(host, port)
    finally:
        server.close()


@pytest.fixture
async def standalone_lock_connection(
    server_address: HostPortPair, tls_case: _TLSCase
) -> AsyncIterator[RedisConnectionInfo]:
    connection = redis_helper.get_redis_object_for_lock(
        RedisTarget(
            addr=server_address,
            redis_helper_config={},
            use_tls=tls_case.use_tls,
            tls_skip_verify=tls_case.tls_skip_verify,
        ),
        name="test",
    )
    try:
        yield connection
    finally:
        await connection.close()


@pytest.fixture
async def sentinel_lock_connection(
    server_address: HostPortPair, tls_case: _TLSCase, monkeypatch: pytest.MonkeyPatch
) -> AsyncIterator[RedisConnectionInfo]:
    connection = redis_helper.get_redis_object_for_lock(
        RedisTarget(
            sentinel="127.0.0.1:26379",
            service_name="mymaster",
            redis_helper_config={},
            use_tls=tls_case.use_tls,
            tls_skip_verify=tls_case.tls_skip_verify,
        ),
        name="test",
    )
    assert connection.sentinel is not None
    master = (server_address.host, server_address.port)
    monkeypatch.setattr(connection.sentinel, "discover_master", AsyncMock(return_value=master))
    try:
        yield connection
    finally:
        await connection.close()


class TestGetRedisObjectForLockTLS:
    """The lock connection follows `use_tls` and `tls_skip_verify` of the target."""

    async def test_standalone(self, standalone_lock_connection: RedisConnectionInfo) -> None:
        assert await standalone_lock_connection.client.ping()

    async def test_sentinel_master(self, sentinel_lock_connection: RedisConnectionInfo) -> None:
        assert await sentinel_lock_connection.client.ping()
