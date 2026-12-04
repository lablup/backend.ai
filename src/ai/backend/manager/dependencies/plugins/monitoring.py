from __future__ import annotations

import logging
from collections.abc import AsyncGenerator, Mapping
from contextlib import asynccontextmanager
from dataclasses import dataclass
from typing import Any, override

from ai.backend.common.dependencies import NonMonitorableDependencyProvider, ResourceT
from ai.backend.common.etcd import AsyncEtcd
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.plugin.monitor import ManagerErrorPluginContext, ManagerStatsPluginContext

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


@dataclass
class MonitoringInput:
    """Input required for monitoring plugin setup.

    Separated from PluginsInput because the monitoring plugins are initialized after
    the domain stage.
    """

    etcd: AsyncEtcd
    local_config: Mapping[str, Any]
    allowed_plugins: set[str] | None
    disabled_plugins: set[str] | None


class MonitoringDependency(NonMonitorableDependencyProvider[MonitoringInput, ResourceT]):
    """Base class for monitoring plugin dependencies."""

    pass


class ErrorMonitorDependency(MonitoringDependency[ManagerErrorPluginContext]):
    """Provides ManagerErrorPluginContext lifecycle management."""

    @property
    @override
    def stage_name(self) -> str:
        return "error-monitor-plugin"

    @asynccontextmanager
    @override
    async def provide(
        self, setup_input: MonitoringInput
    ) -> AsyncGenerator[ManagerErrorPluginContext]:
        ctx = ManagerErrorPluginContext(setup_input.etcd, setup_input.local_config)
        await ctx.init(
            allowlist=setup_input.allowed_plugins,
        )
        log.info(
            "error monitor plugins initialized",
            plugin_names=", ".join(ctx.plugins.keys()),
        )
        try:
            yield ctx
        finally:
            await ctx.cleanup()


class StatsMonitorDependency(MonitoringDependency[ManagerStatsPluginContext]):
    """Provides ManagerStatsPluginContext lifecycle management.

    Does not use error_log_repository.
    """

    @property
    @override
    def stage_name(self) -> str:
        return "stats-monitor-plugin"

    @asynccontextmanager
    @override
    async def provide(
        self, setup_input: MonitoringInput
    ) -> AsyncGenerator[ManagerStatsPluginContext]:
        ctx = ManagerStatsPluginContext(setup_input.etcd, setup_input.local_config)
        await ctx.init(
            allowlist=setup_input.allowed_plugins,
        )
        log.info(
            "stats monitor plugins initialized",
            plugin_names=", ".join(ctx.plugins.keys()),
        )
        try:
            yield ctx
        finally:
            await ctx.cleanup()
