---
name: store-layout
type: design-rationale
description: store 패키지 배치(api, worker, common), pipeline 단계, capability 묶음, standard 의 행 interface, common/row, 구현체 위치
scope: internal/store
keywords: [store/api, store/worker, store/common, pipeline, standard, capability, row, search, history, purge, stateless entity, row.Conflict, resource group, session template, sqlc-vet-disable]
sources:
  - internal/store/api/audit
  - internal/store/api/entityext
  - internal/store/api/history
  - internal/store/api/pipeline
  - internal/store/api/rbac
  - internal/store/api/search
  - internal/store/api/standard
  - internal/store/api/writepos
  - internal/store/common
  - internal/store/worker/history
  - internal/store/worker/lease
  - internal/store/worker/listen
  - internal/domain/capability
  - internal/domain/errcode
  - internal/domain/gpufit
  - internal/domain/lifecycle
  - internal/domain/query
  - internal/domain/rbac
  - internal/domain/requestctx
  - internal/domain/secret
  - internal/domain/worker
  - proposals/BEP-1084-v2-architecture.md
  - proposals/BEP-1086-v2-api.md
  - proposals/BEP-1086/aggregate.md
  - proposals/BEP-1086/auth.md
  - proposals/BEP-1086/bulk.md
  - proposals/BEP-1086/operations.md
  - proposals/BEP-1086/scoped-writes.md
generated:
  by: claude-code/opus-5.5
  at: 2026-12-13
updated:
  by: claude-code/sonnet-5.6
  at: 2026-12-31
status: draft
---

# store 패키지 배치

store 는 쓰는 서버로 나뉩니다. Manager api 만 쓰는 패키지는 `store/api`, Manager worker 만 쓰는 패키지는 `store/worker`, 두 서버가 같이 쓰는 패키지는 `store/common` 에 둡니다.

## 세 갈래는 서로 import 하지 않는다

![store 패키지](docs/layers.ko.svg)

| 경로 | 패키지 | 쓰는 쪽 |
|---|---|---|
| `store/api/<entity>` | entity store. entity 마다 패키지 하나 | `manager/app` |
| `store/api/standard` | BEP-1086 표준 동작의 공통 구현 | `store/api/<entity>` |
| `store/api/pipeline` | read, write middleware(`ReadUnder` 는 `ReadScopeEach` 를 거침, `ReadReadable` 은 호출자가 읽을 수 있는 row 를 읽음, `ReadNestedReadable` 은 부모 아래에서 row 마다의 READ 를 조건으로 읽음). `checktx.With` 는 read 가 DB 없이 입력만 만들고 검사하게 하며 한 요청의 첫 검색 statement 까지만 본다 | `standard`, `store/api/<entity>` |
| `store/api/search` | 조건 조회, 집계. 조건은 `Int`, `Numeric`, `ArrayAny`, `NotOrNull`, `IntNullable`, `NumericNullable`, `TimeNullable`(NULL 을 허용하는 column 의 `Int`, `Numeric`, `Time`: 부정 연산자는 NULL row 를 포함) 등, scope 는 column 이나 다른 table 을 거치는 `ScopeLinks`, 집계 묶음은 `BoolGroup` 등. 관계 필터(`query.Relation`: `some`, `every`, `none`, `exists`)는 store 마다 변환을 복사하지 않고 `Link` 로 등록한 `search.Relation` 이 to-many, 두 단계, to-one, 같은 table 을 두 번 지나는 경로(link 마다 table alias)를 조건으로 만든다. `WithDefault` 는 `some`, `every`, `none`(그 모드의 필터로 정함)과 `exists` 마다 관련 row 의 기본 조건을 더한다. `Match` 는 enum column 에 쓰지 않고, NULL 허용 column 은 `MatchNullable` 을 쓴다. row 하나가 여러 row 에 이를 수 있는 문자열 column 은 `MatchReached` 를 쓴다. 부정 연산은 `ArrayAny` 와 달리 이르는 row 전체에 대한 긍정 연산의 부정이다. 부모가 소유하지 않는 row 의 relation 은 scoped 검색과, 부모 하나의 READ 로 판정하고 `searcher.Global` 로 읽는 검색에서 `Link.Where` 로 읽을 수 있는 id 만 남긴다. 전역 READ 가 필요한 검색은 제한하지 않는다. 관련 row 의 조건을 `Reach` 로 감싸는 store 는 `Cond.IsZero` 가 아닌 조건만 감싸 `OR`, `NOT` 아래의 빈 조건이 거부되게 한다 | `standard`, `store/api/<entity>` |
| `store/api/pipeline` `ReadStream`, `store/api/search` `GlobalStream`, `ScopedStream`, `standard.GlobalExport` | search 의 CSV export. 같은 search 의 gate, 개수와 page 없는 순회(search 와 같은 `checktx.Reached` 표시 아래에서 statement 를 만든다), row 를 보내고 flush 한 뒤 audit 항목 하나(read 가 남기는 유일한 audit 항목)(commit 과 audit 항목만 시간 상한과 무관하게 실행)(`internal/KNOWLEDGE.md`) | `store/api/<entity>` |
| `store/api/rbac`, `audit`, `writepos` | gate, audit 기록, write position | `pipeline` |
| `store/api/entityext` | entity extension 의 활성 상태, 그 NOTIFY 와 다시 읽기 | `manager/app` |
| `store/api/datasource`, `store/worker/datasource` | data source(`data_sources`). API server store 는 관리 동작(생성, 조회, 검색, 수정, purge)과 agent 의 link, unlink 를 gate, audit 과 함께 실행한다. data source 는 권한 타입이 없어 쓰기는 superadmin, 읽기는 superadmin 과 monitor 만 통과한다. 기본 data source 의 `EnsureDefault`, `Default` 는 gate, audit 이 없고, API server store 는 `pipeline.ReadPublic` 과 `WriteAsWorker` 로, worker store 는 pool 에서 실행한다 | `manager/app`, `worker/app` |
| `store/worker/<entity>` | worker store | `worker/app` |
| `store/worker/lease`, `listen`, `history` | worker 가 같이 쓰는 lease, 깨우기 알림 수신, 실패 기록. `listen` 의 `Options.Validate` 는 `New` 와 같은 검사이고 `worker/app` 이 설정을 검사할 때 사용한다 | `worker/app` |
| `store/common/row` | 생성과 purge 문장 (graph 포함) | 두 서버 |
| `store/common/graph`, `history`, `wakeup` | 권한 graph, 전이 기록, 깨우기 | 두 서버 |
| `store/common/db`, `schema`, `migrate` | pool, 트랜잭션, LSN, 에러 변환, 테이블, migration | 두 서버 |
| `store/common/secretcol` | `secret` column 을 `domain/secret`(BEP-1065 저장 형식)으로 암호화, 복호화. `Config` 가 `secret-encryption` 설정 파일을 읽어 pool 을 만든다. `NewRowBound` 는 login secret(`user_identities.refresh_token`, `login_sessions.id_token`, `login_challenges.carry`)의 associated data 에 row id 를 넣어(`<table>.<column>#<row id>`) 다른 row 로 옮긴 값이 복호화되지 않게 한다(`user_identities.refresh_token` 은 저장된 값이 읽은 값과 같을 때만 교체한다) | `store/api/<entity>` |

- depguard 는 `store/api` 와 `store/worker` 사이의 import 를 금지하고, `store/common` 의 위쪽 import 를 금지합니다.
- `api` 와 `worker` 는 BEP-1084 의 컴포넌트 이름(Manager api, Manager worker)입니다.
- worker store 는 자기 sqlc 쿼리를 씁니다. 두 서버가 같아야 하는 생성, purge, graph, 전이 기록은 `store/common` 을 호출합니다. 자식 row 를 삭제하는 purge 는 `DELETE ... RETURNING` 으로 id 를 받아 각각 `Teardown` 을 호출합니다.

## common 은 두 서버가 같게 써야 하는 쓰기와 DB 기반을 담는다

| 패키지 | 하는 일 | api | worker |
|---|---|---|---|
| `row` | 생성, purge 문장. 행과 graph 노드, 미리 만든 역할을 한 번에 씀 | 생성, 관계 link, unlink | purge |
| `graph` | 권한 graph 의 노드와 관계 쓰기 (`Provision`, scope 의 type 과 scope type 이 다른 preset 의 `ProvisionPresetRole`, `Teardown`, `Govern`, `Share`) | 관계 변경 | purge 의 teardown |
| `history` | 전이 기록 쓰기. 전이하지 못한 시도의 같은 실패가 반복되면 대상의 마지막 state 변경 이후 그 phase 의 마지막 실패 row 의 `attempts` 를 올림 | desired state 요청, soft delete, restore | 전이 성공, 실패 |
| `runtimeobject` | 대상의 외부 객체 등록, 보고 기록(`observed_at` 이 새로운 때만 최신 값, state 가 바뀔 때만 이력 row), 대상으로 읽기, purge 때 삭제, 보고를 남기지 않는 작업(사용량 계산)이 끝나면 key 로 삭제 | 보고 기록, 객체의 첫 보고 등록 | 등록, 보고 기록(놓친 보고 비교), 읽기, purge, key 로 삭제 |
| `devicecount` | agent 의 장치와 커널이 잡은 GPU 읽기(BEP-1105). entity store 가 `domain/gpufit` 으로 셈. 묶음도 장치도 기록이 없는 GPU 커널이 있는 agent 는 남은 수 0, GPU 를 배치하지 않음 | 배치 계산, 자원 그룹의 장치 수 | 배치 |
| `ingressclaim` | 세션, deployment 앱의 ingress backend 와 frontend 를 생성하고 주소의 이름과 포트를 확보(BEP-1092). ingress 가 없는 세션 앱의 ingress 를 생성(`CreateAppIngress`, 앱 조회는 `SessionApp`). frontend 의 group 교체, 이름과 포트 변경, 해제, 대상의 backend 조회(삭제를 요청한 ingress 의 것은 제외), 끝난 세션의 frontend 해제, 사용 허용 확인, 새 주소가 반영된 frontend 의 이전 주소 비우기, 주소 쓰기 결과의 frontend 상태 저장도 담당. `domain/<entity>` 를 import 하지 않아 id 는 `entity.RuntimeID` 와 `uuid.UUID` 이고, 이름, 포트, 앱 이름, 대상 포트의 형식 규칙은 호출한 쪽이 `Rules` 로 넘김. ingress 에 주소를 추가하는 생성(`IngressID`)은 그 ingress 의 backend 만 쓰고 아무것도 새로 만들지 않으며, 같은 group 의 두 번째 frontend 를 `ingress_gateway_group_id` 로 거부. group 교체의 같은 거부는 호출한 쪽이 준 field(`GroupPath`)를 담음. backend 의 ingress 를 만들고 대상의 ingress 를 삭제하며, 그 graph row 는 `row` 로 씀 | 생성 | 생성 |
| `ingressaddress` | 공개 주소 규칙(`ingressfrontend.PublicAddressOf`)을 위해 deployment 의 ingress frontend 를 읽음. 여러 개를 문장 하나로 읽음. deployment 나 session 의 frontend 하나를 cluster 에 쓰는 데 필요한 값도 읽음. `domain/<entity>` 를 import 하지 않아 row 는 호출한 쪽이 규칙에 넘김 | 조회 | 조회 |
| `wakeup` | 쓰기 후 entity 종류를 NOTIFY | 보냄 (커밋 후, 자기 연결) | LISTEN 연결로 받음 |
| `db` | pool, 트랜잭션, standby 선택, LISTEN 연결, 에러 변환 | 모두 | standby 선택 제외 |
| `schema` | 생성된 테이블, 열 타입 | 모두 | 모두 |
| `migrate` | migration 적용(`Up`, 파일 묶음은 테스트와 `dbtest` 가 쓰는 `UpFS`)과 상태. `UpResults` 는 파일별 시간을 반환하는 `UpFS` 이고 `tools/v1db` 가 그 시간을 보고한다. `UpApplied` 는 적용한 파일 이름을 반환하고 session advisory lock 을 잡고 `lockWait` 까지 기다린다. 호출하는 곳은 `dbtest` 와 `manager migrate up`(`db.Config.DirectConnConfig` 의 직접 연결, pooler 를 거치지 않음)이다. migration 테스트는 번호가 아니라 파일 이름으로 파일을 고른다. graph 의 row 수를 세는 테스트는 migration 이 넣은 `virtual_entities` row 를 먼저 모두 삭제한다(edge 는 FK 로 함께 삭제된다) | 없음 | 없음 |
| `sql` | 모든 store 의 `queries.sql` 생성 줄과 sqlc 검사 테스트 | 없음 | 없음 |
| `plan` | `EXPLAIN (FORMAT JSON)` 결과 읽기. Seq Scan 검사가 사용 | 없음 | 없음 |

- `row`, `graph`, `history`, `runtimeobject`, `devicecount`, `ingressclaim`, `ingressaddress` 는 호출한 쪽의 트랜잭션 안에서 실행합니다. 트랜잭션을 직접 열지 않습니다. `worker/volumeusage` 는 사용량 작업의 runtime object 를 작업 기록과 같은 트랜잭션에서 만들고 삭제합니다. `wakeup` 은 커밋 후 primary pool 의 자기 연결로 보냅니다.
- API 서버(`internal/api`, `internal/manager`, `internal/store/api`)는 `pipeline` 으로만 데이터베이스에 접근합니다. 그 밖에서 `pgx.BeginFunc`, `pgx.BeginTxFunc` 와 트랜잭션을 열거나 쿼리를 보내는 `pgxpool.Pool` method 는 forbidigo 가 거부합니다. 기동 때 singleton 읽기, 쓰기 위치 읽기와 커밋 후 기록, 깨우기 전송, entity extension 상태의 전송(채널 `entity_extensions` 의 `wakeup.Notifier`)은 pool 에서 sqlc 쿼리를 실행하는 예외입니다. `pipeline` 밖의 API 서버 store(`internal/store/api`)는 `db.Pools` 에서 pool 을 꺼내지 않습니다(forbidigo `db.Pools.Primary`, `Standby`, `Pick`). gate 없는 읽기는 `pipeline.ReadPublic`, acting user 없는 쓰기는 `pipeline.WriteAsWorker` 이고, entity extension 상태 읽기(`entityextstore.Store.Reload`)도 같습니다.
- 요청자가 없고 호출자가 본문에서 스스로 증명하는 변경(webhook 의 secret, 또는 `manager seed apply`, `manager token issue` 의 DB 접근)은 `pipeline.WriteAsWorker` 로 실행합니다. gate 판정과 audit entry 가 없고 actor 는 worker 이며 history row 가 흔적입니다. 증명은 `pipeline.ReadPublic` 으로 먼저 읽고 맞은 때만 씁니다. manager 명령은 DB 접근이 증명이라 먼저 읽을 증명이 없습니다. 로그인 경로에서 v1 이 저장한 값으로 확인한 비밀번호의 재저장(`store/api/login` `RehashPassword`)도 `pipeline.WriteAsWorker` 이며, history row 를 쓰지 않습니다.
- 로그인(`useridentity`: 외부 identity 연결, 첫 로그인의 사용자 생성)은 `pipeline.WriteAsLogin` 으로 실행합니다. login method plugin 이 identity 를 검증했으므로 gate 판정이 없습니다. actor 는 worker 이고, pipeline(step 은 position, tx, body, audit)이 같은 transaction 에서 생성, 연결, 멤버십 동기화가 추가하거나 제거한 멤버십마다 audit 항목(이메일 소유 확인의 변경 포함, 요청자와 실행 사용자는 로그인한 사용자)을 기록하고, commit 후 그 사용자의 write position 과 멤버십 동기화가 권한 graph 를 변경한 경우 권한 position 을 기록합니다. store 는 audit 항목을 직접 기록하지 않습니다. 오류는 전체를 rollback 하므로 실패해도 commit 해야 하는 로그인은 실패를 값으로 돌려줍니다. email 을 소문자로 비교하는 store query 는 `ix_users_lower_email` 을 사용하고, `uq_users_email` 은 정확한 값 기준이므로 소문자 email 조회는 최대 2행을 읽어 둘 이상이면 모호한 것으로 보고 `ErrConflict` 로 처리합니다. 로그인 이름 조회는 `login.PickUser` 로 사용자를 고르고(정확한 이메일, 정확한 사용자명, 소문자 이메일 한 명 순), 모호한 이름은 없는 사용자와 같은 답으로 처리해 이름으로 사용자 존재를 알 수 없게 합니다. 사용자가 자기 자신에게 하는 동작(TOTP key)의 writer 는 `pipeline.OwnActor` 를 구현합니다. gate 단계가 요구 사항을 결정하기 전에 다른 사용자로 동작하는 요청을 Forbidden 과 `denied` audit 항목으로 거부합니다. 입력 거부와 서버 장애를 가르는 store 는 `errcode.IsRejection` 과 `errcode.IsConflict` 를 사용하고, `db.UniqueViolated` 는 드라이버 오류만 확인합니다.
- `users.email_ownership_verified` 는 사용자가 이메일 주소를 소유하는지를 저장하고, `users.email_verified` 는 `MayLogin` 이 읽는 값입니다. `create` 정책의 첫 로그인은 IdP 가 보낸 값을 저장하고, IdP 가 계정의 주소를 확인한 이후 로그인과 연결, 관리자의 주소 변경은 참으로 변경하며, 거짓으로 되돌리는 쓰기는 없습니다. 이메일로 받은 공유의 수락과 거부는 두 column 을 모두 요구합니다.
- common 안에서 `graph` 를 호출하는 패키지는 `row` 뿐입니다.
- `schema` 의 column 상수와 sqlc 의 id 타입은 migration 에서 만들어집니다. entity table 의 PK 는 UUID `id` 이고(정책 table 3개 제외), 그 id 를 참조하는 FK column 도 같은 entity 타입입니다(`sqlc.yaml`).
- `runtime_objects` 와 `runtime_observations` 는 외부 실행 환경의 관측을 담습니다(BEP-1087). `runtime_observations` 는 `(runtime_object_id, target_type, target_id)` 복합 FK 로 대상이 같은 `runtime_objects` row 만 참조합니다.
- `replicas.ports_declared` 는 `worker/deployment` 가 replica 를 생성할 때 그 revision 에 포트가 있었는지이고, `worker/session` 은 참일 때만 main 커널의 요청에 revision 포트를 넣습니다. column 이 생기기 전의 replica 는 거짓이고 revision 에 포트가 있으면 교체합니다.
- alembic 으로 만든 DB 는 `0001_initial_schema.sql` 로 만든 DB 와 제약, index, column 타입이 다를 수 있고 column `endpoints.scaling_group` 이 있을 수 있습니다. `migrations/0012_align_alembic_names.sql` 이 이를 맞추고 그 column 을 삭제합니다.
- 관측 상태를 넣는 migration 은 runtime object 의 관측 시각도 함께 넣습니다(BEP-1087: 첫 보고 전에는 둘 다 NULL).
- `entity_labels` 에는 graph node 를 참조하는 FK 가 없습니다. entity 를 삭제하는 migration 은 그 label 과, 함께 삭제되는 role, share 의 label 도 node 를 삭제하기 전에 삭제합니다. migration 은 node 가 없는 label 을 삭제하고 개수를 `NOTICE` 로 알립니다.
- column 값을 변경하는 migration 은 그 column 을 조건으로 사용하는 부분 unique index 를 먼저 삭제한다. UPDATE 중에도 index 가 row 를 검사한다.
- `object_storage` 와 `vfs_storage` 는 `artifact_storage` 하나의 entity 타입이다. vfolder 는 project 가 소유하고 storage volume 의 id 로 위치를 가진다(`migrations/0025_artifact_storages.sql`, `migrations/0028_vfolders.sql`).
- storage volume 의 graph 간선은 migration `0074_storage_graph.sql` 이 기존 행의 storage group 간선(group 이 volume 을 own, govern)을 채운다.
- ingress gateway group 을 사용할 수 있는 도메인, 프로젝트는 `entity_ingress_gateway_group_relations` 의 row 를 가지고 그 group 을 READ 로 govern 한다(관계의 scope binding). 연결과 해제는 group row 를 `FOR NO KEY UPDATE` 로 잠가 group 을 `FOR SHARE` 로 잡는 frontend 생성, 이동과 순서를 정한다. 해제는 이미 있는 frontend 를 두고 새 생성과 이동을 거부한다. 용도별 기본 group 은 고정 이름이 아니라 `is_default` 인 row 다. `kubernetes` ingress gateway 의 Gateway namespace 와 이름은 `ingress_gateways` 의 column 이고, 실행 환경 안에서 Gateway 하나는 ingress gateway 하나가 쓴다.
- 도메인, 프로젝트, 개인 프로젝트를 생성하는 쓰기는 `store/common/ingressuse` 로 기본 인증 group 의 사용 허용을 같은 트랜잭션에서 쓴다. 기본 표시의 잠금을 공유 모드로 잡고 기본 group 을 읽으며, 표시를 옮기는 쓰기는 같은 잠금을 배타로 잡아 이전 group 을 읽은 생성의 commit 을 기다린다. 기본 인증 group 이 없으면 연결 없이 생성한다.
- HTTP route 를 가진 deployment 의 쓰기는 ingress frontend 를 같은 트랜잭션에서 `ingressclaim` 으로 쓰며, group 을 적은 목록이 없으면 기본 인증 group 을 `ingressuse.Default` 로 읽는다. API 의 deployment store 가 생성할 때 만들고(활성화는 만들지도 삭제하지도 않음), component deployment 의 worker store 가 만든다. component 는 `openToPublic`, `routePort` 가 아닌 대상 포트와 group 의 목록을 저장하며, 지정하지 않음(`null`)은 기본 인증 group 의 첫 포트, 빈 목록은 주소 없음이다. 배포 프리셋도 같은 목록을 `deployment_revision_preset_ingress_frontends` 에 저장하며, `ingress_frontends_specified` 로 빈 목록과 `null` 을 구분한다. group 칼럼은 `ingress_gateway_groups` 의 외래 키이고, 프리셋이 참조하는 group 의 purge 는 409 로 거부한다. 프리셋의 목록은 deployment 를 생성할 때 적용한다. 배포 레시피는 목록의 group 을 `recipe_references` 에 두며 그 foreign key 는 `ON DELETE SET NULL` 이다. 레시피가 적은 group 의 purge 는 거부하지 않고 삭제된 참조를 남긴다. 레시피나 프리셋의 목록으로 하는 생성은 `deployment.ListedFrontends` 가 판정하고, 레시피의 제안은 같은 함수를 `ingressclaim.GroupAllowed` 와 함께 쓴다. session 레시피도 목록의 group 을 앱마다 같은 방식으로 저장한다. session 생성은 요청에 목록이 없으면 레시피의 목록을 쓰고 group 을 앱에 저장한다. 제안은 `ingressclaim.GroupAllowed` 와 `session.PlanFrontends` 로 판단한다. 세션 템플릿은 목록을 `session_template_ingress_frontends` 에 두고 `ingress_frontends_specified` 로 빈 목록과 `null` 을 구분합니다. group column 도 `ON DELETE SET NULL` 이며, 요청에 목록이 없는 경우 group 이 삭제된 템플릿으로는 세션 생성을 거부합니다. 템플릿 저장은 앱의 존재와 group 의 권한을 확인하지 않습니다. deployment 레시피와 요청에 모두 목록이 없으면 제안은 쓰기가 없으므로 기본 인증 group 을 lock 없이 `ingressuse.Current` 로 읽는다. 사용자가 요청한 것은 API 의 ingress frontend store 가 deployment 의 row 잠금을 잡고 생성한다. group 의 교체도 같은 store 가 deployment, ingress 순서로 잠근 뒤 `ingressclaim.Writer.Regroup` 으로 쓴다. frontend 목록을 받은 생성은 기본 group 을 읽지 않고, 목록의 group 을 id 순서로 `ingressclaim` 에 항목의 field 경로와 함께 쓴다. deployment 를 생성한 뒤의 ingress 생성(`CreateIngress`)도 같은 방식이고, 번호를 적은 포트의 ingress 는 주소가 없는 것을 포함해 그 잠금 아래에서 conflict 다. 첫 포트는 비운 값과 번호를 같은 포트로 본다. 포트를 비웠고 첫 포트의 ingress 가 있으면 그 ingress 에 주소를 추가하며, 프로젝트의 ingress CREATE 대신 그 ingress 의 UPDATE 를 확인한다. deployment 생성은 ingress frontend 목록이 비어 있지 않으면 프로젝트의 ingress CREATE 를 확인한다. ingress frontend store 의 생성, 추가, 수정, 교체는 commit 뒤 deployment worker 를 깨운다. 쓴 것이 없는 수정은 깨우지 않는다. 해제는 주기 작업(`releasedfrontend`)이 읽으므로 깨우지 않는다.
- deployment 조회의 `openToPublic` 과 그 필터는 frontend 의 현재 group 의 공개 용도와, frontend 에 URL 이 있는 동안 이전 group 의 공개 용도를 함께 셉니다(`store/common/ingressaddress` 가 둘을 읽습니다).
- deployment 의 replica group, 그 비율, rollout 중 요청을 받는 replica 를 변경하는 트랜잭션은 그 deployment 의 ingress frontend 를 반영 대기로 변경한다(`ingressclaim.Writer.Pend`). frontend 는 deployment 와 replica group 의 잠금 다음에 잠근다. 강제 종료는 반영 대기로 변경하지 않는다.
- worker 가 세션을 terminated 나 cancelled 로 변경하는 트랜잭션에서 `ingressclaim.ReleaseSessionFrontends` 를 호출한다. `runtime_objects` 에 target `ingress_frontend` 로 등록되지 않은 frontend 는 삭제하고 등록된 것은 `releasing` 으로 변경한다. 중지한 세션의 frontend 는 그대로 둔다. 다음 실행의 커널을 추가하는 start, restart 는 그 frontend 를 pending 으로 변경한다(`ingressclaim.Writer.PendSessions`). worker 는 main 커널이 실행 중일 때 pending 인 HTTP 앱의 frontend 를 쓴다. 세션 row 잠금 안에서 HTTPRoute(target `ingress_frontend`)와 세션의 Service(kind `session_app_service`, target `session`)를 쓰기 전에 등록하고, 같은 잠금 안에서 결과를 기록한다. `RemoveReleased` 는 frontend 의 등록을 삭제한다. 세션 보존 기간 정리는 해제 대기의 frontend 나 등록된 Service 가 있는 세션을 건너뛴다. `workerreleasedfrontend` 는 끝난 세션에 frontend 가 남지 않으면 Service 를 삭제한 뒤 그 등록을 삭제한다(`DueSessions`, `RecordSession`). `ingressclaim.Create` 는 세션 row 를 `FOR SHARE` 로 잠그고 끝난 세션을 거부한다. API 서버의 ingress frontend store 는 세션 frontend 의 모든 쓰기에서 세션 row 를 `FOR NO KEY UPDATE` 로 잠근다. replica 의 세션, 끝난 세션, 종료 중인 세션의 추가, 변경, 교체를 거부하고(`session.CheckAddressable`), frontend 를 pending 으로 남기는 쓰기 뒤에 session worker 를 깨운다.
- ingress gateway 의 생성은 실행 환경의 row 를 `FOR SHARE` 로 잠그고 Gateway namespace 를 확인하므로, 실행 환경의 수정과 삭제는 생성이 끝날 때까지 기다린다. 생성은 이 잠금을 ingress 게이트웨이 그룹 잠금보다 먼저 잡는다. frontend 생성은 자원 그룹을 잡고 그룹을 기다리고, 자원 그룹의 클러스터나 namespace 를 변경하는 쓰기는 실행 환경을 잡고 자원 그룹을 기다리므로, 순서가 반대면 셋이 교착한다. 게이트웨이 수정은 그룹을 먼저 공유 잠금으로 잡아 frontend 생성이 기다리지 않는다. `ingress_gateways.settings` 는 `sqlc.yaml` 의 override 로 `entityext.Settings` 다.
- ingress frontend 의 현재와 이전 이름, 포트는 `ingress_frontend_subdomains`, `ingress_frontend_ports` 의 확보 row 를 가지며, frontend 는 자기 확보 row 를 commit 때 검사하는 FK 로 참조한다. group 을 변경하면 이전 group(`previous_ingress_gateway_group_id`)의 이름과 포트도 이전 값을 비울 때까지 확보한다. worker 는 새 주소를 반영됨으로 기록하는 트랜잭션에서 이전 값과 그 확보 row 를 비운다. group 안에서 이름과 443 이 아닌 포트는 frontend 하나가 사용한다. ingress frontend 는 ingress 를 참조하고 ingress 로 backend 를 찾는다. frontend 가 남은 ingress 는 삭제할 수 없어, 세션과 deployment 를 purge 하려면 frontend 를 먼저 해제해야 한다. backend 의 대상 포트는 backend 를 생성한 뒤 변경하지 않는다. backend 마다 ingress 가 하나 있고, 대상의 프로젝트와 사용자에 생성하는 엔티티다. ingress 는 대상의 node 를 cascade 없이 참조하므로 node 를 삭제하기 전에 삭제한다. 세션의 retention 은 `DeleteIngresses` 를 실행한다. ingress 는 frontend 가 남지 않은 backend 가 있는 세션의 종료와, 주소가 없는 ingress 가 있는 deployment 의 종료에서도 삭제한다. 세션의 종료는 남는 ingress 를 포함해 모든 ingress 의 `desired_state` 를 `purged` 로 변경한다. deployment 의 종료는 같은 트랜잭션에서 `ReleaseTarget` 으로 frontend 를 모두 `releasing` 으로, ingress 의 `desired_state` 를 `purged` 로 변경한다. ingress 가 남은 deployment 의 purge 는 conflict 다. ingress 의 `purged` 요청은 deployment 의 종료를 호출한 쪽과 `ReleaseSessionFrontends` 가 `transition_history` 에 기록한다. 삭제 완료는 종료, `RemoveReleased`, `DeleteIngresses` 가 ingress 를 삭제하는 곳에서 기록한다. worker 는 route 를 삭제한 해제 대기 frontend 를 `RemoveReleased` 로 삭제하고, 남은 frontend 가 없는 backend 의 ingress 는 삭제를 요청했거나 대상이 끝난 경우에만 삭제하고 그때 그 세션이나 deployment 의 나머지 frontend 를 반영 대기로 변경하고, 변경한 것이 있으면 commit 뒤 그 Machine 을 깨운다. 이 판단 동안 대상 row 를 `FOR SHARE` 로 잠근다. 접근 토큰은 ingress 를 참조하므로 frontend 를 삭제해도 남고 ingress 와 함께 삭제된다. 만료 없는 토큰은 deployment group 의 의존 관계가 참조할 때만 commit 되고(`unexpiring_id` 의 FK), 의존 관계가 참조하는 토큰의 purge 는 conflict 다. 접근 로그인은 ingress 와 로그인한 주소의 frontend 를 복합 FK 로 참조하고 frontend 와 함께 삭제된다. frontend 가 남은 자원 그룹의 실행 환경과 그 실행 환경의 namespace 는 `groupcluster.HaveIngressFrontends` 로 확인하고 변경을 거부한다. 이 table 들의 id 타입은 `domain/entity/ingressfrontend` 에 둔다. 소유자가 세션이나 deployment 이고 `sqlc.yaml` 이 column 의 타입으로 쓴다. 사용자의 ingress 삭제(`PurgeIngress`)는 대상 row, ingress row 순서로 `FOR UPDATE` 로 잠근 뒤 `ingressclaim.Writer.ReleaseIngress` 로 종료와 같은 일을 ingress 하나에 한다. 의존 관계가 참조하는 토큰이 있으면 conflict 다. 대상 row 의 잠금은 주소의 추가, 토큰의 발급, `RemoveReleased` 와 순서를 정한다. 주소가 없어 ingress 를 바로 삭제하면 backend 가 줄어들므로, 같은 트랜잭션에서 그 대상의 해제 중이 아닌 frontend 를 반영 대기로 변경하고 commit 뒤 대상의 worker 를 깨운다. 세션은 반영 대기로 변경한 frontend 가 없으면 깨우지 않는다. 해제만 요청한 경우도 깨우지 않는다.
- entity share 는 ingress 를 대상으로 하는 공유를 생성할 때 ingress row 를 `FOR SHARE` 로 잠근다. `purged` 요청(`UPDATE`)과 삭제는 이 잠금을 기다리고, 삭제가 공유를 함께 삭제한다. 공유 생성은 ingress row 외에 대상, group, frontend 를 잠그지 않으므로 삭제 순서와 교착하지 않는다. 삭제를 요청한 ingress 의 공유 생성은 conflict 다. 공유의 조회는 대상 이름에 세션이나 deployment 의 이름과 앱 이름이나 포트를 조합한 값(`entityshare.IngressTargetName`)을 반환하며, 페이지마다 ingress 대상용 조회 하나를 더 실행한다.
- ingress 의 단건 조회와 bulk get 은 frontend 와 같은 store(`store/api/ingressfrontend`)가 ingress 의 READ 로 판정해 읽는다. frontend 의 조회 형태를 함께 사용하며, id 수와 무관하게 문장 3개다
- ingress 는 frontend 가 쓰는 ingress 게이트웨이의 scope 에도 속한다(BEP-1092). 대상 게이트웨이는 frontend 의 현재 그룹, 또는 URL 이 있는 동안의 이전 그룹에 속하고, 대상 자원 그룹의 실행 환경에 있는 `kubernetes` 게이트웨이이다. 게이트웨이의 ingress 검색도 같은 규칙을 읽는다. `ingressclaim` 은 frontend 나 이전 주소가 바뀔 때마다 집합을 다시 계산해 차이만 권한 그래프에 쓰므로 다시 실행해도 변화가 없다. 게이트웨이 등록은 그룹을 `FOR NO KEY UPDATE` 로 잠그고 그 그룹을 이미 쓰는 ingress 를 추가한다. 새 ingress 는 권한 position 을 올리지 않고, 있던 ingress 의 변경은 올린다. 새 ingress 의 주소 여러 개를 만드는 한 트랜잭션의 호출은 `ingressclaim.NewIngresses` 를 함께 쓴다. worker 의 제거는 position 을 올리지 않아 standby 읽기가 복제 지연만큼 늦다. 등록이 추가하는 ingress 수에는 상한이 없다.
- ingress frontend 의 이름과 포트 변경이 둘 다 그대로 두면(`preferred` 가 지금 포트를 유지한 경우 포함) 아무것도 쓰지 않는다. 상태와 이전 주소가 그대로다.
- `ingress_gateway_auths` 의 key 는 ingress gateway 가 아니라 Gateway 다. worker 가 작성한 설정을 삭제할 수 있도록 row 는 ingress gateway 가 삭제되거나 Gateway 가 바뀐 뒤에도 남는다. ingress gateway 의 컴포넌트 토큰 hash 는 그 ingress gateway 를 참조하는 다른 Gateway 의 row 가 없을 때만 삭제한다.
- ingress gateway 의 ext_authz 설정은 그 ingress gateway 가 지금 사용하는 Gateway 의 `ingress_gateway_auths` row 가 그 `ingress_gateway_id` 이고 상태가 `applied` 인 경우에만 적용됨이다. `ingress_gateway_id` 와 `state` 만 읽으면 Gateway 를 변경한 직후 떠난 Gateway 의 row 를 적용됨으로 본다.
- API 서버는 인증 용도 ingress gateway 를 답할 때마다 위 조건의 row 를 읽어 `authState`, `authFailureReason` 으로 내보내고, 그 row 가 없으면 `pending` 이다. 저장한 사유가 API 로 나가므로 worker 는 클러스터의 에러 원문을 log 에만 남기고, Envoy Gateway 의 condition 은 message 를 빼고 저장한다. 클러스터 주소, 계정 이름, 토큰이 섞일 수 있기 때문이다.
- worker 의 작업은 `leases` 를 직접 읽지 않는다. 되돌릴 수 없는 쓰기 직전의 lease 확인은 `store/worker/lease` 의 `Held` 로 한다. term 은 보지 않는다.
- 실행 환경을 purge 하면 `ingress_gateway_auths` row 도 삭제한다. 연결할 수 없는 클러스터의 실행 환경도 purge 할 수 있어야 하기 때문이다. 정책 두 개는 클러스터에 남을 수 있다. ingress gateway 가 삭제된 뒤에는 그 토큰의 hash 가 없어 요청을 거부하므로, 같은 클러스터를 다시 등록해 그 Gateway 를 공개 용도 ingress gateway group 에 사용하는 경우에는 두 정책을 직접 삭제한다.
- migration `0077_permission_types.sql` 은 권한 matrix 에서 빠진 쌍의 `permissions`, `role_permission_presets` row 를 삭제하고, 적용한 DB 에는 그 쌍이 남지 않는다.
- migration `0078_scope_admin.sql` 은 main 이 남긴 `scope_admin` row 중 domain, project 의 UPDATE 가 아닌 것을 삭제하고(`permissions`, `role_permission_presets`), preset `domain_admin`, `project_admin`(scope id NULL)과 그 preset 으로 만든 role 에 `scope_admin` UPDATE 를 추가한다.
- role 을 넣는 migration 테스트는 그 scope 의 `virtual_entities` row 를 먼저 넣는다. `fk_roles_scope_virtual_entities` 는 테스트 연결의 commit 마다 검사한다.
- entity extension 의 enable, disable 은 `rbac.SuperadminRequirement` 를 쓰는 `pipeline.Write` 이다: `entity_extension` 은 권한 type 이 아니라 어떤 role 도 비트를 갖지 못한다. 꺼진 것까지 보는 목록은 monitor 도 통과하는 global 동작이다(`internal/domain/entityext/operations.go`).
- migration `0079_admin_role_deprecation.sql` 은 admin 사용자를 `user` 로 변경하고 그 domain 의 preset `domain_admin` role 을 부여하며, ready 상태 admin 사용자의 domain 에 그 role 이 없으면 preset 으로 만들고, preset 이나 domain 의 graph node 가 없거나 role 이 삭제된 경우 중단하며 삭제된 role 은 되살리지 않는다(중단 메시지가 통과 방법을 알려 준다: role 복구, 해당 사용자를 `user` 로 변경, graph node 추가, preset 시드. `migrations/docs/upgrade.md`).
- main 의 container registry row 는 v2 의 namespace row 이고 id 를 유지한다. 서버와 credential 은 새 id 의 새 row 이고 권한 graph node 는 migration(`container_registry_split.sql`)이 만든다. object storage 의 키와 Hugging Face, Reservoir registry 의 token 과 키도 `credentials` row 이다(`artifact_credentials.sql`). credential settings 의 8192 byte 를 넘는 로그인이나 키는 값 없이 registry 나 storage 이름만 적고 migration 을 멈춘다. password 와 AWS 키가 모두 있는 ecr row 는 basic 과 aws_key credential 을 받고, main 에 없는 `type` 은 migration 을 멈춘다. PURGING, PURGE_ERROR 인 image 는 state purging, desired state purged 가 된다.
- 빈 DB 에는 migration 이 넣은 node(`global` 엔티티, 기본 `scheduling_profile`, `resource_slot_type` row)가 있다. `row` 와 `graph` 테스트는 `virtual_entities` row 를 먼저 모두 삭제하고 자기가 쓴 것만 센다. store 테스트는 type 을 지정해 세거나 제외한다(`store/api/domain/transaction_test.go`). 마이그레이션 테스트는 `graph` 로 edge 를 읽는다.
- `metric_preset_catalog` migration 테스트는 0086 이전 시드(`internal/service/metricpreset/testdata/before_0086`)의 template 이 지금 시드와 같아지는지, PromQL 이 아니거나 뜻이 달라질 수 있는 template 이 `NOTICE` 로 남고 다른 entity 의 권한 row 가 남는지 본다. 이름 없는 selector 는 빈 문자열에 맞지 않는 matcher 가 하나도 없을 때만 알리고, 읽지 못하는 문법은 알리는 쪽이다. `by` 절 밖의 `${{group_by}}`(`without`, `on`, `ignoring`, `group_left`)는 목록이 비게 되므로 알린다. service 테스트는 같은 파일로 저장소에 가는 쿼리의 뜻을 비교한다.
- entity id 를 담은 column 은 `schema/tables.go` 에서 `sqlc.yaml` 의 override 에 따라 Go 타입 `entity.<Name>ID` 를 가진다. NULL 을 받는 column 은 그 포인터를 쓴다(`artifact_revisions.import_credential_id`).
- `sqlc.yaml` 의 column override 는 최상위 `overrides.go.overrides` 에 있습니다. 공유 설정에 두면 항목마다 전체 목록을 다시 펼쳐 sqlc 의 YAML alias 한도를 넘습니다.
- 검색의 기본 순서는 `created_at DESC` 입니다. 사람이 `rank` 칼럼으로 순서를 정하는 엔티티(metric chart, deployment revision preset, runtime variant preset)와 category 아래의 metric preset 목록은 정한 순서가 목적이므로 `rank ASC` 가 기본입니다.
- deployment revision 의 모델 값은 `model_revisions` 에 있다. 모델을 지정하지 않은 배포의 revision 은 model revision 이 없다.
- `0111_migrate_model_values.sql` 은 이관하지 않은 model deployment(소유자가 없고 모델 칸이 있는 revision 을 가진 deployment)를 model deployment 로 옮긴다. model deployment, model revision, `managed_by`, 그래프 node, entity share 의 대상을 쓰며 share id 는 유지한다. `model_revisions.model_definition_resolved` 는 main 이 완성된 형태로 저장한 model definition 을 표시한다. 먼저 이관한 model revision 중 그 정의를 그대로 가진 것에도 표시하며, graph node 가 없는 이관 대상이 있으면 멈춘다.
- artifact revision import 가 지정한 credential(`import_credential_id`)의 READ 는 요청 시점에만 검사한다. 이후 사용자가 READ 를 잃어도 import 는 그 credential 로 pull 한다. 외래 키(ON DELETE RESTRICT)와 credential purge 가 revision 이 지정하는 동안 credential 을 남긴다.
- 모델 하나의 import(`importArtifactModel`)는 모델 하나를 지정한 scan row 에 credential(`artifact_registry_scans.credential_id`), import 표시, 대상 vfolder 를 담는다. 게이트는 registry READ, credential READ, vfolder 를 주면 그 UPDATE 이고 artifact 권한은 묻지 않는다(artifact 는 worker 가 만든다). worker 의 `finish_scan` 이 같은 트랜잭션에서 revision 이 scanned 이고 요청이 없으면 `desired_state=available` 과 `import_credential_id` 를 쓰고 scan 에 `artifact_revision_id` 를 남긴다. revision 고르기는 `artifactregistry.PickModelRevision`, import 가능 판단은 `artifactrevision.CheckImportAfterScan`, 파일 위치는 `artifactrevision.PlaceImport` 이고 API 의 import 도 `PlaceImport` 를 쓴다. available, 진행 중, 승인 대기, 요청 있음인 revision 은 그대로 두고 scan 은 succeeded 이다. report 에 가져올 revision 이 하나가 아니거나 artifact 가 soft delete 이거나 기본 storage 가 없거나, 요청한 vfolder 가 사라졌으면(`target_vfolder_requested` 가 true 이고 `target_vfolder_id` 가 NULL) scan 이 failed 이다. scan 이 끝나면 `credential_id` 를 비워 credential purge 가 기다리지 않는다. import 는 (registry, model)마다 진행 중 하나이다(model id 는 대소문자를 가리지 않는다. `uq_artifact_registry_scans_active_import`). 같은 model 의 두 번째 요청은 Conflict 이고 code 가 `artifact-registry-scan_create_conflict` 라서 다른 Conflict(`artifact-registry_update_conflict`)와 구분된다. 다른 model, 다른 사용자, registry 전체 scan 은 서로 차단하지 않는다. 전체 scan 은 import 가 아닌 scan 이 하나만 진행 중이다. report 적용은 artifact 와 revision 을 (registry, name), (artifact, version) 으로 upsert 하고(없으면 넣고 있으면 readme, 원본 시각만 고침, 마지막에 쓴 쪽이 이김) import 는 revision 을 `FOR UPDATE` 로 잠그므로 동시에 돌아도 서로의 행을 지우거나 덮어 깨지 않는다. 사용자가 자기 범위 credential 을 만들 수 있도록 `user_owner` 에 `credential` 의 다섯 연산이 있다. `manager seed apply` 를 다시 돌리면 기존 role 에 전파되므로 migration 은 필요 없다.
- 종류 column 에 unique key 가 있는 table(`client_ip_masking_policies.target_type`)의 두 번째 create 는 `db.TranslateError` 로 Conflict 가 된다.
- 다른 row 의 변경과 경쟁하면 안 되는 쓰기는 그 row 를 `FOR KEY SHARE`(label 대상의 `virtual_entities` node) 나 `FOR UPDATE`(target type 과 label 을 검사하기 전의 metric preset row) 로 읽는다.
- audit writer 와 login history 를 기록하는 store 는 같은 트랜잭션 안에서 masking 정책을 읽어 `client_ip` 를 마스킹한 값으로 기록한다(`clientipmasking.MaskWrite`). audit writer 는 조립이 `audit.New` 에 넣는 `audit.Masker`(`clientipmaskingstore.AuditMasker`)로 정책을 읽으므로, `store/api/audit` 은 엔티티 domain 을 import 하지 않는다. 검색도 읽는 트랜잭션 안에서 같은 정책으로 주소를 다시 마스킹하므로, 정책을 더 엄격하게 변경한 경우에만 이미 저장된 기록에도 적용된다.
- 모든 id 의 owner 가 없는 bulk get 은 `ReadBulk` 를 호출하지 않고 id 마다 Forbidden 실패로 답한다(`ReadBulk` 는 빈 item 목록을 거부한다). 정렬을 제공하는 entity 의 store 테스트는 `searchtest.CheckOrderIndexes` 를 order map 전체에 호출하고 뺀 정렬이 없다. 이 검사는 Seq Scan 만 보며, `0057_order_indexes.sql` 이 index 가 없던 정렬 field 에 `(column, id)` index 를 두고, 양방향에서 NULL 을 뒤로 보내는 nullable column 에는 `(column DESC NULLS LAST, id DESC)` 도 둔다.
- `retention_policies.retention_period` 는 `make_interval(days => ...)` 로 일 단위로 쓰는 interval 이다. store 는 interval 의 month, day, microsecond 로 일 수를 읽는다.
- label 에 쓰는 동작은 owner 를 이름으로 가리키므로 store 가 gate 가 판정하기 전에 primary 에서 label 의 owner 를 읽고, 본문이 그 row 를 다시 확인한다.
- audit log 읽기는 `ReadStandbyPermissionOnly` 로 선언하고, 쪽의 scope 는 쪽을 읽은 뒤 statement 하나로 읽는다.
- category 아래 preset 목록은 `pipeline.ReadNested` 이다. 부모의 gate 는 category 의 READ, 끝의 gate 는 preset 의 READ 이고, 읽을 수 없는 preset 을 뺀 뒤에 쪽을 자른다.
- `sqlc.yaml` 은 storage, vfolder, artifact table 의 FK column 을 참조하는 table 의 entity 타입으로 정한다. `tools/dbschema` 가 검사한다.
- 실행 환경 table(`execution_environments`)과 `agents.execution_environment_id` 는 `sqlc.yaml` override 로 `entity.ExecutionEnvironmentID` 타입이다. `agents.execution_environment_id` 는 nullable 이라 포인터이다. 실행 환경의 장치 속성 map column(`gpu_device_attributes`)은 jsonb 이고 sqlc 에서는 `[]byte` 이며, store 가 `domain/executionenvironment` 의 `DecodeStringMap`, `EncodeStringMap` 으로 변환한다.
- 자원 그룹은 실행 환경 하나에 속한다(`resource_groups.execution_environment_id`). `resource_group_node_label_values` 는 순서가 있는 node label 값을 갖고, 실행 환경마다 유일하다.
- 커널 요청은 agent 의 클러스터의 node label key 와 세션의 자원 그룹이 거기서 고른 값을 한 query 로 읽어 담는다.
- key 가 있고 값이 없으면(그룹이 클러스터에서 빠진 경우) runtime 은 Pod 를 만들지 않고 요청은 재시도한다. key 가 없으면 Pod 는 클러스터의 node label 을 그대로 쓴다.
- 복합 FK `(resource_group_id, execution_environment_id)` 가 값의 실행 환경을 자원 그룹의 것으로 유지한다.
- 둘은 `store/common/groupcluster` 가 저장한다. `Set` 은 자원 그룹의 클러스터와 값을 교체하고, `Leave` 는 자원 그룹에서 뺀다.
- 관계는 자원 그룹의 store 만 쓴다. 자원 그룹이 있는 실행 환경의 purge 와, 고른 값이 있는 실행 환경의 node label key 변경은 conflict 이다.
- worker 와 자원 그룹의 사용 확인은 이 관계를 읽는다. node label key 도 자원 그룹도 없는 환경의 보고는 agent 를 만들지 않는다.
- 자원 그룹의 수정은 agent 가 없는 경우만 클러스터를 처음 정하거나, 변경하거나, 비운다. node label 값은 agent 가 있어도 변경한다.
- 그룹의 클러스터 변경은 이전 클러스터도 잠근다. 그 클러스터의 수정이나 삭제를 기다리고, 그룹이 이미 빠진 경우 충돌로 끝난다.
- 자원 그룹의 수정은 쓴 뒤 그룹을 다시 읽는다. 잠금을 기다린 경우 쓰기의 `RETURNING` 은 기다리기 전의 label 값을 보여 준다.
- `agents.node_label_value` 는 노드의 그 label 값이다. 값이 없는 agent(`fake`, 실행 환경 없음)는 NULL 이다.
- SQL 함수 `agent_label_selected` 는 값이 NULL 이거나 agent 의 자원 그룹이 그 환경에서 고른 값이면 참이다.
- 배정과 자원 그룹의 남은 자원은 `schedulable` 과 함께 이런 agent 만 대상으로 한다. 읽는 store 들이 서로 import 하지 않아 함수로 둔다.
- `networks.owner_session_id` 는 `sqlc.yaml` override 로 `entity.SessionID` 타입이다. nullable 이라 포인터이다.
- `networks.allowed_scope` 는 `isolated`, `project` 이다(check 제약, 기본 `isolated`). `execution_environments.network_isolation` 은 `NOT NULL DEFAULT true` 이고 `gateway_namespace` 는 nullable 이며 빈 문자열이 아니다.
- migration 테스트는 migration 앞 schema 모양으로 row 를 넣고 검사할 migration 까지만 적용해 결과를 읽는다(`upThrough`, `openThrough`). 변환할 수 없는 row 가 있으면 migration 이 그 row 목록과 함께 멈춘다(`internal/store/common/migrate`). 테스트는 시작 지점까지 적용한 template DB 를 복제해 쓴다(`migrationtest.NewFrom`). 검사 영역의 테스트가 같은 seed 로 시작하면 before 의 migration 을 적용하고 seed 를 넣은 뒤 through 까지 적용한 template 을 복제한다(`migrationtest.NewSeeded`. before 의 파일이 through 에 같은 내용으로 있어야 한다). through 는 테스트가 나머지 migration 을 직접 적용하면 영역 앞까지이고, 결과만 읽으면 영역의 마지막 migration 까지다. 여러 migration 을 거친 최종 결과가 검사 대상이면 마지막으로 필요한 migration 까지만 적용하고 그 이유를 주석에 적는다. 새 migration 을 추가해도 지난 테스트의 기대값은 바뀌지 않는다. 영역 테스트는 자기 영역의 마지막 migration 에서 끝나므로, 세션, 저장소, 정책, 사용자, 배포 영역의 대표 row 를 넣고 전체 migration 을 적용하는 테스트(`full_apply_test.go` 의 `TestEveryMigrationAppliesTo...`)가 그 row 가 이후 migration 을 통과함을 검사한다. 영역의 모든 row 모양을 검사하지는 않는다.
- migration `0073_app_config_defaults.sql` 은 `dbtest.New` 가 만드는 모든 DB 에 슬롯 타입 `cpu`, `mem`(필수)과 app config 정의 3개를 넣는다. 그 이름의 슬롯 타입을 더하는 DB 테스트는 `ON CONFLICT DO NOTHING` 을 쓰거나 id 를 읽고, 자기 슬롯으로 세션을 만드는 테스트는 두 슬롯의 `required` 를 끈다(`sessiontest.New`, `sessionstoretest.New`). `TestAppConfigDefaultsSlotTypesEqualTheSeedFile` 이 두 행을 `seeds/manager/resource_slot_type` 과 같게 유지한다.
- migration `0093_public_app_config.sql` 은 네 번째 정의 `publicConfig` 와 그 `public` 허용 항목(rank 100)을 graph row 와 함께 넣는다.
- migration `0097_device_information.sql` 의 `agent_devices` row 하나는 노드의 장치 하나다. `(agent_id, device_uuid)` 는 사라진 row 를 포함해 유일하고, UUID 가 없는 장치는 위치(driver, pool, 장치 이름)로 유일하다.
- 장치, 커널, 커널 그룹, 리비전(요청한 종류), 배포를 기다리는 deployment group component(저장한 값)가 참조하는 장치 종류는 삭제되지 않고 `device_model_names` 는 종류와 함께 삭제된다. `kernel_devices` 는 커널과 함께 삭제되며 참조하는 장치의 삭제를 막으므로, 그 기록이 있는 agent 는 삭제되지 않는다.
- 제조사를 모르면 `device_models.vendor` 는 NULL 이다. 장치 종류가 있는 커널은 장치 메모리가 있고, 메모리만 있는 커널은 모델 이름이 없는 장치를 받았다. 모델 이름, 장치, 커널의 메모리는 참조하는 장치 종류의 메모리와 같다.
- `pipeline` 테스트 함수의 하위 테스트는 harness 마다 schema 하나를 두고 DB 하나를 함께 사용한다. 하나씩 실행하며, harness 는 생성 뒤에 추가된 `audit_logs` row 를 자기 것으로 본다. migration 된 테이블의 모든 row 를 검사하거나 DB 를 변경하는 검사는 DB 를 따로 만든다.
- 두 엔티티만 잇는 table 은 두 id 를 primary key 로 쓰고 `id` column 이 없다(`image_resource_limits`, `agent_deployment_relations`).
- row 를 변환하는 migration 은 변환할 수 없는 row 를 먼저 찾아 그 개수와 최대 20개의 이름과 함께 멈추고, 명세가 버리라고 한 row 는 개수를 `NOTICE` 로 남기고 버리며, 그 node 와 label, 공유, 그 row 가 scope 인 role 도 함께 삭제한다.
- worker 가 외부 runtime 에 보내는 요청은 `notification_deliveries`, `agent_image_purges` 처럼 `status`(`pending`, `succeeded`, `failed`) 하나를 가진 요청 row 로 저장한다. API 서버가 pending row 를 넣고 worker 가 한 번만 끝낸다(`WHERE status = 'pending'`). `agent_image_purges` 는 외부 runtime 이 없는 worker 도 요청을 failed 로 끝낸다.
- Storage Proxy 의 worker 키(`storage_proxy_worker_keys`)는 worker store 만 읽는다. 키는 `domain/secret` 의 암호화 형태로 저장하고 키 암호화 키는 worker 설정(`-storage-proxy-key-encryption-file`)에만 있으며, migration 은 이 table 을 어느 role 에도 주지 않는다. 운영자가 worker role 에만 `SELECT`, `INSERT` 를 주므로 API 서버는 읽지 못한다. 볼륨의 Storage Proxy 는 worker 설정(`-storage-proxies-file`)에서 오고, 설정하지 않은 경우 vfolder Machine 은 가짜 `StorageProxy` 를 그대로 사용하고, 하나 이상 설정한 경우 어느 것도 담당하지 않는 볼륨은 오류이다. 요청의 시도 상태(`storage_proxy_attempts`)는 작업마다 runtime object 에 붙는 한 행이고(`ON DELETE CASCADE` 외래 키이므로 vfolder 를 purge 하면 함께 삭제), worker role 은 이 table 에 `SELECT`, `INSERT`, `UPDATE` 가 필요하며, 시도의 첫 기록(`StartAttempt`)은 저장된 시도가 더 오래된 경우에만 성공하므로 두 기록자 중 하나만 만료를 기록하고, 시도의 갱신(`SaveAttempt`)은 만료를 변경하지 않는다.
- 사용자 디렉터리(`vfolder_user_directories`)는 vfolder 의 field 이다. vfolder 와 사용자마다 한 행이고 worker 에 자체 Machine 이 있다. API 서버는 vfolder 의 상태와 무관하게 세션 생성 트랜잭션에서 행을 `creating` 으로 기록하고, `failure_code` 가 `owner_mismatch` 나 `vfolder_failed` 가 아닌 `failed` 행은 `creating` 으로 되돌린다(`reset`). reset 은 이전 작업의 관측(`runtime_objects`)도 삭제한다. API 서버는 `storage_proxy_attempts` 를 변경하지 않는다. Storage Proxy 클라이언트가 최종 failed 상태나 거부된 요청을 읽을 때 시도를 dead 로 표시하므로 reset 뒤의 요청은 다음 시도이다. 사용자 디렉터리의 소유자나 mode 가 기대와 달라 커널이 종료되면, worker 는 세션의 `kernel_terminated` 전이에서 `ready` 행을 `creating` 으로 되돌리고 관측을 삭제하고 그 시도를 dead 로 표시한다.
- session 의 `kernels.id`, `kernel_groups.id` 는 field id 이고 `entity.KernelID`, `entity.KernelGroupID` 로 읽는다. 값 중 session create 가 정하는 것은 요청, 세션 프로필, resource group 기본값 순서로 채운다.
- session 의 앱(`session_apps`)은 session 의 field 이다. 두 세션 생성 경로가 생성 트랜잭션에서 main 커널 이미지의 label 과 `preopenPorts` 로 기록하므로, 이후에 label 이 바뀌거나 이미지가 삭제되어도 바뀌지 않는다.
- API 서버의 세션 생성은 앱마다의 ingress 게이트웨이 그룹 목록을 받는다. 앱의 항목 하나라도 이름이나 포트가 있으면 그 앱의 모든 항목을 세션과 함께 ingress frontend 로 만들고, 그 밖의 앱은 그룹만 `session_apps` 에 저장한다. 빈 목록으로 생성한 세션은 `sessions.ingress_on_app_start` 가 false 이다. replica 의 세션은 목록이 없으므로 true 이다.
- 세션 생성은 목록의 그룹을 id 순서로 `FOR SHARE` 로 잠근 뒤 허용을 확인한다. 그룹의 해제와 purge 는 생성의 commit 을 기다리고, 먼저 commit 한 해제는 거부 사유가 된다. 그룹만 저장하는 항목은 `ingressclaim.Create` 를 거치지 않으므로 이 잠금이 필요하다. 자원 그룹은 그 뒤에 잠기므로, 자원 그룹을 `FOR SHARE` 보다 강하게 잠근 쓰기는 ingress gateway 그룹을 기다리지 않아야 교착이 없다.
- 이미 있는 세션의 앱에 ingress 를 생성하는 `createSessionIngress` 는 세션 row 를 `FOR NO KEY UPDATE` 로 잠그고 상태를 확인한 뒤 `ingressclaim.CreateAppIngress` 를 호출한다. 같은 앱의 두 생성은 이 잠금으로 하나만 성공한다.
- 앱 시작(`StartApp`)은 ingress 가 없는 HTTP 앱이면 요청과 같은 트랜잭션에서 `CreateAppIngress` 를 호출한다. replica 세션, 빈 목록으로 생성한 세션, 64자를 넘는 이름은 제외한다. 쓰기 전에 생성 여부를 읽어 ingress 의 CREATE 를 묻고 session row 를 잠근 뒤 다시 읽는다. 잠근 뒤에만 생성해야 하면 conflict 이므로, 그 검사 없이 ingress 가 생기지 않는다. 앱 요청은 그 앱의 ingress 와 함께 읽고, API 는 ingress 의 READ 가 있는 호출자에게 응답한다.
- 저장한 그룹이 purge 되면 FK 가 `session_apps` 의 그룹을 NULL 로 설정한다.
- 이미지의 명령을 실행하는 kernel group(`runs_image_command`)은 세션을 생성할 때 이미지의 ENTRYPOINT 와 CMD 를 `image_command` 에 저장하므로, 이후에 다시 스캔해도 바뀌지 않는다. 시작 명령이 없는 replica 의 group 과 생성 요청에서 선택한 세션의 group 이 이 명령을 실행하고, 저장되지 않은 명령을 선택한 요청은 Conflict 로 거부한다. NULL 은 저장되지 않은 명령이고 빈 배열은 명령이 없는 이미지이다.
- session 앱의 시작과 중지 요청(`session_app_requests`)은 session 의 field 이다. API 서버는 session row 를 잠근 뒤 같은 main 커널과 앱의 `pending` 요청을 `superseded` 로 끝내고 새 `pending` 요청을 기록한다. 커널과 앱마다 `pending` 요청이 하나임은 partial unique index 가 보장한다. `running` 요청은 대체하지 않는다. worker 의 routine(`worker/periodic/sessionapp`, store 는 `store/worker/sessionapp`)은 kernel 을 호출하기 전에 `pending` 을 `running` 으로 변경해 commit 하고, 같은 커널과 앱에 `running` 이 있으면 다음 요청을 가져오지 않는다. 끝난 session 이나 kernel, current 가 아닌 kernel 의 요청은 전달하지 않고 `failed` 로 끝낸다. 끝내는 쓰기는 `status = 'running'` 이 조건이다. API 서버는 요청을 commit 한 뒤 `session_app_request` 를 알려 routine 을 깨운다. 알림이 없으면 routine 이 2초마다 `pending` 요청을 읽는다. `running` 요청은 lease 를 얻은 직후, claim 에러 직후, 그리고 1분마다 partial index 로 읽는다. 인자와 환경 변수의 값은 API 응답, 에러, audit record 에 넣지 않는다. 요청은 session 의 READ 로 session 아래에서 검색하고 id 로 조회한다. 끝난(`succeeded`, `failed`, `superseded`) 요청은 `sessions` 보관 기간 정책이 `updated_at` 부터 세어 삭제하므로, 요청을 끝내는 쓰기는 `updated_at` 을 함께 변경한다.
- session API 는 `max_tier`, `max_containers_per_session` 같은 정책 값을 적용되는 정책 중 가장 낮은 값으로 검사한다. domain 범위 검색은 공통 패키지에 형태가 없어 `NotImplemented` 로 거부한다. kernel group relation filter(`kernelGroupEnviron`, `kernelGroupResourceSlots`)는 session 의 kernel group 을 거치는 두 단계 relation 이다. scoped 검색에서 agent 의 `sessions`, `kernels` filter 와 session group 의 `sessions` filter 는 호출자가 읽을 수 있는 session 만 보므로 읽을 수 없는 관련 row 는 없는 것으로 보인다. `Gate.Unrestricted` 를 통과하는 호출자와 global(admin) 검색은 제한하지 않는다. 정수 filter 와 label filter 는 처리한다. NULL 을 담을 수 있는 column(`tag`, `batch_timeout_sec`, `network_id`, `session_group_id`, `replica_id`, `user_id`, `requested_starts_at`, `started_at`, `terminated_at`)의 not 연산은 NULL row 도 고른다.
- session create 는 사용자, project, domain 마다 자기 `resourcePolicyId` 의 정책(모든 자원 그룹을 합친 대기 세션)과 자원 그룹 연결의 정책(그 그룹의 대기 세션)을 따로 센다. 센 뒤 insert 까지 세 owner 의 advisory lock 을 잡는다. 요청이 이름 지은 image, vfolder, network, session group, 의존 세션의 READ 는 `References()` 로 pipeline 이 쓰기 전에 결정하고 거부는 거부로 기록된다. 세션 프로필이 채우는 image 와 vfolder 는 프로필을 푼 뒤에야 알 수 있어 쓰기 안에서 `Gate.Single` 로 본다.
- session 응답의 domain, main kernel group, allocation, 의존 세션은 `Details` 가 목록 전체에 대해 한 번에 읽는다. REST 의 `dependencies` 는 읽을 수 있는 의존 세션만 `BulkGet` 으로 한 번 더 읽어 채우고, `designated_agents` 는 agent 엔티티의 읽기가 없어 비어 있다. GraphQL 의 `Session.kernelGroups`, `kernels`, `mainKernelGroup`, `KernelGroup.kernels` 는 요청 안의 부모를 모아 `KernelGroupsOf`, `CurrentKernelsOf` 로 한 번에 읽는다.
- session 의 kernel group 과 kernel 은 session 의 READ 로 한 번에 읽고, filter, 정렬, page 는 `domain/session` 의 `SelectKernelGroups`, `SelectKernels` 가 메모리에서 한다.
- session REST 응답의 `domain_id`, `main_kernel_group_id`, `resource_allocation` 은 store 의 `Detail` 한 번으로 읽는다. `designated_agents` 는 읽는 store 가 없어 빈 목록이다.
- session 목록의 모든 정렬 field 는 `sessions` 의 index 가 처리한다(`TestSearchOrdersAreServedByAnIndex`). kernel 목록 필터의 `sessionId` 는 부모 session 의 kernel 에 적용한다.
- session create 의 kernel 은 `cluster_idx` 를 role 안에서 1 부터 매기고 hostname 은 `<role><cluster_idx>` 이다(main 의 `expand_kernel_groups_rule` 과 같다). 이름 없는 mount 의 도착 경로는 `/home/work/<vfolder 이름>` 이다.
- session 의 GPU slot 은 `cuda.mem` 하나다. `kernel_groups.cuda_devices` 는 kernel 하나가 받을 전체 장치 수이고(그 kernel 의 `cuda.mem` allocation 은 `requested` 가 0 이며 `ReserveAllocations` 가 `reserved` 를 `cuda_devices` × kernel 의 `device_memory` 로 확정한다), worker 의 배치는 `FindAgents` 가 준 agent 를 순서대로 `devicecount` 와 `gpufit` 으로 보고 첫 agent 와 kernel 마다의 장치 종류, 메모리를 `kernels` 에 기록한다. 장치는 agent 를 잠근 뒤 다시 읽어 판정한다. 배치 후보 조회는 같은 판정으로 GPU 를 받을 agent 가 없는 session 을 빼고, 한 번에 16 page(page 는 후보 한도)까지 읽은 뒤 다음 조회에서 이어 읽는다. 이 조회는 snapshot 없이 pool 로 읽는다. 잘못 고른 후보는 잠금 뒤 다시 판정하는 배치에서 대기한다. 배치 계산 API(`session.Placement`)는 같은 장치와 점유를 `devicecount` 로 읽어 `gpufit` 으로 판정하므로 배치가 고를 agent 와 장치 종류로 응답한다. 들어갈 수 없는 요청의 slot 과 장치 종류별 GPU 부족량은 노드 하나의 `gpufit.Measure` 한 번에서 함께 나온다. 이 측정은 kernel 을 배치와 같은 순서로 놓는다. `ReserveAllocations` 는 `requested` 도 정산량으로 변경하고, 한도 조회(`UserExceeds`, `ProjectExceeds`, `DomainExceeds`)는 배치를 기록한 뒤 실행해 장치 단위 kernel 을 `cuda_devices` × kernel 의 장치 메모리로 센다. 생성 때의 pending 한도는 장치 단위를 세지 않는다. `scheduling_profiles.cuda_share_unit_memory` 는 `cuda.shares` 하나의 메모리다.
- session 생성은 kernel group 을 넣기 전에 요청한 장치 종류를 id 순서로 `FOR KEY SHARE` 잠근다. merge 가 두 종류를 id 순서로 잠그므로 교착하지 않는다.
- kernel 관측도 기록한 장치의 장치 종류를 같은 순서로 잠근 뒤 kernel 에 기록한다. node 보고 뒤의 채우기도 같고, 그다음 잠긴 kernel 은 건너뛴다. node 보고의 트랜잭션은 kernel 을 잠그지 않는다.
- session 의 kernel 목록은 rerun 으로 끝난 kernel 까지 읽고, `state` 조건이 없으면 현재 kernel 만 남긴다(`SelectKernels`).
- kernel 과 kernel group 은 `BulkGetKernels`, `BulkGetKernelGroups` 가 id 로 읽는다. `rbac.BulkFieldOwners` 와 `FieldOwners` 로 소유 session 을 transaction 안에서 찾아 그 session 의 READ 로 gate 한다. 다른 사용자의 session 에 속한 id 와 없는 id 는 같은 실패다. `Kernel`, `KernelGroup` node 로더와 REST `GetKernel` 이 이것을 쓴다.

## pipeline 은 본문 앞뒤에 단계를 실행한다

![pipeline](docs/pipeline.ko.svg)

| 단계 | write | read |
|---|---|---|
| caller | actor, request id, client IP, action id | actor |
| guard | 빈 입력, 중복을 트랜잭션 전에 거절 | 같음 |
| position | commit 뒤 write position 기록. 권한 graph 를 변경했으면 permission position 도 | 없음 |
| tx | primary, READ COMMITTED | write position 으로 pool 선택, REPEATABLE READ READ ONLY |
| audit | change mark 를 넣고 savepoint 안에서 안쪽을 실행한 뒤 결과를 audit row 로 기록 | 없음 |
| gate | `rbac.Requirement` 판단 | 같음 |

- 단계 목록은 pipeline 안에 고정합니다.
- 권한 graph 를 변경한 쓰기는 전역 permission position 을 올립니다. 그래서 다른 사용자의 다음 읽기가 그 변경을 보지 못한 standby 로 가지 않습니다. 같은 쓰기가 생성하는 entity 의 relation(`row.LinkCreated`)는 올리지 않습니다.
- 읽기 트랜잭션은 gate 와 본문이 같은 snapshot 을 봅니다. 쓰기는 행 lock 과 조건부 update 로 경합을 정합니다.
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
func Authorize[T any](ctx context.Context, env Env, a Authorizer[T]) (T, error)
func ReadPublic[T any](ctx context.Context, env Env, r PublicReader[T]) (T, error)
func ReadSignedIn[T any](ctx context.Context, env Env, r SignedInReader[T]) (T, error)

type Writer[T any] interface {
	Requirement() rbac.Requirement
	Write(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}
```

| `rbac.Requirement` | 판단 |
|---|---|
| `SingleRequirement` | id 하나 |
| `GlobalRequirement` | global |
| `ScopeRequirement` | scope 전부. `Op` 가 통과시키지 않는 scope 가 하나라도 있으면 전부 거절 |
| `RelationRequirement` | relation 의 양 끝 |
| `MembershipRequirement` | 프로젝트의 `user` 타입 비트. `pipeline.Join`, `pipeline.Leave` 만 받는다 |
| `FieldRequirement` | 소유 entity 전부의 READ. 하나라도 거부되면 field row 의 전역 READ. `Global` 이 zero 값이면 대신 판단하는 것이 없음 |
| `FieldOwnerRequirement` | id 만 받는 field row 의 소유 entity 에 대한 비트. 소유 entity 는 gate 전에 `FieldOwnerResolver` 가 읽음. 없는 row 와 거부된 소유 entity 는 같은 `InvalidInput`. `Read` 를 지정하면 거부된 소유 entity 를 모두 읽을 수 있는 호출자는 `Forbidden`. 이때는 row 가 있다는 것이 드러남(ingress 접근 토큰의 발급과 purge, ingress frontend 의 추가, 수정, 해제, deployment 의 ingress 생성). `SelfOnly` 연산은 소유자 본인과 superadmin 만 통과(metric chart) |
| `FieldOwnerCandidatesRequirement` | 소유 entity 가 여럿인 field row 의 후보 소유 entity 중 하나라도 비트를 가지면 통과. 아니면 field row 의 전역 READ. 후보는 gate 전에 `FieldOwnerResolver` 가 읽음. 둘 다 통과하지 못하면 `InvalidInput`, 전역 READ 를 통과하면 없는 row 의 `NotFound` |
| `AnyOfRequirement` | 선택지를 차례로 시도해 통과하는 첫 선택지로 통과. 모두 거부되면 첫 선택지의 거부. 참조(`References()`)에 든 `AnyOfRequirement` 는 감사 항목의 종류와 대상을 변경하지 않는다. 참조는 본 요구 뒤에 결정하고 중간에 오류가 나도 플래그를 되돌린다 |
| `SuperadminRequirement` | superadmin 역할. 권한 그래프를 읽지 않음 |
| `MonitorReadRequirement` | superadmin 이나 monitor 역할. READ 에만 씀. 권한 그래프를 읽지 않음. `AnyOfRequirement` 의 선택지가 될 수 없음 |
| `BulkRequirement` | 항목마다 `Targets`. 거부된 항목만 실패 |
| `ScopeEachRequirement` | 부모마다 따로 scope 로, 하위 종류의 READ 로 판정. 거부된 부모의 목록은 비고 나머지는 읽음(`ReadUnder` 는 부모 하나의 경우이고 부모가 없거나 둘 이상인 scope 는 InvalidInput) |
| `NestedRequirement` | 부모마다, 끝마다. `ReadNestedSessions` 와 `ReadNestedReadable` 는 끝(session, ingress)을 id 로 판정하지 않고 statement 의 조건으로 판정 |
| `ReadReadable` 의 `rbac.BulkOp` | 부모 scope 가 없는 최상위 검색에서 호출자가 READ 를 가진 entity. superadmin 과 monitor 는 `Gate.Unrestricted` 로 전체를 읽고, 그 밖의 호출자는 `Candidates` 중 `Gate.Bulk` 가 허용한 id 만 읽는다. 읽을 수 있는 entity 가 없으면 거부가 아니라 빈 결과이다. `Candidates` 는 크기가 제한된 집합이어야 한다(gate 가 모두 판정한다). 큰 table 은 id 를 page 로 나눠 읽고 검색의 필터로 좁힌다 |
| `Authorize` 의 `Candidates` | `Requirement` 가 거부되면 하나씩 판정하는 후보. `MaxDecided` 를 넘으면 `InvalidInput`, `MaxAllowed` 를 넘으면 `MaxAllowed+1` 개에서 멈추며 호출하는 쪽이 넘었음을 확인한다 |

- `Referencer.References()` 는 주 요구 다음에 판정할 요구를 추가한다(세션이 참조하는 image 의 READ, 입력이 정한 field 의 superadmin). 하나라도 거부되면 호출이 거부된다. 로그인 전 읽기는 `pipeline.ReadPublic`(actor 도 gate 도 없음)이고, 요청에 답하는 읽기는 public scope 만 읽으며 row 는 public singleton 을 scope 로 고정한 `PublicSearch` 로 읽는다. acting user 없는 서버의 읽기와, operation 의 요구나 참조를 정하기 위한 앞선 읽기도 `ReadPublic` 이다. 로그인 전 읽기의 경로는 method 와 `/api` 를 붙인 전체 경로로 entity 의 slot 의 `openPaths()` 에 적고 `newHandler` 가 인증 없이 연다(`middleware.Open(...).Except(Authenticate)`). 인코딩된 경로는 인증한다. field 소유자 거부는 감사에 거부로 남고, any-of 쓰기는 통과한 선택지의 모양으로 남는다. 사용법은 `store/api/pipeline/AGENTS.md`.
- 누구에게나 공개하는 목록(metric preset, data source 이름 등)의 읽기는 `pipeline.ReadSignedIn`, `ReadSignedInBulk` 입니다. actor 가 있으면 통과하고 권한 그래프와 audit entry 가 없습니다. 표준 동작(get, bulk get, 검색)은 `standard.SignedInGet`, `SignedInBulkGet`, `SignedInSearch` 를 거칩니다. 소유자, scope, 권한 타입이 없는 목록에만 씁니다.
- `rbac.Permission` 은 권한 비트입니다. `Requirement` 는 동작(비트를 담은 `Operation`)과 그 비트가 필요한 대상을 함께 담습니다.

## 읽을 수 있는 session 과 ingress 의 조건

- 목록 statement 가 session 을 요청자의 READ 로 거를 때는 `search.ReadableSession` 조건(`rbacstore.ReadableSQL`)을 씁니다. 모든 session 을 읽는 사용자(`Gate.Unrestricted`)는 조건이 없습니다.
- ingress 나 그 field 를 요청자의 READ 로 거를 때는 `search.ReadableEntity` 조건(`pipeline.ReadNestedReadable`)을 씁니다. ingress id 를 먼저 읽지 않습니다. 프로젝트가 소유한 ingress 는 `search.OwnedBy` 로 고르며 공유받은 것은 빠집니다.
- 권한 규칙은 `SelectGrantedBits` 와 `ReadableSQL`(`store/api/rbac/readable.go`) 두 곳에 있습니다. sqlc query 는 검색 틀의 조건에 넣을 수 없어서이며 둘은 함께 수정합니다. `TestReaderOwned` 가 모든 case 에서 두 결과를 대조합니다.

## 소유된 deployment 는 `deployment` 의 권한으로 판단한다

- model deployment 는 자신의 graph node 와 권한 타입이 없습니다(BEP-1092). node, 권한 타입, share cap 은 같은 id 의 `deployment` 것이므로 deployment 나 그 field 를 판단하는 경로에 소유자를 위한 규칙이 필요 없습니다.
- model 동작은 `deployment` 타입과 deployment 의 id 를 지정합니다. 감사 기록, 라벨, share 도 deployment 의 것입니다. id 타입은 `entity.DeploymentID` 이고 에러 종류도 `deployment` 입니다.
- `deployment` 나 `ingress` 를 대상으로 한 share 생성은 대상 row 를 `FOR SHARE` 로 잠급니다. 대상의 purge 는 share 생성의 commit 을 기다린 후 share 와 node 를 함께 삭제합니다. 이미 purge 된 ingress 의 share 생성은 NotFound 입니다.
- model revision 은 장치 수(`cuda_devices`)도 자신의 column 에 저장합니다. history 한도가 deployment revision 을 삭제해도 값이 남습니다.
- `0114_model_deployments_as_deployments.sql` 이 `model_deployment` 타입의 node, share, 라벨, field, 감사 기록, 권한 비트를 `deployment` 로 옮겼습니다. graph 간선은 판단에 쓰던 `model_deployment` node 의 것을 따르고, `deployment` node 에만 있던 간선은 삭제합니다. 테스트는 `store/common/migrate/model_deployments_as_deployments_test.go` 입니다.

## deployment group 의 row

- group row 를 삭제하면 component 와 의존이 cascade 로 삭제됩니다(`migrations/0089_deployment_groups.sql`). 의존 관계의 접근 토큰은 같은 트랜잭션에서 먼저 삭제하며, component 를 삭제할 때도 같습니다. project 와 user 의 purge 는 group row 가 남아 있으면 기다립니다.
- `depends_on_component_id` 의 FK 는 commit 시점에 검사합니다. 즉시 검사는 group 삭제의 cascade 도중에 실패할 수 있습니다. 다른 component 가 의존하는 component 의 삭제는 문장이 아니라 commit 에서 실패하므로, 요청을 409 로 거부하려면 삭제 전에 의존을 조회해야 합니다.
- 제약과 cascade 의 검사는 `store/common/migrate/deployment_groups_test.go` 에 있습니다.
- component 의 `ready_at` 은 한 번 준비됐는지를 기록합니다(`migrations/0092_deployment_group_component_ready_at.sql`). `creating`, `ready` group 모두 의존 대기 시간은 준비된 적이 없는 component 에만 적용합니다(`store/worker/deploymentgroup/doc.go`).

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
- soft delete 가 없는 entity 는 `standard.Lifetime` 을 구현하지 않습니다.
- soft delete 가 없는 entity 의 종료 요청은 `standard` 에 그 함수가 생길 때까지 deployment 만의 임시 예외입니다. store 의 `pipeline.Writer` 타입이 `desired_state` 를 쓰고 history 기록과 wakeup 을 직접 호출합니다. `standard` 에 함수가 생기면 그 함수를 호출하도록 교체합니다.
- 정렬 field 가 NULL 가능 컬럼이면 `search.NullableCol` 로 매핑합니다. `search.Col` 로 매핑하면 내림차순에서 NULL 행이 앞에 옵니다.
- store 테스트는 `searchtest.CheckOrderIndexes` 로 정렬 field 마다 index 를 확인하고 뺀 field 가 없습니다. 새 정렬 field 는 migration 으로 index 를 함께 추가합니다.
- store 는 생성자에서 만든 `search.FilterSpec` 에 필터 field 마다 column 을 선언하고, `FilterSpec` 이 And, Or, Not 을 포함한 필터를 `Cond` 로 변환합니다. 선언은 `searchtest.CheckFilterColumns` 가 DB 없이 검사합니다(`storagegroupstore`). 요청마다 다른 제한(관계 필터의 읽을 수 있는 id)을 받는 선언은 요청마다 만듭니다(`agentstore`).
- 이 검사는 케이스가 not 연산자(`NotEquals`)를 사용하는 경우에만 NULL 가능 column 의 잘못된 선언을 잡습니다. `Equals` 는 `Match` 와 `MatchNullable` 의 SQL 이 같습니다.

## entity 는 행 interface 한 벌을 구현한다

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
- update 가 다른 entity 도 변경하는 entity 의 `Edit` 은 `pipeline.AuditTargeter` 를 구현하고, `standard.Update` 는 그 대상을 감사 항목에 추가합니다. 그 `Edit` 값은 update 한 번마다 만듭니다. 기본 표시를 옮기는 ingress gateway group 이 그렇습니다.
- 상태가 없는 entity 의 즉시 purge 는 `standard.PurgeNow`, `PartialBulkPurgeNow` 입니다. 자기 id 로 gate 를 결정하는 entity(`Ops().Purge`)만 씁니다. 소유자로 gate 를 결정하는 entity(entitylabel)는 쓰지 않습니다. entity 는 `Immediate`(`Rows` 에 `Lock`, `PurgeRow` 를 추가한 것)를 구현하고 `standard.Env.Graph` 를 채웁니다(비어 있으면 `Ops().Purge`, `PartialBulkPurge` 의 동작 이름을 가진 Internal 오류). `Lock` 은 `FOR UPDATE` 로 읽는 쿼리이므로 settings store 는 새로 만듭니다. `PurgeRow` 의 삭제 문은 `db.TranslateError(err, type, errcode.Purge)` 로 감싸야 FK 위반이 Conflict 가 됩니다. row 잠금, 삭제(`row.Purge`), graph teardown 이 한 트랜잭션이고 삭제한 row 를 반환합니다. gate 를 통과한 요청에서 없는 id 는 NotFound 이고, 권한 없는 사용자는 id 가 없어도 Forbidden 입니다. 전역 gate(`GlobalRequirement`)로 판정하는 id 있는 entity 의 update, purge 는 `standard.Update` 와 `standard.PurgeNow` 를 사용하지 못합니다. 둘은 id 의 `SingleRequirement` 를 사용하기 때문이고, 그 쓰기는 `pipeline.Writer` 를 직접 구현합니다.
- 자식 table 이 있는 entity 의 `Searchable` 이 `Filler`(`Fill(ctx, tx, items)`)도 구현하면 `GlobalSearch` 가 빈 page 가 아닐 때 한 page 의 항목으로 한 번 호출합니다. `Fill` 은 자식 row 를 한 번 읽어 항목에 채우고 항목의 순서와 개수를 변경하지 않습니다. Get, BulkGet, ReadNested 의 `Rows.Read` 는 `Fill` 을 호출하지 않으므로 스스로 자식을 채웁니다. 테스트 함수 안의 지역 `var _ standard.Filler[T] = ...` 로 구현을 단언합니다(package 수준 var 는 lint 규칙이 금지합니다).
- `Rows` 가 `BulkRows`(`ReadMany(ctx, tx, ids, op)`)도 구현하면 `standard.BulkGet` 은 요청의 id 를 한 번에 읽습니다. 돌려주지 않은 id 는 `Read` 로 읽어 단건과 같은 에러를 냅니다. 다른 `Rows` 는 id 마다 `Read` 합니다.
- standard 는 `Change` 가 `Changed` 이면 전이 기록을 쓰고, purge 요청이면 커밋 후 깨우기를 보냅니다. `Missing` 은 NotFound 입니다.
- standard 의 동작은 `store/api/standard` 에서 entity 패키지 없이 테스트용 table `widgets` 로 확인합니다(`widget_test.go`). `standard`, `pipeline`, `search` 의 테스트 파일이 entity 패키지를 import 하면 depguard 가 실패합니다.
- entity 별 구현체는 `store/api/<entity>` 와 `store/worker/<entity>` 에만 있습니다.
- 행마다 함께 읽는 자식 table(`image_resource_limits`)이 있는 entity 의 전역 검색은 `Searchable` 과 `Filler` 로 구현해 standard 로 실행합니다. 전역이 아닌 검색(scope, public, 부모 아래 목록)은 standard 에 대응하는 함수가 없어 한 page 의 자식 행을 statement 하나로 더 채우는 `pipeline` read 타입입니다.
- update 는 파생 값(labels 에서 `images.accelerators`)을 읽기 전에 행 잠금을 잡고, 제한 FK 때문에 `purging` 에 머물 요청(deployment revision preset 이 참조하는 image 의 purge 요청)은 같은 잠금 아래에서 conflict 로 거부합니다.
- `images.entrypoint`, `images.cmd` 는 namespace 스캔이 upsert 때마다 image config 의 값으로 변경합니다. NULL 은 읽은 값이 없음(스캔 전이거나 저장할 수 없는 값)이고, 명령이 없는 이미지는 빈 배열입니다.
- entity store 테스트는 `export_test.go` 의 `SpecOf` 로 `searchtest.CheckOrderIndexes` 를 호출해 정렬 field 마다 index 가 있는지 확인합니다. 이 검사는 실행 계획만 읽으므로 함께 사용하는 읽기 전용 DB(`dbtest.ReadOnly`)에서도 실행하고, domain store 테스트가 그렇게 합니다.
- namespace 를 `purging` 으로 두는 테스트는 `desired_state = 'purged'` 도 함께 둡니다. `ck_container_registry_namespaces_purge_request` 가 그것 없는 `purging` 행을 거부합니다.
- scoped search 는 권한을 먼저 확인한 뒤 요청의 namespace 가 모두 있는지 확인합니다(없으면 not found). 거부된 요청은 namespace 가 있는지 드러내지 않습니다.
- soft delete 가 없는 entity(container registry 서버)는 `Lifetime` 없이 `Rows`, `Edit`, `Searchable` 만 구현합니다. 이 entity 의 purge 요청은 `standard` 에 함수가 없어 store 가 아직 제공하지 않습니다.
- 상태가 있는 부모 아래의 자식 row(서버 아래의 container registry namespace)를 생성할 때는 `row.Precondition` 이 부모를 공유 잠금으로 읽는다. 부모가 없으면 not found 이고, purge 가 요청되었거나 진행 중이면 conflict 다.
- 프로젝트와 사용자 레시피의 생성은 생성자 row 를 `FOR KEY SHARE` 로 잠근 후 프로젝트나 사용자의 state 를 `row.Precondition` 에서 `FOR SHARE` 로 읽습니다. scope 의 soft delete 와 생성은 순서대로 처리됩니다. 그다음 모든 레시피 생성은 리비전이 참조하는 row 를, 그 row 의 id 를 담는 row 를 저장하기 전에 table 별로 id 순서대로 `FOR KEY SHARE` 로 잠급니다(실행 엔진, 실행 엔진 옵션, 이미지, vfolder, 장치 종류). 없는 row 는 그것을 적은 항목과 함께 거부합니다.
- 다른 row 의 값(namespace 의 서버 종류)이 필요한 검사는 생성에서는 `row.Precondition` 에서, 수정에서는 `row.Updater` 의 `Update` 에서 같은 트랜잭션으로 그 row 를 읽어 실행한다.
- `searchtest.CheckOrderIndexes` 는 entity store 의 정렬 field 를 검사한다. container registry 서버의 `url` 정렬은 `container_registries(url, id)` index 가 처리한다.
- purge 요청이 있는 entity 의 기본 검색(filter 에 state 가 없으면 `state = ready`)은 `desired_state` 가 `purged` 이고 `state` 가 `ready` 인 row 도 반환한다. worker 가 `purging` 으로 변경하면 결과에서 빠진다.
- 사용자와 project 는 상태가 있어 domain 처럼 delete 하고 worker 가 purge 합니다. 개인 project 의 delete 와, 소유자가 있는 개인 project 의 purge 요청은 update 문이 거부하는 conflict 입니다. user store 는 `Deps` 로 `user.PasswordHasher` 를 받고(`PBKDF2Hasher`: Python manager 와 같은 `pbkdf2_sha256$<rounds>$<salt>$<hash>`, 600000 rounds, 32바이트 salt, hex), 비밀번호 없이 만든 사용자는 `users.password` 를 NULL 로 씁니다. 사용자 create 는 같은 transaction 에서 그 사용자의 개인 project(`project.PersonalName`, project 의 기본 정책)도 만듭니다.
- store 패키지는 함수 타입 필드, 함수 인자, 함수 literal 을 쓰지 않습니다. 이 모듈 밖 함수의 인자만 예외입니다 (`pgx.BeginFunc`, `pgx.CollectRows`).
- app config 의 세 entity 는 한 package 를 공유한다(`store/api/appconfig`, `domain/appconfig`): definition, allow list item, fragment. store 타입은 entity 마다 하나다.
- error log 의 filter 변환은 함수 값 없이 타입 인자를 가진 함수(`valueCond`)가 한 column 의 같음, 다름, 포함 연산을 조건으로 변환한다.
- filter 의 빈 `AND`, `OR`, `NOT` 목록은 조건을 만들지 않는다. 변환 계층과 store 가 모두 건너뛴다. 정수 column 의 빈 filter(`rank: {}`, `requestStatus: {}`)는 `InvalidInput` 이다.
- 정수 입력(`rank`, `requestStatus`)은 store 에 접근하기 전에 API 변환 계층(`appconfigapi.Rank`, `errorlogapi.RequestStatus`)이 32비트 범위를 검사하고, 범위 밖이면 `InvalidInput` 이다.
- field 를 만드는 쓰기(error log)의 감사 대상은 요구 조건의 owner 하나이다. 성공한 쓰기(단건, 일괄의 항목)의 감사 기록은 대상마다 1건이므로 `AuditTargets` 로 같은 대상을 다시 알려도 기록이 늘지 않는다.
- 이름으로 fragment 를 생성할 때 definition 이 없으면 요청 본문의 참조가 틀린 것이므로 `InvalidInput`(400)이다. 행 없음이 `NotFound` 가 되지 않도록 조회는 `:many` 이다.
- allow list item 을 없는 definition id 로 생성하면 외래 키 위반이 `InvalidInput`(400)이 된다.
- allow list item 이 없는 definition 의 fragment 생성은 `InvalidInput` 과 메시지로 답한다.
- app config 의 병합 읽기(`ReadMerged`)는 `pipeline.Read` 로 요청자의 user scope 안에서 gate 를 묻고 standby 에서 읽는다. 로그인 없는 읽기(`ReadPublic`)는 `pipeline.ReadPublic` 의 `PublicReader` 를 직접 구현한다. public row 는 scope id 가 NULL 이라 `PublicSearch` 의 문장(scope id 가 public singleton)이 맞지 않아서, public fragment 만 읽는 병합 조회를 쓴다.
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
- worker 의 store 쓰기는 lease term 을 확인하지 않습니다. 예외는 `store/worker/agent` 의 `ReportFromEnvironment` 로, 트랜잭션에서 lease row 를 `FOR SHARE` 로 읽고 다른 term 이나 holder 의 쓰기를 거부합니다. `store/worker/lease` 밖에서 `leases` table 을 읽는 곳은 여기 하나입니다. `agents.execution_environment_id` 는 `ON DELETE RESTRICT` 라서 agent 가 이름을 지은 환경은 purge 할 수 없습니다. `store/worker/lease` 의 `DeleteRemovedEnvironmentLeases` 는 lease 이름에서 환경 id 를 뽑아 `NOT EXISTS` 가 `execution_environments` 의 primary key 를 사용하게 합니다. lease 이름의 접두사 비교는 `leases` 를 훑으므로 쿼리에 `@sqlc-vet-disable` 을 표시했습니다.
- scheduler 의 advisory lock 은 배정끼리만 순서를 정합니다. 한 scan 의 대기 세션 사이의 순서는 이 lock 이 아니라 배치 전이의 `Ordered`(`domain/worker.Transition`)가 정합니다. Reconciler 가 그 세션들을 묶음 하나로 적용한 후에 다시 조회합니다. 배정은 고른 agent 를 `FOR SHARE` 로 잠급니다. 이동 및 `schedulable` 변경과 충돌하고, 다른 shared lock 이나 외래 키 확인과는 충돌하지 않습니다. 바뀐 agent 를 고른 세션은 `pending` 으로 남습니다.
- `ReportFromEnvironment` 는 node label key 가 있는 클러스터의 agent 를 그 값을 고른 자원 그룹에 둡니다. 고른 그룹이 없으면 새 agent 는 만들지 않고 있는 agent 는 그대로 둡니다.
- 그 그룹은 `FOR SHARE` 로 잠가 읽습니다. 그룹의 클러스터 변경은 보고를 기다린 뒤 agent 를 보거나, 먼저 커밋해 보고에 그룹이 없게 합니다.
- `ReportFromEnvironment` 는 끝나지 않은 세션의 커널이 실행 중인 agent 를 옮기지 않습니다. `force` 없는 api 의 이동과 같습니다. 행 잠금은 보고한 column 의 UPDATE 가 잡은 것입니다. 지정(designate)만 한 세션이 있는 agent 는 그룹을 변경합니다.
- 강제 이동은 agent 다음 세션을, 배정은 세션 다음 agent 를 잠급니다. 그 agent 를 지정한 pending 세션에서 둘이 교착할 수 있습니다. 데이터베이스가 이동을 끝낸 경우 이동의 transaction 을 재실행해(pipeline 절) 배정 후 성공하고, 배정을 끝낸 경우 배정은 다음 주기에 다시 실행됩니다.
- actor 는 진입점(API 인증 미들웨어, worker)이 context 에 넣고, history 는 context 에서 읽습니다. context 에 actor 가 없으면 에러입니다.
- API 서버의 history 조회(`store/api/history`)는 `transition_history` 와 함께 `runtime_observations` 를 읽어 최신 순으로 합칩니다. 관측은 category `observed_state` 의 기록이며, `to_state` 는 관측한 state, `from_state` 는 같은 외부 객체의 앞 관측의 state 이고 actor 는 없습니다. actor 나 `from_state` 조건은 관측을 제외합니다. offset 쪽은 두 table 을 쪽의 끝까지 읽으므로 `Options.MaxOffset` 이 offset 을 제한합니다. category 조건이 한 table 만 고르면 그 table 만 읽습니다. cursor 쪽은 두 table 의 항목을 `(created_at, id)` 의 최신 순으로 정렬합니다.
- session template(`store/api/sessiontemplate`)은 desired state 가 없으므로 purge 가 행을 바로 삭제하고(`standard.PurgeNow`), soft delete 된 template 만 purge 합니다. kernel group, 환경 변수, resource slot, mount 는 자식 table 의 행이며 update 가 전체를 변경합니다.
- 삭제한 session template 의 update 는 `lifecycle.Conflicts.Update` 의 충돌 `the session template is deleted` 로 응답한다.
- 다른 table 의 외래 키로 도메인에 이어지는 table 은 도메인 purge 조회에서 따로 읽지 않는다. `networks` 는 project 에 속하므로 도메인 purge 는 project 만 읽는다.
- 사용자와 project 는 소유자가 있다. 도메인의 purge(개인 project 는 소유자인 사용자의 purge)가 `ready` 나 `deleted` 인 하위에 `desired_state` `purged` 를 쓴다. Machine 은 `ready` 인 하위를 `ready` 에서 시작하는 Step `begin_purge` 로 옮기고(`lifecycle.OwnedTransitions`) `deleted_at` 도 기록한다. 도메인과 사용자의 Action `request_children` 이 그 요청을 쓰며 하위마다 `desired_state` history 행을 남기고, purge 는 이름을 가진 하위(`WithChildren`)가 남은 동안 기다린다. `request_children` 는 커밋 후 `wakeup.Notifier` 로 요청을 받은 하위 type 의 Machine 을 깨운다(Machine 의 loop 는 자기 type 만 깨운다).
- recipe 의 범위는 `public`, `project`, `user`(`scope_type`)이다. 사용자 purge 는 사용자 범위의 recipe 를 삭제하고, 그 사용자가 만든 공용, 프로젝트 recipe 는 `creator_id` 가 빈 채로 남는다(`migrations/0101_recipes.sql`).
- purge 는 recipe 의 참조를 이유로 거부하지 않는다. `recipe_references` 의 외래 키가 `ON DELETE SET NULL` 이라 이미지, runtime variant, preset, vfolder 를 삭제하면 row 와 종류가 남고 참조만 비며, recipe 의 `updated_at` 과 device 지원 상태는 그대로다. 빈 참조는 삭제된 참조이고, vfolder 는 기본값 없는 input 이다.
- 작업(`sessions`, `deployment_revisions`, `model_revisions`)은 시작한 recipe 의 revision, 실행 구성, 사용자가 변경한 필드의 이름을 저장한다(`migrations/0104_workload_recipe.sql`).
- 두 참조는 함께 있거나 함께 빈다(`MATCH FULL`). recipe 를 purge 하면 두 참조만 비고 이름은 남는다. 배포를 model deployment 로 이관하면 셋을 함께 복사하고, replica 의 session 에는 복사하지 않는다.
- purge 는 소유한 하위를 직접 삭제한다: 사용자나 project 의 session group, session template, recipe, vfolder auto mount, auto generated file 은 각자의 node 와 함께(`graph.Teardown`), 사용자의 app config fragment(`virtual_entities` 로 가는 외래 키가 CASCADE 가 아니다)와 keypair, error log 도 삭제한다. bootstrap script 는 외래 키로 행과 함께 사라진다. `WithChildren` 은 다른 엔티티가 purge 하는 하위(deployment, session, vfolder, model card, network, 개인 project)와, 다른 deployment 의 replica group 이 session group 을 참조하는 사용자와 project 를 이름으로 가진다(`replica_groups.session_group_id` 는 RESTRICT).
- 사용자 create 는 한 트랜잭션에서 행, node, preset 역할, 사용자, 도메인, public 범위의 auto_assign 역할, 개인 project(이름은 `project.PersonalName`, 이어서 `-2` 에서 `-999`, 그다음 사용자 id)와 그 소유자 가입, 도메인의 model-store project 전부와 `projectIds` 가입(중복은 한 번, 개인 project 는 뺀다. 순서는 project 없음 404, `projectIds` 에만 거는 gate `project.JoinOperation`, 다른 도메인 400, `project.CheckJoin` 409이고 가입 전에 project node 의 `ProvisionGlobal` 을 호출한다), 사용자와 그 개인 project 의 자원 정책, 스토리지 정책 READ 공유를 처리한다. project create 도 같은 방식으로 정책을 공유한다. 정책을 변경하는 update 는 그 공유를 변경하고, 비밀번호를 설정하는 update 는 사용자의 `login_sessions` 를 삭제한다. superadmin 이 아닌 사용자가 자신을 update 하면 403 이다(`updateMyUser` 사용).
- 후속: `domainId` update 는 400 으로 거부하고, 도메인 create 는 그 도메인의 model-store project 를 만들지 않으므로 그런 도메인의 사용자 create 는 model-store project 에 가입시키지 않는다.
- `users.resource_policy` 와 `projects.resource_policy` 는 옛 이름 column 이다. `0054_nullable_legacy_policy_columns.sql` 이 둘을 nullable 로 변경했으므로 v2 store 는 채우지 않는다(`users.sudo_session_enabled`, `projects.total_resource_slots`, `projects.allowed_vfolder_hosts` 는 상수로 채운다). 두 column 을 삭제하는 일은 정책 area 의 마지막 migration 이 한다.
- 로그인 실패는 `login_failures`(credential 실패는 `(provider_slug, login_name, client_ip)` 마다, 2단계 실패는 `(user_id, client_ip)` 마다 센다. row 는 실패 횟수와 그 횟수를 잊는 시각을 가진다)에 둔다. main 은 같은 값을 세션 저장소의 `login_history_<name>` 키에 두고, 한도는 10회, 차단은 1200초다(`loginfailure.Default`). 한도에 이르는 실패부터 `expires_at` 까지 차단하고, 차단 중의 실패는 차단을 늘리지 않는다. login method instance 의 group claim 값은 JSON column 이 아니라 `auth_provider_project_relations` 에서 project 에 대응한다. v2 manager 에는 login 경로가 없어 `loginfailurestore.Store`(`Check`, `RecordFailure`, `Clear`, 각각 `loginfailure.Key` 를 받는다)를 호출하는 곳이 아직 없다.
- 한 row 의 실패나 거부가 묶음의 나머지를 되돌리면 안 되는 worker store 쓰기(artifact revision 쓰기, replica 와 그 session 생성, artifact registry scan 보고, session 예약과 이동)는 savepoint 안에서 실행한다. 실패한 row 는 되돌리고 실패 내용은 부모나 failure row 에 기록하며 나머지는 커밋한다.
- deployment 의 replica session 은 worker store 가 deployment store 의 트랜잭션 안에서 만든다(`workersession.ReplicaSessions`, `workerdeployment.Sessions` 의 구현). 세션 생성 규칙은 API 서버와 같은 `domain/session` 함수를 쓴다: 계획(`CreateInput.Resolve`)과 GPU slot 변환(`cuda.shares`, `cuda.device` 를 `cuda.mem` 과 장치 수로), 필수 slot 이 있는지(API 생성이 거절하는 필수 slot 의 0 요청은 검사하지 않아, 그 규칙 이전에 만든 deployment 의 replica 가 계속 만들어진다), image 상태, mount 목적지, resource group 의 agent. 프로필은 API 와 같은 순서로(project, 소유자 개인값, 사용자, domain, resource group) 합치고, project 가 ready 이고 소유자와 같은 domain 인지, resource group 을 project 와 domain 이 쓸 수 있고 소유자가 project 의 멤버인지 확인한다(사용자는 자기 연결이 필요 없다). 세션 생성과 effective limits 조회도 같은 조건이다: 그룹이 활성이고 project 와 domain 에 연결되며 세션 소유자가 project 의 멤버다. `Project.usableResourceGroups`(`SearchUsable`)는 같은 조건을 소유자의 멤버 조건 없이 읽고, 호출자에게 project 의 READ 를 요구한다. 기본 정렬은 `created_at` 내림차순이며 세션 생성이 고르는 `is_default DESC, name` 이 아니다. 기본 그룹은 `is_default` 필터로 따로 읽는다. revision 의 `cuda_devices` 가 0 보다 크면 `cuda.device` 입력으로 전달한다. `shmem` 은 revision 의 `resource_opts` 에서 읽고 다른 키는 거절한다. 권한은 검사하지 않고(deployment 는 만든 사용자의 권한으로 만들어졌다) resource policy 는 대기 세션 기준으로 `session.CheckPolicies` 로 검사한다. 실행 중 세션의 한도는 scheduler 가 지킨다. 규칙이 거절한 요청은 `Rejected` 로 돌려주고 행을 쓰지 않는다. 세션은 `session_type=inference` 이고 `sessions.replica_id` 로 replica 와 이어진다. 세션의 permission graph node 와 첫 이력 행은 API 서버의 생성과 같이 쓰고, 커널이 둘 이상이고 세션의 자원 그룹에 `network_driver` 가 있으면 세션이 소유하는 network 도 그 driver 로 만든다(없으면 Warn 로그만 남기고 만들지 않는다). 마운트하는 project `.local` vfolder 의 사용자 디렉터리 행도 API 와 같이 만들고 되돌린다. API 의 세션 생성을 변경하면 `ReplicaSessions` 도 변경한다. scale 은 만들 replica 가 있는 group 의 소유자, project, domain 락을 정렬해 한 번에 잡는다(API 생성과 같은 키). `resource_opts` 는 revision 과 preset 검증, 그리고 preset 과 합친 뒤의 revision 생성에서 `shmem` 외 키와 크기가 아닌 값을 400 으로 막으므로, 규칙 이전에 만든 preset 은 revision 생성에 쓰이면 거부된다. replica 세션 생성은 감사 대상이 아니고, deployment 생성과 스케일 요청이 감사된다.
- `store/worker/deployment` 의 Step 은 candidates(`ids` NULL, 그 phase 의 backoff, limit)와 트랜잭션 안 재확인(batch 의 `ids`, backoff 없음)을 쿼리 하나로 한다. 그 쿼리는 state 와 조건이 literal 이어서 state 의 partial index 를 쓴다.
- rollout 은 ingress frontend 가 `pending` 인 동안 다음 비율로 넘어가지 않고, 전환이나 되돌리기에서 제외된 replica group 을 종료하지 않는다.
- `ingressclaim.Writer.RecordTrafficApplied` 는 비율을 쓴 뒤 pending 이 없어진 때를 `deployments.traffic_applied_at` 에 저장한다. 값은 비율을 쓴 시각과 frontend 의 마지막 state 변경 시각 중 뒤의 것이다. 비율을 쓰는 쓰기(`PendRatio`), 주소 기록(`RecordAddresses`), frontend 해제(`ReleaseFrontend`)가 비율을 쓰는 쓰기와 같은 deployment 잠금 아래에서 호출하며, 비율을 쓰는 쓰기는 잠금 뒤의 `clock_timestamp()` 를 시각으로 쓴다.
- `traffic_applied_at` 은 group 이 아니라 deployment 에 둔다: group 을 frontend 뒤에 잠그면 group 을 잠근 뒤 frontend 를 pend 하는 쓰기와 교착한다.
- `store/worker/revisionports` 는 포트가 없는 model revision 의 포트와 health check 를 채운다. 트랜잭션 하나에서 deployment 를 먼저, revision 을 다음에 잠그고 포트가 없을 때만 쓴다. 여러 worker 가 동시에 실행해도 revision 마다 한 번 쓴다.
- `common/migrate.Open` 은 `Up` 용 연결을 열고 migration 의 NOTICE 를 info 로 남긴다. 내용은 `detail` field 에 둔다. 로그는 `slog.Default()` 로 나간다.

## state 가 없는 entity 는 바로 purge 한다

`state` 가 없는 entity(자원 그룹)의 purge 는 `internal/store/api/AGENTS.md` 의 `Immediate` 행을 따른다. 아래는 자원 그룹의 충돌 검사다.

- 삭제를 거부하는 외래 키(`agents`, `sessions`, `deployments`)는 `db.TranslateError` 로 충돌이 된다. 외래 키가 null 로 변경하는 column(`deployment_revisions.resource_group_id`, `session_templates.resource_group_id`)은 DB 가 거부하지 않으므로 `row.Conflict` 로 검사한다.
- `resource_groups.network_driver`(null 허용, 1~64자, `^[a-z0-9][a-z0-9._-]*$`)는 기본 network driver 이름이다. 자원 그룹 API 가 create 로 정하고 update 가 변경하며 null 로 해제한다. 값이 없는 자원 그룹의 세션은 자기 network 를 만들지 않는다. 이름은 형식만 검증하고 지금의 Kubernetes runtime 은 driver 를 보지 않는다. 세션이 `network_id` 로 붙을 때도 driver 일치를 검사하지 않고, network 의 driver 는 생성할 때 값으로 고정된다. driver 가 없어서 다중 커널 volatile 세션이 network 없이 만들어지면 Warn 로그를 한 줄 남긴다(세션은 거부하지 않는다).
- `scheduling_profile_id`, `session_profile_id` 변경은 superadmin 이 필요하다. 자원 그룹 store 의 update write 가 `References()` 에 `SuperadminRequirement` 를 더한다(`standard.Update` 는 쓰지 않는다). bulk write 에는 references 가 없어서, 그 field 를 정한 item 은 update 하나로 따로 실행하고 나머지는 bulk 하나로 실행한다. 기반에 `BulkWriter` 의 item 단위 references(거부된 item 은 그 item 의 bulk 기록에 거부로 남음)가 생기면 `PartialBulkUpdate` 를 `WriteBulk` 한 번으로 되돌린다.
- purge 의 응답은 삭제한 row 만이다. API 는 이 응답에 파생 값(`resourceInfo`)을 읽지 않는다. row 가 없고 요청한 사용자가 읽을 수 없기 때문이다.
- `session_templates.resource_group_id` 에는 index 가 없다. 이 table 의 purge 검사는 별도 query 이고 `/* @sqlc-vet-disable */` 를 달아, 나머지 충돌 검사는 seq scan 검사를 계속 받는다. index 가 생기면 표시를 삭제한다. `state='deleted'` 인 template 도 purge 를 거부한다.
- 자원 그룹 검색의 정렬 field(`created_at`, `name`)는 index 가 처리한다. `searchtest.CheckOrderIndexes` 가 이를 검사한다.
- 자원 그룹의 relation 검색 spec(도메인, 프로젝트, 사용자, 스토리지 볼륨)에는 `OrderMap` 이 없어 기본 정렬이 키 오름차순이고, `CheckOrderIndexes` 를 호출하지 않는다.
- purge 충돌 검사는 agent, deployment revision, session template 각각을 DB 로 시험한다. deployment revision 시험은 외래 키를 끈 채 revision 행만 넣는다. 검사가 `resource_group_id` 열만 읽기 때문이다.
- 기본값을 하나로 제한하는 표시 column(`artifact_storages.is_default`)은 부분 unique index 가 보장한다. 생성이나 수정이 표시를 켜면 같은 transaction 에서 앞의 표시를 먼저 풀고, 다른 transaction 이 같은 표시를 동시에 켠 쪽은 index 가 충돌로 거부한다.
- 묶음 쓰기의 항목이 본문에서 알게 된 대상(다른 항목의 표시를 푼 storage)을 audit 에 남기려면 BulkWriter 가 `pipeline.BulkAuditTargeter` 를 구현한다. 단건 쓰기의 `AuditTargeter` 와 같이 항목의 audit 대상에 더해지고, `bulk_test.go` 가 이를 시험한다.
- `auth_providers` 의 `settings` column 은 `sqlc.yaml` 의 override 로 `entityext.Settings` 이며, notification channel 과 같고 `store/common/schema/tables.go` 는 이를 따라 생성한다.
- `db.TranslateErrorMsg` 는 write 의 foreign key 위반에 constraint 별 메시지를 붙이는 `db.TranslateError` 이다. create 와 update 가 어느 id 가 없는 row 를 참조하는지 알려 준다(로그인 방식 인스턴스는 project, domain, resource policy 에 사용한다). `errors_test.go` 가 직접 만든 `pgconn.PgError` 로 데이터베이스 없이 시험한다.
- login store(`store/api/login`)는 gate 를 사용하지 않고, credential, challenge, 세션 cookie 가 요청을 증명한다. challenge 는 text 의 hash 와 login-start cookie 의 hash 를 함께 찾고, 사용하면 삭제하므로 다른 cookie 로는 그대로 남는다. 실패 한도를 넘은 login key 의 답은 `errcode.TooManyRequests`(429)이다.
- `errcode.Unavailable`(503)은 설치에 설정되지 않은 기능(metric data source 없이 지표 조회)이거나, 요청이 그것 없이는 처리되지 않는 외부 service 를 지금 사용할 수 없는 경우(model deployment 생성에서 Storage Proxy 로 모델 정의 파일 읽기 실패, BEP-1104)이고, `errcode.BadGateway`(502)는 그 밖의 외부 service 가 응답하지 않거나 실패한 경우이다.
- `errcode.Reason` 은 code 를 뺀 error 의 message 이고, 여러 후보의 error 를 나열하는 답(레시피 시작이 제외한 구성)에 쓴다.
- `errcode.During` 은 error 에 요청의 operation 을 넣고, 여러 operation 이 같이 쓰는 검사에 쓴다.
- `db.TranslateErrorMsgs` 는 not-null 위반에 column 의 message(`Messages.NotNull`, table 과 column 이름이 key)를 붙인다. 없는 기본값 행에서 값을 얻는 생성이 빠진 값을 이름으로 알린다.
- `db.TranslateError` 는 CHECK 이름의 접미사로 메시지를 붙인다: `_settings_object`, `_settings_size`, 그리고 `config` column(`data_sources.config`)의 `_config_object`, `_config_size`.
- `metric_charts.target_id` 에는 외래 키가 없다. 대상 entity 를 purge 해도 차트는 남는다. 사용자당 상한은 생성 transaction 이 `users` row 를 `FOR NO KEY UPDATE` 로 잠근 후 세어 동시 생성도 넘지 않는다. 차트의 모든 쓰기는 user purge(`users`, 그다음 cascade)와 같이 `users` row 를 먼저 잠그고(생성 외에는 `FOR SHARE`) 차트 row 를 잠근다.

## migration 적용 시각에는 TimeZone 이 없다

- `public.goose_db_version.tstamp` 는 migration 을 적용한 session 의 TimeZone 으로 적힌 `timestamp` 다. 뒤의 migration 이 row 의 시각과 비교할 때는 UTC 로 읽고 14시간(UTC 동쪽의 가장 큰 offset)을 뺀다. 그래야 그 migration 뒤에 쓴 row 를 빠뜨리지 않는다(`0143_drop_deployment_access_tokens.sql`).

## main 의 DB 를 이어받는 판정은 goose 앞에서 실행

- goose 는 version 표를 session 잠금 밖에서 만들므로(`HasPending`), `store/common/migrate` 가 같은 잠금을 잡고 goose 를 호출하기 전에 판정합니다. 거부한 실행은 goose 표를 남기지 않습니다.
- 이어받기와 goose 가 각각 잠금을 잡습니다. 두 대기가 `--lock-wait` 를 나눠 사용합니다. 잠금을 5초마다 다시 시도하므로 합이 `--lock-wait` 를 5초까지, 5초의 배수가 아닌 값은 10초 미만까지 넘을 수 있습니다.
