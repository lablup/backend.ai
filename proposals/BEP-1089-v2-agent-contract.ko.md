<!-- context-for-ai
type: master-bep
scope: v2 worker 에서 agent gateway 를 거쳐 node agent 에 이르는 요청, node agent 연결과 등록, 보고 webhook, Envoy 설정 파일 교체
detail-docs: [requests.ko.md, webhook.ko.md]
key-constraints: [worker 는 외부 요청을 받지 않음, 보고는 Manager api 가 받음, node agent 가 gateway 로 먼저 연결, 상태 권한은 Manager 에만 있음]
phases: 3
-->

# v2 Agent Gateway 와 Node Agent 계약

## 목표

bare-metal 사이트의 노드에서 worker 의 요청이 실행되고, 노드의 보고가 Manager api 로 전달됩니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| worker 의 요청 전달 | agent gateway 와 node agent 가 없음(`cmd/` 는 `doc.go` 만) | worker 의 pull, 생성, 삭제, 목록 요청이 node agent 에서 실행됨 | BAI-1727 |
| node agent 연결과 등록 | 연결 계약이 없음(`api/legacy/` 는 스키마 파일만) | NAT 안쪽 노드가 gateway 로 연결하고 gateway 가 service_catalog 에 등록됨 | BAI-1727 |
| 보고 webhook | agent 보고를 받는 Go 경로가 없음(`cmd/` 는 `doc.go` 만) | node agent 의 보고가 api 를 거쳐 보고 table 에 반영됨 | BAI-1727 |
| Envoy 설정 파일 교체 | 사이트 Envoy 설정 경로가 없음(`cmd/` 는 `doc.go` 만) | gateway 가 파일 교체로 route 를 반영 | BAI-1727 |

## 목표가 아닌 것

- worker 의 reconciler, runtime interface, 놓친 보고 비교: BEP-1087 에서 다룹니다.
- 상태 모델과 보고 table: BEP-1084 에서 다룹니다.
- route 의 내용, ext_authz, 포트 모드: BEP-1092 에서 다룹니다.
- 커널 안 entrypoint: BEP-1090, 가속기 plugin: BEP-1091, 멀티노드 네트워크: BEP-1079 에서 다룹니다.
- agent gateway 이중화: 후속으로 다룹니다.
- Storage Proxy 의 보고: 나중에 추가할 v2 Storage Proxy BEP 에서 다룹니다.

## 문서 목록

| 문서 | 내용 |
|---|---|
| [요청과 연결](./BEP-1089/requests.ko.md) | worker → gateway → node agent 요청, WebSocket 연결과 등록 |
| [webhook 과 Envoy 설정](./BEP-1089/webhook.ko.md) | 보고 webhook, Envoy 설정 파일 교체 |

## 구현 순서

1. 계약(이슈 미정): 요청, 연결, 보고, 설정 파일 교체의 OpenAPI 와 WebSocket 메시지 정의
2. agent gateway(이슈 미정): 요청 전달, 등록, 보고 webhook, Envoy 설정 파일 교체
3. node agent(이슈 미정): 노드에서 컨테이너 실행과 보고

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1087 v2 Worker, BEP-1092 v2 App Access
- BEP-1057 agent 재설계, BEP-1061 커널 lifecycle, BEP-1079 VXLAN overlay
- Python agent 의 RPC 표면: `src/ai/backend/agent/server.py`
