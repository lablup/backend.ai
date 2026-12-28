"""Which kernels `sync_kernel_registry` reports to the manager as already terminated."""

from __future__ import annotations

import uuid
from typing import Any, cast
from unittest.mock import AsyncMock, MagicMock

from ai.backend.agent.server import AgentRPCServer
from ai.backend.common.types import KernelId


def _agent(*, creating: list[KernelId]) -> MagicMock:
    agent = MagicMock()
    agent.kernel_registry = {}
    agent._active_creates = dict.fromkeys(creating, MagicMock())
    agent.anycast_and_broadcast_event = AsyncMock()
    return agent


async def _sync(agent: MagicMock, kernel_ids: list[KernelId]) -> None:
    server = MagicMock()
    server.runtime.get_agent.return_value = agent
    server.error_monitor.capture_exception = AsyncMock()
    request = MagicMock()
    request.body = {
        "args": ([(str(kid), str(uuid.uuid4())) for kid in kernel_ids],),
        "kwargs": {},
    }
    await AgentRPCServer.sync_kernel_registry(cast(Any, server), request)


class TestSyncKernelRegistry:
    async def test_a_kernel_being_created_is_not_reported_as_terminated(self) -> None:
        creating, gone = KernelId(uuid.uuid4()), KernelId(uuid.uuid4())
        agent = _agent(creating=[creating])

        await _sync(agent, [creating, gone])

        agent.anycast_and_broadcast_event.assert_awaited_once()
        anycast, _ = agent.anycast_and_broadcast_event.await_args.args
        assert anycast.kernel_id == gone
