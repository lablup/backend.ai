"""The required amount calculator: weights and KV cache from the model vfolder (BAI-1851).

The formulas and the file rules: see KNOWLEDGE.md.
"""

from __future__ import annotations

import posixpath
from collections.abc import Sequence
from typing import override

from ai.backend.common.data.model_deployment.memory_estimate import (
    EngineSettings,
    EstimateReason,
    EstimateReasonCode,
    RequiredMemory,
)
from ai.backend.manager.services.deployment.memory_estimate.calculator import (
    RequiredMemoryCalculator,
    RequiredMemoryQuery,
    RequiredMemoryResult,
)
from ai.backend.manager.services.deployment.memory_estimate.kv_cache import (
    KvCache,
    KvCacheFailure,
    count_kv_cache,
)
from ai.backend.manager.services.deployment.memory_estimate.model_folder import (
    ModelFolderEntry,
    StorageProxyModelFolderReader,
)
from ai.backend.manager.services.deployment.memory_estimate.weight_files import pick_weights

__all__ = (
    "NotComputedRequiredMemoryCalculator",
    "VFolderRequiredMemoryCalculator",
    "resolve_model_directory",
)

CONFIG_FILENAME = "config.json"


class NotComputedRequiredMemoryCalculator(RequiredMemoryCalculator):
    @override
    async def calculate(self, query: RequiredMemoryQuery) -> RequiredMemoryResult:
        return RequiredMemoryResult(
            memory=RequiredMemory(),
            reasons=[EstimateReason(EstimateReasonCode.REQUIRED_MEMORY_NOT_COMPUTED)],
        )


def resolve_model_directory(query: RequiredMemoryQuery) -> str | None:
    """The model directory inside the vfolder, or ``None`` when the model is not in it.

    A model argument under the model mount destination is a path inside the mounted
    (sub)directory; without one the mounted directory is the model directory.
    """
    base = posixpath.normpath(query.model_vfolder_subpath or ".")
    model_path = query.engine.model_path
    if model_path is None:
        return base
    destination = posixpath.normpath(query.model_mount_destination)
    if not posixpath.isabs(model_path):
        return None
    normalized = posixpath.normpath(model_path)
    if normalized != destination and not normalized.startswith(destination.rstrip("/") + "/"):
        return None
    relative = posixpath.relpath(normalized, destination)
    return posixpath.normpath(posixpath.join(base, relative))


class VFolderRequiredMemoryCalculator(RequiredMemoryCalculator):
    _reader: StorageProxyModelFolderReader

    def __init__(self, reader: StorageProxyModelFolderReader) -> None:
        self._reader = reader

    @override
    async def calculate(self, query: RequiredMemoryQuery) -> RequiredMemoryResult:
        directory = resolve_model_directory(query)
        if directory is None:
            return _unknown(
                EstimateReason(
                    EstimateReasonCode.MODEL_OUTSIDE_VFOLDER,
                    {"model_path": query.engine.model_path or ""},
                )
            )
        vfolder_id = query.model_vfolder_id
        entries = await self._reader.list_files(vfolder_id, directory)

        async def read(name: str) -> bytes | None:
            return await self._reader.read_file(vfolder_id, directory, name)

        picked = await pick_weights(entries, read)
        if picked.weights_bytes is None:
            reason = picked.reason or EstimateReasonCode.NO_WEIGHT_FILE
            return _unknown(EstimateReason(reason))
        weights = picked.weights_bytes

        config = await read(CONFIG_FILENAME) if _has_file(entries, CONFIG_FILENAME) else None
        kv = count_kv_cache(config, query.engine)
        if isinstance(kv, KvCacheFailure):
            return RequiredMemoryResult(
                memory=RequiredMemory(weights_bytes=weights),
                reasons=[
                    EstimateReason(
                        kv.code,
                        {"weights_bytes": str(weights), "detail": kv.detail},
                    )
                ],
            )
        return RequiredMemoryResult(memory=_with_kv_cache(weights, kv, query.engine), reasons=[])


def _unknown(reason: EstimateReason) -> RequiredMemoryResult:
    return RequiredMemoryResult(memory=RequiredMemory(), reasons=[reason])


def _has_file(entries: Sequence[ModelFolderEntry], name: str) -> bool:
    return any(entry.name == name for entry in entries)


def _ceil_div(numerator: int, denominator: int) -> int:
    return -(-numerator // denominator)


def _with_kv_cache(weights: int, kv: KvCache, engine: EngineSettings) -> RequiredMemory:
    tensor, pipeline = engine.tensor_parallel, engine.pipeline_parallel
    kv_heads_per_gpu = max(1, kv.kv_heads // tensor)
    kv_per_gpu = _ceil_div(kv.size_bytes * kv_heads_per_gpu, kv.kv_heads * pipeline)
    return RequiredMemory(
        weights_bytes=weights,
        kv_cache_bytes=kv.size_bytes,
        total_bytes=weights + kv.size_bytes,
        per_gpu_bytes=_ceil_div(weights, tensor * pipeline) + kv_per_gpu,
    )
