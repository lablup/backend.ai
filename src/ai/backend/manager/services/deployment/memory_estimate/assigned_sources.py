"""Where the assigned amount calculator reads GPU memory from.

The calculator depends on the two ports; the concrete sources read the agent live stat
(Valkey), the agents of a resource group and the etcd accelerator settings.
"""

from __future__ import annotations

from abc import ABC, abstractmethod
from collections.abc import Collection, Mapping
from decimal import Decimal, InvalidOperation
from typing import Any, override
from uuid import UUID

from ai.backend.common.clients.valkey_client.valkey_stat.client import ValkeyStatClient
from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.etcd import AsyncEtcd
from ai.backend.common.types import BinarySize
from ai.backend.manager.data.agent.types import AgentData, AgentStatus
from ai.backend.manager.models.agent.searchers import AgentSearcher
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.repositories.agent.repository import AgentRepository

__all__ = (
    "AgentGpuMemorySource",
    "EtcdMemoryPerShareSource",
    "GpuMemorySource",
    "MemoryPerShareSource",
    "device_memory_from_live_stat",
)

_UNIT_MEM_KEY = "config/plugins/accelerator/{plugin}/unit_mem"


class GpuMemorySource(ABC):
    @abstractmethod
    async def device_memory_bytes(
        self,
        resource_group_name: str,
        designated_agent_ids: Collection[UUID],
        memory_metric_key: str,
    ) -> list[int]:
        """The total memory of every GPU of the alive, schedulable agents of the resource group.

        Only the designated agents when given. A GPU whose total is not reported is left out.
        """
        raise NotImplementedError


class MemoryPerShareSource(ABC):
    @abstractmethod
    async def memory_per_share_bytes(self, plugin: str) -> int | None:
        """The memory of one share of the accelerator plugin, ``None`` when not configured."""
        raise NotImplementedError


def device_memory_from_live_stat(live_stat: Mapping[str, Any] | None, metric_key: str) -> list[int]:
    """The per-device ``capacity`` of a memory measure in an agent live stat.

    The layout is ``{"devices": {<metric key>: {<device id>: {"capacity": "<bytes>"}}}}``
    (``ai.backend.agent.stats``).
    """
    if not live_stat:
        return []
    per_device = (live_stat.get("devices") or {}).get(metric_key) or {}
    capacities: list[int] = []
    for value in per_device.values():
        raw = value.get("capacity") if isinstance(value, Mapping) else None
        if raw is None:
            continue
        try:
            capacity = Decimal(str(raw))
        except InvalidOperation:
            continue
        if capacity.is_finite() and capacity > 0:
            capacities.append(int(capacity))
    return capacities


class AgentGpuMemorySource(GpuMemorySource):
    _agent_repository: AgentRepository
    _valkey_stat: ValkeyStatClient

    def __init__(self, agent_repository: AgentRepository, valkey_stat: ValkeyStatClient) -> None:
        self._agent_repository = agent_repository
        self._valkey_stat = valkey_stat

    @override
    async def device_memory_bytes(
        self,
        resource_group_name: str,
        designated_agent_ids: Collection[UUID],
        memory_metric_key: str,
    ) -> list[int]:
        agents: list[AgentData] = await self._agent_repository.search_agents_in_resource_group(
            ResourceGroupName(resource_group_name),
            AgentSearcher(pagination=NoPagination(), conditions=[]),
        )
        designated = set(designated_agent_ids)
        chosen = [
            agent
            for agent in agents
            if agent.status == AgentStatus.ALIVE
            and agent.schedulable
            and (not designated or agent.uuid in designated)
        ]
        if not chosen:
            return []
        stats = await self._valkey_stat.get_agent_statistics_batch([str(a.id) for a in chosen])
        memory: list[int] = []
        for stat in stats:
            memory.extend(device_memory_from_live_stat(stat, memory_metric_key))
        return memory


class EtcdMemoryPerShareSource(MemoryPerShareSource):
    _etcd: AsyncEtcd

    def __init__(self, etcd: AsyncEtcd) -> None:
        self._etcd = etcd

    @override
    async def memory_per_share_bytes(self, plugin: str) -> int | None:
        raw = await self._etcd.get(_UNIT_MEM_KEY.format(plugin=plugin))
        if raw is None:
            return None
        try:
            unit_mem = int(BinarySize.from_str(raw))
        except (ValueError, InvalidOperation):
            return None
        return unit_mem if unit_mem > 0 else None
