# resource group store

resource group 의 purge, update, search 를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## state 가 없는 entity 는 바로 purge 한다

`state` 가 없는 entity(자원 그룹)의 purge 는 [standard](../standard/KNOWLEDGE.ko.md) 의 즉시 purge(`Immediate`)를 따른다. 아래는 자원 그룹의 충돌 검사다.

- 삭제를 거부하는 외래 키(`agents`, `sessions`, `deployments`)는 `db.TranslateError` 로 충돌이 된다. 외래 키가 null 로 변경하는 column(`deployment_revisions.resource_group_id`, `session_templates.resource_group_id`)은 DB 가 거부하지 않으므로 `row.Conflict` 로 검사한다.
- `resource_groups.network_driver`(null 허용, 1~64자, `^[a-z0-9][a-z0-9._-]*$`)는 기본 network driver 이름이다. 자원 그룹 API 가 create 로 정하고 update 가 변경하며 null 로 해제한다. 값이 없는 자원 그룹의 세션은 자기 network 를 만들지 않는다. 이름은 형식만 검증하고 지금의 Kubernetes runtime 은 driver 를 보지 않는다. 세션이 `network_id` 로 붙을 때도 driver 일치를 검사하지 않고, network 의 driver 는 생성할 때 값으로 고정된다. driver 가 없어서 다중 커널 volatile 세션이 network 없이 만들어지면 Warn 로그를 한 줄 남긴다(세션은 거부하지 않는다).
- update 는 ingress frontend 가 있는 자원 그룹의 첫 클러스터 지정은 받고, 지정된 클러스터의 변경과 비우기는 거부한다. frontend 는 `ingressclaim`(`PendResourceGroup`)으로 저장하므로 ingress 의 게이트웨이 스코프가 클러스터를 따른다.
- `scheduling_profile_id`, `session_profile_id` 변경은 superadmin 이 필요하다. 자원 그룹 store 의 update write 가 `References()` 에 `SuperadminRequirement` 를 더한다(`standard.Update` 는 쓰지 않는다). bulk write 에는 references 가 없어서, 그 field 를 정한 item 은 update 하나로 따로 실행하고 나머지는 bulk 하나로 실행한다. 기반에 `BulkWriter` 의 item 단위 references(거부된 item 은 그 item 의 bulk 기록에 거부로 남음)가 생기면 `PartialBulkUpdate` 를 `WriteBulk` 한 번으로 되돌린다.
- purge 의 응답은 삭제한 row 만이다. API 는 이 응답에 파생 값(`resourceInfo`)을 읽지 않는다. row 가 없고 요청한 사용자가 읽을 수 없기 때문이다.
- `session_templates.resource_group_id` 에는 index 가 없다. 이 table 의 purge 검사는 별도 query 이고 `/* @sqlc-vet-disable */` 를 달아, 나머지 충돌 검사는 seq scan 검사를 계속 받는다. index 가 생기면 표시를 삭제한다. `state='deleted'` 인 template 도 purge 를 거부한다.
- 자원 그룹 검색의 정렬 field(`created_at`, `name`)는 index 가 처리한다. `searchtest.CheckOrderIndexes` 가 이를 검사한다.
- 자원 그룹의 relation 검색 spec(도메인, 프로젝트, 사용자, 스토리지 볼륨)에는 `OrderMap` 이 없어 기본 정렬이 키 오름차순이고, `CheckOrderIndexes` 를 호출하지 않는다.
- purge 충돌 검사는 agent, deployment revision, session template 각각을 DB 로 시험한다. deployment revision 시험은 외래 키를 끈 채 revision 행만 넣는다. 검사가 `resource_group_id` 열만 읽기 때문이다.

