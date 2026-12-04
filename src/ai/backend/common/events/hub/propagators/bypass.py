import asyncio
import logging
import uuid
from collections.abc import AsyncIterator
from typing import override

from ai.backend.common.events.hub.hub import EventPropagator
from ai.backend.common.events.types import AbstractEvent
from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class AsyncBypassPropagator(EventPropagator):
    """
    A simple event propagator that uses an asyncio queue to propagate events.
    """

    _id: uuid.UUID
    _queue: asyncio.Queue[AbstractEvent | None]
    _closed: bool = False

    def __init__(self) -> None:
        self._id = uuid.uuid4()
        self._queue = asyncio.Queue()
        self._closed = False

    @override
    def id(self) -> uuid.UUID:
        """
        Get the unique identifier for the propagator.
        """
        return self._id

    async def receive(self) -> AsyncIterator[AbstractEvent]:
        """
        Receive events from the queue.
        This method is a generator that yields events until the queue is closed.
        """
        while not self._closed:
            event = await self._queue.get()
            try:
                if event is None:
                    break
                yield event
            except Exception:
                log.exception("event propagation failed")

    @override
    async def propagate_event(self, event: AbstractEvent) -> None:
        await self._queue.put(event)

    @override
    async def close(self) -> None:
        if self._closed:
            return
        self._closed = True
        await self._queue.put(None)
