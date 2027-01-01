# v2 App Access

## 목표

사용자가 App Proxy 없이 ingress gateway 로 세션과 deployment 의 앱에 접근하고, 앱 하나를 여는 ingress 가 대상과 접근 토큰을 가지고 그 ingress frontend 가 ingress gateway group 마다 공개 여부와 주소를 정합니다. 이름 뒤의 (bai) 는 Backend.AI 의 모델, (k8s) 는 Kubernetes 의 객체입니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| ingress gateway 와 사용 허용 | 일부. 옛 이름으로 등록, 연결, 조회가 있음(`migrations/0113_ingress_groups.sql`) | 허용된 ingress gateway group 으로만 세션과 deployment 의 ingress frontend 를 생성 | (이슈 미정) |
| 앱 접근 | 일부. worker 가 deployment 와, 세션의 HTTP 앱의 HTTPRoute(k8s) 를 쓰고 bare-metal 은 없음(`internal/worker/machines/deployment/address.go`, `internal/worker/machines/session/address.go`) | Kubernetes 와 bare-metal 에서 앱 요청이 ingress gateway(bai) 를 거쳐 앱 포트에 도달 | BAI-3186 |
| 로그인으로 접근 | 일부. ext_authz 의 판정, 로그인 확인, 코드의 교환, 끝난 접근 로그인의 삭제가 있고 앱 주소에서 온 로그인 뒤 로그인 확인으로 돌아가는 것은 없음(`internal/api/middleware/appcallback.go`) | 로그인한 사용자가 앱 주소를 열면 토큰 없이 접속하고, 로그아웃과 권한 해지가 다음 요청부터 적용 | BAI-3185 |
| 접근 토큰 | 일부. 토큰이 ingress 에 소속됨(`migrations/0138_ingress_access_ingress.sql`) | 세션과 deployment 의 ingress 가 토큰을 가지고, 기존 배포 토큰과 main 의 JWT 로 계속 접근 | (이슈 미정) |
| 접근 정보 조회 | 일부. worker 가 deployment 와, 세션의 HTTP 앱의 주소, 상태, 실패 이유를 기록(`internal/store/worker/deployment/address.go`, `internal/store/worker/session/address.go`) | 세션과 deployment 에서 주소, 공개 여부, 망, 반영 상태와 실패 이유를 조회 | (이슈 미정) |
| 포트 지정과 CLI 터널 | 아직 없음. TCP listener 와 HTTP CONNECT 터널이 없음(`internal/`) | 지정한 포트의 주소로 앱에 접속하고 CLI 터널로 SSH, VNC, RDP 에 접속 | BAI-1730 |
| 마지막 접근 기록 | 아직 없음. 접근 기록을 읽는 코드가 없음(`internal/`) | 앱 접근이 세션의 마지막 접근 시각에 반영 | BAI-1730 |

## 목표가 아닌 것

- 인증 틀과 로그인 세션, WebUI 와 api 의 도메인 조건: BEP-1086, BEP-1093 에서 다룹니다.
- agent gateway 의 연결과 내장 앱의 기동: BEP-1089, BEP-1090 에서 다룹니다.
- 세션 사이의 network 는 BEP-1099 에서, 세션에서 외부로의 egress 는 후속으로 다룹니다.
- DNS 레코드와 TLS 인증서의 발급, 여러 클러스터로 요청을 전달하는 ingress gateway: 이 BEP 밖입니다.
- superadmin 이 수정하는 전역 값의 기능, WebUI 채팅의 연결 정보 저장: 별도 Epic 입니다.
- 브라우저 터널, CLI 터널의 인증, group 도메인 밖의 사용자 소유 도메인: 후속으로 다룹니다.
- 열린 연결의 강제 종료, 접근 기록의 수집 주기, 요청 지표(BEP-1097): 후속으로 다룹니다.

## 설계

### ingress gateway group, ingress gateway, ingress

![ingress gateway 모델과 기록](BEP-1092/ingress-model.ko.svg)

![ingress gateway 의 데이터 구조](BEP-1092/schema.ko.svg)

| 이름(table) | 역할 | 주요 칸과 규칙 |
|---|---|---|
| ingress gateway group(`ingress_gateway_groups`) | 같은 용도의 ingress gateway 묶음. entity | 이름, 용도(`public`, `authenticated`, 변경 불가), 망(`external`, `internal`), 와일드카드 도메인(group 마다 다름), 지정할 수 있는 포트 pool(포트마다 HTTPS 나 TCP, 443 은 TCP 로 지정하면 400), IP 허용 목록, 용도별 기본 group |
| ingress gateway(`ingress_gateways`) | 외부의 앱 요청이 클러스터로 들어오는 지점. entity | group, 클러스터, 종류(구현 선택), 설정, Gateway(k8s) 의 namespace 와 이름(`kubernetes` 종류는 필수). 클러스터는 하나이고 그 클러스터의 대상으로만 요청을 전달. (group, 클러스터), (클러스터, Gateway 의 namespace, 이름) 고유. ext_authz 의 컴포넌트 토큰은 ingress gateway 마다 hash 로 저장(`ingress_component_tokens`)하고 교체 중에는 이전 값도 허용. ingress gateway group 에만 created_in 이고 global 과 프로젝트는 넣지 않음. 기존 ingress gateway 의 권한 그래프는 migration 이 변경 |
| 사용 허용(`entity_ingress_gateway_group_relations`) | 도메인이나 프로젝트가 group 을 사용할 수 있음 | group, `entity_type`(`domain`, `project`), `entity_id`. 셋이 PK 이고 뒤의 둘은 `virtual_entities` 의 복합 FK. 새 도메인, 프로젝트는 기본 인증 group 만 자동 연결하고 기본 공개 group 은 관리자가 연결. 연결을 해제해도 기존 ingress frontend 는 유지하고 관리자가 조회해 해제. 프로젝트 멤버, 프로젝트 관리자, 도메인 관리자의 기본 역할은 허용된 group 의 ingress gateway 를 READ 로 조회하고 해제하면 조회할 수 없음. 프로젝트의 ingress gateway 목록은 프로젝트와 도메인에 모두 허용된 group 의 것이고 자원 그룹의 클러스터로 필터 |
| ingress(`ingresses`) | 세션이나 deployment 의 앱 하나를 여는 단위. entity. 권한과 공유의 단위 | 대상의 `entity_type`(`session`, `deployment`)과 `entity_id`(`virtual_entities` 의 복합 FK). 대상과 같은 프로젝트와 사용자, 그리고 frontend 가 사용하는 ingress gateway 에 created_in. 사용자는 만든 사람이 아니라 대상의 사용자이고, 다른 사용자의 대상에 만든 사람은 그 ingress 를 공유받아야 사용함. ingress gateway group 은 참조이고 created_in 이 아님(group 을 허용받은 다른 프로젝트에서 조회되므로). 삭제는 frontend 를 모두 해제 대기로 변경하고, worker 가 주소를 닫은 뒤 ingress 와 그 field, 공유, 권한 그래프의 node 를 삭제. 대상을 종료해도 같음. ingress 가 남은 대상의 purge 는 409. 의존 관계가 참조하는 토큰이 있는 ingress 를 사용자가 삭제하는 요청도 409. 대상의 종료로 삭제할 때는 409 를 적용하지 않고, 그 토큰은 ingress 와 함께 cascade 로 삭제되고 의존 관계의 참조는 비워짐 |
| ingress backend(`ingress_backends`) | 요청을 받을 쪽. 세션의 앱 하나나 deployment 의 포트 하나이고 주소를 모름. deployment 의 replica 는 worker 가 찾음. ingress 의 field 이고 ingress 마다 하나 | 세션은 main 커널의 앱 이름, deployment 는 `port`(비우면 revision 의 첫 항목). 세션의 `preopenPorts` 는 포트마다 HTTP 앱 하나이고 앱 이름은 포트 번호(main 과 같음). 대상의 `entity_type`, `entity_id` 도 저장하고 (ingress, `entity_type`, `entity_id`) 복합 FK 로 ingress 와 맞춤. (대상, 앱 이름, 포트) 가 고유 |
| ingress frontend(`ingress_frontends`) | 사용자가 접근할 주소 하나. ingress 하나를 ingress gateway group 하나로 공개. ingress 의 field | ingress, group, 이름 `subdomain`, 포트 `port`, 주소 `url`, 닫기 전의 이전 주소(`previous_ingress_gateway_group_id`, `previous_subdomain`, `previous_port`, 셋은 함께 비거나 함께 채움), 상태(반영 대기, 반영됨, 실패, 해제 대기)와 실패 이유, `changed_at`. (ingress, group) 이 고유. 이름과 포트는 현재 값과 이전 값 모두 `ingress_frontend_subdomains`, `ingress_frontend_ports` 로 확보하며 (group, 이름), 443 을 뺀 (group, 포트) 가 고유 |
| 접근 토큰(`ingress_access_tokens`), 접근 로그인(`ingress_access_logins`) | 프로그램과 브라우저가 앱에 접근할 때 쓰는 값. ingress 의 field 이고 frontend 를 삭제하거나 다시 생성해도 토큰은 유지 | 토큰은 ingress, hash, 만료, 본인용이면 사용자. 접근 로그인은 ingress, 로그인한 주소의 frontend(ingress 와 복합 FK), 로그인 세션, 코드와 state 와 앱 쿠키의 hash, 돌아갈 경로와 query |

| 항목 | Kubernetes | bare-metal |
|---|---|---|
| ingress gateway(bai) 의 실체 | 설치가 준비한 Gateway(k8s). Envoy Gateway 가 처리하고 ingress gateway 마다 다름 | 사이트 Envoy 하나(BEP-1089). ingress gateway 마다 다른 listener. 설정에 listener 의 IP 를 두고 같은 사이트의 다른 ingress gateway 와 겹치면 등록을 거부 |
| 기록 | worker 의 실행 환경이 `clients/kubernetes`(지금 `internal/runtime/kubernetes`)로 클러스터에 HTTPRoute(k8s) 를 직접 기록 | agent gateway 가 설정 파일(LDS, CDS)을 교체 |
| 기록 단위 | ingress frontend(bai) 하나에 HTTPRoute(k8s) 하나(TCP 앱은 TCPRoute(k8s)). 주소를 교체하는 동안은 이전 주소의 것까지 둘. HTTPRoute 는 주소로 온 요청을 Service(k8s) 로 보내는 Gateway API 의 객체이고 table 이 없음. parentRefs 는 자원 그룹의 클러스터에 있는 그 group 의 ingress gateway(bai) | ingress frontend 하나에 route 설정 하나 |
| 다시 기록하는 때 | ingress frontend, replica, 비율, group 도메인의 설정과 변경, ingress gateway 의 등록과 삭제. 해제와 대상 종료에는 삭제 | 같음 |
| 도메인이 빈 group | HTTPRoute(k8s) 를 쓰지 않고 주소는 null | route 설정을 쓰지 않고 주소는 null |
| 해제 순서 | HTTPRoute(k8s) 를 모두 삭제한 뒤 ext_authz 설정을 삭제. ingress frontend(bai) 가 남은 ingress gateway(bai), group 의 삭제는 거부. 삭제할 때까지 해제 대기 | 같음 |
| 요청을 받을 replica(bai) | replica group(bai) 마다 Service(k8s) 하나. 요청을 받을 replica 의 Pod(k8s) 를 label 로 찾고, HTTPRoute(k8s) 의 backendRefs weight 에 비율을 기록. 세션은 Service 하나. Service 는 backend 마다 이름 있는 port 하나를 가지고, `port` 를 비운 backend 는 Pod 의 첫 포트에 붙인 고정 이름을 참조해 revision 마다 포트가 달라도 연결됨. Service 는 table 과 API 에 두지 않고 `runtime_objects` 로 추적 | replica group 마다 cluster 하나. endpoint 는 replica 의 주소와 포트, 비율은 cluster weight |

ingress gateway 와 ingress gateway group 은 관리자가 등록하고, ingress 의 생성에는 프로젝트의 ingress CREATE 와 대상의 UPDATE(대상과 함께 생성하면 대상의 CREATE), frontend 의 추가와 group 의 교체에는 ingress 의 UPDATE 가 필요하고, 둘 다 대상의 도메인, 프로젝트 모두의 사용 허용이 필요하며 허용이 없는 group 을 지정한 요청은 거부합니다. 클러스터는 대상의 자원 그룹이 정하고, 그 클러스터에 group 의 ingress gateway 가 없으면 ingress frontend 는 실패 상태이고 주소는 비어 있습니다. 구조 가이드에서 자원의 ingress gateway, ingress gateway group 과 그 사용 허용을 이 모양으로 정하고, 작업의 route 는 ingress 엔티티와 그 field 인 backend, frontend 로 변경하며, 세션과 deployment 의 차이는 deployment 의 요청이 여러 replica 로 분산되는 점입니다.

기각한 대안: replica(bai) 마다 backend 를 두면 확장과 배포마다 backend 를 변경해야 합니다. worker 가 EndpointSlice(k8s) 에 Pod(k8s) 주소를 직접 기록하면 Pod 가 종료된 뒤 worker 가 다시 기록할 때까지 요청이 실패합니다. frontend 를 자원 그룹에 직접 연결하면 같은 클러스터에서 공개와 인증을 나눠 허용할 수 없습니다. frontend 에 대상을 직접 두면 한 포트를 여러 group 으로 공개할 때 대상과 포트를 거듭 저장합니다. ingress 를 세션, deployment 의 field 로 두면 앱의 사용을 대상의 수정과 나눠 허용할 수 없습니다. ingress gateway 를 프로젝트에도 created_in 으로 두면 사용 허용을 해제해도 사용하지 않는 ingress gateway 까지 조회되고, READ 상한이 없어 프로젝트의 역할로 여러 프로젝트가 함께 쓰는 ingress gateway 를 수정할 수 있습니다.

### 인증과 권한

![로그인한 사용자가 앱을 여는 흐름](BEP-1092/app-login.ko.svg)

![group 용도별 인가](BEP-1092/auth.ko.svg)

| 요청(위에서부터 적용) | 판정 |
|---|---|
| 공개 용도 group 의 주소, TCP 앱의 주소(모든 group) | ext_authz 없이 통과. 토큰을 붙여도 확인하지 않고 앱에 그대로 전달. TCP 앱은 권한과 토큰을 확인하지 않고 IP 허용 목록과 앱 자체 인증으로 제한 |
| 인증 group, `/.backendai/callback?code=<코드>&state=<state>` | 코드와 state 쿠키를 확인하고, 앱 쿠키를 생성하면서 처음 요청한 경로로 redirect. 앱에 전달하지 않음 |
| 인증 group, CORS preflight(`Origin`, `Access-Control-Request-Method` 가 있는 `OPTIONS`) | WebUI 출처의 preflight 는 ingress gateway 가 응답하고 그 밖의 preflight 는 인증 없이 통과 |
| 인증 group, `Authorization: Bearer <접근 토큰>` | 주소(교체 중에 닫지 않은 이전 주소 포함)의 frontend 가 소속된 ingress 의 만료되지 않은 토큰이면 허용. 본인용 토큰은 발급한 사용자의 ingress UPDATE 도 확인. 허용되지 않으면 아래의 쿠키로 판정 |
| 인증 group, 앱 쿠키 | 묶인 로그인 세션이 유효하고, 그 사용자가 ingress 의 UPDATE 를 가지고, 같은 출처의 요청이면 허용. 로그인 세션의 사용으로 기록 |
| 인증 group, 페이지를 여는 `GET`(`Sec-Fetch-Mode: navigate`) | state 쿠키를 생성하면서 api 의 로그인 확인 주소로 redirect |
| 인증 group, 그 밖 | 401 로 거부. ext_authz 가 받은 host 에 맞는 ingress frontend 가 없는 경우 포함 |

| 항목 | 규칙 |
|---|---|
| 로그인 확인 | api 가 로그인 쿠키와 ingress 의 UPDATE 를 확인하고 코드를 발급해 앱 주소로 redirect. 로그인하지 않은 경우 로그인 화면을 거침. 권한이 없으면 403. 코드는 ingress frontend, 로그인 세션, state 에 묶이고 1회용, 1분 |
| state, 앱 쿠키 | 이름에 `__Host-` 접두어, `HttpOnly`, `Secure`, `SameSite=Lax`, 그 host 에만. 앱 쿠키는 임의의 값이고 그 ingress frontend 와 로그인 세션에 묶이며, 로그인 세션이 유효한 동안만 허용하고 따로 갱신하지 않음 |
| 저장 | 코드, state, 앱 쿠키의 hash 를 `ingress_access_logins`(ingress, ingress frontend, 로그인 세션)에 서로 다른 칸으로 저장하고, 코드의 만료는 코드에만 적용. 코드를 앱 쿠키로 받지 않음. 코드는 사용하면 삭제 |
| 같은 출처의 확인 | 앱 쿠키를 쓰는 요청은 `Origin`, `Sec-Fetch-Site` 로 확인. WebSocket 도 같음. 다른 출처에서 페이지를 여는 `GET` 은 허용 |
| 앱에 전달하기 전 | 허용한 접근 토큰, state 쿠키, 앱 쿠키를 제거. 앱의 쿠키와 접근 토큰이 아닌 `Authorization` 은 유지 |
| ext_authz | 인증 group 의 ingress gateway(bai) 전체에 적용한 뒤 HTTPRoute(k8s) 를 씀. 연결된 주소가 없는 host 는 ext_authz 를 호출하지 않고 Gateway(k8s) 가 404 로 응답. 호출 실패(연결 실패, 시간 초과, 5xx)는 거부. Envoy 는 컴포넌트 토큰(BEP-1086, BEP-1089, BEP-1099)과 `Authorization`, `Cookie`, `Origin`, `Access-Control-Request-Method`, `Sec-Fetch-*` 를 전달 |
| ingress 권한 | READ 는 조회, UPDATE 는 앱 열기와 주소, 토큰의 관리, HARD_DELETE 는 삭제. USE 는 두지 않음. 앱 열기는 접근 로그인(field)의 생성이므로 UPDATE. 프로젝트 관리자, 도메인 관리자, 사용자 본인의 기본 역할은 모두 갖고 프로젝트 멤버는 CREATE, monitor 는 READ 만 가짐. 공유는 ingress 마다 하고 cap 으로 제한하며, 세션이나 deployment 의 공유에 포함되지 않음. 프로젝트에 공유하면 그 프로젝트에서 ingress UPDATE 를 가진 역할만 앱을 열므로 멤버에게는 사용자로 공유. 앱 프로세스의 시작과 중지는 세션의 UPDATE 이고, 시작이 ingress 를 새로 만드는 경우에만 프로젝트의 ingress CREATE 도 필요(ingress 가 이미 있는 앱과 TCP 앱은 필요 없음) |

Manager api 는 요청의 host 로 ingress frontend 를 찾고 그 ingress 의 권한을 확인하며 DB 만으로 판정합니다. WebSocket 은 upgrade 요청에서 한 번 판정하므로 로그아웃과 권한 해지는 새 요청과 새 연결부터 적용됩니다. group 도메인은 WebUI 와 api 의 쿠키 범위 밖에 두고, WebUI 의 앱 열기도 앱 주소를 여는 것으로 시작합니다.

기각한 대안: WebUI 가 받은 1회용 토큰을 앱 주소로 전달. 로그인을 시작한 브라우저를 확인할 수 없고 앱 주소를 직접 열 수 없습니다.

### 주소, 접근 토큰, 이관

![주소와 토큰](BEP-1092/address.ko.svg)

| 항목 | 규칙 |
|---|---|
| 주소 | HTTP 앱은 `https://<이름>.<group 도메인>[:<포트>]`, TCP 앱은 `<이름>.<group 도메인>:<포트>`. 사용자가 이름과 포트를 지정할 수 있고, 지정하지 않은 이름은 ingress frontend 의 id 에서 `-` 를 뺀 32자, HTTP 의 포트는 443, TCP 의 포트는 pool 의 빈 포트. worker 가 기록한 뒤 `url` 에 저장 |
| 이름과 포트의 지정 | 이름은 DNS label 하나(소문자, 숫자, `-`, 63자 이하), 포트는 group 의 pool 안. 형식이 틀리거나 pool 밖이면 400. 이름이 같은 group 에서 사용 중이면 409. 사용 중인 포트는 입력의 `portEnforcement` 를 따라 `strict`(기본)면 409, `preferred` 면 pool 의 같은 protocol 의 빈 포트를 배정하고 빈 포트가 없으면 409. 실제 포트는 `port` 와 `url` 에 저장. 수정해도 ingress frontend 와 토큰을 유지하고, 반영될 때까지 이전 주소가 열려 있음. worker 가 이전 주소를 닫을 때까지 이전 이름과 포트도 그 ingress frontend 가 확보하며, 다른 ingress frontend 에는 사용 중으로 처리하고 ext_authz 는 두 주소를 같은 ingress frontend 로 찾음. group 을 교체한 경우의 이전 group, 이름, 포트도 같은 규칙을 따름 |
| 생성 입력 | ingress gateway group 과 선택 값인 이름, 포트의 목록. deployment 는 포트마다, 세션은 앱마다 지정하고, 포트나 앱마다 ingress 하나와 그 frontend 를 생성. 배포 프리셋, deployment group component, 세션 템플릿, 레시피는 여러 번 쓰이므로 이름과 접속 포트를 받지 않음. 배포 프리셋, component, 배포 레시피는 group 과 선택 값인 대상 포트를, 세션 템플릿과 세션 레시피는 앱 이름과 group 을 지정. 지정하지 않으면 기본 인증 group(deployment 는 첫 포트), 빈 목록이면 주소 없음. 세션은 생성할 때 이름이나 포트를 지정한 앱의 ingress 와 frontend 를 같은 트랜잭션에서 생성하고, 이름과 포트를 확보하지 못하면 세션도 생성하지 않음. 그 밖의 HTTP 앱은 처음 시작할 때, `preopenPorts` 의 포트는 사용자가 요청할 때 생성 |
| `openToPublic`, `deployments.url` | 조회 전용, 사용 중단. `openToPublic` 은 `public` 용도 group 의 주소가 하나라도 있으면 true. 해제 대기와, 교체 중에 아직 닫지 않은 이전 주소를 포함. `url` 은 첫 포트의 주소이고 인증 group, 기본 group 순으로 선택하며 주소가 없으면 null |
| 포트 | deployment 는 공개할 포트마다 ingress 와 그 frontend 를 생성. 활성 revision 에 없는 포트는 400, ingress frontend 의 포트가 없는 revision 의 활성화는 409. 포트 없는 revision 은 BEP-1104 그대로. 세션은 이미지의 앱, 내장 앱, `preopenPorts` 에 없는 앱이면 400 이고, 커널이 실행될 때까지 반영 대기이며, 세션이 종료되면 삭제해 이름과 포트를 반환 |
| group 의 교체 | 같은 ingress frontend 의 group 을 변경하고 반영 대기로 바꿈. 새 주소가 반영되어 worker 가 이전 주소를 닫을 때까지 이전 주소를 유지. 토큰은 ingress 의 모든 주소에서 허용하므로 옮기거나 다시 발급하지 않음. 공개 group 에서는 토큰을 확인하지 않음. 새 주소의 앱 쿠키는 로그인 확인을 거쳐 새로 받고, WebUI 의 로그인이 유효하면 다시 로그인하지 않음 |
| 접근 토큰(`ingress_access_tokens`) | ingress 의 field 이고 그 ingress 의 모든 주소에 적용. 주소를 추가하면 기존 토큰도 그 주소에서 허용. `<row id>.<비밀 부분>`, DB 에는 SHA-256 hash, 만료, 본인용이면 사용자. 발급과 purge 는 ingress 의 UPDATE. 만료는 필수이고 기본 90일, 최대는 superadmin 의 전역 값([BEP-1108](BEP-1108-v2-global-settings.ko.md)). deployment group 이 발급한 토큰은 만료가 없고, group 의 의존 관계 row 가 토큰을 참조하며 토큰은 group 을 참조하지 않음. 만료 없는 토큰은 의존 관계 row 가 참조할 때만 허용. component 와 group 의 삭제는 cascade 에 맡기지 않고 같은 트랜잭션에서 그 토큰을 먼저 삭제. 의존 관계가 참조하는 토큰의 purge 는 409. 사용자를 기록한 본인용 토큰도 발급하고 WebUI 의 채팅이 사용 |

| 이관 대상 | 규칙 |
|---|---|
| 기본 group 과 사용 허용 | 공개와 인증 group 을 하나씩 생성하고 기존 도메인과 프로젝트를 연결. 도메인은 migration 이 알 수 없어 비워 둠. 관리자가 업그레이드 절차에서 설정하며, 그 전까지 주소는 null 이고 실패 이유는 도메인이 없음 |
| 종료되지 않은 deployment | 포트가 있거나 이관 전 revision 이면 `route_port` 의 ingress 와 그 backend, frontend 를 생성. `open_to_public` 이 true 면 기본 공개 group, 아니면 기본 인증 group |
| v2 의 배포 토큰(`deployment_access_tokens`), 기존 `ingress_access_tokens` 와 `ingress_access_logins` | id, hash, 만료, 생성 시각을 유지해 deployment 의 `url` 과 같은 순서로 고른 ingress frontend 의 ingress 로 옮기고, 의존 관계 row 의 참조도 옮김. 주소가 아직 기록되지 않아도 해제 대기가 아닌 ingress frontend 가 있으면 옮김. 의존 관계 row 가 참조하지 않는 만료 없는 토큰은 최대 일수를 넣음. 기존 ingress 의 토큰과 접근 로그인은 frontend 의 backend 를 거쳐 그 ingress 로 옮김. 접근 로그인은 frontend 도 유지 |
| main 의 JWT(`endpoint_tokens`) | `0051` 파일을 직접 수정해, table 을 삭제하기 전에 토큰 전체의 SHA-256 과 `exp` 를 남기고 이후의 새 migration 이 접근 토큰으로 옮김. 같은 deployment 의 같은 hash 는 만료가 가장 늦은 하나만 옮김. 수정하기 전의 `0051` 을 적용한 DB 는 옮길 JWT 가 없음. 요청은 hash 로만 찾고 서명과 claim 을 확인하지 않으며 없으면 거부. `Bearer` 대신 `BackendAI` 를 쓴 헤더도 받음. 새 JWT 는 발급하지 않음 |
| 옮기지 않는 토큰 | 만료된 토큰, 해제 대기가 아닌 ingress frontend 가 없는 deployment 의 토큰(그 토큰을 참조하던 의존 관계 row 는 참조를 비움), `jwt_secret` 의 예제 값으로 서명된 JWT(이관할 때만 `0051` 이 서명을 확인). 개수를 알림 |
| `deployments` 의 칼럼, 프리셋과 component 의 `openToPublic` | `route_port` 는 backend 로, `route_changed_at` 은 frontend 로 옮기고 `open_to_public`, `url` 은 삭제. 프리셋과 component 의 값은 기본 공개 group 이나 기본 인증 group 으로 변환 |
| 권한 타입의 이름, ingress 의 권한 | 새 `ingress` 를 추가하기 전에 권한, 역할 프리셋, 공유, 권한 그래프, label, 기록의 `ingress` 를 `ingress_gateway` 로, `ingress_group` 을 `ingress_gateway_group` 으로 변경. 순서가 반대면 ingress gateway 에 준 권한이 새 `ingress` 에 적용됨. 기존 backend 마다 ingress 를 생성해 대상의 프로젝트와 사용자, 사용하는 ingress gateway 에 created_in. 역할과 공유의 USE 를 삭제. 기본 역할에 `ingress` 를 추가하며 프로젝트 관리자, 도메인 관리자, 사용자 본인은 모든 권한, 프로젝트 멤버는 CREATE. 기본 역할을 포함한 모든 역할과 역할 프리셋은 USE 와 관계없이, 세션이나 deployment 의 모든 field 에 UPDATE 를 가지면 `ingress` 의 READ, UPDATE 를, CREATE 를 가지면 `ingress` 의 CREATE 를 추가. 대상의 공유는 cap 에 UPDATE 가 있거나 cap 이 없으면 그때 있는 ingress 마다 받는 쪽, 만료, 상태(대기, 수락)를 유지해 READ, UPDATE 의 공유를 생성하고, 수락한 공유는 권한 그래프의 연결과 cap 도 생성. 받는 쪽(사용자나 프로젝트, 둘 다 없으면 email)에 그 ingress 의 대기나 수락 공유가 이미 있으면 새로 만들지 않고, email 만 같은 공유가 있으면 새 공유의 email 을 비움. 끝난 공유와 만료가 지난 대기 공유는 옮기지 않음. ingress 가 없는 대상의 공유는 옮기지 않고 개수를 알림. 이관 뒤에 생성한 ingress 에는 대상의 공유를 적용하지 않음 |

group 의 도메인은 와일드카드 DNS 로 ingress gateway 를 참조하고, ingress gateway 가 여러 클러스터에 있는 group 은 설치가 hostname 마다 DNS 레코드를 생성합니다(external-dns 등). deployment group 이 넣는 `BACKENDAI_COMPONENT_<이름>_URL` 과 `_TOKEN`(BEP-1104)은 의존 대상의 ingress 하나의 주소와 접근 토큰이고, 토큰은 발급 때 첫 포트의 ingress 에 만들며 주소는 첫 포트가 바뀌어도 그 토큰의 ingress 에서 인증 group 먼저 고릅니다. 토큰이 없거나 그 ingress 에 주소가 없으면 둘 다 넣지 않고, 첫 포트의 주소가 없으면 의존하는 component 를 생성하지 않고 기다리며, 대기 시간을 넘으면 BEP-1104 의 실패 규칙을 따릅니다.

기각한 대안: 이름 없이 포트만으로 HTTP 앱을 구분하면 쿠키가 포트를 구분하지 않아 같은 host 의 다른 앱에 전달됩니다. 경로(`<도메인>/<이름>/`)나 헤더로 ingress frontend 를 구분하면 경로는 절대 경로를 쓰는 앱이 깨지고, 헤더는 브라우저와 bare-metal 에서 맞추기 어렵습니다.

### 배포 전략, 조회, 포트 모드, CLI 터널, 마지막 접근

![배포 중의 요청 비율](BEP-1092/rollout.ko.svg)

![포트 모드, CLI 터널, 마지막 접근](BEP-1092/port-tunnel.ko.svg)

| 배포 중의 요청 | 규칙 |
|---|---|
| 공통 | backend, 주소, 토큰은 그대로이고 replica group 의 비율(`traffic_weight`)과 replica 만 변경. deployment 의 ingress frontend 모두에 같은 비율을 적용 |
| rolling | replica group 하나 안에서 replica 를 교체. 비율은 그대로이고 endpoint 만 변경 |
| blue-green | 새 replica group(bai) 을 비율 0 으로 기록하고, 전환할 때 HTTPRoute(k8s) 를 한 번 변경해 0 과 100 을 교체 |
| canary | 단계마다 두 replica group 의 비율을 변경. 다음 단계까지의 시간은 반영된 때부터 셈 |
| 반영의 대기 | 반영 대기인 ingress frontend 가 있는 동안 다음 비율로 넘어가지 않고 이전 replica 를 종료하지 않음. 모두 반영된 뒤 종료 유예 시간을 셈. 실패 상태는 기다리지 않음. 한 번도 반영되지 않았고 재확인 시간 뒤에 다시 기록해도 ext_authz 설정이 없거나 Envoy Gateway 의 status 가 없는 반영 대기도 기다리지 않음 |
| 되돌리기 | 이전 replica group 의 비율을 100 으로 기록하고, 같은 대기를 거친 뒤 새 replica 를 종료 |
| 받을 replica 가 없는 replica group | 다른 replica group 에 받을 replica 가 있으면 비율을 0 으로 기록. 모든 replica group 에 없으면 비율을 유지하고 503 |

| 접근 | 경로와 규칙 |
|---|---|
| 조회하는 값 | 주소와 포트, 앱 이름, ingress gateway group(bai) 의 이름과 용도와 망, 사용 중인 ingress gateway(bai) 의 id 와 종류와 클러스터, 상태, 실패 이유(클러스터에 group 의 ingress gateway(bai) 가 없음, group 의 도메인이 없음, Gateway(k8s) 나 Kubernetes API 가 기록을 거부함). 해제 대기의 주소는 아직 열려 있음. 교체 중에는 이전 주소와 그 group 의 이름, 용도도 조회하며, 닫을 때까지 열려 있음. 모두 ingress 의 READ 로 조회하므로 사용 허용을 해제해도 조회됨. ingress gateway 의 Gateway 와 설정은 ingress gateway 의 READ 로만 조회 |
| 포트를 지정한 HTTP 앱 | pool 의 포트 → ingress gateway 의 HTTPS listener → 커널 앱 포트. 이름이 있는 주소라 ext_authz 와 쿠키의 규칙이 443 과 같음 |
| 포트 모드(TCP 앱) | pool 의 포트 → ingress gateway 의 TCP listener → 커널 앱 포트. ext_authz 대상이 아니며 IP 허용 목록과 앱 자체 인증으로 제한. IP 허용 목록이 없는 group 에는 생성을 거부 |
| pool 의 listener | Kubernetes 는 설치가 Gateway(k8s) 에 준비(Gateway 하나에 64개까지)하고 worker 가 HTTPRoute(k8s), TCPRoute(k8s) 를 연결. bare-metal 은 LDS 파일에 추가 |
| CLI 터널 | 로컬 포트 → HTTP CONNECT → ingress gateway → 커널 앱 포트. SSH, VNC, RDP |
| 마지막 접근 | Envoy 접근 기록에서 생성. runner 의 연결 보고는 없음 |

ingress 와 그 field 는 ingress 의 READ 로 조회하고, 세션, deployment, 프로젝트, ingress gateway group, ingress gateway 를 범위로 하는 목록은 그 범위의 READ 를 확인한 뒤 요청한 사용자가 READ 를 가진 ingress 만 담으며, 프로젝트를 범위로 하는 ingress frontend 와 접근 토큰의 검색도 같습니다. ext_authz 는 공개 group 에 없고 WebSocket 에서 연결 시작에만 호출되므로 마지막 접근의 입력은 접근 기록입니다. 코드 실행 API 를 유지하는 경우 호출 시각도 입력이 되며, 유지 여부는 BEP-1086 에서 정합니다.

## 영향

- 설치: group 별 Gateway(k8s), DNS, 인증서와 worker 의 `tcproutes` 권한(BEP-1099)이 필요합니다.
- 업그레이드: 기본 group 의 도메인을 정할 때까지 기존 deployment 에 접속할 수 없습니다.
- 사용자: App Proxy 의 앱 주소는 바뀌고, 기존 배포 토큰과 JWT 는 새 주소에서 유지합니다.
- API, BEP-1104, BEP-1106: 공개 여부, 포트, URL 의 입력이 이 BEP 의 규칙으로 바뀝니다.
- 권한: 대상의 UPDATE 가 있던 역할, 공유가 `ingress` 를 사용합니다. USE 만 있었으면 사용할 수 없습니다.
- 보안: 이관 전 DB 백업에는 JWT 원문이 있어 만료될 때까지 비밀값으로 관리합니다.
- 성능: 인증 group 의 요청마다 Manager api 가 토큰이나 권한을 확인합니다.

## 구현 순서

1. 이름 변경, ingress gateway, 사용 허용(이슈 미정): 등록하고 허용된 범위에서 조회
2. ingress frontend, 접근 토큰, 이관(이슈 미정): 토큰과 공개 설정을 옮기고 3 까지 대상의 권한으로 판정
3. ingress 권한(이슈 미정): USE 를 제거하고 ingress 로 앱의 사용을 공유
4. ext_authz 와 로그인 확인(BAI-3185): 앱 요청을 토큰이나 로그인으로 판정
5. Kubernetes 의 기록(BAI-3186): worker 가 HTTPRoute(k8s) 를 쓰고 삭제하며 상태를 기록
6. bare-metal 의 기록(이슈 미정): 사이트 Envoy 에 ingress frontend 를 반영
7. 포트 모드, CLI 터널, 마지막 접근(이슈 미정): SSH 접속과 접근 시각의 반영

## 참고

- v2 전체 아키텍처: BEP-1084
- v2 API 와 인증 틀, 로그인 세션: BEP-1086, BEP-1093
- gateway 계약과 Kernel Entrypoint: BEP-1089, BEP-1090
- Kubernetes runtime 과 network: BEP-1099
- 배포 계층과 v2 코드 구조: BEP-1104, BEP-1107
- [v2 구조 가이드](../docs/architecture/KNOWLEDGE.ko.md)
- Envoy ext_authz, xDS(filesystem), HTTP upgrade, access log 문서
