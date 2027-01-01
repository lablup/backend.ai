"""Resolve the engine settings of a deployment revision from its runtime variant presets.

The preset names are shared across runtime variants while the keys differ
(``gpu-memory-utilization`` is ``--gpu-memory-utilization`` in vLLM and
``--mem-fraction-static`` in SGLang), so a setting is read by the preset name.
"""

from __future__ import annotations

from collections.abc import Callable, Mapping, Sequence

from ai.backend.common.data.entity.runtime_variant_preset import RuntimeVariantPresetID
from ai.backend.common.data.model_deployment.memory_estimate import EngineSettings
from ai.backend.manager.data.runtime_variant_preset.types import (
    RuntimeVariantPresetData,
    RuntimeVariantPresetValueData,
)
from ai.backend.manager.errors.api import InvalidAPIParameters

__all__ = ("resolve_engine_settings",)

MODEL_PATH_PRESET = "model"
GPU_MEMORY_UTILIZATION_PRESET = "gpu-memory-utilization"
TENSOR_PARALLEL_PRESET = "tensor-parallel-size"
PIPELINE_PARALLEL_PRESET = "pipeline-parallel-size"
DATA_PARALLEL_PRESET = "data-parallel-size"
DTYPE_PRESET = "dtype"
KV_CACHE_DTYPE_PRESET = "kv-cache-dtype"
QUANTIZATION_PRESET = "quantization"
# The maximum length is ``max-model-len`` in vLLM and ``context-length`` in SGLang.
MAX_LENGTH_PRESETS = ("max-model-len", "context-length")

# Used when the runtime variant has no preset of the name and no default value.
DEFAULT_GPU_MEMORY_UTILIZATION = 0.9
DEFAULT_PARALLEL_SIZE = 1
DEFAULT_DTYPE = "auto"


def resolve_engine_settings(
    presets: Sequence[RuntimeVariantPresetData],
    values: Sequence[RuntimeVariantPresetValueData] | None,
) -> EngineSettings:
    """Merge the preset values (the revision preset's, then the input's) over the preset defaults.

    ``values`` is the list already merged by preset id in the order deployment creation uses.
    """
    by_name = {preset.name: preset for preset in presets}
    given: Mapping[RuntimeVariantPresetID, str] = {
        value.preset_id: value.value for value in values or []
    }

    def read(*names: str) -> str | None:
        for name in names:
            preset = by_name.get(name)
            if preset is None:
                continue
            raw = given.get(preset.id, preset.default_value)
            if raw is not None and raw != "":
                return raw
        return None

    def read_number[T: (int, float)](cast: Callable[[str], T], *names: str) -> T | None:
        raw = read(*names)
        if raw is None:
            return None
        try:
            return cast(raw)
        except ValueError as e:
            raise InvalidAPIParameters(
                f"The preset value of {'/'.join(names)} is not a number: {raw!r}"
            ) from e

    return EngineSettings(
        model_path=read(MODEL_PATH_PRESET),
        gpu_memory_utilization=(
            read_number(float, GPU_MEMORY_UTILIZATION_PRESET) or DEFAULT_GPU_MEMORY_UTILIZATION
        ),
        tensor_parallel=read_number(int, TENSOR_PARALLEL_PRESET) or DEFAULT_PARALLEL_SIZE,
        pipeline_parallel=read_number(int, PIPELINE_PARALLEL_PRESET) or DEFAULT_PARALLEL_SIZE,
        data_parallel=read_number(int, DATA_PARALLEL_PRESET) or DEFAULT_PARALLEL_SIZE,
        max_length=read_number(int, *MAX_LENGTH_PRESETS),
        dtype=read(DTYPE_PRESET) or DEFAULT_DTYPE,
        kv_cache_dtype=read(KV_CACHE_DTYPE_PRESET) or DEFAULT_DTYPE,
        quantization=read(QUANTIZATION_PRESET),
    )
