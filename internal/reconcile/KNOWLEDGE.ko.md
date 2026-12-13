# reconcile 계층의 계약

worker 의 루프는 store 와 runtime 구현을 알지 않고 이 패키지의 인터페이스만 호출한다. 엔티티마다 다른 것은 전이 표(`domain/worker.Transition`), store 의 `Machine`, 외부 작업을 시작하는 `Action` 셋뿐이다.

## 지금은 계약만 있고 아래 표의 구현은 아직 없다

| 인터페이스 | 구현하는 곳 |
|---|---|
| `LeaseStore`, `RetryStore` | `store/postgres/reconcile/lease`, `store/postgres/reconcile/retry` |
| `Listener` | `store/postgres/reconcile` 의 LISTEN 직접 연결 |
| 루프(`NewWorker`), `Machine` 의 `Reconciler`(`New`) | `reconcile` |
| `Machine` | `store/postgres/reconcile/<엔티티>` |

- `internal/reconcile` 에는 인터페이스와 타입만 있고 루프, store, `New`, `NewWorker` 는 없다.
- `reconcile` 은 `domain` 과 표준 라이브러리만 import 한다. store, runtime 구현, DB driver, `database/sql` 은 `depguard` 가 거부한다.
- `reconcile/<엔티티>` 끼리는 import 하지 않는다(`siblingimport`).

## Reconciler 의 결과는 Done, Stale, Retry 셋이다

이 절과 다음 두 절은 `internal/reconcile/doc.go` 의 계약을 한글로 옮긴 것이다. 인터페이스 정의는 `internal/reconcile/reconcile.go` 에 있다.

- `Done` 은 일이 끝났다는 결과다. `Stale` 은 조건부 update 가 0행이라는 결과이고 루프가 성공과 같게 처리한다. `Retry` 는 루프가 `Failure` 를 `RetryStore` 에 기록하고 간격을 늘려 다시 시도한다. 포기하지 않는다.
- `Reconcile` 이 돌려준 `error` 는 예상하지 못한 실패이고, 루프가 코드 없는 실패로 기록하고 다시 시도한다.
- `Candidates` 는 다음 시도 시각이 오지 않은 row 를 빼고 최대 limit 개를 돌려준다.

## lease, 깨우기, 재시도 기록은 lease term 으로 묶인다

| 항목 | 규칙 |
|---|---|
| lease | DB 만 사용하는 reconciler 는 lease `global` 로 실행한다. 실행 환경을 호출하는 reconciler 는 그 환경의 lease 로 실행한다(BEP-1087). 환경별 lease 는 runtime reconciler 와 함께 추가한다 |
| `Release` | row 를 삭제하지 않고 holder 와 term 이 같은 경우에만 `expires_at = now()` 로 만료시킨다. `leases` 의 row 는 삭제하지 않으므로 term 은 늘기만 한다 |
| `Renew` | term 이 그대로인 경우만 연장한다. `false` 는 lease 를 잃은 것이고 루프가 그 lease 의 reconciler 를 멈춘다 |
| 기록 | 상태를 기록하는 쓰기는 lease term 을 조건에 넣는다. lease 를 잃은 worker 의 쓰기는 아무 row 도 변경하지 않는다 |
| `RecordFailure` | 시도 횟수 증가, 다음 시도 시각, 실패 history row 를 한 트랜잭션에서 하고 lease term 을 조건으로 한다 |
| `Clear` | 성공한 대상의 기록을 삭제한다. lease term 이 조건이고 term 이 변경된 경우 아무것도 삭제하지 않는다 |
| `Listen` | pool 과 분리한 직접 연결로 알림을 받고, 다시 연결한 후 `Reconnected` 알림을 보낸다. 이 알림은 `Type` 이 비고 루프가 전체 후보를 확인한다 |

## Machine 이 붙은 Reconciler 는 네 단계로 한 대상을 처리한다

엔티티는 전이 표를 선언하고 store 에서 `Machine` 을 구현한다. `New` 가 `Machine` 으로 `Reconciler` 를 만든다. `Reconcile` 은 한 대상에 다음을 한다.

1. `Current` 를 읽는다. row 가 없거나 `Desired` 가 빈 값이면 `Done` 이다.
2. 맞는 전이(state 가 `From`, desired_state 가 `Desired`)가 있으면 `Apply` 한다. `Done` 이면 1 로 돌아가되 전이 수만큼까지만 반복한다. `Stale` 은 반환한다. `Retry` 는 현재 상태에 `Action` 이 있으면 3 으로 가고, 없으면 `Retry` 를 반환한다.
3. 현재 상태에 `Action` 이 있으면 `Start` 의 결과를 반환한다.
4. 그 밖에는 `Done` 이다.

| 역할 | 맡은 곳 |
|---|---|
| 전이 표 선언 | 엔티티(예: `domain/lifecycle.Transitions`) |
| `Apply` | store 의 `Machine`. 조건 확인과 효과, `state = From` 과 lease term 조건의 update(또는 삭제), history 를 한 트랜잭션에서 한다 |
| 후보 찾기, 이어서 처리 | 루프와 `Reconcile` 의 단계 |
| 외부 작업 시작 | `Action`. 시작만 하고 완료를 기다리지 않는다 |

- 재시도 시각은 루프가 정한다. 루프가 `Result.Failure` 를 기록하고 backoff 로 다음 시도를 예약한다. `Action` 은 `Retry` 를 돌려주어 다음 확인을 예약한다.
- `Apply` 의 조건 확인은 `Action` 이 있는 상태에서 나가는 전이에서 트랜잭션 안에 그 `Action` 의 작업이 끝났는지 확인하는 것을 포함한다. 끝나지 않았으면 `Retry` 를 반환한다.
- `Start` 는 확인할 때마다 다시 실행되므로 외부 작업은 멱등이어야 한다.
- `Transition.Removes` 인 전이는 row 를 삭제하고 history 의 `to_state` 는 `Desired` 이다. 이때 `To` 는 쓰지 않는다.
- `New` 는 같은 `(From, Desired)` 전이가 둘이거나 같은 상태의 `Action` 이 둘이면 에러를 돌려준다.
- `lifecycle.Transitions` 는 `begin_purge`(`deleted`, `purged` → `purging`)와 `purge`(`purging`, `purged` → row 삭제)를 선언한다.

## 붙은 엔티티

아직 없다. 엔티티가 붙으면 이 절에 표로 적는다.
