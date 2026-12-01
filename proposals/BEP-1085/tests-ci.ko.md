<!-- context-for-ai
type: detail-doc
parent: BEP-1085 (v2 Go 코드 구조)
scope: 테스트 종류, 계층별 fake 와 helper
depends-on: [layers.ko.md, db-api.ko.md]
-->

# BEP-1085: 테스트와 CI

## 설계

### 테스트 종류와 계층별 대체

![테스트 종류와 계층별 대체](tests.ko.svg)

DB 테스트는 테스트마다 template DB 에서 DB 를 생성하는 `dbtest` 가 기본이고 store 를 대신하는 가짜 구현은 없습니다. PR gate 와 integration 별도 job 은 BEP-1083 을 따릅니다.

| 종류 | 기준 | 위치 | `go test -short` |
|---|---|---|---|
| unit | 외부 의존이 없는 순수 로직 | 대상 패키지의 `_test.go` | 실행 |
| 외부 서비스 대기 | 외부 서비스나 실제 시간을 기다림 | 대상 패키지의 `_test.go` | 건너뜀 |
| `dbtest.New` | 실제 PostgreSQL 의 동작(query, 제약, 트랜잭션) | 대상 패키지의 `_test.go` | 건너뜀 |
| integration | 조립한 서버나 실행 중인 서버에 요청. CI 에서는 별도 job | `tests/integration/`(`//go:build integration`) | 빌드하지 않음 |

| 대상 | 규칙 |
|---|---|
| store | `dbtest.New` 로 실제 DB 에서 확인 |
| service | 같은 엔티티의 실제 store 로 테스트 |
| reconcile | `runtime/fake` 로 테스트. 구현 runtime 은 import 하지 않음 |
| 조립 | `app` 의 smoke 테스트와 integration 테스트가 확인 |
