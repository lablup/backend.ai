<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: partial bulk update, soft delete, restore, purge, bulk get, bulk create, 전체 교체의 요청, gate, 응답
depends-on: [operations.ko.md]
-->

# BEP-1086: bulk

## 설계

### partial bulk 요청과 응답

![partial bulk 요청과 응답](partial-bulk.ko.svg)

partial bulk 는 항목마다 따로 답하는 쓰기입니다. update, soft delete, restore, purge 는 해당 단건 동작이 있는 모든 엔티티가 제공합니다. 항목의 실패는 오류 응답이 아니라 `failed` 에 담기고, 항목이 전부 실패해도 상태 코드가 같으므로 client 는 `failed` 를 확인합니다.

| 동작 | REST | 입력 |
|---|---|---|
| update | `POST /v2/<엔티티>/partial-bulk-update` | `items`: id 와 update 입력 |
| soft delete | `POST /v2/<엔티티>/partial-bulk-delete` | `ids` |
| restore | `POST /v2/<엔티티>/partial-bulk-restore` | `ids` |
| purge | `POST /v2/<엔티티>/partial-bulk-purge` | `ids` |
| GQL | `partialBulk<동작><엔티티>`. 권한은 gate 가 보고 `admin` 접두사를 붙이지 않음 | REST 와 같은 입력 |
| 항목 수 | 최대 100개. 빈 목록과 중복 id 는 거부 | |
| 응답 | `successes`(처리한 엔티티), `failed`(id 와 message) | 동기로 처리해 200, `desired_state` 를 `purged` 로 변경하는 purge 는 202 |

### bulk get

여러 엔티티를 한 번에 읽는 방법은 GQL 과 REST 가 다릅니다.

| 계층 | 규칙 |
|---|---|
| GQL | `nodes(ids)`. 최대 100개. 입력 순서를 유지하고 없거나 읽을 수 없는 id 는 null |
| REST | search 의 id `in` 필터. REST bulk get 은 필요해질 때 추가 |

### bulk create

bulk create 는 모든 엔티티가 제공하지 않고 아래 기준에 맞는 엔티티만 제공합니다. 요구 중 하나에 해당하고 조건을 모두 만족하는 엔티티가 대상입니다.

| 구분 | 기준 |
|---|---|
| 요구(하나 이상) | 사용자가 한 번에 여러 개를 입력 |
| | 함께 생겨야 의미가 있음 |
| | 화면에서 한 부모(폴더, scope, 역할)에 여러 개를 한 번에 붙이거나 뗌 |
| | 단건 반복이 느리다는 측정 |
| 조건(모두) | 요청 안에서 DB 쓰기로 끝남. 외부 호출은 의도를 기록해 worker 가 하고, 대량은 비동기 작업 |
| | 다시 보내도 중복이 생기지 않음. 유일한 값이 없는 엔티티는 중복을 차단하는 방법을 엔티티를 옮길 때 먼저 설계하고, 후보는 항목마다 client 가 만든 키 |

현재 대상은 아래와 같고, 기준에 맞는 요구가 생기면 늘립니다.

| 항목 | 규칙 |
|---|---|
| 대상 | user, project, session, vfolder, deployment, auto mount, 역할 권한, 역할 프리셋 권한 |
| auto mount | 관계인지 자기 id 를 가진 행인지는 엔티티를 옮길 때 확정 |
| REST | `POST /v2/<엔티티>/partial-bulk-create`. `items` 는 최대 100개 |
| GQL | `partialBulkCreate<엔티티>(input: { items })`. 접두사는 단건 create 를 따름 |
| session | `count` 대신 `items` 를 받음 |
| 응답 | `successes`(만든 엔티티), `failed`(`index` 와 message). 다른 bulk 의 `failed` 는 id 와 message |
| 함께 생겨야 의미가 있는 묶음 | atomic(`AtomicBulk`) |

### gate 와 트랜잭션

![atomic 과 partial 의 구분](bulk-kinds.ko.svg)

update, soft delete, restore, purge 의 gate 는 엔티티마다 판정하고 거부한 항목은 `failed` 에 담은 채 나머지를 진행합니다. 항목마다 savepoint 를 두므로 한 항목의 실패가 다른 항목의 쓰기를 되돌리지 않습니다. 실패 통로가 없는 쓰기는 atomic 이고 이름에 `AtomicBulk` 을 씁니다.

| 구분 | 규칙 |
|---|---|
| partial | `failed` 통로가 있음. 이름에 `PartialBulk` |
| atomic | `failed` 통로가 없음. 이름에 `AtomicBulk`, 하나라도 실패하면 모두 되돌림 |
| 전체 교체(replace) | 역할 권한과 역할 프리셋 권한에만 두고 atomic. 동시 편집을 차단하는 방법은 역할을 옮길 때 정함 |
| 이름 | 접근 접두사 뒤에 둠. 나머지는 단건 이름 그대로, 복수형 없음 |
| create 의 gate | 만들 엔티티가 아직 없어 scope 모양 gate(`auth.ko.md` 의 gate 표). 항목이 지명한 scope 마다 create 권한을 판정하고 하나라도 거부하면 요청 전체 거부. 통과한 뒤 항목의 실패는 `failed` |
