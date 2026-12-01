<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: 이벤트 row 의 기록과 전달, GQL subscription
depends-on: []
-->

# BEP-1086: 이벤트와 subscription

## 설계

### 이벤트 기록과 전달

![이벤트 기록과 전달](event-flow.ko.svg)

값을 변경한 쪽(api, worker, reporter)이 변경과 history 와 event row 를 한 트랜잭션에 기록하고 NOTIFY 로 id 를 알립니다. api replica 는 LISTEN 으로 id 를 받아 내용을 DB 에서 읽어 구독한 client 에 전달합니다. event row 는 전달용으로 짧게 보존하고 영구 삭제 때 함께 삭제합니다(BEP-1084).

| 항목 | 규칙 |
|---|---|
| 기록 | history 와 같은 트랜잭션. 기록하지 않은 변경은 전달하지 않음 |
| NOTIFY | id 만 전달. 내용은 DB 조회 |
| 연결 | LISTEN 용 Postgres 직접 연결, 서버마다 연결 상한 |
| 쓰지 않음 | MQ, Valkey, etcd, SSE |
| Python 과 다른 점 | event hub 의 전달을 api replica 의 LISTEN 이 대신함 |

### GQL subscription

![subscription 이름과 오류](subscription.ko.svg)

client 이벤트는 GQL subscription 하나로 전달하고 SSE 는 제공하지 않습니다. 이름과 payload 는 `v2-schema.graphql` 의 6개를 따르고, 스트림 중 오류도 query 와 같은 `extensions.code` 로 변환합니다. WebSocket 연결 요청은 다른 요청과 같은 인증 틀을 거칩니다.

| 항목 | 규칙 |
|---|---|
| 전송 | `graphql-transport-ws` 프로토콜 |
| 이름 | `artifactStatusChanged`, `artifactImportProgressUpdated`, `deploymentStatusChanged`, `replicaStatusChanged`, `schedulingEventsBySession`, `backgroundTaskEvents` |
| 종료 | `backgroundTaskEvents` 는 완료, 취소, 실패 이벤트를 보내고 끝남 |
| 오류 | 오류 코드는 query 와 같고 5xx 는 title 만 보임 |
