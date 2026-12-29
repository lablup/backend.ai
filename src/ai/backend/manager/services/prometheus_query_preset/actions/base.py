from __future__ import annotations

from dataclasses import dataclass
from typing import override

from ai.backend.common.data.entity.prometheus_query_preset import (
    PrometheusQueryPresetEntityType,
)
from ai.backend.common.data.entity.types import EntityType
from ai.backend.manager.actions.v2.global_scope.base import BaseGlobalAction


@dataclass
class PrometheusQueryPresetGlobalAction(BaseGlobalAction):
    """Base for the preset operations whose query reads every user's series: the preview
    of a template the caller passes, and the run of a stored preset."""

    @override
    @classmethod
    def entity_type(cls) -> EntityType:
        return PrometheusQueryPresetEntityType()
