# v2 로그인 방식

## 목표

v2 가 설치마다 여러 로그인 방식을 켜고, 사용자가 고른 방식으로 로그인해 로그인 세션을 받습니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 로그인 방식 인스턴스 | 로그인 API 가 없음(`internal/api/rest`) | 같은 종류의 IdP 를 둘 켜고 둘 다 로그인됨 | BAI-2487 |
| 로그인 방식 plugin 계약 | 인증 종류의 등록표가 없음(`internal/domain/entityext`) | 계약 테스트를 통과한 plugin 이 등록되고 로그인됨 | BAI-2487 |
| 단계형 로그인 응답 | 로그인 응답 schema 가 없음(`api/openapi`) | 2단계, 추가 입력, 연결이 같은 응답 형식으로 이어짐 | BAI-2487 |
| 외부 신원 연결 | 외부 신원 table 이 없음(`migrations/0001_initial_schema.sql`) | 이메일이 변경되어도 같은 사용자로 로그인됨 | BAI-2487 |
| 로그인 때 사용자 생성 | 사용자 생성이 관리자 API 뿐(`internal/api/rest/users`) | 허용한 인스턴스에서만 첫 로그인이 사용자를 생성 | BAI-2487 |
| 외부 비활성화 반영 | 외부 상태 재확인이 없음(`internal/domain/loginsession`) | `Refresher` 가 있는 방식에서 IdP 가 차단한 사용자의 세션과 토큰이 재확인 주기 안에 취소됨 | BAI-2487 |
| 로그인 방식 목록 | 로그인 방식 목록 API 가 없음(`api/openapi`) | WebUI 가 서버 목록으로 로그인 화면을 구성 | BAI-2487 |

## 목표가 아닌 것

- SAML 구현: 계약은 POST callback 을 받고, 구현은 후속입니다.
- 헤더, mTLS, Kerberos 로그인: request 방식의 계약 이름만 두고 구현은 후속입니다.
- WebAuthn, 이메일 OTP: core 2단계의 후속 확장입니다.
- SCIM 프로비저닝: 고객 요구가 있을 때 별도 API 로 다룹니다.
- 별도 프로세스 plugin: 고객 방식은 webhook 종류로 붙입니다(BEP-1088).
- 로그인 세션, 토큰, CLI 토큰의 수명과 형식: BEP-1093 을 따릅니다.
- 자가 가입: 이 BEP 에서 다루지 않고, 생성은 같은 사용자 생성 경로를 사용합니다.

## 설계

### 경계와 plugin 계약

![core 와 plugin 의 경계](BEP-1101/boundary.ko.svg)

core 는 사용자 조회, 연결, 생성, 2단계, 세션, 실패 제한, 이력을 맡고, plugin 은 외부와 주고받는 값의 형식과 검증만 맡습니다. plugin 은 DB 에 접근하지 않고 core 가 준 네트워크 연결(HTTP client, TCP 와 TLS dialer), 난수원, 시계, logger 만 사용합니다. 종류는 entity extension(BEP-1096)으로 등록하고 설치는 `auth_providers` 인스턴스 row 로 켜며, 종류와 인스턴스가 모두 켜진 경우만 로그인 목록에 보이고 core 가 읽는 정책은 이 row 의 공통 column 입니다.

| 계약 | 의미 |
|---|---|
| `Provider` | 종류 하나. `Descriptor`(BEP-1096 의 `settings`, `secret` 모양과 제공하는 claim 이름. 생성 템플릿과 소속 동기화가 참조), `Configure` |
| `CredentialMethod` | credential 방식: 입력한 자격 증명을 확인. `Authenticate`, 추가 입력은 `Continue` |
| `RedirectMethod` | redirect 방식: IdP 로 보낸 후 callback 으로 받음. `Begin`, `HandleCallback`(GET, POST) |
| `RequestMethod` | request 방식: 요청 자체에서 신원을 읽음. `Identify`, 구현은 후속 |
| 선택 계약 | `Refresher`(재확인), `Logouter`(IdP 로그아웃 주소), `BackchannelLogouter` |
| `Assertion` | issuer, 변경되지 않는 subject, profile, 원본 claim, ACR, 외부 세션 참조 |
| 오류 | 자격 증명 틀림, 외부 거부, 외부 불통, 추가 입력 필요, 취소됨 |

| 종류 | 방식과 subject |
|---|---|
| password | core 내장 credential 방식. user id |
| ldap | credential 방식, `Refresher`. `objectGUID`, `entryUUID`. issuer `ldap`, 설정 `email_verified`(기본 거짓) |
| webhook | credential 방식. 고객 서버가 준 불변 id, 실패 시 항상 거부(`failure_policy` 무시). `https`, timestamp 포함 서명, 응답 서명 없음(열린 항목), 설정 `email_verified`(기본 거짓) |
| oidc | redirect 방식, 선택 계약 셋. issuer 와 `sub` |
| oauth2 | redirect 방식. provider 의 불변 사용자 id |

기각한 대안: main 처럼 hook 을 이름 순서로 호출해 방식을 추측. 여러 방식을 함께 켤 수 없습니다.

### 로그인 흐름

![로그인 단계](BEP-1101/flow.ko.svg)

모든 로그인 요청은 같은 `LoginStep` 응답을 받고, `status` 가 다음 단계를 정합니다. 로그인을 시작할 때 로그인 시작 쿠키(HttpOnly, 기본 10분)를 발급하고, 단계가 남은 동안에는 challenge 만 발급하고 세션 쿠키는 발급하지 않습니다. redirect 방식의 callback 은 브라우저 이동이므로, 단계가 남으면 로그인 후 이동 주소로 보내고 WebUI 가 `login/state` 로 `LoginStep` 을 받습니다.

| API | 의미 |
|---|---|
| `POST /v2/auth/login-options` | 켜진 방식 목록, 로그인 전. 관리 조회는 `/v2/auth-providers/search` |
| `POST /v2/auth/discover` | 이메일 도메인으로 인스턴스 slug 판별. 사용자 존재와 무관한 응답 |
| `POST /v2/auth/login` | credential 방식. 요청에 인스턴스 slug 를 담고, slug 가 검증과 실패 횟수의 인스턴스를 정함 |
| `POST /v2/auth/login/continue` | challenge 와 단계 입력(추가 입력, TOTP, 비밀번호 변경, 연결 확인, 끊을 세션) |
| `POST /v2/auth/login/state` | 로그인 시작 쿠키에 묶인 지금의 `LoginStep` |
| `POST /v2/auth/redirect/{slug}/start`, `GET, POST .../callback` | redirect 방식. IdP 에는 인스턴스별 callback 을 등록 |
| `POST /v2/auth/logout`, `.../redirect/{slug}/backchannel-logout` | 세션 취소. 응답에 IdP 로그아웃 주소 |

| 항목 | 규칙 |
|---|---|
| 완료 status | `authenticated`: 세션 쿠키 발급, 외부 세션 참조를 세션에 저장 |
| 단계 status | `second_factor_*`, `input_required`, `password_change_required`, `link_required`, `session_limit` |
| challenge | 기본 5분(`Options`), 1회용, 시작한 브라우저의 로그인 시작 쿠키와 함께 온 요청만 받음 |
| callback | 출처 확인에서 제외하고 state 와 로그인 시작 쿠키로 확인. 로그인 후 이동 주소는 WebUI 와 같은 출처만 |
| 비밀번호 변경 | password 방식 로그인에서 `users.need_password_change` 가 참이면 `password_change_required` |
| 2단계 | 인스턴스 설정이나 사용자의 TOTP 등록이면 요구. IdP ACR 이 인스턴스 허용 목록에 있으면 둘 다 생략. 본인이 `POST /v2/auth/totp/enroll`, `activate`, `disable` 로 key 를 등록, 활성화, 해제. enroll 은 현재 비밀번호(있는 사용자는 필수, 없는 사용자는 거부), activate 와 disable 은 코드를 받음. 비밀번호나 코드가 틀리면 400, 상태가 맞지 않으면 409, 차단된 사용자는 429 |
| 실패 | problem 형식. 틀림과 없는 사용자는 같은 401, 거부 403, 차단 429, 외부 불통 502 |

### 외부 신원과 사용자 생성

![첫 로그인의 사용자 결정](BEP-1101/provisioning.ko.svg)

외부 신원은 `user_identities(인스턴스, issuer, subject)` 로 사용자에 연결하고 이메일로 조회하지 않습니다. 연결이 없으면 인스턴스 정책을 따르고, 생성은 관리자 생성과 같은 경로로 사용자, 연결, 소속, 감사 기록을 한 트랜잭션에서 생성합니다. 동시 첫 로그인은 유일 키로 하나만 생성되고, 진 요청은 다시 조회해 같은 사용자로 로그인합니다.

| 정책 | 의미 |
|---|---|
| `deny`(기본) | 거부 |
| `reauth_link` | issuer 와 외부 계정 이름을 보이고, 기존 계정 로그인과 2단계를 마친 후 연결 |
| `trusted_email_link` | 이메일 신뢰 설정, `email_verified` 참, 도메인 목록 일치일 때 연결. `ldap`, `webhook` assertion 의 `email_verified` 는 인스턴스 설정 `email_verified`(기본 거짓)가 켜진 경우만 참. 끈 인스턴스가 새로 생성한 사용자는 이메일로 받은 공유의 수락과 거부 불가 |
| `create` | 템플릿 domain, resource policy 로 생성 |

| 규칙 | 의미 |
|---|---|
| 연결 제외와 소유 확인 | superadmin, 같은 인스턴스의 외부 신원이 이미 연결된 사용자. `trusted_email_link` 는 계정 row 를 잠근 후 이메일과 소유 확인 값을 다시 읽어 판정. 소유 확인 안 됨이고 외부 신원(인스턴스 무관)이 있으면 아무것도 변경하지 않고 `deny` 와 같은 401, 이유는 서버 로그. 외부 신원이 없으면 같은 트랜잭션에서 연결하면서 비밀번호, TOTP 등록, SSH 키를 삭제하고 로그인 세션, CLI 토큰, 개인 토큰, 앱 접근 토큰, 진행 중인 로그인을 취소한 후 확인됨으로 변경. 확인됨인 계정은 그대로 연결 |
| 승인 후 사용 | 인스턴스 선택 사항. 켜면 비활성으로 생성하고 승인 전 로그인 거부 |
| 충돌 | 연결 없는 assertion 의 username(IdP 가 보낸 값, 없으면 email 의 `@` 앞부분), email 이 기존 사용자와 같으면 생성하지 않고 `deny` 와 같은 401. 연결은 `reauth_link`, `trusted_email_link` 규칙만 따름 |
| 생성되는 사용자 | 역할은 user 이고 로그인은 다른 역할을 부여하지 않음(BEP-1102). `create` 로 생성한 사용자는 IdP 의 확인과 관계없이 로그인. IdP 가 보낸 `email_verified` 는 `users.email_ownership_verified` 에 따로 저장하고 이메일로 받은 공유의 수락과 거부가 요구(BEP-1062). 이후 로그인에서 IdP 가 계정의 이메일(대소문자 무시)을 확인했다고 보내면 참으로 변경하고 로그인은 되돌리지 않음. superadmin 이 생성했거나 이메일을 변경한 사용자는 참, 그 밖의 관리자가 생성했거나 이메일을 변경한 사용자는 거짓. 값은 superadmin 만 `createUser`, `updateUser` 의 `emailOwnershipVerified` 로 정하고(그 밖은 403) 대소문자만 변경한 이메일은 값을 유지. `User.emailOwnershipVerified` 로 조회 |
| 동기화 | 출처가 그 인스턴스인 project 소속만 추가하고 제거. 추가하는 project 는 사용자의 domain 에 있는 general 이고 ready 인 project |
| 재확인 | 주기(`Options`)마다 `Refresher`. 취소면 로그인 세션, CLI 토큰, 개인 토큰 취소. 외부 불통은 연속 3회(`Options`)일 때만. `Refresher` 가 없는 방식은 세션 수명까지 유지. 재확인용 refresh token 은 신원(`user_identities`)별로 BEP-1065 의 방식으로 암호화해 보관하고 로그인과 갱신 때 교체 |
| 실패 횟수 | 자격 증명 틀림은 (인스턴스, 입력 이름, client IP), 2단계 틀림은 (사용자, client IP)로 셈. password 인스턴스를 끈 동안 비밀번호 시도는 모두 내장 password id 로 셈 |

기각한 대안: plugin 이 사용자를 생성(main openid). 검증, 감사, 권한 상한이 방식마다 달라집니다.

기각한 대안: 이메일로 자동 연결(main openid). 확인되지 않은 이메일로 기존 계정을 가져갈 수 있습니다.

### WebUI 와 CLI

![클라이언트가 보는 값](BEP-1101/clients.ko.svg)

WebUI 는 방식 종류를 보지 않고 목록의 `form` 과 `LoginStep` 만 보고 화면을 고릅니다. 관리 화면의 설정 칸은 `Descriptor` 의 설정 schema 로 그립니다. CLI 는 BEP-1093 의 브라우저 승인과 device code 로 토큰을 받으므로 방식이 늘어도 변경되지 않습니다.

| 값 | WebUI 동작 |
|---|---|
| `form: credential` | 입력 폼. 입력 칸의 label 은 인스턴스 설정 |
| `form: redirect` | `redirect_url` 로 이동하거나 `post_form` 을 자동 제출 |
| `LoginStep.status` | 단계 화면. 방식과 무관 |
| 관리 | 방식 추가, 순서, 켜고 끄기, 연결 시험, IdP 에 등록할 주소 |
| 본인 설정 | 연결한 로그인 방식, TOTP, 로그인 세션 |
| superadmin 비밀번호 | password 인스턴스를 끄면 WebUI `/login/admin` 의 폼이 내장 password slug 로 보내고 superadmin 만 받음 |

## 영향

- WebUI: v2 서버에 붙을 때 `singleSignOnVendors`, `ssoRealmName`, access key 로그인을 제거합니다.
- main openid 사용자: 사용자별 첫 로그인 한 번, `email_verified` 참이고 연결 제외가 아닐 때 연결합니다.
- 배포: WebUI 와 API 는 같은 사이트에 둡니다. POST callback 의 시작 쿠키는 SameSite=None 입니다.
- DB: 인증 table 3개(`auth_providers` 등)를 추가하고 이력, 실패, 소속 column 을 변경합니다.
- BEP-1093: 출처 확인, 쿠키 SameSite, 강제 로그인, 외부 비활성화, 실패 key, SSO 형식 위치를 변경합니다.
- BEP-1083, 1084, 1085, 1086: SAML, TOTP 범위, SSO 와 TOTP 의 위치를 변경합니다.
- BEP-1088 은 계약 위치와 로그인 webhook 실패 정책을, BEP-1096 은 인증 hook row 를 변경합니다.

## 구현 순서

1. 비밀번호 로그인: plugin 계약, `LoginStep`, 쿠키로 비밀번호 로그인이 세션을 받음
2. 2단계: TOTP 등록과 입력이 모든 방식 뒤에서 동작
3. 방식 관리: 관리자가 인스턴스를 추가하면 로그인 목록에 보임
4. OIDC, OAuth2: 같은 종류 IdP 둘로 로그인하고 첫 로그인이 정책대로 연결, 생성
5. LDAP, webhook: credential plugin 으로 로그인하고 추가 입력이 이어짐
6. 외부 비활성화: 재확인으로 차단된 사용자의 세션과 토큰이 취소됨
7. WebUI: 로그인, 본인 설정, 관리 화면이 서버 목록과 `LoginStep` 으로 동작

## 참고

- [BEP-1093 v2 자격 증명](BEP-1093-v2-credentials.ko.md): 로그인 세션, 토큰, 실패 제한
- [BEP-1096 v2 entity extension](BEP-1096-v2-pluggable-implementations.ko.md)
- [BEP-1088 v2 확장점](BEP-1088-v2-extension-points.ko.md): webhook 호출
- [BEP-1086 v2 API](BEP-1086-v2-api.ko.md): 경로 규칙, 인증 방식 표
- [BEP-1065 secret 암호화](BEP-1065-encrypted-secret-key-storage.ko.md)
