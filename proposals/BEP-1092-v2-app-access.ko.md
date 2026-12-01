# v2 App Access

## 목표

사용자가 App Proxy 없이 Envoy 로 세션과 deployment 의 앱에 접근하고, 인증, 포트 모드, CLI 터널, 마지막 접근 기록이 동작합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| Envoy 로 앱 접근 | Envoy 설정을 사용하는 코드가 없음(`cmd/` 는 `doc.go` 만) | Kubernetes 와 bare-metal 에서 앱 요청이 Envoy 를 거쳐 커널 앱 포트에 도달 | BAI-1730 |
| ext_authz 인증 | ext_authz 를 받는 api 경로가 없음(`cmd/` 는 `doc.go` 만) | 쿠키나 배포 토큰이 없는 앱 요청을 거부 | BAI-1730 |
| 포트 모드 | TCP listener 설정이 없음(`cmd/` 는 `doc.go` 만) | 포트 pool 의 포트로 IP 허용 목록 안의 접근이 연결 | BAI-1730 |
| CLI 터널 | HTTP CONNECT 터널이 없음(`cmd/` 는 `doc.go` 만) | CLI 가 SSH, VNC, RDP 를 Envoy 의 CONNECT 로 중계 | BAI-1730 |
| 마지막 접근 기록 | 접근 기록을 읽는 코드가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | 앱 접근이 세션의 마지막 접근 시각에 반영 | BAI-1730 |

## 목표가 아닌 것

- 토큰, 쿠키 세션, 권한 판정, SSO, TOTP 의 인증 틀: BEP-1086 에서 다룹니다.
- worker 의 gateway 요청(api 터널 경유), 설정 파일 교체: BEP-1089 에서 다룹니다.
- 내장 앱(sshd, ttyd)의 기동: BEP-1090 에서 다룹니다.
- 브라우저 터널(WebSocket 에서 TCP 로의 변환): 후속으로 다룹니다.
- Envoy 설정 반영의 ACK 확인: 반영 확인이 필요해진 후에 다룹니다.
- 접근 기록의 수집 경로와 flush 주기: 구현 단계에서 정합니다.
- Kubernetes 의 포트 모드 listener 구성, CLI 터널의 인증 경로: 후속으로 다룹니다.

## 설계

### 데이터 평면과 route

![Envoy 와 route 기록](BEP-1092/route-plane.ko.svg)

원칙은 BEP-1084 의 앱 접근과 인증을 따르며, App Proxy 를 만들지 않고 두 환경 모두 Envoy 가 앱 포트에 직접 연결합니다. Kubernetes 는 등록한 클러스터마다 Envoy Gateway 를 사용하고 worker 가 api 의 터널과 cluster gateway 를 거쳐 HTTPRoute 를 기록합니다. bare-metal 은 사이트마다 일반 Envoy 하나를 사이트 안에 두고, 부트스트랩이 참조하는 설정 파일(LDS, CDS)을 agent gateway 가 교체합니다.

| route 항목 | 규칙 |
|---|---|
| route 단위 | 세션 하나에 route 하나, deployment 하나에 route 하나 |
| deployment 의 그룹 비율 | HTTPRoute 의 backendRefs weight(Kubernetes) |
| bare-metal 갱신 | agent gateway 가 설정 파일을 교체(BEP-1089) |
| 반영 확인 | Envoy stats(BEP-1089) |
| Envoy Gateway standalone | 쓰지 않음(BEP-1089) |

### 인증과 앱 도메인

![ext_authz 와 앱 도메인 쿠키](BEP-1092/auth.ko.svg)

Envoy 는 컴포넌트 토큰을 요청 헤더로 보내 ext_authz 로 Manager api 를 호출해 허용 여부를 받고(사이트 Envoy 는 agent gateway 가, 클러스터의 Envoy Gateway 는 cluster gateway 가 등록해 받은 토큰을 설정, BEP-1089), Kubernetes 와 bare-metal 이 같은 api 경로를 사용합니다. 인증 틀은 BEP-1086 을 따릅니다. WebSocket 은 upgrade 요청의 헤더 단계에서 ext_authz 를 한 번만 호출합니다.

| 항목 | 규칙 |
|---|---|
| 앱 도메인 쿠키 | 짧은 수명 토큰을 앱 도메인 쿠키로 교환 |
| 배포 토큰 | `<row id>.<비밀 부분>`, DB 에는 hash, id 로 찾아 비교 |
| ext_authz | Manager api 가 쿠키나 배포 토큰을 확인해 허용, 거부 |

### 포트 모드와 CLI 터널

![포트 모드와 CLI 터널](BEP-1092/port-tunnel.ko.svg)

포트 모드는 설치 때 정한 포트 pool 을 Envoy 의 TCP listener 로 두고(bare-metal 은 LDS 파일에 listener 추가), IP 허용 목록과 앱 자체 인증으로 접근을 제한합니다. SSH, VNC, RDP 는 CLI 가 로컬 포트를 열어 Envoy 에 HTTP CONNECT 로 중계합니다. 브라우저 터널은 후속입니다.

| 접근 | 경로 |
|---|---|
| 포트 모드 | pool 의 포트 → TCP listener → 커널 앱 포트 |
| CLI 터널 | 로컬 포트 → HTTP CONNECT → Envoy → 커널 앱 포트 |

### 마지막 접근

![마지막 접근 기록](BEP-1092/last-access.ko.svg)

마지막 접근은 Envoy 접근 기록에서 만들고, runner 의 연결 보고는 없습니다. ext_authz 는 WebSocket 연결 시작 때 한 번만 호출되어 접근 기록이 입력이 됩니다. 코드 실행 API 를 유지하는 경우 호출 시각도 입력이 되며, 유지 여부는 BEP-1086 에서 정합니다.

## 영향

- Kubernetes: 등록한 클러스터마다 Envoy Gateway 가 필요합니다(BEP-1084).
- bare-metal: 사이트마다 Envoy 프로세스 하나와 agent gateway 의 설정 파일 기록이 필요합니다.
- Manager api: ext_authz 요청마다 쿠키나 배포 토큰을 확인하는 부하가 생깁니다.

## 구현 순서

1. Kubernetes route(이슈 미정): worker 가 api 터널과 cluster gateway 로 HTTPRoute 를 기록
2. bare-metal route(이슈 미정): agent gateway 가 사이트 Envoy 설정 파일을 교체
3. 포트 모드와 CLI 터널(이슈 미정): TCP listener pool 과 HTTP CONNECT 로 접근
4. 마지막 접근(이슈 미정): Envoy 접근 기록이 세션의 마지막 접근에 반영

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1086 v2 API, BEP-1089 gateway 와 node agent 계약
- BEP-1090 v2 Kernel Entrypoint
- Envoy ext_authz, xDS(filesystem), HTTP upgrade, access log 문서
