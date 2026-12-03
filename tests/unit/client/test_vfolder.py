<<<<<<< HEAD
import ssl
from collections.abc import Iterator, Mapping
=======
from __future__ import annotations

import asyncio
import ssl
from collections.abc import AsyncIterator, Iterator
>>>>>>> 85ce9f432 (fix(client): honor configured timeouts in vfolder download (#17449))
from dataclasses import dataclass
from http import HTTPStatus
from pathlib import Path
from unittest import mock
from unittest.mock import AsyncMock
from uuid import UUID

import aiohttp
import pytest
<<<<<<< HEAD
from aioresponses import aioresponses
from yarl import URL

from ai.backend.client.config import API_VERSION, APIConfig
from ai.backend.client.exceptions import BackendClientError
from ai.backend.client.func.vfolder import VFolderByName
from ai.backend.client.session import Session
=======
from aiohttp import web
from aiohttp.test_utils import TestServer
from yarl import URL

from ai.backend.client.config import APIConfig, set_config
from ai.backend.client.exceptions import BackendConnectError
from ai.backend.client.func.vfolder import VFolderByName
from ai.backend.client.session import api_session
>>>>>>> 85ce9f432 (fix(client): honor configured timeouts in vfolder download (#17449))

_MAX_DOWNLOAD_RETRIES = 3


def build_url(config: APIConfig, path: str, params: Mapping[str, str | int] | None = None) -> URL:
    base_url = config.endpoint.path.rstrip("/")
    query_path = path.lstrip("/") if len(path) > 0 else ""
    path = f"{base_url}/{query_path}"
    canonical_url = config.endpoint.with_path(path)
    if params:
        canonical_url = canonical_url.with_query(params)
    return canonical_url


@pytest.fixture(scope="module", autouse=True)
def api_version() -> Iterator[None]:
    mock_nego_func = AsyncMock()
    mock_nego_func.return_value = API_VERSION
    with mock.patch("ai.backend.client.session._negotiate_api_version", mock_nego_func):
        yield


def test_create_vfolder() -> None:
    with Session() as session, aioresponses() as m:
        payload = {
            "id": "fake-vfolder-id",
            "name": "fake-vfolder-name",
            "host": "local",
        }
        m.post(build_url(session.config, "/folders"), status=HTTPStatus.CREATED, payload=payload)
        resp = session.VFolder.create("fake-vfolder-name")
        assert resp == payload  # type: ignore[comparison-overlap]


def test_create_vfolder_in_other_host() -> None:
    with Session() as session, aioresponses() as m:
        payload = {
            "id": "fake-vfolder-id",
            "name": "fake-vfolder-name",
            "host": "fake-vfolder-host",
        }
        m.post(build_url(session.config, "/folders"), status=HTTPStatus.CREATED, payload=payload)
        resp = session.VFolder.create("fake-vfolder-name", "fake-vfolder-host")
        assert resp == payload  # type: ignore[comparison-overlap]


def test_list_vfolders() -> None:
    with Session() as session, aioresponses() as m:
        payload = [
            {
                "name": "fake-vfolder1",
                "id": "fake-vfolder1-id",
                "host": "fake-vfolder1-host",
                "is_owner": True,
                "permissions": "wd",
            },
            {
                "name": "fake-vfolder2",
                "id": "fake-vfolder2-id",
                "host": "fake-vfolder2-host",
                "is_owner": True,
                "permissions": "wd",
            },
        ]
        m.get(build_url(session.config, "/folders"), status=HTTPStatus.OK, payload=payload)
        resp = session.VFolder.list()
        assert resp == payload  # type: ignore[comparison-overlap]


def test_delete_vfolder() -> None:
    with Session() as session, aioresponses() as m:
        vfolder_name = "fake-vfolder-name"
        source_vfolder_uuid: UUID = UUID("c59395cd-ac91-4cd3-a1b0-3d2568aa2d04")
        m.get(
            build_url(session.config, "/folders/_/id"),
            status=HTTPStatus.OK,
            payload={"id": source_vfolder_uuid.hex},
        )
        m.delete(build_url(session.config, "/folders"), status=HTTPStatus.NO_CONTENT)
        resp = session.VFolder(vfolder_name).delete()
        assert resp == {}  # type: ignore[comparison-overlap]


def test_vfolder_get_info() -> None:
    with Session() as session, aioresponses() as m:
        vfolder_name = "fake-vfolder-name"
        payload = {
            "name": vfolder_name,
            "id": "fake-vfolder-id",
            "host": "fake-vfolder-host",
            "numFiles": 5,
            "created": "2018-06-02 09:04:15.585917+00:00",
            "is_owner": True,
            "permission": "wd",
        }
        source_vfolder_uuid: UUID = UUID("c59395cd-ac91-4cd3-a1b0-3d2568aa2d04")
        m.get(
            build_url(session.config, "/folders/_/id"),
            status=HTTPStatus.OK,
            payload={"id": source_vfolder_uuid.hex},
        )
        m.get(
            build_url(session.config, f"/folders/{source_vfolder_uuid.hex}"),
            status=HTTPStatus.OK,
            payload=payload,
        )
        resp = session.VFolder(vfolder_name).info()
        assert resp == payload  # type: ignore[comparison-overlap]


def test_vfolder_delete_files() -> None:
    with Session() as session, aioresponses() as m:
        vfolder_name = "fake-vfolder-name"
        files = ["fake-file1", "fake-file2"]
        source_vfolder_uuid: UUID = UUID("c59395cd-ac91-4cd3-a1b0-3d2568aa2d04")
        m.get(
            build_url(session.config, "/folders/_/id"),
            status=HTTPStatus.OK,
            payload={"id": source_vfolder_uuid.hex},
        )
        m.delete(
            build_url(session.config, f"/folders/{source_vfolder_uuid.hex}/delete-files"),
            status=HTTPStatus.OK,
            payload={},
        )
        resp = session.VFolder(vfolder_name).delete_files(files)
        assert resp == "{}"  # type: ignore[comparison-overlap]


def test_vfolder_list_files() -> None:
    with Session() as session, aioresponses() as m:
        vfolder_name = "fake-vfolder-name"
        payload = {
            "files": [
                {
                    "mode": "-rw-r--r--",
                    "size": 4751244,
                    "ctime": 1528277299.2744732,
                    "mtime": 1528277299.2744732,
                    "atime": 1528277300.7658687,
                    "filename": "bigtxt.txt",
                },
                {
                    "mode": "-rw-r--r--",
                    "size": 200000,
                    "ctime": 1528333257.6576185,
                    "mtime": 1528288069.625786,
                    "atime": 1528332829.692922,
                    "filename": "200000",
                },
            ],
            "folder_path": "/mnt/local/1f6bd27fde1248cabfb50306ea83fc0a",
        }
        source_vfolder_uuid: UUID = UUID("c59395cd-ac91-4cd3-a1b0-3d2568aa2d04")
        m.get(
            build_url(session.config, "/folders/_/id"),
            status=HTTPStatus.OK,
            payload={"id": source_vfolder_uuid.hex},
        )
        m.get(
            build_url(
                session.config,
                f"/folders/{source_vfolder_uuid.hex}/files",
                params={"path": "."},
            ),
            status=HTTPStatus.OK,
            payload=payload,
        )
        resp = session.VFolder(vfolder_name).list_files(".")
        assert resp == payload  # type: ignore[comparison-overlap]


def test_vfolder_invite() -> None:
    with Session() as session, aioresponses() as m:
        vfolder_name = "fake-vfolder-name"
        user_ids = ["user1@lablup.com", "user2@lablup.com"]
        payload = {"invited_ids": user_ids}
        source_vfolder_uuid: UUID = UUID("c59395cd-ac91-4cd3-a1b0-3d2568aa2d04")
        m.get(
            build_url(session.config, "/folders/_/id"),
            status=HTTPStatus.OK,
            payload={"id": source_vfolder_uuid.hex},
        )
        m.post(
            build_url(session.config, f"/folders/{source_vfolder_uuid.hex}/invite"),
            status=HTTPStatus.CREATED,
            payload=payload,
        )
        resp = session.VFolder(vfolder_name).invite("rw", user_ids)
        assert resp == payload  # type: ignore[comparison-overlap]


def test_vfolder_invitations() -> None:
    with Session() as session, aioresponses() as m:
        payload = {
            "invitations": [
                {
                    "id": "fake-invitation-id",
                    "inviter": "inviter@lablup.com",
                    "perm": "ro",
                    "vfolder_id": "fake-vfolder-id",
                },
            ],
        }
        m.get(
            build_url(session.config, "/folders/invitations/list"),
            status=HTTPStatus.OK,
            payload=payload,
        )
        resp = session.VFolder.invitations()
        assert resp == payload  # type: ignore[comparison-overlap]


def test_vfolder_accept_invitation() -> None:
    with Session() as session, aioresponses() as m:
        payload = {
            "msg": "User invitee@lablup.com now can access vfolder fake-vfolder-id",
        }
        m.post(
            build_url(session.config, "/folders/invitations/accept"),
            status=HTTPStatus.OK,
            payload=payload,
        )
        resp = session.VFolder.accept_invitation("inv-id")
        assert resp == payload  # type: ignore[comparison-overlap]


def test_vfolder_delete_invitation() -> None:
    with Session() as session, aioresponses() as m:
        payload = {"msg": "Vfolder invitation is deleted: fake-inv-id."}
        m.delete(
            build_url(session.config, "/folders/invitations/delete"),
            status=HTTPStatus.OK,
            payload=payload,
        )
        resp = session.VFolder.delete_invitation("inv-id")
        assert resp == payload  # type: ignore[comparison-overlap]


def test_vfolder_clone() -> None:
    with Session() as session, aioresponses() as m:
        source_vfolder_name = "fake-source-vfolder-name"
        target_vfolder_name = "fake-target-vfolder-name"
        payload = {
            "target_name": target_vfolder_name,
            "target_host": "local",
            "permission": "rw",
            "usage_mode": "general",
        }
        source_vfolder_uuid: UUID = UUID("c59395cd-ac91-4cd3-a1b0-3d2568aa2d04")
        m.get(
            build_url(session.config, "/folders/_/id"),
            status=HTTPStatus.OK,
            payload={"id": source_vfolder_uuid.hex},
        )
        m.post(
            build_url(session.config, f"/folders/{source_vfolder_uuid.hex}/clone"),
            status=HTTPStatus.CREATED,
            payload=payload,
        )
        resp = session.VFolder(source_vfolder_name).clone(target_vfolder_name)
        assert resp == payload  # type: ignore[comparison-overlap]


def test_vfolder_force_delete() -> None:
    with Session() as session, aioresponses() as m:
        vfolder_uuid = UUID("c59395cd-ac91-4cd3-a1b0-3d2568aa2d04")
        m.get(
            build_url(session.config, "/folders/_/id"),
            status=HTTPStatus.OK,
            payload={"id": vfolder_uuid.hex},
        )
        m.delete(
            build_url(session.config, f"/folders/{vfolder_uuid.hex}/force"),
            status=HTTPStatus.NO_CONTENT,
            payload={},
        )
        resp = session.VFolder("", id=vfolder_uuid).force_delete()
    assert resp == {}  # type: ignore[comparison-overlap]


@dataclass(frozen=True)
class _FailingDownloadCase:
    id: str
    connection_error: aiohttp.ClientConnectorError
    expected_error: type[Exception]
    expected_attempts: int


@dataclass(frozen=True)
class _FailingDownload:
    storage_proxy_get: mock.MagicMock
    vfolder: VFolderByName
    file_path: Path


class TestVFolderDownload:
    @pytest.fixture
    def failing_download(
        self, case: _FailingDownloadCase, tmp_path: Path
    ) -> Iterator[_FailingDownload]:
        with mock.patch.object(
            aiohttp.ClientSession, "get", side_effect=case.connection_error
        ) as storage_proxy_get:
            yield _FailingDownload(
                storage_proxy_get=storage_proxy_get,
                vfolder=VFolderByName("myfolder"),
                file_path=tmp_path / "data.bin",
            )

    @pytest.mark.parametrize(
        "case",
        [
            _FailingDownloadCase(
                id="certificate-not-verified",
                connection_error=aiohttp.ClientConnectorCertificateError(
                    mock.MagicMock(host="storage.example", port=6022),
                    ssl.SSLCertVerificationError(1, "certificate verify failed"),
                ),
                expected_error=BackendClientError,
                expected_attempts=1,
            ),
            _FailingDownloadCase(
                id="connection-refused",
                connection_error=aiohttp.ClientConnectorError(
                    mock.MagicMock(host="storage.example", port=6022),
                    ConnectionRefusedError(111, "Connection refused"),
                ),
                expected_error=RuntimeError,
                expected_attempts=_MAX_DOWNLOAD_RETRIES,
            ),
        ],
        ids=lambda case: case.id,
    )
    async def test_retries_only_errors_other_than_certificate_verification(
        self, case: _FailingDownloadCase, failing_download: _FailingDownload
    ) -> None:
        with pytest.raises(case.expected_error):
            await failing_download.vfolder._download_file(
                failing_download.file_path,
                URL("https://storage.example:6022/download"),
                chunk_size=1024,
                max_retries=_MAX_DOWNLOAD_RETRIES,
                show_progress=False,
            )

        assert failing_download.storage_proxy_get.call_count == case.expected_attempts


class TestVFolderDownloadReadTimeout:
    @pytest.fixture
    async def stalled_storage_proxy(self) -> AsyncIterator[TestServer]:
        release = asyncio.Event()

        async def stalled_handler(request: web.Request) -> web.StreamResponse:
            await release.wait()
            return web.Response(body=b"never sent")

        app = web.Application()
        app.router.add_get("/download", stalled_handler)
        async with TestServer(app) as server:
            try:
                yield server
            finally:
                release.set()

    @pytest.mark.parametrize("config_source", ["global_config", "api_session"])
    async def test_stalled_storage_proxy_honors_configured_read_timeout(
        self,
        tmp_path: Path,
        defconfig: APIConfig,
        stalled_storage_proxy: TestServer,
        config_source: str,
    ) -> None:
        config = APIConfig(
            endpoint=defconfig.endpoint,
            access_key=defconfig.access_key,
            secret_key=defconfig.secret_key,
            read_timeout=0.2,
        )
        session_token = None
        if config_source == "api_session":
            session_token = api_session.set(mock.Mock(config=config))
        else:
            set_config(config)
        try:
            # The default aiohttp timeout (300s) would outlast this guard.
            with pytest.raises(aiohttp.ServerTimeoutError):
                await asyncio.wait_for(
                    VFolderByName("myfolder")._download_file(
                        tmp_path / "data.bin",
                        stalled_storage_proxy.make_url("/download"),
                        chunk_size=1024,
                        max_retries=1,
                        show_progress=False,
                    ),
                    timeout=5,
                )
        finally:
            if session_token is not None:
                api_session.reset(session_token)
            set_config(defconfig)
