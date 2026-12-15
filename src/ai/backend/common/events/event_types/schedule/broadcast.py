from __future__ import annotations

from typing import override
from uuid import UUID

from ai.backend.common.events.types import AbstractBroadcastEvent, EventDomain
from ai.backend.common.events.user_event.user_event import UserEvent


class ReplicaStatusChangedBroadcastEvent(AbstractBroadcastEvent):
    """A replica's status was changed by the route coordinator.

    The event names the replica and its revision; the `replicaStatusChanged`
    subscription reads the replica's current state when it receives the event.
    """

    replica_id: UUID
    deployment_id: UUID
    revision_id: UUID

    @classmethod
    @override
    def event_domain(cls) -> EventDomain:
        return EventDomain.MODEL_ROUTE

    @override
    def domain_id(self) -> str | None:
        return str(self.revision_id)

    @classmethod
    @override
    def event_name(cls) -> str:
        return "replica_status_changed"

    @override
    def user_event(self) -> UserEvent | None:
        return None
