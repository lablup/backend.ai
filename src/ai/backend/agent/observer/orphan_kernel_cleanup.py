from __future__ import annotations

import logging
from typing import TYPE_CHECKING, Any, override

from ai.backend.agent.types import LifecycleEvent
from ai.backend.common.clients.valkey_client.valkey_schedule import ValkeyScheduleClient
from ai.backend.common.clients.valkey_client.valkey_schedule.client import (
    ORPHAN_KERNEL_THRESHOLD_SEC,
)
from ai.backend.common.events.event_types.kernel.types import KernelLifecycleEventReason
from ai.backend.common.observer.types import AbstractObserver
from ai.backend.common.types import KernelId, SessionId
from ai.backend.logging.structured import StructuredLogger

if TYPE_CHECKING:
    from ai.backend.agent.agent import AbstractAgent

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class OrphanKernelCleanupObserver(AbstractObserver):
    """
    Observer that periodically detects and cleans up orphan kernels.

    Orphan kernels are containers that exist in Agent but have been
    terminated from Manager's DB. Detection is based on comparing
    kernel.last_check with agent_last_check timestamps.

    Cleanup condition (strict):
        (agent_last_check exists) AND
        (kernel status exists in Redis) AND
        (kernel.last_check < agent_last_check - THRESHOLD)

    All other cases (no Redis entry, no agent_last_check, etc.) are skipped.
    """

    def __init__(
        self,
        agent: AbstractAgent[Any, Any],
        valkey_schedule_client: ValkeyScheduleClient,
    ) -> None:
        self._agent = agent
        self._valkey_schedule_client = valkey_schedule_client

    @property
    @override
    def name(self) -> str:
        return "orphan_kernel_cleanup"

    @override
    async def observe(self) -> None:
        # 1. Get agent's last_check timestamp
        agent_last_check = await self._valkey_schedule_client.get_agent_last_check(self._agent.id)
        if agent_last_check is None:
            # Manager hasn't checked this agent yet - do nothing
            log.debug("orphan kernel cleanup skipped, no agent last check", agent_id=self._agent.id)
            return

        # 2. Get kernels from registry
        kernel_registry = self._agent.kernel_registry
        if not kernel_registry:
            return

        # 3. Get kernel presence statuses (read-only)
        kernel_ids = list(kernel_registry.keys())
        statuses = await self._valkey_schedule_client.get_kernel_presence_batch(kernel_ids)

        # 4. Find orphan kernels
        orphan_kernels: list[tuple[KernelId, SessionId]] = []
        for kernel_id, kernel in kernel_registry.items():
            status = statuses.get(kernel_id)
            if status is None:
                # No Redis entry - skip (not enough info to decide)
                continue

            # Skip if last_check is None (not enough info to decide)
            if status.last_check is None:
                log.debug("orphan kernel check skipped, no last check", kernel_id=kernel_id)
                continue

            # Strict condition: kernel.last_check < agent_last_check - THRESHOLD
            if status.last_check < agent_last_check - ORPHAN_KERNEL_THRESHOLD_SEC:
                orphan_kernels.append((kernel_id, kernel.session_id))
                log.debug(
                    "orphan kernel detected",
                    kernel_id=kernel_id,
                    last_check=status.last_check,
                    agent_last_check=agent_last_check,
                    threshold_sec=ORPHAN_KERNEL_THRESHOLD_SEC,
                )

        # 5. Cleanup orphan kernels via lifecycle event
        for kernel_id, session_id in orphan_kernels:
            try:
                log.info("orphan kernel cleaning up", kernel_id=kernel_id, session_id=session_id)
                await self._agent.inject_container_lifecycle_event(
                    kernel_id,
                    session_id,
                    LifecycleEvent.DESTROY,
                    KernelLifecycleEventReason.NOT_FOUND_IN_MANAGER,
                    suppress_events=True,
                )
            except Exception:
                log.exception(
                    "orphan kernel cleanup failed", kernel_id=kernel_id, session_id=session_id
                )

    @override
    def observe_interval(self) -> float:
        return 300.0  # 5 minutes

    @classmethod
    @override
    def timeout(cls) -> float | None:
        return 30.0  # 30 seconds

    @override
    async def cleanup(self) -> None:
        pass
