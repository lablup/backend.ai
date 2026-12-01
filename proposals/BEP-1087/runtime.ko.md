<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: runtime interface, fake runtime, 보고 table 을 읽어 깨어나는 worker, 놓친 보고 비교
depends-on: [execution.ko.md]
-->

# BEP-1087: runtime

## 설계

### runtime interface 와 fake runtime

![runtime 호출과 보고](runtime.ko.svg)

`reconcile` 패키지가 Runtime interface 를 정의하고 구현은 `runtime` 아래에 둡니다(BEP-1085). 두 구현의 차이와 Kubernetes 객체 대응은 BEP-1084 이고, 두 구현 모두 gateway(bare-metal 은 agent gateway, Kubernetes 는 cluster gateway)에 직접 연결하지 않고, gateway 연결을 가진 Manager api replica 로 요청하면 replica 가 터널로 전달합니다(BEP-1089). 작업 요청의 접수 응답과 멱등 규칙은 BEP-1089 의 요청 계약을 따르고, `runtime/fake` 는 같은 계약에 따라 reconciler 테스트에 사용합니다.

| 동작 | 규칙 |
|---|---|
| 준비, 생성, 삭제 | BEP-1089 의 요청 계약. 결과는 보고 |
| 목록 | 응답으로 반환, 놓친 보고 비교와 복구에 사용 |
| 오류 | 다시 시도할 오류와 포기할 오류를 구분해 reconciler 에 반환. gateway 연결이 없어 api 가 돌려준 즉시 실패는 다시 시도할 오류 |
| 이벤트 | 보고 table 의 변화를 reconciler 로 전달 |

### 보고 table 로 깨어남

![보고 table 로 깨어나는 worker](gateway-report.ko.svg)

보고의 수신과 보고 table 기록은 BEP-1089 가 맡습니다. worker 는 api 가 터널로 받아 보고 table 에 기록한 값을 NOTIFY 와 주기적 확인으로 읽어 reconcile 큐에 넣고, kube-apiserver 에 직접 연결하지 않으며 informer 를 실행하지 않습니다.

| 항목 | 규칙 |
|---|---|
| 보고 경로 | BEP-1089 의 보고 수신(bare-metal 과 Kubernetes 가 같음) |
| 깨우기 | 보고 table 의 변화를 NOTIFY 로 받고 주기적 확인이 안전망 |

### 놓친 보고 비교

![놓친 보고 비교](missed-reports.ko.svg)

gateway 의 보고는 전달이 끊기면 놓칠 수 있습니다. worker 는 주기적으로, gateway 나 노드를 다시 연결한 때도 gateway 를 거친 runtime 목록(Kubernetes 는 list)을 받아 보고 table 의 관측값과 비교하고 차이를 같은 조건부 upsert 로 기록합니다.

| 항목 | 규칙 |
|---|---|
| 비교 대상 | runtime 목록의 커널 상태와 보고 table 의 관측값 |
| 기록 | `observed_at` 이 더 새로운 경우만 반영 |
