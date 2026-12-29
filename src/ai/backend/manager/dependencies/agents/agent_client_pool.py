from __future__ import annotations

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager
from dataclasses import dataclass
from typing import override

from ai.backend.common.dependencies import NonMonitorableDependencyProvider
from ai.backend.manager.agent_cache import AgentRPCCache
from ai.backend.manager.clients.agent.pool import AgentClientPool
from ai.backend.manager.clients.agent.types import AgentPoolSpec


@dataclass
class AgentClientPoolInput:
    """Input required for agent client pool setup."""

    agent_cache: AgentRPCCache


class AgentClientPoolDependency(
    NonMonitorableDependencyProvider[AgentClientPoolInput, AgentClientPool],
):
    """Provides AgentClientPool lifecycle management."""

    @property
    @override
    def stage_name(self) -> str:
        return "agent-client-pool"

    @asynccontextmanager
    @override
    async def provide(self, setup_input: AgentClientPoolInput) -> AsyncGenerator[AgentClientPool]:
        """Initialize and provide an agent client pool.

        Args:
            setup_input: Input containing agent RPC cache

        Yields:
            Initialized AgentClientPool
        """
        pool = AgentClientPool(
            setup_input.agent_cache,
            AgentPoolSpec(
                health_check_interval=30.0,
                failure_threshold=3,
                recovery_timeout=60.0,
            ),
        )
        try:
            yield pool
        finally:
            await pool.close()
