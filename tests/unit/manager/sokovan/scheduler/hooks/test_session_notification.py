"""Tests for ``SessionNotificationHook``."""

from __future__ import annotations

from datetime import UTC, datetime
from unittest.mock import AsyncMock
from uuid import uuid4

import pytest

from ai.backend.common.data.notification import NotificationRuleType
from ai.backend.common.events.dispatcher import EventProducer
from ai.backend.common.events.event_types.notification import NotificationTriggeredEvent
from ai.backend.common.types import ClusterMode, SessionId, SessionResult, SessionTypes
from ai.backend.manager.data.session.options import SessionHandlerOptions
from ai.backend.manager.data.session.types import (
    ImageSpec,
    MountSpec,
    ResourceSpec,
    SessionExecution,
    SessionIdentity,
    SessionInfo,
    SessionLifecycle,
    SessionMetadata,
    SessionMetrics,
    SessionNetwork,
    SessionStatus,
)
from ai.backend.manager.repositories.scheduler.repository import SchedulerRepository
from ai.backend.manager.sokovan.scheduler.hooks.session_notification import (
    SessionNotificationHook,
)
from ai.backend.manager.views.sokovan.session import SessionStatusTransition


def _session(status: SessionStatus, status_info: str | None = None) -> SessionInfo:
    session_id = SessionId(uuid4())
    now = datetime.now(UTC)
    return SessionInfo(
        identity=SessionIdentity(
            id=session_id,
            creation_id="creation",
            name=f"session-{session_id}",
            session_type=SessionTypes.INTERACTIVE,
            priority=0,
        ),
        metadata=SessionMetadata(
            name=f"session-{session_id}",
            domain_name="default",
            group_id=uuid4(),
            user_uuid=uuid4(),
            access_key="AKIATEST",
            session_type=SessionTypes.INTERACTIVE,
            priority=0,
            created_at=now,
            tag=None,
        ),
        resource=ResourceSpec(
            cluster_mode=ClusterMode.SINGLE_NODE.value,
            cluster_size=1,
            resource_group_name="default",
            target_sgroup_names=None,
            agent_ids=None,
        ),
        image=ImageSpec(images=["test-image:latest"], tag=None),
        mounts=MountSpec(vfolder_mounts=None),
        execution=SessionExecution(
            environ=None,
            bootstrap_script=None,
            startup_command=None,
            use_host_network=False,
            callback_url=None,
        ),
        lifecycle=SessionLifecycle(
            status=status,
            result=SessionResult.UNDEFINED,
            created_at=now,
            terminated_at=None,
            starts_at=None,
            status_changed=now,
            batch_timeout=None,
            status_info=status_info,
            status_data=None,
            status_history=None,
        ),
        metrics=SessionMetrics(num_queries=0, last_stat=None),
        network=SessionNetwork(network_type=None, network_id=None),
        handler_options=SessionHandlerOptions(),
    )


def _transition(
    session: SessionInfo, from_status: SessionStatus, to_status: SessionStatus
) -> SessionStatusTransition:
    return SessionStatusTransition(
        session_id=session.identity.id, from_status=from_status, to_status=to_status
    )


@pytest.fixture
def repository() -> AsyncMock:
    return AsyncMock(spec=SchedulerRepository)


@pytest.fixture
def event_producer() -> AsyncMock:
    return AsyncMock(spec=EventProducer)


@pytest.fixture
def hook(repository: AsyncMock, event_producer: AsyncMock) -> SessionNotificationHook:
    return SessionNotificationHook(repository, event_producer)


def _sent_events(event_producer: AsyncMock) -> list[NotificationTriggeredEvent]:
    return [call.args[0] for call in event_producer.anycast_event.await_args_list]


class TestSessionNotificationHook:
    async def test_running_produces_session_started(
        self,
        hook: SessionNotificationHook,
        repository: AsyncMock,
        event_producer: AsyncMock,
    ) -> None:
        session = _session(SessionStatus.RUNNING)
        repository.search_sessions_for_handler.return_value = [session]

        await hook.on_transitioned([
            _transition(session, SessionStatus.CREATING, SessionStatus.RUNNING)
        ])

        [event] = _sent_events(event_producer)
        assert event.rule_type == NotificationRuleType.SESSION_STARTED.value
        assert event.notification_data == {
            "session_id": str(session.identity.id),
            "session_name": session.identity.name,
            "session_type": "interactive",
            "cluster_mode": "single-node",
            "status": "RUNNING",
        }

    async def test_terminated_produces_session_terminated_with_reason(
        self,
        hook: SessionNotificationHook,
        repository: AsyncMock,
        event_producer: AsyncMock,
    ) -> None:
        session = _session(SessionStatus.TERMINATED, status_info="user-requested")
        repository.search_sessions_for_handler.return_value = [session]

        await hook.on_transitioned([
            _transition(session, SessionStatus.TERMINATING, SessionStatus.TERMINATED)
        ])

        [event] = _sent_events(event_producer)
        assert event.rule_type == NotificationRuleType.SESSION_TERMINATED.value
        assert event.notification_data == {
            "session_id": str(session.identity.id),
            "session_name": session.identity.name,
            "session_type": "interactive",
            "cluster_mode": "single-node",
            "status": "TERMINATED",
            "termination_reason": "user-requested",
        }

    async def test_started_follows_the_committed_status_not_the_current_one(
        self,
        hook: SessionNotificationHook,
        repository: AsyncMock,
        event_producer: AsyncMock,
    ) -> None:
        session = _session(SessionStatus.TERMINATING)
        repository.search_sessions_for_handler.return_value = [session]

        await hook.on_transitioned([
            _transition(session, SessionStatus.CREATING, SessionStatus.RUNNING)
        ])

        [event] = _sent_events(event_producer)
        assert event.rule_type == NotificationRuleType.SESSION_STARTED.value
        assert event.notification_data["status"] == "RUNNING"

    async def test_other_status_produces_nothing(
        self,
        hook: SessionNotificationHook,
        repository: AsyncMock,
        event_producer: AsyncMock,
    ) -> None:
        session = _session(SessionStatus.TERMINATING)
        repository.search_sessions_for_handler.return_value = [session]

        await hook.on_transitioned([
            _transition(session, SessionStatus.RUNNING, SessionStatus.TERMINATING)
        ])

        event_producer.anycast_event.assert_not_awaited()

    async def test_a_failed_send_does_not_drop_the_other_sessions(
        self,
        hook: SessionNotificationHook,
        repository: AsyncMock,
        event_producer: AsyncMock,
    ) -> None:
        first = _session(SessionStatus.RUNNING)
        second = _session(SessionStatus.RUNNING)
        repository.search_sessions_for_handler.return_value = [first, second]
        event_producer.anycast_event.side_effect = [RuntimeError("broker down"), None]

        await hook.on_transitioned([
            _transition(first, SessionStatus.CREATING, SessionStatus.RUNNING),
            _transition(second, SessionStatus.CREATING, SessionStatus.RUNNING),
        ])

        sent_ids = [e.notification_data["session_id"] for e in _sent_events(event_producer)]
        assert sent_ids == [str(first.identity.id), str(second.identity.id)]
