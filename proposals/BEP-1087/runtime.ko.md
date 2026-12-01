<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: runtime interface, fake runtime, Kubernetes informer, 놓친 보고 비교
depends-on: [execution.ko.md]
-->

# BEP-1087: runtime

## 설계

### runtime interface 와 fake runtime

![runtime 호출과 보고](runtime.ko.svg)

`reconcile` 패키지가 Runtime interface 를 정의하고 구현은 `runtime` 아래에 둡니다(BEP-1085). 두 구현의 차이와 Kubernetes 객체 대응은 BEP-1084 이고, bare-metal 구현은 agent gateway 로 요청을 보냅니다(BEP-1089). 작업 요청의 접수 응답과 멱등 규칙은 BEP-1089 의 요청 계약을 따르고, `runtime/fake` 는 같은 계약에 따라 reconciler 테스트에 사용합니다.

| 동작 | 규칙 |
|---|---|
| 준비, 생성, 삭제 | BEP-1089 의 요청 계약. 결과는 보고 |
| 목록 | 응답으로 반환, 놓친 보고 비교와 복구에 사용 |
| 오류 | 다시 시도할 오류와 포기할 오류를 구분해 reconciler 에 반환 |
| 이벤트 | 보고 table 의 변화를 reconciler 로 전달 |

### Kubernetes informer

![Kubernetes informer](informer.ko.svg)

worker 하나가 자원 그룹이 참조하는 모든 클러스터의 informer 를 실행하고, 관리 label selector 로 시작 때 list 한 후 watch 합니다. 연결은 worker 가 kube-apiserver 로 먼저 여는 outbound 이므로 worker 는 외부 요청을 받지 않으며, informer 는 lease 안에서만 실행해 단일 실행이 보장됩니다. 변화는 보고 table 에 기록하고 reconcile 큐에 바로 넣습니다.

| 항목 | 규칙 |
|---|---|
| 범위 | 첫 릴리스는 같은 클러스터만, 원격 클러스터는 후속 |
| 시작과 재연결 | list 후 watch, lease 이전 후의 새 worker 도 같음 |
| 보고 기록 | api 의 보고 수신 경로와 같은 조건부 upsert 함수 |

### 놓친 보고 비교

![놓친 보고 비교](missed-reports.ko.svg)

bare-metal 의 보고는 gateway 가 api 로 보내므로 전달이 끊기면 놓칠 수 있습니다. worker 는 주기적으로, 노드를 다시 연결한 때도 runtime 목록을 받아 보고 table 의 관측값과 비교하고 차이를 같은 조건부 upsert 로 기록합니다.

| 항목 | 규칙 |
|---|---|
| 비교 대상 | runtime 목록의 커널 상태와 보고 table 의 관측값 |
| 기록 | `observed_at` 이 더 새로운 경우만 반영 |
