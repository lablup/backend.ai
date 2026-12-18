<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: 개인 bearer 토큰, 쿠키 로그인 세션, 권한 판정, SSO 와 TOTP 의 위치, 파일 토큰 서명
depends-on: [operations.ko.md]
-->

# BEP-1086: 인증 틀

## 설계

### 자격 증명과 로그인 세션

![자격 증명과 로그인 세션](credentials.ko.svg)

자격 증명은 개인 bearer 토큰과 로그인 세션 두 가지이고, 인증 미들웨어가 사용자를 정해 요청 맥락에 `current_user()` 로 둡니다. 토큰은 DB 에 hash 만 두고 id 로 찾아 비교하며 형식, 범위, 만료는 BEP-1093 을 따릅니다. 로그인 세션은 Manager DB 에 두고 HttpOnly 쿠키로만 보냅니다(BEP-1084).

| 항목 | 규칙 |
|---|---|
| 개인 bearer 토큰 | CLI, SDK, 자동화의 자격 증명 |
| 로그인 세션 | WebUI 의 자격 증명. `X-BackendAI-SessionID` 헤더 없음 |
| 받지 않음 | keypair HMAC 서명 |
| 로그인 이력 | `login-sessions`, `login-history` 가 이력, 취소, 차단 해제를 제공 |

### 권한 판정

![동작 모양별 gate](gates.ko.svg)

권한은 동작 모양마다 gate 가 판정하고, 판정은 RBAC 그래프를 따라가는 SQL 한 질의로 권한 비트를 합칩니다. 거부도 감사 기록에 남습니다. 모양별 판정 대상은 아래 표를 따릅니다.

| 모양 | 판정 |
|---|---|
| single entity | 엔티티 id 의 권한 |
| bulk | 엔티티마다. partial 은 거부한 항목을 결과에 담음 |
| scope | search 와 create. 지명한 scope 마다, 하나라도 거부면 요청 전체 거부 |
| relation | 양 끝 scope 모두. link 는 CREATE, unlink, enable, disable 은 SOFT_DELETE, 값 변경은 UPDATE |
| global | `global` singleton 의 권한 비트 |
| public | 인증한 모든 사용자. 읽기에만 사용 |
| superadmin, MONITOR | superadmin 은 모든 모양을 통과. MONITOR 는 모든 모양에서 READ 동작만 superadmin 과 같이 통과 |

### 로그인 방식을 붙이는 위치

![로그인 방식과 session 발급](login-frame.ko.svg)

로그인 세션, SSO, TOTP 는 webserver 대신 Manager api 가 맡습니다. OIDC 는 api 에 내장하고 SAML 은 redirect 방식 계약으로 POST callback 을 받고 구현은 후속(BEP-1101)이며 TOTP 는 모든 로그인 방식 뒤에 적용합니다. 이 BEP 는 세션 발급과 취소, 사용자 맥락 설정, 방식을 붙이는 위치까지 정하고 방식별 요청과 응답 형식은 BEP-1101 에서 정합니다.

| 방식 | 처리 |
|---|---|
| 방식 + TOTP | 방식을 확인한 뒤 TOTP 를 확인하고 세션 발급. 인스턴스 설정이나 사용자 등록이 있을 때만 요구하고 ACR 허용 목록이면 생략 |
| OIDC | api 내장 callback 이 끝나면 같은 세션 발급 |
| SAML | redirect 방식 계약. POST callback 을 받으면 같은 세션 발급. 구현은 후속 |
| 세션 발급 | 쿠키 설정, 로그인 이력 기록, 차단 검사 |
| 세션 취소 | `login-sessions` 의 revoke(본인, admin) |
| 인증 plugin | 붙이는 방식은 BEP-1088 |

### 파일 토큰 서명

![파일 토큰의 서명과 검증](file-token.ko.svg)

Storage Proxy 는 DB 가 없어 개인 토큰과 세션을 검증하지 못하므로, api 가 gate 로 vfolder 권한을 판정하고 파일 토큰에 Storage Proxy 의 대칭 키로 서명합니다(BEP-1093). client 는 토큰을 Storage Proxy 의 파일 요청(목록, mkdir, rename, 업로드, 다운로드)에 붙이고 Storage Proxy 는 자신의 키로 검증합니다. api 는 Storage Proxy 를 동기 호출하지 않으며 vfolder 생성, 삭제, clone, quota 는 의도를 기록해 worker 가 호출합니다.

| 항목 | 규칙 |
|---|---|
| claim | vfolder id, volume, 허용 op 목록, 경로 prefix, 읽기 전용 여부, user id, aud, exp, kid |
| 서명 | Storage Proxy 별 키의 HMAC-SHA256. `kid` 로 키를 교체 |
| 키 | Storage Proxy 가 컴포넌트 토큰으로 인증한 연결에서 자신의 키를 받음 |
| TTL | op 별로 발급. 읽기 계열은 몇 분, 삭제 같은 파괴 op 는 더 짧게 |
| 해지 | 만료 전 해지는 없음. TTL 로 제한 |
| 서버가 읽는 파일 | 사용자에게 보여 주는 파일은 client 가 직접, reconcile 에 필요한 파일은 worker 가 읽음 |
