from __future__ import annotations

import logging
from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

from ai.backend.common.plugin.hook import ALL_COMPLETED, PASSED
from ai.backend.common.plugin.hook_context import HookPluginContext
from ai.backend.logging.structured import StructuredLogger

from .base import PluginDependency, PluginsInput

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class HookPluginDependency(PluginDependency[HookPluginContext]):
    """Provides HookPluginContext lifecycle management.

    After initialization, dispatches ACTIVATE_MANAGER and raises
    RuntimeError if the hook result is not PASSED.
    """

    @property
    @override
    def stage_name(self) -> str:
        return "hook-plugin"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: PluginsInput) -> AsyncGenerator[HookPluginContext]:
        """Initialize and provide a HookPluginContext.

        Args:
            setup_input: Plugins input containing etcd and config

        Yields:
            Initialized HookPluginContext

        Raises:
            RuntimeError: If ACTIVATE_MANAGER hook dispatch does not pass
        """
        ctx = HookPluginContext(setup_input.etcd, setup_input.local_config)
        plugin_context = await setup_input.etcd.get_prefix("config/plugins")
        await ctx.init(
            context=plugin_context,
            allowlist=setup_input.allowed_plugins,
            blocklist=setup_input.disabled_plugins,
        )
        hook_result = await ctx.dispatch(
            "ACTIVATE_MANAGER",
            (),
            return_when=ALL_COMPLETED,
        )
        if hook_result.status != PASSED:
            raise RuntimeError("Could not activate the manager instance.")
        log.info("hook plugins initialized", plugin_names=", ".join(ctx.plugins.keys()))
        try:
            yield ctx
        finally:
            await ctx.cleanup()
