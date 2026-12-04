import asyncio
import logging
import uuid
from collections.abc import AsyncIterator
from typing import override

from ai.backend.common.events.fetcher import EventFetcher
from ai.backend.common.events.hub.hub import EventPropagator
from ai.backend.common.events.types import AbstractEvent
from ai.backend.logging.structured import StructuredLogger

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class WithCachePropagator(EventPropagator):
    """
    WithCachePropagator is an event propagator that handles broadcast events.
    It fetches the last event for a given task ID from the cache and propagates events
    to a queue for broadcasted events.
    It allows to prevent timing issues by ensuring that the last event is fetched before yielding new events.
    """

    _id: uuid.UUID
    _event_fetcher: EventFetcher
    _queue: asyncio.Queue[AbstractEvent | None]
    _closed: bool = False

    def __init__(self, event_fetcher: EventFetcher) -> None:
        self._id = uuid.uuid4()
        self._event_fetcher = event_fetcher
        self._queue = asyncio.Queue()
        self._closed = False

    @override
    def id(self) -> uuid.UUID:
        """
        Get the unique identifier for the propagator.
        """
        return self._id

    async def _fetch_cached_event_safe(self, cache_id: str) -> AbstractEvent | None:
        """
        Safely fetch cached event, handling any errors that may occur.
        Returns None if fetching fails or no cached event exists.
        """
        try:
            return await self._event_fetcher.fetch_cached_event(cache_id)
        except Exception as e:
            log.warning("cached event fetch failed", exc_info=e, cache_id=cache_id)
            return None

    async def receive(self, cache_id: str) -> AsyncIterator[AbstractEvent]:
        """
        First, it fetches the last event for a given cache ID using the event fetcher.
        If the last event is not None, it yields that event.
        Then, it enters a loop to receive events from the queue until closed,
        checking for cached events periodically.
        """
        # Initial check for cached event
        cached_event = await self._fetch_cached_event_safe(cache_id)
        if cached_event is not None:
            yield cached_event

        while not self._closed:
            try:
                # Try to get from queue with a 30 second timeout
                event = await asyncio.wait_for(self._queue.get(), timeout=30.0)
                if event is None:
                    break
                yield event
            except TimeoutError:
                # On timeout, check for cached event again
                cached_event = await self._fetch_cached_event_safe(cache_id)
                if cached_event is not None:
                    yield cached_event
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
