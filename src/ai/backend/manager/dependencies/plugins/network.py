from __future__ import annotations

import logging
from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.plugin.network import NetworkPluginContext

from .base import PluginDependency, PluginsInput

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class NetworkPluginDependency(PluginDependency[NetworkPluginContext]):
    """Provides NetworkPluginContext lifecycle management."""

    @property
    @override
    def stage_name(self) -> str:
        return "network-plugin"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: PluginsInput) -> AsyncGenerator[NetworkPluginContext]:
        """Initialize and provide a NetworkPluginContext.

        Args:
            setup_input: Plugins input containing etcd and config

        Yields:
            Initialized NetworkPluginContext
        """
        ctx = NetworkPluginContext(setup_input.etcd, setup_input.local_config)
        await ctx.init(
            context=setup_input.init_context,
            allowlist=setup_input.allowed_plugins,
            blocklist=setup_input.disabled_plugins,
        )
        log.info("network plugins initialized", plugin_names=", ".join(ctx.plugins.keys()))
        try:
            yield ctx
        finally:
            await ctx.cleanup()
