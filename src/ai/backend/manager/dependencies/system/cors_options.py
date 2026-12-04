from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

import aiohttp_cors

from ai.backend.manager.api.rest.types import CORSOptions

from .base import SystemDependency


class CORSOptionsDependency(SystemDependency[CORSOptions]):
    """Provides CORS options configuration."""

    @property
    @override
    def stage_name(self) -> str:
        return "cors-options"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: object) -> AsyncGenerator[CORSOptions]:
        yield {
            "*": aiohttp_cors.ResourceOptions(
                allow_credentials=False, expose_headers="*", allow_headers="*"
            ),
        }
