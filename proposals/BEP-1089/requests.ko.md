<!-- context-for-ai
type: detail-doc
parent: BEP-1089 (v2 Gateway 와 Node Agent 계약)
scope: worker 의 요청(앱 시작과 중지 포함)과 api 의 터널 중계, gateway 터널과 연결 row, node agent 연결, cluster gateway 의 요청 중계
depends-on: []
-->

# BEP-1089: 요청과 연결

## 설계

### worker 의 요청

![worker 에서 node agent 까지의 요청](requests.ko.svg)

worker 는 gateway 로 직접 요청하지 않고, 그 gateway 의 터널 연결을 가진 Manager api replica 로 내부 HTTP 요청을 보내며, replica 가 터널로 gateway 에, gateway 가 node agent 가 연 WebSocket 으로 노드에 전달합니다. api 의 중계는 worker 요청의 전달이며 사용자 요청 처리 안의 호출이 아닙니다. 작업 요청은 접수 응답(ack)만 즉시 반환하고 진행과 결과는 보고로 전달하며(BEP-1061), 상태 전이의 권한은 Manager 에만 있습니다.

| 요청 | 응답 | 비고 |
|---|---|---|
| 이미지 pull | ack | 진행과 결과는 보고 |
| 커널 생성 | ack | 요청의 객체 이름(대상 id 로 만듦)을 컨테이너 이름과 label 로 씀. 이름으로 멱등, 이미 있으면 성공 |
| 커널 삭제 | ack | 없는 커널도 성공 |
| 커널 목록 | 목록 | label 로 자기 설명, 놓친 보고 비교와 복구에 사용(BEP-1087) |
| capability 조회 | 목록 | commit 같은 선택 기능의 지원 여부 |
| route 집합 전달 | ack | worker 가 보내는 route 집합과 버전, gateway 가 Envoy 설정 파일로 반영(보고와 Envoy 설정 문서) |
| 앱 시작, 앱 중지 | ack | node agent 가 커널의 kernel entrypoint socket 으로 전달, 결과는 보고(BEP-1090) |

### gateway 터널과 node agent 연결

![gateway 터널과 node agent 연결](connection.ko.svg)

gateway 가 Manager api 로 먼저 WebSocket 터널을 열고(TLS 위의 컴포넌트 토큰), node agent 가 gateway 로 먼저 WebSocket 을 열어 agent id 와 capability 를 보냅니다. 연결을 먼저 여는 쪽이 안쪽이므로 NAT 안쪽 노드와 사이트도 동작하고, 요청과 보고가 같은 터널로 오갑니다. 로드밸런서는 L4 TCP passthrough 이고 터널 전용 api replica 로 역할을 나누는 것은 후속입니다.

| 항목 | 규칙 |
|---|---|
| 연결 방향 | node agent → gateway → api. gateway 는 노드로, api 는 gateway 로 연결하지 않음 |
| 연결 row | `service_catalog` 의 gateway 연결 row: gateway id, api replica id, 내부 주소, 연결 세대, heartbeat 시각. worker 가 연결을 가진 replica 를 찾는 데 사용 |
| 재연결 | 같은 gateway 가 다시 연결하면 세대를 올려 이전 연결을 대체하고, 세대가 현재 값이 아닌 연결의 응답과 보고는 버림. 같은 agent id 로 다시 연결한 node agent 도 이전 연결을 대체 |
| 연결 없음 | api 가 즉시 실패를 반환, worker 의 reconcile 이 다시 시도 |
| 중복 요청 | 작업 요청에 idempotency key 를 두고 gateway 가 같은 key 의 요청을 무시 |
| api replica 중단 | heartbeat 만료로 연결 row 를 무시 |
| node agent 등록 내용 | agent id, capability. 신원은 컴포넌트 토큰의 row id(등록과 인증 문서) |

### cluster gateway 의 요청 중계

![cluster gateway 의 요청 중계](cluster-gateway.ko.svg)

cluster gateway 는 클러스터마다 하나이고 상태를 두지 않으며, api 로 먼저 연 터널로 받은 worker 의 kube API 요청을 클러스터의 kube-apiserver 로 중계합니다. 관리 label 객체의 watch 결과는 같은 터널로 api 에 보내고, worker 는 gateway 와 kube-apiserver 에 직접 연결하지 않습니다. 클러스터 자격 증명은 클러스터 안 ServiceAccount 로만 둡니다.

| 항목 | 규칙 |
|---|---|
| kube API 요청 | worker → api replica → 터널 → cluster gateway → kube-apiserver. 객체 생성, 삭제, 목록, HTTPRoute 기록 |
| watch 결과 | 관리 label 객체의 변화를 터널로 api 에 전달(보고와 Envoy 설정 문서) |
| 놓친 보고 비교 | worker 가 터널을 거친 list 로 비교(BEP-1087) |
| 앱 시작, 앱 중지 | cluster gateway 가 kernel entrypoint 의 Pod 포트와 토큰으로 전달, 결과는 같은 터널의 보고(BEP-1090) |
| 상태 | 없음. 클러스터마다 하나 |
