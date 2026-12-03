<!-- context-for-ai
type: detail-doc
parent: BEP-1089 (v2 Gateway 와 Node Agent 계약)
scope: 터널로 오는 두 gateway 의 보고, Envoy 설정 파일 교체
depends-on: [requests.ko.md]
-->

# BEP-1089: 보고와 Envoy 설정

## 설계

### 보고 경로

![보고 경로](reports.ko.svg)

node agent 는 커널 전이, 이미지 pull 진행, 앱 시작 결과, 목록을 WebSocket 으로 agent gateway 에 보내고, agent gateway 와 cluster gateway(관리 label 객체의 watch 결과)는 api 로 먼저 연 터널로 보고를 보내고, 그 연결을 가진 api replica 가 받습니다. worker 는 보고를 받지 않고 api 가 관측 table 에 기록한 값을 NOTIFY 와 주기적 확인으로 읽습니다. 전이 보고는 BEP-1061 의 통합 전이 이벤트 필드(kernel id, from, to, reason, result, error)를 따릅니다.

| 항목 | 규칙 |
|---|---|
| 수신 | gateway 터널을 가진 Manager api replica 가 받아 관측 table 에 기록(BEP-1087) |
| 보고하는 쪽 | agent gateway, cluster gateway. 보고한 gateway 가 그 노드, 클러스터를 맡는지 api 가 확인하고 현재 세대가 아닌 연결의 보고는 버림(요청과 연결, 등록과 인증 문서) |
| 멱등 | `observed_at` 비교와 조건부 update 로 같은 보고를 여러 번 받아도 한 번만 반영 |
| 전달 실패 | 터널이 끊긴 동안 agent gateway 가 보관했다가 다시 보냄. cluster gateway 는 상태가 없어 worker 의 list 비교로 복구 |
| 상태 | 보고는 사실만 담고 상태 전이는 worker 가 결정 |

### Envoy 설정 파일 교체

![Envoy 설정 파일 교체](envoy.ko.svg)

bare-metal 사이트는 Envoy 프로세스 하나를 두고, agent gateway 가 설정 파일(파일 xDS)을 임시 파일에 기록한 후 rename 으로 원자적으로 교체합니다. Envoy 는 파일 변경을 감지해 반영하며 거부된 갱신은 마지막 정상 설정을 유지하므로, gateway 는 반영 여부를 Envoy stats 로 확인합니다. route 의 내용과 ext_authz 는 BEP-1092 가 정합니다.

| 항목 | 규칙 |
|---|---|
| 입력 | route 집합과 버전(요청과 연결 문서의 route 집합 전달) |
| 교체 | 임시 파일 후 rename |
| 반영 확인 | Envoy stats, ACK 는 없음 |

기각한 대안: Envoy Gateway standalone. 공식 문서가 실험 기능이라 운영에 쓰지 말라고 안내합니다.
