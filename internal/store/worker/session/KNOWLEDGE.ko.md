# session worker store

session 배치와 deployment 의 replica session 을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## scheduler 의 lock 은 배치의 순서만 정한다

- scheduler 의 advisory lock 은 배정끼리만 순서를 정합니다. 한 scan 의 대기 세션 사이의 순서는 이 lock 이 아니라 배치 전이의 `Ordered`(`domain/worker.Transition`)가 정합니다. Reconciler 가 그 세션들을 묶음 하나로 적용한 후에 다시 조회합니다. 배정은 고른 agent 를 `FOR SHARE` 로 잠급니다. 이동 및 `schedulable` 변경과 충돌하고, 다른 shared lock 이나 외래 키 확인과는 충돌하지 않습니다. 바뀐 agent 를 고른 세션은 `pending` 으로 남습니다.

## 세션은 의존하는 세션을 기다린다

- 의존하는 세션이 모두 성공으로 종료된 뒤에 배치한다. 다르게 끝났거나 결과가 success 로 기록되지 않는(batch 가 아닌) 세션에 의존하면 사용자가 취소할 때까지 `pending` 이다. 후보 목록이 낡았을 수 있어 Apply 가 잠금 뒤에 조건을 다시 읽는다.
- 보존 삭제는 pending 이나 stopped 세션이 의존하는 끝난 세션을 남긴다. 그 세션을 삭제하면 `session_dependencies` row 가 함께 삭제되어 기다리던 세션이 시작한다. 시작 전에 멈춘 세션은 다시 pending 이 되므로 stopped 도 포함한다.

## 대기 중인 세션은 대기 사유를 가진다

- `session_wait_reasons` 는 worker 가 마지막으로 확인한 사유를 담는다. `ScheduleCandidates` 의 조건에서 제외된 세션은 Apply 에 오지 않으므로, 스캔의 끝에서 한 문장(`RecordWaitReasons`)이 분류한다. 조건이 그 문장과 `ScheduleCandidates` 두 곳에 있으므로 함께 수정한다.
- 이 문장은 달라진 사유만 기록한다. 그래서 설명에는 주기마다 바뀌는 값(현재 사용량, 남은 시간)을 넣지 않는다. 넣으면 스캔마다 모든 row 를 기록한다.
- `no_agent` 의 설명은 두 가지다. 분류는 빈 용량을 가진 agent 가 없음을, 배치와 GPU scan 은 GPU, 아키텍처, 지정 agent 조건에 맞는 agent 가 없음을 기록한다. 분류가 사유를 찾지 못하면 자기 설명의 row 와 자기가 찾는 다른 종류를 삭제하고, slot 한도와 배치나 GPU scan 의 `no_agent` 는 남긴다. 설명이 하나면 두 쪽이 서로의 row 를 번갈아 기록하거나, 후보 한도 밖 세션에 틀린 사유가 남는다.
- 동시 세션 수 한도는 Apply 에서도 같은 문장으로 기록하여 설명이 같다.
- 기록은 세션 row 를 기다리지 않는다. 다른 트랜잭션이 잠근 세션이나 의존 세션은 건너뛰고 다음 스캔이 기록한다. Apply 는 scheduler lock 아래에서 세션을 `FOR UPDATE` 로 잠그므로, 기다리면 교착할 수 있다. 잠근 후 상태를 다시 읽으므로 시작한 세션에는 사유가 남지 않는다.
- 스캔은 GPU scan 의 세션을 분류보다 먼저 기록한다. 그래서 스캔이 읽은 후 생긴 앞선 사유는 `no_agent` 로 덮이지 않는다.
- 기록이 실패하면 로그를 남기고 스케줄은 계속한다. Apply 는 사유를 savepoint 에서 기록하므로, 실패해도 이미 배치한 세션은 되돌리지 않는다.
- `pending` 을 벗어나는 세션의 row 는 이동하는 트랜잭션에서 삭제한다. 모든 이동은 `MoveSessions` 이고 `applying.move` 와 `placing.run` 이 호출한다. 호출하는 곳을 더하면 row 삭제도 함께 한다.

## replica session 은 API 의 규칙을 따른다

- deployment 의 replica session 은 worker store 가 deployment store 의 트랜잭션 안에서 만든다(`workersession.ReplicaSessions`, `workerdeployment.Sessions` 의 구현). 세션 생성 규칙은 API 서버와 같은 `domain/session` 함수를 쓴다: 계획(`CreateInput.Resolve`)과 GPU slot 변환(`cuda.shares`, `cuda.device` 를 `cuda.mem` 과 장치 수로), 필수 slot 이 있는지(API 생성이 거절하는 필수 slot 의 0 요청은 검사하지 않아, 그 규칙 이전에 만든 deployment 의 replica 가 계속 만들어진다), image 상태, mount 목적지, resource group 의 agent. project 가 ready 이고 소유자와 같은 domain 인지, resource group 을 project 와 domain 이 쓸 수 있고 소유자가 project 의 멤버인지 확인한다(사용자는 자기 연결이 필요 없다). 세션 생성과 effective limits 조회도 같은 조건이다: 그룹이 활성이고 project 와 domain 에 연결되며 세션 소유자가 project 의 멤버다. `Project.usableResourceGroups`(`SearchUsable`)는 같은 조건을 소유자의 멤버 조건 없이 읽고, 호출자에게 project 의 READ 를 요구한다. 기본 정렬은 `created_at` 내림차순이며 세션 생성이 고르는 `is_default DESC, name` 이 아니다. 기본 그룹은 `is_default` 필터로 따로 읽는다. revision 의 `cuda_devices` 가 0 보다 크면 `cuda.device` 입력으로 전달한다. `shmem` 은 revision 의 `resource_opts` 에서 읽고 다른 키는 거절한다. 권한은 검사하지 않고(deployment 는 만든 사용자의 권한으로 만들어졌다) resource policy 는 대기 세션 기준으로 `session.CheckPolicies` 로 검사한다. 실행 중 세션의 한도는 scheduler 가 지킨다. 규칙이 거절한 요청은 `Rejected` 로 돌려주고 행을 쓰지 않는다. 세션은 `session_type=inference` 이고 `sessions.replica_id` 로 replica 와 이어진다. 세션의 permission graph node 와 첫 이력 행은 API 서버의 생성과 같이 쓰고, 커널이 둘 이상이고 세션의 자원 그룹에 `network_driver` 가 있으면 세션이 소유하는 network 도 그 driver 로 만든다(없으면 Warn 로그만 남기고 만들지 않는다). 마운트하는 project `.local` vfolder 의 사용자 디렉터리 행도 API 와 같이 만들고 되돌린다. API 의 세션 생성을 변경하면 `ReplicaSessions` 도 변경한다. scale 은 만들 replica 가 있는 group 의 소유자, project, domain 락을 정렬해 한 번에 잡는다(API 생성과 같은 키). `resource_opts` 는 revision 과 preset 검증, 그리고 preset 과 합친 뒤의 revision 생성에서 `shmem` 외 키와 크기가 아닌 값을 400 으로 막으므로, 규칙 이전에 만든 preset 은 revision 생성에 쓰이면 거부된다. replica 세션 생성은 감사 대상이 아니고, deployment 생성과 스케일 요청이 감사된다.
- 후보 조회와 대기 사유 분류는 session 없이 실행 중인 replica 를 scan 마다 한 번, 범위 없이 읽어 함께 씁니다. 배치의 판정은 잠금 후에 정책의 범위로 다시 읽습니다.
- replica 는 완성된 revision 으로만 만들며, 프로필을 읽지 않고 revision 의 값을 프로필 하나로 전달합니다. 자원 그룹 연결의 resource policy 는 `sessionprofile.Reader.AssignedPolicies` 로 읽습니다. column 의 뜻은 [deployment store](../../api/deployment/KNOWLEDGE.ko.md) 에 있습니다.
- `resource_opts` 의 `shmem` 은 `resourceopts.StoredShmem` 으로 읽습니다. 세션 프로필의 공유 메모리 0 을 저장한 text `"0"` 을 받습니다.
- 이 store 는 `resource_allocations` 와 `kernel_devices` 의 row 를 커널 id 로 읽고 씁니다. session 이 없는 replica 의 row 에는 커널 id 가 없습니다.
- revision 의 지표 주소는 health check 처럼 replica 의 main 커널에만 넣어 runtime 에 전달합니다(`KernelRequests`). runtime 은 이 값을 spec hash 에 넣지 않으므로, 먼저 만든 Pod 는 이 값 없이 계속 실행합니다.

## 스스로 끝난 커널의 release 는 로그 수집기를 기다린다

- release 유예(BEP-1103)는 `ReleaseCandidates` 가 판정한다. signal 이 `log` 인 data source 가 하나라도 등록된 동안 적용하며 노드의 data source 는 읽지 않는다. session 의 desired state 가 아직 `running` 이거나 이력 row 가 커널을 `creating` 이나 `running` 에서 `terminated` 로 전환했고, `terminated_at` 전에 요청된 강제 종료가 없으면 스스로 끝난 커널이다. 강제 전이도 같은 row 를 남기기 때문이다. 커널이 스스로 끝나도 `sessions.desired_state` 는 `running` 이므로, 거의 동시에 끝나 `terminating` 으로 전환된 후 요청 전에 `terminated` 로 관측된 다른 커널도 기다린다. 이 값은 종료, 정지, 시작 요청만 변경하며 시작 요청은 `running` 으로 되돌린다. 따라서 정지한 session 을 유예 안에 다시 시작하면 이전 커널의 release 가 유예만큼 늦어질 수 있고, 재시작은 이를 기다리지 않는다. 끝났지만 아직 관측되지 않은 다른 커널은 종료 요청을 받아 유예 없이 삭제된다. 유예는 `kernels.terminated_at` 부터 세므로 재시작한 worker 는 남은 시간만 기다린다. Machine 은 `-poll-interval` 이 지나거나 kernel Machine 이 깨워진 때 후보를 다시 읽으므로 삭제는 유예보다 그만큼 늦을 수 있다.
- 유예 중인 끝난 Pod 는 GPU 를 잡지 않는다: Kubernetes 의 resourceclaim controller 가 terminal phase 인 Pod 의 reservation 을 삭제하고 claim 의 allocation 을 해제한다(Kubernetes 1.37, `pkg/controller/resourceclaim/controller.go`, `syncClaim` 의 `isPodDone`).

## main 커널이 실행의 release 를 맡는다

- 실행은 함께 만든 세션의 커널들입니다(생성, 또는 재시작이나 시작 한 번). 같은 `kernels.created_at` 을 가지므로 실행을 나타내는 column 이나 migration 이 필요 없습니다.
- 실행의 main 커널은 role `main` 의 첫 커널(`cluster_idx` 1)입니다. `local_rank` 는 커널 그룹 순서를 따르므로 다른 그룹이 앞에 있으면 0 이 아닙니다.
- 실행이 함께 쓰는 것(세션의 PodGroup 과 NetworkPolicy)은 main 커널의 release 에서 삭제합니다. `ReleaseCandidates` 는 실행의 다른 커널이 release 되지 않은 동안 main 커널을 제외하고, 종료 요청은 main 커널의 release 를 기록하지 않습니다(`MarkTerminationReleased`). 실행의 release 가 성공하기 전까지 DB 에 main 커널이 release 되지 않은 것으로 남으므로 다시 시작한 worker 가 다시 요청합니다.
- 세션이 아직 `running` 을 원하는 상태에서 `terminating` 으로 전환된 main 커널(재시작, 또는 먼저 끝난 다른 커널)은 종료 요청의 기록이 없으므로 위의 release 유예가 적용됩니다.

## 환경이 실행하는 group 의 container 내용

- `ReplicaContents.Container` 는 세션 replica 와 같은 규칙으로 내용을 만들고 세션은 만들지 않습니다. 쓰는 것은 사용자 디렉터리뿐입니다. 대기 중 세션 한도는 세션이 없으므로 검사하지 않습니다.
- 의존 배포의 주소와 토큰은 세션의 kernel 과 같은 reader 하나가 읽습니다. 값이 없는 component 는 `deployment.MissingComponents` 가 정합니다.
- 의존 배포의 주소와 토큰은 첫 적용부터 모두 넣습니다. 하나라도 모르면 적용을 미룹니다. 환경이 적용된 리비전에 새 이름을 더하는 적용을 거부하기 때문입니다.
- 실패한 사용자 디렉터리는 별도 code 가 아니라 대기의 사유입니다. code 가 하나인 사유는 history 에서 합쳐져 backoff 가 커지고, 디렉터리도 그 간격으로 다시 요청합니다.
- 사용자 환경 변수는 모두 `SecretEnv` 입니다.
- 장치 전체를 요청하는 경우 node 가 정해지지 않았으므로 자원 그룹의 model 에 맞는 가장 작은 장치의 메모리를 조건으로 넣습니다.
- 장치 전체 요청이 아닌 `cuda.mem` 0 은 GPU 요청이 아닙니다. scheduler 가 세션을 읽는 것과 같이 replica 의 내용에 GPU 조건을 두지 않습니다.

## 세션 없는 replica 의 사용량 한도

- 배치와 대기 사유는 `replicausage` 가 계산한 값을 세션에 더해 판정합니다. replica 하나가 세션 하나입니다.
- replica group 의 수는 `CheckReplicas` 가 배치와 같은 query 로 판정합니다. 소유자 lock 다음에 scheduler lock 을 잡습니다.
- 교체 중인 replica group 은 교체되는 리비전의 몫과 새 리비전의 surge 를 함께 판정합니다.
- 세션 replica 의 배치는 자기 replica group 의 자리 하나를 빼고 판정합니다(`Filter.Placing`). 환경의 replica 가 채우지 않은 자리만 뺍니다. group 의 다른 세션과 환경 replica 의 몫은 그대로 셉니다.
- `CheckReplicas` 는 수가 아니라 전후 사용량의 비교로 판정합니다. 수가 줄어도 늘어나는 자원이 있으면 판정합니다.
