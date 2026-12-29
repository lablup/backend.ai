"""The request schemas of the generated OpenAPI document."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any

import pytest

from ai.backend.common.api_handlers import APIResponse, BaseRequestModel, BodyParam
from ai.backend.manager.api.rest.routing import RouteRegistry
from ai.backend.manager.openapi import generate_openapi


class _V1:
    class Filter(BaseRequestModel):
        resource_group: str

    class SearchInput(BaseRequestModel):
        filter: _V1.Filter


class _V2:
    class Filter(BaseRequestModel):
        scaling_group: str

    class SearchInput(BaseRequestModel):
        filter: _V2.Filter


class _CreateInput(BaseRequestModel):
    name: str


async def _search_v1(body: BodyParam[_V1.SearchInput]) -> APIResponse:
    raise NotImplementedError


async def _search_v2(body: BodyParam[_V2.SearchInput]) -> APIResponse:
    raise NotImplementedError


async def _create(body: BodyParam[_CreateInput]) -> APIResponse:
    raise NotImplementedError


@dataclass(frozen=True)
class _SearchRouteCase:
    path: str
    filter_fields: set[str]


class TestRequestSchemas:
    @pytest.fixture
    def openapi(self) -> dict[str, Any]:
        """Two routes whose models share their class names, and one with a name of its own."""
        registry = RouteRegistry.create("agents", {})
        registry.add("POST", "/v1/search", _search_v1)
        registry.add("POST", "/v2/search", _search_v2)
        registry.add("POST", "/create", _create)
        registry.app["prefix"] = registry.prefix
        return generate_openapi([registry.app])

    def _resolve(self, openapi: dict[str, Any], schema: dict[str, Any]) -> dict[str, Any]:
        prefix, _, name = schema["$ref"].rpartition("/")
        assert prefix == "#/components/schemas"
        return openapi["components"]["schemas"][name]

    @pytest.mark.parametrize(
        "case",
        [
            _SearchRouteCase(path="/agents/v1/search", filter_fields={"resource_group"}),
            _SearchRouteCase(path="/agents/v2/search", filter_fields={"scaling_group"}),
        ],
        ids=lambda case: case.path,
    )
    def test_models_sharing_a_class_name_keep_their_own_fields(
        self, openapi: dict[str, Any], case: _SearchRouteCase
    ) -> None:
        body = openapi["paths"][case.path]["post"]["requestBody"]["content"]["application/json"]

        search_input = self._resolve(openapi, body["schema"])
        search_filter = self._resolve(openapi, search_input["properties"]["filter"])

        assert set(search_filter["properties"]) == case.filter_fields

    def test_model_with_a_class_name_of_its_own_keeps_the_name(
        self, openapi: dict[str, Any]
    ) -> None:
        body = openapi["paths"]["/agents/create"]["post"]["requestBody"]["content"]

        assert body["application/json"]["schema"] == {"$ref": "#/components/schemas/_CreateInput"}
