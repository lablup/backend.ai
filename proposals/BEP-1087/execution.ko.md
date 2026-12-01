<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: lease(전역, 실행 환경별), 깨우기, reconciler 루프, 전이 함수
depends-on: []
-->

# BEP-1087: 실행 구조

## 설계

### lease 와 단일 실행

![lease 와 단일 실행](lease.ko.svg)

`leases` table 의 `term` 으로 lease 마다 worker 하나만 실행합니다. DB 만 사용하는 reconciler(스케줄링, quota, 삭제 수명)는 전역 lease 하나를 사용하고, 실행 환경(사이트, 등록 클러스터)을 호출하는 reconciler 는 환경마다 lease 를 두어 한 환경의 장애가 다른 환경의 reconcile 에 영향을 주지 않게 합니다. 획득은 만료된 row 의 `term` 을 올리는 조건부 update 한 번이고, 갱신하지 못하면 만료 전에 그 lease 의 reconciler 만 멈추며, 상태를 기록하는 트랜잭션은 자기 `term` 이 현재 값인지 조건에 포함합니다.

| 항목 | 규칙 |
|---|---|
| `leases` row | 이름, 보유자, `term`, 만료 시각 |
| lease 범위 | 전역은 DB 만 사용하는 reconciler, 환경별은 사이트와 등록 클러스터마다 그 환경을 호출하는 reconciler |
| 획득 | 만료된 row 에 대해 `term` 을 올리는 조건부 update |
| 갱신 실패 | 만료 전에 그 lease 의 reconciler 를 멈춤 |
| 기록 | 전이 함수의 조건에 `term` 일치를 포함 |
| 프로세스 | worker 프로세스는 Manager 네트워크 안에만 둠 |

### 깨우기

![깨우기](wakeup.ko.svg)

api 는 의도를 기록하는 트랜잭션 안에서 NOTIFY 를 보내고, worker 는 LISTEN 전용 직접 연결로 받습니다. NOTIFY 는 연결이 끊긴 사이에 유실되므로 주기적 확인이 안전망이며, 연결을 다시 맺은 후에는 전체 후보를 확인합니다.

| 항목 | 규칙 |
|---|---|
| NOTIFY 내용 | 엔티티 종류와 id |
| LISTEN | 연결 pool 과 분리한 직접 연결 |
| 주기적 확인 | 엔티티 종류마다 후보 조회 |

### reconciler 루프와 전이 함수

![reconciler 루프](reconcile-loop.ko.svg)

엔티티 종류마다 reconciler 가 `reconciled_seq` 가 `intent_seq` 보다 작은 row 를 찾아 하나씩 처리하며, 같은 row 는 한 번에 한 곳에서만 처리합니다. reconciler 는 runtime 호출 결과만 반환하고 재시도, 만료, 포기는 루프가 분류합니다(BEP-1030). 상태는 엔티티마다 선언한 허용 전이의 전이 함수로만 기록하고, 조건부 update 가 0행이면 다른 쪽이 먼저 변경한 것이므로 실패가 아닌 stale 로 처리합니다.

| 항목 | 규칙 |
|---|---|
| 후보 | `reconciled_seq < intent_seq` 인 row, 의도, 상태, 보고 column 은 BEP-1084 |
| row 단위 처리 | 후보 row 를 `FOR UPDATE SKIP LOCKED` 로 잡고 한 번에 하나만 처리 |
| 결과 분류 | 성공, 재시도, 만료, 포기 |
| 전이 함수 | 선언된 `(from, to)` 만 호출, `WHERE status = from` 조건부 update |
| 기록 | history 와 이벤트 row 를 같은 트랜잭션에서 기록 |

기각한 대안: 전이 조건 없는 update. 늦게 도착한 보고나 둘째 worker 의 기록이 최신 상태보다 우선 적용되는 것을 거부하지 못합니다.
