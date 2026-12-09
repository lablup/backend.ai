from __future__ import annotations

import json

import pytest
import trafaret as t
from aiohttp import web
from aiohttp.test_utils import make_mocked_request

from ai.backend.common import validators as tx
from ai.backend.storage.utils import CheckParamSource, check_params

_RELPATH_CHECKER = t.Dict({
    t.Key("relpath"): tx.PurePath(relative_only=True) | t.List(tx.PurePath(relative_only=True)),
})


class TestCheckParams:
    async def test_a_failed_alternative_is_a_bad_request(self) -> None:
        request = make_mocked_request("GET", "/?relpath=/etc/x")
        with pytest.raises(web.HTTPBadRequest) as raised:
            async with check_params(request, _RELPATH_CHECKER, read_from=CheckParamSource.QUERY):
                pass
        assert raised.value.text is not None
        body = json.loads(raised.value.text)
        assert body["title"] == "Invalid API parameters"
        assert set(body["data"]["relpath"]) == {"0", "1"}

    async def test_valid_params_are_yielded(self) -> None:
        request = make_mocked_request("GET", "/?relpath=a/b")
        async with check_params(
            request, _RELPATH_CHECKER, read_from=CheckParamSource.QUERY
        ) as params:
            assert str(params["relpath"]) == "a/b"
