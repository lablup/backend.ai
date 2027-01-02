# reconcile 계층의 구조와 계약

> 층 구조도: [entry](../../docs/architecture/code/entry.ko.svg)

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

## Step 의 결과는 Done, Stale, Retry, Wait 넷이고 Action 의 결과는 Done, Applied, Stale, Retry, Wait 다

- `Done` 은 전이 하나가 끝났다는 결과다.
- `Stale` 은 store 동작이 `state = From` 이고 전이의 조건에 맞고 같은 `(From, Desired)` 의 앞 Step 조건에 맞지 않는 row 를 찾지 못했다는 결과다. 다른 쪽이 먼저 변경했거나 조회 후 앞 조건에 맞게 된 것이고, Reconciler 는 성공과 같게 처리한다.
- `Retry` 는 아직 전이할 수 없다는 결과다. store 동작이 그 row 의 실패 row 를 전이와 같은 트랜잭션에서 이미 썼다. 실패 내용(phase, code, message)은 Step 이 사실마다 정해 store 동작에 전달한 값이다.
- `Wait` 는 다른 일(대상의 하위 등)을 기다린다는 결과다. store 동작은 아무것도 쓰지 않았고, 대상은 Backoff 없이 다음 깨우기나 주기 확인에서 다시 시도한다. 기다리는 대상이 조회 한도를 채우지 않도록, `Wait` 를 반환할 수 있는 Step 의 `Candidates` 는 기다리는 조건이 남은 대상을 뺀다. `Wait` 는 조회와 적용 사이에 조건이 바뀐 경우에 쓴다.
- Step 의 `error` 와 panic 은 store 동작이 커밋하지 못한 실패다. row 가 둘 이상이면 Reconciler 는 묶음을 반으로 나눠 다시 적용한다. 계속 실패하는 row 하나 때문에 나머지 row 가 전이하지 못하는 일을 피하기 위해서다. row 하나로도 실패하면 그 row 의 code 없는 실패를 `FailureStore` 로 별도 트랜잭션에서 기록한다.
- 결과 개수가 row 수와 다르거나 알 수 없는 결과는 Step 의 버그다. store 동작은 커밋했을 수 있다. Reconciler 는 그 묶음의 row 마다 code 없는 실패를 기록한다.
- 전이하지 못한 시도의 실패 row 는 `from_state` 와 `to_state` 가 시도할 때의 state 이고(지금 state 가 아닐 수 있다) 단계가 `phase` 에 있다. 실패 기록은 state 를 변경하지 않는다. 실패해 전이한 경우는 실패 row 가 아니라 store 동작이 쓰는 state 변경 row 다.
- Step 의 `Candidates` 와 Machine 의 `Current` 의 error 와 panic 은 실패 row 로 남기지 않고 로그만 남긴다. 다음 scan 에서 다시 시도한다.
- 같은 실패가 반복되면 대상의 마지막 state 변경 이후 그 phase 의 마지막 실패 row 의 `attempts` 를 올리고 `updated_at` 을 갱신한다. 별도 재시도 table 은 없다.
- 다시 시도하는 간격은 Reconciler 의 `Options.Backoff`(`Base`, `Max`)가 정한다. Reconciler 는 이 값을 Step 의 `Candidates` 에 전달하고, store 는 대상의 마지막 state 변경 이후 그 Step 의 phase 인 마지막 실패 row 의 `updated_at` 과 `attempts` 로 계산한 시각이 지나지 않은 대상을 뺀다. 다른 phase 의 실패 row 와 state 가 바뀌기 전의 실패 row 는 간격에 쓰지 않는다.
- `Candidates` 는 그 Step 의 `From` 과 `Desired` 인 대상 중 Step 의 조건에 맞고 그렇게 뺀 나머지에서 최대 limit 개를 반환한다.

## 한 상태의 Step 여러 개, Action, routine

| 부분 | 규칙 |
|---|---|
| Step 의 식별 | `(From, Desired, Phase)`. `(From, Desired)` 가 같고 `Phase` 가 다른 Step 은 각자의 조건과 재시도 간격으로 등록된다. 세 값이 모두 같으면 `Register` 가 에러를 반환한다. `Phase` 가 같고 `Desired` 가 다른 Step 은 등록된다. row 의 `Desired` 는 하나라서 실패 row 의 key 가 겹치지 않는다 |
| 우선순위와 조건 | `Machine.Steps()` 의 순서가 같은 `(From, Desired)` Step 의 우선순위다. 조건은 전이의 store 동작이 한 트랜잭션에서 다시 확인한다: `state = From`, 전이의 조건, row 가 앞 Step 의 조건에 맞지 않음(BEP-1087, "Transition"). 확인에 걸린 row 는 `Stale` 이다. store 동작은 row 를 먼저 잠그고 조건은 잠근 다음의 별도 문장으로 읽는다. 잠금과 다른 table 읽기를 한 문장에 합치면 잠금을 기다린 뒤에도 다른 table 은 기다리기 전의 값으로 읽는다. reconcile 계층은 트랜잭션 밖에서 판정하지 않는다. `Candidates` 도 앞 Step 의 조건에 맞는 row 를 빼, 앞 Step 이 재시도를 기다리는 동안 뒤의 Step 이 실행되지 않는다 |
| 재시도 간격 | Step 의 Backoff 는 대상의 마지막 state 변경(`from_state` 와 `to_state` 가 다른 row, 생성 포함) 이후 그 `Phase` 의 마지막 실패 row 를 읽는다. 그 row 는 `from_state` 와 `to_state` 가 그 state 이고 `result` 가 failure 다. history 는 실패를 그 row 에 합치므로(BEP-1095, "Merge"), 번갈아 실패하는 두 Step 은 각자의 row 의 `attempts` 를 올리고, 한 Step 의 실패가 다른 Step 을 늦추지 않는다 |
| Action | `Action` 은 어떤 상태에서 외부 작업을 시작하거나 Step 과 Action 이 읽는 값을 변경하고, state 는 변경하지 않는다: `Phase()`, `State()`, `Candidates`, `Apply`. Action 이 있는 Machine 은 `ActionMachine`(`Actions()`)도 구현한다. 그 상태에서 desired state 와 무관하게, 그 상태에서 나가는 Step 의 유무와 무관하게 실행되므로 `purging` 의 Step 이 기다리는 동안에도 삭제를 시작할 수 있다. Step 은 `(From, Desired, Phase)` 가 유일하므로 `Desired` 가 다르면 같은 phase 를 쓸 수 있다. Action 의 phase 는 그 상태에서 나가는 모든 Step 의 phase 및 그 상태의 다른 Action 의 phase 와 다르고, 다른 상태는 같은 phase 를 쓸 수 있다 |
| Action 의 후보 | 등록 row 가 없음, 등록했지만 첫 보고 전, 명세가 다시 요청한다고 정한 관측인 대상이다. `Candidates` 는 `Options.PollInterval` 안에 Action 이 `Done` 이나 `Applied` 를 반환하고 그 뒤 `Touch` 되지 않은 대상을 `skip` 으로 받아 한도를 적용하기 전에 뺀다(조회 후에 빼면 그 대상이 한도를 채운다). 오류를 포기하고 관측으로 저장한 대상도 뺀다. Reconciler 는 `skip` 을 (phase, 대상 id)와 유지 시각으로 메모리에 두고, 그 시각이 지난 뒤의 scan 에서 삭제한다. lease 를 잃거나 worker 가 다시 시작하면 기억이 없어져 한 번 더 요청하고, 요청이 멱등이므로 문제없다. 요청이 실패하면 그 phase 의 Backoff 를 쓴다. 요청한 뒤 Action 의 scan 이 한 번 더 돌아 한도 밖의 대상을 찾는다 |
| Action 의 결과 | `Apply` 는 작업을 등록(`runtimeobject.Writer.Register`, 자기 트랜잭션)하고 커밋 후 요청한다. `Done`: 외부 요청만 했다는 뜻이고 아무것도 깨우지 않는다. `Applied`: 그 종류의 Step 이나 Action 이 읽는 DB 값이 변경되었다는 뜻이고 row 를 옮기지 않고 그 종류의 scan 을 깨운다. state 는 그대로여도 내용이 다음 전이의 조건인 entity 가 쓴다. Step 은 `Applied` 를 반환할 수 없다 |
| Action 의 실패 | 요청 실패는 `from_state` 와 `to_state` 가 그 Action 의 state 인 실패 row 다(BEP-1095, "Row whose state stays"). Action 은 `Retry` 를 반환한다. 실패 뒤에 성공하면 Action 은 그 phase 의 완료 row(`from_state` 와 `to_state` 가 같은 성공 row, `Phase` 가 있는 `history.StateChange`)를 써서 다음 실패가 1부터 시작하게 한다. 이 row 는 다른 phase 의 횟수를 초기화하지 않는다. 실패한 적 없는 Action 의 성공은 명세가 단계 기록을 요구할 때만 쓴다. Action 이 포기할 오류는 그 작업의 `runtime_objects` row 에 관측으로 저장하고(observed state, 관측의 error code 와 message. 모델 정의 검증은 storage 작업의 관측이다) `Applied` 를 반환해, 그것을 읽는 Step 이 바로 실행되게 한다(BEP-1087, "Trigger failure") |
| 전이한 실패 | 작업이 실패해 전이한 경우(포기하고 `terminating` 으로 가는 세션)는 Step 의 store 동작이 쓰는 `history.StateChange` 이고 `Result` failure, `Phase`, `ErrorCode`, `Message` 를 가진다. `from_state` 와 `to_state` 는 다르다. 전이하지 못한 시도의 실패는 `from_state` 와 `to_state` 가 같고 단계가 `phase` 에 있다(`worker.Failure` 는 `State` 만 가진다) |
| 다른 종류 깨우기 | 다른 entity 종류의 Machine 을 실행하게 하는 쓰기는 먼저 커밋하고, 그 후 `wakeup.Notifier.Notify(type)` 가 별도 트랜잭션으로 NOTIFY 를 보낸다. Machine 의 store 가 생성자에서 `*wakeup.Notifier` 를 받고, store 동작이 커밋 후 호출한다. `worker/app` 의 `New` 가 primary pool 로 Notifier 를 만들어 `machineDeps.wake` 로 slot(`worker/app/machine_<entity>.go`)의 `register` 에 전달하고, `wakeupSender` 가 worker group 에서 실행한다. Step 과 Machine 은 알지 못한다. worker 는 이미 그 channel 을 듣고 있어 그 종류의 scan 이 깨어난다. 같은 종류는 `Done`(Step)과 `Applied`(Action)로 깨운다 |
| 요청이 없는 entity 의 Machine | 요청이 없는 entity(replica group, replica)의 Machine 은 `Desired` 가 비어 있고 Step 은 `lifecycle.NoRequest` 를 사용한다. 부모의 force 가 자식을 부모의 트랜잭션에서 끝내므로 이 Machine 에는 force Step 이 없다 |
| routine 깨우기 | `Worker.RegisterWake(t, waker)` 를 등록하면 entity 종류 `t` 의 알림과 `Connected` 알림이 `waker.Wake()` 를 호출한다. `Wake` 는 작업이 실행 중이 아니어도 바로 반환한다. Machine 이 없는 routine 이 poll 을 기다리지 않을 때 사용한다. API 서버는 앱 요청 routine 을 위해 `session_app_request` 를 알린다. 다른 종류의 알림은 호출하지 않고, 놓친 알림의 작업은 poll 이 찾는다 |
| routine | `Worker.RegisterRoutine(name, job)` 은 Machine 이 없는 일(주기 작업 등)을 lease `name` 으로 등록한다. lease 를 가진 서버 하나에서만 실행하고, 획득, 갱신, 놓기, 다시 시작은 Machine 과 같다. `name` 은 다른 routine 의 이름이나 Machine 의 entity 종류와 다르다. `Worker.Routines()` 는 그 이름들을 돌려주며, `Types()` 는 entity 종류를 돌려준다 |
| type routine | `Worker.RegisterTypeRoutine(t, job)` 은 Machine 이 있는 entity 종류의 lease 아래에서 실행할 일을 추가한다(vfolder 의 사용량 계산). lease 를 얻으면 Machine 과 함께 시작하고 lease 를 잃으면 함께 끝난다. `Register` 다음, `Run` 전에 호출한다 |
| leased set | `Worker.RegisterLeasedSet(LeasedSet)` 은 Worker 를 구성할 때 lease 이름을 알 수 없는 일(실행 환경마다 lease 하나)을 등록한다. `Interval` 마다 `Names` 를 호출해 이름마다 routine 처럼 lease 를 잡고, lease 를 가진 동안 얻은 lease 로 `Job` 이 만든 job 을 실행한다. job 은 `term` 을 알아 쓰기 조건에 사용한다. `Names` 에서 빠진 이름은 멈추고 lease 를 놓는다 |
| 소유자 purge | `lifecycle.OwnedTransitions()` 는 소유자가 있는 entity 의 `Transitions()` 와 `begin_purge`(`ready`, `purged` → `purging`)다. `From` 이 달라 `deleted` 에서의 전이와 phase 가 같다. API 는 `deleted` 인 entity 의 purge 요청만 받으므로 `ready` 이고 `purged` 인 row 는 소유자가 purge 되는 하위다. entity 의 store 가 같은 update 에서 `deleted_at` 을 쓴다. 다른 state 의 하위(`failed` 인 vfolder)가 있는 entity 는 그 state 의 전이를 추가한다 |

## lease 는 실행할 서버를 정하고, 정확성은 조건부 쓰기가 맡는다

| 항목 | 규칙 |
|---|---|
| lease | DB 만 사용하는 Machine 은 entity 종류 이름의 lease(`domain` 등)로 실행한다. 종류마다 lease 가 있어 종류별로 여러 서버에 나뉜다. 실행 환경을 호출하는 Machine 은 그 환경의 lease 로 실행한다(BEP-1087). 환경별 lease 와 환경별 동시 호출 제한은 runtime 을 호출하는 첫 Machine 의 작업이 추가하며 reconcile 계약에 없다 |
| 분배 | 서버는 가진 lease 와 획득 중인 lease 수만큼 `Config.AcquireDelay` 를 기다린 후 `TryAcquire` 를 보낸다. 같은 때 시도하면 가진 lease 가 적은 서버가 먼저 획득하기 쉽다. 잡힌 lease 는 만료되거나 놓을 때만 옮겨 가므로, 시차를 두고 뜬 서버 사이에는 그 전까지 나뉘지 않는다 |
| 실행 | 모든 서버가 lease 를 확인한다. 확인은 시작할 때 한 번, 그 뒤 확인이 끝날 때마다 TTL 의 1/3 후에 한다. 가지지 않았으면 `TryAcquire` 를, 가졌으면 `Renew` 를 한다. 종류의 lease 를 가진 서버에서만 그 종류의 Machine 을 실행하고, Machine 은 lease 를 받지 않는다 |
| `TryAcquire` | `false` 는 다른 서버가 가진 것이고 다음 확인에서 다시 시도한다. TTL 의 1/3 을 기한으로 한다 |
| `Renew` | term 이 그대로인 경우만 연장한다. `false` 는 lease 를 잃은 것이고 Machine 을 멈춘다. error 는 만료 시각까지 lease 를 유지한다. 만료 시각은 마지막으로 성공한 `TryAcquire` 나 `Renew` 를 보낸 시각에 TTL 을 더한 값이다. `Renew` 는 만료 시각을 기한으로 보내고, 만료된 lease 는 `Renew` 없이 놓는다 |
| `Release` | row 를 삭제하지 않고 holder 와 term 이 같은 경우에만 `expires_at = now()` 로 만료시킨다. `leases` 에서 삭제하는 row 는 없어진 실행 환경의 만료된 lease 뿐이므로(`DeleteRemovedEnvironmentLeases`), 사용 중인 lease 의 term 은 늘기만 한다. 서버를 종료할 때 Machine 을 멈춘 후 호출하고, TTL 의 1/3 을 기한으로 한다. 잃은 lease 는 놓지 않는다 |
| 정확성 | lease 는 같은 일을 여러 서버가 겹쳐 하지 않게 한다. 쓰기의 정확성은 보장하지 않는다. lease 를 잃은 서버의 Machine 은 만료 시각이 지나 멈출 때까지 남을 수 있고, 그 쓰기가 늦게 커밋될 수 있다. store 동작은 `state = From` 인 row 를 잠그고 조건을 확인해 한 전이를 한 번만 적용한다. 늦게 쓰인 실패 row 는 대상을 늦추지 않는다. Backoff 는 마지막 state 변경 이후 그 phase 의 마지막 실패 row 만 쓰기 때문이다. Machine 은 term 을 확인(펜싱)하지 않는다. term 을 확인하는 store 쓰기는 둘이고 모두 lease row 를 `FOR SHARE` 로 읽는다. 실행 환경의 보고(`store/worker/agent` 의 `ReportFromEnvironment`)는 환경 lease 의 holder 와 term 이 같고 만료되지 않은 동안만 쓰고, 아니면 `agent.StaleLease` 충돌이다. replica group 보고의 준비된 replica(`store/worker/deployment`)는 관측 job 의 lease 가 그런 동안만 쓰고, 아니면 쓰지 않는다. `leases` table 은 `store/worker/lease` 가 쓰고, `store/worker/agent` 와 `store/worker/deployment` 는 이 확인을 위해 읽는다 |
| 다시 시작 | Machine 의 코드(`Current`, Step 의 `Candidates`, `Apply`)와 `RecordFailures` 의 panic 은 그 자리에서 recover 한다. 그 밖에서 Machine 의 routine 이 반환하거나 panic 하면 바로 정리하고, 다음 확인에서 같은 lease 로 다시 시작한다. 확인 중 panic 은 로그를 남기고 다음 확인을 이어 한다. 서버를 종료하기 전에는 끝나지 않는다 |
| 알림 | `store/worker/listen` 의 routine 이 pool 과 분리한 직접 연결로 알림을 받아 `Deps.Notifications` 채널로 보낸다. worker app 이 자기 group 에서 띄우고, lease 와 무관하게 늘 돈다. 들을 때마다(처음 포함) `Connected` 알림을 보내고 Reconciler 는 모든 Step 의 scan 을 깨운다. 듣지 못한 동안의 알림은 사라지기 때문이다. 채널이 닫히면 Reconciler 는 주기 확인으로만 scan 한다 |

## Reconciler 는 Step 마다 따로 후보를 찾아 묶음으로 적용한다

Step 마다 scan 이 그 Step 의 후보를 찾아 크기 차이가 1 이하인 묶음으로 그 Step 의 work routine 수만큼 나눠 전달하고, work routine 은 받은 묶음을 처리한다. 상태마다 조회 한도와 routine 이 따로 있어 상태끼리 서로 기다리지 않는다.

`Transition.Ordered` 인 Step 은 work routine 이 없고 scan routine 이 직접 적용한다. 한 scan 의 후보가 묶음 하나가 되고, 적용이 끝난 후에 다음 scan 을 한다. 적용 중에 생긴 대상은 남은 대상과 한 순서로 조회된다. row 는 `Candidates` 의 순서로 `Apply` 에 전달된다. 커밋하지 못해 반으로 나눈 경우도 그 순서로 적용한다. 세션 배치(`schedule`)가 이 값을 선언한다: 묶음을 나누면 tier 와 생성 시각이 아니라 잠금을 먼저 잡은 묶음이 자원을 가진다. 한 묶음 안에서는 배치마다 그때 커밋된 자원을 새로 읽으므로, 앞 세션이 자원이 모자라 넘어간 직후에 빈 자원은 뒤 세션이 받을 수 있다.

1. `Current` 로 묶음의 row 를 한 번에 읽는다. row 가 없는 대상은 빠진다.
2. state 가 그 Step 의 `From`, desired_state 가 `Desired` 인 row(Action 은 그 state 인 row)에 `Apply` 를 한 번 실행한다. scan 이후 옮겨졌거나 요청이 바뀐 row 는 빠지고, 맞는 Step 의 scan 이 찾는다. `Apply` 가 커밋하지 못하면 묶음을 반으로 나눠 다시 실행한다.
3. `Done` 인 row 가 있으면 그 종류의 모든 Step 의 scan 을 깨워 다음 Step 을 poll 을 기다리지 않고 적용한다. `Stale` 이면 row 를 옮긴 쪽이 알림을 보내므로 깨우지 않는다. `Retry` 면 Backoff 후, `Wait` 면 다음 깨우기나 주기 확인에서 다시 시도한다.

- Step 마다 scan routine 하나와 `Options.Workers` 개의 work routine 이 있다(`Ordered` 인 Step 은 work routine 이 없다). scan 은 시작할 때 후보를 찾고, 그 뒤에는 깨우기(그 종류의 알림, `Connected` 알림, 처리 결과, `Touch`)나 `Options.PollInterval` 을 기다린 후 `Options.ScanGap` 을 더 기다려 찾는다. 기다리는 동안 들어온 깨우기는 하나로 합친다. Action 이 뺀 대상이 더 먼저 다시 후보가 되는 경우 그 시각까지만 기다린다. 따라서 다른 깨우기가 그 대상의 확인을 한 주기 더 늦추지 않는다. 대상이 다시 후보가 되는 시각은 `Options.PollSlack` 의 배수로 내려 맞춘다. 따라서 대상은 최대 그만큼 일찍 확인되고, 이 시각은 한 주기에 많아야 `PollInterval/PollSlack` 개 정도이며 시각마다 scan 한 번과 요청 뒤의 scan 한 번이 있다. 한 시각의 대상이 `Options.Batch` 를 넘으면 나머지를 찾는 scan 이 대상 수에 비례해 더 실행된다.
- `Worker.Touch(ids)` 와 `Worker.TouchType(t)` 는 대상이 DB 밖(실행 환경 등)에서 변경되었다고 알린다. 그 종류의 Action 은 그 대상을 더 빼지 않고 scan 이 깨어난다. 처리 중인 대상은 처리가 끝난 후 한 번 더 요청한다. Step 은 깨우지 않는다. 호출은 바로 반환하고, `Run` 전이거나 이 서버가 실행하지 않는 Machine 이면 아무것도 하지 않는다. `Touch` 는 힌트이고 놓친 작업은 주기 확인이 찾는다. `Touch` 는 Backoff 를 줄이지 않는다. Backoff 중인 대상은 Backoff 가 끝난 후의 첫 scan 이 확인한다.
- 한 대상은 한 Step 의 두 work routine 이 동시에 처리하지 않는다. 처리 중에 scan 이 그 대상을 찾으면 처리가 끝난 후 그 Step 의 scan 을 다시 깨운다.

| 역할 | 맡은 곳 |
|---|---|
| 전이 표 선언 | entity(예: `domain/lifecycle.Transitions`) |
| Step 마다 후보 조회와 묶음 나누기, 커밋하지 못한 Step 의 실패 기록 | Reconciler |
| 결과 판단, 사실마다의 실패 내용 | Step (`worker/machines/<entity>`) |
| `state = From` 인 row 묶음 잠금, 사전 조건(하위 row 확인 등), 효과(update 또는 삭제), 성공과 실패의 전이 기록(`history.Writer.Record` 한 번) | Machine 의 store (`store/worker/<entity>`). 한 트랜잭션 |

- 사전 조건 확인과 효과는 같은 트랜잭션에 둔다. 따로 조회한 뒤 다른 트랜잭션으로 실행하면 그 사이에 하위 row 가 생길 수 있다.
- `Transition.Removes` 인 전이는 row 를 삭제하고 전이 기록의 `to_state` 는 `Desired` 이다. 이때 `To` 는 사용하지 않는다.
- `NewWorker` 는 `Deps` 의 값이 하나라도 없으면 에러를 반환한다. `Register` 는 `Run` 전에 호출하고 `Run` 과 동시에 호출하지 않는다. `Run` 을 시작한 후이거나, `Options` 가 범위를 벗어나거나, 같은 `(From, Desired, Phase)` Step 이 둘이거나, Action 의 phase 가 그 state 에서 나가는 Step 이나 다른 Action 의 phase 이거나, 같은 entity 종류가 두 번 등록되거나 routine 의 이름과 같으면 에러를 반환한다.
- `Options.Validate` 는 `Register` 와 같은 범위 검사를 하고, 조립이 설정을 검사할 때 사용한다. `Worker.Types` 는 등록된 entity 종류를 등록 순서대로 반환한다.
- `lifecycle.Transitions` 는 `begin_purge`(`deleted`, `purged` → `purging`)와 `purge`(`purging`, `purged` → row 삭제)를 선언한다.
- `lifecycle.Conflicts` 를 사용하는 entity 의 충돌 메시지는 거부된 수정이 삭제와 영구 삭제에 모두 맞는 `is deleted`, 거부된 삭제가 `is purged`, 거부된 복원이 `is purged and cannot be restored` 다.

## 붙은 entity

| entity | Machine | store | 전이 표 |
|---|---|---|---|
| domain | `worker/machines/domain` (Step: `begin_purge`, `purge`) | `store/worker/domain` (`BeginPurge`, `Purge`) | `lifecycle.Transitions`. `PurgeCandidates` 는 하위 project, 사용자가 남은 domain 을 빼고, 조회 후 하위가 생겨 `Purge` 가 하위가 남았다고 반환하면 `purge` Step 이 `Wait` |

## 공통 관측 store 는 외부 객체의 최신 값과 이력을 둔다

`store/common/runtimeobject`(`runtimeobject.Writer`, `New()`)와 그 값 `ObjectKey`, `Object`, `Report`, `ReportResult` 는 호출한 쪽의 트랜잭션 안에서 `runtime_objects` 와 `runtime_observations`(BEP-1087, "Observation table")를 읽고 쓴다. worker 와 API 서버가 모두 import 한다.

| 메서드 | 호출하는 쪽 | 규칙 |
|---|---|---|
| `Register(ctx, tx, key, target)` | worker. 외부 객체를 요청하기로 정하는 전이 트랜잭션 안. API. 실행 환경이 만든 객체의 첫 보고 | 관측 없이 row 를 넣는다. 같은 key 와 target 이면 아무것도 하지 않고(`created` false) 다른 target 이면 `Conflict` 다. 커밋 후의 요청은 같은 이름을 쓰므로 멱등이다. 실행 환경이 만드는 Pod 는 API 가 첫 보고에서 등록한다 |
| `Record(ctx, tx, report)` | API. 보고를 받을 때. worker. 놓친 보고를 비교할 때 | 객체 row 를 잠그고, `At` 이 `observed_at` 보다 새로운 때만 최신 값을 덮어쓰고, 관측 state 가 이전과 다른 때만 `runtime_observations` row 를 더한다. 오래되었거나 같은 시각의 보고는 아무것도 쓰지 않고, 시각은 column 이 보관하는 마이크로초로 잘라 비교한다. 모르는 key 는 `Found` false 를 반환한다. 깨우기는 `Applied` 가 true 일 때 호출한 쪽이 커밋 후 보낸다. state 가 같아도 내용이 전이 조건일 수 있기 때문이고, `Changed` 는 state 가 바뀌었는지만 알려 준다 |
| `ByTarget`, `Get` | worker, API | 대상의 객체 목록, key 로 객체 하나 |
| `PurgeTargets(ctx, tx, targets)` | 대상의 purge | 대상을 삭제하는 트랜잭션에서 대상의 객체를 삭제한다. 이력은 외래 키로 함께 삭제된다 |

```go
// worker 의 Step 이나 Action. 외부 객체를 요청하기로 정하는 트랜잭션 안
created, err := rt.Register(ctx, tx, runtimeobject.ObjectKey{Kind: "pod", ID: name}, target.Runtime())

// API. 보고를 받을 때
res, err := rt.Record(ctx, tx, runtimeobject.Report{Key: key, State: "running", At: at, Observed: raw})
if res.Applied { /* 커밋 후 res.Target.Type 의 깨우기를 보낸다 */ }
```

Machine 에서 쓰는 방법:

- 한 `(From, Desired)` 에 조건이 여럿: `Phase` 마다 Step 하나를 우선순위 순서로 두고, 각 Step 의 store 동작이 자기 조건과 앞 Step 의 조건을 다시 확인하고, `Candidates` 가 앞 Step 의 row 를 뺀다.
- 외부 작업을 요청하는 상태: `Actions()` 가 반환하는 `Action`. 동작 안에서 `runtimeobject.Writer.Register` 를 쓴다.
- 소유자가 있는 entity: `lifecycle.OwnedTransitions()`.
- soft delete 가 없고 `ready` row 에서 바로 purge 요청을 받는 entity (registry 서버, namespace): `lifecycle.ReadyPurgeTransitions()` (`begin_purge`: `ready`, `purged` → `purging`, `purge`: row 삭제). `deleted` 에서의 전이가 없다. `OwnedTransitions()` 는 `deleted` 에서의 `begin_purge` 를 포함하므로 쓰지 않는다.
- Machine 이 없는 일: `Worker.RegisterRoutine`. entity 종류의 lease 아래의 일: `Worker.RegisterTypeRoutine`.
