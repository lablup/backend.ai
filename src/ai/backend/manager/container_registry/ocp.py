import logging
from collections.abc import AsyncIterator
from http import HTTPStatus
from typing import cast, override

import aiohttp
import yarl

from ai.backend.common.docker import login as registry_login
from ai.backend.common.json import read_json
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.exceptions import ContainerRegistryProjectEmpty

from .base import BaseContainerRegistry

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class OpenShiftPlatformContainerRegistry(BaseContainerRegistry):
    @override
    async def fetch_repositories(
        self,
        sess: aiohttp.ClientSession,
    ) -> AsyncIterator[str]:
        if not self.registry_info.project:
            raise ContainerRegistryProjectEmpty(self.registry_info.type, self.registry_info.project)  # ty: ignore[invalid-argument-type]

        # OpenShift Container Registry uses Docker Registry API v2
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
