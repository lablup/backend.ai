"""A file is uploaded to S3 in 1 to 10,000 parts."""

from __future__ import annotations

from collections.abc import AsyncIterator
from typing import override
from unittest.mock import AsyncMock, MagicMock

import pytest

from ai.backend.common.types import StreamReader
from ai.backend.storage.client.s3 import S3Client
from ai.backend.storage.config.unified import ObjectStorageConfig

PART_SIZE = 4
MAX_PARTS = 10_000


class _BytesReader(StreamReader):
    _content: bytes

    def __init__(self, content: bytes) -> None:
        self._content = content

    @override
    async def read(self) -> AsyncIterator[bytes]:
        yield self._content

    @override
    def content_type(self) -> str | None:
        return None


@pytest.mark.parametrize(
    ("content", "expected_parts"),
    [
        (b"", [b""]),
        (b"abc", [b"abc"]),
        (b"abcd", [b"abcd"]),
        (b"abcdef", [b"abcd", b"ef"]),
    ],
)
async def test_uploaded_parts(content: bytes, expected_parts: list[bytes]) -> None:
    s3 = AsyncMock()
    s3.upload_part.return_value = {"ETag": "etag"}
    client = S3Client(
        bucket_name="bucket",
        endpoint_url="http://s3",
        region_name="region",
        aws_access_key_id="access",
        aws_secret_access_key="secret",
    )
    client.session = MagicMock()
    client.session.client.return_value.__aenter__.return_value = s3

    await client.upload_stream(_BytesReader(content), "org/m/main/file", PART_SIZE)

    assert [call.kwargs["Body"] for call in s3.upload_part.await_args_list] == expected_parts
    completed = s3.complete_multipart_upload.await_args.kwargs["MultipartUpload"]["Parts"]
    assert [part["PartNumber"] for part in completed] == list(range(1, len(expected_parts) + 1))


def test_default_part_size_covers_a_150_gib_file() -> None:
    config = ObjectStorageConfig(
        endpoint="http://s3",
        access_key="access",
        secret_key="secret",
        buckets=["bucket"],
        region="region",
    )

    assert config.upload_chunk_size * MAX_PARTS >= 150 * 1024**3
