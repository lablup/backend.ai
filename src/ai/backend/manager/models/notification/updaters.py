from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass, field
from typing import Any, override

from sqlalchemy.orm import InstrumentedAttribute

from ai.backend.common.data.entity.notification import (
    NotificationChannelID,
    NotificationRuleID,
)
from ai.backend.common.data.notification import NotificationChannelType, WebhookSpec
from ai.backend.common.data.notification.types import EmailSpec
from ai.backend.manager.data.notification.types import (
    NotificationChannelData,
    NotificationRuleData,
)
from ai.backend.manager.errors.notification import InvalidNotificationSpec
from ai.backend.manager.models.notification.row import (
    NotificationChannelRow,
    NotificationRuleRow,
)
from ai.backend.manager.models.notification.searchable_fields import (
    NotificationChannelSearchableFields,
    NotificationRuleSearchableFields,
)
from ai.backend.manager.models.specs.types import GuardCheck, IntegrityErrorCheck
from ai.backend.manager.models.specs.updater import DataUpdater, GuardedDataUpdater
from ai.backend.manager.types import OptionalState, TriState


def channel_type_of(spec: WebhookSpec | EmailSpec) -> NotificationChannelType:
    if isinstance(spec, WebhookSpec):
        return NotificationChannelType.WEBHOOK
    return NotificationChannelType.EMAIL


@dataclass
class NotificationChannelUpdater(
    GuardedDataUpdater[NotificationChannelRow, NotificationChannelData]
):
    channel_id: NotificationChannelID
    """UpdaterSpec for notification channel updates."""

    name: OptionalState[str] = field(default_factory=OptionalState[str].nop)
    description: TriState[str] = field(default_factory=TriState[str].nop)
    spec: OptionalState[WebhookSpec | EmailSpec] = field(
        default_factory=OptionalState[WebhookSpec | EmailSpec].nop
    )
    enabled: OptionalState[bool] = field(default_factory=OptionalState[bool].nop)

    @property
    @override
    def row_class(self) -> type[NotificationChannelRow]:
        return NotificationChannelRow

    @override
    def target_id_column(self) -> InstrumentedAttribute[Any]:
        return NotificationChannelRow.id

    @override
    def target_id_value(self) -> NotificationChannelID:
        return self.channel_id

    @override
    def guard_checks(self) -> Sequence[GuardCheck]:
        spec = self.spec.optional_value()
        if spec is None:
            return ()
        channel_type = channel_type_of(spec)
        return (
            GuardCheck(
                condition=NotificationChannelSearchableFields.own.channel_type.filter.equals(
                    channel_type
                ),
                error=InvalidNotificationSpec(
                    f"The {channel_type.value} spec does not match the channel type"
                ),
            ),
        )

    @property
    @override
    def integrity_error_checks(self) -> Sequence[IntegrityErrorCheck]:
        return ()

    @override
    def to_data(self, row: NotificationChannelRow) -> NotificationChannelData:
        return NotificationChannelSearchableFields.own.to_data(row)

    @override
    def build_values(self) -> dict[str, Any]:
        to_update: dict[str, Any] = {}
        self.name.update_dict(to_update, "name")
        self.description.update_dict(to_update, "description")
        spec_value = self.spec.optional_value()
        if spec_value is not None:
            to_update["config"] = spec_value.model_dump()
        self.enabled.update_dict(to_update, "enabled")
        return to_update


@dataclass
class NotificationRuleUpdater(DataUpdater[NotificationRuleRow, NotificationRuleData]):
    rule_id: NotificationRuleID
    """UpdaterSpec for notification rule updates."""

    name: OptionalState[str] = field(default_factory=OptionalState[str].nop)
    description: TriState[str] = field(default_factory=TriState[str].nop)
    message_template: OptionalState[str] = field(default_factory=OptionalState[str].nop)
    enabled: OptionalState[bool] = field(default_factory=OptionalState[bool].nop)

    @property
    @override
    def row_class(self) -> type[NotificationRuleRow]:
        return NotificationRuleRow

    @override
    def target_id_column(self) -> InstrumentedAttribute[Any]:
        return NotificationRuleRow.id

    @override
    def target_id_value(self) -> NotificationRuleID:
        return self.rule_id

    @property
    @override
    def integrity_error_checks(self) -> Sequence[IntegrityErrorCheck]:
        return ()

    @override
    def to_data(self, row: NotificationRuleRow) -> NotificationRuleData:
        return NotificationRuleSearchableFields.own.to_data(row)

    @override
    def build_values(self) -> dict[str, Any]:
        to_update: dict[str, Any] = {}
        self.name.update_dict(to_update, "name")
        self.description.update_dict(to_update, "description")
        self.message_template.update_dict(to_update, "message_template")
        self.enabled.update_dict(to_update, "enabled")
        return to_update
