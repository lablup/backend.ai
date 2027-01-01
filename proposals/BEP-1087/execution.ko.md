<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: lease(엔티티 종류별, 실행 환경별), 깨우기, reconciler 루프, 전이 함수
depends-on: []
-->

# BEP-1087: 실행 구조

## 설계

### lease 와 단일 실행

![lease 와 단일 실행](lease.ko.svg)

`leases` table 의 row 로 lease 마다 worker 하나만 실행합니다. DB 만 사용하는 reconciler(스케줄링, quota, 삭제 수명)는 엔티티 종류마다 lease 를 두어 종류별로 여러 worker 에 나뉘게 하고, 실행 환경(사이트, 등록 클러스터)을 호출하는 reconciler 는 환경마다 lease 를 두어 한 환경의 장애가 다른 환경의 reconcile 에 영향을 주지 않게 합니다. 획득은 만료된 row 의 `term` 을 올리는 조건부 update 한 번이고, 갱신하지 못한 채 만료되면 그 lease 의 reconciler 만 멈춥니다.

| 항목 | 규칙 |
|---|---|
| `leases` row | 이름, 보유자, `term`, 만료 시각 |
| lease 범위 | 엔티티 종류별은 DB 만 사용하는 reconciler, 환경별은 사이트와 등록 클러스터마다 그 환경을 호출하는 reconciler |
| 분배 | 비어 있는 lease 는 가진 lease 와 획득 중인 lease 수에 비례해 늦게 획득을 시도. 같은 때 시도하면 가진 lease 가 적은 worker 가 먼저 획득하기 쉬움. 잡힌 lease 는 만료나 반납 때만 옮겨감 |
| 획득 | 만료된 row 에 대해 `term` 을 올리는 조건부 update |
| 갱신 실패 | 갱신하지 못한 채 만료되면 그 lease 의 reconciler 를 멈춤 |
| 기록 | 전이의 조건에 `term` 을 넣지 않음(펜싱 없음). 전이는 `state = from` 조건의 row 잠금으로 한 번만 적용. `term` 은 갱신과 반납의 조건 |
| 프로세스 | worker 프로세스는 Manager 네트워크 안에만 둠 |

### 깨우기

![깨우기](wakeup.ko.svg)

api 는 쓰기 트랜잭션을 커밋한 후 별도 트랜잭션으로 NOTIFY 를 보내고, worker 는 LISTEN 전용 직접 연결로 받아 후보를 바로 조회합니다. 커밋과 NOTIFY 사이의 종료나 끊긴 연결로 신호가 유실되므로 주기적 확인이 안전망이며, 연결을 다시 맺은 후에는 전체 후보를 확인합니다. worker 의 모든 쿼리와 LISTEN 은 primary 에 연결합니다(BEP-1094).

| 항목 | 규칙 |
|---|---|
| NOTIFY 내용 | 엔티티 종류만. api 서버마다 종류별로 50ms 안의 신호를 하나로 합침 |
| LISTEN | 연결 pool 과 분리한 직접 연결 |
| 주기적 확인 | 엔티티 종류마다 5초에 한 번 후보 조회 |

기각한 대안: 쓰기 트랜잭션 안의 NOTIFY. 커밋이 직렬화되어 동시 64 쓰기의 처리량이 20,865 tps 에서 1,206 tps 로 낮아지고, 커밋 후 초당 200회는 19,303 tps 입니다(PostgreSQL 16.3, LISTEN 연결 없음).

### reconciler 루프와 전이 함수

![reconciler 루프](reconcile-loop.ko.svg)

![session 종료의 흐름](terminate-flow.ko.svg)

![reconcile 계약의 역할 분담](reconcile-contract.ko.svg)

worker 는 전이, 트리거, 관측 세 단계를 반복합니다. 전이는 DB 에 있는 값(관측, 요청, worker 의 결정, 시간)으로만 판단해 먼저 커밋하고, 외부 호출은 커밋한 후 작업을 시작시킬 뿐 완료를 기다리지 않으며 그 응답으로 전이하지 않습니다. 상태마다 할 일은 하나이고, `running` → `terminating` 은 전이만 하고 커널 삭제는 `terminating` 에서 요청합니다.

| 단계 | 규칙 |
|---|---|
| 후보 | 전이마다 따로 조회하고 처리해 상태끼리 서로 기다리지 않음. 매번 현재 값으로 전이 조건을 다시 판단: 요청과 상태의 차이, 상태와 관측의 차이, 시간(timeout, 종료 유예, 다음 시도 시각). 전이마다 조건과 index 를 선언하고 전이별로 최대 100개를 조회. 시작 상태와 요청 상태가 같은 전이를 여러 개 선언할 수 있고 `phase` 로 구분. 여러 조건에 맞으면 강제 종료, 사용자의 요청, 커널 종료, 실패, 시간 초과, 정상 진행의 순서로 하나만 적용. 뒤의 전이는 앞의 조건에 맞는 row 를 조회에서 제외하므로, 앞의 전이가 재시도를 기다리는 동안 실행되지 않음. kernel, replica group, replica 는 시작 상태와 조건만으로 선언 |
| 전이 | 엔티티가 전이 표를 선언하고 store 가 전이 하나를 한 트랜잭션에서 적용: `WHERE state = from` 과 전이의 조건(앞의 조건에 맞는 row 제외 포함)을 다시 확인하는 묶음 update(또는 삭제)와 바뀐 row 의 history. 선언된 전이만 허용. 바뀌지 않은 row 는 stale 로 보고 다시 읽음 |
| 트리거 | 맞는 전이가 없는 상태의 동작이 커밋한 후 병렬로 요청하고 접수 여부만 확인. 실행 환경마다 동시 호출 수를 제한 |
| 트리거 실패 | `state` 를 유지하고 다음 시도 시각에 다시 요청. 포기할 오류는 저장하고 다음 전이가 읽음 |
| 재시도 기록 | 전이 기록의 실패 row 의 `attempts`(BEP-1095). 다음 시도 시각은 현재 상태에 들어온 후의 같은 `phase` 실패로만 계산해, 전이마다 재시도 간격이 따로 늘어남. 처음 설계한 `reconcile_retries` table 은 사용하지 않음(`internal/reconcile/KNOWLEDGE.md`) |
| 관측 | gateway 의 보고를 api 가 관측 table 에 기록(runtime, BEP-1089) |
| 이어서 처리 | 전이를 커밋한 worker 는 주기적 확인을 기다리지 않고 바로 다음 단계를 처리 |

| 일괄 처리 | 규칙 |
|---|---|
| lock | `FOR UPDATE SKIP LOCKED` 로 잡고 전이 트랜잭션에서만 유지. 같은 row 는 동시에 한 곳에서만 처리 |
| 묶음 update 의 실패 | 나눠서 다시 시도해 문제 있는 row 만 남김 |
| 커널이 여럿인 session | 커널의 관측 값을 session 단위로 집계한 후 전이 |
| 자원 할당 | 커널이 사라진 것을 관측한 후 해제 |
| Kubernetes 의 삭제 | session 마다 label 로 `deletecollection` 을 호출. batch session 은 Job 을 삭제. 남은 Pod 는 관측으로 확인 |
| Kubernetes 의 생성 | 객체 하나씩. 작은 묶음에서 시작해 성공하면 늘리고 실패하면 나머지를 미룸 |
| 크기 | 묶음 크기와 동시 호출 수는 `Options` 값 |

기각한 대안: 시작 상태마다 전이 하나를 두고 코드에서 도착 상태를 고르는 방식. 실행 중인 session 을 바뀌지 않아도 매번 모두 조회합니다.

기각한 대안: 변경 순서 번호(`intent_seq`, `reconciled_seq`)와 별도의 진행 table. 부분 index 로 차이를 직접 찾는 비용이 더 작고(PostgreSQL 16.3, 100만 row 에서 0.3ms 이하), 조건을 매번 다시 판단하므로 순서 번호가 필요 없습니다. 전이 조건 없는 update 도 기각합니다. 늦게 도착한 보고나 둘째 worker 의 기록이 최신 상태보다 우선 적용되는 것을 거부하지 못합니다.

### 실행 상태의 전이

![session 의 상태 전이](state-session.ko.svg)

![deployment 의 상태 전이](state-deployment.ko.svg)

종료를 요청하면 api 는 `desired_state` 만 `terminated` 로 쓰고(update 조건에 `state` 포함), worker 가 `terminating` 을 거쳐 `terminated` 로 전이합니다. 이미 같은 값인 요청은 성공, 허용하지 않는 요청은 409 이고, 실패한 session 과 replica 는 `error` 상태 없이 `terminated` 와 결과 `failure` 로 구분합니다. 세부 단계는 저장하지 않고 worker 가 아래 값에서 계산하며, 다시 실행해도 결과가 같습니다.

| 요청, 사건 | `desired_state` | `state` |
|---|---|---|
| session 생성 | `running` | `pending` → … → `running` |
| session stop | `stopped` | `pending`, `reserved` 는 바로 `stopped`, 그 밖은 `stopping` → `stopped` |
| session start | `running` | `stopped` → `pending`. `stopping` 이면 정리한 후 `pending` |
| session 종료 | `terminated` | `pending`, `reserved` 는 `cancelled`, `stopped` 는 `terminated`, 그 밖은 `terminating` → `terminated` |
| session 의 선점 후 재실행 | 그대로 | `stopping` → `pending` |
| 선점 종료, idle 만료, 커널 종료 | 그대로 | `terminating` → `terminated` |
| deployment 생성, 종료, 리비전 활성화 | `ready`, `terminated`. 활성화는 목표 리비전만 변경 | `pending` → `deploying` → `ready`, 실패하면 `rolling_back` → `ready`. 종료는 `terminating` → `terminated`. replica 수 변경은 replica group 이 처리 |

| 항목 | 규칙 |
|---|---|
| `terminating`, `stopping` | 되돌릴 수 없는 정리를 시작했음을 뜻함. `terminating` 은 끝까지 진행하고 start, stop 을 거부. `stopping` 은 정리한 후 `desired_state` 에 따라 `stopped` 나 `pending` 으로, 종료 요청이 오면 `terminating` 으로 전이 |
| 다시 실행 | stop 후 start, 선점 후 재실행, 실패 후 재시도 모두 이전 커널을 `terminated` 로 끝내고 새 커널 row 와 id 로 만듦. session id 는 유지. 이전 실행의 보고가 새 커널에 섞이지 않음 |
| 강제 종료 | `force_requested_at` 을 함께 씀. worker 가 외부 호출 없이 session 과 커널을 `terminated` 로 끝내고 자원을 해제. 실행 환경의 정리는 남은 객체 정리가 맡음(runtime) |
| session | stop, start 는 끝나지 않은 interactive session 이 대상이고 구현은 후속. `reserved` 는 자원을 예약하고 선점이 끝나기를 기다리며 끝낼 때 같은 트랜잭션에서 해제. Kubernetes 는 `preparing` 을 생략하고 image 는 kubelet 이 받음 |
| deployment, replica group, replica | deployment 는 배포, replica group 은 scaling 을 담당. 종료를 요청한 deployment 는 활성화와 replica 수 변경을 거부. replica 의 health 는 `health_check` 외부 객체의 관측 상태(`observed_state`)이고 worker 는 이를 보고 전이와 `traffic` 을 정함. `traffic` 은 목표 값 |
| 세부 단계 | session 준비: 모든 커널이 `prepared`. replica 준비: session 의 `state`, `runtime_objects` 에 기록된 접속 대상, health. replica 종료: traffic 목표 값, `state_changed_at` 부터의 종료 유예. 배포: 목표 replica group 의 `state`, traffic 비율, primary group. scaling: 목표 replica 수와 실제 수의 차이. replica 를 session 으로 다루는 규칙은 [BEP-1110](../BEP-1110-v2-runtime-interface.ko.md) 이 대체 |
| timeout | 그 단계를 시작한 엔티티의 `state_changed_at`. history 로 판정하지 않음 |

기각한 대안: `desired_state` 만 변경하고 종료 중인지 계산해 보여 주는 방식. 시스템이 시작한 종료는 `desired_state` 가 `running` 이어서 구분하지 못하고, 정리 중에 사라진 커널을 비정상 종료로 오인합니다.
