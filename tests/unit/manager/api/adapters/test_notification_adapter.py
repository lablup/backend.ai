"""The notification adapter refuses a spec of another kind than the channel type."""

from __future__ import annotations

from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest

from ai.backend.common.data.entity.notification import NotificationChannelID
from ai.backend.common.data.notification import WebhookSpec
from ai.backend.common.dto.manager.v2.notification.request import (
    CreateNotificationChannelInput,
    NotificationChannelSpecInputDTO,
    WebhookSpecInputDTO,
)
from ai.backend.common.dto.manager.v2.notification.types import NotificationChannelTypeDTO
from ai.backend.manager.api.adapters.notification.adapter import NotificationAdapter
from ai.backend.manager.errors.notification import InvalidNotificationSpec
from ai.backend.manager.models.notification.updaters import NotificationChannelUpdater
from ai.backend.manager.types import OptionalState


@pytest.fixture
def processors() -> MagicMock:
    processors = MagicMock()
    processors.create_channel.run = AsyncMock()
    return processors


@pytest.fixture
def adapter(processors: MagicMock) -> NotificationAdapter:
    return NotificationAdapter(processors)


async def test_create_channel_with_other_spec_kind_is_rejected(
    adapter: NotificationAdapter, processors: MagicMock
) -> None:
    input = CreateNotificationChannelInput(
        name="ch",
        channel_type=NotificationChannelTypeDTO.EMAIL,
        spec=NotificationChannelSpecInputDTO(webhook=WebhookSpecInputDTO(url="https://e.com/h")),
    )

    with pytest.raises(InvalidNotificationSpec) as exc_info:
        await adapter.create_channel(input, uuid4())

    assert exc_info.value.status_code == 400
    processors.create_channel.run.assert_not_called()


def test_update_with_spec_guards_the_stored_channel_type() -> None:
    updater = NotificationChannelUpdater(
        channel_id=NotificationChannelID(uuid4()),
        spec=OptionalState.update(WebhookSpec(url="https://e.com/h")),
    )

    checks = updater.guard_checks()

    assert len(checks) == 1
    assert isinstance(checks[0].error, InvalidNotificationSpec)
    assert checks[0].error.status_code == 400


def test_update_without_spec_has_no_guard() -> None:
    updater = NotificationChannelUpdater(channel_id=NotificationChannelID(uuid4()))

    assert updater.guard_checks() == ()
