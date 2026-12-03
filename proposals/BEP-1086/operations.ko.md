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

단건 동작은 id 로 대상을 정하므로 scope 를 받지 않습니다. update 입력은 생략한 필드를 변경하지 않고 `null` 을 보낸 필드는 비웁니다. 권한만 다른 동작은 하나로 두고, admin 이 더 많은 필드를 쓰는 경우에만 `admin_` 동작을 나눕니다.

| 동작 | REST | 응답 |
|---|---|---|
| create | `POST /v2/<엔티티>` | 엔티티 |
| get | `GET /v2/<엔티티>/{id}` | 엔티티 |
| update | `PATCH /v2/<엔티티>/{id}` | 엔티티 |
| soft delete | `POST /v2/<엔티티>/{id}/delete` | 엔티티 |
| restore | `POST /v2/<엔티티>/{id}/restore` | 엔티티 |
| purge | `POST /v2/<엔티티>/purge` | 아래 삭제 수명 표 |

### search

![search 두 가지와 pagination](search.ko.svg)

search 는 admin 과 scoped 두 가지이고 입력은 filter, order, pagination 입니다.

| 항목 | 규칙 |
|---|---|
| admin search | `POST /v2/<엔티티>/search`, GQL `admin<X>s`. superadmin, scope 없음 |
| scoped search | `POST /v2/<엔티티>/scoped/search`, GQL `scoped<X>s`(my 는 `my<X>s`). scope 필수(BEP-1086 의 scope 절) |
| offset 인자 | `admin<X>s(filter: Admin<X>Filter, orderBy: [<X>OrderBy!], limit: Int, offset: Int): <X>Page!` 로 인자를 펼쳐 둠. 인자가 없으면 limit 10, offset 0 |
| 정렬 | `<X>OrderBy` 는 엔티티마다 하나이고 `@oneOf`. 요청한 정렬을 적용하고 NULL 이 있는 정렬 column 은 NULL 을 뒤로 보냄 |
| 응답과 총 개수 | GQL `<X>Page { nodes, totalCount }`, REST `{ nodes, total_count }`. 총 개수는 페이지와 같은 SQL 한 문장에서 읽음. GQL 은 `totalCount` 를 선택하지 않으면 세지 않고 `nodes` 를 선택하지 않으면 행을 읽지 않음. REST 는 항상 셈 |
| soft delete | soft delete 한 행은 기본으로 목록에서 빠지고 filter 의 삭제 조건으로 포함. get 은 soft delete 한 행도 반환 |
| 필터 타입 | 최상위는 `Admin<X>Filter`(superadmin)와 `Scoped<X>Filter`(scoped search). `AND`, `OR`, `NOT`(대문자)은 최상위에만 둠. `<X>Filter` 는 자기 필드만 펼쳐 담고(`own` 으로 감싸지 않음) nested 와 관계 필드에서 재사용 |

cursor search 는 필요한 엔티티만 offset search 와 별도 동작으로 제공하고 cursor 를 제공하는 엔티티는 offset 도 제공하며, 한 필드에 두 방식의 인자를 섞지 않습니다. cursor search 는 구현하지 않았습니다.

| 계층 | offset (기본, 모든 엔티티) | cursor (필요한 엔티티만) |
|---|---|---|
| REST | `POST /v2/<엔티티>/search`, `.../scoped/search` | `POST /v2/<엔티티>/search/cursor`, `.../scoped/search/cursor` |
| GQL 필드 | `admin<X>s`, `scoped<X>s` | `admin<X>Connection`, `scoped<X>Connection` |
| 인자 | `limit`, `offset` | GQL 은 `first`, `after`, REST 는 `limit`, `after` |
| 응답 | `<X>Page { nodes, totalCount }` | `<X>Connection { edges { node, cursor }, pageInfo }`. 총 개수 필드 없음 |
| `pageInfo` | 없음 | Relay Cursor Connections 규격의 네 필드: `hasNextPage`, `hasPreviousPage`, `startCursor`, `endCursor` |
| 정렬과 cursor | 요청한 `orderBy` | `created_at DESC, id DESC` 로 고정하고 `orderBy`, `last`, `before` 를 받지 않음. `(created_at, id)` index 필요. cursor 는 base64url JSON `{v, t, id}`(버전, 마지막 행의 정렬 시각, id). filter 와 scope 는 페이지 사이에 변경하지 않아야 하고 서버는 다른 조건의 cursor 를 거부할 수 있음. filter 해시는 넣지 않음 |
| 동작 interface, store | `AdminSearch`, `ScopedSearch` | `AdminCursorSearch`, `ScopedCursorSearch` |

### 삭제 수명 요청과 응답

![삭제 수명 요청과 응답](lifecycle-api.ko.svg)

BEP-1084 에 따라 api 는 삭제 요청을 수명 의도에만 기록하고 상태 진행은 worker 가 합니다(BEP-1087). 그래서 Go 의 응답은 BEP-1069 의 `purge_status` 대신 수명 의도와 수명 상태를 담고, 기존 API 의 완료 대기는 없습니다. 수명 의도가 없는 엔티티의 purge 는 요청 안에서 끝납니다.

| 동작 | 응답 |
|---|---|
| soft delete, restore, update | 엔티티(GQL 은 대상 Node) |
| 의도를 받은 purge | 202 와 엔티티. `purgedId` 없음 |
| 요청 안에서 끝난 purge | 200 과 UUID. GQL 은 `purgedId` 와 `entityId` |
| force purge | 기다리지 않음. 권한은 purge 와 같고 응답은 위 요청 안에서 끝난 purge 와 같음 |
| 진행 중 purge 에 update, delete, restore | 409. purge 를 다시 보내면 같은 엔티티 |
| 완료와 실패 | `node` 가 없음을 반환하면 완료. 실패는 같은 엔티티의 실패 상태 |
| GQL payload | `Purge<X>Payload` 를 따로 두고 `Delete*` payload 에 `purgedId` 를 두지 않음 |

### 요청한 필드와 중첩 필터

![요청한 필드 조회와 중첩 필터](read-shape.ko.svg)

GQL 은 BEP-1082 에 따라 선택한 최상위 필드의 column 만 조회하고 REST 는 모든 필드를 조회하며, 선택하지 않은 필드를 읽으면 오류를 반환합니다. to-many 중첩 필터는 BEP-1060 의 `some`, `every`, `none`, `exists` 를 쓰고 조건 없는 매칭 방식은 400 으로 거부합니다. 중첩 필터 타입(`<X>RelationFilter`)과 scoped search 의 nested 규칙은 구현하지 않았습니다(`Gate.Scope` 는 superadmin 만 통과하고 `search.Exists` 는 한 단계).

| 항목 | 규칙 |
|---|---|
| 조회 필드 | id 는 항상, 나머지는 선택한 필드 |
| DataLoader | batch 읽기는 모든 필드를 조회하고 id 마다 gate 결과를 따로 반환 |
| 필터 이름 | 복수형 to-many 관계 이름(`replicas`, `aliases`) |
| 필터 타입 | `<X>RelationFilter { some, every, none, exists }` 를 대상 엔티티마다 하나 둠. nested 는 한 단계 |
| `every` | 자식이 없는 부모도 참. 존재 여부는 `exists` |
| soft delete | 행의 기본 제외는 최상위 search 에만 적용 |

| scoped search 의 nested 필터와 정렬 | 규칙 |
|---|---|
| 권한 | 지정한 모든 scope 에서 nested 대상 엔티티 종류의 READ 권한을 검사 |
| scope 조건 | search 틀이 사용자 조건 밖에 "그 scope 안의 행" 조건을 더함 |
| 부모에 속한 행 | keypair, replica, label 등은 부모 권한을 쓰고 민감한 column 은 빼고 제공 |
| scope 밖 대상 | 그 대상으로 가는 관계는 제공하지 않고 `domainId` 같은 id 필터를 씀 |
| `none`, `every` | "이 scope 안에서" 의 뜻 |
| 추가 | 관계는 하나씩 추가 |
