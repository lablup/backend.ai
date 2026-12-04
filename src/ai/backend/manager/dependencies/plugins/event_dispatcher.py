from __future__ import annotations

import logging
from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

from ai.backend.common.plugin.event import EventDispatcherPluginContext
from ai.backend.logging.structured import StructuredLogger

from .base import PluginDependency, PluginsInput

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class EventDispatcherPluginDependency(PluginDependency[EventDispatcherPluginContext]):
    """Provides EventDispatcherPluginContext lifecycle management."""

    @property
    @override
    def stage_name(self) -> str:
        return "event-dispatcher-plugin"

    @asynccontextmanager
    @override
    async def provide(
        self, setup_input: PluginsInput
    ) -> AsyncGenerator[EventDispatcherPluginContext]:
        """Initialize and provide an EventDispatcherPluginContext.

        Args:
            setup_input: Plugins input containing etcd and config

        Yields:
            Initialized EventDispatcherPluginContext
        """
        ctx = EventDispatcherPluginContext(setup_input.etcd, setup_input.local_config)
        await ctx.init(
            context=setup_input.init_context,
            allowlist=setup_input.allowed_plugins,
            blocklist=setup_input.disabled_plugins,
        )
        log.info(
            "event dispatcher plugins initialized",
            plugin_names=", ".join(ctx.plugins.keys()),
        )
        try:
            yield ctx
        finally:
            await ctx.cleanup()
