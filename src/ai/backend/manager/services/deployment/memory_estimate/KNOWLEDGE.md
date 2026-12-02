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
  - src/ai/backend/manager/services/deployment/memory_estimate/required.py
  - src/ai/backend/manager/services/deployment/memory_estimate/weight_files.py
  - src/ai/backend/manager/services/deployment/memory_estimate/kv_cache.py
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

- `required.py` (BAI-1851) computes weights, KV cache, total and per GPU from the model vfolder. Its helpers are `model_folder.py` (list and read through the storage proxy), `weight_files.py` and `kv_cache.py`.
- `assigned.py` (BAI-1852) computes the assigned amount per GPU from the resource group, designated agents and resource request.
- Until a calculator lands, it returns an empty result with a "not computed" reason, so the verdict is `unknown`.

## The model directory is found from the model argument

| Model argument | Model directory |
|---|---|
| unset | the model mount subpath (`.` when none) |
| absolute path under the model mount destination | that relative path under the model mount subpath |
| outside the mount destination, or a HuggingFace name such as `Qwen/Qwen3-0.6B` | none: required amount unknown, `model_outside_vfolder` |

## The weights are counted once

First match wins; the same weights in two formats are not added.

1. `model.safetensors.index.json` `metadata.total_size`.
2. The sum of `*.safetensors`.
3. The sum of `*.bin` and `*.pt`.
4. GGUF: the one file, or the files of one complete split set (`-00001-of-0000N`). Any other GGUF layout is unknown with `weight_file_not_chosen`.
5. No weight file: unknown with `no_weight_file`.

The size is the file size, so a pre-quantized model is counted as it is.

## The KV cache is one sequence of the maximum length

`KV cache = 2 x layers x KV heads x head size x max length x KV dtype bytes`

| Term | Source |
|---|---|
| layers | `num_hidden_layers` |
| KV heads | `num_key_value_heads`, else `num_attention_heads` |
| head size | `head_dim`, else `hidden_size / num_attention_heads` |
| max length | `EngineSettings.max_length`, else `max_position_embeddings` |
| KV dtype | `kv_cache_dtype` unless `auto`, else `dtype` unless `auto`, else `torch_dtype` of `config.json` |

- Dtype bytes come from one table in `kv_cache.py`: float32 4, float16 and bfloat16 2, fp8 variants 1. An unknown name makes the KV cache unknown. A float32 checkpoint under `dtype=auto` runs as float16, so it counts 2.
- A multimodal `config.json` that keeps the language model under `text_config` is read from there.
- The formula does not fit MLA (`kv_lora_rank`), hybrid linear attention (`full_attention_interval`, `linear_*`) and per-layer attention types (`layer_types` with a value other than `full_attention`). The KV cache is unknown with `attention_not_countable`.
- No or unreadable `config.json` (GGUF and others): the weights are returned, the KV cache is unknown with `kv_cache_not_counted` and `weights_bytes` in its values, and the verdict is `unknown`.

## The required amount per GPU

- `total = weights + KV cache`.
- KV heads per GPU = `max(1, KV heads // tensor parallel)`.
- `per GPU = weights / (tensor x pipeline) + KV cache x (KV heads per GPU / KV heads) / pipeline`, rounded up.
- Data parallel replicates the model, so it does not divide the amount.

## The permission checks are those of deployment creation

- The action is a project-scope `CREATE` action like `CreateDeploymentAction`.
- The model and extra vfolders go through `resolve_user_vfolder_permissions`, so an unreadable one gives the same error as creation.
- Designated agents must belong to the resource group.
