"""Engine settings are read by preset name from the merged runtime variant preset values."""

from __future__ import annotations

from datetime import UTC, datetime
from uuid import uuid4

import pytest

from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.runtime_variant_preset import RuntimeVariantPresetID
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    PresetTarget,
    PresetValueType,
)
from ai.backend.manager.data.runtime_variant_preset.types import (
    RuntimeVariantPresetData,
    RuntimeVariantPresetValueData,
)
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.services.deployment.memory_estimate.engine_settings import (
    resolve_engine_settings,
)

VARIANT = RuntimeVariantID(uuid4())


def _preset(name: str, key: str, default: str | None) -> RuntimeVariantPresetData:
    return RuntimeVariantPresetData(
        id=RuntimeVariantPresetID(uuid4()),
        runtime_variant_id=VARIANT,
        name=name,
        description=None,
        rank=0,
        preset_target=PresetTarget.ARGS,
        value_type=PresetValueType.STR,
        default_value=default,
        key=key,
        required=False,
        added_version=None,
        deprecated_version=None,
        category=None,
        ui_type=None,
        display_name=None,
        ui_option=None,
        created_at=datetime(2024, 1, 1, tzinfo=UTC),
        updated_at=None,
    )


def _vllm() -> list[RuntimeVariantPresetData]:
    return [
        _preset("model", "--model", "Qwen/Qwen3-0.6B"),
        _preset("gpu-memory-utilization", "--gpu-memory-utilization", "0.9"),
        _preset("tensor-parallel-size", "--tensor-parallel-size", "1"),
        _preset("pipeline-parallel-size", "--pipeline-parallel-size", "1"),
        _preset("data-parallel-size", "--data-parallel-size", "1"),
        _preset("max-model-len", "--max-model-len", None),
        _preset("dtype", "--dtype", "auto"),
        _preset("kv-cache-dtype", "--kv-cache-dtype", "auto"),
        _preset("quantization", "--quantization", None),
    ]


def _sglang() -> list[RuntimeVariantPresetData]:
    return [
        _preset("model", "--model-path", None),
        _preset("gpu-memory-utilization", "--mem-fraction-static", "0.9"),
        _preset("tensor-parallel-size", "--tp-size", "1"),
        _preset("pipeline-parallel-size", "--pp-size", "1"),
        _preset("data-parallel-size", "--dp-size", "1"),
        _preset("context-length", "--context-length", None),
        _preset("dtype", "--dtype", "auto"),
        _preset("kv-cache-dtype", "--kv-cache-dtype", "auto"),
        _preset("quantization", "--quantization", None),
    ]


def _value(
    presets: list[RuntimeVariantPresetData], name: str, value: str
) -> RuntimeVariantPresetValueData:
    preset = next(p for p in presets if p.name == name)
    return RuntimeVariantPresetValueData(preset_id=preset.id, value=value)


class TestResolveEngineSettings:
    def test_defaults_come_from_the_preset_rows(self) -> None:
        engine = resolve_engine_settings(_vllm(), None)
        assert engine.model_path == "Qwen/Qwen3-0.6B"
        assert engine.gpu_memory_utilization == 0.9
        assert (engine.tensor_parallel, engine.pipeline_parallel, engine.data_parallel) == (1, 1, 1)
        assert engine.max_length is None
        assert engine.dtype == "auto"
        assert engine.kv_cache_dtype == "auto"
        assert engine.quantization is None

    def test_values_override_the_defaults(self) -> None:
        presets = _vllm()
        engine = resolve_engine_settings(
            presets,
            [
                _value(presets, "tensor-parallel-size", "2"),
                _value(presets, "max-model-len", "8192"),
                _value(presets, "quantization", "awq"),
                _value(presets, "dtype", "bfloat16"),
            ],
        )
        assert engine.tensor_parallel == 2
        assert engine.engine_gpu_count == 2
        assert engine.max_length == 8192
        assert engine.quantization == "awq"
        assert engine.dtype == "bfloat16"

    def test_sglang_reads_the_same_names_under_different_keys(self) -> None:
        presets = _sglang()
        engine = resolve_engine_settings(
            presets,
            [
                _value(presets, "gpu-memory-utilization", "0.8"),
                _value(presets, "context-length", "4096"),
                _value(presets, "tensor-parallel-size", "4"),
            ],
        )
        assert engine.gpu_memory_utilization == 0.8
        assert engine.max_length == 4096
        assert engine.tensor_parallel == 4
        assert engine.model_path is None

    def test_a_missing_preset_falls_back_to_the_engine_default(self) -> None:
        engine = resolve_engine_settings([], None)
        assert engine.gpu_memory_utilization == 0.9
        assert engine.engine_gpu_count == 1
        assert engine.dtype == "auto"
        assert engine.kv_cache_dtype == "auto"

    def test_a_value_that_is_not_a_number_is_refused(self) -> None:
        presets = _vllm()
        with pytest.raises(InvalidAPIParameters):
            resolve_engine_settings(presets, [_value(presets, "tensor-parallel-size", "two")])
