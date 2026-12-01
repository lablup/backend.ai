<!-- context-for-ai
type: detail-doc
parent: BEP-1085 (v2 Go 코드 구조)
scope: interface 위치, 금지 목록, 설정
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
