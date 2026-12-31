"""The size limits of the config are written into a presigned upload."""

from __future__ import annotations

import base64
import json

import pytest

from ai.backend.storage.config.unified import ObjectStorageConfig, PresignedUploadConfig
from ai.backend.storage.storages.object_storage import ObjectStorage


@pytest.mark.parametrize(
    ("min_size", "max_size", "expected"),
    [
        (5, 100, [["content-length-range", 5, 100]]),
        (None, 100, [["content-length-range", 0, 100]]),
        (0, 100, [["content-length-range", 0, 100]]),
        (5, None, []),
        (None, None, []),
    ],
)
async def test_size_limit(
    min_size: int | None, max_size: int | None, expected: list[list[str | int]]
) -> None:
    storage = ObjectStorage(
        "minio",
        ObjectStorageConfig(
            endpoint="http://127.0.0.1:9000",
            access_key="access",
            secret_key="secret",
            buckets=["models"],
            region="us-east-1",
            presigned_upload=PresignedUploadConfig(min_size=min_size, max_size=max_size),
        ),
    )

    response = await storage.generate_presigned_upload_url("org/model/main/config.json")

    policy = json.loads(base64.b64decode(response.fields["policy"]))
    assert [
        condition
        for condition in policy["conditions"]
        if isinstance(condition, list) and condition[0] == "content-length-range"
    ] == expected
