# reconcile 계층의 구조와 계약

worker 의 Reconciler 는 lease 와 알림에 따라 실행되고, entity 마다 등록된 Machine 을 실행한다. Reconciler 는 store, runtime 구현, entity 를 알지 않는다.

이 문서는 BAI-2199, BAI-2200, BAI-2201 이 구현하는 구조다. 그 변경 전까지 `doc.go` 와 `reconcile.go` 는 이전 계약(`RetryStore`, store 의 `Machine.Apply`)이고, BAI-2200 이 `doc.go` 를 이 계약으로 변경한다. 아래의 depguard, `siblingimport` 규칙 중 지금 설정에 없는 것은 BAI-2199, BAI-2200 이 추가한다.

## 구조는 Reconciler, trigger, Machine 과 Step, Machine 의 store, 실패 기록이다

| 부분 | 하는 일 | 패키지 |
|---|---|---|
| Reconciler | lease 를 가진 동안 알림이나 주기마다 깨어나 등록된 Machine 을 실행한다. 결과로 다음 시도를 정한다 | `reconcile` |
| trigger | `LeaseStore`: 어느 worker 가 실행하는지 정한다. `Listener`: 언제 깨어나는지 알린다 | 계약은 `reconcile`, 구현은 `store/worker/lease`, `store/worker/listen` |
| Machine | entity 하나의 후보 조회, 현재 상태 읽기, 전이(`Step`) 목록을 묶는다 | `worker/machines/<entity>` |
| Step | 전이 표의 전이 하나를 맡는다(`Transition()`). store 동작을 실행해 반환된 사실로 `Done`, `Stale`, `Retry` 와 실패 내용을 정한다 | `worker/machines/<entity>` 안에서 Step 마다 파일 하나 |
| Machine 의 store | 그 entity 의 후보 조회, 현재 상태 읽기, 전이마다 동작 하나. 동작 하나는 term 확인, row 잠금, 사전 조건, 효과, 전이 기록을 한 트랜잭션으로 실행하고 판단하지 않고 사실을 반환한다 | `store/worker/<entity>` |
| 실패 기록 | `Retry` 와 `Reconcile` 의 error 를 전이 기록의 실패 row 로 남긴다 | 계약 `FailureStore` 는 `reconcile`, 구현은 `store/worker/history`(패키지 `workerhistory`) |

- 조립(`worker/app`)이 trigger 와 `FailureStore` 구현을 Reconciler 에 넣고, entity 마다 store 로 Machine 을 만들어 `reconcile.Register` 로 등록한다.
- Machine 과 Step 은 trigger 를 알지 않는다. Step 은 받은 `Lease`(name, term)를 store 동작에 전달하기만 한다.
- store 동작이 반환하는 사실 타입은 `domain` 에 둔다(삭제 수명은 `domain/lifecycle`). store 가 Machine 패키지를 import 하지 않기 위해서다.
- `reconcile` 은 `domain/entity`, `domain/worker`, 표준 라이브러리, `routine` 만 import 한다. store, runtime 구현, DB driver, `database/sql` 은 `depguard` 가 거부한다.
- `worker/machines/<entity>`(패키지 이름은 `<entity>machine`)는 `reconcile` 과 `domain` 만 import 한다. 필요한 store 동작은 자기 패키지의 interface 로 정의하고 `store/worker/<entity>` 가 구현한다.
- `worker/machines/<entity>` 끼리, `store/worker/<entity>` 끼리는 import 하지 않는다(`siblingimport`). `store/worker` 의 `lease`, `listen`, `history` 는 entity 가 아니라 공용 패키지이고, entity store 가 `lease`, `history` 를 import 할 수 있다.

| 값 | 패키지 |
|---|---|
| Reconciler 와 store 가 주고받는 값: `Lease`(name, term), `Notification`, `Failure` | `domain/worker`. store 는 `reconcile` 을 import 하지 않는다 |
| store 동작이 반환하는 사실: 바뀜 / 다른 쪽이 먼저 변경함 / 하위가 남음 등 | `domain/lifecycle`, `domain/<entity>` |
| entity 가 선언하는 값: `Row`, `Transition` | `domain/worker`. `domain/lifecycle` 이 전이 표를 이 타입으로 선언한다. `RetryRecord` 는 삭제한다 |

## Step 의 결과는 Done, Stale, Retry 셋이다

- `Done` 은 전이 하나가 끝났다는 결과다.
- `Stale` 은 store 동작이 `state = From` 인 row 를 잠그지 못했거나 lease term 확인에 실패했다는 결과다. 다른 쪽이 먼저 변경했거나 lease 를 잃은 것이고, Reconciler 는 성공과 같게 처리한다. lease 를 잃은 경우 Reconciler 는 다음 `Renew` 에서 그 lease 의 Machine 을 멈춘다.
- `Retry` 는 아직 전이할 수 없다는 결과다. Step 이 실패 내용(phase, code, message)을 함께 반환한다.
- `Reconcile` 이 반환한 `error` 는 예상하지 못한 실패다.
- Reconciler 는 `Retry` 와 error 를 `FailureStore` 로 별도 트랜잭션에서 기록하고 다시 시도한다. `Retry` 뒤에 `Action` 을 시작하는 경우에도 실패를 기록한다. 이 기록은 state 를 변경하지 않고 lease term 을 조건으로 한다. 실패 row 에는 그때의 state(`from_state`)를 남긴다.
- 같은 실패가 반복되면 마지막 실패 row 의 `attempts` 를 올리고 `updated_at` 을 갱신한다. 별도 재시도 table 은 없다.
- 다시 시도하는 간격은 Reconciler 의 `Options`(`BackoffBase`, `BackoffMax`)가 정한다. Reconciler 는 이 값을 `Candidates` 에 전달하고, store 는 마지막 실패 row 의 `from_state` 가 지금 state 와 같을 때만 `updated_at` 과 `attempts` 로 계산한 시각이 지나지 않은 대상을 뺀다. state 가 바뀐 뒤의 오래된 실패 row 는 간격에 쓰지 않는다.
- `Candidates` 는 그렇게 뺀 나머지에서 최대 limit 개를 반환한다.

## lease 와 깨우기는 lease term 으로 묶인다

| 항목 | 규칙 |
|---|---|
| lease | DB 만 사용하는 Machine 은 lease `global` 로 실행한다. 실행 환경을 호출하는 Machine 은 그 환경의 lease 로 실행한다(BEP-1087). 환경별 lease 는 runtime Machine 과 함께 추가한다 |
| `Release` | row 를 삭제하지 않고 holder 와 term 이 같은 경우에만 `expires_at = now()` 로 만료시킨다. `leases` 의 row 는 삭제하지 않으므로 term 은 늘기만 한다 |
| `Renew` | term 이 그대로인 경우만 연장한다. `false` 는 lease 를 잃은 것이고 Reconciler 가 그 lease 의 Machine 을 멈춘다 |
| 펜싱 | Machine 의 store 와 `FailureStore` 는 쓰기 트랜잭션 안에서 `lease.CheckTerm(tx, Lease)` 를 먼저 호출한다. lease name 과 term 이 같은 `leases` row 를 커밋까지 `FOR SHARE` 로 잠그므로, 그 사이에 다른 worker 가 lease 를 인수하지 못한다. row 가 없으면 false 이고 그 동작은 아무것도 쓰지 않고 `Stale` 에 해당하는 사실을 반환한다. `leases` table 은 `store/worker/lease` 만 읽고 쓴다 |
| `Listen` | pool 과 분리한 직접 연결로 알림을 받고, 다시 연결한 후 `Reconnected` 알림을 보낸다. 이 알림은 `Type` 이 비고 Reconciler 가 전체 후보를 확인한다 |

## Reconciler 는 한 대상을 네 단계로 처리한다

1. `Current` 를 읽는다. row 가 없거나 `Desired` 가 빈 값이면 `Done` 이다.
2. 맞는 Step(state 가 `From`, desired_state 가 `Desired`)이 있으면 그 Step 의 `Apply` 를 실행한다. `Done` 이면 1 부터 다시 하되 전이 수만큼까지만 반복한다. `Stale` 은 반환한다. `Retry` 는 현재 상태에 `Action` 이 있으면 3 으로 가고, 없으면 `Retry` 를 반환한다.
3. 현재 상태에 `Action` 이 있으면 `Start` 의 결과를 반환한다.
4. 그 밖에는 `Done` 이다.

| 역할 | 맡은 곳 |
|---|---|
| 전이 표 선언 | entity(예: `domain/lifecycle.Transitions`) |
| Step 고르기, 반복, 실패 기록 | Reconciler |
| 결과 판단, 실패 내용 | Step (`worker/machines/<entity>`) |
| term 확인, `state = From` 인 row 잠금, 사전 조건(하위 row 확인 등), 효과(update 또는 삭제), 성공 전이 기록 | Machine 의 store (`store/worker/<entity>`). 한 트랜잭션 |
| 외부 작업 시작 | `Action`. 시작만 하고 완료를 기다리지 않는다 |

- 사전 조건 확인과 효과는 같은 트랜잭션에 둔다. 따로 조회한 뒤 다른 트랜잭션으로 실행하면 그 사이에 하위 row 가 생길 수 있다.
- `Action` 이 있는 상태에서 나가는 전이는 트랜잭션 안에서 그 `Action` 의 작업이 끝났는지 확인한다. 끝나지 않았으면 `Retry` 다.
- `Start` 는 확인할 때마다 다시 실행되므로 외부 작업은 멱등이어야 한다.
- `Transition.Removes` 인 전이는 row 를 삭제하고 전이 기록의 `to_state` 는 `Desired` 이다. 이때 `To` 는 사용하지 않는다.
- `Register` 는 같은 `(From, Desired)` Step 이 둘이거나, 같은 상태의 `Action` 이 둘이거나, 같은 entity 종류가 두 번 등록되면 에러를 반환한다.
- `lifecycle.Transitions` 는 `begin_purge`(`deleted`, `purged` → `purging`)와 `purge`(`purging`, `purged` → row 삭제)를 선언한다.

## 붙은 entity

| entity | Machine | store | 전이 표 |
|---|---|---|---|
| domain | `worker/machines/domain` (Step: `begin_purge`, `purge`) | `store/worker/domain` (`BeginPurge`, `Purge`) | `lifecycle.Transitions`. `Purge` 가 하위 project, user 가 남았다고 반환하면 `purge` Step 이 `Retry` |
