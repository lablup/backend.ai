# v2 App Access

## 목표

사용자가 App Proxy 없이 ingress 로 세션과 deployment 의 앱에 접근하고, 접근 방식을 ingress group 과 route 의 인가 규칙으로 정합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| ingress 와 사용 허용 | 아직 없음(`migrations/`) | 도메인과 프로젝트가 허용된 ingress group 에 route 를 등록 | (이슈 미정) |
| 앱 접근 | 아직 없음. route 를 쓰는 구현이 없음(`internal/worker/app/`) | Kubernetes 와 bare-metal 에서 앱 요청이 ingress 를 거쳐 앱 포트에 도달 | BAI-3186 |
| route 인가 | 아직 없음. ext_authz 를 받는 경로가 없음(`internal/api/`) | 인증 group 의 앱 요청을 route 의 규칙으로 허용, 거부 | BAI-3185 |
| route 접근 토큰 | 아직 없음. 토큰이 deployment 에만 있음(`migrations/`) | 세션과 배포의 route 가 토큰을 가지고 기존 배포 토큰으로 계속 접근 | (이슈 미정) |
| 포트 모드 | 아직 없음. TCP listener 설정이 없음(`internal/`) | 포트 pool 의 포트로 IP 허용 목록 안의 접근이 연결 | BAI-1730 |
| CLI 터널 | 아직 없음. HTTP CONNECT 터널이 없음(`internal/`) | CLI 가 SSH, VNC, RDP 를 CONNECT 로 중계 | BAI-1730 |
| 마지막 접근 기록 | 아직 없음. 접근 기록을 읽는 코드가 없음(`internal/`) | 앱 접근이 세션의 마지막 접근 시각에 반영 | BAI-1730 |

## 목표가 아닌 것

- 토큰, 쿠키 세션, 권한 판정, SSO, TOTP 의 인증 틀: BEP-1086 에서 다룹니다.
- agent gateway 의 연결과 사이트 Envoy 설정 파일 교체: BEP-1089 에서 다룹니다.
- 내장 앱(sshd, ttyd)의 기동: BEP-1090 에서 다룹니다.
- egress 정책과 커널 사이의 network: 이 BEP 밖에서 다룹니다.
- DNS 레코드와 TLS 인증서의 발급: 설치가 준비합니다.
- 브라우저 터널, Kubernetes 의 포트 모드 listener, CLI 터널의 인증: 후속으로 다룹니다.
- Envoy 설정의 ACK 확인, 접근 기록의 수집 주기: 후속으로 다룹니다.

## 설계

### ingress, ingress group, route

![ingress 모델과 route 기록](BEP-1092/route-plane.ko.svg)

| 이름(table) | 의미 | 주요 칸과 규칙 |
|---|---|---|
| ingress group(`ingress_groups`) | 같은 용도의 ingress 묶음. entity | 이름, 용도(`public`, `authenticated`, 변경 불가), 와일드카드 도메인(group 마다 다름), 용도별 기본 group. 외부망, 사내망은 넣는 ingress 로 구분 |
| ingress(`ingresses`) | 외부의 앱 요청이 클러스터로 들어오는 지점. entity | group, 클러스터, 종류(구현 선택), 설정. (group, 클러스터) 고유 |
| 사용 허용(`domain_ingress_group_relations`, `project_ingress_group_relations`) | 도메인, 프로젝트가 group 을 사용할 수 있음 | 연결 relation. 새 도메인, 프로젝트는 기본 인증 group 만 자동 연결하고 기본 공개 group 은 관리자가 연결. unlink 해도 기존 등록은 유지하고 관리자가 남은 등록을 조회해 해제 |
| route(`routes`) | ingress 에서 대상 하나의 포트 하나로 가는 경로. 세션, deployment 의 field | `session_id` 와 앱 이름, 또는 `deployment_id`. 세션의 앱마다 하나, 포트가 있는 deployment 마다 하나. `port`(비우면 revision 의 첫 항목), `changed_at` |
| route 등록(`route_registrations`) | route 를 group 에 공개. route 의 field | group, 주소 `url`, 상태(반영 대기, 반영됨, 해제 대기). (route, group) 고유 |

| 항목 | Kubernetes | bare-metal |
|---|---|---|
| ingress 의 실체 | 설치가 준비한 Gateway(Envoy Gateway). ingress 마다 다른 Gateway | 사이트 Envoy 하나(BEP-1089). ingress 마다 다른 listener |
| 기록 | worker 의 실행 환경이 `clients/kubernetes`(지금 `internal/runtime/kubernetes`)로 클러스터에 HTTPRoute 를 직접 기록 | agent gateway 가 설정 파일(LDS, CDS)을 교체 |
| 기록 단위 | route 등록 하나에 HTTPRoute 하나. parentRefs 는 자원 그룹의 클러스터에 있는 그 group 의 ingress | 등록 하나에 route 설정 하나 |
| 다시 기록하는 때 | 등록, replica, 비율, route 포트, group 도메인의 설정과 변경, ingress 의 등록과 삭제. 해제와 대상 종료에는 삭제 | 같음 |
| 도메인이 빈 group | HTTPRoute 를 쓰지 않고 주소는 null | route 설정을 쓰지 않고 주소는 null |
| 해제 순서 | route 를 모두 삭제한 뒤 ext_authz 설정을 삭제. 등록이 남은 ingress, group 의 삭제는 거부. 해제는 삭제할 때까지 해제 대기 | 같음 |
| deployment 의 비율 | HTTPRoute 의 backendRefs weight | 설정 파일의 cluster weight |

ingress 와 ingress group 은 관리자가 등록하고, route 등록에는 대상의 UPDATE 권한과 대상의 도메인, 프로젝트 모두의 사용 허용이 필요하며 허용이 없는 group 을 지정한 생성 요청은 거부합니다. route 의 클러스터는 대상의 자원 그룹이 정하므로 ingress 는 하나로 정해지며, 그 클러스터에 group 의 ingress 가 없으면 그 등록의 주소는 비어 있습니다. 구조 가이드의 예정인 ingress, ingress group, route 를 이 모양으로 정하고, ingress 와 클러스터의 연결은 `ingresses` 에 기록합니다.

기각한 대안: route 를 자원 그룹에 직접 연결. 같은 클러스터에서 공개와 인증을 나눠 허용할 수 없습니다.

### 인증

![group 용도별 인가](BEP-1092/auth.ko.svg)

| 요청 | 판정 |
|---|---|
| 공개 용도 group 의 주소 | ext_authz 없이 통과. 토큰을 붙여도 확인하지 않음 |
| 인증 group, 교환 경로 `/.backendai/setup?token=<교환 토큰>` | 교환 토큰을 확인하고 `Set-Cookie` 와 token 을 없앤 주소로의 redirect 로 응답. 앱에 전달하지 않음 |
| 인증 group, `Authorization: Bearer <접근 토큰>` | 그 route 의 만료되지 않은 토큰이면 허용 |
| 인증 group, 앱 도메인 쿠키 | 묶인 로그인 세션이 유효하고 그 사용자가 대상의 UPDATE 권한을 가지면 허용. 로그인 세션의 사용으로 기록하며, API 요청처럼 유휴 제한의 절반이 지난 경우에만 마지막 접근을 갱신 |
| 인증 group, CORS preflight(`Origin`, `Access-Control-Request-Method` 가 있는 `OPTIONS`) | preflight 는 인증 없이 통과. 그 밖의 `OPTIONS` 는 거부 |
| 인증 group, 그 밖 | 거부. host 에 맞는 route 가 없거나 그 group 에 등록되지 않은 경우 포함 |

| 항목 | 규칙 |
|---|---|
| ext_authz 의 적용 | 인증 group 의 ingress 전체. 적용을 확인한 뒤 그 ingress 에 route 를 씀 |
| ext_authz 호출 실패 | 연결 실패, 시간 초과, 5xx, 401 은 모두 거부. Kubernetes 와 bare-metal 이 같고 fail open 설정을 켜지 않음 |
| Envoy 의 ext_authz 호출 | 컴포넌트 토큰을 요청 헤더로 보냄(BEP-1086, BEP-1089). Kubernetes 는 worker 가 발급해 Secret, SecurityPolicy 에 쓰고 교체(BEP-1099) |
| 교환 토큰 | 로그인한 사용자의 요청에 api 가 발급. route 와 로그인 세션에 묶이고 1회용, 5분(main 의 setup 토큰) |
| 앱 도메인 쿠키 | 이름에 `__Host-` 접두어, `HttpOnly`, `Secure`, `SameSite=Lax`, 그 host 에만. 그 route 와 로그인 세션에 묶이고 만료는 로그인 세션을 따라 그 세션이 유효한 동안만 허용(로그아웃, 취소 뒤 거부) |
| 저장 | 교환 토큰과 쿠키 값의 hash 를 `route_login_tokens`(route, 로그인 세션, 만료)에 저장. 만료는 교환 토큰의 값이고 쿠키에는 적용하지 않음. 교환 토큰은 사용하면 삭제 |
| 접근 토큰 | `<row id>.<비밀 부분>`, DB 에는 hash, id 로 찾아 비교 |

Manager api 는 요청의 host 로 route 를 찾아 DB 만으로 판정하고, 세션과 deployment 를 나누지 않습니다. WebSocket 은 upgrade 요청의 헤더 단계에서 ext_authz 를 한 번 호출합니다. group 도메인은 WebUI 와 api 의 쿠키 범위 밖에 둡니다.

기각한 대안: 모든 route 에 ext_authz 를 걸고 route 의 공개 칸으로 판정. 도메인과 프로젝트별로 공개를 제한할 수 없고 공개 요청도 api 를 호출합니다.

### 주소, 접근 토큰, 이관

![주소와 토큰](BEP-1092/address.ko.svg)

| 항목 | 규칙 |
|---|---|
| 주소 | `https://<route 이름>.<group 도메인>`. 이름은 route id 에서 `-` 를 뺀 32자. 등록마다 하나이고 worker 가 route 를 쓴 뒤 `url` 에 기록 |
| `deployments.url` 필드 | 사용 중단. 기본 group 의 주소이고, 둘 다 등록하면 인증 group 의 주소. 둘 다 아니면 null |
| `openToPublic` | 사용 중단. 생성 입력, preset 기본값, deployment group component 의 값이 true 면 기본 공개 group, false 이거나 없으면 기본 인증 group 에 등록. 공개 group 의 사용 허용이 없으면 생성 거부. 수정은 두 기본 group 사이의 등록 교체. 조회는 `public` 용도 group 에 하나라도 등록되면 true |
| route 를 만드는 때 | deployment 는 포트가 있는 revision 으로 생성할 때(없으면 그런 revision 의 첫 활성화), 세션은 앱을 처음 시작할 때. group 을 지정하지 않으면 deployment 는 `openToPublic` 에 따른 기본 group, 세션은 기본 인증 group |
| 포트 없는 revision | BEP-1104 그대로. route 를 만들지 않고 포트 선택, 공개 요청은 400. route 가 있으면 그 revision 의 활성화는 409. 이관 전 revision 은 기존 포트를 유지 |
| 접근 토큰(`route_access_tokens`) | route 의 field. hash, 만료, 발급한 deployment group. 발급은 대상의 UPDATE, purge 는 지금처럼 대상의 HARD_DELETE. route 가 없는(포트 없는) deployment 의 발급은 409. `deployment_group_dependencies.access_token_id` 의 FK 가 참조 |
| `BACKENDAI_COMPONENT_<이름>_URL` | 인증 group 의 주소가 먼저, 없으면 등록된 주소. 주소가 없으면 의존 component 를 만들지 않고 기다리며 대기 시간을 넘으면 BEP-1104 의 실패 규칙 |

| 이관 대상 | 규칙 |
|---|---|
| 기본 group | 공개와 인증 group 을 하나씩 만듦. 도메인은 비워 두고 관리자가 설정 |
| 사용 허용 | 기존 도메인과 프로젝트를 두 기본 group 에 연결 |
| 종료되지 않은 deployment | 포트가 있거나 이관 전 revision 이면 route 를 만들고, `open_to_public` 이 true 면 기본 공개 group, 아니면 기본 인증 group 에 등록 |
| v2 가 발급한 배포 토큰(`deployment_access_tokens`) | id, hash, 만료, 발급한 group 을 유지해 `route_access_tokens` 로 옮김. main 의 JWT 는 다시 발급 대상 |
| route 가 없는 deployment 의 토큰 | 옮기지 않고 개수를 알림 |
| `deployments` 의 칼럼 | `route_port` 는 `routes.port`, `route_changed_at` 은 `routes.changed_at` 으로 옮김. `open_to_public`, `url` 은 삭제하고 필드는 등록에서 계산 |

group 의 도메인은 와일드카드 DNS 로 ingress 를 참조하고, ingress 가 여러 클러스터에 있는 group 은 설치가 HTTPRoute 의 hostname 마다 DNS 레코드를 만듭니다(external-dns 등). deployment group 이 넣는 `BACKENDAI_COMPONENT_<이름>_TOKEN`(BEP-1104)은 의존 대상 route 의 접근 토큰이 됩니다.

기각한 대안: 경로(`<도메인>/<route>/`)나 헤더로 route 를 구분. 절대 경로를 쓰는 앱이 깨지고, 헤더는 브라우저와 bare-metal 에서 맞추기 어렵습니다.

### 포트 모드, CLI 터널, 마지막 접근

![포트 모드, CLI 터널, 마지막 접근](BEP-1092/port-tunnel.ko.svg)

| 접근 | 경로와 규칙 |
|---|---|
| 포트 모드 | pool 의 포트 → ingress 의 TCP listener → 커널 앱 포트. ext_authz 대상이 아니며 IP 허용 목록과 앱 자체 인증으로 제한 |
| CLI 터널 | 로컬 포트 → HTTP CONNECT → ingress → 커널 앱 포트. SSH, VNC, RDP |
| 마지막 접근 | Envoy 접근 기록에서 만듦. runner 의 연결 보고는 없음 |

ext_authz 는 공개 group 에 없고 WebSocket 에서 연결 시작에만 호출되므로 마지막 접근의 입력은 접근 기록입니다. 코드 실행 API 를 유지하는 경우 호출 시각도 입력이 되며, 유지 여부는 BEP-1086 에서 정합니다.

## 영향

- 설치: 클러스터마다 group 별 Gateway, 와일드카드 DNS 와 TLS 인증서가 필요합니다.
- 사용자: App Proxy 의 앱 주소는 바뀝니다. v2 가 발급한 배포 토큰은 유지합니다.
- API: `openToPublic`, `url` 은 사용 중단. 포트 없는 deployment 는 접근 토큰 발급 불가.
- BEP-1104: "이관 후 기존 배포의 URL 이 그대로" 가 바뀌고 공개와 주소는 route 등록을 따릅니다.
- 권한: 기존 프로젝트는 기본 공개 group 을 사용할 수 있어 세션 앱도 공개할 수 있습니다.
- 보안: 공개 등록 해제는 반영 전까지 해제 대기 상태로 조회되고 주소는 열려 있습니다.
- 성능: 인증 group 의 요청마다 Manager api 가 토큰이나 권한을 확인합니다.

## 구현 순서

1. ingress 와 사용 허용(이슈 미정): 관리자가 등록하고 도메인, 프로젝트에 허용
2. route, 접근 토큰, 이관(이슈 미정): 기존 배포 토큰과 공개 설정이 route 로 옮겨짐
3. ext_authz(BAI-3185): 인증 group 의 요청을 route 의 규칙으로 판정
4. Kubernetes route(BAI-3186): worker 가 HTTPRoute 를 쓰고 지움
5. bare-metal route(이슈 미정): 사이트 Envoy 에 route 를 반영
6. 포트 모드와 CLI 터널(이슈 미정): TCP listener pool 과 HTTP CONNECT 로 접근
7. 마지막 접근(이슈 미정): Envoy 접근 기록이 세션의 마지막 접근에 반영

## 참고

- v2 전체 아키텍처: BEP-1084
- v2 API 와 인증 틀: BEP-1086
- gateway 계약과 Kernel Entrypoint: BEP-1089, BEP-1090
- Kubernetes runtime: BEP-1099
- 배포 계층과 v2 코드 구조: BEP-1104, BEP-1107
- [v2 구조 가이드](../docs/architecture/KNOWLEDGE.ko.md)
- Envoy ext_authz, xDS(filesystem), HTTP upgrade, access log 문서
