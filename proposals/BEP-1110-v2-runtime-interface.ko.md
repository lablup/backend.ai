# v2 실행 환경 인터페이스와 배포 실행

## 목표

state machine 이 Kubernetes 와 bare-metal 을 같은 인터페이스로 다루고, 배포의 replica group 을 Kubernetes Deployment 로 실행합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 실행 환경 인터페이스 | 배포 실행의 인터페이스가 없음(`internal/worker/environment`) | Kubernetes 구현과 bare-metal 을 흉내 낸 구현이 같은 계약 테스트를 통과 | BAI-4026 |
| 배포를 Deployment 로 실행 | replica 마다 세션을 생성(`internal/store/worker/deployment`) | worker 를 멈추고 삭제한 replica Pod 가 다시 생성되어 요청을 받음 | (이슈 미정) |
| 배포의 자원 계산 | 세션의 커널만 계산(`internal/store/worker/session`) | replica 의 GPU 가 노드의 남은 자원과 사용량 한도에 계산됨 | (이슈 미정) |

## 목표가 아닌 것

- replica 수의 자동 조정과 유휴 판정: 별도 BEP 에서 다룹니다.
- bare-metal 구현: 인터페이스와 계약 테스트까지만 다룹니다(BEP-1089 의 후속).
- 지표와 로그의 수집 경로: BEP-1097, BEP-1103 에서 다룹니다.
- 배포 전략의 설정 값: BEP-1006, BEP-1049 를 따릅니다.
- replica 안에서의 앱 실행과 명령 실행: 다루지 않습니다.

## 설계

### 실행 환경 인터페이스

![state machine 과 실행 환경 사이의 인터페이스](BEP-1110/runtime.ko.svg)

state machine 은 아래 인터페이스만 호출하고 실행 환경의 종류로 분기하지 않습니다. 인터페이스의 타입에는 Pod, Service, PodGroup 같은 Kubernetes 의 개념을 두지 않습니다.

| 인터페이스 | state machine 의 요청 | Kubernetes | bare-metal |
|---|---|---|---|
| `KernelRuntime` | 세션의 커널 준비, 생성, 종료, 관측과 앱 실행. replica 는 다루지 않음 | Pod, Job | node agent 의 컨테이너 |
| `ReplicaGroupRuntime` | `Apply`(내용), `Scale`(수), `Delete`, `Observe` | Deployment, LeaderWorkerSet | 자리 목록대로 node agent 로 생성 |
| `NetworkRuntime` | 네트워크의 생성, 복구, 삭제, 관측 | headless Service | 노드 사이의 네트워크 |
| `AddressRuntime` | 연결 지점(세션, replica group)과 주소의 적용, 삭제, 관측 | HTTPRoute, Service | 사이트 Envoy |
| `GatewayAuthRuntime` | 앱 주소의 인증 설정 | Envoy Gateway 의 정책 | 사이트 Envoy |
| `ImageRuntime` | 노드에 받아 둔 이미지의 정리 | 지원하지 않음 | node agent |
| 환경의 공통 부분 | `Capabilities`, 노드 보고와 표시, 동기화 상태, 변경 알림 | informer | node agent 의 보고 |

| 계약 | 규칙. 계약 테스트 하나로 모든 구현을 검사 |
|---|---|
| 적용 | `Apply` 는 리비전과 추가, 부족 허용 수를 전달하고 replica 수는 변경하지 않음. 반복해도 결과가 같고, 없는 대상의 삭제는 성공 |
| 수 | `Scale` 은 고정한 수 또는 환경에 맡길 범위와 규칙 중 하나만 전달 |
| 관측 | 대상이 없음과 아직 알 수 없음을 구분. 알 수 없는 동안 전이하지 않음 |
| 실패 | 다시 시도할 에러와 포기할 거부를 구분. 거부에는 사유를 둠 |
| 복구 | replica 를 같은 노드에서 다시 시작하는 일은 구현이 맡음. 커널은 복구하지 않고 종료로 보고 |
| 노드 선택 | Kubernetes 는 구현이 선택하고 다른 노드로도 복구. bare-metal 은 worker 가 replica 마다 자리를 정해 `Scale` 로 전달하고, 노드를 잃은 경우 다른 노드에 새 자리를 정함 |
| 지원하지 않는 기능 | 무시하지 않고 거부. worker 가 `Capabilities` 를 DB 에 기록하고 api 는 그 값으로 먼저 거부 |

세션의 커널과 배포의 리비전은 컨테이너 내용의 타입(`ContainerSpec`)만 함께 쓰고, 환경별 라이브러리는 그 구현의 패키지에서만 import 합니다.

기각한 대안: 배포 실행을 `KernelRuntime` 으로 처리. Kubernetes 의 복구, rolling, 자동 조정을 사용할 수 없습니다.

### 배포 실행

![배포를 실행하는 Kubernetes 객체](BEP-1110/group.ko.svg)

Kubernetes 에서 replica group 하나는 Deployment 하나와 Service 하나이고, replica 는 세션이 아니라 Deployment 가 생성한 Pod 입니다. 이 절은 BEP-1087, BEP-1099 에서 replica 를 세션으로 다루는 부분을 대체합니다. [구조 가이드](../docs/architecture/KNOWLEDGE.ko.md)의 작업 그림에서는 replica 의 세션 참조가 없어집니다.

| 항목 | 규칙 |
|---|---|
| replica row | worker 가 Pod 를 처음 관측할 때 기록하고 Pod 의 UID 로 식별. 세션과 커널 row 는 만들지 않음 |
| 리비전 | Pod template 에 리비전 id 를 기록. 같은 group 의 이전 리비전은 ReplicaSet 으로 구분 |
| rolling | Deployment 하나의 RollingUpdate. 비율은 지금처럼 올림, 내림한 개수로 전달. bare-metal 은 worker 가 자리 목록을 단계마다 변경 |
| blue-green, canary | replica group 두 개. HTTPRoute 의 비율로 전환(BEP-1092) |
| 배포 실패 | worker 가 시간 초과를 판정. rolling 은 이전 리비전의 template 을 다시 적용하고, 나머지는 비율을 되돌림 |
| 여러 노드의 replica | LeaderWorkerSet 으로 실행. 설치되지 않은 클러스터는 거부 |
| 이전 버전에서 옮긴 배포 | 리비전의 내용을 완성한 후 처음부터 Deployment 로 실행. 이미 있던 mount 는 유지하고 프로필에서 합친 mount 는 배포 소유자로 판정 |

| 내용, 요청, 종료 | 규칙 |
|---|---|
| 리비전의 내용 | api 가 리비전을 생성할 때 세션 프로필의 값까지 합쳐 완성하고, 모든 mount 의 권한과 상한을 리비전을 생성한 사용자로 판정. worker 는 비밀값과 리비전과 따로 바뀌는 값만 추가 |
| 공유가 취소된 vfolder | 실행 중인 replica 는 유지. 다음 리비전을 생성할 때 다시 판정 |
| 요청을 받을 Pod | Service 가 replica group 의 label 과 Pod 의 Ready 로 선택. worker 가 Pod 마다 붙이던 label 은 사용하지 않음 |
| 종료 | 요청에서 빠진 후 preStop 에서 기다리고 종료. BEP-1084 의 readinessGates 를 대체 |
| 종료 유예 | `terminationGracePeriodSeconds` 에 preStop 의 대기 시간을 포함 |
| 컨테이너의 종료 | 같은 Pod 에서 다시 시작. 반복 실패는 replica 의 사유로 표시 |
| replica 수를 쓰는 쪽 | 한 시점에 worker 또는 HPA 하나. worker 는 Deployment 의 적용에서 수를 빼고 `scale` 하위 자원으로만 씀 |

기각한 대안: replica 마다 세션을 생성하는 지금의 방식. worker 가 멈추면 replica 가 복구되지 않습니다.
기각한 대안: Backend.AI 의 CRD 와 operator. 기준 상태가 Manager DB 와 클러스터 둘로 나뉩니다(BEP-1084).

### 자원 계산과 조회

![배포의 자원 계산](BEP-1110/account.ko.svg)

자원 할당과 사용량 기록의 주체에 replica 를 추가해 세션과 함께 계산합니다. kube-scheduler 가 노드와 GPU 를 고르므로 worker 는 Pod 를 관측한 후 할당을 기록합니다.

| 항목 | 규칙 |
|---|---|
| 노드의 남은 자원 | 배치된 Pod 의 할당을 뺌. 아직 배치되지 않은 Pod 는 자원 그룹의 대기 수요로 계산 |
| 사용량 한도 | 승인한 replica 수와 관측한 Pod 수(종료 중 포함) 가운데 큰 값으로 계산 |
| 배포 중의 추가 replica | rolling 은 추가로 허용한 수, blue-green 과 canary 는 두 group 의 수를 모두 승인 |
| 한도 부족 | 배포를 시작하지 않고 사유를 기록 |
| 사용량 기록, fair share | Pod 의 시작, 종료 시각으로 세션과 같은 단위로 기록. worker 가 관측하지 못하고 사라진 Pod 는 기록되지 않음 |
| GPU 조건 | 종류와 메모리 조건을 모든 replica 에 같게 전달. replica 마다 다른 장치는 지정할 수 없음 |
| vfolder 사용 중 판정 | 끝나지 않은 replica 의 mount 를 포함 |

| 조회 | 규칙 |
|---|---|
| Pod label | domain, project, user, 자원 그룹, deployment, replica group, 리비전의 id 와 `backendai_workload_id` |
| `backendai_workload_id` | 세션은 세션 id, replica 는 deployment id |
| 로그와 지표의 권한 | deployment 의 READ. 일부만 읽을 수 있는 사용자는 세션과 deployment 의 id 목록으로 제한 |
| 조회 조건 | `backendai_workload_id` 가 있는 series. label 이 없던 기간은 세션 id 로만 조회 |
| 저장소 선택 | replica 가 실행된 노드의 data source |

## 영향

- BEP-1084: readinessGates 를 쓰는 종료 방식을 preStop 으로 변경합니다.
- BEP-1087, BEP-1099: replica 를 세션으로 다루는 규칙을 대체합니다.
- BEP-1097, BEP-1103: 배포의 지표와 로그의 조회 조건을 변경합니다.
- API: replica 의 세션 조회 대신 Pod 기준의 상태와 사유를 제공합니다.
- 권한: worker 에 LeaderWorkerSet 과 `deployments/scale` 의 변경을 추가합니다.
- 기존 타입: PodGroup 삭제, 노드 label, Gateway namespace 를 공통 값으로 변경합니다.
- 장애: Kubernetes 에서는 worker 가 멈춰도 replica 가 복구되고 요청을 받습니다.

## 구현 순서

1. 인터페이스: 타입, 계약 테스트, 메모리에서 동작하는 구현과 완성된 리비전으로 인터페이스 목표를 해소
2. 자원 계산: replica 를 할당과 사용량의 주체로 추가해 자원 계산 목표를 해소
3. Deployment 실행: 생성, 관측, 종료로 배포 실행 목표를 해소
4. 배포 전략: rolling, blue-green, canary 와 되돌리기
5. 조회: 로그와 지표의 조회 조건
6. 여러 노드의 replica: LeaderWorkerSet 으로 실행

## 참고

- [BEP-1084](BEP-1084-v2-architecture.ko.md): 실행 환경과 복제본 그룹
- [BEP-1089](BEP-1089-v2-agent-contract.ko.md): node agent
- [BEP-1092](BEP-1092-v2-app-access.ko.md): 주소와 배포 중의 비율
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.ko.md): Kubernetes 실행
- [LeaderWorkerSet](https://github.com/kubernetes-sigs/lws)
