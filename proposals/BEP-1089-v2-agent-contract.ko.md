<!-- context-for-ai
type: master-bep
scope: gateway 가 Manager api 로 먼저 여는 터널과 연결 row, worker 에서 api 의 터널과 agent gateway 를 거쳐 node agent 에 이르는 요청, cluster gateway 의 kube API 중계, 터널로 오는 두 gateway 의 보고, node agent 연결, 컴포넌트 등록과 컴포넌트 토큰 인증, Kubernetes 클러스터 설치, Envoy 설정 파일 교체
detail-docs: [requests.ko.md, webhook.ko.md, registration.ko.md]
key-constraints: [worker 는 외부 요청을 받지 않고 gateway 로 직접 요청하지 않음, worker 의 요청은 gateway 연결을 가진 api replica 가 터널로 전달(사용자 요청 처리 안의 외부 호출이 아님), 보고는 Manager api 가 받음, node agent 가 gateway 로 먼저 연결, gateway 가 Manager api 로 먼저 터널을 열고 컴포넌트 토큰으로 인증, cluster gateway 는 상태가 없음, 상태 권한은 Manager 에만 있음]
phases: 5
-->

# v2 Gateway 와 Node Agent 계약

## 목표

bare-metal 사이트의 agent gateway 와 Kubernetes 클러스터의 cluster gateway 가 Manager api 로 먼저 터널을 열어 worker 의 요청을 실행 환경에 전달하고, 환경의 보고가 같은 터널로 Manager api 에 전달되며, 연결이 컴포넌트 토큰으로 인증됩니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| worker 의 요청 전달 | gateway 와 node agent 가 없음(`cmd/` 는 `doc.go` 만) | worker 의 pull, 생성, 삭제, 목록, 앱 시작과 중지 요청이 api 의 터널과 agent gateway 를 거쳐 node agent 에서, kube API 요청과 앱 시작, 중지가 api 의 터널과 cluster gateway 를 거쳐 클러스터에서 실행됨 | BAI-1727 |
| gateway 터널과 node agent 연결 | 연결 계약이 없음(`api/legacy/` 는 스키마 파일만) | NAT 안쪽 노드가 gateway 로 연결하고 gateway 의 터널 연결 row 가 service_catalog 에 등록됨 | BAI-1727 |
| 보고 경로 | node agent 와 클러스터의 보고를 받는 Go 경로가 없음(`cmd/` 는 `doc.go` 만) | node agent 의 보고와 cluster gateway 의 watch 결과가 터널을 거쳐 api 가 관측 table 에 반영함 | BAI-1727 |
| 등록과 컴포넌트 토큰 | 가입 토큰과 컴포넌트 토큰 발급이 없음(`cmd/` 는 `doc.go` 만) | 가입 토큰으로 등록한 컴포넌트가 컴포넌트 토큰으로 연결되고 api 가 신원을 확인 | BAI-1727 |
| Envoy 설정 파일 교체 | 사이트 Envoy 설정 경로가 없음(`cmd/` 는 `doc.go` 만) | agent gateway 가 파일 교체로 route 를 반영 | BAI-1727 |

## 목표가 아닌 것

- worker 의 reconciler, runtime interface, 놓친 보고 비교: BEP-1087 에서 다룹니다.
- 상태 모델과 관측 table: BEP-1084, BEP-1087 에서 다룹니다.
- route 의 내용, ext_authz, 포트 모드: BEP-1092 에서 다룹니다.
- 커널 안 entrypoint 와 인증: BEP-1090, 가속기: BEP-1091, 멀티노드 네트워크: BEP-1079 에서 다룹니다.
- 외부 webhook 의 본문 HMAC: BEP-1088 에서 다룹니다.
- agent gateway 이중화, 터널 전용 api replica 분리, mTLS 와 사설 CA: 후속으로 다룹니다.
- Storage Proxy 의 보고: 나중에 추가할 v2 Storage Proxy BEP 에서 다룹니다.

## 문서 목록

| 문서 | 내용 |
|---|---|
| [요청과 연결](./BEP-1089/requests.ko.md) | worker → api → agent gateway → node agent 요청, gateway 터널과 연결 row, node agent 연결, cluster gateway 의 요청 중계 |
| [보고와 Envoy 설정](./BEP-1089/webhook.ko.md) | 터널로 오는 두 gateway 의 보고, Envoy 설정 파일 교체 |
| [등록과 인증](./BEP-1089/registration.ko.md) | 인증 경로, 가입 토큰과 컴포넌트 토큰, 신원 확인, Kubernetes 클러스터 설치 |

## 영향

- 고객 클러스터: chart 하나 설치와 가입 토큰 등록이 필요합니다.
- 컴포넌트 사이에 TLS 를 끝내는 L7 로드밸런서를 두지 않습니다(L4 TCP passthrough).
- api 의 터널 중계는 worker 요청의 전달이고 사용자 요청 처리 안의 외부 호출이 아닙니다(BEP-1086).
- api replica 는 gateway 터널 연결과 연결 row 의 heartbeat 를 유지합니다.

## 구현 순서

1. 계약(이슈 미정): 터널 요청과 보고, 연결, 등록, 설정 파일 교체의 OpenAPI 와 WebSocket 메시지 정의
2. agent gateway(이슈 미정): 터널 연결과 연결 row, 요청 전달, 보고 전달, Envoy 설정 파일 교체
3. node agent(이슈 미정): 노드에서 컨테이너 실행과 보고
4. cluster gateway(이슈 미정): kube API 중계, watch 결과 보고, chart
5. 등록과 인증(이슈 미정): 가입 토큰, 컴포넌트 토큰 발급, 신원 확인

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1087 v2 Worker, BEP-1092 v2 App Access
- BEP-1057 agent 재설계, BEP-1061 커널 lifecycle, BEP-1079 VXLAN overlay
- BEP-1088 확장 지점, BEP-1090 v2 Kernel Entrypoint
- Python agent 의 RPC 표면: `src/ai/backend/agent/server.py`
- kubeadm, k3s, Teleport 의 가입 방식
