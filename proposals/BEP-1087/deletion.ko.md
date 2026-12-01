<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: 삭제 수명 reconcile
depends-on: [execution.ko.md]
-->

# BEP-1087: 삭제 수명 reconcile

## 설계

### terminating, deleted, 영구 삭제

![삭제 수명 reconcile](deletion.ko.svg)

삭제 요청과 상태 값은 BEP-1084 가 정하고, 이 문서는 worker 의 reconcile 만 다룹니다. 복원 유예가 끝난 엔티티를 `terminating` 으로 전이하고 외부 자원을 각자의 종료 경로로 종료하며, 완료를 보고로 확인한 후에만 `deleted` 로 전이합니다. 보존 기간이 지나면 하위 table 부터 batch 로 영구 삭제합니다(BEP-1069, BEP-1063).

| 단계 | worker 의 일 |
|---|---|
| `terminating` | 세션의 커널, vfolder 의 파일, 배포 엔드포인트의 route 같은 외부 자원마다 종료 요청 |
| `deleted` | 외부 자원이 모두 종료된 후 전이 |
| 영구 삭제 | 보존 기간 후 하위 table 부터 batch 삭제 |
| 실패 | 재시도, 고아 정리는 안전망, 출구는 force purge 하나이고 감사 로그에 기록 |

기각한 대안: 요청 안에서 동기 삭제. 외부 자원은 한 트랜잭션에 들어가지 않아 row 가 먼저 사라집니다.
