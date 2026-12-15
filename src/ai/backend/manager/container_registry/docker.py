import logging
from collections.abc import AsyncIterator
from http import HTTPStatus
from typing import cast, override

import aiohttp
import typing_extensions
import yarl

from ai.backend.common.docker import login as registry_login
from ai.backend.common.json import read_json
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.exceptions import ContainerRegistryProjectEmpty

from .base import BaseContainerRegistry

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class DockerHubRegistry(BaseContainerRegistry):
    @typing_extensions.deprecated(
        "Rescanning a whole Docker Hub account is disabled due to the API rate limit."
    )
    @override
    async def fetch_repositories(
        self,
        sess: aiohttp.ClientSession,
    ) -> AsyncIterator[str]:
        # We need some special treatment for the Docker Hub.
        raise DeprecationWarning(
            "Rescanning a whole Docker Hub account is disabled due to the API rate limit."
        )
        yield ""  # dead code to ensure the type of method

    async def fetch_repositories_legacy(
        self,
        sess: aiohttp.ClientSession,
    ) -> AsyncIterator[str]:
        params = {"page_size": "30"}
        username = self.registry_info.username
        hub_url = yarl.URL("https://hub.docker.com")
        repo_list_url: yarl.URL | None
        repo_list_url = hub_url / f"v2/repositories/{username}/"
        while repo_list_url is not None:
            async with sess.get(repo_list_url, params=params) as resp:
                if resp.status == 200:
                    data = await resp.json()
                    for item in data["results"]:
                        # skip legacy images
                        if item["name"].startswith("kernel-"):
                            continue
                        yield f"{username}/{item['name']}"
                else:
                    log.warning(
                        "registry repository list fetch failed",
                        registry_url=str(repo_list_url),
                        response_status=resp.status,
                    )
                    break
            repo_list_url = None
            next_page_link = data.get("next", None)
            if next_page_link:
                next_page_url = yarl.URL(next_page_link)
                repo_list_url = hub_url.with_path(next_page_url.path).with_query(
                    next_page_url.query
                )


class DockerRegistry_v2(BaseContainerRegistry):
    @override
    async def fetch_repositories(
        self,
        sess: aiohttp.ClientSession,
    ) -> AsyncIterator[str]:
        if not self.registry_info.project:
            raise ContainerRegistryProjectEmpty(self.registry_info.type, self.registry_info.project)  # ty: ignore[invalid-argument-type]

        # The credential should have the catalog search privilege.
        rqst_args = await registry_login(
            sess,
            self.registry_url,
            self.credentials,
            "registry:catalog:*",
        )
        catalog_url: yarl.URL | None
        catalog_url = (self.registry_url / "v2/_catalog").with_query(
            {"n": "30"},
        )
        while catalog_url is not None:
            async with sess.get(catalog_url, **rqst_args) as resp:
                if resp.status == HTTPStatus.OK:
                    data = await read_json(resp)
                    for item in data["repositories"]:
                        if item.startswith(self.registry_info.project):
                            yield item
                    log.debug(
                        "registry repositories found", repository_count=len(data["repositories"])
                    )
                else:
                    log.warning(
                        "registry catalog search not supported",
                        registry_url=str(self.registry_url),
                        response_status=resp.status,
                    )
                    break
                catalog_url = None
                next_page_link = resp.links.get("next")
                if next_page_link:
                    next_page_url = cast(yarl.URL, next_page_link["url"])
                    catalog_url = self.registry_url.with_path(next_page_url.path).with_query(
                        next_page_url.query
                    )
