# deployment store

API 서버와 worker 의 deployment, deployment group store 를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 소유된 deployment 는 `deployment` 의 권한으로 판단한다

- model deployment 는 자신의 graph node 와 권한 타입이 없습니다(BEP-1092). node, 권한 타입, share cap 은 같은 id 의 `deployment` 것이므로 deployment 나 그 field 를 판단하는 경로에 소유자를 위한 규칙이 필요 없습니다.
- model 동작은 `deployment` 타입과 deployment 의 id 를 지정합니다. 감사 기록, 라벨, share 도 deployment 의 것입니다. id 타입은 `entity.DeploymentID` 이고 에러 종류도 `deployment` 입니다.
- model revision 은 장치 수(`cuda_devices`)도 자신의 column 에 저장합니다. history 한도가 deployment revision 을 삭제해도 값이 남습니다.
- `0114_model_deployments_as_deployments.sql` 이 `model_deployment` 타입의 node, share, 라벨, field, 감사 기록, 권한 비트를 `deployment` 로 옮겼습니다. graph 간선은 판단에 쓰던 `model_deployment` node 의 것을 따르고, `deployment` node 에만 있던 간선은 삭제합니다. 테스트는 `store/common/migrate/model_deployments_as_deployments_test.go` 입니다.

## revision 의 mount 는 `checkFolders` 에서 판정한다

- mount 는 folder 의 READ 를, rw mount 는 UPDATE 까지 gate 에 묻습니다. 그다음 revision 을 생성하는 모든 경로가 지나는 `checkFolders` 가, `store/common/vfoldermount` 가 읽은 값으로 `vfolder.CheckMount` 를 호출해 요청한 사용자의 mount 상한과 저장소 정책을 판정합니다. 요청 권한은 `vfolder.RequestedMountPermission` 이 해석합니다. ro 로 낮추지 않고 예외 역할이 없습니다.

## 완성된 revision

replica 를 생성할 때 세션 프로필의 값을 추가하지 않습니다(BEP-1110). revision 의 `content_complete` 가 거짓이면 아래 column 을 읽지 않고, `store/worker/deployment` 는 그 revision 의 replica 를 생성하지 않습니다. 실행 중인 replica 는 유지합니다. revision 을 복사하는 경로는 이 column 들을 함께 복사합니다.

- revision 을 생성하는 api 는 `completeRevision` 에서 deployment 소유자에게 적용되는 프로필을 `deployment.CompleteRevision` 으로 합칩니다.
- 프로필의 mount 는 revision 에 mount 가 하나도 없을 때만 사용합니다. model folder 도 mount 입니다.
- 프로필의 mount 는 요청 사용자가 folder 의 READ(rw 는 UPDATE 까지)를 갖는지 gate 에 묻고, 거부 에러에 folder id 를 표시합니다. 권한 상한과 저장소 정책은 요청의 mount 와 같이 `checkFolders` 가 판정합니다.
- 프로필의 slot 은 요청의 slot 과 같이 `resourceopts.RequiredSlotRefusal` 로 확인해, 0 으로 지정한 필수 slot 을 거부합니다. GPU slot 은 변환 전의 값도 확인합니다.
- 권한이 `none` 인 프로필 mount 는 거부합니다. destination 이 없는 mount 는 `/home/work/<vfolder 이름>` 으로, 프로필의 공유 메모리는 요청과 같은 text 로 저장합니다. `"0"` 은 replica 만 읽고 요청에서는 거부됩니다.
- deployment group 의 component 는 저장할 때 완성해 `spec` 의 `Revision.content` 에 둡니다. `content` 가 없는 `spec` 은 완성되지 않은 것이고 worker 는 `content_complete` 를 거짓으로 넣습니다.

| column | 뜻 | NULL, 빈 값 |
|---|---|---|
| `content_complete` | 내용이 완성됨 | 거짓: 완성되지 않음 |
| `container_uid` | kernel 을 실행할 uid | NULL: agent 가 정함 |
| `container_main_gid` | main gid | NULL: agent 가 정함 |
| `supplementary_gids` | 추가 gid | 빈 배열: 없음 |
| `use_sudo` | sudo 허용 | 거짓: 허용하지 않음 |
| `interpolation_delimiters` | 환경 변수를 치환하는 구분자 `[{"start","end"}]` | NULL: 기본 구분자 |
| `image_command` | 이미지의 ENTRYPOINT 와 CMD 를 이은 값 | NULL: 알지 못해 생성할 때 이미지에서 읽음. 빈 배열: 둘 다 없음 |
| `image_service_ports` | 이미지의 label `ai.backend.service-ports` 값(관리자가 지정한 값이 우선) | 빈 문자열: 앱 없음 |

- 완성된 revision 은 resource slot, mount, `environ`, `resource_opts` 의 `shmem`, `bootstrap_script` 에도 프로필에서 합친 값까지 저장합니다. 비어 있으면 없는 값입니다.
- `startup_command` 가 있으면 `image_command` 를 사용하지 않습니다.
- `store/worker/deployment` 는 완성된 revision 의 column 을 `ReplicaSession.Content` 로 세션 생성에 전달합니다.

### 완성되지 않은 revision 의 완성

`worker/periodic/revisioncontent` 작업(`store/worker/revisioncontent`)이 주기마다 내용을 만들어 저장합니다.

- 대상은 종료 중이 아닌 deployment 의 revision 입니다. model revision 은 port 가 생긴 후입니다.
- 값은 `deployment.CompleteRevision` 이 지금 replica 가 읽을 세션 프로필로 만듭니다.
- revision 에 이미 있는 mount 는 판정하지 않고 유지합니다. 삭제된 vfolder 의 mount 만 있는 revision 은 mount 가 없는 것으로 봅니다.
- 소유자, project, domain, resource group 이 없으면 프로필 값 없이 완성하고 그 사유를 이력에 남깁니다.
- 프로필 mount 는 deployment 소유자 기준으로 판정합니다: vfolder 의 READ(rw 는 UPDATE 도)와 `vfolder.CheckMount`. 통과하지 못한 mount, 삭제된 vfolder, ready 사용자가 아닌 소유자의 mount 는 뺍니다.
- 뺀 mount 는 deployment 이력의 `complete_content:<revision id>` 단계 성공 행에 사유와 함께 남깁니다.
- 저장할 수 없는 값(겹치는 목적지, 해석할 수 없는 `environ`, `resource_opts`, GPU slot, 사용할 수 없는 slot 종류)이 있는 revision 은 완성되지 않고, 같은 단계의 실패 행에 사유가 남습니다. 같은 실패는 그 행의 시도 수를 올립니다.
- deploying timeout 은 target revision 이 내용을 기다리는 시간을 세지 않고, 완성할 때 다시 시작합니다. 실패 이력이 있는 revision 과 port 가 없는 model revision 은 기존대로 timeout 이 적용됩니다.

## deployment group 의 row

- group row 를 삭제하면 component 와 의존이 cascade 로 삭제됩니다(`migrations/0089_deployment_groups.sql`). 의존 관계의 접근 토큰은 같은 트랜잭션에서 먼저 삭제하며, component 를 삭제할 때도 같습니다. project 와 user 의 purge 는 group row 가 남아 있으면 기다립니다.
- `depends_on_component_id` 의 FK 는 commit 시점에 검사합니다. 즉시 검사는 group 삭제의 cascade 도중에 실패할 수 있습니다. 다른 component 가 의존하는 component 의 삭제는 문장이 아니라 commit 에서 실패하므로, 요청을 409 로 거부하려면 삭제 전에 의존을 조회해야 합니다.
- 제약과 cascade 의 검사는 `store/common/migrate/deployment_groups_test.go` 에 있습니다.
- component 의 `ready_at` 은 한 번 준비됐는지를 기록합니다(`migrations/0092_deployment_group_component_ready_at.sql`). `creating`, `ready` group 모두 의존 대기 시간은 준비된 적이 없는 component 에만 적용합니다(`store/worker/deploymentgroup/doc.go`).

## deployment 에는 soft delete 가 없다

- soft delete 가 없는 entity 의 종료 요청은 `standard` 에 그 함수가 생길 때까지 deployment 만의 임시 예외입니다. store 의 `pipeline.Writer` 타입이 `desired_state` 를 쓰고 history 기록과 wakeup 을 직접 호출합니다. `standard` 에 함수가 생기면 그 함수를 호출하도록 교체합니다.

## worker 는 rollout 을 진행하고 revision 을 채운다

- `store/worker/deployment` 의 Step 은 candidates(`ids` NULL, 그 phase 의 backoff, limit)와 트랜잭션 안 재확인(batch 의 `ids`, backoff 없음)을 쿼리 하나로 한다. 그 쿼리는 state 와 조건이 literal 이어서 state 의 partial index 를 쓴다.
- rollout 은 ingress frontend 가 `pending` 인 동안 다음 비율로 넘어가지 않고, 전환이나 되돌리기에서 제외된 replica group 을 종료하지 않는다. `url` 이 없고 `Options.AddressRecheck` 뒤에 다시 써도 ext_authz 설정이 없거나 Envoy Gateway 의 status 가 없는 frontend 는 예외다. 열린 적이 없고 지금은 열 수 없다. 그런 frontend 를 두고 넘어간 비율은 `traffic_applied_at` 이 기록되지 않는다. 단계 간격은 비율을 쓴 시각과 `pending` 이 아닌 frontend 의 마지막 state 변경 시각 중 뒤의 것부터 센다.
- `replica_groups.session_group_id` 는 replica 를 세션으로 실행하지 않는 group 에서 NULL 이다. 그 group 은 수 조정의 후보가 아니어서 세션을 실행하는 group 의 batch 자리를 차지하지 않고, group 종료와 deployment purge 는 그 group 의 session group 을 삭제하지 않는다.
- `ingressclaim.Writer.RecordTrafficApplied` 는 비율을 쓴 뒤 pending 이 없어진 때를 `deployments.traffic_applied_at` 에 저장한다. 값은 비율을 쓴 시각과 frontend 의 마지막 state 변경 시각 중 뒤의 것이다. 비율을 쓰는 쓰기(`PendRatio`), 주소 기록(`RecordAddresses`), frontend 해제(`ReleaseFrontend`)가 비율을 쓰는 쓰기와 같은 deployment 잠금 아래에서 호출하며, 비율을 쓰는 쓰기는 잠금 뒤의 `clock_timestamp()` 를 시각으로 쓴다.
- `traffic_applied_at` 은 group 이 아니라 deployment 에 둔다: group 을 frontend 뒤에 잠그면 group 을 잠근 뒤 frontend 를 pend 하는 쓰기와 교착한다.
- `store/worker/revisionports` 는 포트가 없는 model revision 의 포트와 health check 를 채운다. 트랜잭션 하나에서 deployment 를 먼저, revision 을 다음에 잠그고 포트가 없을 때만 쓴다. 여러 worker 가 동시에 실행해도 revision 마다 한 번 쓴다.

## deployment 는 revision 과 replica 가 선언한 값을 기록한다

- `replicas.ports_declared` 는 `worker/deployment` 가 replica 를 생성할 때 그 revision 에 포트가 있었는지이고, `worker/session` 은 참일 때만 main 커널의 요청에 revision 포트를 넣습니다. column 이 생기기 전의 replica 는 거짓이고 revision 에 포트가 있으면 교체합니다. revision 이 완성되지 않은 동안은 교체하지 않습니다.
- deployment revision 의 모델 값은 `model_revisions` 에 있다. 모델을 지정하지 않은 배포의 revision 은 model revision 이 없다.

## 환경이 실행하는 replica group

- replica 를 스스로 배치하는 환경의 group 은 `runtime_objects`(`replica_group_runtime`)로 표시합니다. 표시가 있으면 환경을 지금 아는지와 관계없이 세션을 만들지 않습니다. 세션으로 실행하던 group 을 환경이 아직 받아들이지 않은 경우는 예외입니다.
- 연결을 만들지 못했거나 worker 가 아직 읽지 않은 등록 환경은 replica 를 배치하는지 알 수 없습니다. 세션 replica 기록이 없는 그 환경의 group 은 세션으로도 환경으로도 시작하지 않고, apply 단계에 사유(`replica_group_unreached`)를 남깁니다. 연결을 만든 후 재시도 간격이 지나면 적용합니다.
- 적용 후보는 환경별로 번갈아 고릅니다. 응답하지 않는 환경의 group 은 후보로 남으므로 다른 환경의 group 자리를 남기기 위해서입니다. 환경이 둘 이상인 경우 무작위로 고른 환경부터 환경마다 따로 읽어, 환경이 limit 보다 많아도 모두 차례를 얻습니다.
- worker 는 환경의 연결을 만든 후 그 환경의 `Capabilities` 를 기록합니다. replica 를 배치하고 컨테이너 하나를 실행하는 환경의 자원 그룹에서 컨테이너가 둘 이상인 새 리비전은 거부합니다. 기록이 없으면 받고 worker 가 적용을 거부합니다. 이미 만든 리비전의 활성화는 전과 같습니다.
- 적용한 group 의 표시에는 의존 배포의 토큰과 주소 row 의 id 와 URL 의 hash 를 남기고 값은 남기지 않습니다. 새 토큰이나 주소가 주기 적용 전에 반영됩니다.
- 적용한 group 의 내용이 거부되거나 대기해도 수는 적용한 리비전 위에서 `Scale` 만으로 반영합니다. 수를 늘 줄일 수 있어야 하기 때문입니다. target 이 다른 리비전이면 적용한 수도 넘지 않습니다. 승인이 적용한 리비전의 것이면 승인한 수까지 반영합니다. 승인한 수보다 큰 요청은 늘리는 요청이며, 대기 중에만 사용량 한도의 승인을 받아 반영합니다. 그 밖에는 승인한 수를 넘지 않습니다. 두 판정이 함께 거부하면 실패 row 하나에 내용의 code 와 두 사유를 남깁니다.
- 승인한 수가 보낼 수보다 크거나 마지막 호출이 실패한 경우에는 수가 같아도 다시 보냅니다. 적용한 리비전의 승인이면 target 이 다른 리비전이어도 같습니다. 승인한 합이 그대로인 감소는 합의 나머지를 surge 로 기록합니다. 끝난 교체의 surge 승인은 호출 없이 낮춥니다.
- target 이 아닌 리비전이 거부되거나 대기하면 적용에서 뺍니다. Kubernetes 런타임은 Pod 나 ReplicaSet 이 쓰는 리비전의 Secret 을 남깁니다.
- 표시가 남은 group 의 deployment 는 purge 하지 않습니다. 환경이 아직 group 을 가지고 있을 수 있습니다.
- 거부한 group 을 환경에서 삭제하는 동안 새 apply 가 시작한 경우에는 표시의 `applying_at` 을 갱신해 다시 적용합니다.
- 종료한 group 은 삭제를 호출하고 호출 제한의 두 배가 지난 후 다시 호출한 뒤 없음을 확인해야 표시를 삭제합니다. 늦게 도착한 apply 까지 삭제하기 위해서입니다.
- apply 는 한 group 씩 계획, 호출, 기록합니다. 표시의 `applying_at` 이 그 호출 직전의 시각이어야 삭제 확인의 대기(호출 제한의 두 배)가 성립합니다.
  - 같은 내용의 재확인은 표시의 상태를 유지하므로 관측 이력을 더하지 않습니다.
- 표시와 환경을 맞추는 쿼리는 `id` 를 text 로 변환하지 않고 text 쪽을 uuid 로 변환합니다. primary key 를 사용하기 위해서입니다.
- 한 환경의 호출이 시간 초과되면 그 묶음의 같은 환경 group 은 호출하지 않고 표시와 실패 행 없이 남깁니다. worker 는 실행 환경을 처음 읽은 후 replica group 의 scan 을 깨웁니다.
- 환경이 보고한 replica 는 `runtime_id` 가 있고 세션이 없습니다. 세션을 읽는 단계는 건너뛰고 `worker/deployment` 가 보고대로 기록합니다.
  - 보고에서 빠진 replica 는 대기 시간 동안 계속 빠진 후에 종료합니다. 할당이 아직 없는 실행 중 replica 는 할당이 생길 때까지 fair share 에 계산하지 않습니다.
  - agent 나 GPU 리비전의 장치를 모르는 동안에는 replica 의 할당을 기록하지 않습니다.
  - 자원 slot 이 없는 리비전의 replica 는 기록할 할당이 없고, 보고에서 다른 것으로 보지 않는다.
  - 환경이 실행하는 group 의 replica 는 삭제가 확인되거나 환경이 삭제되면 종료합니다.
  - 표시가 없는 group 에는 아무것도 기록하지 않습니다. 다시 관측하지 않기 때문입니다.
- 환경은 group 의 replica 를 스스로 교체하므로 rolling 단계를 진행하지 않습니다. 환경이 마지막 target 을 받아들였고, 그 replica 가 요청한 수만큼 요청을 받고, 다른 리비전의 replica 가 없을 때 deploying 이 끝납니다. 받아들인 target 을 보지 않으면 이전 적용의 replica 로 끝날 수 있습니다.
- 첫 배포가 되돌려지면 group 에 리비전이 없습니다. 세션 group 이 모든 replica 를 멈추는 것처럼, 종료한 group 과 같이 환경에서 삭제합니다.
- 주소는 replica row 로만 group 이 요청을 받는지 판단합니다. 관측 job 이 그 row 를 기록하고 교체 중에는 frontend 를 pending 상태로 만듭니다. 적용 기록은 주소에 영향이 없습니다.
- 표시의 `applying_at` 이 받아들인 적용의 시각보다 뒤이면 적용 결과를 알 수 없습니다. 첫 배포를 포함해 다시 적용하고 deploying 을 끝내지 않으므로, 그런 적용 뒤의 되돌리기가 재확인 주기를 기다리지 않습니다.
- 삭제는 group 을 다시 사용한 후에 도착할 수 있습니다. job 은 호출 직전에 표시를 다시 읽고, 적용이 시작된 후에 기록하는 삭제는 그 적용을 기록되지 않은 것으로 만듭니다.
- 사용량을 아직 기록하지 않은 종료한 replica 가 있는 deployment 는 purge 하지 않습니다.
- 환경에 group 이 없음을 확인해 표시를 삭제할 때 남은 replica 를 종료로 기록하고 할당을 해제합니다.
- group 을 적용하기 전에 replica 수를 사용량 한도로 판정해 `replica_groups.approved_replica_count` 에 저장합니다. 교체 중의 surge 를 포함하고, 환경에는 surge 를 뺀 수를 전달합니다. 거부하면 저장한 수를 유지합니다. group 이 terminating 이 되거나 강제 종료되면 0 입니다.
- 어떤 적용도 승인한 수에 없는 surge 를 보내지 않습니다. 현재 리비전, 마지막으로 적용하거나 보낸 리비전, 관측한 replica 중 하나가 적용할 리비전과 다르면 교체 중이며(되돌리기 포함) surge 를 수와 함께 승인받습니다. 받아들인 호출이 리비전을 변경한 경우(`turned_at`)에는 그보다 `Options.ApplyCallTimeout` 넘게 뒤에 물은 보고의 replica 가 모두 기록될 때까지(`turn_seen_at`)도 교체 중입니다. 수락되지 않은 호출들의 리비전이 서로 다르면 `mixed` 를 기록합니다. 그 동안은 교체 중이며, 다음 수락에서 `turned_at` 을 기록합니다. 교체하는 것이 없는 group 과, surge 를 더하면 한도가 거부하는 되돌리기는 surge 0 과 1 이상의 unavailable 을 보냅니다.
- 한도 판정은 전후 사용량의 비교입니다. 수가 줄어도 리비전 때문에 늘어나는 자원이 있으면 판정합니다.
- 실패 row 의 backoff 중에는 요청을 다시 판정하지 않습니다. 한도의 거부 뒤에는 적용한 리비전을 승인한 수로, 내용의 거부나 대기 뒤에는 수를 줄이는 것만 반영합니다. 판정(한도, 내용) 뒤에 deployment 의 `updated_at` 이 바뀌었거나 의존하는 배포의 토큰이나 주소가 바뀌면 바로 다시 판정합니다.
- 적용한 적이 없는 group 은 거부되어도 표시를 만들지 않습니다.
- 교체 중에는 현재 리비전의 replica 를 승인했던 수, 관측, 이번 승인 수에서 surge 를 뺀 수 중 가장 큰 값으로 세고 새 리비전의 surge 를 더한 값도 비교합니다. 교체 중의 scale 은 두 ReplicaSet 을 모두 늘립니다. 되돌리는 중에는 시작 중이거나 실행 중인 replica 가 있는 다른 리비전을 같은 방식으로 세고, 둘 이상이면 slot 마다 가장 큰 쪽을 씁니다. 되돌리기를 승인할 때 남겨지는 리비전과 그 장치 메모리를 표시에 남기고 그 리비전의 `cuda.mem` 은 그 값으로 셉니다. 그런 리비전이 둘 이상이면 나머지는 승인한 리비전의 장치 메모리를 쓰므로, 승인한 리비전이 장치를 요청하지 않고 그 replica 에 할당 기록이 없으면 적게 셉니다. group 의 현재 리비전이 그 리비전인 동안만 셉니다.
- 늘리는 요청의 거부는 환경에 적용한 수를 줄이지 않습니다. 적용한 리비전이 있으면 적용한 수와 surge 로 계속 적용합니다.
  - 승인한 수가 적용한 수보다 크면(호출 결과를 모르는 경우) surge 를 더해 승인한 수를 넘지 않는 가장 큰 수와 적용한 수 중 큰 값을 적용합니다.
  - 승인한 수를 줄인 요청이 아직 적용되지 않았으면 surge 를 더해 승인한 수를 넘지 않는 가장 큰 수를 적용합니다.
  - 요청한 리비전이 group 의 현재 리비전이면(되돌리기) 유지하는 수를 그 리비전으로 판정해 적용하고, 거부되는 경우에 적용한 리비전을 유지합니다.
  - 승인한 되돌리기의 호출이 실패한 경우 거부의 backoff 중에도 저장한 수로 판정 없이 재확인 주기 뒤에 다시 적용합니다.
  - 승인한 리비전이 적용한 리비전과 다르면 적용한 수를 다시 판정한 후에 적용합니다.
  - 유지하는 수가 승인한 수보다 작으면 승인한 수도 낮춥니다. 교체 중의 감소는 교체되는 리비전에서 세는 수도 낮춥니다.
- 요청의 일부만 반영하는 적용(held)은 phase 완료를 기록하지 않습니다. 호출이 실패해도 실패 row 를 남기지 않아 판정의 사유와 시도 횟수가 남습니다. 실패의 code 와 message 는 표시에 기록해 다음 판정 row 의 message 에 포함하고, 재확인 주기 후에 다시 호출합니다.
- 거부된 계획의 내용이 적용한 것과 같고 재확인 전이면 환경을 호출하지 않습니다.
- 장치 전체 요청의 `cuda.mem` 은 `cuda_devices` 와 승인할 때 표시에 기록한 장치 메모리의 곱입니다. replica 에 할당 기록이 있으면 그 기록을 셉니다.
- 환경이 삭제되어 표시를 삭제할 때 승인한 수도 0 이 됩니다.
- 계획이 거부의 backoff 를 읽는 값은 `Options.ApplyBackoff` 이고 worker 는 Machine 의 backoff 를 전달합니다.
- 끝나지 않은 세션 replica 가 있는 동안 group 의 사용량은 승인한 수에서 세션이 사용량을 차지하는 replica 를 뺀 수이고, 환경 replica 는 따로 세지 않습니다. 다른 리비전의 환경 replica 는 그 수 안의 자리를 차지하고 그 자리의 자원은 그 리비전의 값으로 셉니다.
- 세션으로 실행 중인 ready group 은 추가 허용 수에서 세션이 차지하고 남은 수로 적용합니다. 처음 받아들이기 전에 거부하면 표시를 삭제하고, 결과를 모르는 호출은 환경이 늦게 받아들일 수 있으므로 표시를 유지하고, 그 뒤의 거부는 호출 제한의 두 배가 지난 후 표시를 삭제합니다. 세션이 남아 있는 동안 환경의 수는 이미 실행 중일 수 있는 수 밑으로 줄이지 않고, 추가 허용 수가 0 인 경우 새 리비전은 세션이 끝난 후 적용합니다.
- 환경의 수를 줄인 후에는 그보다 `Options.ApplyCallTimeout` 넘게 뒤에 물은 보고가 기록될 때까지(`reported_at`) 환경의 준비된 replica 를 근거로 세션을 종료하지 않습니다. 저장한 `reported_at` 이전에 물은 보고는 쓰지 않고, 목록이 같아도 다른 worker 프로세스의 첫 보고는 씁니다(`reported_by`). 관측 job 의 lease 를 잃은 worker 의 보고는 쓰지 않습니다. 세션의 rolling step 은 세션의 replica 를 셉니다. 적용의 답이 없는 동안 환경이 만든 replica 는 세지 않습니다. 교체 중인 group 의 세션을 배치할 때는 환경의 replica 가 채우지 않은 자리 하나를 그 세션이 씁니다. 리비전 변경 후 확인 전과, 적용한 것과 다른 리비전의 호출이 수락되지 않은 동안은 근거로 사용하는 replica 가 없습니다. 준비된 것으로 기록됐지만 마지막 보고에 없는 replica 도 근거로 쓰지 않습니다. 추가 허용 수가 0 인 새 리비전은 환경에 적용 중인 리비전의 준비된 replica 가 있는 동안만 기다리고, 환경이 다른 리비전으로 교체하고 근거로 사용하는 준비된 replica 가 있는 동안 세션은 부족 허용 수를 쓰지 않습니다. 하나도 없으면 세션이 부족 허용 수만큼 종료되어 환경이 그 자리를 쓸 수 있습니다. 종료하는 세션의 수는 적용한 surge 와 unavailable, 지금의 수와 전략으로 계산한 것 중 더 적은 쪽입니다. 환경이 용량 때문에 거부한 수는 배포가 더 적은 수를 요청할 때까지 하한으로 남습니다.
