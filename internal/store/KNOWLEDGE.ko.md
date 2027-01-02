# store 패키지 배치

> 층 구조도: [implementation](../../docs/architecture/code/implementation.ko.svg)

store 는 쓰는 서버로 나뉩니다. Manager api 만 쓰는 패키지는 `store/api`, Manager worker 만 쓰는 패키지는 `store/worker`, 두 서버가 같이 쓰는 패키지는 `store/common` 에 둡니다.

## package 하나의 내용은 그 package 의 문서에 있다

| 문서 | 내용 |
|---|---|
| [`api/pipeline`](api/pipeline/KNOWLEDGE.ko.md) | `store/api/pipeline` 이 API 서버의 읽기와 쓰기를 실행하는 방식을 다룹니다. |
| [`api/search`](api/search/KNOWLEDGE.ko.md) | entity store 가 정렬과 filter field 를 선언할 때 `store/api/search` 의 요구 사항입니다. |
| [`api/standard`](api/standard/KNOWLEDGE.ko.md) | `store/api/standard` 가 entity 의 공통 동작을 실행하는 방식입니다. |
| [`api/deployment`](api/deployment/KNOWLEDGE.ko.md) | API 서버와 worker 의 deployment, deployment group store 를 다룹니다. |
| [`api/resourcegroup`](api/resourcegroup/KNOWLEDGE.ko.md) | resource group 의 purge, update, search 를 다룹니다. |
| [`api/appconfig`](api/appconfig/KNOWLEDGE.ko.md) | app config 의 entity 셋을 담은 package 입니다. |
| [`api/errorlog`](api/errorlog/KNOWLEDGE.ko.md) | error log 의 store 입니다. |
| [`api/containerregistry`](api/containerregistry/KNOWLEDGE.ko.md) | container registry server 와 namespace 의 store 를 다룹니다. |
| [`api/image`](api/image/KNOWLEDGE.ko.md) | images table 의 쓰기를 다룹니다. |
| [`api/recipe`](api/recipe/KNOWLEDGE.ko.md) | recipe store 와 purge 후 recipe 에 남는 것을 다룹니다. |
| [`api/user`](api/user/KNOWLEDGE.ko.md) | user 의 생성과 update 를 다룹니다. |
| [`api/history`](api/history/KNOWLEDGE.ko.md) | API 서버의 history 조회를 다룹니다. |
| [`api/sessiontemplate`](api/sessiontemplate/KNOWLEDGE.ko.md) | session template 의 purge 와 update 를 다룹니다. |
| [`api/login`](api/login/KNOWLEDGE.ko.md) | 로그인 경로와 로그인 실패 기록을 다룹니다. |
| [`api/artifactstorage`](api/artifactstorage/KNOWLEDGE.ko.md) | artifact storage 의 default 표시를 다룹니다. |
| [`api/authprovider`](api/authprovider/KNOWLEDGE.ko.md) | login method instance 의 store 입니다. |
| [`api/metricchart`](api/metricchart/KNOWLEDGE.ko.md) | metric chart 쓰기의 lock 을 다룹니다. |
| [`worker/domain`](worker/domain/KNOWLEDGE.ko.md) | domain purge 의 worker store 입니다. |
| [`worker/agent`](worker/agent/KNOWLEDGE.ko.md) | execution environment 의 보고가 agent 를 변경하는 방식입니다. |
| [`worker/session`](worker/session/KNOWLEDGE.ko.md) | session 배치와 deployment 의 replica session 을 다룹니다. |
| [`common/db`](common/db/KNOWLEDGE.ko.md) | `store/common/db` 의 오류 변환입니다. |
| [`domain/errcode`](../domain/errcode/KNOWLEDGE.ko.md) | store 가 응답하는 `domain/errcode` 의 코드입니다. |
| [`common/migrate`](common/migrate/KNOWLEDGE.ko.md) | `store/common/migrate` 가 migration 을 적용하고 main 의 DB 를 이어받는 방식입니다. |
| [`common/runtimeobject`](common/runtimeobject/KNOWLEDGE.ko.md) | 대상의 외부 객체 기록을 다룹니다. |
| [`common/devicecount`](common/devicecount/KNOWLEDGE.ko.md) | agent 의 device 읽기를 다룹니다. |
| [`common/ingressclaim`](common/ingressclaim/KNOWLEDGE.ko.md) | ingress 와 ingress frontend 의 쓰기를 다룹니다. |
| [`common/ingressaddress`](common/ingressaddress/KNOWLEDGE.ko.md) | ingress frontend 주소의 읽기를 다룹니다. |
| [`common/ingressuse`](common/ingressuse/KNOWLEDGE.ko.md) | default ingress gateway group 의 사용 허용을 다룹니다. |
| [`common/groupcluster`](common/groupcluster/KNOWLEDGE.ko.md) | resource group 의 cluster 와 그것이 제한하는 배치를 다룹니다. |
| [`common/schema`](common/schema/KNOWLEDGE.ko.md) | 생성한 table 의 column 상수와 id 타입을 다룹니다. |
| [`api/useridentity`](api/useridentity/KNOWLEDGE.ko.md) | 로그인이 쓰는 store 입니다. |
| [`api/ingressgatewaygroup`](api/ingressgatewaygroup/KNOWLEDGE.ko.md) | ingress gateway group 의 relation 과 default 를 다룹니다. |
| [`api/ingressgateway`](api/ingressgateway/KNOWLEDGE.ko.md) | ingress gateway 쓰기의 lock 을 다룹니다. |
| [`api/ingressfrontend`](api/ingressfrontend/KNOWLEDGE.ko.md) | ingress 의 읽기와 session app 의 생성을 다룹니다. |
| [`api/entityshare`](api/entityshare/KNOWLEDGE.ko.md) | share offer 의 lock 을 다룹니다. |
| [`api/entityext`](api/entityext/KNOWLEDGE.ko.md) | entity extension 활성 상태의 쓰기를 다룹니다. |
| [`api/clientipmasking`](api/clientipmasking/KNOWLEDGE.ko.md) | client 주소의 가림 처리를 다룹니다. |
| [`api/retentionpolicy`](api/retentionpolicy/KNOWLEDGE.ko.md) | 보존 기간의 저장 형태를 다룹니다. |
| [`api/entitylabel`](api/entitylabel/KNOWLEDGE.ko.md) | label 의 쓰기를 다룹니다. |
| [`api/auditlog`](api/auditlog/KNOWLEDGE.ko.md) | audit log 의 읽기를 다룹니다. |
| [`api/metricpreset`](api/metricpreset/KNOWLEDGE.ko.md) | category 아래 preset 목록을 다룹니다. |
| [`api/executionenvironment`](api/executionenvironment/KNOWLEDGE.ko.md) | execution environment 의 column 타입을 다룹니다. |
| [`api/network`](api/network/KNOWLEDGE.ko.md) | network 의 column 을 다룹니다. |
| [`api/devicemodel`](api/devicemodel/KNOWLEDGE.ko.md) | device model 참조를 다룹니다. |
| [`api/session`](api/session/KNOWLEDGE.ko.md) | API 서버의 session 생성, 읽기, app 요청을 다룹니다. |
| [`worker/storageproxy`](worker/storageproxy/KNOWLEDGE.ko.md) | Storage Proxy 의 worker store 입니다. |
| [`worker/vfolder`](worker/vfolder/KNOWLEDGE.ko.md) | vfolder 의 user directory 를 다룹니다. |
| [`domain/artifact`](../domain/artifact/KNOWLEDGE.ko.md) | artifact revision 과 model 의 import 입니다. |
| [`worker/periodic/gatewayauth`](../worker/periodic/gatewayauth/KNOWLEDGE.ko.md) | Gateway 의 ext_authz 설정입니다. |

## 세 갈래는 서로 import 하지 않는다

![store 패키지](docs/layers.ko.svg)

| 경로 | 패키지 | 쓰는 쪽 |
|---|---|---|
| `store/api/<entity>` | entity store. entity 마다 패키지 하나 | `manager/app` |
| `store/api/standard` | BEP-1086 표준 동작의 공통 구현 | `store/api/<entity>` |
| `store/api/pipeline` | read, write middleware(`ReadUnder` 는 `ReadScopeEach` 를 거침, `ReadReadable` 은 호출자가 읽을 수 있는 row 를 읽음, `ReadNestedReadable` 은 부모 아래에서 row 마다의 READ 를 조건으로 읽음, `Authorize` 는 외부 저장소 조회(지표 조회)를 판단하고 필요한 것을 같은 transaction 에서 읽음). `checktx.With` 는 read 가 DB 없이 입력만 만들고 검사하게 하며 한 요청의 첫 검색 statement 까지만 본다. `LoginSessionOnly`, `OwnRowsOnly` writer 의 gate 는 인증 방법, row 소유자도 확인한다. 인증 방법은 `requestctx.Actor.Method` 에서 읽는다 | `standard`, `store/api/<entity>` |
| `store/api/search` | 조건 조회, 집계. 조건은 `Int`, `Numeric`, `ArrayAny`, `NotOrNull`, `IntNullable`, `NumericNullable`, `TimeNullable`(NULL 을 허용하는 column 의 `Int`, `Numeric`, `Time`: 부정 연산자는 NULL row 를 포함) 등, scope 는 column 이나 다른 table 을 거치는 `ScopeLinks`, 집계 묶음은 `BoolGroup` 등. 관계 필터(`query.Relation`: `some`, `every`, `none`, `exists`)는 store 마다 변환을 복사하지 않고 `Link` 로 등록한 `search.Relation` 이 to-many, 두 단계, to-one, 같은 table 을 두 번 지나는 경로(link 마다 table alias)를 조건으로 만든다. `WithDefault` 는 `some`, `every`, `none`(그 모드의 필터로 정함)과 `exists` 마다 관련 row 의 기본 조건을 더한다. `Match` 는 enum column 에 쓰지 않고, NULL 허용 column 은 `MatchNullable` 을 쓴다. row 하나가 여러 row 에 이를 수 있는 문자열 column 은 `MatchReached` 를 쓴다. 부정 연산은 `ArrayAny` 와 달리 이르는 row 전체에 대한 긍정 연산의 부정이다. 부모가 소유하지 않는 row 의 relation 은 scoped 검색과, 부모 하나의 READ 로 판정하고 `searcher.Global` 로 읽는 검색에서 `Link.Where` 로 읽을 수 있는 id 만 남긴다. 전역 READ 가 필요한 검색은 제한하지 않는다. 관련 row 의 조건을 `Reach` 로 감싸는 store 는 `Cond.IsZero` 가 아닌 조건만 감싸 `OR`, `NOT` 아래의 빈 조건이 거부되게 한다 | `standard`, `store/api/<entity>` |
| `store/api/pipeline` `ReadStream`, `store/api/search` `GlobalStream`, `ScopedStream`, `standard.GlobalExport` | search 의 CSV export. 같은 search 의 gate, 개수와 page 없는 순회(search 와 같은 `checktx.Reached` 표시 아래에서 statement 를 만든다), row 를 보내고 flush 한 뒤 audit 항목 하나(read 가 남기는 유일한 audit 항목)(commit 과 audit 항목만 시간 상한과 무관하게 실행)(`internal/KNOWLEDGE.md`) | `store/api/<entity>` |
| `store/api/rbac`, `audit`, `writepos` | gate, audit 기록, write position | `pipeline` |
| `store/api/entityext` | entity extension 의 활성 상태, 그 NOTIFY 와 다시 읽기 | `manager/app` |
| `store/api/datasource`, `store/worker/datasource` | data source(`data_sources`). API server store 는 관리 동작(생성, 조회, 검색, 수정, purge)과 agent 의 link, unlink 를 gate, audit 과 함께 실행한다. data source 는 권한 타입이 없어 쓰기는 superadmin, 읽기는 superadmin 과 monitor 만 통과한다. 기본 data source 의 `EnsureDefault`, `Default` 는 gate, audit 이 없고, API server store 는 `pipeline.ReadPublic` 과 `WriteAsWorker` 로, worker store 는 pool 에서 실행한다. worker store 의 `NodeLinks` 는 실행 환경의 노드별 data source 를 secret 과 함께 읽는다 | `manager/app`, `worker/app` |
| `store/worker/<entity>` | worker store | `worker/app` |
| `store/worker/lease`, `listen`, `history` | worker 가 같이 쓰는 lease, 깨우기 알림 수신, 실패 기록. `listen` 의 `Options.Validate` 는 `New` 와 같은 검사이고 `worker/app` 이 설정을 검사할 때 사용한다 | `worker/app` |
| `store/common/row` | 생성과 purge 문장 (graph 포함) | 두 서버 |
| `store/common/graph`, `history`, `wakeup` | 권한 graph, 전이 기록, 깨우기 | 두 서버 |
| `store/common/readable` | 사용자의 권한 bit 로 row 를 거르는 SQL 조건과 사용자가 가진 id 조회 | `store/api/rbac`, `store/worker/revisioncontent` |
| `store/common/db`, `schema`, `migrate` | pool, 트랜잭션, LSN, 에러 변환, 테이블, migration | 두 서버 |
| `store/common/secretcol` | `secret` column 을 `domain/secret`(BEP-1065 저장 형식)으로 암호화, 복호화. `Config` 는 `secret-encryption` 설정이고 pool 을 만든다. 파일은 `secretcol/secretfile` 이 읽는다. `NewRowBound` 는 login secret(`user_identities.refresh_token`, `login_sessions.id_token`, `login_challenges.carry`)의 associated data 에 row id 를 넣어(`<table>.<column>#<row id>`) 다른 row 로 옮긴 값이 복호화되지 않게 한다(`user_identities.refresh_token` 은 저장된 값이 읽은 값과 같을 때만 교체한다) | `store/api/<entity>` |

- depguard 는 `store/api` 와 `store/worker` 사이의 import 를 금지하고, `store/common` 의 위쪽 import 를 금지합니다.
- `api` 와 `worker` 는 BEP-1084 의 컴포넌트 이름(Manager api, Manager worker)입니다.
- worker store 는 자기 sqlc 쿼리를 씁니다. 두 서버가 같아야 하는 생성, purge, graph, 전이 기록은 `store/common` 을 호출합니다. 자식 row 를 삭제하는 purge 는 `DELETE ... RETURNING` 으로 id 를 받아 각각 `Teardown` 을 호출합니다.

## common 은 두 서버가 같게 써야 하는 쓰기와 DB 기반을 담는다

| 패키지 | 하는 일 | api | worker |
|---|---|---|---|
| `row` | 생성, purge 문장. 행과 graph 노드, 미리 만든 역할을 한 번에 씀 | 생성, 관계 link, unlink | purge |
| `graph` | 권한 graph 의 노드와 관계 쓰기 (`Provision`, scope 의 type 과 scope type 이 다른 preset 의 `ProvisionPresetRole`, `Teardown`, `Govern`, `Share`) | 관계 변경 | purge 의 teardown |
| `history` | 전이 기록 쓰기. 전이하지 못한 시도의 같은 실패가 반복되면 대상의 마지막 state 변경 이후 그 phase 의 마지막 실패 row 의 `attempts` 를 올림 | desired state 요청, soft delete, restore | 전이 성공, 실패 |
| `wakeup` | 쓰기 후 entity 종류를 NOTIFY | 보냄 (커밋 후, 자기 연결) | LISTEN 연결로 받음 |
| `db` | pool, 트랜잭션, standby 선택, LISTEN 연결, 에러 변환 | 모두 | standby 선택 제외 |
| `schema` | 생성된 테이블, 열 타입 | 모두 | 모두 |
| `sql` | 모든 store 의 `queries.sql` 생성 줄과 sqlc 검사 테스트 | 없음 | 없음 |
| `plan` | `EXPLAIN (FORMAT JSON)` 결과 읽기. Seq Scan 검사가 사용 | 없음 | 없음 |

- `row`, `graph`, `history`, `runtimeobject`, `devicecount`, `replicaallocation`, `ingressclaim`, `ingressaddress` 는 호출한 쪽의 트랜잭션 안에서 실행합니다. 트랜잭션을 직접 열지 않습니다. `worker/volumeusage` 는 사용량 작업의 runtime object 를 작업 기록과 같은 트랜잭션에서 만들고 삭제합니다. `wakeup` 은 커밋 후 primary pool 의 자기 연결로 보냅니다.
- API 서버(`internal/api`, `internal/manager`, `internal/store/api`)는 `pipeline` 으로만 데이터베이스에 접근합니다. 그 밖에서 `pgx.BeginFunc`, `pgx.BeginTxFunc` 와 트랜잭션을 열거나 쿼리를 보내는 `pgxpool.Pool` method 는 forbidigo 가 거부합니다. 기동 때 singleton 읽기, 쓰기 위치 읽기와 커밋 후 기록, 깨우기 전송, entity extension 상태의 전송(채널 `entity_extensions` 의 `wakeup.Notifier`)은 pool 에서 sqlc 쿼리를 실행하는 예외입니다. test 파일과 test support 패키지(이름이 `test` 로 끝나는 디렉터리)도 이 규칙 밖입니다. `pipeline` 밖의 API 서버 store(`internal/store/api`)는 `db.Pools` 에서 pool 을 꺼내지 않습니다(forbidigo `db.Pools.Primary`, `Standby`, `Pick`). gate 없는 읽기는 `pipeline.ReadPublic`, acting user 없는 쓰기는 `pipeline.WriteAsWorker` 이고, entity extension 상태 읽기(`entityextstore.Store.Reload`)도 같습니다. 두 함수를 호출하는 store 함수는 `bai` 분석기 `ungatedentry` 의 목록에 이유와 함께 적습니다.
- `users.email_ownership_verified` 는 사용자가 이메일 주소를 소유하는지를 저장하고, `users.email_verified` 는 `MayLogin` 이 읽는 값입니다. `create` 정책의 첫 로그인은 IdP 가 보낸 값을 저장하고, IdP 가 계정의 주소를 확인한 이후 로그인과 연결, superadmin 의 주소 변경은 참으로, 그 밖의 관리자의 주소 변경은 거짓으로 변경합니다(대소문자만 변경한 경우는 유지). superadmin 이 만든 사용자는 참, 그 밖의 관리자가 만든 사용자는 거짓이며, superadmin 만 `createUser`, `updateUser` 의 `emailOwnershipVerified` 로 정합니다. 확인 안 됨인 계정의 이메일 연결은 외부 신원이 있으면 거부하고, 없으면 비밀번호, TOTP key, SSH key, 세션, 토큰을 없애면서 참으로 변경합니다. 이메일로 받은 공유의 수락과 거부는 두 column 을 모두 요구합니다.
- common 안에서 `graph` 를 호출하는 패키지는 `row` 뿐입니다.
- worker 의 작업은 `leases` 를 직접 읽지 않는다. 되돌릴 수 없는 쓰기 직전의 lease 확인은 `store/worker/lease` 의 `Held` 로 한다. term 은 보지 않는다.
- 검색의 기본 순서는 `created_at DESC` 입니다. 사람이 `rank` 칼럼으로 순서를 정하는 엔티티(metric chart, deployment revision preset, runtime variant preset)와 category 아래의 metric preset 목록은 정한 순서가 목적이므로 `rank ASC` 가 기본입니다.
- 다른 row 의 변경과 경쟁하면 안 되는 쓰기는 그 row 를 `FOR KEY SHARE`(label 대상의 `virtual_entities` node) 나 `FOR UPDATE`(target type 과 label 을 검사하기 전의 metric preset row) 로 읽는다.
- 모델 스토어 프로젝트 생성은 domain row 를 `FOR NO KEY UPDATE` 로 읽고, 사용자 생성은 모델 스토어 프로젝트를 읽기 전에 `FOR SHARE` 로 읽으므로 서로를 빠뜨리지 않습니다. 이 잠금은 외래 키 검사의 `FOR KEY SHARE` 를 차단하지 않습니다.
- 모든 id 의 owner 가 없는 bulk get 은 `ReadBulk` 를 호출하지 않고 id 마다 Forbidden 실패로 답한다(`ReadBulk` 는 빈 item 목록을 거부한다). 정렬을 제공하는 entity 의 store 테스트는 `searchtest.CheckOrderIndexes` 를 order map 전체에 호출하고 뺀 정렬이 없다. 이 검사는 Seq Scan 만 보며, `0057_order_indexes.sql` 이 index 가 없던 정렬 field 에 `(column, id)` index 를 두고, 양방향에서 NULL 을 뒤로 보내는 nullable column 에는 `(column DESC NULLS LAST, id DESC)` 도 둔다.
- 두 엔티티만 잇는 table 은 두 id 를 primary key 로 쓰고 `id` column 이 없다(`image_resource_limits`, `agent_deployment_relations`).
- worker 가 외부 runtime 에 보내는 요청은 `notification_deliveries`, `agent_image_purges` 처럼 `status`(`pending`, `succeeded`, `failed`) 하나를 가진 요청 row 로 저장한다. API 서버가 pending row 를 넣고 worker 가 한 번만 끝낸다(`WHERE status = 'pending'`). `agent_image_purges` 는 외부 runtime 이 없는 worker 도 요청을 failed 로 끝낸다.

## pipeline 은 본문 앞뒤에 단계를 실행한다

단계와 요구 사항은 [pipeline 문서](api/pipeline/KNOWLEDGE.ko.md)에 있습니다. API 서버 store 의 여러 package 에 걸친 배경은 [store/api 문서](api/KNOWLEDGE.ko.md)에 있습니다.

## 읽을 수 있는 session 과 ingress 의 조건

- 목록 statement 가 session 을 요청자의 READ 로 거를 때는 `search.ReadableSession` 조건(`rbacstore.ReadableSQL`)을 씁니다. 모든 session 을 읽는 사용자(`Gate.Unrestricted`)는 조건이 없습니다.
- `SelfOnly` 연산은 gate 에서 본인과 superadmin 으로 좁히며, 대상은 사용자 자신이거나 field 의 소유자입니다. 목록 조건은 없습니다.
- ingress 나 그 field 를 요청자의 READ 로 거를 때는 `search.ReadableEntity` 조건(`pipeline.ReadNestedReadable`)을 씁니다. ingress id 를 먼저 읽지 않습니다. 프로젝트가 소유한 ingress 는 `search.OwnedBy` 로 고르며 공유받은 것은 빠집니다.
- 권한 규칙은 `SelectGrantedBits` 와 `ReadableSQL`(`store/api/rbac/readable.go`) 두 곳에 있습니다. sqlc query 는 검색 틀의 조건에 넣을 수 없어서이며 둘은 함께 수정합니다. `TestReaderOwned` 가 모든 case 에서 두 결과를 대조합니다.

## API 는 capability 묶음으로 store 를 호출한다

![interface 와 구현체](docs/implementations.ko.svg)

`domain/capability` 는 함께 제공하는 동작을 interface 하나로 묶습니다. id 로 대상을 지정하는 동작은 단건과 Partial 을 같은 묶음에 둡니다. 전체 대상 동작(Global)과 scope 안 동작(Scoped)은 다른 묶음입니다.

| 묶음 | 메서드 |
|---|---|
| `Getter` | `Get`, `BulkGet` |
| `Creator` | `Create` |
| `Updater` | `Update`, `PartialBulkUpdate` |
| `SoftDeleter` | `SoftDelete`, `Restore`, `PartialBulkSoftDelete`, `PartialBulkRestore` |
| `Purger` | `Purge`, `PartialBulkPurge` |
| `Linker` | `Link`, `Unlink`, `BulkGet`, `PartialBulkLink`, `PartialBulkUnlink` |
| `GlobalOffsetSearcher` | `GlobalSearch` |
| `ScopedOffsetSearcher` | `ScopedSearch` |
| `GlobalCursorSearcher` | `GlobalCursorSearch` |
| `ScopedCursorSearcher` | `ScopedCursorSearch` |
| `GlobalAggregator` | `GlobalAggregate` |
| `ScopedAggregator` | `ScopedAggregate` |
| `ExtensionSwitcher` | `ListExtensions`, `EnableExtension`, `DisableExtension` |

```go
type GlobalOffsetSearcher[In query.OffsetInput, T any] interface {
	GlobalSearch(ctx context.Context, in In) (query.Result[T], error)
}

type ScopedOffsetSearcher[S query.Scope, In query.OffsetInput, T any] interface {
	ScopedSearch(ctx context.Context, scopes []S, in In) (query.Result[T], error)
}
```

- scoped 동작은 scope 목록을 별도 인자로 받고, global 동작은 받지 않습니다. 입력 struct 는 global 과 scoped 가 같은 타입을 씁니다.
- 입력 타입은 `query` 의 interface(`OffsetInput`, `CursorInput`)로, scope 타입은 `query.Scope`(`Runtime()`)로 제약합니다. scoped 동작은 scope 목록으로 `ScopeRequirement` 를 만들고, `pipeline` 이 빈 목록을 거부합니다. standard 에는 아직 scoped 동작이 없습니다.
- dangling field 는 소유 entity 의 id 들을 scope 로 받고 그 entity 들의 READ 를 검사합니다. 권한 타입은 없습니다(`store/api/history`, `store/api/auditlog` 의 `session_read_test.go`, `store/common/migrate/dangling_field_permissions_test.go`, `full_apply_test.go`).
- `api/<entity>api` 의 interface 는 그 entity 가 제공하는 묶음만 embed 하고, `manager/app` 의 대입이 컴파일 시점에 검사합니다.
- relation 은 relation 마다 store 가 따로 있습니다. entity store 가 relation store 를 돌려주고(`domainstore.Store.Registries`), relation store 가 `Linker` 와 relation 검색을 구현합니다. API 는 entity 와 relation 의 interface 를 따로 받습니다(`domainapi.Stores`).

## entity 는 row interface 한 벌을 구현한다

| 패키지 | interface | 호출하는 쪽 |
|---|---|---|
| `store/api/standard` | `Rows`(id 로 읽기), `Lifetime`(soft delete, restore, purge 요청), `Edit`(update), `Searchable`(search spec, 입력 → 조건), `PublicSearchable`(누구에게나 공개하는 목록의 검색) | standard 의 공통 동작 |
| `store/api/search` | `Scanner`(행 → 값), `ParentKey`(partition 검색 행의 부모) | `Searcher`, `Partitioned` |
| `store/common/row` | `EntityCreator`, `EntityWithRolesCreator`, `FieldCreator`, `DanglingFieldCreator`, `RelationCreator`, `RelationPurger`, `Purger`, `Guard`, `Precondition`, `Conflict` | entity store (api, Create), worker store |

```go
func (s *Store) SoftDelete(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}
```

- entity store 의 공개 메서드는 standard 를 호출하는 한 줄입니다. Create 와 집계는 아직 entity store 가 `pipeline` 과 `row` 를 직접 호출합니다.
- `row.Update` 는 `Updated[T]{Value, Change}` 를 돌려주고, `Change` 는 `Changed`, `Unchanged`, `Missing` 중 하나입니다.
- entity 별 구현체는 `store/api/<entity>` 와 `store/worker/<entity>` 에만 있습니다.
- 행마다 함께 읽는 자식 table(`image_resource_limits`)이 있는 entity 의 전역 검색은 `Searchable` 과 `Filler` 로 구현해 standard 로 실행합니다. 전역이 아닌 검색(scope, public, 부모 아래 목록)은 standard 에 대응하는 함수가 없어 한 page 의 자식 행을 statement 하나로 더 채우는 `pipeline` read 타입입니다.
- 상태가 있는 부모 아래의 자식 row(서버 아래의 container registry namespace)를 생성할 때는 `row.Precondition` 이 부모를 공유 잠금으로 읽는다. 부모가 없으면 not found 이고, purge 가 요청되었거나 진행 중이면 conflict 다.
- 다른 row 의 값(namespace 의 서버 종류)이 필요한 검사는 생성에서는 `row.Precondition` 에서, 수정에서는 `row.Updater` 의 `Update` 에서 같은 트랜잭션으로 그 row 를 읽어 실행한다.
- purge 요청이 있는 entity 의 기본 검색(filter 에 state 가 없으면 `state = ready`)은 `desired_state` 가 `purged` 이고 `state` 가 `ready` 인 row 도 반환한다. worker 가 `purging` 으로 변경하면 결과에서 빠진다.
- 사용자와 project 는 상태가 있어 domain 처럼 delete 하고 worker 가 purge 합니다. 개인 project 의 delete 와, 소유자가 있는 개인 project 의 purge 요청은 update 문이 거부하는 conflict 입니다. user store 는 `Deps` 로 `user.PasswordHasher` 를 받고(`PBKDF2Hasher`: Python manager 와 같은 `pbkdf2_sha256$<rounds>$<salt>$<hash>`, 600000 rounds, 32바이트 salt, hex), 비밀번호 없이 만든 사용자는 `users.password` 를 NULL 로 씁니다. 사용자 create 는 같은 transaction 에서 그 사용자의 개인 project(`project.PersonalName`, project 의 기본 정책)도 만듭니다.
- store 패키지는 함수 타입 필드, 함수 인자, 함수 literal 을 쓰지 않습니다. 이 모듈 밖 함수의 인자만 예외입니다 (`pgx.BeginFunc`, `pgx.CollectRows`).
- filter 의 빈 `AND`, `OR`, `NOT` 목록은 조건을 만들지 않는다. 변환 계층과 store 가 모두 건너뛴다. 정수 column 의 빈 filter(`rank: {}`, `requestStatus: {}`)는 `InvalidInput` 이다.
- 정수 입력(`rank`, `requestStatus`)은 store 에 접근하기 전에 API 변환 계층(`appconfigapi.Rank`, `errorlogapi.RequestStatus`)이 32비트 범위를 검사하고, 범위 밖이면 `InvalidInput` 이다.
- fragment 와 error log 의 scope 검색은 `standard` 에 scope 검색이 없어 `pipeline.Read` 를 직접 호출한다. 전역 검색은 `standard.GlobalSearch` 이고 fragment 는 `Filler` 로 definition 이름을 채운다. fragment 의 scope 검색은 gate 가 통과시킨 `Granted.Scopes` 로 scope 조건과 scope type 조건을 만든다. error log 의 요구(`FieldRequirement`)는 `Granted` 에 scope 를 싣지 않으므로 요구에 쓴 owner 가 검색 조건이다. error log 의 `BulkGet`(GraphQL node loader)은 `BulkFieldOwners` 로 log 의 owner user 를 트랜잭션 안에서 구해 그 READ 를 gate 에 묻는다. 없는 id 는 owner 가 zero `RuntimeID` 이고, owner user 가 없는 log 는 자기 자신(error log 의 field type)이 owner 이다.
- revision 번호가 있는 table(auto generated file, bootstrap script)은 파일 row 를 잠근 뒤 `COALESCE(MAX(revision_number), 0) + 1` 로 번호를 정하고, revision 은 수정하지 않는다.

## worker 도 전이 기록을 남긴다

| worker 동작 | 기록 |
|---|---|
| purge 성공 | lifecycle, success, actor worker |
| purge 실패 | lifecycle, failure, `phase`, `error_code`, `message`. 마지막 state 변경 이후 같은 대상과 phase 의 마지막 row 가 state 와 error_code 가 같은 실패이면 `attempts` 를 올림. 시도의 실패는 `from_state` 와 `to_state` 가 같고, 실패해 전이한 경우는 result 가 failure 인 state row 다 |

- worker 는 조건부 update 나 delete 와 같은 트랜잭션에서 `common/history.Writer.Record` 를 한 번 호출해 묶음의 성공과 실패를 함께 씁니다. 대상 수와 무관하게 성공은 문장 하나, 실패는 문장 세 개(마지막 row 잠금, `attempts` 올리기, 새 row)입니다. 한 번의 호출에서 대상은 한 번만 나옵니다.
- 재시도 횟수와 다음 시도 시각은 그 phase 의 마지막 state 변경 이후 마지막 실패 row 의 `attempts` 와 `updated_at` 에서 읽습니다. 별도 재시도 table 은 없습니다.
- worker store 는 판단하지 않습니다. 결과를 정하는 Step 은 `worker/machines/<entity>` 에 있습니다.
- row 를 삭제하는 전이는 묶음의 row 를 잠근 후, 그 다음 문장에서 하위를 다시 읽고, 남은 row 마다 `common/row.Purge` 로 삭제합니다. 잠금을 기다리는 동안 커밋된 하위는 다음 문장의 새 snapshot 에 보입니다. 같은 문장에서 읽으면 보이지 않아 CASCADE 로 하위가 함께 삭제될 수 있습니다.
- 실패 내용은 Step 이 사실마다 정해 store 동작에 전달하고, store 는 전이하지 못한 row 에 그 내용을 붙여 씁니다. 실패 row 의 `from_state` 와 `to_state` 는 모두 시도할 때의 state 입니다. 하위를 기다리는 row 처럼 실패가 아닌 대기에는 아무것도 쓰지 않습니다(Step 의 결과 `Wait`).
- Step 이 커밋하지 못한 경우(error, panic)와 잘못된 결과를 반환한 경우만 Reconciler 가 `store/worker/history` 로 별도 트랜잭션에서 묶음의 실패를 한 번에 남깁니다. Reconciler 는 `domain/worker.FailureRecord`(대상과 실패)를 전달하고, 기록에 조건은 없습니다.
- worker 의 store 쓰기는 lease term 을 확인하지 않습니다. 예외는 트랜잭션에서 lease row 를 `FOR SHARE` 로 읽는 둘입니다. `store/worker/agent` 의 `ReportFromEnvironment` 는 다른 term 이나 holder 의 쓰기를 거부합니다. `store/worker/deployment` 의 `RecordObservation` 은 다른 term 이나 holder 인 경우 보고의 준비된 replica 를 쓰지 않습니다. `store/worker/lease` 밖에서 `leases` table 을 읽는 곳은 이 둘입니다. `agents.execution_environment_id` 는 `ON DELETE RESTRICT` 라서 agent 가 이름을 지은 환경은 purge 할 수 없습니다. `store/worker/lease` 의 `DeleteRemovedEnvironmentLeases` 는 lease 이름에서 환경 id 를 뽑아 `NOT EXISTS` 가 `execution_environments` 의 primary key 를 사용하게 합니다. lease 이름의 접두사 비교는 `leases` 를 훑으므로 쿼리에 `@sqlc-vet-disable` 을 표시했습니다.
- 강제 이동은 agent 다음 세션을, 배정은 세션 다음 agent 를 잠급니다. 그 agent 를 지정한 pending 세션에서 둘이 교착할 수 있습니다. 데이터베이스가 이동을 끝낸 경우 이동의 transaction 을 재실행해(pipeline 절) 배정 후 성공하고, 배정을 끝낸 경우 배정은 다음 주기에 다시 실행됩니다.
- actor 는 진입점(API 인증 미들웨어, worker)이 context 에 넣고, history 는 context 에서 읽습니다. context 에 actor 가 없으면 에러입니다.
- 사용자와 project 는 소유자가 있다. 도메인의 purge(개인 project 는 소유자인 사용자의 purge)가 `ready` 나 `deleted` 인 하위에 `desired_state` `purged` 를 쓴다. Machine 은 `ready` 인 하위를 `ready` 에서 시작하는 Step `begin_purge` 로 옮기고(`lifecycle.OwnedTransitions`) `deleted_at` 도 기록한다. 도메인과 사용자의 Action `request_children` 이 그 요청을 쓰며 하위마다 `desired_state` history 행을 남기고, purge 는 이름을 가진 하위(`WithChildren`)가 남은 동안 기다린다. project 의 Action `request_children` 은 배포 그룹, 배포, 세션에 종료(`desired_state` `terminated`)를, network 와 vfolder 에 purge 를 같은 history 행과 함께 요청하고 model card 를 삭제한다. `request_children` 는 커밋 후 `wakeup.Notifier` 로 요청을 받은 하위 type 의 Machine 을 깨운다(Machine 의 loop 는 자기 type 만 깨운다).
- purge 는 소유한 하위를 직접 삭제한다: 사용자나 project 의 session group, session template, recipe, vfolder auto mount, auto generated file 은 각자의 node 와 함께(`graph.Teardown`), 사용자의 app config fragment(`virtual_entities` 로 가는 외래 키가 CASCADE 가 아니다)와 keypair, error log 도 삭제한다. bootstrap script 는 외래 키로 행과 함께 사라진다. `WithChildren` 은 다른 엔티티가 purge 하는 하위(deployment, session, vfolder, model card, network, 개인 project)와, 다른 deployment 의 replica group 이 session group 을 참조하는 사용자와 project 를 이름으로 가진다(`replica_groups.session_group_id` 는 RESTRICT).
- `users.resource_policy` 와 `projects.resource_policy` 는 옛 이름 column 이다. `0054_nullable_legacy_policy_columns.sql` 이 둘을 nullable 로 변경했으므로 v2 store 는 채우지 않는다(`users.sudo_session_enabled`, `projects.total_resource_slots`, `projects.allowed_vfolder_hosts` 는 상수로 채운다). 두 column 을 삭제하는 일은 정책 area 의 마지막 migration 이 한다.
- 한 row 의 실패나 거부가 묶음의 나머지를 되돌리면 안 되는 worker store 쓰기(artifact revision 쓰기, replica 와 그 session 생성, artifact registry scan 보고, session 예약과 이동)는 savepoint 안에서 실행한다. 실패한 row 는 되돌리고 실패 내용은 부모나 failure row 에 기록하며 나머지는 커밋한다.
- [BEP-1110](../../proposals/BEP-1110-v2-runtime-interface.ko.md) 은 replica session 을 Deployment 의 Pod 로 대체합니다. 이 문서는 지금 코드를 설명합니다.
- actor 는 요청자와 실행할 사용자를 가진다. 둘은 `X-BackendAI-Act-As` 가 있는 요청(`api/middleware.ActAs`)에서 다르다. history 는 요청자를 기록하고 gate 는 실행할 사용자로 판정한다. user update 는 그런 요청의 비밀번호를 거부한다.
