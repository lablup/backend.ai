<!-- context-for-ai
type: detail-doc
parent: BEP-1091 (v2 가속기 plugin)
scope: 첫 릴리스와 후속 제조사의 지원 상태, 분할 GPU 후보
depends-on: [kubernetes.ko.md]
-->

# BEP-1091: 제조사 범위

## 설계

### 제조사별 지원 상태

![첫 릴리스와 후속 제조사](acc-vendors.ko.svg)

첫 릴리스는 main 의 Python 구현이 있는 5개 제조사입니다.

| 제조사 | CDI 장치 부착 |
|---|---|
| NVIDIA | Python `cuda_open` 에 CDI 경로가 있음 |
| AMD | Python `rocm` 은 `Devices` 로 부착 |
| Rebellions | `rbln-ctk cdi generate` 와 엔진 버전(Docker 25 이상, containerd 1.7 이상). Python `rebel100` 은 CDI, `atom` 계열은 `Devices` |
| Furiosa RNGD | Python `rngd` 는 `Devices` 와 `IPC_LOCK` |
| Gaudi | Python `habana` 는 `Devices` 로 부착 |

| 후속 제조사 | 상태 |
|---|---|
| Tenstorrent | DRA driver 문서(Kubernetes 1.33 이상) |
| Furiosa Warboy | Python `warboy` 구현 |
| HyperAccel | Python `hyperaccel` 구현 |
| TPU | Python 은 gcloud 로 TPU VM 을 발견 |
| Graphcore IPU | Python `ipu` 구현 |

### 분할 GPU

![분할 GPU 방식](acc-fractional.ko.svg)

첫 릴리스는 NVIDIA 정수 GPU 와 장치 메모리 분할(DRA consumable capacity, 격리 없음)을 지원하고, MIG 는 `cuda.mem` 단일 slot 모델의 범위 밖이라 slot 을 이 BEP 에서 정하지 않습니다.

| 후보 | 상태 |
|---|---|
| MIG | 범위 밖. 정적, 동적 MIG 의 slot 은 후속. main 의 `cuda_open` 은 MIG 를 UUID 해석에만 사용 |
| MPS | NVIDIA DRA driver 문서에 있음 |
| time-slicing | NVIDIA DRA driver 문서에 있음 |
| DRA 공유 | 장치 메모리 분할로 첫 릴리스에 포함. 메모리와 SM 격리는 후속 |

기각한 대안: main 의 `cuda.shares` 를 slot 으로 가져옴. 요청의 입력 이름으로만 받아 `cuda.mem` 으로 변환합니다.

## 참고

- Rebellions toolkit, Furiosa, Tenstorrent, NVIDIA DRA, Gaudi 문서
