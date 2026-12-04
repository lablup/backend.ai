from __future__ import annotations

import logging
from abc import ABCMeta, abstractmethod
from typing import Any, override

from ai.backend.common.events.types import AbstractEvent
from ai.backend.common.types import AgentId
from ai.backend.logging.structured import StructuredLogger

from . import AbstractPlugin, BasePluginContext

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class AbstractEventDispatcherPlugin(AbstractPlugin, metaclass=ABCMeta):
    @override
    async def init(self, context: Any | None = None) -> None:
        pass

    @override
    async def cleanup(self) -> None:
        pass

    @abstractmethod
    async def handle_event(
        self,
        source: AgentId,
        event: AbstractEvent,
    ) -> None:
        raise NotImplementedError


class EventDispatcherPluginContext(BasePluginContext[AbstractEventDispatcherPlugin]):
    plugin_group = "backendai_event_dispatcher_v20"

    async def handle_event(
        self,
        context: None,
        source: AgentId,
        event: AbstractEvent,
    ) -> None:
        for plugin_instance in self.plugins.values():
            await plugin_instance.handle_event(source, event)
