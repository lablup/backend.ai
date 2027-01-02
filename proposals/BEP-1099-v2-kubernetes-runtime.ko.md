# v2 Kubernetes runtime

## 목표

Manager worker 의 Machine 이 같은 runtime interface 로 Kubernetes 클러스터에서 세션을 실행하고 vfolder 를 커널 Pod 에 붙이며, 클러스터에 Backend.AI 구현 없이 kube API 만으로 동작하고 클러스터에 필요한 기능과 권한이 정해집니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| kernel spec 공통 계약 | 커널 요청에 mount 의 volume 과 경로가 없음(`internal/domain/session/runtime.go`) | 같은 커널 요청으로 bare-metal 과 Kubernetes 구현이 커널을 만듦 | BAI-2195 |
| Kubernetes runtime 구현 | runtime 구현은 `internal/runtime/fake` 만 있음 | Kubernetes 클러스터에서 세션 하나가 `running` 을 거쳐 `terminated` 로 전이 | BAI-2195 |
| Kubernetes 의 vfolder mount | Kubernetes 에서 vfolder 를 붙이는 구현이 없음(`internal/runtime/`) | 커널 Pod 에 vfolder 가 mount 권한대로 붙음 | BAI-2195 |
| Kubernetes 클러스터 요구와 권한 | Manager worker 가 클러스터에 요청할 권한 목록이 없음(BEP-1089 는 cluster gateway 전제) | 요구를 갖춘 1.37 클러스터에 chart 를 설치한 후 Manager worker 의 모든 kube API 요청과 watch 가 성공 | BAI-2195 |
| 클러스터를 여러 자원 그룹으로 나눔 | `0094` 전에는 자원 그룹에 클러스터와 label 값이 없었음(`migrations/0094_resource_group_clusters.sql`) | 클러스터 하나의 노드가 label 값에 따라 여러 자원 그룹의 agent 가 됨 | BAI-2781 |

## 목표가 아닌 것

- bare-metal agent 서비스 그룹(agent gateway, node worker)과 그 연결: BEP-1089 의 수정에서 다룹니다.
- Storage Proxy 의 구조, folder 작업, 파일 요청, 파일 소유자: BEP-1100 에서 다룹니다.
- Kubernetes 의 vfolder 하위 경로 mount: vfolder 마다 volume source 를 두는 후속입니다.
- 여러 클러스터에 걸친 세션: BEP-1079 의 v2 판에서 다룹니다.
- 앱 접근의 HTTPRoute, 포트 모드(SFTP 세션): BEP-1092 에서 다룹니다.
- 기존 storage 의 import, unmanaged vfolder, share 가 여럿인 volume: 다루지 않습니다.
- Kubernetes 의 이미지 commit, 분할 GPU: BEP-1084, BEP-1091 의 후속입니다.

## 설계

자원 그룹과 Kubernetes 클러스터의 관계는 아래와 같습니다.

| 대상 | 규칙 |
|---|---|
| 자원 그룹 | 클러스터를 하나까지만 가짐(없을 수 있음). 클러스터가 있으면 그 노드 label 값을 순서 있게 하나 이상 고름. 클러스터 하나를 여러 자원 그룹으로 나눔 |
| label key 와 값 | key 는 클러스터마다 하나인 실행 환경의 등록 데이터(비우면 runtime 의 기본값). 클러스터와 값의 짝은 자원 그룹 하나만 가짐 |
| 노드 | 자원 그룹 하나에만 속함. 어느 자원 그룹도 고르지 않은 값의 노드는 agent 로 만들지 않음 |
| 값이 바뀐 노드 | 지금 자원 그룹의 값이 아니면 새 세션을 배정하지 않고 남은 자원에서 뺌. 바뀐 값을 고른 그룹의 Pod 는 이 노드를 제외함. 실행 중인 세션은 종료하지 않음 |
| 값이 바뀐 노드의 이동 | 사용하는 세션이 없어진 후 그 값을 고른 자원 그룹으로 옮김. 고른 그룹이 없으면 원래 그룹에 남고 새 세션을 받지 않음 |
| agent 의 자원 그룹 변경 | Kubernetes agent 는 label 로만 정하므로 API 요청을 거부. agent 를 비운 후 옮기는 요청은 다루지 않음 |
| `fake` 실행 환경 | 노드 label 이 없어 label 값 없이 자원 그룹 하나에만 속함 |

agent 가 있는 자원 그룹은 클러스터를 정하거나 변경하거나 비울 수 없고, 자원 그룹이 고른 클러스터는 삭제하거나 label key 를 변경할 수 없습니다.

기각한 대안: 자원 그룹 하나에 여러 클러스터. 남은 자원의 합계가 한 세션이 사용할 수 있는 양과 다르고, vfolder 가 모든 클러스터에 있어야 합니다.

### 구성 요소와 호출 방향

![구성 요소와 호출 방향](BEP-1099/components.ko.svg)

Manager api 는 사용자, 컴포넌트, Envoy(ext_authz)의 요청을 받고 클러스터와 Storage Proxy 에 요청하지 않으며, 나가는 연결은 Postgres, metrics 저장소, 인증 IdP 입니다. Manager worker 는 업무 요청을 받지 않고(health, metrics 운영 포트는 Manager 네트워크 안) kube-apiserver 와 Storage Proxy 에 직접 요청하며, 관측은 DB 를 거쳐 reconciler 가 처리합니다. 클러스터에는 Backend.AI 구현이 없고, 원격 클러스터로 가는 경로는 설치가 준비합니다.

| 구성 요소 | 책임 |
|---|---|
| Manager worker 의 Machine | session, kernel, network Machine 이 전이(Step)와 상태별 요청(Action)을 정하고 `Runtime` 을 호출 |
| Kubernetes 구현(Manager worker 안, `internal/runtime/kubernetes`) | kernel spec → Pod, Job, Service, ResourceClaim 조립, kube API 요청, watch 와 목록 조회로 관측 기록 |
| Manager api | 사용자 요청, ext_authz. 클러스터와 Storage Proxy 에 요청하지 않음 |
| kube-apiserver | 클러스터의 유일한 접점. Manager worker 가 클러스터마다 ServiceAccount 자격 증명으로 요청 |
| Storage Proxy api | vfolder Machine 의 folder 작업, 사용자 디렉터리, 사용량 요청(BEP-1100). session Machine 은 호출하지 않음 |
| storage(관리자 준비) | volume 마다 PVC 하나, 클러스터 노드에서 ReadWriteMany 로 mount |

| 연결 | 규칙 |
|---|---|
| Manager worker → kube-apiserver | 요청과 watch. 원격, NAT 클러스터는 설치가 준비한 경로(기성 proxy, VPN) |
| 자격 증명 | 클러스터마다 ServiceAccount 의 만료 있는 token 또는 exec plugin(IAM). BEP-1065 로 암호화해 DB 에 두고 관리자가 교체, RoleBinding 삭제로 해지. 만료 전에 경고하고 만료되면 그 환경의 reconciler 가 멈춤. `pods/exec` 로 모든 커널에서 root 로 명령을 실행할 수 있는 권한 |
| 실행 환경의 Kubernetes 필드 | 주소, CA, namespace, 노드 label key, data gid 와 GPU, Pod 설정은 실행 환경의 등록 데이터입니다. GPU 설정은 DRA driver, DeviceClass, 장치 memory capacity 이름, 장치 속성, 모델 이름, 세대, UUID 를 읽을 속성의 이름(비워 두면 `productName`, `architecture`, `uuid`)이고, Pod 설정은 entrypoint 이미지, kernel ServiceAccount, PVC 이름 접두어, cluster domain, PodGroup 끄기입니다. 비워 둔 값은 runtime Options 의 기본값을 사용하고, API 는 kube API 가 거부할 값(DNS subdomain 이 아닌 이름, C identifier 가 아닌 장치 이름, PVC 이름이 subdomain 이 되지 않는 접두어)을 runtime 과 같은 규칙으로 먼저 거부합니다. 설정이 바뀌면 worker 가 그 환경의 runtime 을 다시 만듭니다. 길이는 kube API 의 한도를 따릅니다(driver 이름 63자, 장치 이름의 domain 63자와 identifier 32자, 속성 값 64자). entrypoint 이미지의 pull Secret 은 runtime 이 만들지 않고, kernel 이미지에 pull Secret 이 붙는 경우 kernel ServiceAccount 의 Secret 은 합쳐지지 않습니다. 그래서 entrypoint 이미지는 공개 이미지이거나 노드 자격증명으로 받을 수 있어야 하고, 아니면 kernel 이미지와 같은 registry 에 있어야 합니다. PVC 이름 접두어를 변경하면 이미 있는 PVC 이름과 어긋나므로 PVC 이름을 함께 변경해야 합니다. 재시도 간격, 동시 요청 수, 주기 같은 프로세스 튜닝 값은 등록 데이터가 아니라 Options 기본값입니다. api 와 store 는 등록 데이터로 저장하고 반환할 뿐 해석하지 않고, Machine 은 읽지 않습니다. Kubernetes 클라이언트를 만드는 곳은 runtime(`internal/runtime/kubernetes`)과 그 조립 코드(`worker/kubernetesenv`, worker 조립)입니다. store 는 registry 접근 값(host, 사용자 이름, 비밀번호)을 Kubernetes 형식 없이 반환하며, pull Secret 의 `.dockerconfigjson` 은 runtime 이 조립합니다. `k8s.io` 와 `sigs.k8s.io` 는 `internal/runtime/kubernetes` 안에서만 import 하고, 테스트 파일은 예외입니다 |
| watch 담당 | 모든 Manager worker 가 모든 클러스터를 watch 하고 자기 cache 에서 `Observe` 에 답함. watch 는 읽기만 함. pull Secret 과 NetworkPolicy 유지, 노드 보고는 환경 lease 를 가진 worker(BEP-1087)만 함. watch 가 클러스터와 끊긴 cache 는 뒤처질 수 있으므로, 커널이나 replica 를 끝내게 되는 부재는 kube API 를 직접 읽어 확인함. 관측 쓰기는 Machine 의 lease `term` 과 resourceVersion 을 조건으로 함 |
| 커널 로그 | api 가 요청 row 를 기록하면 Manager worker 가 `pods/log` 로 가져와 크기 상한 안에서 DB 에 저장하고, client 는 조회로 결과를 받음. 보관 기간 후 삭제(BEP-1086) |
| 클러스터 → Manager | Backend.AI 구성 요소가 여는 연결은 없음. Envoy 의 ext_authz, access log 와 metrics remote write 는 Manager 로 나감(BEP-1092, BEP-1097) |
| 커널 → storage | kubelet 이 붙인 PVC. Storage Proxy 를 거치지 않음 |

기각한 대안: cluster gateway 가 api 에 터널을 열고 api 가 요청을 중계(BEP-1089). 클러스터에 구현이 추가되고, 사용자 요청을 받는 api 가 클러스터 쓰기 경로를 가집니다.
기각한 대안: 클러스터 안의 agent 가 Manager 로 먼저 연결하는 pull 방식(argocd-agent 등). 클러스터에 구현이 추가됩니다. 대신 모든 클러스터의 자격 증명이 Manager worker 와 DB 에 모입니다.

### Machine 의 전이와 요청

![커널의 상태 전이](BEP-1099/transitions.ko.svg)

![session Machine 의 요청](BEP-1099/requests-session.ko.svg)

![kernel Machine 의 요청](BEP-1099/requests-kernel.ko.svg)

![network Machine 의 요청](BEP-1099/requests-network.ko.svg)

![요청 row 의 처리](BEP-1099/requests-rows.ko.svg)

session, kernel, network Machine 의 Step 은 DB 의 값(관측, 요청, `state_changed_at`)만 읽어 전이하고, Action 은 상태마다 `Runtime` 에 요청하거나 관측을 읽으며 state 를 변경하지 않습니다(BEP-1087). runtime 의 요청은 `PrepareKernel`, `CreateKernel`, `TerminateKernel` 과 network 의 `Apply`, `Delete` 이고(network 는 모든 환경에 만들며, 환경과 기본 runtime 이 모두 없는 경우 생성은 기다리다가 생성 시간 초과로 실패하고 삭제는 완료됩니다), delete 는 API 의 soft delete 에만 씁니다. `Observe` 는 요청이 아니라 커널마다 현재 보고(상태, 실제 노드, 종료 코드, 사유)를 돌려주는 조회이고, Action `observe` 가 그 보고를 관측 column 에 기록하면 Step 이 읽으며, runtime 은 대상 id 로 정한 이름으로 멱등하게 요청하고 상태와 시간 초과를 정하지 않습니다.

| Action | Kubernetes 구현 |
|---|---|
| `prepare_kernels`(session `preparing`) | `PrepareKernel`(kernel spec 전체를 받음): registry 의 pull Secret, 가속기의 ResourceClaim, 여러 커널 세션의 PodGroup(세션 id 이름, gang `minCount` 는 커널 수), environ 과 bootstrap script 의 Secret(immutable, environ 키 `bootstrap.sh` 는 bootstrap script 의 키라 `Rejected`)을 Pod 보다 먼저 관리 label(세션 id, 커널 id)로 생성. mount 할 PVC 가 모두 `Bound` 이고 객체가 모두 있으면 관측 `prepared`. 이미지 pull 은 kubelet 이 하고, sokovan 의 노드는 선호 조건이라 미리 pull 하지 않음. bare-metal 은 이미지 pull |
| `create_kernels`(session `creating`) | `CreateKernel`: 준비한 객체를 참조하는 interactive 의 Pod, batch 의 Job(`backoffLimit: 0`)을 커널 id 이름으로 생성하고 `AlreadyExists` 는 성공. project `.local` 을 mount 하는 세션은 사용자 디렉터리 row 가 `ready` 인 경우만 요청 |
| `terminate_kernels`(session `stopping`, `terminating`) | `TerminateKernel`: 커널의 Pod 나 Job, environ Secret, ResourceClaim 을 이름으로 삭제하고 없으면 성공. 세션의 PodGroup 과 세션 정책은 `ReleaseSession` 이 삭제하며, `release_kernels` 가 실행의 main 커널(role `main` 의 첫 커널)에 대해 실행의 다른 커널이 release 된 후 호출한다. Pod 생성 전의 준비 실패와 종료도 같은 요청으로 정리. 종료 요청이 도달하기 전에 스스로 끝난 커널(batch 의 Job, 종료한 Pod)은 남은 객체를 삭제하는 요청을 받지 못하므로 Action `release_kernels`(kernel `terminated`)가 같은 요청으로 삭제하고, 실행의 main 커널은 이어서 `ReleaseSession` 을 호출한다. 대상은 `terminated` 이고 `kernels.released_at` 이 비어 있으며, 세션이 `stopping`, `stopped`, `terminating`, `terminated`, `cancelled` 이거나 현재 커널이 아닌 커널이다. 로그 data source 가 등록된 동안 스스로 끝난 커널은 [BEP-1103](BEP-1103-v2-logs.ko.md) 의 삭제 유예가 지난 후 대상이 된다. `released_at` 은 삭제 요청이 성공한 때만 기록하며 `terminate_kernels` 의 성공도 실행의 main 커널을 제외하고 기록하고 커널을 끝내는 전이는 기록하지 않는다. 두 객체에는 사용하는 실행의 main 커널을 표시하므로, 이전 실행의 release 는 새 실행이 같은 이름으로 만든 것을 남긴다. migration 시점에 이미 끝난 커널은 released 로 본다. agent 에 배치된 적이 없는 커널과, 환경이 없고 기본 runtime 도 없는 커널은 삭제할 것이 없으므로 요청 없이 기록한다. 실패는 실패 backoff 가 다시 시도하고 없는 객체에도 요청은 성공한다. 유예가 지나면 `gracePeriodSeconds=0`. 노드가 정지를 확인하기 전에는 mount 사용 중 |
| `observe`(kernel) | `Observe` 는 watch 가 만든 cache 에서 답하고(Secret 은 data 없이 metadata 만 list, watch 해 cache 에 둠), Manager worker 를 다시 시작한 후에는 관리 label 의 list 로 다시 맞춤. `preparing` 인 커널은 Pod 가 아니라 준비한 객체와 PVC 의 `Bound` 로 `prepared` 나 준비 대기 사유를 답함. Pod Ready 는 `running`, 끝난 컨테이너는 종료 코드와 관계없이 `terminated`(종료 코드는 `ExitCode`), `creating` 이후 Pod 가 없으면 `absent`. `failed` 는 Kubernetes 구현이 포기한 경우(spec 거부)만. `absent` 는 observe Action 이 `running`, `terminating` 에서 kube API 를 직접 읽어 Pod 와 Job 이 없음을 확인한 후에만 `terminated` 로 기록하고(읽기가 실패하면 상태를 두고 다음 관측에서 다시 확인) `creating` 에서는 버림. 대기 사유(`ErrImagePull`, `ImagePullBackOff`, `CreateContainerConfigError`, 배치 불가)는 관측 값 안에 남김. entrypoint 의 시작 거부는 `terminated` 이고 사유(대상 경로와 종류)를 관측에 남김. `creating` 에서 Pod 가 삭제되면 시작 대기 시간 초과로 `fail`. replica 의 `health_check` 는 Pod 의 Ready condition. replica 를 세션으로 실행하는 것과 요청을 받을 Pod 의 선택은 [BEP-1110](BEP-1110-v2-runtime-interface.ko.md) 이 대체 |
| `create_network`, `purge_network`, `repair_network` | `Apply`, `Delete`: `n-<network id>` 이름의 headless Service(`publishNotReadyAddresses`). 커널 Pod 의 `subdomain` 으로 이름 해석. network 는 커널보다 먼저 있는 project entity 입니다. 만드는 요청은 선택 입력 `resource_group_id`(project 와 domain 에 연결된 활성 자원 그룹)의 `network_driver` 를 driver 로 쓰고, 생략하면 project 와 domain 에 연결된 활성 자원 그룹 중 driver 가 있는 것을 기본 그룹 우선, 이름순 첫 번째로 씁니다. driver 가 없으면 400 입니다. 지금의 runtime 은 driver 를 보지 않고, 세션이 `network_id` 로 붙을 때 driver 일치를 검사하지 않으며, network 의 driver 는 생성할 때 값으로 고정됩니다. driver 가 없어서 다중 커널 세션이 network 없이 만들어지면 Warn 로그를 남깁니다. network 가 커널보다 먼저 있으므로 worker 는 등록된 모든 실행 환경(설정한 경우 기본 runtime 포함)에 만듭니다. 답한 모든 환경이 관측하고 그중 하나 이상이 관측하면 `ready` 가 됩니다. 커널 Pod 는 `dnsConfig.searches` 에 `<service>.<namespace>.svc.<cluster domain>`(cluster domain 은 `ClusterDomain` 옵션, 기본 `cluster.local`)을 넣어 `main1`, `sub1` 같은 짧은 호스트 이름으로 서로를 찾습니다. network 를 지정하지 않은 `volatile` 세션 중 커널이 둘 이상이고 세션의 자원 그룹에 기본 network driver(`resource_groups.network_driver`)가 있는 세션은 세션 생성과 같은 트랜잭션에 자기 network(이름 `session-<세션 이름>`, project 는 세션의 project)와 runtime 객체를 만들고 `networks.owner_session_id` 에 세션을 적습니다. deployment 의 replica 세션도 같은 규칙으로 만듭니다([BEP-1110](BEP-1110-v2-runtime-interface.ko.md) 이 replica 세션을 Deployment 의 Pod 로 대체). 이 network 는 `max_network_count` 에 세지 않고, network API 는 이름 변경과 삭제를 거부하며 다른 세션이 `network_id` 로 붙는 것도 거부합니다. 삭제를 요청한 network 에도 세션이 붙지 못합니다. 세션 `creating` 의 `create_kernels` 는 이 network 가 `ready` 일 때만 요청하고, `failed` 이면 세션은 코드 `network_failed` 로 `fail` 됩니다. 세션이 `terminated` 나 `cancelled` 가 되면 worker 가 그 network 의 삭제(`desired_state=purged`)를 요청하고 network Machine 이 아직 끝나지 않은 세션이 참조하지 않을 때 삭제합니다. 커널이 하나인 세션과 `network_id` 를 지정한 세션(`persistent`)은 network 를 만들지 않습니다. 답하지 않은 환경(동기화 전, 자격 증명을 복호화하지 못한 사용 불가, runtime 을 만들지 못한 경우)은 나중에 `repair_network` 가 맡습니다. 삭제는 엄격해서 등록된 모든 환경이 없다고 답해야 삭제되므로, 사용할 수 없거나 runtime 을 만들지 못한 환경이 있으면 삭제가 기다리고 운영자가 그 환경을 고치거나 삭제합니다. registry 는 그런 환경을 아무것도 답하지 않는 자리 표시 항목으로 두어 router 가 그 환경이 있음을 압니다. registry 에서 삭제된 환경은 차단하지 않고, 그 환경에 남은 것은 그대로 두며 정리는 후속입니다. runtime 을 만들지 않은 환경에는 생성을 요청하지 않습니다. 생성할 때 어느 환경이든 거절하면 network 는 실패합니다. `creating` 은 runtime 객체를 등록한 때(첫 생성 시도)부터 생성 시간 초과(기본 10분)가 지나면 코드 `create_timeout` 으로 실패합니다. worker 가 멈췄거나 환경을 아직 load 하지 못해 runtime 객체가 없는 network 는 시간 초과로 실패하지 않습니다. `purging` 에는 시간 초과가 없습니다. `ready` 의 Action `repair_network` 는 없다고 보고하는 환경(나중에 추가한 환경, 삭제된 Service)에 network 를 다시 만들고 network 의 `ready` 상태를 변경하지 않습니다. repair 에서 거절하면 코드와 함께 실패 행으로 남기고 상태는 `ready` 로 두며, 반복은 실패 backoff 가 벌립니다. 생성과 repair 의 `Apply` 는 network 의 Service 와 NetworkPolicy `np-<network id>` 를 요청과 같게 하고(클러스터에서 변경한 것도 되돌림. managed label 과 hash 가 모두 없는 Service 는 거절) `Delete` 는 정책을 삭제하며, repair 는 허용 범위 변경을 정책에 반영합니다. 정책은 network label 이 같은 커널 Pod 의 연결을 허용하고, 허용 범위 `allowed_scope` 가 `project`(기본 `isolated`)인 경우 같은 project 의 커널 Pod 와 replica Pod 연결도 허용합니다. replica Pod 는 어느 network 에도 속하지 않으므로 이 허용 범위로 replica 로의 연결은 열리지 않습니다. 커널 Pod 는 network id 와 project id label 을 가지며 network 가 없는 세션은 단일 커널 세션도 다른 세션의 연결을 받지 않습니다. 실행 환경의 `network_isolation`(기본 켬)이 켜진 경우 namespace 에 커널 Pod 의 ingress 를 차단하는 `bai-kernel-deny` 와 `gateway_namespace`(기본 `envoy-gateway-system`)의 연결을 허용하는 `bai-kernel-gateway`, 지표 Collector(기본 `bai-logs` namespace 의 `app: otel-collector` Pod)의 연결을 허용하는 `bai-collector` 를 두고, `CreateKernel` 은 이 정책들을 먼저 보장한 후 Pod 를 만들며 임대를 가진 worker 의 maintenance routine 이 주기마다 다시 보장합니다. 끈 경우 NetworkPolicy 를 만들지 않고 있던 것을 삭제합니다. 커널이 둘 이상인 세션은 `CreateKernel` 과 main 커널의 `PrepareKernel` 이 세션 정책 `ss-<session id>`(같은 세션 label 의 커널 연결 허용)를 만들고 `ReleaseSession` 이 PodGroup 과 함께 삭제합니다. network 의 정책은 hash 와 spec 을, 그 밖의 정책은 hash 를 NetworkPolicy informer(managed label 필터)의 캐시와 비교해 같으면 kube API 를 호출하지 않습니다. deny 정책이 없는 동안에는 deny 를 생성하기 전에 이미 있는 network 마다 `isolated` 정책을 먼저 만들어 network 안의 연결이 끊기지 않게 하고 repair 가 정확한 범위로 맞춥니다. namespace 는 환경마다 하나이고 허용 범위는 network 의 update 권한으로 변경합니다. 업그레이드는 `deploy/k8s/rbac.yaml`(networkpolicies 의 get, list, watch, create, update, delete)을 먼저 적용한 후 바이너리와 migration 을 올립니다. RBAC 이 없으면 커널 생성이 `forbidden` 으로 거절되고 메시지가 원인을 알립니다. 업그레이드 전에 만든 Pod 는 project label 이 없어 `project` 범위 정책에 들지 않고, 같은 이름의 Pod 를 새 spec 으로 다시 요청하면 spec 충돌일 수 있습니다. deployment 사이의 Service 경로는 다루지 않습니다 |
| 요청 row | Manager api 가 기록. 앱 시작, 정지는 `pods/exec` 로 entrypoint 명령, 커널 로그는 `pods/log` 를 크기 상한 안에서 저장. 결과는 요청 row 에 쓰고 client 가 조회 |
| 오류 | 연결 실패, 5xx, 429, ResourceQuota 초과, resourceVersion 충돌은 다시 시도할 오류(Go `error`). spec 거부와 권한 거부는 포기할 거절(`Reply.Rejected`) |

| Step | 조건 |
|---|---|
| kernel `prepared`, `run` | 관측 `prepared`, `running` |
| kernel `self_terminate` | `creating`, `running` 에서 관측 `terminated` |
| kernel `terminate` | `terminating` 에서 관측 `terminated` |
| session `fail` | `preparing`, `creating` 에서 관측 `failed`, 준비와 시작 대기의 시간 초과(`state_changed_at` 기준. 현재 커널이 모두 `preparing` 에서 `prepared`, `creating` 에서 `running` 인 경우는 제외), 사용자 디렉터리 row 의 `failed`. 대기 사유는 관측에서 읽어 history 에 남김 |
| session `kernel_terminated` | 커널 하나가 스스로 끝남. 시작 거부 사유가 사용자 디렉터리의 대상 불일치면 같은 transaction 에서 그 row 를 `creating` 으로 되돌림(BEP-1100) |
| network `ready`, `fail`, `timeout` | headless Service 의 관측, 거절, 생성 시간 초과(runtime 객체 등록 시각 기준) |

### Pod spec 과 vfolder mount

![세션 생성 흐름](BEP-1099/session-flow.ko.svg)

api 가 세션과 커널 row 를 기록하면 session Machine 의 `create_kernels` 가 vfolder row 의 상대 경로로 커널 요청을 채우고, Storage Proxy 는 호출하지 않습니다. Kubernetes 구현은 `PrepareKernel` 이 만든 객체를 참조해 아래 대응으로 Pod spec 을 조립하고, 여러 커널 세션은 Pod 가 `schedulingGroup` 으로 PodGroup 에 속해 gang 배치됩니다. kubelet 이 PVC 를 붙이고 kernel entrypoint 가 시작해 readiness 를 통과하면 watch 가 기록한 관측으로 kernel 의 `run` Step 이 전이합니다.

| kernel spec | Pod spec |
|---|---|
| 이름, 세션 | Pod 이름은 커널 id, Job 의 Pod 는 `hostname` 이 커널 id. 관리 label 에 세션 id, 커널 id, 커널 그룹 역할. 지표 범위 label 에 domain, project, user(세션 소유자), 자원 그룹 id 와, replica 세션의 deployment id. 지표 범위 label 은 spec hash 에 들어가지 않음. `restartPolicy: Never`. replica 세션은 [BEP-1110](BEP-1110-v2-runtime-interface.ko.md) 이 Deployment 의 Pod 로 대체 |
| 이미지, 아키텍처 | container image, `kubernetes.io/arch` nodeSelector. kernel spec 에 registry 자격 증명의 참조를 추가하고, registry 마다 pull Secret 을 `PrepareKernel` 이 만들고 별도 label 로 둠. 환경 lease 를 가진 Manager worker 의 maintenance routine 이 주기(`PullSecretSyncPeriod`)마다 자격 증명이 없어진 registry 의 pull Secret 을 삭제하고, 바뀐 자격 증명으로 교체. 자격 증명을 제거하면 pull 중이거나 재배치되는 Pod 는 `ErrImagePull` 이 되고, prepared 커널은 `missing` 사유로 대기 |
| 노드 | 세션의 자원 그룹이 고른 label 값은 필수 조건이고 같은 값의 taint 를 허용. 그 값의 노드 중 agent 의 자원 그룹이 다른 노드는 필수 조건에서 이름으로 제외(`metadata.name NotIn`, 노드 보고가 label 변경을 기록하기 전이나 Pod 생성 후 바뀐 label 에는 적용되지 않음). 값과 제외 목록은 Pod 를 생성할 때 읽으며, 바뀌어도 생성 중인 세션의 재요청은 실패하지 않음. kernel spec 의 `AgentID`(sokovan 이 고른 노드)는 preferred nodeAffinity. 실제 노드는 관측한 Pod 의 agent id `<클러스터 참조>_<노드 이름>` |
| 자원 slot | CPU, 메모리는 requests = limits(shmem 포함). 가속기 slot 은 device class 의 ResourceClaim(BEP-1091) |
| vfolder mount | kernel spec 에 volume id, volume 안 상대 경로, data gid 를 추가. volume 의 PVC 를 volume 으로 두고 `subPath` 는 상대 경로. 읽기 전용은 `volumeMounts[].readOnly` |
| 사용자, 그룹 | Pod 는 root 로 시작하고 kernel entrypoint 가 사용자 uid, main gid = data gid 로 권한을 내림(BEP-1090, BEP-1100). `fsGroup` 없음 |
| 시작 | kernel entrypoint 의 initContainer, emptyDir, readinessProbe(BEP-1090). service account token, service link 없음 |

| vfolder mount | 규칙 |
|---|---|
| PVC 이름 | `bai-volume-<volume id>`. 관리자가 커널 namespace 에 ReadWriteMany 로 준비하고 PVC 의 root 는 volume root |
| PVC 상태 | `PrepareKernel` 이 확인. `Bound` 가 아니면 관측 `prepared` 가 되지 않고 사유가 남음. 시간 초과는 session 의 `fail`(`volume_unavailable`) |
| 대상 확인 | kubelet 은 없는 `subPath` 를 root 로 만듦. kernel entrypoint 가 대상의 소유자와 mode(vfolder root 는 data gid 2775, 사용자 디렉터리는 사용자 uid 0700)를 확인하고 다르면 시작을 거부하며, 거부 사유는 관측에 남음 |
| 하위 경로 | `subPath` 는 vfolder root 와 사용자 디렉터리만. 사용자 디렉터리는 vfolder 밖의 Storage Proxy worker 소유 디렉터리 아래(BEP-1100). 사용자가 정한 하위 경로는 `Rejected` |
| 사용 중 판정 | 끝나지 않은 커널의 mount row 로 판정(BEP-1087 삭제 수명). Kubernetes 객체를 보지 않음 |

기각한 대안: Manager worker 가 volume 정보로 PV, PVC 를 만듦. storage 접속 정보와 클러스터 범위 생성 권한이 Manager 에 필요합니다.
기각한 대안: Backend.AI CSI driver. 노드마다 driver 를 설치하고 운영해야 합니다.
기각한 대안: hostPath(Python Kubernetes agent 방식). 노드마다 storage mount 가 필요하고 Pod Security baseline 을 어깁니다.

### Kubernetes 클러스터 요구

![클러스터에 필요한 구성 요소와 권한](BEP-1099/cluster.ko.svg)

chart 는 namespace, ServiceAccount, 아래 권한과 켠 경우 Collector(BEP-1097)를 설치하고, 나머지 구성 요소는 설치 전에 클러스터에 있어야 합니다. 권한은 Manager worker 가 그 ServiceAccount 로 보내는 요청과 watch 에 필요한 만큼이고, 클러스터 범위 권한은 Node label patch 를 제외하면 조회만 둡니다. 커널 namespace 는 Pod Security baseline 이고, PodGroup API 가 없는 클러스터는 단일 커널 세션만 capability 로 받습니다.

| 요구 | 내용 |
|---|---|
| Kubernetes | 1.37 이상. 여러 커널 세션은 PodGroup API(`scheduling.k8s.io/v1beta1`, feature gate `GenericWorkload`)와 kube-scheduler 의 gang 배치를 켬 |
| DRA | `resource.k8s.io/v1` 과 제조사 DRA driver, 없으면 device plugin(BEP-1091) |
| 앱 접근 | Gateway API CRD 와 Envoy Gateway, Gateway 객체(BEP-1092). ext_authz 의 컴포넌트 토큰은 Manager worker 가 발급해 ClientTrafficPolicy 에 평문으로 쓰고 교체 |
| storage | volume 마다 ReadWriteMany PVC. NFS 는 numeric id |
| 노드 | 커널을 실행하는 노드에 자원 그룹이 고르는 label 값과, 같은 값의 taint |
| 네트워크 | Manager worker 에서 kube-apiserver 로, Envoy 에서 Manager api(ext_authz)로 연결 가능. 커널 Pod 격리는 NetworkPolicy 를 집행하는 CNI 가 필요 |
| 지표 | Collector 를 켠 경우 `nodes/metrics` 조회와 pods, nodes 의 watch(BEP-1097) |

| 권한 | 대상 |
|---|---|
| namespace 범위, 조회와 변경 | pods, pods/exec, pods/status(readinessGates), jobs, deployments, deployments/scale(update, replica group 의 replica 수), services, resourceclaims, resourceclaimtemplates, podgroups, httproutes, securitypolicies, clienttrafficpolicies, networkpolicies, secrets. `deletecollection` 은 secrets, clienttrafficpolicies 제외. clienttrafficpolicies 는 get, create, update, delete. replica 의 readinessGates 는 [BEP-1110](BEP-1110-v2-runtime-interface.ko.md) 이 preStop 으로 대체 |
| namespace 범위, 조회 | pods/log, replicasets, persistentvolumeclaims, events, gateways |
| 클러스터 범위, 조회 | nodes, resourceslices, deviceclasses |
| 클러스터 범위, 변경 | nodes 의 patch(label, BEP-1097) |

## 영향

- BEP-1084: api 터널과 연결표를 변경하고 headless Service, ResourceClaim 을 추가합니다.
- BEP-1087: runtime 요청 이름, watch, lease `term` 의 쓰기 조건, session `fail` 조건을 수정합니다.
- BEP-1089: cluster gateway, api 터널 중계, 클러스터 가입 토큰을 삭제합니다.
- BEP-1090: 앱 시작, 정지를 `pods/exec` 로 받고 Pod 포트와 토큰을 없애며 mount 대상을 확인합니다.
- BEP-1086, BEP-1092: 커널 로그 요청을 추가하고 Envoy 토큰과 HTTPRoute 를 Manager worker 가 기록합니다.
- BEP-1093: 클러스터 자격 증명(만료 있는 token, exec plugin) 종류를 추가합니다.
- BEP-1097: Collector 를 이 BEP 의 chart 에 포함합니다.

## 구현 순서

1. runtime interface: 요청 이름 변경, kernel spec 의 mount, data gid, registry 자격 증명
2. 클러스터 등록: kube API 주소, 자격 증명(BEP-1093), 권한 chart, 자원 그룹의 label 값
3. Kubernetes 구현: `PrepareKernel`, Pod, Job, headless Service 조립, 오류 분류
4. 관측: 모든 Manager worker 의 watch, 공통 관측 값, 목록 조회로 다시 맞춤
5. 앱 접근 확인: Envoy Gateway 에서 Manager 로 가는 ext_authz 와 토큰 header(`Backend` 자원 등)
6. Kubernetes 에서 세션 실행 확인: vfolder 를 붙인 세션의 생성부터 종료까지
7. 업그레이드: `rbac.yaml` 적용 후 바이너리, migration. 클러스터 여럿인 자원 그룹은 먼저 나눔(남으면 migration 중단)

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1087 v2 worker, BEP-1089 gateway 와 node agent 계약
- BEP-1090 kernel entrypoint, BEP-1091 가속기 plugin, BEP-1092 앱 접근
- BEP-1100 v2 Storage Proxy, BEP-1079 VXLAN overlay 클러스터 네트워크
- Kubernetes 문서: PodGroup API, Dynamic Resource Allocation, Gateway API
- Kubernetes 문서: Pod Security Standards, subPath, CSIDriver `fsGroupPolicy`
