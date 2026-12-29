from __future__ import annotations

import inspect
from unittest.mock import MagicMock
from uuid import uuid4

import pytest
from aiohttp import web

from ai.backend.appproxy.common.errors import ObjectNotFound
from ai.backend.appproxy.coordinator.api.proxy import ProxyRequestModel, proxy


class TestProxy:
    @pytest.fixture
    def root_ctx(self) -> MagicMock:
        return MagicMock()

    @pytest.fixture
    def request_with_root_ctx(self, root_ctx: MagicMock) -> MagicMock:
        request = MagicMock(spec=web.Request)
        request.app = {"_root.context": root_ctx}
        return request

    @pytest.mark.parametrize("token", ["", "not-a-uuid", "1234"], ids=["empty", "text", "digits"])
    async def test_a_malformed_token_is_rejected_as_a_missing_token(
        self, request_with_root_ctx: MagicMock, root_ctx: MagicMock, token: str
    ) -> None:
        params = ProxyRequestModel.model_validate({
            "app": "jupyter",
            "protocol": "http",
            "token": token,
            "session_id": str(uuid4()),
        })

        with pytest.raises(ObjectNotFound):
            await inspect.unwrap(proxy)(request_with_root_ctx, params)

        root_ctx.db.begin_readonly_session.assert_not_called()
