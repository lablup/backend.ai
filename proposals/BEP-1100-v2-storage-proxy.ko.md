# v2 Storage Proxy

## 목표

v2 Storage Proxy 가 사용자 파일 요청을 받는 api 와 Manager worker 의 folder 작업과 정리를 맡는 worker 로 나뉘어, Kubernetes 와 bare-metal 에서 같은 동작으로 vfolder 를 생성, 삭제하고 커널 mount 경로와 파일 전송을 제공하며, 모든 프로세스가 같은 파일 소유자 규칙을 따릅니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| api 와 worker 분리 | Go Storage Proxy 가 없음(`cmd/` 는 `manager`, `worker` 만) | 두 바이너리가 따로 기동하고 `service_catalog` 에 등록 | BAI-1014 |
| folder 작업 | Manager worker 가 `vfoldermachine.NewFake()` 를 사용(`internal/worker/app/machine_vfolder.go`) | Manager worker 가 Storage Proxy worker 로 vfolder 를 생성, 클론, 삭제 | BAI-1014 |
| mount 경로 | 커널 요청의 mount 에 vfolder id 만 있음(`internal/domain/session/runtime.go`) | 두 runtime 이 `PrepareMounts` 의 같은 상대 경로로 vfolder 를 붙임 | BAI-1014 |
| 파일 요청 | 파일 토큰을 받는 Go 경로가 없음 | client 가 Manager api 가 서명한 파일 토큰으로 업로드, 다운로드, 목록, 변경 | BAI-1014 |
| 파일 소유자와 정리 | Go Storage Proxy 가 없음(`cmd/`) | 업로드한 파일을 커널이 수정하고, 커널이 권한을 뺀 파일이 있어도 purge 가 끝남 | BAI-1014 |

## 목표가 아닌 것

- volume 구현마다의 quota 와 도구: 구현 순서의 backend 단계에서 정합니다.
- volume 설정의 DB 이관: 첫 릴리스는 Storage Proxy 설정 파일이고 BEP-1096 의 후속입니다.
- 원격 사이트 Storage Proxy api 의 client 주소 노출: BEP-1092 의 Envoy 경로를 사용하는 후속입니다.
- SFTP, filebrowser 세션: BEP-1092 의 포트 모드를 따릅니다.
- Kerberos(`sec=krb5`) NFS export, Pod user namespace 와 idmapped mount: 지원하지 않습니다.
- artifact 저장소(object storage)의 presigned URL: artifact 관련 후속 BEP 를 따릅니다.

## 설계

### api 와 worker

![Storage Proxy api 와 worker](BEP-1100/components.ko.svg)

Storage Proxy 는 커널 실행 환경과 분리된 storage 옆에 두고 api 와 worker 두 바이너리로 실행합니다. api 는 client 가 파일 토큰으로 보내는 요청을 받고 추가 권한이 없으며, worker 는 Manager worker 의 요청을 받아 folder 작업과 권한이 필요한 정리를 맡습니다. worker 는 gateway 처럼 Manager api 에 터널을 먼저 열어 원격과 NAT 사이트에서도 같은 방향으로 연결합니다(BEP-1089).

| 프로세스 | 맡는 일 |
|---|---|
| Storage Proxy api | 파일 토큰 검증, 업로드(tus), 다운로드, 목록, mkdir, rename, 파일 삭제. 권한 오류와 큰 디렉터리 삭제는 worker 작업으로 전달 |
| Storage Proxy worker | folder 생성, 클론, 삭제와 작업 상태, mount 준비, 파일 읽기, quota scope, 사용량, api 가 전달한 삭제 |
| 배치 | volume 을 mount 한 호스트, 또는 같은 PVC 를 붙인 Pod. Pod 는 커널과 다른 namespace 에 둠 |

| 연결 | 인증 |
|---|---|
| client → Storage Proxy api | Manager api 가 서명한 파일 토큰(BEP-1086, BEP-1093) |
| Storage Proxy worker → Manager api | 컴포넌트 토큰으로 터널을 열고, Manager worker 의 요청을 api 가 중계(BEP-1089) |
| Storage Proxy api → Manager api | 등록, 파일 토큰 키 받기. client 주소를 `service_catalog` 에 등록 |
| 커널 → storage | Storage Proxy 를 거치지 않음. bare-metal 은 bind, Kubernetes 는 PVC(BEP-1099) |

기각한 대안: 한 프로세스(Python 방식). 사용자 요청을 받는 프로세스가 정리 권한을 함께 가집니다.
기각한 대안: Manager worker 가 Storage Proxy 에 직접 연결. 원격과 NAT 사이트에서 연결 방향이 BEP-1084 의 터널 원칙과 반대입니다.

### worker 의 작업과 mount 경로

![worker 의 작업](BEP-1100/operations.ko.svg)

Manager worker 의 vfolder machine 이 `StorageProxy` interface 로 작업을 요청하고 `running` 인 작업을 주기적으로 조회해 관측 table 에 기록합니다. session reconciler 는 커널 생성 전에 `PrepareMounts` 로 mount 경로를 받습니다. 작업 상태는 volume 의 관리 디렉터리(`.bai/`, vfolder 밖)의 파일이라 worker 를 다시 시작해도 남습니다.

| 동작 | 규칙 |
|---|---|
| `CreateFolder`, `CloneFolder`, `DeleteFolder` | 작업 id `<작업>:<vfolder id>` 로 멱등. 접수하면 `running`, 끝나면 `succeeded` 또는 `failed` |
| 작업 수명 | `running` 은 worker 의 lease 를 가짐. lease 가 끊긴 작업과 `failed` 는 같은 id 의 재요청 때 다시 실행 |
| `ListOperations` | 작업 id 목록의 상태. 모르는 id 는 응답에 없음. 끝난 상태는 Manager 가 기록한 뒤 보관 기간이 지나면 정리 |
| `PrepareMounts` | volume id, volume 안 상대 경로, data gid. `.local` 의 사용자 디렉터리를 생성. symlink 를 따라가지 않음 |
| 파일 읽기 | model definition 처럼 reconcile 에 필요한 파일(BEP-1086). 크기 상한 |
| quota, 사용량 | 생성 요청의 `MaxQuotaScopeSize` 로 한도. 사용량은 backend 의 값으로 응답하고 Manager worker 가 주기적으로 기록 |

| mount 경로 | 규칙 |
|---|---|
| 경로 형태 | volume root 기준 상대 경로. 경로 규칙은 volume 구현이 가짐. vfolder 의 조상 디렉터리는 group 쓰기 없음(0755) |
| bare-metal | node agent 가 vfolder root 를 `openat2(RESOLVE_BENEATH)` 로 연 fd 기준으로 하위 경로를 bind |
| Kubernetes | volume 의 PVC 에 `subPath` 로 붙임(BEP-1099) |

기각한 대안: Storage Proxy 가 작업 완료를 api 로 보고. 보고 경로와 재전송이 늘고, 조회만으로 같은 관측이 기록됩니다.

### api 의 파일 요청과 파일 토큰

![파일 토큰과 업로드](BEP-1100/file-token.ko.svg)

Manager api 가 권한을 판정하고 Storage Proxy 별 키로 서명한 파일 토큰을 client 에 주면, client 는 Storage Proxy api 에 직접 요청합니다(BEP-1086, BEP-1093). 토큰을 query 로도 받아 브라우저 링크로 쓰는 presigned URL 형태가 되고, api 는 키로 검증하므로 replica 사이에 토큰 상태가 없습니다. 업로드 상태는 Valkey 대신 volume 관리 디렉터리의 staging 파일입니다.

| 요청 | 규칙 |
|---|---|
| 업로드 | tus. upload id 는 추측할 수 없는 값이고 vfolder, 사용자에 묶임. staging 은 `.bai/uploads/<id>`, 다 받으면 rename |
| 다운로드 | 파일 하나는 `Range` 지원. 디렉터리와 여러 파일은 zip stream, `Range` 없음 |
| 목록, mkdir, rename, 삭제 | 토큰의 경로 prefix 와 허용 동작 안에서만. 모든 경로를 vfolder root 의 dirfd 기준 `openat2` 로 엶 |
| 응답 헤더 | `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, `CSP: sandbox`, `Referrer-Policy: no-referrer`. CORS 는 WebUI origin |

| 항목 | 규칙 |
|---|---|
| offset | open 후 `fstat` 한 staging 크기. PATCH 응답 전 `fsync`. `Upload-Offset` 이 다르면 409 |
| 동시 업로드 | 같은 upload id 의 PATCH 는 staging 의 `fcntl` 잠금으로 하나만. 프로세스가 죽으면 잠금이 풀림 |
| 재개 | 토큰이 만료되면 client 가 같은 upload id 의 토큰을 다시 받음. 방치된 staging 은 보관 기간 후 worker 가 정리 |
| 해지, 주소 | 만료 전 해지 없음, op 별 TTL(BEP-1086). query 토큰은 access log 에서 가림 |

기각한 대안: 파일 전송을 Manager api 가 중계. 파일 데이터가 Manager 를 거쳐 network 와 메모리를 차지합니다.

### 파일 소유자와 정리

![파일 소유자와 정리](BEP-1100/ownership.ko.svg)

커널은 사용자 uid 와 main gid = data gid 로 실행하므로, 커널이 어디서 만들어 옮긴 파일도 data gid 를 갖고 Storage Proxy 와 파일 group 권한으로 공유합니다. 커널의 umask 0002 와 디렉터리 setgid 는 편의이고, 사용자가 group 쓰기를 뺀 파일(`chmod`, `mkstemp`, 압축 해제)은 worker 의 정리가 처리합니다. worker 의 `CAP_SETUID` 는 root 에 준하는 권한이라, 얻는 것은 인증된 좁은 interface 와 root_squash export 에서의 동작입니다.

| 대상 | 규칙 |
|---|---|
| data gid | 설치마다 하나. NFS 는 numeric id 와 client gid 목록 사용(`manage-gids` 끔) |
| 커널 | 사용자 uid, main gid = data gid, 사용자 main gid 는 supplementary. kernel entrypoint 가 root 로 시작해 권한을 내리고 umask 0002 |
| 디렉터리 | vfolder root 는 Storage Proxy 실행 uid, data gid, 2775. api 가 만드는 파일은 0664, 디렉터리 2775. `FolderRequest.Mode` 는 없앰 |
| 정리 순서 | 위에서 아래로, 권한 없는 디렉터리를 그 소유자 uid 의 일회성 자식 프로세스가 `u+rwx,g+rwx` 로 엶. 삭제는 worker 가 `unlinkat` |
| sticky 디렉터리 | 안의 항목을 그 항목 소유자 uid 의 자식 프로세스가 삭제. 파일에는 chmod 하지 않음 |
| 허용 uid | resource policy 의 컨테이너 uid 범위와 export 의 anonymous uid. uid 0 과 범위 밖은 작업 `failed`, 운영자 처리 |
| 경로 | 정리, 클론, 업로드 모두 dirfd 기준 `openat2(RESOLVE_BENEATH\|RESOLVE_NO_SYMLINKS\|RESOLVE_NO_XDEV)` |

| 프로세스 | 권한 |
|---|---|
| Storage Proxy api | 실행 uid, data gid. capability 없음 |
| Storage Proxy worker | `CAP_SETUID`, `CAP_SETGID`(자식 프로세스 생성). local XFS, CephFS 는 `CAP_DAC_OVERRIDE`, `CAP_FOWNER` 로 대신하고, quota 도구 권한은 backend 마다. Landlock 으로 volume 아래만 |

기각한 대안: root watcher(Python). 인증 없는 IPC 가 임의 경로를 받고, root_squash 에서는 root 가 `nobody` 가 됩니다.
기각한 대안: worker 안에서 thread 의 fsuid 전환. Go 의 thread 공유로 다른 goroutine 이 그 uid 로 동작할 수 있습니다.
기각한 대안: 커널 Pod 의 `fsGroup`. kubelet 이 공유 volume 전체의 소유자를 재귀로 변경합니다.

## 영향

- BEP-1084: Storage Proxy row 를 api, worker 로 나누고 완료 보고를 작업 상태 조회로 변경합니다.
- BEP-1086: 파일 토큰 op 에 삭제와 묶음 다운로드, query 토큰, 업로드 재개용 재발급을 추가합니다.
- BEP-1089: Storage Proxy worker 를 터널 연결 컴포넌트에 추가하고 보고 row 를 삭제합니다.
- BEP-1090: kernel entrypoint 가 main gid = data gid, umask 0002 로 사용자 프로세스를 시작합니다.
- BEP-1093: 파일 토큰 키의 주체를 Storage Proxy api 로 정합니다.
- 설치: data gid, NFS numeric id, Storage Proxy worker 의 capability 가 필요합니다.
- Python 에서 넘어온 vfolder: group 과 setgid 를 맞추는 일회성 정리가 전환 절차에 필요합니다.

## 구현 순서

1. 계약: worker 의 작업과 api 의 파일 요청의 OpenAPI
2. Storage Proxy worker: vfs volume 의 folder 작업, 작업 상태, mount 준비, 터널 등록
3. Manager worker 의 client: 터널 중계, `StorageProxy` 의 실제 구현과 `PrepareMounts` 연결
4. Storage Proxy api: 파일 토큰 검증, 업로드, 다운로드, 파일 작업
5. 파일 소유자: data gid, 커널의 main gid 와 umask, worker 의 정리 순서와 자식 프로세스
6. backend: XFS, CephFS, NetApp 등 volume 구현과 quota

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1086 v2 API 의 파일 토큰, BEP-1093 v2 자격 증명
- BEP-1087 v2 worker, BEP-1089 gateway 와 node agent 계약
- BEP-1099 v2 Kubernetes runtime
- BEP-1078 Storage Proxy 개선, BEP-1096 entity 확장
- tus resumable upload protocol 1.0
