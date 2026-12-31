"""Every HuggingFace request goes to the configured endpoint."""

from __future__ import annotations

import json
from collections.abc import Awaitable, Callable, Iterator
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread
from typing import Any, cast, override

import pytest

from ai.backend.common.data.storage.registries.types import ModelSortKey, ModelTarget
from ai.backend.storage.client.huggingface import HuggingFaceClient, HuggingFaceClientArgs

MODEL = ModelTarget(model_id="org/m", revision="main")
MODEL_INFO = {"id": "org/m", "sha": "abc", "siblings": [], "tags": []}
FILES = [{"type": "file", "path": "a.bin", "size": 1, "oid": "x"}]
RESPONSES: dict[str, Any] = {
    "/api/models": [MODEL_INFO],
    "/api/models/org/m/refs": {
        "branches": [{"name": "dev", "ref": "refs/heads/dev", "targetCommit": "abc"}],
        "converts": [],
        "tags": [],
    },
    "/api/models/org/m/revision/main": MODEL_INFO,
    "/api/models/org/m/tree/main": FILES,
    "/api/models/org/m/paths-info/main": FILES,
}


class Mirror(ThreadingHTTPServer):
    requested_paths: list[str]

    def __init__(self) -> None:
        super().__init__(("127.0.0.1", 0), MirrorHandler)
        self.requested_paths = []


class MirrorHandler(BaseHTTPRequestHandler):
    def do_GET(self) -> None:
        # `self.path` merges leading slashes, so read the path from the request line.
        path = self.requestline.split()[1].partition("?")[0]
        cast(Mirror, self.server).requested_paths.append(path)
        self.rfile.read(int(self.headers.get("Content-Length", 0)))
        body = json.dumps(RESPONSES.get(path, {})).encode()
        self.send_response(200 if path in RESPONSES else 404)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    do_POST = do_GET

    @override
    def log_message(self, format: str, *args: Any) -> None:
        pass


@pytest.fixture
def mirror() -> Iterator[Mirror]:
    with Mirror() as server:
        thread = Thread(target=server.serve_forever, args=(0.01,), daemon=True)
        thread.start()
        yield server
        server.shutdown()
        thread.join()


@pytest.mark.parametrize("suffix", ["", "/"], ids=["plain", "trailing-slash"])
@pytest.mark.parametrize(
    ("call", "expected_path"),
    [
        (lambda c: c.scan_models(limit=1, sort=ModelSortKey.DOWNLOADS), "/api/models"),
        (lambda c: c.list_model_revisions("org/m"), "/api/models/org/m/refs"),
        (lambda c: c.scan_model(MODEL), "/api/models/org/m/revision/main"),
        (lambda c: c.get_model_commit_hash(MODEL), "/api/models/org/m/revision/main"),
        (lambda c: c.list_model_filepaths(MODEL), "/api/models/org/m/tree/main"),
        (
            lambda c: c.list_model_files_info(MODEL, ["a.bin"]),
            "/api/models/org/m/paths-info/main",
        ),
    ],
    ids=["scan_models", "revisions", "scan_model", "commit_hash", "filepaths", "files_info"],
)
async def test_request_goes_to_the_endpoint(
    mirror: Mirror,
    call: Callable[[HuggingFaceClient], Awaitable[Any]],
    expected_path: str,
    suffix: str,
) -> None:
    endpoint = f"http://127.0.0.1:{mirror.server_port}{suffix}"
    client = HuggingFaceClient(HuggingFaceClientArgs(token="token", endpoint=endpoint))

    await call(client)

    assert mirror.requested_paths == [expected_path]


def test_download_url_of_an_endpoint_with_a_trailing_slash() -> None:
    client = HuggingFaceClient(HuggingFaceClientArgs(token=None, endpoint="http://mirror/"))

    assert client.get_download_url(MODEL, "a.bin") == "http://mirror/org/m/resolve/main/a.bin"
