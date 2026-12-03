from dataclasses import dataclass
from typing import override

from ai.backend.common.data.permission.types import EntityType
from ai.backend.manager.actions.action import BaseAction


@dataclass
<<<<<<< HEAD
class PrometheusQueryPresetAction(BaseAction):
=======
class PrometheusQueryPresetGlobalAction(BaseGlobalAction):
    """Base for the preset operations whose query reads every user's series: the preview
    of a template the caller passes, and the run of a stored preset."""

>>>>>>> dcc3d49e3 (fix(BAI-1744): allow only superadmin and the monitor role to execute a metric preset (#17501))
    @override
    @classmethod
    def entity_type(cls) -> EntityType:
        return EntityType.PROMETHEUS_QUERY_PRESET
