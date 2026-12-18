<!-- context-for-ai
type: master-bep
scope: v2 node agent 의 가속기 plugin interface, CDI 부착, Kubernetes 장치 경로, 제조사 범위
detail-docs: [kubernetes.ko.md, vendors.ko.md]
key-constraints: [plugin 을 붙이는 방식은 BEP-1088, CDI spec 은 제조사 도구가 생성, 분할 GPU 방식은 후속 BEP 에서 정함]
phases: 4
-->

# v2 가속기 plugin

## 목표

v2 node agent 가 Go 가속기 plugin 으로 장치를 발견하고 할당하며 CDI 로 컨테이너에 붙이고, Kubernetes 는 DRA 로 같은 slot 을 제공합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| Go plugin interface | 가속기 plugin 코드가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | mock plugin 으로 발견, 할당, 부착, 지표, 복원이 동작 | BAI-1729 |
| CDI 장치 부착 | CDI 장치 이름을 만드는 코드가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | CDI 를 지원하는 제조사의 장치가 CDI 장치 이름으로 컨테이너에 붙음 | BAI-1729 |
| Kubernetes 장치 경로 | slot 과 device class 의 대응이 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | 대응 표 설정으로 DRA 나 device plugin 장치가 slot 으로 보임 | BAI-1729 |
| 첫 릴리스 제조사 5개 | 제조사 구현이 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | NVIDIA, AMD, Rebellions, Furiosa RNGD, Gaudi 의 장치로 커널이 실행 | BAI-1729 |

## 목표가 아닌 것

- plugin 을 붙이는 방식, 설정, 배포, 버전: BEP-1088 에서 다룹니다.
- node agent 의 HTTP 계약: BEP-1089 에서 다룹니다.
- GPU 의 메모리와 SM 격리, MPS, time-slicing: 첫 릴리스 후 후속 BEP 에서 정합니다.
- MIG 의 slot 과 후속 제조사: 제조사 범위 문서의 후속 표를 따라 후속으로 다룹니다.
- 제조사별 CDI spec 생성 도구와 장치 이름: 제조사 plugin 구현 단계에서 정합니다.
- Rebellions 의 Kubernetes 장치 경로: 구현 순서 4 에서 정합니다.
- Kata 실행 환경: 첫 릴리스 범위 밖입니다.

## 문서 목록

| 문서 | 내용 |
|---|---|
| [Kubernetes 장치 경로](./BEP-1091/kubernetes.ko.md) | DRA 기본, device plugin 폴백, slot 과 device class 대응 |
| [제조사 범위](./BEP-1091/vendors.ko.md) | 첫 릴리스와 후속 제조사의 지원 상태, 분할 GPU 후보 |

## 설계

### plugin interface

![가속기 plugin interface](BEP-1091/acc-interface.ko.svg)

node agent 가 interface 를 정의하고 plugin 이 구현하며, plugin 을 붙이는 방식은 BEP-1088 의 종류 표를 따릅니다. NVIDIA GPU 의 slot 은 `cuda.mem` 하나이고(GPU 자원 모델), 그 밖의 장치 slot 이름(`rocm.device` 등)은 Manager 와 사용자 API 의 계약이므로 main 과 같게 유지합니다.

| 항목 | main 의 Python(`src/ai/backend/agent/resources.py`) | v2 |
|---|---|---|
| 발견 | `list_devices` | 노드의 장치를 열거하고 장치 정보를 반환 |
| slot | `available_slots`, `get_metadata` | slot 이름과 표시 메타데이터를 선언 |
| 할당 맵 | `create_alloc_map` | 장치 단위 할당, 토폴로지가 필요하면 plugin 이 선택 |
| 부착 결과 | `generate_docker_args`, `generate_mounts`, `get_hooks` | CDI 장치 이름 목록, CDI 가 없는 제조사는 장치 노드 목록 |
| 지표 | `gather_node_measures`, `gather_container_measures` | 노드와 컨테이너 지표를 Prometheus 로 노출. label 과 Kubernetes 의 GPU 지표는 BEP-1097 |
| 복원 | `restore_from_container`, `get_attached_devices` | agent 재시작 후 할당을 복원 |

기각한 대안: docker 인자와 마운트를 만드는 메서드를 유지. CDI spec 이 장치 노드, 마운트, 환경 변수, hook 을 선언하므로 plugin 의 책임에서 뺍니다.

### CDI 장치 부착

![CDI 장치 부착](BEP-1091/acc-cdi.ko.svg)

CDI spec 파일은 제조사 도구가 만들고 plugin 은 장치 이름만 고르며, container runtime 이 이름으로 장치를 붙입니다. node agent 는 기동 때 container engine 의 CDI 지원을 검사합니다.

| 항목 | 규칙 |
|---|---|
| spec 생성 | 제조사 도구가 `/etc/cdi` 나 `/var/run/cdi` 에 생성, plugin 은 spec 을 만들지 않음 |
| 엔진 검사 | 기동 때 engine 이 CDI 를 지원하는지 확인하고 지원하지 않으면 해당 plugin 을 켜지 않음 |
| 장치 식별 | 할당 기록은 CDI 가 쓰는 UUID 로 저장, 인덱스로 저장하지 않음 |
| 복원 | CDI 만 쓰면 컨테이너 설정에 장치 노드가 없으므로 할당을 agent 상태 파일이나 컨테이너 label 에 기록 |
| CDI 없는 제조사 | plugin 이 장치 노드 목록을 반환 |

### GPU 자원 모델

NVIDIA GPU 의 요청, 예약, 한도, 사용량 slot 은 `cuda.mem`(바이트) 하나이고 장치 개수와 장치 메모리는 slot 이 아닌 장치 정보입니다.

| 항목 | 규칙 |
|---|---|
| 입력 변환 | 세션 생성과 스케줄 계산이 한 함수로 변환(배포 revision 은 변환하지 않고 후속). `cuda.mem` 은 정수 바이트만 받음. `cuda.shares` s 는 `cuda.mem` = s × 단위 메모리를 바이트로 올림, `cuda.device` n 은 장치 n 개 요청 |
| 단위 메모리 | 자원 그룹의 scheduling profile 설정 `cuda_share_unit_memory`, 기본 2 GiB |
| 조합 | `cuda.mem`, `cuda.shares`, `cuda.device` 중 둘 이상이 0 이 아니면 거부 |
| 장치 정보 | 요청은 `cuda_devices`(전체를 받을 장치 수, 0 이면 메모리 분할), 노드는 장치 수, 장치 한 장의 메모리, 공유할 수 있는 장치 수(`device_shareable`, 보고하지 않은 row 는 0), 남은 장치 수 |
| 스케줄러 | slot 합 비교에 장치 필터를 추가함. 메모리 분할은 한 장치의 메모리 이하이고 공유할 수 있는 장치가 있는 노드, 장치 단위는 남은 장치가 충분한 노드. 장치 단위의 `cuda.mem` 은 노드를 고른 뒤 노드의 장치 메모리 × 장치 수로 정산하고 `requested` 도 그 값이 됨. 한도 검사는 노드를 고른 뒤 정산량으로 하며 첫 노드가 한도를 초과하면 다른 노드를 시도하지 않고 세션이 대기하고, 생성 때의 pending 한도는 장치 단위를 세지 않음. 장치별 단편화는 보지 않으므로 맞지 않으면 Pod 시작 대기 시간 초과로 끝남. 노드 선택 실패의 `required_reduction` 은 slot 합과 장치 수를 합산하지 않고 `cuda_devices` 로 따로 보임 |
| Kubernetes | 메모리 분할은 DRA consumable capacity 요청(`capacity.requests.memory`)에 셀렉터 `device.allowMultipleAllocations == true` 를 붙이며, 공유할 수 없는 장치에서 capacity 요청은 장치 전체를 독점하기 때문입니다. 장치 단위는 `ExactCount` ResourceClaim 이며 셀렉터로 메모리 capacity 가 노드의 장치 메모리와 같은 장치만 고르고 그 capacity 전체를 요청해, 공유할 수 있는 장치도 전체를 소비합니다(driver 의 requestPolicy 는 요청을 step 단위로 올리므로 장치 메모리는 step 의 배수여야 하며, 아니면 용량을 초과해 Pod 가 시작하지 않음). 스케줄러가 노드의 장치 메모리를 주지 않은 장치 단위 요청은 거부함. 노드 보고의 `cuda.mem` 용량은 장치 수 × 가장 작은 장치 메모리이고(노드에서 가장 작은 메모리의 장치만 세며, 더 큰 장치는 장치 단위 요청의 셀렉터가 고르지 않으므로 수와 용량에서 빠짐), 장치 정보는 장치 수, 장치 메모리, 공유할 수 있는 장치 수(`allowMultipleAllocations`)이며 장치가 없는 노드는 GPU slot 을 보고하지 않음. 장치는 메모리 capacity 가 있고 `GPUDeviceAttributes` 옵션의 문자열 attribute 와 모두 일치하는 것만 셈(claim 의 셀렉터에도 같은 조건이 붙으며 `GPUDriver` 는 DeviceClass 가 고르는 driver 와 같아야 함, 기본은 거르지 않음). `GPUDriver`, `GPUDeviceClass`, `GPUMemoryCapacity`, `GPUDeviceAttributes`, `DeviceClasses` 는 실행 환경에 저장하고 REST 와 GraphQL 로 설정하며(BEP-1099), 비워 둔 값은 기본값을 씀. 공유할 수 있는 장치가 없는 노드에는 메모리 분할이 배치되지 않음 |
| 응답 | 세션은 `cuda.mem` 과 `cuda_devices` 로 보이고 옛 이름으로 되돌려 대응하지 않음 |

제약: 메모리 분할은 스케줄링 회계이며 컨테이너의 GPU 메모리와 SM 을 격리하지 않습니다. CUDA 가 아닌 장치는 개수 slot(`rocm.device` 등)을 유지합니다.

## 영향

- BEP-1016: v2 쪽을 이 BEP 가 대체하며 hook 의 mounts 반환은 CDI 로 대체합니다.
- BEP-1044: v2 쪽의 장치 단위 할당을 이 BEP 의 할당 맵이 대체합니다.
- main 의 Python: BEP-1016, BEP-1044 대로 유지합니다.
- 운영자: 제조사 CDI 도구를 노드에 설치하고 CDI spec 을 생성합니다.

## 구현 순서

1. interface 와 mock plugin: 발견, 할당, 부착, 지표, 복원이 mock 으로 동작(이슈 미정)
2. NVIDIA plugin: GPU 단위 할당이 CDI 로 붙음(이슈 미정)
3. 나머지 제조사 plugin: AMD, Rebellions, Furiosa RNGD, Gaudi 의 장치로 커널이 실행(이슈 미정)
4. Kubernetes 대응 표: DRA 와 device plugin 장치가 slot 으로 보임(이슈 미정)

## 참고

- BEP-1084 v2 전체 아키텍처
- BEP-1088 v2 확장 지점
- BEP-1016 Accelerator Interface v2, BEP-1044 Multi-Agent Device Split
- CNCF Container Device Interface, Kubernetes Dynamic Resource Allocation
