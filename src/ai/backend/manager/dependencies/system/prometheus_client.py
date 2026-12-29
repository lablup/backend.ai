from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from typing import override

from ai.backend.common.clients.http_client import ClientPool, tcp_client_session_factory
from ai.backend.common.dependencies import NonMonitorableDependencyProvider
from ai.backend.manager.clients.prometheus.client import PrometheusClient
from ai.backend.manager.clients.prometheus.fixed_query_builder import (
    ContainerLiveStatQueryBuilder,
    ContainerMetricQueryBuilder,
)
from ai.backend.manager.config.unified import ManagerUnifiedConfig


class PrometheusClientDependency(
    NonMonitorableDependencyProvider[ManagerUnifiedConfig, PrometheusClient],
):
    """Provides PrometheusClient with managed ClientPool lifecycle."""

    @property
    @override
    def stage_name(self) -> str:
        return "prometheus-client"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: ManagerUnifiedConfig) -> AsyncGenerator[PrometheusClient]:
        client_pool = ClientPool(tcp_client_session_factory)
        client = PrometheusClient(
            endpoint=f"http://{setup_input.metric.address.to_legacy()}/api/v1/",
            client_pool=client_pool,
            container_metric_query_builder=ContainerMetricQueryBuilder(
                setup_input.metric.timewindow
            ),
            container_live_stat_query_builder=ContainerLiveStatQueryBuilder(
                setup_input.metric.timewindow
            ),
        )
        try:
            yield client
        finally:
            await client_pool.close()
