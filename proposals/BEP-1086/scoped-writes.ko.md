<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: scope 를 붙인 bulk update, soft delete, restore, purge 와 관계 연산(bulk link, unlink 포함)
depends-on: [bulk.ko.md]
-->

# BEP-1086: scope 쓰기와 관계

## 설계

### scope 를 붙인 bulk 쓰기

![scope 를 붙인 bulk 쓰기](scoped-write.ko.svg)

단건 쓰기는 id 가 대상을 정하지만 bulk 쓰기는 scope 안의 항목으로 좁힐 수 있습니다. 요청은 `scope` 와 `ids` 나 `items` 를 받고, scope 마다 gate 를 판정한 뒤 각 항목이 scope 안에 있는지와 항목의 권한을 확인합니다. 항목 수와 응답은 partial bulk 와 같고 scope 를 벗어난 항목은 `failed` 에 담깁니다.

| 동작 | REST |
|---|---|
| scoped update | `POST /v2/<엔티티>/scoped/partial-bulk-update` |
| scoped soft delete | `POST /v2/<엔티티>/scoped/partial-bulk-delete` |
| scoped restore | `POST /v2/<엔티티>/scoped/partial-bulk-restore` |
| scoped purge | `POST /v2/<엔티티>/scoped/partial-bulk-purge` |
| scope 입력 | search 의 scope 입력과 같음. 목록이 비면 거부 |
| GQL | `scoped` 접두사 |
| 스키마 | scope 쓰기 경로와 GQL 필드는 스키마에 없어 이 BEP 가 aggregate 와 같은 방식으로 추가 |

### 관계 연산

![관계 연산과 양 끝 scope](relation-ops.ko.svg)

두 엔티티를 잇는 관계는 BEP-1075 에 따라 양 끝 UUID 로만 식별하고 row id 를 API 에 내보내지 않습니다. link, unlink 는 양 끝 scope 의 권한을 모두 요구하고, soft delete 와 restore 는 `deleted_at` 을 가진 관계에만 두며 unlink 와 같은 권한을 씁니다. 관계가 남는 연산은 관계 Node 를 반환하고 unlink 는 `purgedId` 와 양 끝 UUID 를 반환합니다.

| 연산 | 규칙 |
|---|---|
| link | 새 row 만 넣음. 이미 이어진 쌍은 도메인 오류 |
| unlink | purge 와 같음. row 와 양쪽 read 를 삭제 |
| soft delete, restore | `deleted_at` 만 씀. 양쪽 read 는 남김 |
| 읽기 | 관계 타입은 Node. `node(id:)` 는 양 끝 scope 의 read 를 요구 |
| bulk link, unlink | `POST /v2/<관계>/partial-bulk-link`, `.../partial-bulk-unlink`, GQL `partialBulkLink<관계>`, `partialBulkUnlink<관계>`. `items` 는 양 끝 UUID 의 쌍 |
| bulk 의 gate 와 입력 | 쌍마다 양 끝 scope 의 권한을 판정하고 거부한 쌍은 `failed` 에 담음. 항목 수, 빈 목록, 중복 쌍은 partial bulk 와 같음 |
| bulk 의 응답 | `successes`(link 는 관계 Node, unlink 는 `purgedId` 와 양 끝 UUID), `failed`(양 끝 UUID 와 message) |
