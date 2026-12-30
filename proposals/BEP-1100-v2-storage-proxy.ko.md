# v2 Storage Proxy

## 목표

v2 Storage Proxy 가 요청을 받는 권한 없는 Storage Proxy api 와 들어오는 연결 없이 권한이 필요한 작업을 맡는 Storage Proxy worker 로 나뉘어, Kubernetes 와 bare-metal 에서 같은 동작으로 vfolder 를 생성, 삭제하고 커널 mount 경로와 파일 전송을 제공하며, 모든 프로세스가 같은 파일 소유자 규칙을 따릅니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| api 와 worker 분리 | Go Storage Proxy 가 없음(`cmd/` 는 `manager`, `worker` 만) | 두 바이너리가 따로 기동하고 `service_catalog` 에 등록 | BAI-1014 |
| folder 작업 | Manager worker 가 `vfoldermachine.NewFake()` 를 사용(`internal/worker/app/machine_vfolder.go`) | Manager worker 가 Storage Proxy 로 vfolder 를 생성, 클론, 삭제 | BAI-1014 |
| mount 경로 | 커널 요청의 mount 에 vfolder id 만 있음(`internal/domain/session/runtime.go`) | 두 runtime 이 vfolder row 의 같은 상대 경로로 vfolder 를 붙임 | BAI-1014 |
| 파일 요청 | 파일 토큰을 받는 Go 경로가 없음 | client 가 Manager api 가 서명한 파일 토큰으로 업로드, 다운로드, 목록, 변경 | BAI-1014 |
| 파일 소유자와 정리 | Go Storage Proxy 가 없음(`cmd/`) | 업로드한 파일을 커널이 수정하고, 커널이 권한을 뺀 파일이 있어도 purge 가 끝남 | BAI-1014 |

## 목표가 아닌 것

- volume 구현마다의 quota 와 도구: 구현 순서의 backend 단계에서 정합니다.
- volume 설정의 DB 이관: 첫 릴리스는 Storage Proxy 설정 파일이고 BEP-1096 의 후속입니다.
- 원격 사이트 Storage Proxy api 의 client 주소 노출: BEP-1092 의 Envoy 경로를 사용하는 후속입니다.
- SFTP, filebrowser 세션: BEP-1092 의 포트 모드를 따릅니다.
- Kerberos(`sec=krb5`) NFS export, Pod user namespace 와 idmapped mount: 지원하지 않습니다.
- artifact 저장소(object storage)의 presigned URL: artifact 관련 후속 BEP 를 따릅니다.
- 기존 storage 의 import 와 고객사 권한을 유지하는 volume, unmanaged vfolder: 후속 BEP 에서 다룹니다.

## 설계

### 관심사와 연결

![Storage Proxy 의 구성 요소와 연결 방향](BEP-1100/components.ko.svg)

![Storage Proxy api 의 등록](BEP-1100/requests-registration.ko.svg)

Storage Proxy 는 커널 실행 환경과 분리된 storage 옆에 두고, 요청을 받는 권한 없는 Storage Proxy api 와 들어오는 연결 없이 권한 작업을 하는 Storage Proxy worker 두 바이너리로 실행합니다. Storage Proxy 에 요청하는 쪽은 Manager worker 와 client 이고, Manager api 와 session Machine 은 Storage Proxy 에 요청하지 않습니다. Storage Proxy worker 는 Manager worker 가 요청 본문 전체에 worker 키의 HMAC 을 붙인 요청만 실행하므로, Storage Proxy api 는 요청을 만들거나 변경할 수 없고 Manager api 는 Manager 가 허용하는 요청 row 로만 작업을 일으킵니다.

| 관심사 | 요청하는 쪽 | 실행 | 결과 |
|---|---|---|---|
| vfolder 의 생성, 클론, 삭제 | vfolder Machine 의 Action | Storage Proxy worker | 관측으로 vfolder 의 Step 이 전이. 상대 경로는 vfolder row |
| 사용자 디렉터리 | api 가 세션 생성 요청에서 row 기록, 사용자 디렉터리 Machine 의 Action | Storage Proxy worker | 관측으로 사용자 디렉터리 row 가 전이 |
| 세션의 mount | session Machine | Storage Proxy 호출 없음 | vfolder row 와 사용자 디렉터리 row 를 읽어 커널 요청을 채움 |
| 사용자의 파일 접근 | client. Manager api 가 파일 토큰 발급 | Storage Proxy api | 바로 응답 |
| group 권한이 없는 파일의 삭제, 권한 복구 | api 가 요청 row 기록, Manager worker 가 요청 | Storage Proxy worker | 관측으로 요청 row 가 전이 |
| 사용량 | Manager worker 의 주기 작업이 `RefreshUsage` 요청 | Storage Proxy worker | quota scope 의 사용량 |
| 등록과 키 | Storage Proxy api 가 Manager api 로 | Manager api | Storage Proxy row, 파일 토큰 키 |

| 연결 | 인증 |
|---|---|
| client → Storage Proxy api | Manager api 가 Storage Proxy 별 키로 서명한 파일 토큰(BEP-1093). 사용자용 listener |
| Manager worker → Storage Proxy api | 컴포넌트 토큰과 작업 요청마다 worker 키의 HMAC. 사용자용과 다른 listener. 원격, NAT 사이트는 설치가 경로를 준비 |
| Storage Proxy api, worker 사이 | 연결 없음. volume 의 `.bai/` 에 api 가 요청 파일, Storage Proxy worker 가 상태 파일을 씀 |
| Storage Proxy api → Manager api | 등록과 파일 토큰 키 받기(BEP-1093). Storage Proxy 의 유일한 나가는 연결 |
| 커널 → storage | Storage Proxy 를 거치지 않음. bare-metal 은 bind, Kubernetes 는 PVC(BEP-1099) |
| worker 키 | Storage Proxy 마다 파일 토큰 키와 다른 대칭 키이고 Manager worker 와 Storage Proxy worker 만 가짐. Manager 는 Manager worker 설정에만 있는 키로 암호화해 두고, api 의 DB role 은 그 column 을 조회하지 못함. Storage Proxy 는 설치 때 Storage Proxy worker 만 읽는 파일. 교체는 버전이 증가하는 새 키를 현재 키에서 HKDF 로 나눈 키로 암호화하고 HMAC 을 붙여 Storage Proxy api 가 전달하며, 낮은 버전은 거부. 유출에서의 회복은 설치 파일 재배포 |
| 배치 | Storage Proxy api 와 worker 는 같은 호스트나 같은 Pod. volume 을 mount 한 호스트, 또는 같은 PVC 를 붙인 Pod 를 커널과 다른 namespace 에 둠 |

기각한 대안: 한 프로세스(Python 방식). 사용자 요청을 받는 프로세스가 정리 권한을 함께 가집니다.
기각한 대안: Storage Proxy worker 가 Manager api 에 터널을 열고 api 가 중계. 사용자 요청을 받는 Manager api 가 storage 작업 경로를 가집니다.
기각한 대안: 파일 토큰 키 하나로 작업 요청도 서명. 그 키로 검증하는 Storage Proxy api 가 Storage Proxy worker 가 받을 요청을 위조할 수 있습니다.
기각한 대안: 비대칭 서명. NIST IR 8547 의 RSA, ECDSA, EdDSA 일정과 ML-DSA 서명 길이 때문에 BEP-1093 이 기각했습니다.

### vfolder 와 사용자 디렉터리

![vfolder 와 사용자 디렉터리의 상태 전이](BEP-1100/transitions.ko.svg)

![vfolder Machine 의 요청](BEP-1100/operations.ko.svg)

![session Machine 의 요청](BEP-1100/requests-session.ko.svg)

![사용량 주기 작업의 요청](BEP-1100/requests-usage.ko.svg)

vfolder Machine 의 Step 은 DB 의 값(관측, purge 요청)만 읽어 전이하고, Action 은 상태마다 Storage Proxy api 에 작업을 요청하거나 다시 조회해 응답을 관측으로 기록하며 state 를 변경하지 않습니다. Storage Proxy api 는 요청을 요청 파일로 남기고 Storage Proxy worker 가 HMAC 을 검증해 실행한 뒤 상태 파일을 쓰므로, 두 프로세스를 다시 시작해도 작업이 남습니다. 세션은 Storage Proxy 를 호출하지 않고 vfolder row 의 상대 경로와 사용자 디렉터리 row 를 읽습니다.

| Step, Action | 규칙 |
|---|---|
| `create_folder`, `clone_folder`, `purge_folder` | Action. `CreateFolder`, `CloneFolder`, `PurgeFolder` 를 요청. delete 는 API 의 soft delete 에만 씀. 작업 id `<작업>:<vfolder id>` 로 멱등. vfolder 경로는 Storage Proxy worker 가 정하고 생성과 클론의 `succeeded` 가 상대 경로를 가짐. purge 는 깊이 제한이 없고 vfolder 안의 어떤 디렉터리도 mount point 가 아니라고 가정하며, 여러 번 연속으로 아무것도 삭제하지 못하면 `purge_stalled` 로 실패. group 읽기가 없는 항목이 하나라도 있으면 클론 전체가 `permission_denied` 로 실패하고, 사용자가 `RepairGroupAccess` 로 권한을 복구한 뒤 다시 요청 |
| `poll_create`, `poll_purge` | Action. `running` 인 작업을 `ListOperations` 로 다시 조회해 관측에 기록. 모르는 id 는 응답에 없음 |
| `finish_create`, `fail_create`, `begin_purge`, `purge` | Step. 작업의 관측과 purge 요청으로 전이. Storage Proxy 에 연결하지 못한 요청은 같은 상태에서 다시 시도 |
| 사용자 디렉터리 row | project `.local` 의 사용자마다 vfolder 의 field 이고 kernel 처럼 field 의 Machine 이 맡음. api 가 세션 생성 요청에서 vfolder 가 `ready` 인 경우 같은 transaction 에서 row 가 없으면 `creating` 으로, 소유자 불일치가 아닌 `failed` 면 전이 `reset` 으로 `creating` 으로 기록. Action `create_user_directory`, `poll_user_directory` 가 `CreateUserDirectory` 를 요청하고 Step `finish`, `fail` 이 관측으로 `ready`, `failed`. `CreateUserDirectory` 는 디렉터리가 있으면 mode 를 검사해 맞추고, root 소유(kubelet 이 만든 `subPath`)면 내용을 두고 소유자를 사용자로 변경하고, 그 밖의 소유자가 다르면(uid 변경) `failed` 이며 운영자가 처리. `reset`(`failed`, `ready` → `creating`)은 api 와 session 의 `kernel_terminated` 가 사용하고, 되돌린 row 는 다음 시도 번호로 요청. vfolder 의 `purge` 는 끝나지 않은 사용자 디렉터리 작업이 없을 때 전이. 경로는 `<vfolder 경로>.users/<사용자 id>`(상위는 Storage Proxy worker 소유 0755, 같은 quota scope), 사용자 uid, 0700. vfolder 의 `PurgeFolder` 가 함께 삭제하고 `CloneFolder` 는 복사하지 않음. project 를 떠난 사용자의 디렉터리도 vfolder 삭제까지 남음 |
| 세션의 mount | session 의 `create_kernels` 는 사용자 디렉터리 row 가 `ready` 인 세션만 요청. row 의 `failed` 는 session `fail` 의 조건. 사용자 디렉터리의 대상 불일치로 끝난 커널은 `kernel_terminated` 가 row 를 `creating` 으로 되돌림(BEP-1099) |
| `RefreshUsage` | Manager worker 의 주기 작업이 `Options` 의 주기(기본 5분)와 다시 계산 요청으로 volume 마다 요청. vfolder Machine 의 lease 아래에서 실행. 작업 id `refresh_usage:<volume 이름>:<요청 시각>` 는 volume row 에 기록. volume 마다 끝나지 않은 작업은 하나이고, 이전 작업이 끝나지 않았으면 Manager worker 가 요청하지 않으며 Storage Proxy worker 는 같은 volume 의 요청이 여럿이면 가장 최근 요청만 실행. Storage Proxy worker 가 volume 에 한 번 계산(XFS 는 `xfs_quota report`, CephFS 는 `ceph.dir.rbytes`, NetApp 등은 목록 API)하고 사용량 파일 하나를 rename 으로 교체. quota 가 없는 vfs 는 quota scope 디렉터리를 링크를 따라가지 않고 걸어 계산하고, 한도보다 깊이 중첩된 vfolder 는 한도까지만 셈. 결과는 quota scope 단위이고 vfolder 단위 값은 디렉터리 값이 있는 storage(CephFS)만. Storage Proxy worker 는 사용량 파일에 worker key 로 서명(작업 상태 파일과 다른 context, quota scope 최대 100,000개, 8 MiB)하고, Storage Proxy api 가 `GET /v1/usage` 로 파일을 그대로 전달. Manager worker 는 작업이 성공하면 읽어 서명을 확인하고, quota scope 마다의 사용량 row(byte)에 바뀐 값만 갱신하며 결과에 없는 row 는 삭제. 계산 시각은 volume row 에 두고, 저장한 시각보다 새로운 결과만 반영하고, Manager worker 의 시계보다 허용 오차(`Options`, 기본 1분) 넘게 앞선 계산 시각의 결과는 거부. 관측과 history 에 쌓지 않음. 다시 요청할 작업(다시 시도로 풀리는 실패, 사라지거나 응답을 못 받은 요청)은 작업 기록을 유지하고 같은 작업 id 의 다음 시도로 요청. `superseded` 는 작업 기록을 삭제하고 새 작업 id 로 요청. Storage Proxy worker 는 volume 의 lock 을 얻은 직후 남은 `running` 상태를 `interrupted` 의 `failed` 로 기록. 한도는 생성 요청의 `MaxQuotaScopeSize` |
| 생존 | Storage Proxy worker 가 heartbeat 파일을 갱신하고 Storage Proxy api 가 응답에 포함. heartbeat 가 멈춘 작업은 heartbeat 가 돌아온 후 Manager worker 가 다음 시도 번호로 다시 요청 |

| 요청 파일 | 규칙 |
|---|---|
| 디렉터리 | `.bai/` 와 `requests/` 는 Storage Proxy worker 소유. `requests/` 는 api 전용 gid, 1770 이라 Storage Proxy api 가 만들고 Storage Proxy worker 가 지움. `state/` 는 Storage Proxy worker 만 씀. volume 이 가득 차도 삭제를 요청하도록 `.bai/` 의 공간을 backend 마다 확보(XFS project quota, CephFS quota, NFS 는 운영자) |
| 요청 | 이름 `<작업 id>.<시도 번호>`, exclusive create. HMAC 은 정규화한 요청 본문 전체(작업 종류, vfolder id, quota scope, 클론 원본, 한도, 경로, 요청자 uid, 시도 번호, 만료, Storage Proxy id)를 묶음. 만료는 상태 파일의 보관 기간보다 짧음. `failed` 나 lease 가 끊긴 작업의 다시 요청은 Manager worker 가 다음 시도 번호로 함 |
| 검증 | Storage Proxy worker 가 `O_NOFOLLOW`, 일반 파일, 소유자 api uid, 크기 상한, 엄격한 JSON, HMAC, 만료를 확인한 뒤 실행 |
| claim | `state/<작업 id>.<시도 번호>` 의 exclusive create 로 Storage Proxy worker 하나만 실행. `running` 은 lease 를 갱신하고 시각은 `utimes(NULL)` 후 다시 읽은 NFS 서버의 mtime. 시도마다 임시 대상에 기록하고 claim 을 다시 확인한 뒤 rename 으로 확정. claim 직후 요청 만료를 다시 확인하여 만료된 요청은 실행하지 않고 상태를 오류 코드 `expired` 의 `failed` 로 변경하며 다음 시도가 이어받음. volume 하나는 Storage Proxy worker 하나가 맡고 `.bai/worker.lock` 에 exclusive `flock` 을 잡으며 두 번째 worker 는 기동 때 실패. NFSv3 는 NLM 이 필요(`nolock`, `local_lock` 금지)하고 NFSv4 는 lease 가 만료되면 잠금을 잃음 |
| 지연, 쌓임 | Storage Proxy worker 가 `requests/` 를 주기적으로 읽고 동시 실행 수 상한(`Options`) 안에서 실행. claim 전에 만료가 지난 요청은 실행하지 않고 삭제. Manager worker 는 같은 작업 id 의 끝나지 않은 작업이 있으면 새 시도를 요청하지 않음. NFS attribute cache 때문에 Storage Proxy api 와 worker 는 같은 호스트에 둠 |
| 정리 | 끝난 요청과 상태 파일은 Manager 가 기록한 뒤 보관 기간이 지나면 Storage Proxy worker 가 삭제 |

기각한 대안: Storage Proxy api 와 worker 사이 unix socket. Storage Proxy worker 에 들어오는 경로가 생기고 요청 상태가 메모리에 있습니다.
기각한 대안: 커널 생성마다 Storage Proxy 에 mount 경로 요청(Python `folder/mount`). 커널 생성이 Storage Proxy 의 연결과 응답 시간에 묶입니다.
기각한 대안: Storage Proxy worker 의 timer 로 사용량 계산. 주기가 Storage Proxy 설정에 있고 Manager 가 바로 다시 계산하게 할 수 없습니다.
기각한 대안: kubelet 의 volume 지표. volume 루트 PVC 의 `subPath` 는 volume 전체 값만 주고, Pod 가 마운트한 동안만 나옵니다.
기각한 대안: vfolder 마다 PVC. quota scope 는 vfolder 여러 개의 합이라 대응하지 않고, bare-metal 에 같은 경로가 없습니다.

### 사용자의 파일 접근, group 권한이 없는 파일의 삭제와 권한 복구

![client 의 요청](BEP-1100/requests-client.ko.svg)

![파일 토큰과 업로드](BEP-1100/file-token.ko.svg)

![group 권한이 없는 파일의 삭제, 권한 복구 요청](BEP-1100/cleanup.ko.svg)

Manager api 가 권한을 판정하고 Storage Proxy 별 키로 서명한 파일 토큰을 client 에 주면, client 는 Storage Proxy api 에 직접 요청합니다(BEP-1086, BEP-1093). 토큰을 query 로도 받아 브라우저 링크로 쓰는 presigned URL 형태가 되고, api 는 키로 검증하므로 replica 사이에 토큰 상태가 없습니다. 업로드 상태는 Valkey 대신 vfolder 와 같은 quota scope 의 staging 파일입니다.

| 요청 | 규칙 |
|---|---|
| 업로드 | tus. upload id 는 추측할 수 없는 값이고 vfolder, 사용자에 묶임. staging 은 vfolder 밖, 같은 quota scope 안의 관리 디렉터리. 다 받으면 rename |
| 다운로드 | 파일 하나는 `Range` 지원. 디렉터리와 여러 파일은 zip stream, `Range` 없음 |
| 목록, mkdir, rename, 삭제 | 토큰의 경로 prefix 와 허용 동작 안에서만. 모든 경로를 vfolder root 의 dirfd 기준 `openat2` 로 엶 |
| group 권한이 없는 파일 | group 읽기, 쓰기가 없는 파일과 디렉터리는 `permission_denied`. 자동으로 권한을 변경하지 않음 |
| 그 파일의 삭제, 권한 복구 | client 가 Manager api 에 삭제나 group 권한 복구를 요청하면 api 가 요청 row 를 기록하고, Manager worker 가 `DeletePath`, `RepairGroupAccess` 를 요청해 관측으로 요청 row 를 전이. Storage Proxy worker 는 요청의 vfolder, 경로 안에서만 실행. 권한 복구는 요청자 uid 소유 항목만 재귀로 파일 g+rw, 디렉터리 g+rwxs 이고 나머지는 결과에 목록으로 |
| 파일 읽기 | model definition 처럼 reconcile 에 필요한 파일(BEP-1086). 크기 상한 |
| 응답 헤더 | `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, `CSP: sandbox`, `Referrer-Policy: no-referrer`. CORS 는 WebUI origin |

| 항목 | 규칙 |
|---|---|
| offset | open 후 `fstat` 한 staging 크기. PATCH 응답 전 `fsync`. `Upload-Offset` 이 다르면 409 |
| 동시 업로드 | 같은 upload id 의 PATCH 는 staging 의 `fcntl` 잠금으로 하나만. 프로세스가 죽으면 잠금이 풀림 |
| 재개 | 토큰이 만료되면 client 가 같은 upload id 의 토큰을 다시 받음. 방치된 staging 은 보관 기간 후 Storage Proxy worker 가 정리 |
| 해지, 주소 | 만료 전 해지 없음, op 별 TTL(BEP-1086). 서명 키 교체로 한꺼번에 무효. query 토큰은 access log 에서 가림 |

기각한 대안: 파일 전송을 Manager api 가 중계. 파일 데이터가 Manager 를 거쳐 network 와 메모리를 차지합니다.
기각한 대안: Storage Proxy api 에 root 나 `CAP_DAC_OVERRIDE`. root_squash 에서 효과가 없고 업로드한 파일이 root 소유가 되며, HTTP 처리 결함이 호스트 탈취로 이어집니다.
기각한 대안: Storage Proxy worker 가 사용자 파일의 fd 를 api 에 전달(OpenSSH privsep). 생성과 rename 권한은 fd 로 전달할 수 없습니다.

### 파일 소유자와 권한

![파일 소유자와 정리](BEP-1100/ownership.ko.svg)

커널은 사용자 uid 와 main gid = data gid 로 실행하므로, 커널이 어디서 만들어 옮긴 파일도 data gid 를 갖고 Storage Proxy 와 파일 group 권한으로 공유합니다. 커널의 umask 0002 와 디렉터리 setgid 는 편의이고, 사용자가 group 쓰기를 뺀 파일(`chmod`, `mkstemp`, 압축 해제)은 Storage Proxy worker 의 정리가 처리합니다. Storage Proxy worker 의 `CAP_SETUID` 는 root 에 준하는 권한이라, 얻는 것은 network 에 노출되지 않고 HMAC 을 검증한 요청만 받는 좁은 interface 와 root_squash export 에서의 동작입니다.

| 대상 | 규칙 |
|---|---|
| data gid | 설치마다 하나. NFS 는 numeric id 와 client gid 목록 사용(`manage-gids` 끔). 커널 사이는 mount 격리로 나뉨 |
| 커널 | 사용자 uid, main gid = data gid, 사용자 main gid 는 supplementary. kernel entrypoint 가 root 로 시작해 권한을 내리고 umask 0002 |
| 디렉터리 | vfolder root 는 Storage Proxy worker uid, data gid, 2775 이고 조상은 Storage Proxy worker 소유 0755. Storage Proxy api 가 만드는 파일은 0664, 디렉터리 2775. `FolderRequest.Mode` 는 없앰 |
| 정리 | 위에서 아래로, 권한 없는 디렉터리를 그 소유자 uid 의 일회성 자식 프로세스가 `u+rwx,g+rwx` 로 엶. 삭제는 Storage Proxy worker 가 `unlinkat`, sticky 디렉터리 안은 항목 소유자의 자식 프로세스. 파일에는 chmod 하지 않음 |
| 허용 uid | resource policy 의 컨테이너 uid 범위와 export 의 anonymous uid. uid 0 과 범위 밖은 작업 `failed`, 운영자 처리 |
| 경로 | 정리, 클론, 업로드 모두 dirfd 기준 `openat2(RESOLVE_BENEATH\|RESOLVE_NO_SYMLINKS\|RESOLVE_NO_XDEV)` |
| mount 경로 | volume root 기준 상대 경로이고 규칙은 volume 구현이 가짐. bare-metal 은 node agent 가 `openat2(RESOLVE_BENEATH\|RESOLVE_NO_SYMLINKS)` 로 연 fd 로 bind, Kubernetes 는 PVC `subPath`(BEP-1099) |

| 프로세스 | 권한 |
|---|---|
| Storage Proxy api | api 전용 uid, data gid, api 전용 gid. capability 없음. worker 키 없음. 관리 디렉터리 중 `requests/` 와 staging 만 씀 |
| Storage Proxy worker | 전용 uid, 들어오는 연결 없음. `CAP_SETUID`, `CAP_SETGID`(자식 프로세스 생성). local XFS, CephFS 는 `CAP_DAC_OVERRIDE`, `CAP_FOWNER` 로 대신하고, quota 도구 권한은 backend 마다. Landlock 으로 volume 아래만 |

기각한 대안: root watcher(Python). 인증 없는 IPC 가 임의 경로를 받고, root_squash 에서는 root 가 `nobody` 가 됩니다.
기각한 대안: Storage Proxy worker 안에서 thread 의 fsuid 전환. Go 의 thread 공유로 다른 goroutine 이 그 uid 로 동작할 수 있습니다.
기각한 대안: 커널 Pod 의 `fsGroup`. kubelet 이 공유 volume 전체의 소유자를 재귀로 변경합니다.

## 영향

- BEP-1084, BEP-1089: Storage Proxy 를 api, worker 로 나누고 보고 row 와 터널을 삭제합니다.
- BEP-1086: 파일 토큰의 새 op, 권한 복구, 세션 생성의 사용자 디렉터리 row 를 추가합니다.
- BEP-1086, WebUI: 사용량은 quota scope 단위이고 vfolder 단위는 CephFS 만입니다.
- BEP-1087: 사용자 디렉터리 Machine, 사용량 주기 작업, 작업 관측 기록을 추가합니다.
- BEP-1090: kernel entrypoint 가 main gid = data gid, umask 0002 로 사용자 프로세스를 시작합니다.
- BEP-1093: 두 worker 만 가진 worker 키, 그 암호화 키, api DB role 의 조회 제한을 추가합니다.
- vfolder: 상대 경로 column, 사용자 디렉터리 field 추가. 전환 때 경로, group, setgid 를 맞춥니다.

## 구현 순서

1. 계약: Storage Proxy api 의 작업 요청과 파일 요청의 OpenAPI, 요청 파일, 상태 파일, HMAC 형식
2. Storage Proxy api 와 worker: vfs volume 의 작업 요청, HMAC 검증, folder 작업, 사용량, 등록
3. Manager worker: `StorageProxy` 의 실제 구현, 작업 요청의 HMAC, 상대 경로 기록, 사용자 디렉터리 row
4. Storage Proxy api 의 파일 요청: 파일 토큰 검증, 업로드, 다운로드, 파일 작업, `permission_denied`
5. 파일 소유자: data gid, 커널의 main gid 와 umask, Storage Proxy worker 의 정리 순서와 자식 프로세스
6. backend: XFS, CephFS, NetApp 등 volume 구현과 quota

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1086 v2 API 의 파일 토큰, BEP-1093 v2 자격 증명
- BEP-1087 v2 worker, BEP-1089 gateway 와 node agent 계약
- BEP-1099 v2 Kubernetes runtime
- BEP-1078 Storage Proxy 개선, BEP-1096 entity 확장
- tus resumable upload protocol 1.0
