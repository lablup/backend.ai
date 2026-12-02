---
name: deployment-memory-estimate
type: decision-table
description: deployment memory estimate verdict thresholds, formulas, engine settings resolution, reason codes, calculator split
scope: src/ai/backend/manager/services/deployment/memory_estimate
keywords:
  - EstimateDeploymentMemoryAction
  - DeploymentMemoryEstimator
  - EngineSettings
  - MemoryVerdict
  - EstimateReasonCode
  - decide_verdict
  - RequiredMemoryCalculator
  - AssignedMemoryCalculator
sources:
  - src/ai/backend/common/data/model_deployment/memory_estimate.py
  - src/ai/backend/manager/services/deployment/memory_estimate/verdict.py
  - src/ai/backend/manager/services/deployment/memory_estimate/engine_settings.py
  - src/ai/backend/manager/services/deployment/memory_estimate/estimator.py
generated:
  by: claude-code/sonnet-5.5
  at: 2026-12-02
status: draft
---

# Deployment memory estimate

Korean: [KNOWLEDGE.ko.md](KNOWLEDGE.ko.md)

The estimate answers, before a deployment is created, how much GPU memory the model needs, how much a replica gets and whether the second covers the first.
The required amount and the assigned amount come from two separate calculators, and the verdict is a pure function of both results and the engine settings.

## The verdict compares the required amount per GPU with the usable amount per GPU

- Usable amount per GPU = the smallest assigned amount per GPU x `gpu_memory_utilization`. When the assigned amount differs by agent, the smallest decides.
- Required per GPU up to 90% of the usable amount is `sufficient`, above 90% and up to 100% is `tight`, above 100% is `insufficient`.
- The 90% margin is an estimate for activations and runtime overhead (CUDA graphs), not a measurement. A Qwen3-4B run on an RTX A4000 16GB failed at 93% of the usable amount.

## The GPU count is checked before the memory

| Case | Verdict | Reason code |
|---|---|---|
| requested GPUs < tensor x pipeline x data parallel | `insufficient` | `too_few_gpus` |
| requested GPUs > tensor x pipeline x data parallel | by memory | `unused_gpus` is added |
| required per GPU missing | `unknown` | `required_memory_missing` |
| smallest assigned per GPU missing | `unknown` | `assigned_memory_missing` |

- Reasons are codes with a string values mapping. The client picks the text by code.
- The requested GPU count is the sum of the `*.device` slots of the merged resource request.
- A request with a `*.shares` slot and no `*.device` slot has no whole-device count (`null`). The two GPU count checks are skipped and the memory decides.
- A request with neither slot counts 0, so it is `too_few_gpus`.

## Engine settings are read by preset name

- The values are the revision preset's values overridden by the input's, merged by preset id in the order deployment creation uses, over the default values of the runtime variant preset rows.
- The names are shared across runtime variants while the keys differ: `gpu-memory-utilization` is `--gpu-memory-utilization` in vLLM and `--mem-fraction-static` in SGLang.
- The maximum length is `max-model-len` in vLLM and `context-length` in SGLang.
- A name with no preset row and no value falls back to utilization 0.9, parallel sizes 1 and dtype `auto`.

## The two calculators are separate modules

- `required.py` (BAI-1851) computes weights, KV cache, total and per GPU from the model vfolder.
- `assigned.py` (BAI-1852) computes the assigned amount per GPU from the resource group, designated agents and resource request.
- Until they land, both return an empty result with a "not computed" reason, so the verdict is `unknown`.

## The assigned amount depends on the kind of GPU request

| Request | Assigned amount per GPU | Otherwise |
|---|---|---|
| `cuda.device` N | min and max of the total memory of every GPU of the alive, schedulable agents of the resource group (only the designated agents when given) | no such agent or no reported GPU memory: unknown, `no_gpu_memory_reported` |
| `cuda.shares` S | S x memory per share, as one GPU (min = max) | no setting: unknown, `memory_per_share_missing`. Tensor or pipeline parallel size 2 or more: unknown, `shares_with_model_parallel` |
| cluster size 2 or more | none | unknown, `cluster_size_unsupported` |

- The per-GPU total is the `capacity` of the per-device `cuda_mem` measure (`<slot prefix>_mem`, so `<key>_mem` for the mock accelerator) in the agent live stat in Valkey, layout `{"devices": {<metric key>: {<device id>: {"capacity": ...}}}}` (`ai.backend.agent.stats`). Valkey is keyed by the agent id.
- The verdict uses the min; the max is shown for the user.
- Memory per share is the etcd value `config/plugins/accelerator/<plugin>/unit_mem` (`<plugin>` is the slot prefix). The mock accelerator reads the same key (`_share_to_spec`); the commercial CUDA plugin's `unit_mem` key is not verified in this repository.
- A shares request spans one device, so a model split over several GPUs cannot be judged by it.
- `AssignedMemoryQuery.cluster_size` carries the merged revision's cluster size (default 1).
- `services/factory.py` builds the calculator with `AgentGpuMemorySource` and `EtcdMemoryPerShareSource` and passes it through `DeploymentService(assigned_memory_calculator=...)`.
- Data access sits behind `GpuMemorySource` and `MemoryPerShareSource` (`assigned_sources.py`) so the calculator is tested with fakes.

## The permission checks are those of deployment creation

- The action is a project-scope `CREATE` action like `CreateDeploymentAction`.
- The model and extra vfolders go through `resolve_user_vfolder_permissions`, so an unreadable one gives the same error as creation.
- Designated agents must belong to the resource group.
