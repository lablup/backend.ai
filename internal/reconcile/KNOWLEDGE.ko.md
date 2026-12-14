# reconcile 계층의 구조와 계약

worker 의 Reconciler 는 lease 와 알림에 따라 실행되고, entity 마다 등록된 Machine 을 실행한다. Reconciler 는 store, runtime 구현, entity 를 알지 않는다.

계약은 `doc.go` 와 `reconcile.go` 에 있다. trigger 와 실패 기록의 구현은 BAI-2199, domain 의 Machine 과 store 는 BAI-2201 이 추가한다.

## 구조는 Reconciler, trigger, Machine 과 Step, Machine 의 store, 실패 기록이다

| 부분 | 하는 일 | 패키지 |
|---|---|---|
| Reconciler | entity 종류마다 그 종류의 lease 를 가진 서버에서만 등록된 Machine 을 실행한다. Step 마다 알림이나 주기에 따라 후보를 찾아 묶음으로 적용하고, 결과로 깨우기를 정한다 | `reconcile` |
| trigger | `LeaseStore`: 어느 worker 가 실행하는지 정한다. 알림 채널(`Deps.Notifications`): 언제 깨어나는지 알린다 | lease 계약은 `reconcile`, 구현은 `store/worker/lease`. 알림은 `store/worker/listen` 의 routine 이 보내고 worker app 이 띄운다 |
| Machine | entity 하나의 현재 상태 읽기와 전이(`Step`) 목록을 묶는다. Step 은 자기 전이의 후보 조회와 적용을 맡는다 | `worker/machines/<entity>` |
| Step | 전이 표의 전이 하나를 맡는다(`Transition()`). 같은 전이에 걸린 row 들로 store 동작을 한 번 실행하고, 반환된 사실로 row 마다 `Done`, `Stale`, `Retry`, `Wait` 를 정한다. 사실마다 실패 내용을 정해 store 동작에 전달한다 | `worker/machines/<entity>` 안에서 Step 마다 파일 하나 |
| Machine 의 store | 그 entity 의 후보 조회, 현재 상태 묶음 읽기, 전이마다 동작 하나. 동작 하나는 묶음의 row 잠금, 사전 조건, 효과, 성공과 실패의 전이 기록을 한 트랜잭션으로 실행하고 판단하지 않고 사실을 반환한다 | `store/worker/<entity>` |
| 실패 기록 | 커밋하지 못한 Step(error, panic)의 row 들을 전이 기록의 실패 row 로 한 번에 남긴다 | 계약 `FailureStore` 는 `reconcile`, 구현은 `store/worker/history`(패키지 `workerhistory`) |

- 조립(`worker/app`)이 trigger 와 `FailureStore` 구현을 Reconciler 에 넣고, entity 마다 store 로 Machine 을 만들어 `reconcile.Register` 로 등록한다. `state` 와 `desired_state` 를 가진 표마다 Machine 이 등록되었는지 `worker/app` 의 DB 테스트가 검사한다.
- Machine 과 Step 은 trigger 와 lease 를 알지 않는다.
- store 동작이 반환하는 사실 타입은 `domain` 에 둔다(삭제 수명은 `domain/lifecycle`). store 가 Machine 패키지를 import 하지 않기 위해서다.
- `reconcile` 은 `domain/entity`, `domain/worker`, 표준 라이브러리, `routine` 만 import 한다. 그 밖의 `internal` 패키지, DB driver, `database/sql` 은 `depguard` 가 거부한다.
- `worker/machines/<entity>`(패키지 이름은 `<entity>machine`)는 `reconcile` 과 `domain` 만 import 한다. 필요한 store 동작은 자기 패키지의 interface 로 정의하고 `store/worker/<entity>` 가 구현한다.
- `worker/machines/<entity>` 끼리, `store/worker/<entity>` 끼리는 import 하지 않는다(`siblingimport`). `store/worker` 의 `lease`, `listen`, `history` 는 entity 가 아니라 공용 패키지다.

| 값 | 패키지 |
|---|---|
| Reconciler 와 store 가 주고받는 값: `Lease`(name, holder, term), `Notification`, `Failure`, `FailureRecord` | `domain/worker`. store 는 `reconcile` 을 import 하지 않는다 |
| store 동작이 반환하는 사실: 바뀜 / 다른 쪽이 먼저 변경함 / 하위가 남음 등 | `domain/lifecycle`, `domain/<entity>` |
| entity 가 선언하는 값: `Row`, `Transition` | `domain/worker`. `domain/lifecycle` 이 전이 표를 이 타입으로 선언한다. `RetryRecord` 는 삭제한다 |

## Step 의 결과는 Done, Stale, Retry, Wait 넷이다

- `Done` 은 전이 하나가 끝났다는 결과다.
- `Stale` 은 store 동작이 `state = From` 인 row 를 잠그지 못했다는 결과다. 다른 쪽이 먼저 변경한 것이고, Reconciler 는 성공과 같게 처리한다.
- `Retry` 는 아직 전이할 수 없다는 결과다. store 동작이 그 row 의 실패 row 를 전이와 같은 트랜잭션에서 이미 썼다. 실패 내용(phase, code, message)은 Step 이 사실마다 정해 store 동작에 전달한 값이다.
- `Wait` 는 다른 일(대상의 하위 등)을 기다린다는 결과다. store 동작은 아무것도 쓰지 않았고, 대상은 Backoff 없이 다음 깨우기나 주기 확인에서 다시 시도한다. 기다리는 대상이 조회 한도를 채우지 않도록, `Wait` 를 반환할 수 있는 Step 의 `Candidates` 는 기다리는 조건이 남은 대상을 뺀다. `Wait` 는 조회와 적용 사이에 조건이 바뀐 경우에 쓴다.
- Step 의 `error` 와 panic 은 store 동작이 커밋하지 못한 실패다. row 가 둘 이상이면 Reconciler 는 묶음을 반으로 나눠 다시 적용한다. 계속 실패하는 row 하나 때문에 나머지 row 가 전이하지 못하는 일을 피하기 위해서다. row 하나로도 실패하면 그 row 의 code 없는 실패를 `FailureStore` 로 별도 트랜잭션에서 기록한다.
- 결과 개수가 row 수와 다르거나 알 수 없는 결과는 Step 의 버그다. store 동작은 커밋했을 수 있다. Reconciler 는 그 묶음의 row 마다 code 없는 실패를 기록한다.
- 실패 row 의 `from_state` 는 시도할 때의 state 이고(지금 state 가 아닐 수 있다), `to_state` 는 그 전이의 다음 state 다(row 를 삭제하는 전이는 `Desired`). 실패 기록은 state 를 변경하지 않는다.
- Step 의 `Candidates` 와 Machine 의 `Current` 의 error 와 panic 은 실패 row 로 남기지 않고 로그만 남긴다. 다음 scan 에서 다시 시도한다.
- 같은 실패가 반복되면 마지막 실패 row 의 `attempts` 를 올리고 `updated_at` 을 갱신한다. 별도 재시도 table 은 없다.
- 다시 시도하는 간격은 Reconciler 의 `Options.Backoff`(`Base`, `Max`)가 정한다. Reconciler 는 이 값을 Step 의 `Candidates` 에 전달하고, store 는 마지막 실패 row 의 `from_state` 가 그 Step 의 `From` 과 같을 때만 `updated_at` 과 `attempts` 로 계산한 시각이 지나지 않은 대상을 뺀다. state 가 바뀐 뒤의 오래된 실패 row 는 간격에 쓰지 않는다.
- `Candidates` 는 그 Step 의 `From` 과 `Desired` 인 대상 중 그렇게 뺀 나머지에서 최대 limit 개를 반환한다.

## lease 는 실행할 서버를 정하고, 정확성은 조건부 쓰기가 맡는다

| 항목 | 규칙 |
|---|---|
| lease | DB 만 사용하는 Machine 은 entity 종류 이름의 lease(`domain` 등)로 실행한다. 종류마다 lease 가 있어 종류별로 여러 서버에 나뉜다. 실행 환경을 호출하는 Machine 은 그 환경의 lease 로 실행한다(BEP-1087). 환경별 lease 는 runtime Machine 과 함께 추가한다 |
| 분배 | 서버는 가진 lease 와 획득 중인 lease 수만큼 `Config.AcquireDelay` 를 기다린 후 `TryAcquire` 를 보낸다. 같은 때 시도하면 가진 lease 가 적은 서버가 먼저 획득하기 쉽다. 잡힌 lease 는 만료되거나 놓을 때만 옮겨 가므로, 시차를 두고 뜬 서버 사이에는 그 전까지 나뉘지 않는다 |
| 실행 | 모든 서버가 lease 를 확인한다. 확인은 시작할 때 한 번, 그 뒤 확인이 끝날 때마다 TTL 의 1/3 후에 한다. 가지지 않았으면 `TryAcquire` 를, 가졌으면 `Renew` 를 한다. 종류의 lease 를 가진 서버에서만 그 종류의 Machine 을 실행하고, Machine 은 lease 를 받지 않는다 |
| `TryAcquire` | `false` 는 다른 서버가 가진 것이고 다음 확인에서 다시 시도한다. TTL 의 1/3 을 기한으로 한다 |
| `Renew` | term 이 그대로인 경우만 연장한다. `false` 는 lease 를 잃은 것이고 Machine 을 멈춘다. error 는 만료 시각까지 lease 를 유지한다. 만료 시각은 마지막으로 성공한 `TryAcquire` 나 `Renew` 를 보낸 시각에 TTL 을 더한 값이다. `Renew` 는 만료 시각을 기한으로 보내고, 만료된 lease 는 `Renew` 없이 놓는다 |
| `Release` | row 를 삭제하지 않고 holder 와 term 이 같은 경우에만 `expires_at = now()` 로 만료시킨다. `leases` 의 row 는 삭제하지 않으므로 term 은 늘기만 한다. 서버를 종료할 때 Machine 을 멈춘 후 호출하고, TTL 의 1/3 을 기한으로 한다. 잃은 lease 는 놓지 않는다 |
| 정확성 | lease 는 같은 일을 여러 서버가 겹쳐 하지 않게 한다. 쓰기의 정확성은 보장하지 않는다. lease 를 잃은 서버의 Machine 은 만료 시각이 지나 멈출 때까지 남을 수 있고, 그 쓰기가 늦게 커밋될 수 있다. store 동작은 `state = From` 인 row 를 잠그고 조건을 확인해 한 전이를 한 번만 적용한다. 늦게 쓰인 실패 row 는 대상을 늦추지 않는다. Backoff 는 `from_state` 가 지금 state 와 같은 마지막 실패 row 만 쓰기 때문이다. term 확인(펜싱)은 하지 않는다. `leases` table 은 `store/worker/lease` 만 읽고 쓴다 |
| 다시 시작 | Machine 의 코드(`Current`, Step 의 `Candidates`, `Apply`)와 `RecordFailures` 의 panic 은 그 자리에서 recover 한다. 그 밖에서 Machine 의 routine 이 반환하거나 panic 하면 바로 정리하고, 다음 확인에서 같은 lease 로 다시 시작한다. 확인 중 panic 은 로그를 남기고 다음 확인을 이어 한다. 서버를 종료하기 전에는 끝나지 않는다 |
| 알림 | `store/worker/listen` 의 routine 이 pool 과 분리한 직접 연결로 알림을 받아 `Deps.Notifications` 채널로 보낸다. worker app 이 자기 group 에서 띄우고, lease 와 무관하게 늘 돈다. 들을 때마다(처음 포함) `Connected` 알림을 보내고 Reconciler 는 모든 Step 의 scan 을 깨운다. 듣지 못한 동안의 알림은 사라지기 때문이다. 채널이 닫히면 Reconciler 는 주기 확인으로만 scan 한다 |

## Reconciler 는 Step 마다 따로 후보를 찾아 묶음으로 적용한다

Step 마다 scan 이 그 Step 의 후보를 찾아 크기 차이가 1 이하인 묶음으로 그 Step 의 work routine 수만큼 나눠 전달하고, work routine 은 받은 묶음을 처리한다. 상태마다 조회 한도와 routine 이 따로 있어 상태끼리 서로 기다리지 않는다.

1. `Current` 로 묶음의 row 를 한 번에 읽는다. row 가 없거나 `Desired` 가 빈 값인 대상은 빠진다.
2. state 가 그 Step 의 `From`, desired_state 가 `Desired` 인 row 에 `Apply` 를 한 번 실행한다. scan 이후 옮겨졌거나 요청이 바뀐 row 는 빠지고, 맞는 Step 의 scan 이 찾는다. `Apply` 가 커밋하지 못하면 묶음을 반으로 나눠 다시 실행한다.
3. `Done` 인 row 가 있으면 그 종류의 모든 Step 의 scan 을 깨워 다음 Step 을 poll 을 기다리지 않고 적용한다. `Stale` 이면 row 를 옮긴 쪽이 알림을 보내므로 깨우지 않는다. `Retry` 면 Backoff 후, `Wait` 면 다음 깨우기나 주기 확인에서 다시 시도한다.

- Step 마다 scan routine 하나와 `Options.Workers` 개의 work routine 이 있다. scan 은 시작할 때 후보를 찾고, 그 뒤에는 깨우기(그 종류의 알림, `Connected` 알림, 처리 결과)나 `Options.PollInterval` 을 기다린 후 `Options.ScanGap` 을 더 기다려 찾는다. 기다리는 동안 들어온 깨우기는 하나로 합친다.
- 한 대상은 한 Step 의 두 work routine 이 동시에 처리하지 않는다. 처리 중에 scan 이 그 대상을 찾으면 처리가 끝난 후 그 Step 의 scan 을 다시 깨운다.

| 역할 | 맡은 곳 |
|---|---|
| 전이 표 선언 | entity(예: `domain/lifecycle.Transitions`) |
| Step 마다 후보 조회와 묶음 나누기, 커밋하지 못한 Step 의 실패 기록 | Reconciler |
| 결과 판단, 사실마다의 실패 내용 | Step (`worker/machines/<entity>`) |
| `state = From` 인 row 묶음 잠금, 사전 조건(하위 row 확인 등), 효과(update 또는 삭제), 성공과 실패의 전이 기록(`history.Writer.Record` 한 번) | Machine 의 store (`store/worker/<entity>`). 한 트랜잭션 |

- 사전 조건 확인과 효과는 같은 트랜잭션에 둔다. 따로 조회한 뒤 다른 트랜잭션으로 실행하면 그 사이에 하위 row 가 생길 수 있다.
- `Transition.Removes` 인 전이는 row 를 삭제하고 전이 기록의 `to_state` 는 `Desired` 이다. 이때 `To` 는 사용하지 않는다.
- `NewWorker` 는 `Deps` 의 값이 하나라도 없으면 에러를 반환한다. `Register` 는 `Run` 전에 호출하고 `Run` 과 동시에 호출하지 않는다. `Run` 을 시작한 후이거나, `Options` 가 범위를 벗어나거나, 같은 `(From, Desired)` Step 이 둘이거나, 같은 entity 종류가 두 번 등록되면 에러를 반환한다.
- `Options.Validate` 는 `Register` 와 같은 범위 검사를 하고, 조립이 설정을 검사할 때 사용한다. `Worker.Types` 는 등록된 entity 종류를 등록 순서대로 반환한다.
- `lifecycle.Transitions` 는 `begin_purge`(`deleted`, `purged` → `purging`)와 `purge`(`purging`, `purged` → row 삭제)를 선언한다.

## 붙은 entity

| entity | Machine | store | 전이 표 |
|---|---|---|---|
| domain | `worker/machines/domain` (Step: `begin_purge`, `purge`) | `store/worker/domain` (`BeginPurge`, `Purge`) | `lifecycle.Transitions`. `PurgeCandidates` 는 하위 project, 사용자, vfolder, network 가 남은 domain 을 빼고, 조회 후 하위가 생겨 `Purge` 가 하위가 남았다고 반환하면 `purge` Step 이 `Wait` |
