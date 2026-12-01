# v2 Kernel Entrypoint

## 목표

커널이 시작할 때만 실행하는 정적 Go entrypoint 가 uid, 초기 설정, 앱 기동을 맡고 사용자 process 로 exec 합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 커널 시작 처리 | entrypoint 가 없음(`cmd/` 는 `doc.go` 만) | uid, gid, bootstrap, 앱 기동 후 사용자 process 로 exec | BAI-1728 |
| bare-metal 과 Kubernetes 주입 | 주입 경로가 없음(`internal/` 은 `doc.go`, `dbtest`, `example` 만) | 두 runtime 에서 같은 entrypoint 로 커널이 시작 | BAI-1728 |
| Lablup 이 만들지 않은 이미지 | 이미지 도구 의존을 줄인 시작 경로가 없음(`cmd/` 는 `doc.go` 만) | `useradd`, `su-exec`, 쉘이 없는 이미지에서 커널이 시작 | BAI-1728 |

## 목표가 아닌 것

- 코드 실행 API(query, batch, jupyter)를 v2 에 남길지: BEP-1086 에서 다룹니다.
- 파일 작업, 프로세스 감시, node agent 의 exec 호출: node agent 가 맡습니다.
- image volume 으로 마운트하는 주입: 후속으로 다룹니다.
- 활동 기록, 앱 접근, 터널: BEP-1092 에서 다룹니다.
- 가속기 장치 부착: BEP-1091 에서 다룹니다.
- 앱 process 의 재기동 감시: 첫 릴리스에서 제외합니다.
- 커널 안 사이드카: 노드 IP 에 도달하지 못하는 구성이 실제로 생기는 경우에 다룹니다.

## 설계

### entrypoint 의 역할

![entrypoint 의 시작 순서](BEP-1090/entrypoint-flow.ko.svg)

entrypoint 는 컨테이너가 시작할 때 한 번 실행하고, exec 후에는 프로세스에서 사라집니다. 이미지의 `useradd`, `su-exec`, 쉘 같은 도구를 사용하지 않으므로 Lablup 이 만들지 않은 이미지에서도 같은 순서로 동작합니다. 통신하는 서버가 없으므로 Python runner 의 ZMQ 소켓은 두지 않습니다.

| 단계 | 내용 |
|---|---|
| uid, gid | uid, gid, 추가 gid 를 맞추고 홈과 dotfiles 를 준비 |
| 환경, bootstrap | 환경 변수를 설정하고 bootstrap 스크립트를 실행 |
| 앱 기동 | service-def 의 내장 앱(sshd, ttyd)을 백그라운드로 기동 |
| exec | 사용자 command 로 exec, model service 는 service 앱으로 exec |

### 주입 방식

![entrypoint 주입 방식](BEP-1090/injection.ko.svg)

entrypoint 와 내장 앱 바이너리(ttyd, dropbear)는 도구 번들로 묶어 커널에 넣습니다. bare-metal 은 node agent 가 번들 디렉터리를 bind mount 하고 컨테이너 생성 때 entrypoint 를 지정합니다. Kubernetes 는 사이드카를 두지 않고 initContainer 가 번들을 emptyDir 에 복사하며.

| 환경 | 방식 |
|---|---|
| bare-metal | node agent 의 bind mount 와 entrypoint 지정 |
| Kubernetes | initContainer, emptyDir, Pod command 에서 entrypoint 호출 |

기각한 대안: Kubernetes 사이드카. Job 이 끝날 때 사이드카 때문에 Pod 가 끝나지 않고 리소스 부담이 있습니다.

### 이동한 역할

![상주 runner 의 역할 이동](BEP-1090/moved-roles.ko.svg)

앱 트래픽이 entrypoint 를 지나지 않으므로 entrypoint 는 연결을 보지 않습니다.

| 역할 | 맡는 곳 |
|---|---|
| 활동 보고 | Envoy 접근 기록(BEP-1092) |
| 파일 작업 | node agent |
| 코드 실행 | 유지하는 경우 node agent exec, API 는 BEP-1086 |
| 프로세스 감시, OOM, 신호 | container runtime 과 node agent, Kubernetes 는 kubelet 이벤트 |
| model service health | Kubernetes 는 readinessProbe, bare-metal 은 agent 의 HTTP probe |
| WebSocket 터널 | Envoy 와 agent gateway(BEP-1092) |

## 영향

- node agent: 번들 디렉터리 mount 와 entrypoint 지정이 컨테이너 생성에 추가됩니다.
- Kubernetes: 코드 실행을 유지하는 경우 worker 에 `pods/exec` RBAC 가 추가됩니다.
- 이미지: Lablup 이 만들지 않은 이미지도 도구 번들만 있으면 시작합니다.

## 구현 순서

1. entrypoint(이슈 미정): uid, bootstrap, 앱 기동, exec 가 동작하는 정적 바이너리
2. bare-metal 주입(이슈 미정): node agent 가 번들을 mount 하고 커널이 entrypoint 로 시작
3. Kubernetes 주입(이슈 미정): initContainer 로 같은 entrypoint 가 Pod 에서 시작

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1086 v2 API, BEP-1089 agent gateway 와 node agent 계약
- BEP-1091 v2 가속기 plugin, BEP-1092 v2 앱 접근
