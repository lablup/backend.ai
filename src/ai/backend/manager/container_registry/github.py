import logging
from collections.abc import AsyncIterator
from typing import override

import aiohttp

from ai.backend.common.exception import ErrorDomain, ErrorOperation, PassthroughError
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.exceptions import ContainerRegistryProjectEmpty

from .base import (
    BaseContainerRegistry,
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class GitHubRegistry(BaseContainerRegistry):
    @override
    async def fetch_repositories(self, sess: aiohttp.ClientSession) -> AsyncIterator[str]:
        if not self.registry_info.project:
            raise ContainerRegistryProjectEmpty(self.registry_info.type, self.registry_info.project)  # ty: ignore[invalid-argument-type]

        project = self.registry_info.project
        access_token = self.registry_info.password
        extra = self.registry_info.extra or {}
        entity_type = extra.get("entity_type", None)

        if entity_type is None:
            raise RuntimeError("Entity type is not provided for GitHub registry!")

        base_url = f"https://api.github.com/{entity_type}/{project}/packages"

        headers = {
            "Authorization": f"Bearer {access_token}",
            "Accept": "application/vnd.github.v3+json",
        }
        page = 1

        while True:
            async with sess.get(
                base_url,
                headers=headers,
                params={"package_type": "container", "per_page": 30, "page": page},
            ) as response:
                if response.status == 200:
                    data = await response.json()
                    for repo in data:
                        yield f"{project}/{repo['name']}"
                    if "next" in response.links:
                        page += 1
                    else:
                        break
                else:
                    raise PassthroughError.from_http_status(
                        response.status,
                        domain=ErrorDomain.CONTAINER_REGISTRY,
                        operation=ErrorOperation.UPDATE,
                        error_message=f"Failed to fetch repositories! {response.status} error occurred.",
                    )
