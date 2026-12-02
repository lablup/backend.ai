"""The required amount calculator reads the model vfolder through a fake storage proxy client."""

from __future__ import annotations

import dataclasses
import json
from collections.abc import Mapping
from typing import Any
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest

from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.model_deployment.memory_estimate import (
    AssignedMemory,
    EngineSettings,
    EstimateReasonCode,
    MemoryVerdict,
)
from ai.backend.manager.data.deployment.creator import ModelRevisionCreator, VFolderMountsCreator
from ai.backend.manager.data.deployment.types import ExecutionSpec, RevisionDraft
from ai.backend.manager.data.vfolder.types import VFolderData
from ai.backend.manager.errors.storage import StorageProxyFileContentEmpty
from ai.backend.manager.services.deployment.actions.estimate_memory import (
    EstimateDeploymentMemoryAction,
)
from ai.backend.manager.services.deployment.memory_estimate.calculator import (
    RequiredMemoryQuery,
    RequiredMemoryResult,
)
from ai.backend.manager.services.deployment.memory_estimate.model_folder import (
    StorageProxyModelFolderReader,
)
from ai.backend.manager.services.deployment.memory_estimate.required import (
    VFolderRequiredMemoryCalculator,
)
from ai.backend.manager.services.deployment.memory_estimate.verdict import decide_verdict
from ai.backend.manager.services.deployment.service import DeploymentService
from ai.backend.manager.sokovan.deployment.revision_draft.reader import RevisionDraftReader

GiB = 1024**3

# Qwen3-4B-Instruct-2507: 36 layers, 8 KV heads of 128, bfloat16, 262144 positions.
QWEN3_4B_CONFIG: Mapping[str, Any] = {
    "num_hidden_layers": 36,
    "num_attention_heads": 32,
    "num_key_value_heads": 8,
    "head_dim": 128,
    "hidden_size": 2560,
    "max_position_embeddings": 262144,
    "torch_dtype": "bfloat16",
}


class _FakeStorageClient:
    """Answers ``list_files`` and ``fetch_file_content`` from a ``{path: bytes}`` map."""

    def __init__(self, files: Mapping[str, bytes], sizes: Mapping[str, int]) -> None:
        self._files = files
        self._sizes = sizes

    async def list_files(self, volume: str, vfid: str, relpath: str) -> Mapping[str, Any]:
        prefix = "" if relpath == "." else relpath.rstrip("/") + "/"
        names = [
            n.removeprefix(prefix)
            for n in {*self._files, *self._sizes}
            if n.startswith(prefix) and "/" not in n.removeprefix(prefix)
        ]
        return {
            "items": [
                {
                    "name": name,
                    "type": "FILE",
                    "stat": {"size": self._size_of(prefix + name)},
                }
                for name in sorted(names)
            ]
            + [{"name": "subdir", "type": "DIRECTORY", "stat": {"size": 4096}}]
        }

    def _size_of(self, path: str) -> int:
        if path in self._sizes:
            return self._sizes[path]
        return len(self._files[path])

    async def fetch_file_content(self, volume: str, vfid: str, relpath: str) -> bytes:
        content = self._files.get(relpath.removeprefix("./"))
        if not content:
            raise StorageProxyFileContentEmpty("empty")
        return content


def _calculator(
    sizes: Mapping[str, int], files: Mapping[str, bytes] | None = None
) -> VFolderRequiredMemoryCalculator:
    client = _FakeStorageClient(files or {}, sizes)
    storage_manager = MagicMock()
    storage_manager.get_proxy_and_volume.return_value = ("proxy", "volume")
    storage_manager.get_manager_facing_client.return_value = client

    async def locate(vfolder_id: UUID) -> VFolderData:
        return MagicMock(
            spec=VFolderData,
            id=vfolder_id,
            quota_scope_id=None,
            host="proxy:volume",
            unmanaged_path=None,
        )

    return VFolderRequiredMemoryCalculator(StorageProxyModelFolderReader(storage_manager, locate))


def _engine(**overrides: Any) -> EngineSettings:
    base = EngineSettings(
        model_path=None,
        gpu_memory_utilization=0.9,
        tensor_parallel=1,
        pipeline_parallel=1,
        data_parallel=1,
        max_length=None,
        dtype="auto",
        kv_cache_dtype="auto",
        quantization=None,
    )
    return dataclasses.replace(base, **overrides)


def _query(engine: EngineSettings, subpath: str | None = None) -> RequiredMemoryQuery:
    return RequiredMemoryQuery(
        model_vfolder_id=uuid4(),
        model_vfolder_subpath=subpath,
        engine=engine,
        model_mount_destination="/models",
    )


def _verdict(result: RequiredMemoryResult, engine: EngineSettings) -> MemoryVerdict:
    assigned = AssignedMemory(
        requested_gpu_count=engine.engine_gpu_count,
        per_gpu_min_bytes=80 * GiB,
        per_gpu_max_bytes=80 * GiB,
    )
    return decide_verdict(result.memory, assigned, engine).verdict


def _codes(result: RequiredMemoryResult) -> list[EstimateReasonCode]:
    return [reason.code for reason in result.reasons]


@pytest.fixture
def qwen3_files() -> dict[str, bytes]:
    return {"config.json": json.dumps(QWEN3_4B_CONFIG).encode()}


QWEN3_SIZES = {
    "model-00001-of-00003.safetensors": 3 * GiB,
    "model-00002-of-00003.safetensors": 3 * GiB,
    "model-00003-of-00003.safetensors": GiB,
    "config.json": 1000,
}


class TestSafetensorsWithConfig:
    async def test_weights_kv_cache_and_total(self, qwen3_files: dict[str, bytes]) -> None:
        engine = _engine()
        result = await _calculator(QWEN3_SIZES, qwen3_files).calculate(_query(engine))

        assert result.reasons == []
        assert result.memory.weights_bytes == 7 * GiB
        # 2 x 36 layers x 8 KV heads x 128 x 262144 positions x 2 bytes = 36 GiB
        assert result.memory.kv_cache_bytes == 36 * GiB
        assert result.memory.total_bytes == 43 * GiB
        assert result.memory.per_gpu_bytes == 43 * GiB
        assert _verdict(result, engine) == MemoryVerdict.SUFFICIENT

    async def test_half_max_length_halves_kv_cache(self, qwen3_files: dict[str, bytes]) -> None:
        calculator = _calculator(QWEN3_SIZES, qwen3_files)
        full = await calculator.calculate(_query(_engine()))
        half = await calculator.calculate(_query(_engine(max_length=131072)))

        assert half.memory.kv_cache_bytes == 18 * GiB
        assert half.memory.kv_cache_bytes == (full.memory.kv_cache_bytes or 0) // 2

    async def test_tensor_parallel_halves_required_per_gpu(
        self, qwen3_files: dict[str, bytes]
    ) -> None:
        calculator = _calculator(QWEN3_SIZES, qwen3_files)
        single = await calculator.calculate(_query(_engine()))
        engine = _engine(tensor_parallel=2)
        double = await calculator.calculate(_query(engine))

        assert double.memory.total_bytes == single.memory.total_bytes
        assert double.memory.per_gpu_bytes == (single.memory.per_gpu_bytes or 0) // 2

    async def test_kv_cache_dtype_overrides_model_dtype(
        self, qwen3_files: dict[str, bytes]
    ) -> None:
        result = await _calculator(QWEN3_SIZES, qwen3_files).calculate(
            _query(_engine(kv_cache_dtype="fp8"))
        )

        assert result.memory.kv_cache_bytes == 18 * GiB

    async def test_unknown_dtype_name_leaves_kv_cache_unknown(
        self, qwen3_files: dict[str, bytes]
    ) -> None:
        engine = _engine(kv_cache_dtype="mystery")
        result = await _calculator(QWEN3_SIZES, qwen3_files).calculate(_query(engine))

        assert result.memory.weights_bytes == 7 * GiB
        assert result.memory.kv_cache_bytes is None
        assert _codes(result) == [EstimateReasonCode.KV_CACHE_NOT_COUNTED]
        assert _verdict(result, engine) == MemoryVerdict.UNKNOWN

    async def test_index_file_total_size_wins(self, qwen3_files: dict[str, bytes]) -> None:
        files = {
            **qwen3_files,
            "model.safetensors.index.json": json.dumps({
                "metadata": {"total_size": 5 * GiB}
            }).encode(),
        }
        sizes = {**QWEN3_SIZES, "model.safetensors.index.json": 100}
        result = await _calculator(sizes, files).calculate(_query(_engine()))

        assert result.memory.weights_bytes == 5 * GiB

    async def test_mla_model_leaves_kv_cache_unknown(self) -> None:
        config = {**QWEN3_4B_CONFIG, "kv_lora_rank": 512}
        files = {"config.json": json.dumps(config).encode()}
        engine = _engine()
        result = await _calculator(QWEN3_SIZES, files).calculate(_query(engine))

        assert result.memory.kv_cache_bytes is None
        assert _codes(result) == [EstimateReasonCode.ATTENTION_NOT_COUNTABLE]
        assert _verdict(result, engine) == MemoryVerdict.UNKNOWN


class TestWeightFiles:
    async def test_safetensors_and_bin_together_count_safetensors_only(self) -> None:
        sizes = {
            "model.safetensors": 4 * GiB,
            "pytorch_model.bin": 4 * GiB,
            "consolidated.pt": GiB,
        }
        result = await _calculator(sizes).calculate(_query(_engine()))

        assert result.memory.weights_bytes == 4 * GiB

    async def test_bin_and_pt_are_summed_without_safetensors(self) -> None:
        sizes = {"pytorch_model-1.bin": 2 * GiB, "extra.pt": GiB}
        result = await _calculator(sizes).calculate(_query(_engine()))

        assert result.memory.weights_bytes == 3 * GiB

    async def test_single_gguf_counts_weights_only(self) -> None:
        engine = _engine()
        result = await _calculator({"model-Q4_K_M.gguf": 2 * GiB}).calculate(_query(engine))

        assert result.memory.weights_bytes == 2 * GiB
        assert result.memory.kv_cache_bytes is None
        assert _codes(result) == [EstimateReasonCode.KV_CACHE_NOT_COUNTED]
        assert result.reasons[0].values["weights_bytes"] == str(2 * GiB)
        assert _verdict(result, engine) == MemoryVerdict.UNKNOWN

    async def test_split_gguf_set_is_summed(self) -> None:
        sizes = {"m-00001-of-00002.gguf": 3 * GiB, "m-00002-of-00002.gguf": 2 * GiB}
        result = await _calculator(sizes).calculate(_query(_engine()))

        assert result.memory.weights_bytes == 5 * GiB

    async def test_two_gguf_quantizations_cannot_be_chosen(self) -> None:
        engine = _engine()
        sizes = {"m-Q4_K_M.gguf": 2 * GiB, "m-Q8_0.gguf": 4 * GiB}
        result = await _calculator(sizes).calculate(_query(engine))

        assert result.memory.weights_bytes is None
        assert _codes(result) == [EstimateReasonCode.WEIGHT_FILE_NOT_CHOSEN]
        assert _verdict(result, engine) == MemoryVerdict.UNKNOWN

    async def test_no_weight_file(self) -> None:
        engine = _engine()
        result = await _calculator({"README.md": 10}).calculate(_query(engine))

        assert result.memory.weights_bytes is None
        assert _codes(result) == [EstimateReasonCode.NO_WEIGHT_FILE]
        assert _verdict(result, engine) == MemoryVerdict.UNKNOWN


class TestModelDirectory:
    async def test_huggingface_model_name_is_outside_the_vfolder(self) -> None:
        engine = _engine(model_path="Qwen/Qwen3-0.6B")
        result = await _calculator(QWEN3_SIZES).calculate(_query(engine))

        assert result.memory.weights_bytes is None
        assert _codes(result) == [EstimateReasonCode.MODEL_OUTSIDE_VFOLDER]
        assert _verdict(result, engine) == MemoryVerdict.UNKNOWN

    async def test_absolute_path_outside_the_mount_is_outside_the_vfolder(self) -> None:
        result = await _calculator(QWEN3_SIZES).calculate(_query(_engine(model_path="/data/m")))

        assert _codes(result) == [EstimateReasonCode.MODEL_OUTSIDE_VFOLDER]

    async def test_path_under_the_mount_reads_that_subdirectory(
        self, qwen3_files: dict[str, bytes]
    ) -> None:
        sizes = {f"sub/{name}": size for name, size in QWEN3_SIZES.items()}
        files = {f"sub/{name}": content for name, content in qwen3_files.items()}
        result = await _calculator(sizes, files).calculate(
            _query(_engine(model_path="/models/sub"))
        )

        assert result.memory.weights_bytes == 7 * GiB
        assert result.memory.kv_cache_bytes == 36 * GiB

    async def test_unset_model_path_reads_the_mount_subpath(
        self, qwen3_files: dict[str, bytes]
    ) -> None:
        sizes = {f"base/{name}": size for name, size in QWEN3_SIZES.items()}
        files = {f"base/{name}": content for name, content in qwen3_files.items()}
        result = await _calculator(sizes, files).calculate(_query(_engine(), subpath="base"))

        assert result.memory.weights_bytes == 7 * GiB


class TestWiredIntoTheService:
    async def test_the_service_estimate_uses_the_vfolder_calculator(
        self, qwen3_files: dict[str, bytes], monkeypatch: pytest.MonkeyPatch
    ) -> None:
        monkeypatch.setattr(
            RevisionDraftReader,
            "read_for_deployment_revision",
            AsyncMock(return_value=[RevisionDraft(resource_slots={"cuda.device": "1"})]),
        )
        deployment_repository = MagicMock()
        deployment_repository.resolve_user_vfolder_permissions = AsyncMock(return_value={})
        preset_repository = MagicMock()
        preset_repository.get_by_runtime_variant = AsyncMock(return_value=[])
        service = DeploymentService(
            MagicMock(),
            deployment_repository,
            agent_repository=MagicMock(),
            appproxy_client_pool=MagicMock(),
            runtime_variant_preset_repository=preset_repository,
            required_memory_calculator=_calculator(QWEN3_SIZES, qwen3_files),
        )
        revision = ModelRevisionCreator(
            image_id=ImageID(uuid4()),
            mounts=VFolderMountsCreator(
                model_vfolder_id=VFolderUUID(uuid4()),
                model_definition_path=None,
                model_mount_destination="/models",
                extra_mounts=[],
                model_mount_perm=None,
            ),
            execution=ExecutionSpec(runtime_variant_id=RuntimeVariantID(uuid4())),
        )
        action = EstimateDeploymentMemoryAction(
            project_id=ProjectID(uuid4()),
            requester_id=uuid4(),
            resource_group_name="default",
            designated_agents=frozenset(),
            revision=revision,
        )

        estimate = (await service.estimate_memory(action)).estimate

        assert estimate.required.weights_bytes == 7 * GiB
        assert estimate.required.kv_cache_bytes == 36 * GiB
        assert EstimateReasonCode.REQUIRED_MEMORY_NOT_COMPUTED not in {
            reason.code for reason in estimate.reasons
        }
