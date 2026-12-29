"""Post-transition hook that produces the session notification events."""

from __future__ import annotations

import logging
from collections.abc import Sequence
from datetime import UTC, datetime
from typing import override

from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.common.data.notification.messages import (
    NotifiableMessage,
    SessionStartedMessage,
    SessionTerminatedMessage,
)
from ai.backend.common.events.dispatcher import EventProducer
from ai.backend.common.events.event_types.notification import NotificationTriggeredEvent
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.data.session.types import SessionInfo, SessionStatus
from ai.backend.manager.models.session.searchable_fields import SessionSearchableFields
from ai.backend.manager.models.session.searchers import SessionInfoSearcher
from ai.backend.manager.models.specs.pagination import NoPagination
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.sokovan.scheduler.hooks.post_transition import PostTransitionHook
from ai.backend.manager.views.sokovan.session import SessionStatusTransition

log = StructuredLogger(logging.getLogger(__name__))


class SessionNotificationHook(PostTransitionHook):
    """Produces `SESSION_STARTED` on RUNNING and `SESSION_TERMINATED` on TERMINATED."""

    _repository: SchedulerRepository
    _event_producer: EventProducer

    def __init__(self, repository: SchedulerRepository, event_producer: EventProducer) -> None:
        self._repository = repository
        self._event_producer = event_producer

    @override
    async def on_transitioned(self, transitions: Sequence[SessionStatusTransition]) -> None:
        searcher = SessionInfoSearcher(
            pagination=NoPagination(),
            conditions=[
                SessionSearchableFields.own.id.filter.in_(
                    UUIDInMatchSpec(values=[t.session_id for t in transitions], negated=False)
                )
            ],
        )
        # The registry hands a hook one group of transitions sharing one ``to_status``.
        to_status = transitions[0].to_status
        sessions = await self._repository.search_sessions_for_handler(searcher)
        for session in sessions:
            message = self._build_message(session, to_status)
            if message is None:
                continue
            event = NotificationTriggeredEvent(
                rule_type=message.rule_type().value,
                timestamp=datetime.now(UTC),
                notification_data=message.model_dump(),
            )
            # One session's failure must not drop the notifications of the others.
            try:
                await self._event_producer.anycast_event(event)
            except Exception:
                log.exception("session notification failed", session_id=session.identity.id)

    @staticmethod
    def _build_message(session: SessionInfo, to_status: SessionStatus) -> NotifiableMessage | None:
        match to_status:
            case SessionStatus.RUNNING:
                return SessionStartedMessage(
                    session_id=str(session.identity.id),
                    session_name=session.identity.name,
                    session_type=str(session.identity.session_type),
                    cluster_mode=session.resource.cluster_mode,
                    status=to_status.value,
                )
            case SessionStatus.TERMINATED:
                return SessionTerminatedMessage(
                    session_id=str(session.identity.id),
                    session_name=session.identity.name,
                    session_type=str(session.identity.session_type),
                    cluster_mode=session.resource.cluster_mode,
                    status=to_status.value,
                    termination_reason=session.lifecycle.status_info,
                )
            case _:
                return None
