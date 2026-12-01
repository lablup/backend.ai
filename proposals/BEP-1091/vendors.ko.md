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

첫 릴리스는 NVIDIA 정수 GPU 와 정적 MIG 만 지원하고, 정적 MIG 는 운영자가 인스턴스를 사전에 만들고 MIG 인스턴스를 별도 slot 으로 선언합니다.

| 후보 | 상태 |
|---|---|
| MIG | 정적 구성은 첫 릴리스. main 의 `cuda_open` 은 MIG 를 UUID 해석에만 사용. 동적 MIG 는 후속 |
| MPS | NVIDIA DRA driver 문서에 있음 |
| time-slicing | NVIDIA DRA driver 문서에 있음 |
| DRA 공유 | consumable capacity 를 NVIDIA DRA driver 문서에서 설명 |

기각한 대안: main 의 `cuda.shares` 를 첫 릴리스에 가져옴. main 의 공개 `cuda_open` 에 분할 slot 이 없고 mock plugin 에만 있어 요구 범위를 확인할 수 없습니다.

## 참고

- Rebellions toolkit, Furiosa, Tenstorrent, NVIDIA DRA, Gaudi 문서
