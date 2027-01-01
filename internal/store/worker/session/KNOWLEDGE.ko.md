# session worker store

session 배치와 deployment 의 replica session 을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## scheduler 의 lock 은 배치의 순서만 정한다

- scheduler 의 advisory lock 은 배정끼리만 순서를 정합니다. 한 scan 의 대기 세션 사이의 순서는 이 lock 이 아니라 배치 전이의 `Ordered`(`domain/worker.Transition`)가 정합니다. Reconciler 가 그 세션들을 묶음 하나로 적용한 후에 다시 조회합니다. 배정은 고른 agent 를 `FOR SHARE` 로 잠급니다. 이동 및 `schedulable` 변경과 충돌하고, 다른 shared lock 이나 외래 키 확인과는 충돌하지 않습니다. 바뀐 agent 를 고른 세션은 `pending` 으로 남습니다.

## replica session 은 API 의 규칙을 따른다

- deployment 의 replica session 은 worker store 가 deployment store 의 트랜잭션 안에서 만든다(`workersession.ReplicaSessions`, `workerdeployment.Sessions` 의 구현). 세션 생성 규칙은 API 서버와 같은 `domain/session` 함수를 쓴다: 계획(`CreateInput.Resolve`)과 GPU slot 변환(`cuda.shares`, `cuda.device` 를 `cuda.mem` 과 장치 수로), 필수 slot 이 있는지(API 생성이 거절하는 필수 slot 의 0 요청은 검사하지 않아, 그 규칙 이전에 만든 deployment 의 replica 가 계속 만들어진다), image 상태, mount 목적지, resource group 의 agent. 프로필은 API 와 같은 순서로(project, 소유자 개인값, 사용자, domain, resource group) 합치고, project 가 ready 이고 소유자와 같은 domain 인지, resource group 을 project 와 domain 이 쓸 수 있고 소유자가 project 의 멤버인지 확인한다(사용자는 자기 연결이 필요 없다). 세션 생성과 effective limits 조회도 같은 조건이다: 그룹이 활성이고 project 와 domain 에 연결되며 세션 소유자가 project 의 멤버다. `Project.usableResourceGroups`(`SearchUsable`)는 같은 조건을 소유자의 멤버 조건 없이 읽고, 호출자에게 project 의 READ 를 요구한다. 기본 정렬은 `created_at` 내림차순이며 세션 생성이 고르는 `is_default DESC, name` 이 아니다. 기본 그룹은 `is_default` 필터로 따로 읽는다. revision 의 `cuda_devices` 가 0 보다 크면 `cuda.device` 입력으로 전달한다. `shmem` 은 revision 의 `resource_opts` 에서 읽고 다른 키는 거절한다. 권한은 검사하지 않고(deployment 는 만든 사용자의 권한으로 만들어졌다) resource policy 는 대기 세션 기준으로 `session.CheckPolicies` 로 검사한다. 실행 중 세션의 한도는 scheduler 가 지킨다. 규칙이 거절한 요청은 `Rejected` 로 돌려주고 행을 쓰지 않는다. 세션은 `session_type=inference` 이고 `sessions.replica_id` 로 replica 와 이어진다. 세션의 permission graph node 와 첫 이력 행은 API 서버의 생성과 같이 쓰고, 커널이 둘 이상이고 세션의 자원 그룹에 `network_driver` 가 있으면 세션이 소유하는 network 도 그 driver 로 만든다(없으면 Warn 로그만 남기고 만들지 않는다). 마운트하는 project `.local` vfolder 의 사용자 디렉터리 행도 API 와 같이 만들고 되돌린다. API 의 세션 생성을 변경하면 `ReplicaSessions` 도 변경한다. scale 은 만들 replica 가 있는 group 의 소유자, project, domain 락을 정렬해 한 번에 잡는다(API 생성과 같은 키). `resource_opts` 는 revision 과 preset 검증, 그리고 preset 과 합친 뒤의 revision 생성에서 `shmem` 외 키와 크기가 아닌 값을 400 으로 막으므로, 규칙 이전에 만든 preset 은 revision 생성에 쓰이면 거부된다. replica 세션 생성은 감사 대상이 아니고, deployment 생성과 스케일 요청이 감사된다.

## 스스로 끝난 커널의 release 는 로그 수집기를 기다린다

- release 유예(BEP-1103)는 `ReleaseCandidates` 가 판정한다. signal 이 `log` 인 data source 가 하나라도 등록된 동안 적용하며 노드의 data source 는 읽지 않는다. 이력 row 가 커널을 `creating` 이나 `running` 에서 `terminated` 로 전환했고 `terminated_at` 전에 요청된 강제 종료가 없으면 스스로 끝난 커널이다. 강제 전이도 같은 row 를 남기기 때문이다. 종료 요청을 받은 커널은 `terminating` 을 거치며 기다리지 않는다. 유예는 `kernels.terminated_at` 부터 세므로 재시작한 worker 는 남은 시간만 기다린다. Machine 은 `-poll-interval` 이 지나거나 kernel Machine 이 깨워진 때 후보를 다시 읽으므로 삭제는 유예보다 그만큼 늦을 수 있다.
- 유예 중인 끝난 Pod 는 GPU 를 잡지 않는다: Kubernetes 의 resourceclaim controller 가 terminal phase 인 Pod 의 reservation 을 삭제하고 claim 의 allocation 을 해제한다(Kubernetes 1.37, `pkg/controller/resourceclaim/controller.go`, `syncClaim` 의 `isPodDone`).
