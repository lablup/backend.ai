# v2 App Access

## 목표

사용자가 App Proxy 없이 ingress 로 세션과 deployment 의 앱에 접근하고, 공개 여부, 주소, 접근 토큰을 대상과 ingress group 을 연결한 ingress frontend 로 정합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| ingress 와 사용 허용 | 아직 없음(`migrations/`) | 허용된 ingress group 으로만 세션과 deployment 의 ingress frontend 를 생성 | (이슈 미정) |
| 앱 접근 | 아직 없음. HTTPRoute 를 쓰는 구현이 없음(`internal/worker/app/`) | Kubernetes 와 bare-metal 에서 앱 요청이 ingress 를 거쳐 앱 포트에 도달 | BAI-3186 |
| 로그인으로 접근 | 아직 없음. ext_authz 를 받는 경로가 없음(`internal/api/`) | 로그인한 사용자가 앱 주소를 열면 토큰 없이 접속하고, 로그아웃과 권한 해지가 다음 요청부터 적용 | BAI-3185 |
| 접근 토큰 | 아직 없음. 토큰이 deployment 에만 있음(`migrations/`) | 세션과 deployment 의 ingress frontend 가 토큰을 가지고, 기존 배포 토큰과 main 의 JWT 로 계속 접근 | (이슈 미정) |
| 접근 정보 조회 | 아직 없음. 주소의 반영 상태를 기록하지 않음(`migrations/`) | 세션과 deployment 에서 주소, 공개 여부, 망, 반영 상태와 실패 이유를 조회 | (이슈 미정) |
| 포트 지정과 CLI 터널 | 아직 없음. TCP listener 와 HTTP CONNECT 터널이 없음(`internal/`) | 지정한 포트의 주소로 앱에 접속하고 CLI 터널로 SSH, VNC, RDP 에 접속 | BAI-1730 |
| 마지막 접근 기록 | 아직 없음. 접근 기록을 읽는 코드가 없음(`internal/`) | 앱 접근이 세션의 마지막 접근 시각에 반영 | BAI-1730 |

## 목표가 아닌 것

- 인증 틀과 로그인 세션, WebUI 와 api 의 도메인 조건: BEP-1086, BEP-1093 에서 다룹니다.
- agent gateway 의 연결과 내장 앱의 기동: BEP-1089, BEP-1090 에서 다룹니다.
- egress 정책, 커널 사이의 network, DNS 레코드와 TLS 인증서의 발급: 이 BEP 밖입니다.
- 요청 수, 오류율, 지연의 수집과 화면: 후속으로 다루고 수집 경로는 BEP-1097 을 따릅니다.
- superadmin 이 수정하는 전역 값의 기능, WebUI 채팅의 연결 정보 저장: 별도 Epic 입니다.
- 브라우저 터널, CLI 터널의 인증, group 도메인 밖의 사용자 소유 도메인: 후속으로 다룹니다.
- 열린 연결의 강제 종료, Envoy 설정의 ACK 확인, 접근 기록의 수집 주기: 후속으로 다룹니다.

## 설계

### ingress, ingress group, frontend, backend

![ingress 모델과 기록](BEP-1092/ingress-model.ko.svg)

![ingress 의 데이터 구조](BEP-1092/schema.ko.svg)

| 이름(table) | 역할 | 주요 칸과 규칙 |
|---|---|---|
| ingress group(`ingress_groups`) | 같은 용도의 ingress 묶음. entity | 이름, 용도(`public`, `authenticated`, 변경 불가), 망(`external`, `internal`), 와일드카드 도메인(group 마다 다름), 지정할 수 있는 포트 pool(포트마다 HTTPS 나 TCP), IP 허용 목록, 용도별 기본 group |
| ingress(`ingresses`) | 외부의 앱 요청이 클러스터로 들어오는 지점. entity | group, 클러스터, 종류(구현 선택), 설정. (group, 클러스터) 고유 |
| 사용 허용(`entity_ingress_group_relations`) | 도메인이나 프로젝트가 group 을 사용할 수 있음 | group, `entity_type`(`domain`, `project`), `entity_id`. 셋이 PK 이고 뒤의 둘은 `virtual_entities` 의 복합 FK. 새 도메인, 프로젝트는 기본 인증 group 만 자동 연결하고 기본 공개 group 은 관리자가 연결. 연결을 해제해도 기존 ingress frontend 는 유지하고 관리자가 조회해 해제 |
| ingress backend(`ingress_backends`) | 요청을 받을 쪽. 세션의 앱 하나나 deployment 의 포트 하나이고 주소를 모름. 세션, deployment 의 field | `entity_type`(`session`, `deployment`)과 `entity_id`(`virtual_entities` 의 복합 FK), 세션은 앱 이름, deployment 는 `port`(비우면 revision 의 첫 항목). 대상마다 앱 이름이나 포트가 고유 |
| ingress frontend(`ingress_frontends`) | 사용자가 접근할 주소 하나. backend 하나를 ingress group 하나로 공개. 권한은 backend 의 대상을 따름 | backend, group, 이름 `subdomain`, 포트 `port`, 주소 `url`, 상태(반영 대기, 반영됨, 실패, 해제 대기)와 실패 이유, `changed_at`. (group, 이름), 443 을 뺀 (group, 포트), (backend, group) 이 고유 |
| 접근 토큰(`ingress_access_tokens`) | 프로그램이 frontend 에 접근할 때 쓰는 토큰 | frontend, hash, 만료, 발급한 사용자나 deployment group |
| 로그인 접근(`ingress_access_logins`) | 브라우저가 로그인으로 frontend 에 접근할 때 쓰는 값 | frontend, 로그인 세션, 코드와 state 와 앱 쿠키의 hash |

| 항목 | Kubernetes | bare-metal |
|---|---|---|
| ingress 의 실체 | 설치가 준비한 Gateway(Envoy Gateway). ingress 마다 다른 Gateway | 사이트 Envoy 하나(BEP-1089). ingress 마다 다른 listener |
| 기록 | worker 의 실행 환경이 `clients/kubernetes`(지금 `internal/runtime/kubernetes`)로 클러스터에 HTTPRoute 를 직접 기록 | agent gateway 가 설정 파일(LDS, CDS)을 교체 |
| 기록 단위 | ingress frontend 하나에 HTTPRoute 하나(TCP 앱은 TCPRoute). parentRefs 는 자원 그룹의 클러스터에 있는 그 group 의 ingress | ingress frontend 하나에 route 설정 하나 |
| 다시 기록하는 때 | ingress frontend, replica, 비율, group 도메인의 설정과 변경, ingress 의 등록과 삭제. 해제와 대상 종료에는 삭제 | 같음 |
| 도메인이 빈 group | HTTPRoute 를 쓰지 않고 주소는 null | route 설정을 쓰지 않고 주소는 null |
| 해제 순서 | HTTPRoute 를 모두 삭제한 뒤 ext_authz 설정을 삭제. ingress frontend 가 남은 ingress, group 의 삭제는 거부. 삭제할 때까지 해제 대기 | 같음 |
| deployment 의 비율 | HTTPRoute 의 backendRefs weight | 설정 파일의 cluster weight |

ingress 와 ingress group 은 관리자가 등록하고, ingress frontend 의 생성에는 대상의 UPDATE 권한과 대상의 도메인, 프로젝트 모두의 사용 허용이 필요하며 허용이 없는 group 을 지정한 요청은 거부합니다. 클러스터는 대상의 자원 그룹이 정하고, 그 클러스터에 group 의 ingress 가 없으면 ingress frontend 는 실패 상태이고 주소는 비어 있습니다. 구조 가이드에서 자원의 ingress, ingress group 과 그 사용 허용을 이 모양으로 정하고, 작업의 route 는 ingress frontend 와 backend 로 변경하며, 세션과 deployment 의 차이는 deployment 의 요청이 여러 replica 로 분산되는 점입니다.

기각한 대안: frontend 를 자원 그룹에 직접 연결하면 같은 클러스터에서 공개와 인증을 나눠 허용할 수 없습니다. frontend 에 대상을 직접 두면 한 포트를 여러 group 으로 공개할 때 대상과 포트를 거듭 저장합니다.

### 인증과 권한

![로그인한 사용자가 앱을 여는 흐름](BEP-1092/app-login.ko.svg)

![group 용도별 인가](BEP-1092/auth.ko.svg)

| 요청(위에서부터 적용) | 판정 |
|---|---|
| 공개 용도 group 의 주소 | ext_authz 없이 통과. 토큰을 붙여도 확인하지 않음 |
| 인증 group, CORS preflight(`Origin`, `Access-Control-Request-Method` 가 있는 `OPTIONS`) | WebUI 출처의 preflight 는 ingress 가 응답하고 그 밖의 preflight 는 인증 없이 통과 |
| 인증 group, `/.backendai/callback?code=<코드>&state=<state>` | 코드와 state 쿠키를 확인하고, 앱 쿠키를 생성하면서 처음 요청한 경로로 redirect. 앱에 전달하지 않음 |
| 인증 group, `Authorization: Bearer <접근 토큰>` | 그 ingress frontend 의 만료되지 않은 토큰이면 허용. 본인용 토큰은 발급한 사용자의 USE 권한도 확인. 허용되지 않으면 아래의 쿠키로 판정 |
| 인증 group, 앱 쿠키 | 묶인 로그인 세션이 유효하고, 그 사용자가 대상의 USE 권한을 가지고, 같은 출처의 요청이면 허용. 로그인 세션의 사용으로 기록 |
| 인증 group, 페이지를 여는 `GET`(`Sec-Fetch-Mode: navigate`) | state 쿠키를 생성하면서 api 의 로그인 확인 주소로 redirect |
| 인증 group, 그 밖 | 401 로 거부. host 에 맞는 ingress frontend 가 없는 경우 포함 |

| 항목 | 규칙 |
|---|---|
| 로그인 확인 | api 가 로그인 쿠키와 대상의 USE 권한을 확인하고 코드를 발급해 앱 주소로 redirect. 로그인하지 않은 경우 로그인 화면을 거침. 권한이 없으면 403. 코드는 ingress frontend, 로그인 세션, state 에 묶이고 1회용, 1분 |
| state, 앱 쿠키 | 이름에 `__Host-` 접두어, `HttpOnly`, `Secure`, `SameSite=Lax`, 그 host 에만. 앱 쿠키는 임의의 값이고 그 ingress frontend 와 로그인 세션에 묶이며, 로그인 세션이 유효한 동안만 허용하고 따로 갱신하지 않음 |
| 저장 | 코드, state, 앱 쿠키의 hash 를 `ingress_access_logins`(ingress frontend, 로그인 세션)에 서로 다른 칸으로 저장하고, 코드의 만료는 코드에만 적용. 코드를 앱 쿠키로 받지 않음. 코드는 사용하면 삭제 |
| 같은 출처의 확인 | 앱 쿠키를 쓰는 요청은 `Origin`, `Sec-Fetch-Site` 로 확인. WebSocket 도 같음. 다른 출처에서 페이지를 여는 `GET` 은 허용 |
| 앱에 전달하기 전 | 허용한 접근 토큰, state 쿠키, 앱 쿠키를 제거. 앱의 쿠키와 접근 토큰이 아닌 `Authorization` 은 유지 |
| ext_authz | 인증 group 의 ingress 전체에 적용한 뒤 HTTPRoute 를 씀. 호출 실패(연결 실패, 시간 초과, 5xx)는 거부. Envoy 는 컴포넌트 토큰(BEP-1086, BEP-1089, BEP-1099)과 `Authorization`, `Cookie`, `Origin`, `Sec-Fetch-*` 를 전달 |
| USE 권한 | 세션, deployment 의 앱을 사용하는 권한을 RBAC 에 추가. READ 는 조회, UPDATE 는 ingress frontend 와 토큰의 관리. monitor 는 갖지 않고, 프로젝트 관리자와 도메인 관리자의 기본 역할은 세션의 USE 를 갖지 않음 |

Manager api 는 요청의 host 로 ingress frontend 를 찾고 그 backend 의 대상으로 권한을 확인하며 DB 만으로 판정합니다. WebSocket 은 upgrade 요청에서 한 번 판정하므로 로그아웃과 권한 해지는 새 요청과 새 연결부터 적용됩니다. group 도메인은 WebUI 와 api 의 쿠키 범위 밖에 두고, WebUI 의 앱 열기도 앱 주소를 여는 것으로 시작합니다.

기각한 대안: WebUI 가 받은 1회용 토큰을 앱 주소로 전달. 로그인을 시작한 브라우저를 확인할 수 없고 앱 주소를 직접 열 수 없습니다.

### 주소, 접근 토큰, 이관

![주소와 토큰](BEP-1092/address.ko.svg)

| 항목 | 규칙 |
|---|---|
| 주소 | HTTP 앱은 `https://<이름>.<group 도메인>[:<포트>]`, TCP 앱은 `<이름>.<group 도메인>:<포트>`. 사용자가 이름과 포트를 지정할 수 있고, 지정하지 않은 이름은 ingress frontend 의 id 에서 `-` 를 뺀 32자, HTTP 의 포트는 443, TCP 의 포트는 pool 의 빈 포트. worker 가 기록한 뒤 `url` 에 저장 |
| 이름과 포트의 지정 | 이름은 DNS label 하나(소문자, 숫자, `-`, 63자 이하), 포트는 group 의 pool 안. 형식이 틀리거나 pool 밖이면 400. 이름이 같은 group 에서 사용 중이면 409. 사용 중인 포트는 입력의 `portEnforcement` 를 따라 `strict`(기본)면 409, `preferred` 면 pool 의 같은 protocol 의 빈 포트를 배정하고 빈 포트가 없으면 409. 실제 포트는 `port` 와 `url` 에 저장. 수정해도 ingress frontend 와 토큰을 유지하고, 반영될 때까지 이전 주소가 열려 있음 |
| 생성 입력 | ingress group 과 선택 값인 이름, 포트의 목록. deployment 는 backend 의 포트마다, 세션은 앱마다 지정. 배포 프리셋과 deployment group component 는 여러 번 쓰이므로 group 만 지정. 지정하지 않으면 기본 인증 group(deployment 는 첫 포트), 빈 목록이면 주소 없음. 세션의 ingress frontend 는 앱을 처음 시작할 때 생성 |
| `openToPublic`, `deployments.url` | 조회 전용, 사용 중단. `openToPublic` 은 `public` 용도 group 의 ingress frontend 가 해제 대기를 포함해 하나라도 있으면 true. `url` 은 첫 포트의 주소이고 인증 group, 기본 group 순으로 선택하며 주소가 없으면 null |
| 포트 | deployment 는 공개할 포트마다 ingress frontend 를 생성. 활성 revision 에 없는 포트는 400, ingress frontend 의 포트가 없는 revision 의 활성화는 409. 포트 없는 revision 은 BEP-1104 그대로 |
| group 의 교체 | 같은 backend 에 새 ingress frontend 를 생성해 토큰을 옮기고 이전 ingress frontend 는 해제 대기. 공개 group 에서는 토큰을 유지하고 확인하지 않음. group 을 추가한 ingress frontend 에는 토큰을 따로 발급 |
| 접근 토큰(`ingress_access_tokens`) | ingress frontend 의 field. `<row id>.<비밀 부분>`, DB 에는 SHA-256 hash, 만료, 발급한 deployment group. 발급은 대상의 UPDATE, purge 는 HARD_DELETE. 만료는 필수이고 기본 90일, 최대는 superadmin 의 전역 값(그 기능이 생기기 전까지 365일). deployment group 이 발급한 토큰은 만료 없음. 대상의 USE 로는 사용자를 기록한 본인용 토큰을 발급하고 WebUI 의 채팅이 사용 |

| 이관 대상 | 규칙 |
|---|---|
| 기본 group 과 사용 허용 | 공개와 인증 group 을 하나씩 생성하고 기존 도메인과 프로젝트를 연결. 도메인은 비워 두고 관리자가 설정 |
| 종료되지 않은 deployment | 포트가 있거나 이관 전 revision 이면 `route_port` 의 backend 와 ingress frontend 를 생성. `open_to_public` 이 true 면 기본 공개 group, 아니면 기본 인증 group |
| v2 의 배포 토큰(`deployment_access_tokens`) | id, hash, 만료, 발급한 group 을 유지해 옮김. deployment group 이 발급하지 않은 만료 없는 토큰은 최대 일수를 넣음 |
| main 의 JWT(`endpoint_tokens`) | `0051` 이 table 을 삭제하기 전에 토큰 전체의 SHA-256 과 `exp` 를 옮김. hash 로만 찾고 서명과 claim 은 확인하지 않으며 없으면 거부. `Bearer` 대신 `BackendAI` 를 쓴 헤더도 받음. 새 JWT 는 발급하지 않음 |
| 옮기지 않는 토큰 | 만료된 토큰, ingress frontend 가 없는 deployment 의 토큰, `jwt_secret` 이 예제 값인 설치의 JWT. 개수를 알림 |
| `deployments` 의 칼럼, 프리셋과 component 의 `openToPublic` | `route_port` 는 backend 로, `route_changed_at` 은 frontend 로 옮기고 `open_to_public`, `url` 은 삭제. 프리셋과 component 의 값은 기본 공개 group 이나 기본 인증 group 으로 변환 |
| USE 권한 | UPDATE 를 가진 역할과 공유에 추가. 프로젝트 관리자와 도메인 관리자의 세션 권한은 제외 |

group 의 도메인은 와일드카드 DNS 로 ingress 를 참조하고, ingress 가 여러 클러스터에 있는 group 은 설치가 hostname 마다 DNS 레코드를 생성합니다(external-dns 등). deployment group 이 넣는 `BACKENDAI_COMPONENT_<이름>_URL` 과 `_TOKEN`(BEP-1104)은 의존 대상의 첫 포트의 주소와 접근 토큰이고 인증 group 이 먼저입니다. 주소가 없으면 의존하는 component 를 생성하지 않고 기다리며, 대기 시간을 넘으면 BEP-1104 의 실패 규칙을 따릅니다.

기각한 대안: 이름 없이 포트만으로 HTTP 앱을 구분하면 쿠키가 포트를 구분하지 않아 같은 host 의 다른 앱에 전달됩니다. 경로(`<도메인>/<이름>/`)나 헤더로 ingress frontend 를 구분하면 경로는 절대 경로를 쓰는 앱이 깨지고, 헤더는 브라우저와 bare-metal 에서 맞추기 어렵습니다.

### 조회, 포트 모드, CLI 터널, 마지막 접근

![포트 모드, CLI 터널, 마지막 접근](BEP-1092/port-tunnel.ko.svg)

| ingress frontend 에서 조회하는 값 | 의미 |
|---|---|
| 주소와 포트, 앱 이름 | 요청을 보낼 주소와 그 주소가 연결된 대상의 포트 |
| ingress group 의 이름, 용도, 망 | 토큰이나 로그인이 필요한지와 접근할 수 있는 망 |
| 상태 | 반영 대기, 반영됨, 실패, 해제 대기. 해제 대기의 주소는 아직 열려 있음 |
| 실패 이유 | 클러스터에 group 의 ingress 가 없음, group 의 도메인이 없음, Gateway 가 HTTPRoute 를 거부함 |

| 접근 | 경로와 규칙 |
|---|---|
| 포트를 지정한 HTTP 앱 | pool 의 포트 → ingress 의 HTTPS listener → 커널 앱 포트. 이름이 있는 주소라 ext_authz 와 쿠키의 규칙이 443 과 같음 |
| 포트 모드(TCP 앱) | pool 의 포트 → ingress 의 TCP listener → 커널 앱 포트. ext_authz 대상이 아니며 IP 허용 목록과 앱 자체 인증으로 제한. IP 허용 목록이 없는 group 에는 생성을 거부 |
| pool 의 listener | Kubernetes 는 설치가 Gateway 에 준비(Gateway 하나에 64개까지)하고 worker 가 HTTPRoute, TCPRoute 를 연결. bare-metal 은 LDS 파일에 추가 |
| CLI 터널 | 로컬 포트 → HTTP CONNECT → ingress → 커널 앱 포트. SSH, VNC, RDP |
| 마지막 접근 | Envoy 접근 기록에서 생성. runner 의 연결 보고는 없음 |

ingress frontend 는 대상의 READ 권한으로 조회합니다. ext_authz 는 공개 group 에 없고 WebSocket 에서 연결 시작에만 호출되므로 마지막 접근의 입력은 접근 기록입니다. 코드 실행 API 를 유지하는 경우 호출 시각도 입력이 되며, 유지 여부는 BEP-1086 에서 정합니다.

## 영향

- 설치: group 별 Gateway, DNS, 인증서가 필요하고 기본 group 의 도메인을 정해야 주소가 생깁니다.
- 사용자: App Proxy 의 앱 주소는 바뀌고, 기존 배포 토큰과 JWT 는 새 주소에서 유지합니다.
- API: 공개 여부의 입력이 `openToPublic` 에서 ingress group 으로 바뀝니다.
- BEP-1104: 포트 하나의 선택, URL 유지, `openToPublic` 입력이 이 BEP 의 규칙으로 바뀝니다.
- 권한: RBAC 에 USE 가 추가되어 역할, 공유, 화면에 반영해야 합니다.
- 보안: 이관 전 DB 백업에는 JWT 원문이 있어 만료될 때까지 비밀값으로 관리합니다.
- 성능: 인증 group 의 요청마다 Manager api 가 토큰이나 권한을 확인합니다.

## 구현 순서

1. ingress 와 사용 허용(이슈 미정): 관리자가 등록하고 도메인, 프로젝트에 허용
2. ingress frontend, 접근 토큰, 이관(이슈 미정): 기존 토큰과 공개 설정이 ingress frontend 로 옮겨짐
3. USE 권한(이슈 미정): 설정 변경 없이 앱의 사용만 공유
4. ext_authz 와 로그인 확인(BAI-3185): 앱 요청을 토큰이나 로그인으로 판정
5. Kubernetes 의 기록(BAI-3186): worker 가 HTTPRoute 를 쓰고 삭제하며 상태를 기록
6. bare-metal 의 기록(이슈 미정): 사이트 Envoy 에 ingress frontend 를 반영
7. 포트 모드, CLI 터널, 마지막 접근(이슈 미정): SSH 접속과 접근 시각의 반영

## 참고

- v2 전체 아키텍처: BEP-1084
- v2 API 와 인증 틀, 로그인 세션: BEP-1086, BEP-1093
- gateway 계약과 Kernel Entrypoint: BEP-1089, BEP-1090
- Kubernetes runtime: BEP-1099
- 배포 계층과 v2 코드 구조: BEP-1104, BEP-1107
- [v2 구조 가이드](../docs/architecture/KNOWLEDGE.ko.md)
- Envoy ext_authz, xDS(filesystem), HTTP upgrade, access log 문서
