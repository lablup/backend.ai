<!-- context-for-ai
type: master-bep
scope: v2 Manager worker 의 lease(엔티티 종류별, 실행 환경별), 깨우기, reconciler, 전이 함수, runtime interface, 관측 table 과 깨어남, 놓친 보고 비교, 삭제 수명 reconcile
detail-docs: [execution.ko.md, runtime.ko.md, deletion.ko.md]
key-constraints: [worker 는 외부 요청을 받지 않고 Manager 네트워크 안에만 두며 gateway 로 직접 요청하지 않고 api 의 터널을 거침, worker 는 kube-apiserver 에 직접 연결하지 않고 informer 를 실행하지 않음, 상태 모델은 BEP-1084 가 정함, 보고는 api 가 받음]
phases: 3
-->

# v2 Worker

## 목표

v2 Manager worker 가 Postgres 만으로 깨어나 요청한 상태와 실제 상태의 차이를 reconcile 합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| lease 와 깨우기 | worker 가 없음(`cmd/` 는 `doc.go` 만) | lease 마다 worker 하나만 실행하고 NOTIFY 와 주기적 확인으로 깨어남 | BAI-1016 |
| reconciler 와 전이 함수 | reconciler 틀이 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | 허용된 전이만 조건부 update 로 기록 | BAI-1016 |
| runtime interface 와 fake | Runtime interface 와 `runtime/fake` 가 없음(`internal/`) | fake runtime 으로 reconciler 테스트가 동작 | BAI-1016 |
| 놓친 보고 비교 | 보고 비교가 없음(`internal/`) | gateway 를 거친 list 로 놓친 보고가 복구됨 | BAI-1016 |
| 삭제 수명 reconcile | 삭제 reconciler 가 없음(`internal/`) | purge 한 엔티티의 하위 정리와 row 삭제까지 진행 | BAI-1016 |

## 목표가 아닌 것

- 상태 모델(요청, 상태, 보고 column 의 구분): BEP-1084 에서 다룹니다.
- 상태 column, 전이 history 의 모양과 기록 규칙, 기존 history 의 이전: BEP-1095 에서 다룹니다.
- 계층, 조립, 테스트 종류: BEP-1085 에서 다룹니다.
- 요청 처리, 이벤트 전달: BEP-1086, 보고 수신: BEP-1089 에서 다룹니다.
- agent gateway, cluster gateway 의 터널과 node agent 요청, 터널로 오는 보고: BEP-1089 에서 다룹니다.
- 스케줄링 알고리즘과 idle checker 의 이전(BEP-1054, BEP-1055): 별도 BEP 에서 다룹니다.

## 문서 목록

| 문서 | 내용 |
|---|---|
| [실행 구조](./BEP-1087/execution.ko.md) | lease(엔티티 종류별, 환경별), 깨우기, reconciler 루프와 전이 함수, 실행 상태의 전이 |
| [runtime](./BEP-1087/runtime.ko.md) | runtime interface 와 fake, 관측 table 과 깨어남, 놓친 보고 비교 |
| [삭제 수명 reconcile](./BEP-1087/deletion.ko.md) | 삭제 수명의 전이, 업무 상태와 속성, purge 의 정리 |

## 구현 순서

1. 실행 구조(이슈 미정): lease 를 잡은 worker 가 깨어나 fake runtime 으로 reconciler 를 실행
2. runtime(이슈 미정): api 의 터널을 거친 두 runtime 의 세션 실행, 놓친 보고 복구
3. 삭제 수명(이슈 미정): purge 한 엔티티가 row 삭제까지 진행

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1085 v2 Go 코드 구조
- BEP-1089 v2 Gateway 와 Node Agent 계약
- BEP-1030 sokovan 상태 전이, BEP-1054 idle checker
- BEP-1061 agent 커널 lifecycle, BEP-1069 삭제 수명
- Python sokovan: `src/ai/backend/manager/sokovan/`
