# v2 Kernel Entrypoint

## 목표

커널마다 상주하는 정적 Go kernel entrypoint 가 시작 설정, 앱 시작과 중지, 커널의 명령 실행을 맡습니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 커널 시작 설정 | 일부. uid, gid, bootstrap, 준비 완료가 있고 sshd 는 없음(`internal/kernelentrypoint/app/`) | uid, gid, bootstrap, sshd 기동 후 준비 완료를 알림 | BAI-1728 |
| 앱 시작과 중지 | 일부. api 의 요청 기록과 Kubernetes 의 `pods/exec` 전달이 있고 bare-metal 의 전달은 없음(`internal/store/api/session/apprequest.go`, `internal/runtime/kubernetes/appexec.go`) | 앱 시작 요청으로 앱이 뜨고, 죽은 앱은 다음 시작 요청 때 다시 뜸 | BAI-1728 |
| 커널의 명령 | 시작 명령과 이미지의 명령을 자식으로 실행(`internal/kernelentrypoint/app/command.go`) | 명령이 자식 프로세스로 실행되고 batch 와 replica 의 종료 코드가 세션 결과에 반영 | BAI-1728 |
| bare-metal 과 Kubernetes 주입 | 일부. Kubernetes 는 entrypoint 이미지를 설정한 실행 환경에 주입하고 bare-metal runtime 은 없음(`internal/runtime/kubernetes/pod.go`) | 두 runtime 에서 같은 바이너리로 커널이 시작 | BAI-1728 |

## 목표가 아닌 것

- 코드 실행(ipykernel 연결, 변수 유지, 입력 대기, interrupt): 후속 단계에서 다룹니다.
- jail, ssh-agent: 후속으로 다룹니다.
- 코드 실행 API 를 v2 에 남길지: BEP-1086 에서 다룹니다.
- 자동완성, OOM 진단 로그: v2 에 두지 않습니다.
- 앱 접근과 마지막 접근 기록: BEP-1092 에서 다룹니다.
- 가속기 장치 부착: BEP-1091 에서 다룹니다.
- image volume 으로 마운트하는 주입: 후속으로 다룹니다.

## 설계

### 시작과 수명

![kernel entrypoint 의 시작과 수명](BEP-1090/entrypoint-flow.ko.svg)

kernel entrypoint 는 컨테이너 entrypoint 로 지정되고, 이미지의 ENTRYPOINT 와 CMD 를 실행하는 커널은 그 명령을 `--` 뒤의 인자로 받습니다. root 로 시작 설정을 한 번 하고 사용자 uid 로 권한을 내린 후 컨테이너가 끝날 때까지 상주합니다. 이미지의 `useradd`, `su-exec` 를 사용하지 않고, 이미지의 쉘은 `bootstrap.sh`, 시작 명령, ttyd 터미널, 쉘로 실행하는 service-def 명령에 사용합니다.

| 단계 | 내용 |
|---|---|
| 시작 설정 | root 로 mount 대상의 소유자와 mode 를 확인(다르면 시작 거부, BEP-1099), 사용자, 그룹, 추가 gid, 홈을 준비, 이미지 `bootstrap.sh` 의 환경 변수를 받음 |
| 권한 내림 | 사용자 uid 와 gid 로 자신을 다시 실행 |
| 준비 | 사용자 `bootstrap.sh` 실행, sshd 기동, 요청 소켓과 준비 확인 포트를 연 후 준비 완료 |
| 상주 | 앱 시작과 중지 요청 처리, 커널의 명령 실행 |
| 종료 | SIGTERM 을 받으면 자식에 신호를 전달하고 정리한 후 종료 |

| 자식 프로세스 | 규칙 |
|---|---|
| 모두 | kernel entrypoint 의 자식으로 실행하고, 끝난 자식을 거둠(Kubernetes 의 PID 1 포함) |
| 앱 | 시작 요청 때 기동하고 포트가 열릴 때까지 기다림. 내장 ttyd 는 번들의 바이너리를, 그 밖은 service-def 의 준비 동작 후 명령을 실행 |
| 커널의 명령 | 시작 명령은 `/home/work` 에서 `/bin/sh -c` 로, 이미지의 ENTRYPOINT 와 CMD 는 이미지의 작업 디렉터리에서 셸 없이 실행. 시작 명령이 있으면 이미지의 명령은 실행하지 않음 |
| batch 세션 | 시작 명령이 필수. 명령이 끝나면 kernel entrypoint 가 같은 종료 코드로 끝나고, 컨테이너 종료 코드가 세션 성공, 실패가 됨 |
| deployment 의 replica | 시작 명령(모델 정의)이 없으면 이미지의 명령을 실행하고, 명령이 끝나면 같은 종료 코드로 끝남 |
| interactive 세션 | 시작 명령이 있으면 실행하고, 없으면 생성할 때 선택한 경우 이미지의 명령을 실행. 명령이 끝나도 커널은 유지 |

### 주입

![kernel entrypoint 주입](BEP-1090/injection.ko.svg)

kernel entrypoint 와 내장 앱 바이너리(ttyd, dropbear, sftp-server)는 정적 바이너리 번들로 묶어 읽기 전용으로 넣습니다. 이미지에 Python 과 ipykernel 이 없어도 커널이 시작합니다.

| 환경 | 방식 |
|---|---|
| bare-metal | node agent 가 번들 디렉터리를 ro bind mount 하고 컨테이너 생성 때 entrypoint 로 지정 |
| Kubernetes | initContainer 가 번들을 emptyDir 에 복사하고 Pod command 에서 kernel entrypoint 를 호출 |

기각한 대안: sidecar. 별도 rootfs 라 사용자 이미지의 파일과 라이브러리로 앱과 명령을 띄울 수 없고, bare-metal 은 커널마다 컨테이너가 하나 더 생깁니다.

기각한 대안: 시작 때만 실행하고 사용자 command 로 exec 하는 entrypoint. 앱을 요청 때 띄우고 자식의 종료를 아는 프로세스가 컨테이너 안에 남지 않습니다.

### 요청 경로

![앱 시작 요청 경로](BEP-1090/request-path.ko.svg)

앱 시작과 중지는 api 가 main 커널의 요청 row 로 기록하고 worker 가 kernel entrypoint 에 전달하며, client 는 그 row 를 query polling 으로 조회합니다. Kubernetes 는 worker 가 `pods/exec` 로 Pod 안의 `app start <이름>`, `app stop <이름>` 명령을 실행하고(BEP-1099), bare-metal 은 api 터널(BEP-1089), agent gateway, node agent 를 거쳐 커널마다 bind mount 한 unix socket 으로 전달합니다. socket 의 요청은 HTTP 와 JSON 이고, 떠 있는 커널의 이전 바이너리와 맞도록 socket 의 `/v1` 경로와 `app` 명령의 인자, 입력과 결과 JSON, 종료 코드를 호환되게 유지합니다.

| 요청 | 내용 |
|---|---|
| 앱 시작 | 앱 이름, 인자, 환경 변수. 포트가 열리면 성공, 떠 있는 앱은 그대로 성공 |
| 앱 중지 | 앱 이름. 실행 중이 아닌 앱도 성공 |
| 앱 목록 | 떠 있는 앱 |

| 항목 | 규칙 |
|---|---|
| 인증 | socket 은 파일 권한. Kubernetes 의 `pods/exec` 는 Manager worker 의 ServiceAccount 권한(BEP-1099)이고 Pod 의 포트와 토큰은 없음 |
| 인자와 환경 변수 | `app start` 의 표준 입력으로 전달하고 명령줄에 넣지 않음 |
| 실패 | 앱의 실패, 끝난 커널, kernel entrypoint 가 없는 커널은 요청 실패. 연결 실패와 시간 초과는 간격을 늘려 다시 시도하고 상한 시간이 지나면 실패 |

기각한 대안: api 가 요청 안에서 직접 전달. BEP-1086 의 요청 안 외부 호출 금지를 깹니다.

기각한 대안: kernel entrypoint 가 앱 포트를 열고 첫 연결 때 앱을 띄워 중계. 앱 트래픽이 kernel entrypoint 를 지납니다.

기각한 대안: 커널 시작 때 모든 앱 기동. 사용하지 않는 앱이 자원을 차지하고 시작 요청의 인자와 환경 변수를 받지 못합니다.

### 맡지 않는 일

![kernel entrypoint 밖에서 맡는 역할](BEP-1090/moved-roles.ko.svg)

main 의 kernel runner 가 하던 일 중 아래는 다른 컴포넌트가 맡고, kernel entrypoint 는 앱 트래픽과 연결을 보지 않습니다.

| 역할 | 맡는 곳 |
|---|---|
| 활동 보고, 마지막 접근 | Envoy 접근 기록(BEP-1092) |
| 파일 목록과 전송 | Storage Proxy |
| 프로세스 감시, OOM | container runtime 과 node agent, Kubernetes 는 kubelet 이벤트 |
| model service health | Kubernetes 는 readinessProbe, bare-metal 은 node agent 의 HTTP probe |
| 코드 실행 | 후속 단계에서 kernel entrypoint 가 ipykernel 에 연결 |

## 영향

- node agent: 번들 mount, entrypoint 지정, 커널마다 요청 socket 이 컨테이너 생성에 추가됩니다.
- Kubernetes: Pod 에 initContainer, emptyDir, probe 가 추가되고 `pods/exec` 권한이 필요합니다.
- WebUI: 앱 시작이 의도 기록 후 상태를 polling 으로 확인하는 흐름으로 바뀝니다.
- CLI, SDK: 첫 릴리스에서 `session execute` 가 동작하지 않습니다.
- 이미지: Python, ipykernel, `su-exec`, `useradd` 가 없어도 커널이 시작합니다.

## 구현 순서

1. kernel entrypoint(이슈 미정): 시작 설정, 앱 시작과 중지, 명령 실행, 자식 정리가 동작하는 정적 바이너리
2. bare-metal 주입(이슈 미정): node agent 가 번들과 socket 을 mount 하고 앱 요청을 전달
3. Kubernetes 주입(이슈 미정): 같은 바이너리가 Pod 에서 시작하고 worker 가 `pods/exec` 로 앱 요청을 전달

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1086 v2 API, BEP-1087 v2 worker
- BEP-1089 v2 Gateway 와 Node Agent 계약, BEP-1091 가속기 plugin, BEP-1092 앱 접근
- BEP-1099 v2 Kubernetes runtime
- main 의 kernel runner: `src/ai/backend/kernel/`, `src/ai/backend/runner/`
