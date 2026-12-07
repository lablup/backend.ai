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

api replica 는 1초에 한 번, 구독 중인 id 의 상태 column 을 엔티티 종류마다 쿼리 하나로 primary 에서 읽고 바뀐 id 만 client 에 보냅니다. 구독이 없으면 조회하지 않습니다. 이벤트 row 와 api 의 LISTEN 은 없습니다.

| 항목 | 규칙 |
|---|---|
| 원본 | 엔티티 row 의 `desired_state` 와 `state`. 전이가 아닌 수정은 보내지 않음 |
| 시작 순서 | 구독을 등록한 후 현재 값을 읽어 먼저 보냄 |
| 조회 실패 | 다음 주기에 다시 읽음 |
| 느린 client | id 마다 최신 값 하나만 보관하고, 그래도 밀리면 연결을 닫음 |
| 짧은 전이 | 한 주기 안에 지나간 상태는 보내지 않음. 전체 전이는 history 조회 |
| 쓰지 않음 | MQ, Valkey, etcd, 이벤트 row |

기각한 대안: 전이마다 NOTIFY. 쓰기 트랜잭션 안의 NOTIFY 는 동시 64 쓰기의 처리량을 20,865 tps 에서 1,206 tps 로 낮춥니다(PostgreSQL 16.3).

### GQL subscription

![subscription 이름과 오류](subscription.ko.svg)

엔티티마다 subscription `<x>Changed(ids)` 하나를 두고 SSE 로 전달합니다. 스트림 중 오류도 query 와 같은 `extensions.code` 로 변환합니다.

| 항목 | 규칙 |
|---|---|
| 전송 | SSE. 구독 요청은 다른 POST 요청과 같은 인증 미들웨어를 거침 |
| 입력 | `ids` 최대 100개 |
| 권한 | 시작할 때와 값을 보낼 때마다 gate 로 확인. 로그인 세션이 취소되면 연결을 닫음 |
| 종료 | row 가 삭제된 id 는 마지막 이벤트로 알리고, 모든 id 가 끝나면 구독도 끝남 |
| 서버 종료 | 구독 연결을 먼저 닫아 client 가 다른 replica 로 다시 연결 |
| legacy 이름 | `artifactStatusChanged`, `deploymentStatusChanged`, `replicaStatusChanged`, `schedulingEventsBySession` 은 `<x>Changed` 로 대신함 |
| 후속 | 목록의 변경, 진행률(`artifactImportProgressUpdated`, `backgroundTaskEvents`) |
