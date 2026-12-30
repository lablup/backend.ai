# v2 자격 증명

## 목표

v2 가 로그인 세션과 토큰으로 인증하고, 공개키 서명 없이 파일 토큰을 발급합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| DB 로그인 세션 | `login_sessions` 에 만료 시각이 없음(`migrations/0001_initial_schema.sql`) | Valkey 없이 로그인, 만료, 취소가 동작 | (이슈 미정) |
| 범위와 만료가 있는 토큰 | 개인 토큰 table 이 없음(`migrations/0001_initial_schema.sql`) | 범위 밖 요청과 만료된 토큰을 거부 | BAI-2472 |
| CLI 브라우저 로그인 | 로그인 경로가 없음(`internal/api/rest`) | CLI 가 비밀번호 없이 브라우저 승인으로 토큰을 받음 | (이슈 미정) |
| 쿠키 요청의 출처 확인 | 출처 확인이 없음(`internal/api/middleware`) | 다른 출처의 브라우저 쓰기 요청을 거부 | (이슈 미정) |
| 로그인 실패 제한 | 실패 횟수 기록이 없음(`migrations/0001_initial_schema.sql`) | api replica 가 여럿이어도 한도가 같음 | (이슈 미정) |
| 대리 실행 | 요청 맥락에 사용자가 하나(`internal/domain/rbac`) | 감사 기록에 요청한 사용자와 대상 사용자가 남음 | (이슈 미정) |
| 파일 토큰 서명 | 파일 토큰 서명이 없음(`internal/`) | 서명과 검증에 RSA 와 ECC 를 사용하지 않음 | (이슈 미정) |

## 목표가 아닌 것

- SSO 와 TOTP 의 요청, 응답 형식: BEP-1101 에서 다룹니다.
- 원격 MCP 서버와 OAuth 2.1, service account, IdP 계정 동기화: 다루지 않습니다.
- keypair 의 자원 정책, SSH 키의 새 위치: 도메인 Epic 에서 다룹니다.
- API 호출 제한: 앞단 proxy 에 두고 Manager 에는 두지 않습니다.
- DB 에 저장하는 secret 의 암호화: BEP-1065 에서 다룹니다.
- 앱과 모델 서빙의 토큰: BEP-1092 에서 다룹니다.
- 세션 SSH 키, 컴포넌트 사이 인증서, KCMVP 암호 모듈: 후속으로 다룹니다.

## 설계

### 로그인 세션과 토큰

![사용처별 자격 증명](BEP-1093/credentials.ko.svg)

로그인 세션은 로그인할 때 만들고, 토큰은 로그인한 사용자가 따로 발급합니다. 둘 다 256비트 임의의 값이며 DB 에는 SHA-256 hash 만 저장하고 요청마다 확인합니다. 토큰은 `bai_<종류>_<row id>_<비밀 부분><checksum>` 형식이고 원문은 발급할 때 한 번만 보입니다.

| 자격 증명 | 사용처 | 만료 기본값(설정으로 변경) |
|---|---|---|
| 로그인 세션 | WebUI. HttpOnly, Secure, SameSite 쿠키 | 미사용 7일, 전체 30일 |
| CLI 토큰 | 사람이 사용하는 CLI. 브라우저 승인으로 발급 | 30일 |
| 개인 토큰 | SDK, 자동화, 로컬 MCP 서버 | 90일, 최대 365일. 만료 없음은 두지 않음 |

| 항목 | 규칙 |
|---|---|
| 토큰 범위 | 읽기 전용 여부, 엔티티 종류, project 목록, 대리 실행 여부. 기본값은 개인 토큰이 읽기 전용, CLI 토큰이 대리 실행을 제외한 전체 |
| 토큰의 권한 | 사용자의 현재 권한과 토큰 범위의 교집합 |
| 토큰 발급 | 로그인 세션만 가능. 토큰으로 다른 토큰을 발급하지 못함 |
| CLI 로그인 | loopback redirect 와 PKCE. 브라우저가 없는 환경만 device code |
| 로컬 MCP 서버 | 환경 변수의 개인 토큰. 토큰을 다른 서비스로 보내지 않음 |
| 사용 기록 | 토큰의 사용 시각은 최대 1분에 한 번, 세션은 미사용 한도의 절반이 지난 경우만 기록 |

기각한 대안: JWT 세션과 access 토큰. 권한 판정이 DB 를 읽으므로 조회가 남고 취소가 늦습니다.

### 만료, 취소와 access key

![사건별 로그인 세션과 토큰](BEP-1093/lifecycle.ko.svg)

로그인 세션과 토큰의 수명은 서로 독립이고, 취소와 사용자 비활성화는 다음 요청부터 적용되고 상태 polling 도 같습니다. v2 는 keypair HMAC 서명을 받지 않고(BEP-1086), access key 는 Python LTS 릴리스에서 지원 종료까지 동작합니다. 기존 로그인 세션은 이전하지 않습니다.

| 사건 | 로그인 세션 | 토큰 |
|---|---|---|
| WebUI 로그아웃 | 그 세션만 취소 | 유지 |
| 비밀번호 변경 | 현재 세션을 제외하고 취소 | 유지. 사용자가 함께 취소를 선택할 수 있음 |
| 사용자 비활성화, 삭제 | 거부 | 거부 |
| 관리자의 전체 취소 | 취소 | 취소 |
| 외부 비활성화(IdP 차단) | `Refresher` 가 있는 방식은 재확인 주기 안에 취소 | `Refresher` 가 있는 방식은 재확인 주기 안에 CLI 토큰, 개인 토큰 취소 |
| 동시 로그인 한도 초과 | `session_limit` 단계에서 사용자가 끊을 세션을 골라 취소 | 세지 않음. 사용자별 개수 한도를 따로 둠 |

| access key 의 기존 사용처 | v2 |
|---|---|
| SDK, CLI | 개인 토큰, CLI 토큰 |
| 세션 환경 변수 `BACKENDAI_ACCESS_KEY` | 제거. `BACKENDAI_USER_UUID` 사용 |
| Reservoir 의 Manager 사이 요청 | 개인 토큰 |
| `access_key` column 을 가진 table | 사용자 id 로 변경(도메인 Epic) |

기각한 대안: 전환 기간에 v2 가 HMAC 을 받는 방식. v1 API 가 없어 기존 스크립트는 그대로 동작하지 않고, 복원할 수 있는 secret key 를 계속 보관해야 합니다.

### 요청 보호

![출처 확인, 로그인 실패 제한, 대리 실행](BEP-1093/requests.ko.svg)

다른 출처의 브라우저 쓰기 요청은 Go 표준 라이브러리의 `http.CrossOriginProtection` 으로 거부합니다(로그인 callback 은 제외). 로그인 실패 횟수는 DB 에 기록해 api replica 가 한도를 공유합니다. superadmin 은 `X-BackendAI-Act-As` 헤더로 다른 사용자의 권한으로 요청하고, 요청 맥락은 요청한 사용자와 대상 사용자를 따로 가집니다.

| 출처 확인과 로그인 실패 | 규칙 |
|---|---|
| 허용 출처와 CORS | api 와 같은 출처, 설정에 등록한 WebUI 출처. `*` 는 받지 않음. 로그인 callback 은 출처 확인에서 제외하고 state 와 로그인 시작 쿠키로 확인 |
| 쿠키 | `SameSite=Lax`, `Secure`, `HttpOnly`. POST callback 을 받는 로그인 시작 쿠키만 `SameSite=None`. 토큰과 함께 온 요청은 400 으로 거부. ingress gateway group 의 도메인은 WebUI 와 api 의 쿠키 범위 밖이라 앱 주소에는 로그인 쿠키가 전달되지 않음 |
| GET, GQL | GET 은 상태를 변경하지 않음. 예외는 앱의 로그인 확인 주소로, 로그인 쿠키를 확인하고 1회용 코드를 저장해 앱 주소로 redirect([BEP-1092](BEP-1092-v2-app-access.ko.md)). GQL 은 query 도 POST 로만 받음 |
| 로그인 차단 | 실패 key 별로 한도와 차단 시간은 설정, 관리자가 해제. 자격 증명은 (인스턴스, 입력 이름, client IP), 2단계는 (사용자, client IP) |
| 사용자 전체의 실패 | 별도 한도를 넘으면 응답을 늦춤. 차단하지 않음 |
| 세는 실패 | 자격 증명과 TOTP. 없는 사용자도 같은 응답 |
| client IP | 설정에 등록한 proxy 가 보낸 헤더만 사용 |

| 대리 실행 | 규칙 |
|---|---|
| 권한 판정, 생성한 엔티티의 소유자 | 대상 사용자 |
| 감사 기록 | 요청한 사용자와 대상 사용자 |
| 사용자 LSN(BEP-1094) | 요청한 사용자 |
| 토큰 발급, 비밀번호 변경, 로그인 세션 조회 | 대리 실행 중에는 거부 |
| 토큰으로 온 요청 | 토큰 범위가 대리 실행을 포함한 경우만 허용 |

기각한 대안: CSRF 토큰. 표준 라이브러리의 헤더 확인으로 충분하고 WebUI 의 추가 요청이 없습니다.

### 서명

![파일 토큰의 서명과 공개키를 사용하는 위치](BEP-1093/signatures.ko.svg)

파일 토큰은 Storage Proxy 마다 다른 256비트 대칭 키의 HMAC-SHA256 으로 서명하며 BEP-1086 의 비대칭 서명을 대신하고, 키가 유출되어도 그 Storage Proxy 의 토큰만 만들 수 있습니다. NIST IR 8547 은 RSA, ECDSA, EdDSA 를 2030년 이후 deprecated, 2035년 이후 금지로 정합니다. 로그인 세션, 토큰, 파일 토큰은 공개키를 사용하지 않아 교체 대상이 아닙니다.

| 파일 토큰 | 규칙 |
|---|---|
| `aud` | 토큰을 받을 Storage Proxy 하나. 다른 Storage Proxy 는 거부 |
| `kid` | 키 교체 중에는 이전 키의 토큰도 만료까지 받음 |
| 키 전달 | Storage Proxy 가 컴포넌트 토큰으로 인증한 TLS 연결에서 받음 |
| 키 보관 | DB 에 BEP-1065 의 방식으로 암호화 |
| 알고리즘 | 키마다 서버가 정함. 토큰 헤더의 `alg` 로 고르지 않음 |

| 공개키를 사용하는 위치 | 방식 |
|---|---|
| TLS 키 교환 | Go 기본값인 X25519MLKEM768 을 유지 |
| TLS 인증서 | 공개 CA 가 ML-DSA 인증서를 발급하는 시점에 교체 |
| OIDC id token | 허용 알고리즘을 설정으로 두고 IdP 지원에 맞춰 ML-DSA(RFC 9964)를 추가 |

기각한 대안: ML-DSA-44 파일 토큰. 서명만 3,227자이고 검증하는 쪽이 Storage Proxy 하나라 공개키가 필요하지 않습니다.

## 영향

- SDK, CLI: access key 대신 토큰을 사용합니다.
- WebUI: v2 로 전환한 후 사용자가 다시 로그인합니다.
- Storage Proxy: api 의 공개 키 대신 자신의 대칭 키를 보관합니다.
- 호출 제한: keypair 의 `rate_limit` 이 적용되지 않습니다.
- BEP-1086: 파일 토큰의 서명과 공개 키 row 를 이 BEP 에 맞게 변경합니다.

## 구현 순서

1. 로그인 세션: Valkey 없이 로그인, 만료, 취소, 출처 확인, 실패 제한이 동작
2. 개인 토큰: 범위와 만료가 있는 토큰으로 요청하고 로컬 MCP 서버가 조회
3. CLI 브라우저 로그인: 비밀번호 없이 CLI 토큰을 발급
4. 대리 실행: 두 사용자가 감사 기록에 남음
5. 파일 토큰: Storage Proxy 별 키로 서명하고 검증

### 개인 토큰의 구현 범위

| 항목 | 구현한 내용 | 구현하지 않은 내용 |
|---|---|---|
| 발급 | 서버 관리 명령 `manager token issue --user <email> --name <name> [--expires <기간>]`. 개인 토큰만 발급하고 원문은 한 번만 출력. `--expires` 기본값 90일, 최대 365일은 고정 상한 | REST 발급. 로그인 세션이 생기면 추가 |
| 인증 | `Authorization: Bearer <토큰>`. 형식, checksum, row id 로 찾은 hash, 만료, 취소, 사용자 활성 상태를 요청마다 확인하고 실패는 모두 401 | 로그인 세션, 범위의 판정 |
| 조회 | 사용자는 자기 토큰을 조회. 모든 토큰의 조회는 superadmin 과 monitor 만. 응답에 토큰 원문과 hash 가 없음 | |
| 취소 | 사용자 UPDATE 권한이 있는 역할이 취소. superadmin 과 monitor 사용자의 토큰은 그 사용자 본인과 superadmin 이 취소 | 관리자의 전체 취소(revoke-all) |
| 범위 | | 토큰 범위 column 과 판정. 개인 토큰의 읽기 전용 기본값은 적용하지 않음. 토큰으로 데이터를 변경하는 요청도 하고, superadmin 의 토큰은 superadmin 의 전체 권한을 가짐 |
| 개수 | | 사용자별 토큰 개수 제한 |
| 종류 | `personal`. `kind` column 이 `cli` 값을 받을 수 있음 | CLI 토큰 발급 |
| 사용 기록 | `last_used_at` 을 기록하는 간격은 서버 설정(기본 1분) | |
| 이름 | 사용자 안에서 취소하지 않은 토큰끼리 유일. 만료된 토큰도 취소하기 전에는 이름을 차지함 | |

운영 DB 의 migration 은 `manager migrate up` 으로 적용합니다. 동시에 실행한 명령은 DB 의 advisory lock 으로 차례대로 적용하고, 대기는 `--lock-wait`(기본 30분)까지이며 그때까지 lock 을 얻지 못하면 실패합니다. 일부 migration 은 Manager 와 Worker 를 멈춘 상태에서 적용해야 하며 `migrations/docs/upgrade.md` 를 따릅니다.

## 참고

- [BEP-1084](BEP-1084-v2-architecture.ko.md): v2 구성, 자격 증명의 범위
- [BEP-1086 인증 틀](BEP-1086/auth.ko.md): 권한 판정, 파일 토큰의 claim
- [BEP-1089 등록](BEP-1089/registration.ko.md): 컴포넌트 토큰
- [BEP-1092](BEP-1092-v2-app-access.ko.md): 앱 접근의 로그인 확인과 접근 토큰
- [BEP-1094](BEP-1094-v2-database-reads.ko.md): 인증과 권한 판정의 읽기 위치
- [NIST IR 8547](https://doi.org/10.6028/NIST.IR.8547): 전환 일정
- [RFC 9964](https://www.rfc-editor.org/rfc/rfc9964.html): JOSE 의 ML-DSA
- MCP Authorization 명세 2026-07-28
