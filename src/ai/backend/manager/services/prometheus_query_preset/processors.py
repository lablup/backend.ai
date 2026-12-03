from typing import override

from ai.backend.manager.actions.monitors.monitor import ActionMonitor
from ai.backend.manager.actions.processor import ActionProcessor
from ai.backend.manager.actions.types import AbstractProcessorPackage, ActionSpec
from ai.backend.manager.actions.validators import ActionValidators
from ai.backend.manager.services.prometheus_query_preset.actions import (
    CreatePresetAction,
    CreatePresetActionResult,
    DeletePresetAction,
    DeletePresetActionResult,
    ExecutePresetAction,
    ExecutePresetActionResult,
    GetPresetAction,
    GetPresetActionResult,
    ModifyPresetAction,
    ModifyPresetActionResult,
    PreviewPresetAction,
    PreviewPresetActionResult,
    SearchPresetsAction,
    SearchPresetsActionResult,
)
from ai.backend.manager.services.prometheus_query_preset.service import (
    PrometheusQueryPresetService,
)


<<<<<<< HEAD
class PrometheusQueryPresetProcessors(AbstractProcessorPackage):
    create_preset: ActionProcessor[CreatePresetAction, CreatePresetActionResult]
    get_preset: ActionProcessor[GetPresetAction, GetPresetActionResult]
    search_presets: ActionProcessor[SearchPresetsAction, SearchPresetsActionResult]
    modify_preset: ActionProcessor[ModifyPresetAction, ModifyPresetActionResult]
    delete_preset: ActionProcessor[DeletePresetAction, DeletePresetActionResult]
    execute_preset: ActionProcessor[ExecutePresetAction, ExecutePresetActionResult]
    preview_preset: ActionProcessor[PreviewPresetAction, PreviewPresetActionResult]
=======
class PrometheusQueryPresetProcessors:
    """The catalog CRUD runs against ops; what reads before writing or calls Prometheus stays."""

    global_create_preset: GlobalActionProcessor[
        CreatePresetAction, CreatedEntityOpsResult[PrometheusQueryPresetData]
    ]
    get_preset: SingleEntityActionProcessor[
        GetPresetAction, EntityOpsResult[PrometheusQueryPresetData]
    ]
    scoped_search_presets: ScopeActionProcessor[
        ScopedSearchPresetsAction, ScopedBatchOpsResult[PrometheusQueryPresetData]
    ]
    purge_preset: SingleEntityActionProcessor[
        PurgePresetAction, EntityOpsResult[PrometheusQueryPresetData]
    ]
    update_preset: SingleEntityActionProcessor[UpdatePresetAction, UpdatePresetActionResult]
    partial_bulk_update_presets: PartialBulkActionProcessor[
        PartialBulkUpdatePresetsAction, PrometheusQueryPresetData
    ]
    partial_bulk_purge_presets: PartialBulkActionProcessor[
        PartialBulkPurgePresetsAction, PrometheusQueryPresetData
    ]
    global_preview_preset: GlobalActionProcessor[PreviewPresetAction, PreviewPresetActionResult]
    global_execute_preset: GlobalActionProcessor[ExecutePresetAction, ExecutePresetActionResult]
>>>>>>> dcc3d49e3 (fix(BAI-1744): allow only superadmin and the monitor role to execute a metric preset (#17501))

    def __init__(
        self,
        service: PrometheusQueryPresetService,
        action_monitors: list[ActionMonitor],
        validators: ActionValidators,
    ) -> None:
<<<<<<< HEAD
        self.create_preset = ActionProcessor(service.create_preset, action_monitors)
        self.get_preset = ActionProcessor(service.get_preset, action_monitors)
        self.search_presets = ActionProcessor(service.search_presets, action_monitors)
        self.modify_preset = ActionProcessor(service.modify_preset, action_monitors)
        self.delete_preset = ActionProcessor(service.delete_preset, action_monitors)
        self.execute_preset = ActionProcessor(service.execute_preset, action_monitors)
        self.preview_preset = ActionProcessor(service.preview_preset, action_monitors)

    @override
    def supported_actions(self) -> list[ActionSpec]:
        return [
            CreatePresetAction.spec(),
            GetPresetAction.spec(),
            SearchPresetsAction.spec(),
            ModifyPresetAction.spec(),
            DeletePresetAction.spec(),
            ExecutePresetAction.spec(),
            PreviewPresetAction.spec(),
        ]
=======
        # The create and the updates validate their query template, so they keep a service method.
        self.global_create_preset = group.global_scope(CreatePresetAction, service.create_preset)
        self.get_preset = group.single_get_ops(GetPresetAction)
        self.scoped_search_presets = group.scoped_search_ops(ScopedSearchPresetsAction)
        self.purge_preset = group.entity_purge_ops(PurgePresetAction)
        self.update_preset = group.single_entity(UpdatePresetAction, service.update_preset)
        self.partial_bulk_update_presets = group.partial_bulk(
            PartialBulkUpdatePresetsAction, service.partial_bulk_update_presets
        )
        self.partial_bulk_purge_presets = group.entity_partial_bulk_purge_ops(
            PartialBulkPurgePresetsAction
        )
        self.global_preview_preset = group.global_scope(PreviewPresetAction, service.preview_preset)
        self.global_execute_preset = group.global_scope(ExecutePresetAction, service.execute_preset)
>>>>>>> dcc3d49e3 (fix(BAI-1744): allow only superadmin and the monitor role to execute a metric preset (#17501))
