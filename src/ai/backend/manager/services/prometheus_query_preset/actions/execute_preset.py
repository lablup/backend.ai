from dataclasses import dataclass
from typing import override

from ai.backend.common.data.entity.prometheus_query_preset import PrometheusQueryPresetID
from ai.backend.common.dto.clients.prometheus.request import QueryTimeRange
from ai.backend.common.dto.clients.prometheus.response import PrometheusResponse
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.data.prometheus_query_preset.types import ExecutePresetOptions
from ai.backend.manager.services.prometheus_query_preset.actions.base import (
    PrometheusQueryPresetGlobalAction,
)


@dataclass
class ExecutePresetAction(PrometheusQueryPresetGlobalAction):
    """Run one stored preset's query. The query reads every user's series, so it is gated
    globally rather than on the preset."""

    preset_id: PrometheusQueryPresetID
    options: ExecutePresetOptions
    time_window: str | None
    time_range: QueryTimeRange | None

    @override
    @classmethod
    def action_name(cls) -> str:
        return "execute_prometheus_query_preset"

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.GET


@dataclass
class ExecutePresetActionResult:
    response: PrometheusResponse
