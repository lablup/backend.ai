<!-- context-for-ai
type: detail-doc
parent: BEP-1089 (v2 Agent Gateway 와 Node Agent 계약)
scope: 보고 webhook, Envoy 설정 파일 교체
depends-on: [requests.ko.md]
-->

# BEP-1089: webhook 과 Envoy 설정

## 설계

### 보고 webhook

![보고 webhook](reports.ko.svg)

node agent 는 커널 전이, 이미지 pull 진행, 목록을 WebSocket 으로 gateway 에 보내고, gateway 는 Manager api 의 보고 수신 경로로 webhook 을 보냅니다. worker 는 보고를 받지 않고 api 가 보고 table 에 기록한 값을 NOTIFY 와 주기적 확인으로 읽습니다. 전이 보고는 BEP-1061 의 통합 전이 이벤트 필드(kernel id, from, to, reason, result, error)를 따릅니다.

| 항목 | 규칙 |
|---|---|
| 수신 | Manager api 가 받음, 어느 replica 든 처리 |
| 멱등 | `observed_at` 비교와 upsert 로 같은 보고를 여러 번 받아도 한 번만 반영 |
| 전달 실패 | gateway 가 보관했다가 다시 보냄 |
| 상태 | 보고는 사실만 담고 상태 전이는 worker 가 결정 |

### Envoy 설정 파일 교체

![Envoy 설정 파일 교체](envoy.ko.svg)

bare-metal 사이트는 Envoy 프로세스 하나를 두고, gateway 가 설정 파일(파일 xDS)을 임시 파일에 기록한 후 rename 으로 원자적으로 교체합니다. Envoy 는 파일 변경을 감지해 반영하며 거부된 갱신은 마지막 정상 설정을 유지하므로, gateway 는 반영 여부를 Envoy stats 로 확인합니다. route 의 내용과 ext_authz 는 BEP-1092 가 정합니다.

| 항목 | 규칙 |
|---|---|
| 입력 | route 집합과 버전(요청과 연결 문서의 route 집합 전달) |
| 교체 | 임시 파일 후 rename |
| 반영 확인 | Envoy stats, ACK 는 없음 |

기각한 대안: Envoy Gateway standalone. 공식 문서가 실험 기능이라 운영에 쓰지 말라고 안내합니다.
