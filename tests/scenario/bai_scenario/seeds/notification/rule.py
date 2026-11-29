"""Write specs for a notification rule."""

from __future__ import annotations

from dataclasses import dataclass
from typing import override

from ai.backend.common.data.notification import NotificationRuleType
from ai.backend.manager.data.notification.types import NotificationChannelData, NotificationRuleData
from ai.backend.manager.data.user.types import UserData
from ai.backend.manager.models.notification.creators import NotificationRuleCreator
from ai.backend.testutils.scenario_steps import Says
from bai_scenario.seeds.seeder import Naming, TestSeedRowFromTwo, joined

TEMPLATE = "Session {{ session_name }} is {{ status }}"
"""A template the session.started data fills in whole."""


@dataclass(frozen=True)
class TestSeedRuleOf(TestSeedRowFromTwo[NotificationChannelData, UserData, NotificationRuleData]):
    """A rule dispatching through the channel laid before it, created by that user."""

    name_hint: str = "rule"
    rule_type: NotificationRuleType = NotificationRuleType.SESSION_STARTED
    message_template: str = TEMPLATE
    description: str | None = None
    enabled: bool = True

    @override
    def kind(self) -> str:
        return Says("규칙", english="Rule")

    @override
    def detail(self) -> str:
        parts: list[str] = [
            Says(
                f"{self.rule_type.value} 이벤트를 알립니다",
                english=f"announces {self.rule_type.value} events",
            )
        ]
        if not self.enabled:
            parts.append(Says("비활성", english="inactive"))
        return joined(parts, ", ")

    @override
    def name(self, naming: Naming) -> str:
        return naming(self.name_hint)

    @override
    def seed(
        self, name: str, first: NotificationChannelData, second: UserData
    ) -> NotificationRuleCreator:
        return NotificationRuleCreator(
            name=name,
            description=self.description,
            rule_type=self.rule_type,
            channel_id=first.id,
            message_template=self.message_template,
            enabled=self.enabled,
            created_by=second.id,
        )
