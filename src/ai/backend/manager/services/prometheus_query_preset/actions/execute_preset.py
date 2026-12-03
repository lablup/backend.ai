from dataclasses import dataclass
from typing import override
from uuid import UUID

<<<<<<< HEAD
=======
from ai.backend.common.data.entity.prometheus_query_preset import PrometheusQueryPresetID
>>>>>>> dcc3d49e3 (fix(BAI-1744): allow only superadmin and the monitor role to execute a metric preset (#17501))
from ai.backend.common.dto.clients.prometheus.request import QueryTimeRange
from ai.backend.common.dto.clients.prometheus.response import PrometheusResponse
from ai.backend.manager.actions.action import BaseActionResult
from ai.backend.manager.actions.types import ActionOperationType
<<<<<<< HEAD
from ai.backend.manager.data.prometheus_query_preset import ExecutePresetOptions
from ai.backend.manager.services.prometheus_query_preset.actions.base import (
    PrometheusQueryPresetAction,
=======
from ai.backend.manager.data.prometheus_query_preset.types import ExecutePresetOptions
from ai.backend.manager.services.prometheus_query_preset.actions.base import (
    PrometheusQueryPresetGlobalAction,
>>>>>>> dcc3d49e3 (fix(BAI-1744): allow only superadmin and the monitor role to execute a metric preset (#17501))
)


@dataclass
<<<<<<< HEAD
class ExecutePresetAction(PrometheusQueryPresetAction):
    preset_id: UUID
=======
class ExecutePresetAction(PrometheusQueryPresetGlobalAction):
    """Run one stored preset's query. The query reads every user's series, so it is gated
    globally rather than on the preset."""

    preset_id: PrometheusQueryPresetID
>>>>>>> dcc3d49e3 (fix(BAI-1744): allow only superadmin and the monitor role to execute a metric preset (#17501))
    options: ExecutePresetOptions
    time_window: str | None
    time_range: QueryTimeRange | None

    @override
    def entity_id(self) -> str | None:
        return str(self.preset_id)

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.GET


@dataclass
class ExecutePresetActionResult(BaseActionResult):
    response: PrometheusResponse

    @override
    def entity_id(self) -> str | None:
        return None
