# store pipeline

`store/api/pipeline` 이 API 서버의 읽기와 쓰기를 실행하는 방식을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## pipeline 은 본문 앞뒤에 단계를 실행한다

![pipeline](../../docs/pipeline.ko.svg)

| 단계 | write | read |
|---|---|---|
| caller | actor, request id, client IP, action id | actor |
| guard | 빈 입력, 중복을 트랜잭션 전에 거절 | 같음 |
| position | commit 뒤 write position 기록. 권한 graph 를 변경했으면 permission position 도 | 없음 |
| tx | primary, READ COMMITTED | write position 으로 pool 선택, REPEATABLE READ READ ONLY |
| audit | change mark 를 넣고 savepoint 안에서 안쪽을 실행한 뒤 결과를 audit row 로 기록 | 없음 |
| gate | `rbac.Requirement` 판단 | 같음 |

함수마다 거치는 단계는 다음과 같습니다.

| 함수 | 단계 |
|---|---|
| `Write` | caller → guard → position → tx(primary, READ COMMITTED) → audit(savepoint, change mark) → gate → body |
| `Read` | caller → guard → tx(read target, REPEATABLE READ READ ONLY) → gate → body |
| `WriteBulk` | caller → guard → position → tx → 모든 item 의 gate → 통과한 item 마다 audit 과 body |
| `ReadBulk`, `ReadNested`, `ReadNestedSessions`, `ReadNestedReadable` | caller → guard → tx(read target) → gate → body |
| `ReadSignedIn`, `ReadSignedInBulk` | caller → guard(READ 만. bulk 는 빈 item 과 중복이 `InvalidInput`) → tx(read target) → body(bulk 는 item 마다 savepoint). gate 와 감사 항목 없음 |
| `ReadUnder` | parent 하나의 `ReadScopeEach`. gate 가 parent 를 거절하면 빈 page. parent 를 정확히 하나 참조하고 References 를 실행하지 않음 |
| `ReadReadable` | caller → tx(read target) → `Gate.Unrestricted`, 아니면 `Candidates` 의 `Gate.Bulk` → 읽을 수 있는 id 로 body. parent 와 감사 항목 없음. 읽을 수 있는 id 가 없으면 빈 결과 |
| `Authorize` | acting user → READ 확인 → tx(read target) → requirement 판단(거절이면 candidate 마다) → body. 감사 항목 없음 |
| `ReadScopeEach` | caller → guard → tx(read target) → parent 마다 gate → 통과한 parent 의 body → 나머지는 빈 목록 |
| `Join`, `Leave` | caller → guard → position → tx → audit → gate → store 의 `Admit` → body(pipeline 이 씀) |
| `WriteAsWorker`, `WriteAsLogin` | 권한 확인 없는 쓰기의 두 진입점은 [AGENTS.md](AGENTS.md) |

- guard 의 거절은 감사 항목을 남기지 않습니다. bulk item 의 `Targets(item)` 은 entity 하나(`BulkEntities`)나 relation 의 두 끝(`BulkRelations`)을 참조합니다.
- item 이 없는 bulk write 는 빈 결과를 반환하고 기록하지 않습니다. item 이 없는 bulk read 는 `InvalidInput` 입니다. 두 번 적은 item 은 gate 전에 `InvalidInput` 이고 기록하지 않습니다.
- 단계 목록은 pipeline 안에 고정합니다.
- 권한 graph 를 변경한 쓰기는 전역 permission position 을 올립니다. 그래서 다른 사용자의 다음 읽기가 그 변경을 보지 못한 standby 로 가지 않습니다. 같은 쓰기가 생성하는 entity 의 relation(`row.LinkCreated`)는 올리지 않습니다. 쓰기의 write position 은 actor 의 것이고([writepos](../writepos/AGENTS.md)), `graph.Writer` 의 함수가 `pipeline` 이 body 에 전달한 context 에 graph 변경을 표시합니다.
- 읽기 트랜잭션은 gate 와 본문이 같은 snapshot 을 봅니다. 쓰기는 행 lock 과 조건부 update 로 경합을 정합니다.
- gate 는 다른 사용자로 실행하는 요청의 `OwnActor` 동작을 거부합니다(`requestctx.ActsAsAnother`).
- `WriteBulk` 는 item 을 id 순서(`lockOrder`)로 실행합니다. 순서는 item 을 출력한 글이라 struct item 은 field 를 차례로 비교하고, field row 는 owner 를 먼저 비교합니다. 단 writer 가 `pipeline.IDOrdered` 인 경우는 재실행하지 않는 worker 가 잠그는 것과 같이 id 순서입니다(artifact revision 의 import, cleanup). import 는 artifact 를 `FOR SHARE` 로 잠그므로 artifact 의 일괄 쓰기와 교착될 수 있고, 재실행으로 끝납니다. bulk write 두 개는 함께 담은 item 을 같은 순서로 잠급니다.
  - 응답은 요청 순서를 유지하고, audit 기록은 모든 item 을 실행한 후 요청 순서로 남깁니다. 기록의 시각은 item 을 실행한 때라서, 시각순 목록에는 item 을 실행한 순서로 나옵니다.
  - body 가 id 하나가 참조하는 것을 잠그는 item type 은 그 id 를 첫 field 로 둡니다(`datasource.AgentPair` 는 agent 가 먼저입니다. link 변경이 agent 를 잠급니다).
  - item 은 요청 순서가 아니라 이 순서에서 앞선 item 이 변경한 것을 봅니다. body 는 요청 안에서의 자기 위치에 기대지 않습니다.
  - 순서는 item 과, writer 가 `IDOrdered` 가 아닌 경우 field row 의 owner 에만 적용합니다. item 이 잠그는 그 밖의 row 와 item 하나 안의 변경은 각자의 순서를 따릅니다.
- 교착(SQLSTATE `40P01`, `db.Deadlocked`)으로 끝난 쓰기 transaction 은 처음부터 재실행합니다. `pipeline.Env` 의 `DeadlockOptions` 이고, 기본은 처음을 포함해 3번, 실행 사이에 짧은 무작위 간격이며, 요청 context 가 끝나면 그만둡니다. 그 밖의 에러는 한 번만 실행합니다.
  - 실행마다 같은 상태에서 시작하므로 응답과 audit 기록은 마지막 실행의 것입니다. 재실행하는 실행은 기록을 남기지 않고, 마지막 실행은 한 번만 실행한 것과 같이 기록하고 응답합니다.
  - bulk write 의 item 이 교착인 경우 그 item 만이 아니라 모든 item 을 재실행합니다. 마지막 실행에서는 그 item 의 실패입니다.
  - body 는 두 번 이상 실행될 수 있습니다. 앞 실행의 값을 남기지 않고(append 하는 field 나 captured slice 는 `Write` 시작에서 비웁니다) transaction 밖의 일을 하지 않습니다.

```go
func Write[T any](ctx context.Context, env Env, w Writer[T]) (T, error)
func Read[T any](ctx context.Context, env Env, r Reader[T]) (T, error)
func WriteBulk[K comparable, T any](ctx context.Context, env Env, w BulkWriter[K, T]) (query.Partial[K, T], error)
func ReadBulk[K comparable, T any](ctx context.Context, env Env, r BulkReader[K, T]) (query.Partial[K, T], error)
func ReadNested[I ID, T any](ctx context.Context, env Env, r NestedReader[I, T]) (query.Partial[I, T], error)
func ReadNestedSessions[I ID, T any](ctx context.Context, env Env, r NestedSessionReader[I, T]) (query.Partial[I, T], error)
func ReadScopeEach[I ID, T any](ctx context.Context, env Env, r ScopeEachReader[I, T]) ([]T, error)
func ReadUnder[E any](ctx context.Context, env Env, u Under, r UnderReader[query.Result[E]]) (query.Result[E], error)
func ReadReadable[T any](ctx context.Context, env Env, op rbac.BulkOp, r ReadableReader[T]) (T, error)
func ReadNestedReadable[I ID, T any](ctx context.Context, env Env, r NestedReadableReader[I, T]) (query.Partial[I, T], error)
func Authorize[T any](ctx context.Context, env Env, a Authorizer[T]) (T, error)
func ReadPublic[T any](ctx context.Context, env Env, r PublicReader[T]) (T, error)
func ReadSignedIn[T any](ctx context.Context, env Env, r SignedInReader[T]) (T, error)
func ReadSignedInBulk[K comparable, T any](ctx context.Context, env Env, r SignedInBulkReader[K, T]) (query.Partial[K, T], error)
func ReadStream[T any](ctx context.Context, env Env, r StreamReader[T], sink export.Sink[T]) error

type Writer[T any] interface {
	Requirement() rbac.Requirement
	Write(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}
```

| `rbac.Requirement` | 판단 |
|---|---|
| `SingleRequirement` | `Single`. id 하나 |
| `GlobalRequirement` | `Global`. id 없음 |
| `ScopeRequirement` | `Scope`. scope 전부. `Op` 가 통과시키지 않는 scope 가 하나라도 있으면 전부 거절. scope 가 없으면 `InvalidInput` |
| `RelationRequirement` | `Relation`. relation 의 모든 끝. 끝은 하나 이상이고 중복한 끝은 한 번 셈 |
| `MembershipRequirement` | `Membership`. 프로젝트의 `user` 타입 비트. `pipeline.Join`, `pipeline.Leave` 만 받는다 |
| `FieldRequirement` | 소유 entity 마다 `Single`, 아니면 `Global`. 읽기만. 소유 entity 전부의 READ. 하나라도 거부되면 field row 의 전역 READ. `Global` 이 zero 값이면 대신 판단하는 것이 없음. 둘 다 통과하지 못하면 owner 존재와 무관하게 `InvalidInput` |
| `FieldOwnerRequirement` | id 만 받는 field row 의 소유 entity 에 대한 비트. 소유 entity 는 gate 전에 `FieldOwnerResolver` 가 읽음. 없는 row 와 거부된 소유 entity 는 같은 `InvalidInput`. `Read` 를 지정하면 거부된 소유 entity 를 모두 읽을 수 있는 호출자는 `Forbidden`. 이때는 row 가 있다는 것이 드러남(ingress 접근 토큰의 발급과 purge, ingress frontend 의 추가, 수정, 해제, deployment 의 ingress 생성). `SelfOnly` 연산은 소유자 본인과 superadmin 만 통과(metric chart). `OwnRowsOnly` writer 는 소유자 본인만 통과하고 없는 row 와 다른 소유자는 같은 `Forbidden` 이며 감사 기록은 거부(채팅 연결의 API key 조회) |
| `FieldOwnerCandidatesRequirement` | 읽기만. `Bulk`. 소유 entity 가 여럿인 field row 의 후보 소유 entity 중 하나라도 비트를 가지면 통과. 아니면 field row 의 전역 READ. 후보는 gate 전에 `FieldOwnerResolver` 가 읽음. 둘 다 통과하지 못하면 row 존재와 무관하게 `InvalidInput`, 전역 READ 를 통과하면 없는 row 의 `NotFound` |
| `AnyOfRequirement` | 선택지를 차례로 시도해 통과하는 첫 선택지로 통과. 모두 거부되면 첫 선택지의 거부. 참조(`References()`)에 든 `AnyOfRequirement` 는 감사 항목의 종류와 대상을 변경하지 않는다. 참조는 본 요구 뒤에 결정하고 중간에 오류가 나도 플래그를 되돌린다 |
| `SuperadminRequirement` | superadmin 역할. 권한 그래프를 읽지 않음 |
| `MonitorReadRequirement` | `MonitorRead`. superadmin 이나 monitor 역할. READ 에만 씀. 권한 그래프를 읽지 않음. `AnyOfRequirement` 의 선택지가 될 수 없음 |
| `BulkRequirement` | `Bulk`. 항목마다 `Targets`. 거부된 항목만 실패. `BulkEntities` 는 id 마다이고 거절된 id 의 body 는 실행하지 않음. `BulkRelations` 는 쌍의 두 끝마다이고 거절된 끝이 있는 쌍은 실패 |
| `ScopeEachRequirement` | 읽기만. `ScopeEach`. 부모마다 따로 scope 로, 하위 종류의 READ 로 판정. 거부된 부모는 에러가 아니고 목록은 `Empty` 이며 나머지는 읽음(`ReadUnder` 는 부모 하나의 경우이고 부모가 없거나 둘 이상인 scope 는 InvalidInput). body 는 통과한 parent 를 `Granted.Scopes` 에 담아 한 번 실행하고 조건은 거기서만 옴. parent 를 두 번 적으면 `InvalidInput`, parent 가 없으면 빈 결과 |
| `NestedRequirement` | 읽기만. `Bulk`. 부모마다, 끝마다. `ReadNestedSessions` 와 `ReadNestedReadable` 는 끝(session, ingress)을 id 로 판정하지 않고 statement 의 조건으로 판정. 허용된 parent 아래 row 의 `Targets` 를 판정(superadmin 은 생략, monitor 는 READ 에서 생략)하고 body 는 읽을 수 있는 끝으로 한 번 실행 |
| `ReadReadable` 의 `rbac.BulkOp` | 부모 scope 가 없는 최상위 검색에서 호출자가 READ 를 가진 entity. superadmin 과 monitor 는 `Gate.Unrestricted` 로 전체를 읽고, 그 밖의 호출자는 `Candidates` 중 `Gate.Bulk` 가 허용한 id 만 읽는다. 읽을 수 있는 entity 가 없으면 거부가 아니라 빈 결과이다. `Candidates` 는 크기가 제한된 집합이어야 한다(gate 가 모두 판정한다). 큰 table 은 id 를 page 로 나눠 읽고 검색의 필터로 좁힌다 |
| `Authorize` 의 `Candidates` | `Requirement` 가 거부되면 하나씩 판정하는 후보. `MaxDecided` 를 넘으면 `InvalidInput`(`OverDecided` 를 정한 경우 그 오류), `MaxAllowed` 를 넘으면 `MaxAllowed+1` 개에서 멈추며 호출하는 쪽이 넘었음을 확인한다 |
| `Authorize` 의 `SecondAuthorizer` | 다른 entity 타입의 두 번째 `Requirement` 와 `Candidates`. 같은 transaction 에서 판정해 `Readable.Second` 에 담는다. 판정할 것이 없으면 `Second` 가 nil 을 반환한다. `checktx` 아래에서는 호출하지 않고 두 번째 타입도 전체를 허용한다(로그, 지표 조회의 deployment) |

- `Referencer.References()` 는 주 요구 다음에 판정할 요구를 추가한다(세션이 참조하는 image 의 READ, 입력이 정한 field 의 superadmin). 하나라도 거부되면 호출이 거부된다. 로그인 전 읽기는 `pipeline.ReadPublic`(actor 도 gate 도 없음)이고, 요청에 답하는 읽기는 public scope 만 읽으며 row 는 public singleton 을 scope 로 고정한 `PublicSearch` 로 읽는다. 예외는 component token 으로 증명한 수집기의 지표 대상 조회이며, 이 `ReadPublic` 은 public 범위 밖의 agent, kernel 을 반환한다. acting user 없는 서버의 읽기와, operation 의 요구나 참조를 정하기 위한 앞선 읽기도 `ReadPublic` 이다. 로그인 전 읽기의 경로는 method 와 `/api` 를 붙인 전체 경로로 entity 의 slot 의 `openPaths()` 에 적고 `newHandler` 가 인증 없이 연다(`middleware.Open(...).Except(Authenticate)`). 인코딩된 경로는 인증한다. field 소유자 거부는 감사에 거부로 남고, any-of 쓰기는 통과한 선택지의 모양으로 남는다. 사용법은 `store/api/pipeline/AGENTS.md`.
- 누구에게나 공개하는 목록(metric preset, data source 이름 등)의 읽기는 `pipeline.ReadSignedIn`, `ReadSignedInBulk` 입니다. actor 가 있으면 통과하고 권한 그래프와 audit entry 가 없습니다. 표준 동작(get, bulk get, 검색)은 `standard.SignedInGet`, `SignedInBulkGet`, `SignedInSearch` 를 거칩니다. 소유자, scope, 권한 타입이 없는 목록에만 사용합니다. 목록이 아닌 전역 값(BEP-1108)의 읽기도 `ReadSignedIn` 입니다.
- `rbac.Permission` 은 권한 비트입니다. `Requirement` 는 동작(비트를 담은 `Operation`)과 그 비트가 필요한 대상을 함께 담습니다.

| Requirement (`domain/rbac`) | 쓰기의 감사 row (`action_kind`) |
|---|---|
| `SingleRequirement` | id 의 row 하나(`single_entity`) |
| `GlobalRequirement` | `AuditTargets` 의 entity 마다 하나, 없으면 operation 의 entity type 을 적고 entity 가 없는 row 하나(`global`) |
| `ScopeRequirement` | `AuditTargets` 의 entity 마다 하나, 없으면 entity 없는 row 하나. 모든 row 가 모든 scope 를 적음(`scope`) |
| `RelationRequirement` | entity 와 type 이 없는 row 하나, 각 끝을 scope 로 한 번씩(`relation`) |
| `MembershipRequirement`(`Join`, `Leave` 만) | member 마다 하나, 모든 row 가 프로젝트를 scope 로(`membership`) |
| `BulkRequirement` `BulkEntities` | id 마다 하나, action id 하나, id 마다 savepoint(`bulk`) |
| `BulkRequirement` `BulkRelations` | 쌍마다 entity 와 type 이 없는 row 하나, 두 끝을 scope 로(`relation`) |

읽기 전용 requirement(`FieldRequirement`, `FieldOwnerCandidatesRequirement`, `MonitorReadRequirement`, `ScopeEachRequirement`, `NestedRequirement`)는 감사 row 를 남기지 않습니다.

- 이 requirement 밖의 gate 형태(여러 requirement 중 하나, reference, field 의 superadmin gate, id 만으로 참조하는 field row, 로그인 전 읽기)는 [AGENTS.md](AGENTS.md) 에 있습니다.
- `FieldRequirement` 가 읽는 row 는 owner 보다 오래 남습니다(`transition_history`). 그래서 owner 에 node 가 없어도 되고, owner 가 purge 된 경우 row 의 global read 로 통과합니다. `store/api/history` 가 owner 하나로 사용합니다.

## 감사 항목은 savepoint 밖에서 기록한다

- 쓰기는 gate 와 body 를 savepoint 안에서 실행하고, 감사 항목은 같은 트랜잭션의 savepoint 밖에 기록합니다. 거절이나 실패는 항목을 commit 한 후 에러를 반환합니다. 기록에 실패하면 전부 rollback 하고 그 에러를 반환합니다.
- acting user(`requestctx.ActingUser`)가 없는 context 는 gate 전에 `Unauthorized` 이고 항목이 없습니다. request id 나 client address 가 context 에 없으면(`internal/domain/requestctx`) 에러이고 아무것도 실행하지 않습니다.
- gate 의 `Forbidden` 만 거절(`denied`)입니다. gate 나 body 의 다른 에러는 실패(`error`)입니다.
- 대상이 entity id 가 아닌 `Writer` 는 `pipeline.AuditDetailer`(`AuditDetail() string`)를 구현합니다. detail 은 그 실행의 모든 항목 설명 끝에 ` (<detail>)` 로 붙습니다.

## assembly 가 pipeline.Env 를 한 번 만든다

- entity store 는 assembly 가 한 번 만든 `pipeline.Env` 를 `Deps.Pipeline` 으로 받고 `db.Pools` 를 갖지 않습니다. `New` 는 사용하는 `Env` 의 값이 없으면 에러를 반환합니다.
- `Env.Pools` 는 모든 쓰기가 사용하는 primary pool 과 선택인 standby pool 을 가집니다.
- 읽기는 `ReadTarget()` 으로 `db.ReadTarget` 을 선언하고(zero 값은 `ReadPrimary`) `requestctx.WritePositionsFrom` 의 위치로 `Pools.Pick(target, positions)` 에서 실행합니다. 위치가 없는 요청은 primary 에서 읽습니다.

## 프로젝트 소속은 Join, Leave, Roster 가 쓴다

- store 는 `MembershipChange` 를 구현합니다. requirement 와 `Admit` 이며, `Admit` 은 프로젝트가 받지 않는 것을 거절하고 받는 member 를 반환합니다.
- join 은 프로젝트가 갖지 않은(`graph.DirectMembers`) 허용된 member 에게 READ 로 제한한 프로젝트 share(`graph.ResetShare`), 프로젝트의 활성 auto_assign role, 지정한 role 을 줍니다.
- 이미 가진 member 는 그대로 둡니다. resource group 만 공유하는 사용자는 member 가 아닙니다. 지정한 role 이 프로젝트의 활성 role 이 아니면 `NotFound` 입니다.
- project 에 대한 `Join`, `Leave`, `Roster.Enroll` 은 `graph.DirectMembers` 로 member 를 읽습니다. project 는 자원 그룹을 govern 하고 자원 그룹은 연결된 사용자를 가지므로, `graph.Reached` 는 가입하지 않은 그 사용자도 셉니다.
- 그 밖의 scope 에 대한 `Roster.Enroll` 은 `graph.Reached` 로 읽습니다. domain 의 project 가 가진 사용자는 domain 의 member 입니다.
- `Roster.EnrollMembers` 는 member 를 읽지 않습니다. 트랜잭션이 방금 만든 scope 에 쓰며, 그런 scope 에는 남겨 둘 사용자가 없습니다.
- leave 는 허용된 member 를 disown 하고(`graph.Disown`) 프로젝트의 role 을 모두 회수합니다. 두 번 적은 member 는 한 번 세고, member 가 없는 join 은 gate 후 아무것도 반환하지 않습니다.
- 로그인의 소속 동기화(`useridentity`)는 로그인 트랜잭션 안에서 실행하므로 각자 트랜잭션을 여는 `Join`, `Leave` 를 호출할 수 없습니다. `Roster.Enroll` 은 `Join` 이, `Roster.Withdraw` 는 `Leave` 가 쓰는 것을 씁니다.
- 동기화 query 는 `Admit` 이 남기는 것(사용자 domain 의 general, ready 프로젝트)을 남기고 자기 instance 로 표시한 소속만 변경합니다.
- 소속에 따라 `role_user_relations` 를 쓰는 query 는 `pipeline/queries.sql` 밖에 두지 않습니다. `roster.go` 와 `membership.go` 가 호출합니다. graph row 는 `graph.Writer` 가 씁니다.

| `Roster` method | 용도 |
|---|---|
| `Enroll` | 사용자가 scope 에 들어옴 |
| `EnrollMembers` | 트랜잭션이 방금 만든 scope 에 여러 사용자가 고정된 statement 수로 들어옴 |
| `Withdraw` | 사용자가 나감: scope 가 사용자를 더 갖지 않고 scope 의 role 을 모두 회수 |
| `GrantScopeRoles` | 사용자가 share 없이 소유 scope 의 auto_assign role 을 받음 |
| `MoveUser` | 사용자의 domain 변경: scope 들이 사용자를 가진 것을 옮김 |

- 이전 domain 의 개인 프로젝트와 owner role, 그 domain 프로젝트의 share 와 role 은 `MoveUser` 후에도 남고 호출자가 처리합니다.
- `association_groups_users` 는 Python manager 처럼 쓰지 않습니다. scope read 의 used_by 확인은 아직 없습니다.

## 쓰기는 audit 항목의 대상을 정한다

- field 를 만드는 쓰기(error log)의 감사 대상은 요구 조건의 owner 하나이다. 성공한 쓰기(단건, 일괄의 항목)의 감사 기록은 대상마다 1건이므로 `AuditTargets` 로 같은 대상을 다시 알려도 기록이 늘지 않는다.
- 묶음 쓰기의 항목이 본문에서 알게 된 대상(다른 항목의 표시를 푼 storage)을 audit 에 남기려면 BulkWriter 가 `pipeline.BulkAuditTargeter` 를 구현한다. 단건 쓰기의 `AuditTargeter` 와 같이 항목의 audit 대상에 더해지고, `bulk_test.go` 가 이를 시험한다.

## gate 판정이 없는 쓰기는 전용 진입점으로 실행한다

- 요청자가 없고 호출자가 본문에서 스스로 증명하는 변경(webhook 의 secret, 또는 `manager seed apply`, `manager token issue` 의 DB 접근)은 `pipeline.WriteAsWorker` 로 실행합니다. gate 판정과 audit entry 가 없고 actor 는 worker 이며 history row 가 흔적입니다. 증명은 `pipeline.ReadPublic` 으로 먼저 읽고 맞은 때만 씁니다. manager 명령은 DB 접근이 증명이라 먼저 읽을 증명이 없습니다. 로그인 경로에서 v1 이 저장한 값으로 확인한 비밀번호의 재저장(`store/api/login` `RehashPassword`)도 `pipeline.WriteAsWorker` 이며, history row 를 쓰지 않습니다.
- 로그인 실패 횟수는 로그인한 사용자의 TOTP 변경에서도 `pipeline.WriteAsWorker` 입니다. 거부된 변경은 되돌려지므로 횟수는 별도 트랜잭션으로 commit 해야 합니다.
- 권한 판정이 없는 진입점을 호출하는 store 함수는 `tools/lint/rules/ungatedentry_exceptions.go` 에 이유와 함께 적고, `bai` 분석기 `ungatedentry` 는 목록에 없는 사용(호출이나 값)과 더는 쓰지 않는 항목을 거부합니다. 받은 body 를 진입점에 전달하는 함수는 `forwards` 로 적고, 그 호출자도 적습니다. struct field 에 담은 body 는 분석기가 찾지 못합니다.

## pipeline 의 subtest 는 DB 를 함께 쓴다

- `pipeline` 테스트 함수의 하위 테스트는 harness 마다 schema 하나를 두고 DB 하나를 함께 사용한다. 하나씩 실행하며, harness 는 생성 뒤에 추가된 `audit_logs` row 를 자기 것으로 본다. migration 된 테이블의 모든 row 를 검사하거나 DB 를 변경하는 검사는 DB 를 따로 만든다.
