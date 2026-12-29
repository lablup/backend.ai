from __future__ import annotations

from datetime import datetime
from typing import TYPE_CHECKING, Any

from dateutil.tz import tzutc

from ai.backend.client.auth import decrypt_payload, encrypt_payload, generate_signature

if TYPE_CHECKING:
    from ai.backend.client.config import APIConfig


def test_generate_signature(defconfig: APIConfig) -> None:
    kwargs: dict[str, Any] = dict(
        method="GET",
        version=defconfig.version,
        endpoint=defconfig.endpoint,
        date=datetime.now(tzutc()),
        rel_url="/path/to/api/",
        content_type="plain/text",
        access_key=defconfig.access_key,
        secret_key=defconfig.secret_key,
        hash_type="md5",
    )
    headers, signature = generate_signature(**kwargs)

    assert kwargs["hash_type"].upper() in headers["Authorization"]
    assert kwargs["access_key"] in headers["Authorization"]
    assert signature in headers["Authorization"]


def test_encrypt() -> None:
    endpoint = "https://example.com"
    orig = b"hello world"
    enc = encrypt_payload(endpoint, orig)
    print(repr(orig), repr(enc))
    dec = decrypt_payload(endpoint, enc)
    assert orig != enc
    assert orig == dec
