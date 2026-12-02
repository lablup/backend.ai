# 배포 메모리 추정

English: [KNOWLEDGE.md](KNOWLEDGE.md)

추정은 배포를 생성하기 전에 모델이 GPU 메모리를 얼마나 필요로 하는지, replica 가 얼마를 받는지, 뒤의 값이 앞의 값을 충당하는지를 답한다.
필요량과 배정량은 서로 다른 두 계산기가 내고, 판정은 두 결과와 엔진 설정만으로 정해지는 순수 함수다.

## 판정은 GPU당 필요량을 GPU당 사용 가능량과 비교한다

- GPU당 사용 가능량 = GPU당 배정량의 최솟값 x `gpu_memory_utilization`. 배정량이 agent 마다 다르면 가장 작은 값을 쓴다.
- GPU당 필요량이 사용 가능량의 90% 이하면 `sufficient`, 90% 초과 100% 이하면 `tight`, 100% 초과면 `insufficient` 다.
- 90% 여유는 activation 과 실행 중 추가 사용량(CUDA graph)을 덮으려는 추정이지 측정값이 아니다. RTX A4000 16GB 에서 Qwen3-4B 는 사용 가능량의 93% 에서 실패했다.

## GPU 수를 메모리보다 먼저 검사한다

| 경우 | 판정 | 사유 코드 |
|---|---|---|
| 요청 GPU 수 < tensor x pipeline x data parallel | `insufficient` | `too_few_gpus` |
| 요청 GPU 수 > tensor x pipeline x data parallel | 메모리로 판정 | `unused_gpus` 추가 |
| GPU당 필요량 없음 | `unknown` | `required_memory_missing` |
| GPU당 배정량 최솟값 없음 | `unknown` | `assigned_memory_missing` |

- 사유는 문자열 values 매핑을 가진 코드다. 문구는 클라이언트가 코드로 고른다.
- 요청 GPU 수는 병합된 자원 요청의 `*.device` slot 합이다.
- `*.shares` slot 만 있고 `*.device` slot 이 없는 요청은 장치 단위 개수가 없다(`null`). GPU 수 검사 두 가지는 건너뛰고 메모리로 판정한다.
- 두 slot 이 모두 없는 요청은 0 으로 세므로 `too_few_gpus` 다.

## 엔진 설정은 preset 이름으로 읽는다

- 값은 revision preset 의 값을 입력의 값이 우선 적용된 결과이고, 배포 생성과 같은 순서로 preset id 별로 병합해 runtime variant preset row 의 기본값에 우선 적용한다.
- 이름은 runtime variant 마다 같고 key 는 다르다. `gpu-memory-utilization` 은 vLLM 에서 `--gpu-memory-utilization`, SGLang 에서 `--mem-fraction-static` 이다.
- 최대 길이는 vLLM 에서 `max-model-len`, SGLang 에서 `context-length` 이다.
- preset row 도 값도 없는 이름은 utilization 0.9, 병렬 크기 1, dtype `auto` 로 둔다.

## 두 계산기는 모듈이 따로다

- `required.py`(BAI-1851)는 모델 vfolder 로 weights, KV cache, 합계, GPU당 필요량을 계산한다. 보조 모듈은 `model_folder.py`(storage proxy 로 목록과 읽기), `weight_files.py`, `kv_cache.py` 다.
- `assigned.py`(BAI-1852)는 resource group, 지정 agent, 자원 요청으로 GPU당 배정량을 계산한다.
- 계산기가 들어오기 전에는 "계산 안 함" 사유가 붙은 빈 결과를 돌려주므로 판정은 `unknown` 이다.

## 모델 디렉터리는 모델 인자로 찾는다

| 모델 인자 | 모델 디렉터리 |
|---|---|
| 없음 | 모델 마운트 하위 경로(없으면 `.`) |
| 모델 마운트 경로 아래의 절대 경로 | 모델 마운트 하위 경로 아래 그 상대 경로 |
| 마운트 경로 밖이거나 `Qwen/Qwen3-0.6B` 같은 HuggingFace 이름 | 없음: 필요량 알 수 없음, `model_outside_vfolder` |

## weights 는 한 번만 센다

먼저 맞는 규칙을 쓴다. 같은 weights 가 두 형식으로 있어도 더하지 않는다.

1. `model.safetensors.index.json` 의 `metadata.total_size`.
2. `*.safetensors` 크기 합.
3. `*.bin` 과 `*.pt` 크기 합.
4. GGUF: 파일 하나, 또는 완결된 한 벌의 분할 파일(`-00001-of-0000N`). 그 밖의 GGUF 구성은 `weight_file_not_chosen` 으로 알 수 없음이다.
5. weights 파일이 없으면 `no_weight_file` 로 알 수 없음이다.

크기는 파일 크기라 미리 양자화한 모델도 그대로 센다.

## KV cache 는 최대 길이 시퀀스 하나 분이다

`KV cache = 2 x 레이어 수 x KV 헤드 수 x head 크기 x 최대 길이 x KV dtype 바이트`

| 항 | 출처 |
|---|---|
| 레이어 수 | `num_hidden_layers` |
| KV 헤드 수 | `num_key_value_heads`, 없으면 `num_attention_heads` |
| head 크기 | `head_dim`, 없으면 `hidden_size / num_attention_heads` |
| 최대 길이 | `EngineSettings.max_length`, 없으면 `max_position_embeddings` |
| KV dtype | `auto` 가 아닌 `kv_cache_dtype`, 아니면 `auto` 가 아닌 `dtype`, 아니면 `config.json` 의 `torch_dtype` |

- dtype 바이트는 `kv_cache.py` 의 표 하나로 정한다: float32 4, float16 과 bfloat16 2, fp8 계열 1. 표에 없는 이름은 KV cache 를 알 수 없음으로 둔다. `dtype=auto` 에서 float32 체크포인트는 float16 으로 실행되므로 2 로 센다.
- 언어 모델을 `text_config` 아래에 두는 멀티모달 `config.json` 은 그 안에서 읽는다.
- MLA(`kv_lora_rank`), 하이브리드 선형 어텐션(`full_attention_interval`, `linear_*`), 레이어마다 어텐션 종류가 다른 모델(`full_attention` 이 아닌 값이 든 `layer_types`)은 식이 맞지 않는다. KV cache 는 `attention_not_countable` 로 알 수 없음이다.
- `config.json` 이 없거나 읽을 수 없으면(GGUF 등) weights 는 돌려주고 KV cache 는 `kv_cache_not_counted`(values 에 `weights_bytes`)로 알 수 없음이며 판정은 `unknown` 이다.

## GPU당 필요량

- `합계 = weights + KV cache`.
- GPU당 KV 헤드 수 = `max(1, KV 헤드 수 // tensor parallel)`.
- `GPU당 = weights / (tensor x pipeline) + KV cache x (GPU당 KV 헤드 수 / KV 헤드 수) / pipeline`, 올림한다.
- data parallel 은 모델을 복제하므로 필요량을 나누지 않는다.

## 권한 검사는 배포 생성과 같다

- action 은 `CreateDeploymentAction` 처럼 project scope `CREATE` action 이다.
- 모델과 추가 vfolder 는 `resolve_user_vfolder_permissions` 를 거치므로 읽을 수 없는 vfolder 는 생성과 같은 오류가 난다.
- 지정 agent 는 resource group 에 속해야 한다.
