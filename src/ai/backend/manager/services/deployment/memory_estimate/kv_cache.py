"""Count the KV cache of one maximum-length sequence from a model's ``config.json`` (BAI-1851).

The formulas: see KNOWLEDGE.md.
"""

from __future__ import annotations

import json
from collections.abc import Mapping
from dataclasses import dataclass
from typing import Any

from ai.backend.common.data.model_deployment.memory_estimate import (
    EngineSettings,
    EstimateReasonCode,
)

__all__ = ("KvCache", "KvCacheFailure", "count_kv_cache")

AUTO_DTYPE = "auto"

DTYPE_BYTES: Mapping[str, int] = {
    "float32": 4,
    "fp32": 4,
    "float": 4,
    "float16": 2,
    "fp16": 2,
    "half": 2,
    "bfloat16": 2,
    "bf16": 2,
    "fp8": 1,
    "fp8_e4m3": 1,
    "fp8_e5m2": 1,
    "fp8_inc": 1,
    "fp8_ds_mla": 1,
    "int8": 1,
}
"""Bytes per element by dtype name, for the model dtype and the KV cache dtype alike."""

_FLOAT32_NAMES = frozenset({"float32", "fp32", "float"})
_FULL_ATTENTION = "full_attention"


@dataclass(frozen=True)
class KvCache:
    size_bytes: int
    kv_heads: int


@dataclass(frozen=True)
class KvCacheFailure:
    """Why the KV cache cannot be counted, with the config key or dtype name behind it."""

    code: EstimateReasonCode
    detail: str


def count_kv_cache(
    config_content: bytes | None, engine: EngineSettings
) -> KvCache | KvCacheFailure:
    """``2 x layers x KV heads x head size x max length x KV dtype bytes``."""
    if not config_content:
        return KvCacheFailure(EstimateReasonCode.KV_CACHE_NOT_COUNTED, "config.json")
    try:
        loaded = json.loads(config_content)
    except ValueError:
        return KvCacheFailure(EstimateReasonCode.KV_CACHE_NOT_COUNTED, "config.json")
    if not isinstance(loaded, dict):
        return KvCacheFailure(EstimateReasonCode.KV_CACHE_NOT_COUNTED, "config.json")
    config = _text_config(loaded)

    unsupported = _unsupported_attention_key(config)
    if unsupported is not None:
        return KvCacheFailure(EstimateReasonCode.ATTENTION_NOT_COUNTABLE, unsupported)

    layers = _positive_int(config.get("num_hidden_layers"))
    if layers is None:
        return _missing("num_hidden_layers")
    attention_heads = _positive_int(config.get("num_attention_heads"))
    if attention_heads is None:
        return _missing("num_attention_heads")
    kv_heads = _positive_int(config.get("num_key_value_heads")) or attention_heads
    head_size = _positive_int(config.get("head_dim"))
    if head_size is None:
        hidden_size = _positive_int(config.get("hidden_size"))
        if hidden_size is None:
            return _missing("head_dim")
        head_size = hidden_size // attention_heads
    max_length = engine.max_length or _positive_int(config.get("max_position_embeddings"))
    if max_length is None:
        return _missing("max_position_embeddings")

    dtype_bytes = _kv_dtype_bytes(config, engine)
    if isinstance(dtype_bytes, KvCacheFailure):
        return dtype_bytes
    return KvCache(
        size_bytes=2 * layers * kv_heads * head_size * max_length * dtype_bytes,
        kv_heads=kv_heads,
    )


def _text_config(config: dict[str, Any]) -> dict[str, Any]:
    """A multimodal model keeps the language model's keys under ``text_config``."""
    nested = config.get("text_config")
    if "num_hidden_layers" not in config and isinstance(nested, dict):
        return {str(key): value for key, value in nested.items()}
    return config


def _unsupported_attention_key(config: Mapping[str, Any]) -> str | None:
    """The key of an attention structure the formula does not fit, if the model has one."""
    if config.get("kv_lora_rank") is not None:
        return "kv_lora_rank"
    if config.get("full_attention_interval") is not None:
        return "full_attention_interval"
    for key, value in config.items():
        if key.startswith("linear_") and value is not None:
            return key
    layer_types = config.get("layer_types")
    if isinstance(layer_types, list) and any(t != _FULL_ATTENTION for t in layer_types):
        return "layer_types"
    return None


def _kv_dtype_bytes(config: Mapping[str, Any], engine: EngineSettings) -> int | KvCacheFailure:
    name = _dtype_name(engine.kv_cache_dtype)
    if name == AUTO_DTYPE:
        name = _dtype_name(engine.dtype)
    if name == AUTO_DTYPE:
        torch_dtype = config.get("torch_dtype") or config.get("dtype")
        if not isinstance(torch_dtype, str):
            return KvCacheFailure(EstimateReasonCode.KV_CACHE_NOT_COUNTED, "torch_dtype")
        name = _dtype_name(torch_dtype)
        if name in _FLOAT32_NAMES:
            # The engines run a float32 checkpoint as float16 under ``dtype=auto``.
            name = "float16"
    size = DTYPE_BYTES.get(name)
    if size is None:
        return KvCacheFailure(EstimateReasonCode.KV_CACHE_NOT_COUNTED, name)
    return size


def _dtype_name(raw: str) -> str:
    return raw.strip().lower().removeprefix("torch.")


def _positive_int(value: object) -> int | None:
    if isinstance(value, int) and not isinstance(value, bool) and value > 0:
        return value
    return None


def _missing(key: str) -> KvCacheFailure:
    return KvCacheFailure(EstimateReasonCode.KV_CACHE_NOT_COUNTED, key)
