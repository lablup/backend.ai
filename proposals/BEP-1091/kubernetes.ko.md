<!-- context-for-ai
type: detail-doc
parent: BEP-1091 (v2 가속기 plugin)
scope: Kubernetes 의 DRA 기본, device plugin 폴백, slot 과 device class 대응
depends-on: []
-->

# BEP-1091: Kubernetes 장치 경로

## 설계

### DRA 기본과 device plugin 폴백

![Kubernetes 장치 경로](acc-k8s.ko.svg)

Kubernetes 는 DRA 를 기본으로 하고, 제조사 DRA driver 가 없거나 alpha 인 경우 device plugin 을 씁니다. 장치는 kube-scheduler 가 고르고 worker 는 cluster gateway 를 거친 list 로 `ResourceSlice` 나 `status.allocatable` 에서 노드별 남은 자원만 계산합니다.

| 제조사 | Kubernetes 장치 경로 |
|---|---|
| NVIDIA | DRA driver `gpu.nvidia.com`: 전체 GPU, MIG, MPS, time-slicing |
| AMD | DRA driver(beta, 2026-01 갱신) |
| Furiosa RNGD | DRA driver `npu.furiosa.ai`(alpha, RNGD 만, Kubernetes 1.34 이상) |
| Gaudi | device plugin(DaemonSet) |

기각한 대안: device plugin 을 기본으로 둠. DRA 는 장치 속성과 공유를 표현합니다.

### slot 과 device class 대응

![slot 과 device class 대응](acc-slotmap.ko.svg)

대응 표는 설정이며 코드에 넣지 않습니다. 같은 slot 이 DRA 에서는 device class 로, device plugin 에서는 resource name 으로 대응합니다.

| slot | 대응 |
|---|---|
| `cuda.mem` | DRA driver `gpu.nvidia.com`. 메모리 분할은 장치 메모리 capacity 요청, 장치 단위는 `ExactCount` |
| `rngd.device` | DRA driver `npu.furiosa.ai`, alpha 인 동안 device plugin |
| 그 밖의 slot | 설정에서 정함 |

## 참고

- Kubernetes DRA, NVIDIA, ROCm, Furiosa DRA driver 문서
- Gaudi Kubernetes Device Plugin 문서
