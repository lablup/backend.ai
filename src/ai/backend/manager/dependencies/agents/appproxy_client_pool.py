from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

from ai.backend.common.dependencies import NonMonitorableDependencyProvider
from ai.backend.manager.clients.appproxy.client import AppProxyClientPool


class AppProxyClientPoolDependency(
    NonMonitorableDependencyProvider[None, AppProxyClientPool],
):
    """Provides AppProxyClientPool lifecycle management."""

    @property
    @override
    def stage_name(self) -> str:
        return "appproxy-client-pool"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: None) -> AsyncGenerator[AppProxyClientPool]:
        """Initialize and provide an app proxy client pool.

        Args:
            setup_input: Not used (no dependencies required)

        Yields:
            Initialized AppProxyClientPool
        """
        pool = AppProxyClientPool()
        try:
            yield pool
        finally:
            await pool.close()
