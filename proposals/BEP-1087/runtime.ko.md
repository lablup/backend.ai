<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: runtime interface, fake runtime, 관측 table 과 그 변화로 깨어나는 worker, 놓친 보고 비교
depends-on: [execution.ko.md]
-->

# BEP-1087: runtime

## 설계

### runtime interface 와 fake runtime

![runtime 호출과 보고](runtime.ko.svg)

`reconcile` 패키지가 Runtime interface 를 정의하고 구현은 `runtime` 아래에 둡니다(BEP-1085). 두 구현의 차이와 Kubernetes 객체 대응은 BEP-1084 이고, 두 구현 모두 gateway(bare-metal 은 agent gateway, Kubernetes 는 cluster gateway)에 직접 연결하지 않고, gateway 연결을 가진 Manager api replica 로 요청하면 replica 가 터널로 전달합니다(BEP-1089). 작업 요청의 접수 응답과 멱등 규칙은 BEP-1089 의 요청 계약을 따르고, `runtime/fake` 는 같은 계약에 따라 reconciler 테스트에 사용합니다.

| 동작 | 규칙 |
|---|---|
| 준비, 생성, 삭제 | BEP-1089 의 요청 계약. 결과는 보고 |
| 목록 | 응답으로 반환, 놓친 보고 비교와 복구에 사용 |
| 오류 | 다시 시도할 오류와 포기할 오류를 구분해 루프에 반환. gateway 연결이 없어 api 가 돌려준 즉시 실패는 다시 시도할 오류 |
| 이벤트 | 관측 table 의 변화를 reconciler 로 전달. 상태는 응답이 아니라 이 값으로 전이 |

### 관측 table

외부 객체(Pod, Service, PVC, Job, Deployment, 컨테이너, storage 작업, health check) 하나에 `runtime_objects` row 하나를 두어 우리 대상(엔티티나 field)과 잇고 최신 관측 값을 담습니다. 관측 상태가 바뀌면 `runtime_observations` 에 row 를 쌓습니다.

| `runtime_objects` column | 내용 |
|---|---|
| `id` | primary key |
| `external_kind`, `external_id` | 외부 객체의 종류와 실행 환경 안의 이름. health check 는 `health_check` 와 replica id 이고 대상은 replica. 우리가 만드는 객체는 대상 id 로 이름을 정해 생성 요청에 담음. 실행 환경이 붙인 id(Kubernetes UID, 컨테이너 id)는 jsonb |
| `target_type`, `target_id` | 우리 대상 |
| `observed_state`, `observed_at` | 공통 값으로 변환한 관측 상태와 관측 시각. health check 는 확인 결과(healthy, unhealthy 등). 보고 전에는 NULL |
| `observed` | jsonb. 받은 값 전체. Go 에서는 실행 환경별 구조체로만 읽고 씀 |

| 항목 | 규칙 |
|---|---|
| 제약 | unique `(external_kind, external_id)`. FK 용 unique `(id, target_type, target_id)`. index `(target_type, target_id)` |
| 등록 | worker 가 외부 객체를 요청하기로 한 전이 트랜잭션에서 row 를 넣고, 커밋한 후 같은 이름으로 요청. 이름이 같으면 실행 환경이 거부하므로 요청이 멱등. health check 는 replica 가 `running` 이 되어 확인을 시작하는 전이 트랜잭션에서 넣고, replica 가 `terminating` 이 되면 worker 가 확인 중지를 요청하며 이후 도착한 health 관측은 전이를 일으키지 않음 |
| 우리가 만들지 않은 객체 | Deployment 와 Job 이 만든 Pod 는 첫 보고 때 api 가 관리 label 로 소속을 확인해 등록하고 대상은 그 replica group 이나 session. replica 는 worker 가 정함 |
| 보고 기록 | api 가 `(external_kind, external_id)` 로 row 를 찾아 `observed_at` 이 더 새로운 경우만 최신 값을 덮어쓰고, `observed_state` 가 바뀐 경우 `runtime_observations` 에 row 를 추가. 한 트랜잭션 |
| 관측 history | `runtime_observations`: `id`, `created_at`, `runtime_object_id`, `target_type`, `target_id`, `observed_state`, `observed_at`, `observed`. 복합 FK `(runtime_object_id, target_type, target_id)` → `runtime_objects(id, target_type, target_id)`, `ON UPDATE CASCADE`, `ON DELETE CASCADE`. index `(target_id, created_at DESC, id DESC)` |
| 조회 | 전이 history 와 같은 history 조회에서 `category` `observed_state` 로 보임. `transition_history` 에는 `observed_state` row 가 없고 `runtime_observations` 에서 가져옴. 정렬은 기록 시각 `created_at` 과 `id`(BEP-1086) |
| 삭제 | 대상을 purge 할 때 매핑 row 와 관측 history 를 함께 삭제. 그 전의 관측 history 는 보존 기간 설정으로 삭제 |

기각한 대안: 대상마다 1:1 보고 table, 대상 row 의 관측 column. 대상 하나의 외부 객체가 여럿이고(Pod, Service, PVC) Kubernetes Deployment 가 만든 Pod 를 replica 에 이을 수 없습니다.

### 관측의 수신과 놓친 보고 비교

![관측 table 로 깨어나는 worker](gateway-report.ko.svg)

![놓친 보고 비교](missed-reports.ko.svg)

보고의 수신은 BEP-1089 가 맡고, worker 는 api 가 관측 table 에 기록한 값을 NOTIFY 와 주기적 확인으로 읽으며 kube-apiserver 에 직접 연결하지 않고 informer 를 실행하지 않습니다. gateway 의 보고는 전달이 끊기면 놓칠 수 있습니다. worker 는 주기적으로, gateway 나 노드를 다시 연결한 때도 gateway 를 거친 runtime 목록(Kubernetes 는 list)을 받아 `runtime_objects` 의 최신 관측 값과 비교하고 차이를 같은 조건부 upsert 로 기록합니다.

| 항목 | 규칙 |
|---|---|
| 보고 경로 | BEP-1089 의 보고 수신(bare-metal 과 Kubernetes 가 같음). health check 는 bare-metal 은 agent, Kubernetes 는 cluster gateway 가 같은 kind 와 같은 기록으로 보고 |
| 깨우기 | 관측 table 의 변화를 NOTIFY 로 받고 주기적 확인이 안전망 |
| 비교 대상 | runtime 목록의 외부 객체 상태(health check 는 replica id 와 마지막 결과)와 `runtime_objects` 의 최신 관측 값 |
| 기록 | 외부 객체마다 `observed_at` 이 더 새로운 경우만 반영 |
| 보고가 없음 | 사라진 것으로 보지 않음. 종료 보고나 성공한 목록 조회로 확인한 경우만 기록 |

### 남은 객체 정리

강제 종료, worker 의 중단, 실행 환경과의 연결 끊김으로 실행 환경에 객체가 남을 수 있습니다. worker 는 놓친 보고 비교와 같은 목록으로 남은 객체를 찾아 삭제합니다.

| 항목 | 규칙 |
|---|---|
| 대상 | `health_check` 는 관리 label 이 없어 제외. 관리 label 이 있고, 자기 `runtime_objects` row 가 없거나 대상이 끝난 객체. Deployment 와 Job 이 만든 Pod 는 소속(replica group, session) label 의 row 도 없거나 끝난 경우만 |
| 오삭제 방지 | worker 는 row 를 넣고 커밋한 후 생성을 요청하므로 새로 만든 객체에는 늘 row 가 있음 |
| 주기 | 주기적으로, 그리고 gateway 나 노드를 다시 연결한 때 |
| 확대 | Kubernetes 는 삭제를 요청한 객체가 `deletionTimestamp` 에서 설정 시간이 지나도 남아 있으면 `gracePeriodSeconds=0` 으로 다시 삭제. 일반 종료의 삭제에도 적용. bare-metal 은 node agent 가 stop timeout 후 kill |
| 연결 안 됨 | 다시 연결한 후 정리 |
| 자원 | 강제 종료는 DB 의 자원을 먼저 해제하므로 정리 전에 새 커널이 배치될 수 있음. Kubernetes 는 kube-scheduler 가 삭제 중인 Pod 의 자원을 계속 셈 |
| 매핑 row | 관측 history 를 위해 대상을 purge 할 때까지 남김 |
