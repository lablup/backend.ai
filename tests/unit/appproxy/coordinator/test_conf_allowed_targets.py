from __future__ import annotations

import uuid
from dataclasses import dataclass
from http import HTTPStatus
from ipaddress import ip_network
from typing import Any
from unittest.mock import MagicMock

import pytest
from aiohttp import web

from ai.backend.appproxy.common.types import SessionConfig
from ai.backend.appproxy.coordinator.api.conf import conf_v2
from ai.backend.appproxy.coordinator.api.types import ConfRequestModel
from ai.backend.appproxy.coordinator.config import AllowedTargetsConfig
from ai.backend.appproxy.coordinator.errors.target import ProxyTargetNotAllowedError
from ai.backend.appproxy.coordinator.server import exception_middleware
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.entity.user import UserID

_SECRET = "appproxy-api-secret"


@dataclass(frozen=True)
class _ConfOutsideAllowedNetworksSituation:
    client: Any
    root_ctx: MagicMock
    body: str


@pytest.fixture
async def conf_with_a_kernel_host_outside_the_allowed_networks(
    aiohttp_client: Any,
) -> _ConfOutsideAllowedNetworksSituation:
    app = web.Application(middlewares=[exception_middleware])
    root_ctx = MagicMock()
    root_ctx.local_config.proxy_coordinator.allow_unauthorized_configure_request = False
    root_ctx.local_config.proxy_coordinator.allowed_targets = AllowedTargetsConfig(
        networks=[ip_network("10.0.0.0/24")], port_range=None
    )
    root_ctx.local_config.secrets.api_secret = _SECRET
    app["_root.context"] = root_ctx
    app.router.add_post("/v2/conf", conf_v2)
    return _ConfOutsideAllowedNetworksSituation(
        client=await aiohttp_client(app),
        root_ctx=root_ctx,
        body=ConfRequestModel(
            kernel_host="192.168.0.10",
            kernel_port=30000,
            session=SessionConfig(
                id=SessionID(uuid.uuid4()),
                user_uuid=UserID(uuid.uuid4()),
                project_id=ProjectID(uuid.uuid4()),
                access_key="AKIAIOSFODNN7EXAMPLE",
                domain_name="default",
            ),
        ).model_dump_json(),
    )


class TestConfAllowedTargets:
    async def test_refused_without_storing_a_token(
        self,
        conf_with_a_kernel_host_outside_the_allowed_networks: _ConfOutsideAllowedNetworksSituation,
    ) -> None:
        situation = conf_with_a_kernel_host_outside_the_allowed_networks

        resp = await situation.client.post(
            "/v2/conf", data=situation.body, headers={"X-BackendAI-Token": _SECRET}
        )

        assert resp.status == HTTPStatus.BAD_REQUEST
        assert (await resp.json())["type"] == ProxyTargetNotAllowedError.error_type
        situation.root_ctx.db.begin_session.assert_not_called()
