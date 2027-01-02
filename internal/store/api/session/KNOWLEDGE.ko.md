# session store

API 서버의 session 생성, 읽기, app 요청을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## session 생성은 row 를 채우고 잠근다

- session 의 `kernels.id`, `kernel_groups.id` 는 field id 이고 `entity.KernelID`, `entity.KernelGroupID` 로 읽는다. 값 중 session create 가 정하는 것은 요청, 세션 프로필(`common/sessionprofile` 이 순서대로 읽는다), resource group 기본값 순서로 채운다. 완성된 deployment revision 의 replica 는 worker 가 연결에 지정된 resource policy 만 읽는다(`AssignedPolicies`).
- session 의 앱(`session_apps`)은 session 의 field 이다. 두 세션 생성 경로가 생성 트랜잭션에서 main 커널 이미지의 label 과 `preopenPorts` 로 기록하므로, 이후에 label 이 바뀌거나 이미지가 삭제되어도 바뀌지 않는다.
- 이미지의 명령을 실행하는 kernel group(`runs_image_command`)은 세션을 생성할 때 이미지의 ENTRYPOINT 와 CMD 를 `image_command` 에 저장하므로, 이후에 다시 스캔해도 바뀌지 않는다. 시작 명령이 없는 replica 의 group 과 생성 요청에서 선택한 세션의 group 이 이 명령을 실행하고, 저장되지 않은 명령을 선택한 요청은 Conflict 로 거부한다. NULL 은 저장되지 않은 명령이고 빈 배열은 명령이 없는 이미지이다.
- session create 의 kernel 은 `cluster_idx` 를 role 안에서 1 부터 매기고 hostname 은 `<role><cluster_idx>` 이다(main 의 `expand_kernel_groups_rule` 과 같다). 이름 없는 mount 의 도착 경로는 `/home/work/<vfolder 이름>` 이다.
- session 생성은 kernel group 을 넣기 전에 요청한 장치 종류를 id 순서로 `FOR KEY SHARE` 잠근다. merge 가 두 종류를 id 순서로 잠그므로 교착하지 않는다.
- kernel 관측도 기록한 장치의 장치 종류를 같은 순서로 잠근 뒤 kernel 에 기록한다. node 보고 뒤의 채우기도 같고, 그다음 잠긴 kernel 은 건너뛴다. node 보고의 트랜잭션은 kernel 을 잠그지 않는다.

## session 의 app 은 별도의 잠금과 요청을 가진다

- API 서버의 세션 생성은 앱마다의 ingress 게이트웨이 그룹 목록을 받는다. 앱의 항목 하나라도 이름이나 포트가 있으면 그 앱의 모든 항목을 세션과 함께 ingress frontend 로 만들고, 그 밖의 앱은 그룹만 `session_apps` 에 저장한다. 빈 목록으로 생성한 세션은 `sessions.ingress_on_app_start` 가 false 이다. replica 의 세션은 목록이 없으므로 true 이다.
- 세션 생성은 목록의 그룹을 id 순서로 `FOR SHARE` 로 잠근 뒤 허용을 확인한다. 그룹의 해제와 purge 는 생성의 commit 을 기다리고, 먼저 commit 한 해제는 거부 사유가 된다. 그룹만 저장하는 항목은 `ingressclaim.Create` 를 거치지 않으므로 이 잠금이 필요하다. 자원 그룹은 그 뒤에 잠기므로, 자원 그룹을 `FOR SHARE` 보다 강하게 잠근 쓰기는 ingress gateway 그룹을 기다리지 않아야 교착이 없다.
- 앱 시작(`StartApp`)은 ingress 가 없는 HTTP 앱이면 요청과 같은 트랜잭션에서 `CreateAppIngress` 를 호출한다. replica 세션, 빈 목록으로 생성한 세션, 64자를 넘는 이름은 제외한다. 쓰기 전에 생성 여부를 읽어 ingress 의 CREATE 를 묻고 session row 를 잠근 뒤 다시 읽는다. 잠근 뒤에만 생성해야 하면 conflict 이므로, 그 검사 없이 ingress 가 생기지 않는다. 앱 요청은 그 앱의 ingress 와 함께 읽고, API 는 ingress 의 READ 가 있는 호출자에게 응답한다.
- 저장한 그룹이 purge 되면 FK 가 `session_apps` 의 그룹을 NULL 로 설정한다.
- session 앱의 시작과 중지 요청(`session_app_requests`)은 session 의 field 이다. API 서버는 session row 를 잠근 뒤 같은 main 커널과 앱의 `pending` 요청을 `superseded` 로 끝내고 새 `pending` 요청을 기록한다. 커널과 앱마다 `pending` 요청이 하나임은 partial unique index 가 보장한다. `running` 요청은 대체하지 않는다. worker 의 routine(`worker/periodic/sessionapp`, store 는 `store/worker/sessionapp`)은 kernel 을 호출하기 전에 `pending` 을 `running` 으로 변경해 commit 하고, 같은 커널과 앱에 `running` 이 있으면 다음 요청을 가져오지 않는다. 끝난 session 이나 kernel, current 가 아닌 kernel 의 요청은 전달하지 않고 `failed` 로 끝낸다. 끝내는 쓰기는 `status = 'running'` 이 조건이다. API 서버는 요청을 commit 한 뒤 `session_app_request` 를 알려 routine 을 깨운다. 알림이 없으면 routine 이 2초마다 `pending` 요청을 읽는다. `running` 요청은 lease 를 얻은 직후, claim 에러 직후, 그리고 1분마다 partial index 로 읽는다. 인자와 환경 변수의 값은 API 응답, 에러, audit record 에 넣지 않는다. 요청은 session 의 READ 로 session 아래에서 검색하고 id 로 조회한다. 끝난(`succeeded`, `failed`, `superseded`) 요청은 `sessions` 보관 기간 정책이 `updated_at` 부터 세어 삭제하므로, 요청을 끝내는 쓰기는 `updated_at` 을 함께 변경한다.

## policy 는 생성 시 검사하고 센다

- session API 는 `max_tier`, `max_containers_per_session` 같은 정책 값을 적용되는 정책 중 가장 낮은 값으로 검사한다. domain 범위 검색은 공통 패키지에 형태가 없어 `NotImplemented` 로 거부한다. kernel group relation filter(`kernelGroupEnviron`, `kernelGroupResourceSlots`)는 session 의 kernel group 을 거치는 두 단계 relation 이다. scoped 검색에서 agent 의 `sessions`, `kernels` filter 와 session group 의 `sessions` filter 는 호출자가 읽을 수 있는 session 만 보므로 읽을 수 없는 관련 row 는 없는 것으로 보인다. `Gate.Unrestricted` 를 통과하는 호출자와 global(admin) 검색은 제한하지 않는다. 정수 filter 와 label filter 는 처리한다. NULL 을 담을 수 있는 column(`tag`, `batch_timeout_sec`, `network_id`, `session_group_id`, `replica_id`, `user_id`, `requested_starts_at`, `started_at`, `terminated_at`)의 not 연산은 NULL row 도 고른다.
- session create 는 사용자, project, domain 마다 자기 `resourcePolicyId` 의 정책(모든 자원 그룹을 합친 대기 세션)과 자원 그룹 연결의 정책(그 그룹의 대기 세션)을 따로 센다. 센 뒤 insert 까지 세 owner 의 advisory lock 을 잡는다. 요청이 이름 지은 image, vfolder, network, session group, 의존 세션의 READ 는 `References()` 로 pipeline 이 쓰기 전에 결정하고 거부는 거부로 기록된다. 세션 프로필이 채우는 image 와 vfolder 는 프로필을 푼 뒤에야 알 수 있어 쓰기 안에서 `Gate.Single` 로 본다.
- mount 는 vfolder 의 READ 를, rw mount 는 UPDATE 까지 gate 에 묻는다. 그다음 저장 트랜잭션 안에서 프로필까지 푼 plan 의 모든 mount 에 대해, `store/common/vfoldermount` 가 읽은 값으로 `vfolder.CheckMount` 가 세션 사용자의 mount 상한과 저장소 정책을 판정한다.
  - 요청 권한은 `vfolder.RequestedMountPermission` 이 해석한다(적지 않으면 `ro`, `wd` 는 `rw`). gate, 판정, 저장이 그 값을 쓴다. `none` 을 포함한 그 밖의 값은 Forbidden 이다.
  - gate 는 요청한 사용자의 READ 와 UPDATE 를 판정한다. 세션 사용자가 다른 사람인 경우 그 사용자의 READ 와 UPDATE 를 사용자 row 의 시스템 역할로 권한 그래프에서 읽는다. superadmin 은 둘 다 가지고, monitor 는 그래프가 주는 권한에 더해 READ 를 가진다.
  - 세션 사용자에게 UPDATE 가 없는 vfolder 의 rw mount 는 Forbidden 이다.
  - ro 로 낮추지 않고 예외 역할이 없다.

## session 의 읽기는 session 의 READ 로 판정한다

- session 응답의 domain, main kernel group, allocation, 의존 세션은 `Details` 가 목록 전체에 대해 한 번에 읽는다. REST 의 `dependencies` 는 읽을 수 있는 의존 세션만 `BulkGet` 으로 한 번 더 읽어 채우고, `designated_agents` 는 agent 엔티티의 읽기가 없어 비어 있다. GraphQL 의 `Session.kernelGroups`, `kernels`, `mainKernelGroup`, `KernelGroup.kernels` 는 요청 안의 부모를 모아 `KernelGroupsOf`, `CurrentKernelsOf` 로 한 번에 읽는다.
- session 의 kernel group 과 kernel 은 session 의 READ 로 한 번에 읽고, filter, 정렬, page 는 `domain/session` 의 `SelectKernelGroups`, `SelectKernels` 가 메모리에서 한다.
- session REST 응답의 `domain_id`, `main_kernel_group_id`, `resource_allocation` 은 store 의 `Detail` 한 번으로 읽는다. `designated_agents` 는 읽는 store 가 없어 빈 목록이다.
- session 목록의 모든 정렬 field 는 `sessions` 의 index 가 처리한다(`TestSearchOrdersAreServedByAnIndex`). kernel 목록 필터의 `sessionId` 는 부모 session 의 kernel 에 적용한다.
- session 의 kernel 목록은 rerun 으로 끝난 kernel 까지 읽고, `state` 조건이 없으면 현재 kernel 만 남긴다(`SelectKernels`).
- kernel 과 kernel group 은 `BulkGetKernels`, `BulkGetKernelGroups` 가 id 로 읽는다. `rbac.BulkFieldOwners` 와 `FieldOwners` 로 소유 session 을 transaction 안에서 찾아 그 session 의 READ 로 gate 한다. 다른 사용자의 session 에 속한 id 와 없는 id 는 같은 실패다. `Kernel`, `KernelGroup` node 로더와 REST `GetKernel` 이 이것을 쓴다.
- session 조회는 `resource_allocations` 와 `kernel_devices` 를 커널 id 로 읽습니다. replica 의 row 는 커널 id 가 없고 어느 session 에도 속하지 않습니다.
- 대기 사유는 `Detail` 의 일부라서 모든 session 응답에 있다. session 이 `pending` 을 벗어난 후에도 row 가 남을 수 있어 `Details` 는 `pending` session 의 것만 읽는다. 저장된 설명은 session 이 기다리는 대상을 담으므로 READ 판정을 거쳐 보인다. 의존 설명은 `depends_on` 의 READ 가 필요하고(NULL 이면 가린다), 한도 설명은 한도를 정한 policy 를 저장하지 않으므로 그 session 에 적용되는 `limit_scope` 의 policy 모두의 READ 가 필요하다. 적용되는 policy 가 없어도 가린다. 두 판정은 store 가 한 번의 읽기에 있는 모든 session 에 대해 하므로 GraphQL 과 REST 의 답이 같고, 목록에서 session 마다 판정이 늘지 않는다.
- 한도 설명은 사유를 적은 시점의 policy 값을 담고, 판정은 지금 적용되는 policy 로 한다. policy 를 교체하거나 자원 그룹 연결을 해제한 직후에는 사유를 다시 적기 전까지, 지금 policy 를 읽을 수 있는 호출자에게 이전 policy 의 값이 보일 수 있다.

## GPU slot 은 device memory 로 센다

- session 의 GPU slot 은 `cuda.mem` 하나다. `kernel_groups.cuda_devices` 는 kernel 하나가 받을 전체 장치 수이고(그 kernel 의 `cuda.mem` allocation 은 `requested` 가 0 이며 `ReserveAllocations` 가 `reserved` 를 `cuda_devices` × kernel 의 `device_memory` 로 확정한다), worker 의 배치는 `FindAgents` 가 준 agent 를 순서대로 `devicecount` 와 `gpufit` 으로 보고 첫 agent 와 kernel 마다의 장치 종류, 메모리를 `kernels` 에 기록한다. 장치는 agent 를 잠근 뒤 다시 읽어 판정한다. 배치 후보 조회는 같은 판정으로 GPU 를 받을 agent 가 없는 session 을 빼고, 한 번에 16 page(page 는 후보 한도)까지 읽은 뒤 다음 조회에서 이어 읽는다. 이 조회는 snapshot 없이 pool 로 읽는다. 잘못 고른 후보는 잠금 뒤 다시 판정하는 배치에서 대기한다. 배치 계산 API(`session.Placement`)는 같은 장치와 점유를 `devicecount` 로 읽어 `gpufit` 으로 판정하므로 배치가 고를 agent 와 장치 종류로 응답한다. 들어갈 수 없는 요청의 slot 과 장치 종류별 GPU 부족량은 노드 하나의 `gpufit.Measure` 한 번에서 함께 나온다. 이 측정은 kernel 을 배치와 같은 순서로 놓는다. `ReserveAllocations` 는 `requested` 도 정산량으로 변경하고, 한도 조회(`UserExceeds`, `ProjectExceeds`, `DomainExceeds`)는 배치를 기록한 뒤 실행해 장치 단위 kernel 을 `cuda_devices` × kernel 의 장치 메모리로 센다. 생성 때의 pending 한도는 장치 단위를 세지 않는다. `scheduling_profiles.cuda_share_unit_memory` 는 `cuda.shares` 하나의 메모리다.
- `dbtest.New` 의 DB 에는 `cuda.mem` slot 이 없다. store 의 테스트가 아닌 코드는 `dbtest/seed` 를 import 하지 않으므로 `sessionstoretest` 는 자체 SQL 로 만든다.
