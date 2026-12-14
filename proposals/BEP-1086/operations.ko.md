<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: create, get, admin search, scoped search, update, soft delete, restore, purge, 요청한 필드, 중첩 필터
depends-on: []
-->

# BEP-1086: 표준 동작

## 설계

### 단건 동작

![단건 동작과 gate](single-ops.ko.svg)

단건 동작은 id 로 대상을 정하므로 scope 를 받지 않습니다. update 입력은 생략한 필드를 변경하지 않고 `null` 을 보낸 필드는 비웁니다. 권한만 다른 동작은 하나로 두고 권한은 gate 가 보며, `admin` 접두사는 scope 를 받는 동작의 scope 없는 형태(scope 없는 search, 소유 scope 가 없는 엔티티의 create)에만 붙입니다.

| 동작 | REST | 응답 |
|---|---|---|
| create | `POST /v2/<엔티티>` | 엔티티 |
| get | `GET /v2/<엔티티>/{id}` | 엔티티 |
| update | `PATCH /v2/<엔티티>/{id}` | 엔티티 |
| soft delete | `POST /v2/<엔티티>/{id}/delete` | 엔티티 |
| restore | `POST /v2/<엔티티>/{id}/restore` | 엔티티 |
| purge | `POST /v2/<엔티티>/{id}/purge` | 아래 삭제 수명 표 |
| lookup | 두지 않음. name 으로 읽는 경우도 search 를 씀 | |

### search

![search 두 가지와 pagination](search.ko.svg)

search 는 admin 과 scoped 두 가지이고 입력은 filter, order, pagination 입니다.

| 항목 | 규칙 |
|---|---|
| admin search | `POST /v2/<엔티티>/search`, GQL `admin<X>s`. superadmin, scope 없음 |
| scoped search | `POST /v2/<엔티티>/scoped/search`, GQL `scoped<X>s`(my 는 `my<X>s`). scope 필수(BEP-1086 의 scope 절) |
| offset 인자 | `admin<X>s(filter: Admin<X>Filter, orderBy: [<X>OrderBy!], limit: Int, offset: Int): <X>Page!` 로 인자를 펼쳐 둠. 인자가 없으면 limit 10, offset 0 |
| 정렬 | `<X>OrderBy` 는 엔티티마다 하나이고 `@oneOf`. 요청한 정렬을 적용하고 NULL 이 있는 정렬 column 은 NULL 을 뒤로 보냄 |
| 응답과 총 개수 | GQL `<X>Page { items, totalCount }`, REST `{ items, total_count }`. 총 개수는 페이지와 같은 SQL 한 문장에서 읽음. GQL 은 `totalCount` 를 선택하지 않으면 세지 않고 `items` 를 선택하지 않으면 행을 읽지 않음. REST 는 항상 셈 |
| soft delete | 목록은 filter 의 `state` 로 고르고, filter 와 중첩 filter 에 `state` 조건이 없으면 `state` 가 `ready` 인 행만 반환. get 은 soft delete 한 row 도 반환 |
| 필터 타입 | `<X>Filter` 는 엔티티 자기 필드만 담고(공통인 `state`, `desiredState` 포함) 중첩 목록의 `filter` 인자와 `<Y>RelationFilter` 에서 재사용. 최상위 `Admin<X>Filter`(superadmin)와 `Scoped<X>Filter`(scoped search)는 `<X>Filter` 의 필드에 `AND`, `OR`, `NOT`(대문자)과 relation 필터만 더함. REST 는 `allOf` 로 `<X>Filter` 를 참조하고 GQL 은 필드를 펼쳐 적으며(`own` 으로 감싸지 않음), `apischema check` 가 필드 일치와 그 밖의 필드를 검사. enum 필드의 필터는 값 목록이 아니라 `<Enum>EnumFilter`(`equals`, `in`, `notEquals`, `notIn`)를 쓰고 `check` 가 enum 목록 필드를 거부 |

cursor search 는 필요한 엔티티만 offset search 와 별도 동작으로 제공하고 cursor 를 제공하는 엔티티는 offset 도 제공하며, 한 필드에 두 방식의 인자를 섞지 않습니다. cursor search 는 전이 history 에 구현했고 엔티티 search 에는 아직 없습니다.

| 계층 | offset (기본, 모든 엔티티) | cursor (필요한 엔티티만) |
|---|---|---|
| REST | `POST /v2/<엔티티>/search`, `.../scoped/search` | `POST /v2/<엔티티>/search/cursor`, `.../scoped/search/cursor` |
| GQL 필드 | `admin<X>s`, `scoped<X>s` | `admin<X>Connection`, `scoped<X>Connection` |
| 인자 | `limit`, `offset` | GQL 은 `first`, `after`, REST 는 `limit`, `after` |
| 응답 | `<X>Page { items, totalCount }` | `<X>Connection { edges { node, cursor }, pageInfo }`. 총 개수 필드 없음. GQL 은 `pageInfo` 만 고르면 정렬 column 만 limit+1 행 읽음 |
| `pageInfo` | 없음 | Relay Cursor Connections 규격의 네 필드: `hasNextPage`, `hasPreviousPage`, `startCursor`, `endCursor` |
| 정렬과 cursor | 요청한 `orderBy` | `created_at DESC, id DESC` 로 고정하고 `orderBy`, `last`, `before` 를 받지 않음. `(created_at, id)` index 필요. cursor 는 base64url JSON `{v, t, id}`(버전, 마지막 행의 정렬 시각, id). filter 와 scope 는 페이지 사이에 변경하지 않아야 하고 서버는 다른 조건의 cursor 를 거부할 수 있음. filter 해시는 넣지 않음 |
| 동작 interface, store | `GlobalSearch`, `ScopedSearch` | `GlobalCursorSearch`, `ScopedCursorSearch` |

### 삭제 수명 요청과 응답

![삭제 수명 요청과 응답](lifecycle-api.ko.svg)

soft delete, restore 는 api 가 요청 안에서 `state` 를 변경하고 엔티티로 답합니다. purge 는 api 가 `desired_state` 를 `purged` 로 쓰고 202 로 답하며, worker 가 `state` 를 `purging` 으로 전이해 정리와 row 삭제를 합니다(BEP-1087). 이 규칙은 domain, project, 사용자, vfolder, image 가 같습니다.

| 동작 | 응답 |
|---|---|
| soft delete, restore, update | 엔티티(GQL 은 대상 Node) |
| purge | `state` 가 `deleted` 인 엔티티만 받아 202 와 엔티티. 그 밖은 409 |
| `desired_state` 가 `purged` 인 엔티티에 update, delete, restore | 409. purge 를 다시 보내면 같은 엔티티 |
| 진행, 완료와 실패 | `state` 가 `purging` 이면 정리 중, `node` 가 없음을 반환하면 완료. 실패하면 `purging` 을 유지한 채 재시도하고 사유는 history 로 조회 |
| force purge | vfolder, image, session, deployment 만 제공. 권한은 purge 와 같음 |
| session, deployment | 삭제 수명 대신 종료 요청. api 는 `desired_state` 만 변경하고 202 로 답함(BEP-1087) |
| 소유자의 `state` 가 `ready` 가 아님 | 하위의 생성, 복원, 소유권 이동을 409 로 거부 |

| 동작을 나누는 기준 | 규칙 |
|---|---|
| update | 되돌릴 수 있는 단순한 값 변경. replica 수. 관계를 끊지 않고 쉬게 하는 disable 은 update 가 아니라 관계의 soft delete |
| 별도 동작 | 삭제 수명, 종료, 다른 권한이나 선행 조건이 있는 변경 |
| 상태의 요청 | `desired_state` 를 입력으로 받지 않음. session 은 stop, start, terminate, deployment 는 activate revision, terminate, 자원은 delete, restore, purge |
| 상태의 표시 | `desiredState` 와 `state` 를 그대로 반환하고 둘을 섞은 값은 만들지 않음 |
| 전이 history | 최상위 조회 하나. offset 과 cursor 를 모두 제공하고 cursor 를 권장. `totalCount` 가 필요하면 offset 을 쓰지만 row 가 많으면 느릴 수 있음. 전이 history(`desired_state`, `state`)와 관측 history(`observed_state`)를 `created_at`, `id` 순으로 합쳐 반환. 전체 시간순, `category`, 대상별 조회는 filter 로 나누고 엔티티 타입 아래의 필드로는 두지 않음 |
| 이름 | 단건 동작의 id 는 인자로 받음. UUID 는 `entityId`, Relay global ID 는 `id` |

### 요청한 필드와 중첩 필터

![요청한 필드 조회와 중첩 필터](read-shape.ko.svg)

GQL 은 BEP-1082 에 따라 선택한 최상위 필드의 column 만 조회하고 REST 는 모든 필드를 조회하며, 선택하지 않은 필드를 읽으면 오류를 반환합니다. to-many 중첩 필터는 BEP-1060 의 `some`, `every`, `none`, `exists` 를 쓰고 조건 없는 매칭 방식은 400 으로 거부합니다. 중첩 필터 타입(`<Y>RelationFilter`)과 scoped search 의 nested 규칙은 구현하지 않았습니다(`Gate.Scope` 는 superadmin 과 READ 의 monitor 만 통과하고 `search.Exists` 는 한 단계).

| 항목 | 규칙 |
|---|---|
| 조회 필드 | id 는 항상, 나머지는 선택한 필드 |
| DataLoader | batch 읽기는 모든 필드를 조회하고 id 마다 gate 결과를 따로 반환. Node 타입마다 id 로더 하나를 두고, 단건 참조 필드는 대상 타입의 로더를 재사용. 부모 아래 목록 필드는 부모 id 와 인자를 key 로 하는 로더를 쓰고, 최상위 검색에는 로더를 두지 않음. `node`, `nodes` 는 요청 단위 로더를 씀 |
| 필터 이름 | 복수형 to-many 관계 이름(`replicas`, `aliases`) |
| 필터 타입 | `<Y>RelationFilter { some, every, none, exists }` 를 대상 엔티티 `<Y>` 마다 하나 둠. `some`, `every`, `none` 은 `<Y>Filter`. nested 는 한 단계 |
| `every` | 자식이 없는 부모도 참. 존재 여부는 `exists` |
| soft delete | 기본 제외 없음. 중첩 목록도 filter 의 `state` 로 고름 |

| scoped search 의 nested 필터와 정렬 | 규칙 |
|---|---|
| 권한 | 지정한 모든 scope 에서 nested 대상 엔티티 종류의 READ 권한을 검사 |
| scope 조건 | search 틀이 사용자 조건 밖에 "그 scope 안의 행" 조건을 더함 |
| 부모에 속한 행 | keypair, replica, label 등은 부모 권한을 쓰고 민감한 column 은 빼고 제공 |
| scope 밖 대상 | 그 대상으로 가는 관계는 제공하지 않고 `domainId` 같은 id 필터를 씀 |
| `none`, `every` | "이 scope 안에서" 의 뜻 |
| 추가 | 관계는 하나씩 추가 |
