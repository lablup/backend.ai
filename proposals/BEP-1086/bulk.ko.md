<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: partial bulk update, soft delete, restore, purge 의 요청, gate, 응답
depends-on: [operations.ko.md]
-->

# BEP-1086: partial bulk

## 설계

### 요청과 응답

![partial bulk 요청과 응답](partial-bulk.ko.svg)

partial bulk 는 항목마다 따로 답하는 쓰기이고 update, soft delete, restore, purge 에 있습니다. 요청은 `ids` 나 `items` 를 하나 이상 받고, 응답은 처리한 엔티티와 실패한 항목을 함께 반환합니다. 항목의 실패는 오류 응답이 아니라 `failed` 에 담깁니다.

| 동작 | REST | 입력 |
|---|---|---|
| update | `POST /v2/<엔티티>/partial-bulk-update` | `items`: id 와 update 입력 |
| soft delete | `POST /v2/<엔티티>/partial-bulk-delete` | `ids` |
| restore | `POST /v2/<엔티티>/partial-bulk-restore` | `ids` |
| purge | `POST /v2/<엔티티>/partial-bulk-purge` | `ids` |
| GQL | `partialBulk<동작><엔티티>`, admin 전용이면 `admin` 접두사 | REST 와 같은 입력 |
| 응답 | `successes`(처리한 엔티티), `failed`(id 와 message) | |

### gate 와 트랜잭션

![atomic 과 partial 의 구분](bulk-kinds.ko.svg)

gate 는 엔티티마다 판정하고 거부한 항목은 `failed` 에 담은 채 나머지를 진행합니다. 항목마다 savepoint 를 두므로 한 항목의 실패가 다른 항목의 쓰기를 되돌리지 않습니다. 실패 통로가 없는 쓰기는 atomic 이고 이름에 `AtomicBulk` 을 씁니다.

| 구분 | 규칙 |
|---|---|
| partial | `failed` 통로가 있음. 이름에 `PartialBulk` |
| atomic | `failed` 통로가 없음. 이름에 `AtomicBulk`, 하나라도 실패하면 모두 되돌림 |
| 이름 | 접근 접두사 뒤에 둠. 나머지는 단건 이름 그대로, 복수형 없음 |
