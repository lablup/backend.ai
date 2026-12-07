<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: 엔티티 변경 subscription 의 모양, 조회와 전달, SSE
depends-on: []
-->

# BEP-1086: 이벤트와 subscription

## 설계

### 변경 조회와 전달

![변경 조회와 전달](event-flow.ko.svg)

api replica 는 1초에 한 번, replica 안의 구독 id 를 엔티티 종류마다 중복 없이 묶어 `id = ANY(...)` 쿼리로 standby 에서 읽고 바뀐 id 만 client 에 보냅니다. 구독이 없으면 조회하지 않습니다. 이벤트 row 와 api 의 LISTEN 은 없습니다.

| 항목 | 규칙 |
|---|---|
| 원본 | 엔티티 row 의 `desired_state` 와 `state`. 전이가 아닌 수정은 보내지 않음. 읽는 곳은 standby |
| 시작 순서 | 구독을 등록한 후 현재 값을 읽어 먼저 보냄. 이 첫 값은 사용자 LSN 까지 비교함 |
| 조회 실패 | 다음 주기에 다시 읽음 |
| 느린 client | id 마다 최신 값 하나만 보관하고, 그래도 밀리면 연결을 닫음 |
| 짧은 전이 | 한 주기 안에 지나간 상태는 보내지 않음. 전체 전이는 history 조회 |
| 쓰지 않음 | MQ, Valkey, etcd, 이벤트 row |

### 조회 묶음, 주기, 기각한 대안

| 항목 | 규칙 |
|---|---|
| 묶음 | 엔티티 종류마다 replica 의 구독 id 를 중복 없이 묶음. 쿼리 하나의 id 수 상한은 Options |
| standby 를 쓸 수 없을 때 | 권한 LSN 을 재생하지 않았거나 지연이 한도를 넘었거나 장애면 그 주기만 primary 에서 읽음 |
| 주기 조절 | 한 주기의 조회가 주기를 넘으면 다음 주기를 건너뛰고 주기를 늘림. 주기의 상한은 Options |
| 기각한 대안: 전이마다 NOTIFY | 쓰기 트랜잭션 안의 NOTIFY 는 동시 64 쓰기의 처리량을 20,865 tps 에서 1,206 tps 로 낮춤(PostgreSQL 16.3). NOTIFY 를 낸 트랜잭션의 commit 이 DB 전체 lock 으로 직렬화됨. standby 에서는 LISTEN 할 수 없고, 연결이 끊긴 동안의 알림은 사라짐 |
| 기각한 대안: WAL 을 읽는 방식(logical decoding) | primary 의 replication slot 과 WAL 보존을 운영해야 함 |
| 참고 | Hasura 의 live query 는 1초 주기 polling 으로 같은 쿼리의 구독을 묶어 read replica 에서 실행함. Kubernetes apiserver 는 watch 를 30분에서 60분 사이의 임의 시간 뒤에 닫음 |

### GQL subscription

![subscription 이름과 오류](subscription.ko.svg)

엔티티마다 subscription `<x>Changed(ids)` 하나를 두고 SSE 로 전달합니다. 스트림 중 오류도 query 와 같은 `extensions.code` 로 변환합니다.

| 항목 | 규칙 |
|---|---|
| 전송 | SSE. 구독 요청은 다른 POST 요청과 같은 인증 미들웨어를 거침 |
| 입력 | `ids` 최대 100개 |
| 권한 | 시작할 때 한 번 gate 로 확인하고, 그 뒤에는 권한 LSN 이 올라간 주기에만 구독자마다 다시 판정함. 로그인 세션이 취소되면 연결을 닫음 |
| 종료 | row 가 삭제된 id 는 마지막 이벤트로 알리고, 모든 id 가 끝나면 구독도 끝남 |
| 서버 종료 | 구독 연결을 먼저 닫아 client 가 다른 replica 로 다시 연결 |
| legacy 이름 | `artifactStatusChanged`, `deploymentStatusChanged`, `replicaStatusChanged`, `schedulingEventsBySession` 은 `<x>Changed` 로 대신함 |
| 후속 | 목록의 변경, 진행률(`artifactImportProgressUpdated`, `backgroundTaskEvents`) |

### 구독 수와 유지 시간

| 항목 | 규칙 |
|---|---|
| 동시 구독 수 | 인증 뒤 replica 마다 사용자별 상한(Options)을 두고, 넘으면 새 구독을 거부함 |
| 호출 제한 | 구독을 여는 요청은 앞단 proxy 가 일반 요청처럼 셈(BEP-1093) |
| 최대 유지 시간 | 30분에서 60분 사이의 임의 값(Options). 지나면 마지막 이벤트로 다시 연결 신호를 보내고 닫음. client 는 같은 ids 로 다시 구독하고, 다시 연결도 proxy 가 요청 1회로 셈 |
