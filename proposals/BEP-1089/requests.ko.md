<!-- context-for-ai
type: detail-doc
parent: BEP-1089 (v2 Agent Gateway 와 Node Agent 계약)
scope: worker 의 요청, node agent 연결과 등록
depends-on: []
-->

# BEP-1089: 요청과 연결

## 설계

### worker 의 요청

![worker 에서 node agent 까지의 요청](requests.ko.svg)

worker 는 agent gateway 에 HTTP 로 요청하고, gateway 는 node agent 가 연 WebSocket 으로 그 노드에 전달합니다. 작업 요청은 접수 응답(ack)만 즉시 반환하고 진행과 결과는 보고로 전달하며(BEP-1061), 상태 전이의 권한은 Manager 에만 있습니다. 노드가 연결하지 않은 경우 gateway 가 즉시 실패를 반환합니다.

| 요청 | 응답 | 비고 |
|---|---|---|
| 이미지 pull | ack | 진행과 결과는 보고 |
| 커널 생성 | ack | kernel id 로 멱등, 이미 있으면 성공 |
| 커널 삭제 | ack | 없는 커널도 성공 |
| 커널 목록 | 목록 | label 로 자기 설명, 놓친 보고 비교와 복구에 사용(BEP-1087) |
| capability 조회 | 목록 | commit 같은 선택 기능의 지원 여부 |
| route 집합 전달 | ack | worker 가 보내는 route 집합과 버전, gateway 가 Envoy 설정 파일로 반영(webhook 과 Envoy 설정 문서) |
| exec | 결과 | 코드 실행 API 를 v2 에 남기는 경우에만 제공 |

### node agent 연결과 등록

![node agent 연결과 등록](connection.ko.svg)

node agent 가 gateway 로 먼저 WebSocket 을 열고 agent id, 자격 증명, capability 를 보냅니다. 노드가 먼저 연결하므로 NAT 안쪽 노드도 동작하고, 같은 agent id 로 다시 연결하면 이전 연결을 대체합니다. gateway 는 HTTP 로 service_catalog 에 등록하고 주기적으로 갱신하며, gateway 이중화는 후속입니다.

| 항목 | 규칙 |
|---|---|
| 연결 방향 | node agent → gateway, gateway 는 노드로 연결하지 않음 |
| 등록 내용 | agent id, 자격 증명, capability |
| 재연결 | 같은 agent id 의 이전 연결을 대체 |
| gateway 등록 | service_catalog 에 HTTP 로 등록하고 주기적으로 갱신 |
