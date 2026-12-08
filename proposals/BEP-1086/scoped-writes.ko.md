<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: scope 를 붙인 bulk update, soft delete, restore, purge 와 관계 연산(link, unlink, enable, disable 과 bulk 포함)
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

두 엔티티를 잇는 관계는 BEP-1075 에 따라 양 끝 UUID 로만 식별하고 row id 를 API 에 내보내지 않습니다. 동작 이름은 link, unlink, enable, disable 이고 bulk 는 `partialBulk` 접두사를 붙이며, 권한은 양 끝 모두에 요구해 link 는 CREATE, unlink, enable, disable 은 SOFT_DELETE 입니다. 관계가 남는 연산은 관계 Node 를 반환하고 unlink 는 `purgedId` 와 양 끝 UUID 를 반환합니다.

| 연산 | 규칙 |
|---|---|
| link | 새 row 만 넣음. 이미 이어진 쌍은 단건과 partialBulk 모두 충돌(409, `<entity>_create_conflict`) |
| unlink | purge 와 같음. row 와 양쪽 read 를 삭제. 이어지지 않은 쌍은 찾지 못함 |
| disable, enable | `deleted_at` 을 가진 관계에만 둠. disable 은 관계의 soft delete 로 `deleted_at` 만 쓰고 양쪽 read 는 남김. enable 은 관계의 restore |
| 값 변경 | 관계가 값을 가진 경우 `update<관계>` 이고 양 끝 UPDATE 를 요구. 규칙만 두고 구현은 없음. 업무 동사(assign, revoke)는 쓰지 않음 |
| 읽기 | 관계 타입은 Node. id 는 양 끝 UUID 의 복합키(`<타입>:<첫째 uuid>:<둘째 uuid>` 의 base64). `node(id:)` 는 양 끝 READ 가 있고 이어진 경우만 반환하고 아니면 null |
| bulk | `POST /v2/<관계>/partial-bulk-link`, `.../partial-bulk-unlink`, GQL `partialBulkLink<관계>`, `partialBulkUnlink<관계>`. enable, disable 의 bulk 도 같은 이름 규칙(`partialBulkEnable<관계>`, `partialBulkDisable<관계>`). `items` 는 양 끝 UUID 의 쌍 |
| bulk 의 gate, 입력, 응답 | 쌍마다 양 끝 scope 의 권한을 판정하고 거부한 쌍은 `failed` 에 담음. 항목 수, 빈 목록, 중복 쌍은 partial bulk 와 같음. `successes`(link 는 관계 Node, unlink 는 `purgedId` 와 양 끝 UUID), `failed`(양 끝 UUID 와 message) |
