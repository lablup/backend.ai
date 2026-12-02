"""Pick the weight files of a model directory and sum their sizes (BAI-1851).

The rules: see KNOWLEDGE.md.
"""

from __future__ import annotations

import json
import re
from collections.abc import Awaitable, Callable, Sequence
from dataclasses import dataclass

from ai.backend.common.data.model_deployment.memory_estimate import EstimateReasonCode
from ai.backend.manager.services.deployment.memory_estimate.model_folder import ModelFolderEntry

__all__ = ("WeightsPick", "pick_weights")

SAFETENSORS_INDEX = "model.safetensors.index.json"
_GGUF_SPLIT = re.compile(r"^(?P<stem>.+)-(?P<index>\d{5})-of-(?P<total>\d{5})\.gguf$")


@dataclass(frozen=True)
class WeightsPick:
    """The weights in bytes, or the reason code that says why they cannot be told."""

    weights_bytes: int | None = None
    reason: EstimateReasonCode | None = None


async def pick_weights(
    entries: Sequence[ModelFolderEntry],
    read_file: Callable[[str], Awaitable[bytes | None]],
) -> WeightsPick:
    """Count one copy of the weights: the safetensors index total, the safetensors, the
    bin and pt files, then GGUF."""
    names = {entry.name for entry in entries}
    if SAFETENSORS_INDEX in names:
        total = _index_total_size(await read_file(SAFETENSORS_INDEX))
        if total is not None:
            return WeightsPick(weights_bytes=total)

    safetensors = [e for e in entries if e.name.endswith(".safetensors")]
    if safetensors:
        return WeightsPick(weights_bytes=sum(e.size for e in safetensors))

    torch_files = [e for e in entries if e.name.endswith((".bin", ".pt"))]
    if torch_files:
        return WeightsPick(weights_bytes=sum(e.size for e in torch_files))

    gguf = [e for e in entries if e.name.endswith(".gguf")]
    if not gguf:
        return WeightsPick(reason=EstimateReasonCode.NO_WEIGHT_FILE)
    if len(gguf) == 1 and _GGUF_SPLIT.match(gguf[0].name) is None:
        return WeightsPick(weights_bytes=gguf[0].size)
    split_total = _split_set_size(gguf)
    if split_total is not None:
        return WeightsPick(weights_bytes=split_total)
    return WeightsPick(reason=EstimateReasonCode.WEIGHT_FILE_NOT_CHOSEN)


def _index_total_size(content: bytes | None) -> int | None:
    if not content:
        return None
    try:
        loaded = json.loads(content)
    except ValueError:
        return None
    metadata = loaded.get("metadata") if isinstance(loaded, dict) else None
    total = metadata.get("total_size") if isinstance(metadata, dict) else None
    if isinstance(total, int) and not isinstance(total, bool) and total > 0:
        return total
    return None


def _split_set_size(gguf: Sequence[ModelFolderEntry]) -> int | None:
    """The size of the files when they are exactly one complete ``-00001-of-0000N`` set."""
    stems: set[str] = set()
    totals: set[int] = set()
    indexes: set[int] = set()
    for entry in gguf:
        matched = _GGUF_SPLIT.match(entry.name)
        if matched is None:
            return None
        stems.add(matched["stem"])
        totals.add(int(matched["total"]))
        indexes.add(int(matched["index"]))
    if len(stems) != 1 or len(totals) != 1:
        return None
    (total,) = totals
    if len(gguf) != total or indexes != set(range(1, total + 1)):
        return None
    return sum(entry.size for entry in gguf)
