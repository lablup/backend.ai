<!-- context-for-ai
type: detail-doc
parent: BEP-1085 (v2 Go 코드 구조)
scope: interface 위치, 금지 목록, 설정, 바이너리와 contract
depends-on: []
-->

# BEP-1085: 계층과 조립

## 설계

### interface 위치와 금지 목록

![interface 위치와 금지 목록](layers-interface.ko.svg)

조립은 `app` 과 `assembly` 의 코드로 합니다.

| 규칙 | 내용 |
|---|---|
| 위치 | interface 는 사용하는 쪽 패키지에 작게 정의 |
| 시그니처 | domain 타입만 포함 |
| 구현 | 구체 타입을 반환 |
| 시점 | 필요하기 전에 interface 를 정의하지 않음 |
| 엔티티 사이 | 엔티티 패키지끼리 import 하지 않고, 다른 엔티티가 필요하면 쓰는 쪽에 작은 interface 정의 |
| 테스트용 대체 | interface 를 정의한 패키지에 두지 않고 구현 옆 패키지(`runtime/fake`)에 둠 |

| 금지 | 비고 |
|---|---|
| DI 라이브러리 | |
| `init()` 등록 | |
| 패키지 전역 service | |
| `common`, `util` 패키지 | |
| 모든 패키지를 import 하는 `testutil` | 계층별 helper 로 대체 |

### 설정

![설정 조립](layers-config.ko.svg)

바이너리마다 Options → Complete → New 순서로 조립합니다. 계층 패키지는 자기 Config 만 받습니다.

| 단계 | 내용 |
|---|---|
| Options | 바이너리가 받은 입력 값 |
| Complete | 기본값 채움, 검증 |
| New | 검증을 마친 설정으로 서버 조립 |

### 바이너리와 contract

![바이너리와 contract](binaries.ko.svg)

바이너리는 `cmd/<바이너리>` 와 `internal/<바이너리>/app` 한 쌍으로 만들고, 컴포넌트 사이 요청과 보고 타입은 `internal/contract/<계약>/` 에 둡니다. 컴포넌트끼리는 contract 만 import 하며 depguard 가 검사합니다.

| 바이너리 | 역할 |
|---|---|
| Manager api | 동작 API, 보고 수신, ext_authz(BEP-1084) |
| worker | sokovan, reconciler. api 와 별도 바이너리 |
| agent gateway | bare-metal 사이트마다 하나 |
| cluster gateway | Kubernetes 클러스터마다 하나, 상태 없음 |
| node agent | bare-metal 노드마다 하나 |
| kernel entrypoint | 커널마다 상주 |
