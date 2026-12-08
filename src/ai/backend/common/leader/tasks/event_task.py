"""Event task implementation for producing events via EventProducer."""

from __future__ import annotations

import logging
from collections.abc import Callable
from dataclasses import dataclass
from typing import Final, override

from ai.backend.common.cron.base import PeriodicTask
from ai.backend.common.events.dispatcher import EventProducer
from ai.backend.common.events.types import AbstractAnycastEvent
from ai.backend.logging import BraceStyleAdapter

log = BraceStyleAdapter(logging.getLogger(__spec__.name))


@dataclass(frozen=True)
class EventTaskSpec:
    """Specification for an event-based periodic task."""

    name: str
    event_factory: Callable[[], AbstractAnycastEvent]
    interval: float
    initial_delay: float = 0.0


class EventProducerTask(PeriodicTask):
    """Periodic task that produces events via EventProducer."""

    _spec: Final[EventTaskSpec]
    _event_producer: Final[EventProducer]
    _failure_count: int

    def __init__(
        self,
        spec: EventTaskSpec,
        event_producer: EventProducer,
    ) -> None:
        """
        Initialize the event producer task.

        Args:
            spec: Event task specification
            event_producer: Event producer for sending events
        """
        self._spec = spec
        self._event_producer = event_producer
        self._failure_count = 0

    @override
    async def run(self) -> None:
        """Execute the task - produce an event."""
        try:
            event = self._spec.event_factory()
            await self._event_producer.anycast_event(event)
<<<<<<< HEAD
            log.debug("Event task {} produced event", self._spec.name)
        except Exception:
            log.exception("Failed to produce event for task {}", self._spec.name)
=======
            log.debug("leader event produced")
            if self._failure_count > 0:
                log.info("leader event production recovered", failure_count=self._failure_count)
                self._failure_count = 0
        except Exception as e:
            self._count_and_log_production_failure(e)

    def _count_and_log_production_failure(self, e: Exception) -> None:
        self._failure_count += 1
        log.error(
            "leader event production failed",
            exc_info=e if self._failure_count == 1 else None,
            error_repr=repr(e),
            failure_count=self._failure_count,
        )
>>>>>>> 15a906a0 (fix(BAI-2140): stop repeating tracebacks while Valkey rejects writes (#17654))

    @property
    @override
    def name(self) -> str:
        """Task name."""
        return self._spec.name

    @property
    @override
    def interval(self) -> float:
        """Interval between task executions."""
        return self._spec.interval

    @property
    @override
    def initial_delay(self) -> float:
        """Initial delay before first execution."""
        return self._spec.initial_delay
