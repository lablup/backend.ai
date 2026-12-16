# v2 Kubernetes runtime

## 목표

reconciler 가 같은 runtime interface 로 Kubernetes 클러스터에서 세션을 실행하고 vfolder 를 커널 Pod 에 붙이며, 클러스터에 필요한 기능과 cluster gateway 의 권한이 정해집니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| kernel spec 공통 계약 | 커널 요청에 mount 의 volume 과 경로가 없음(`internal/domain/session/runtime.go`) | 같은 커널 요청으로 bare-metal 과 Kubernetes 구현이 커널을 만듦 | BAI-2195 |
| Kubernetes runtime 구현 | runtime 구현은 `internal/runtime/fake` 만 있음 | Kubernetes 클러스터에서 세션 하나가 `running` 을 거쳐 `terminated` 로 전이 | BAI-2195 |
| Kubernetes 의 vfolder mount | Kubernetes 에서 vfolder 를 붙이는 구현이 없음(`internal/runtime/`) | 커널 Pod 에 vfolder 가 mount 권한대로 붙음 | BAI-2195 |
| Kubernetes 클러스터 요구와 권한 | cluster gateway 의 권한 목록이 없음(BEP-1089 등록과 인증 문서) | 요구를 갖춘 1.37 클러스터에 chart 를 설치한 후 worker 의 모든 kube API 요청이 성공 | BAI-2195 |

## 목표가 아닌 것

- bare-metal 구현, gateway 의 터널과 보고, 등록과 인증: BEP-1089 를 따릅니다.
- Storage Proxy 의 구조, folder 작업, 파일 요청, 파일 소유자: BEP-1100 에서 다룹니다.
- Kubernetes 의 vfolder 하위 경로 mount: vfolder 마다 volume source 를 두는 후속입니다.
- 커널 사이 격리(NetworkPolicy)와 여러 클러스터에 걸친 세션: BEP-1079 의 v2 판에서 다룹니다.
- 앱 접근의 HTTPRoute, 포트 모드(SFTP 세션): BEP-1092 에서 다룹니다.
- unmanaged vfolder, Hammerspace 처럼 quota scope 마다 share 가 다른 volume: 지원하지 않습니다.
- Kubernetes 의 이미지 commit, 분할 GPU: BEP-1084, BEP-1091 의 후속입니다.

## 설계

### 구성 요소와 호출 방향

![구성 요소와 호출 방향](BEP-1099/components.ko.svg)

Kubernetes 구현은 worker 안에서 kube 객체를 조립하고, api 의 터널과 cluster gateway 를 거쳐 kube-apiserver 에 요청합니다. Storage Proxy 는 커널 실행 환경과 분리된 storage 옆에 있고(BEP-1100), 커널 Pod 는 kubelet 이 붙이는 PVC 로 같은 storage 에 접근합니다. 커널의 상태는 cluster gateway 의 watch 보고가 api 를 거쳐 관측 table 에 기록되고, worker 의 `Observe` 목록 조회가 놓친 보고를 채웁니다(BEP-1087).

| 구성 요소 | 책임 |
|---|---|
| reconciler(worker) | 전이와 요청 시점 결정. session, kernel, network machine 의 `Runtime` 을 호출 |
| Kubernetes 구현(worker, `internal/runtime/kubernetes`) | kernel spec → Pod, Job, Service, ResourceClaim 조립. kube API 요청은 api 의 터널로 보냄 |
| Manager api | 터널 종단과 중계, cluster gateway 의 보고를 관측 table 에 기록(BEP-1089) |
| cluster gateway | kube API 중계, 관리 label 객체의 watch 보고, kernel entrypoint 포트 호출. 상태 없음(BEP-1089) |
| Storage Proxy worker | 커널 생성 전 mount 경로와 data gid 응답(BEP-1100 의 `PrepareMounts`) |
| storage(관리자 준비) | volume 마다 PVC 하나, 클러스터 노드에서 ReadWriteMany 로 mount |

### runtime 의 동작

![runtime interface 와 오가는 값](BEP-1099/interfaces.ko.svg)

요청은 대상 id 로 정한 이름으로 멱등하고, 오류는 다시 시도할 오류(Go `error`)와 포기할 거절(`Reply.Rejected`)로 나눕니다. 결과는 응답이 아니라 관측으로 전이하고, Kubernetes 세션은 이미지 준비 단계(`preparing`)를 건너뜁니다(BEP-1087 실행 구조).

| runtime 동작 | Kubernetes 구현 |
|---|---|
| `PrepareImage` | 호출되지 않음. runtime capability 로 session machine 이 `preparing` 을 건너뜀. pull 은 kubelet |
| `CreateKernel` | interactive 는 Pod, batch 는 Job(`backoffLimit: 0`)을 커널 id 이름으로 생성. `AlreadyExists` 는 성공 |
| `DeleteKernel` | 이름으로 삭제, 없으면 성공. 유예가 지나면 `gracePeriodSeconds=0`. 노드가 정지를 확인하기 전에는 mount 사용 중 |
| `Observe` | 관리 label 로 list. readiness 전 `prepared`, Ready 는 `running`, 끝난 컨테이너는 종료 코드로 `terminated`, `failed` |
| 끝나지 않는 대기 | `ErrImagePull`, `ImagePullBackOff`, `CreateContainerConfigError`, 배치 불가가 설정 시간을 넘으면 `failed` |
| network | `n-<network id>` 이름의 headless Service(`publishNotReadyAddresses`). 커널 Pod 의 `subdomain` 으로 이름 해석 |
| 오류 | 터널 없음, 5xx, 429, ResourceQuota 초과, resourceVersion 충돌은 다시 시도. spec 거부와 권한 거부는 `Rejected` |

| kernel spec 변경 | 내용 |
|---|---|
| 노드 | `AgentID` 는 sokovan 이 고른 노드. Kubernetes 는 선호 조건으로만 사용하고 실제 노드는 보고의 agent id |
| mount | volume id, volume 안 상대 경로, data gid 를 추가. session reconciler 가 Storage Proxy worker 에서 받음 |
| 이미지 | registry 자격 증명의 참조를 추가 |

### 세션 생성과 Pod spec

![세션 생성 흐름](BEP-1099/session-flow.ko.svg)

api 가 세션과 커널 row 를 기록하면 session reconciler 가 `creating` 에서 Storage Proxy worker 의 `PrepareMounts` 로 mount 경로를 받아 커널 요청을 채우고 `CreateKernel` 을 호출합니다. Kubernetes 구현은 아래 대응으로 Pod spec 을 조립하고, 여러 커널 세션은 Workload API 로 gang 배치합니다. kubelet 이 PVC 를 붙이고 kernel entrypoint 가 시작해 readiness 를 통과하면 watch 보고로 커널이 `running` 이 됩니다.

| kernel spec | Pod spec |
|---|---|
| 이름, 세션 | Pod 이름은 커널 id. 관리 label 에 세션 id, 커널 id, 커널 그룹 역할. `restartPolicy: Never` |
| 이미지, 아키텍처 | container image, `kubernetes.io/arch` nodeSelector. registry 자격 증명은 registry 마다 pull Secret |
| 노드 | sokovan 이 고른 노드는 preferred nodeAffinity. 실제 노드는 보고의 agent id `<클러스터 참조>_<노드 이름>` |
| 자원 slot | CPU, 메모리는 requests = limits(shmem 포함). 가속기 slot 은 device class 의 ResourceClaim(BEP-1091) |
| vfolder mount | volume 의 PVC 를 volume 으로 두고 `subPath` 는 상대 경로. 읽기 전용은 `volumeMounts[].readOnly` |
| 사용자, 그룹 | Pod 는 root 로 시작하고 kernel entrypoint 가 사용자 uid, main gid = data gid 로 권한을 내림(BEP-1090, BEP-1100). `fsGroup` 없음 |
| 시작 | kernel entrypoint 의 initContainer, emptyDir, 포트와 토큰, readinessProbe(BEP-1090). service account token 과 service link 없음 |

| vfolder mount | 규칙 |
|---|---|
| PVC 이름 | `bai-volume-<volume id>`. 관리자가 커널 namespace 에 ReadWriteMany 로 준비하고 PVC 의 root 는 volume root |
| PVC 확인 | `Bound` 가 아니면 생성 전에 `Rejected`(`volume_unavailable`). 대상 경로가 없으면 kernel entrypoint 가 시작을 거부 |
| 하위 경로 | `subPath` 는 vfolder root 와 Storage Proxy 가 만든 `.local` 사용자 디렉터리만. 사용자가 정한 하위 경로는 `Rejected` |
| 사용 중 판정 | 끝나지 않은 커널의 mount row 로 판정(BEP-1087 삭제 수명). Kubernetes 객체를 보지 않음 |

기각한 대안: worker 가 volume 정보로 PV, PVC 를 만듦. storage 접속 정보와 클러스터 범위 생성 권한이 Manager 에 필요합니다.
기각한 대안: Backend.AI CSI driver. 노드마다 driver 를 설치하고 운영해야 합니다.
기각한 대안: hostPath(Python Kubernetes agent 방식). 노드마다 storage mount 가 필요하고 Pod Security baseline 을 어깁니다.

### Kubernetes 클러스터 요구

![클러스터에 필요한 구성 요소와 권한](BEP-1099/cluster.ko.svg)

chart 는 namespace, ServiceAccount, cluster gateway 와 아래 권한을 설치하고, 나머지 구성 요소는 설치 전에 클러스터에 있어야 합니다. cluster gateway 의 권한은 worker 가 터널로 보내는 요청과 watch 에 필요한 만큼이고, 클러스터 범위 권한은 조회만 둡니다. 커널 namespace 는 Pod Security baseline 이고, Workload API 가 없는 클러스터는 단일 커널 세션만 capability 로 받습니다.

| 요구 | 내용 |
|---|---|
| Kubernetes | 1.37 이상. 여러 커널 세션은 Workload API 와 kube-scheduler 의 gang 배치를 켬 |
| DRA | `resource.k8s.io/v1` 과 제조사 DRA driver, 없으면 device plugin(BEP-1091) |
| 앱 접근 | Gateway API CRD 와 Envoy Gateway, Gateway 객체(BEP-1092) |
| storage | volume 마다 ReadWriteMany PVC. CSI driver 의 `fsGroupPolicy: None`, NFS 는 numeric id |
| 노드 | 전용 노드 pool 의 taint, 커널 Pod 는 toleration 으로 배치. cluster gateway 에서 Pod 포트로 연결 가능 |
| 지표 | Collector 를 켠 경우 `nodes/stats` 조회(BEP-1097) |

| 권한 | 대상 |
|---|---|
| namespace 범위, 조회와 변경 | pods, jobs, deployments, services, resourceclaims, resourceclaimtemplates, workloads, httproutes, securitypolicies, secrets. `deletecollection` 포함 |
| namespace 범위, 조회 | pods/log, replicasets, persistentvolumeclaims, events, gateways |
| 클러스터 범위, 조회 | nodes, resourceslices, deviceclasses |

## 영향

- BEP-1084 객체 대응표: headless Service, ResourceClaim 을 추가합니다.
- BEP-1087: interface 위치를 machine 패키지로, `preparing` 생략을 capability 로 수정합니다.
- BEP-1089: chart 권한을 이 BEP 의 표로 변경합니다.
- BEP-1090: Kubernetes 에서도 root 로 시작해 권한을 내리고 대상 mount 경로를 확인합니다.
- session machine: 노드가 선호 조건이 되고 mount 에 volume, 경로, data gid 가 붙습니다.
- 설치: 클러스터마다 volume PVC, 전용 노드 pool, Pod Security baseline namespace 가 필요합니다.

## 구현 순서

1. kernel spec: 노드, mount 경로와 data gid, registry 자격 증명, `preparing` 생략
2. 터널과 보고 수신: api 가 cluster gateway 의 터널을 받고 요청을 중계하며 보고를 기록(BEP-1089)
3. 등록과 인증: 가입 토큰과 컴포넌트 토큰으로 cluster gateway 가 연결(BEP-1089)
4. cluster gateway 와 chart: kube API 중계, watch 보고, 이 BEP 의 권한
5. Kubernetes 구현: Pod, Job, headless Service 조립, 관측 대응, worker 연결
6. Kubernetes 에서 세션 실행 확인: vfolder 를 붙인 세션의 생성부터 종료까지(BEP-1100 의 `PrepareMounts`)

## 참고

- BEP-1084 v2 전체 아키텍처, BEP-1087 v2 worker, BEP-1089 gateway 와 node agent 계약
- BEP-1090 kernel entrypoint, BEP-1091 가속기 plugin, BEP-1092 앱 접근
- BEP-1100 v2 Storage Proxy, BEP-1079 VXLAN overlay 클러스터 네트워크
- Kubernetes 문서: Workload API, Dynamic Resource Allocation, Gateway API
- Kubernetes 문서: Pod Security Standards, subPath, CSIDriver `fsGroupPolicy`
