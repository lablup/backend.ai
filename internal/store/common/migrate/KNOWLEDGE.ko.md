# store migrate

`store/common/migrate` 가 migration 을 적용하고 main 의 DB 를 이어받는 방식입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## Up 은 migration 의 NOTICE 를 남긴다

- `common/migrate.Open` 은 `Up` 용 연결을 열고 migration 의 NOTICE 를 info 로 남긴다. 내용은 `detail` field 에 둔다. 로그는 `slog.Default()` 로 나간다.

## migration 적용 시각에는 TimeZone 이 없다

- `public.goose_db_version.tstamp` 는 migration 을 적용한 session 의 TimeZone 으로 적힌 `timestamp` 다. 뒤의 migration 이 row 의 시각과 비교할 때는 UTC 로 읽고 14시간(UTC 동쪽의 가장 큰 offset)을 뺀다. 그래야 그 migration 뒤에 쓴 row 를 빠뜨리지 않는다(`0143_drop_deployment_access_tokens.sql`).

## main 의 DB 를 이어받는 판정은 goose 앞에서 실행

- goose 는 version 표를 session 잠금 밖에서 만들므로(`HasPending`), `store/common/migrate` 가 같은 잠금을 잡고 goose 를 호출하기 전에 판정합니다. 거부한 실행은 goose 표를 남기지 않습니다.
- 이어받기와 goose 가 각각 잠금을 잡습니다. 두 대기가 `--lock-wait` 를 나눠 사용합니다. 잠금을 5초마다 다시 시도하므로 합이 `--lock-wait` 를 5초까지, 5초의 배수가 아닌 값은 10초 미만까지 넘을 수 있습니다.

## Up 과 UpFS 가 migration 을 적용한다

| 패키지 | 하는 일 | api | worker |
|---|---|---|---|
| `migrate` | migration 적용(`Up`, 파일 묶음은 테스트와 `dbtest` 가 쓰는 `UpFS`)과 상태. `UpResults` 는 파일별 시간을 반환하는 `UpFS` 이고 `tools/v1db` 가 그 시간을 보고한다. `UpApplied` 는 적용한 파일 이름을 반환하고 session advisory lock 을 잡고 `lockWait` 까지 기다린다. 호출하는 곳은 `dbtest` 와 `manager migrate up`(`db.Config.DirectConnConfig` 의 직접 연결, pooler 를 거치지 않음)이다. migration 테스트는 번호가 아니라 파일 이름으로 파일을 고른다. graph 의 row 수를 세는 테스트는 새 DB 의 `virtual_entities` row 를 먼저 모두 삭제한다(edge 는 FK 로 함께 삭제된다) | 없음 | 없음 |

## migration 은 main 의 schema 와 row 를 변경한다

- alembic 으로 만든 DB 는 `0001_initial_schema.sql` 로 만든 DB 와 제약, index, column 타입이 다를 수 있고 column `endpoints.scaling_group` 이 있을 수 있습니다. `migrations/0012_align_alembic_names.sql` 이 이를 맞추고 그 column 을 삭제합니다.
- 관측 상태를 넣는 migration 은 runtime object 의 관측 시각도 함께 넣습니다(BEP-1087: 첫 보고 전에는 둘 다 NULL).
- `entity_labels` 에는 graph node 를 참조하는 FK 가 없습니다. entity 를 삭제하는 migration 은 그 label 과, 함께 삭제되는 role, share 의 label 도 node 를 삭제하기 전에 삭제합니다. migration 은 node 가 없는 label 을 삭제하고 개수를 `NOTICE` 로 알립니다.
- column 값을 변경하는 migration 은 그 column 을 조건으로 사용하는 부분 unique index 를 먼저 삭제한다. UPDATE 중에도 index 가 row 를 검사한다.
- `object_storage` 와 `vfs_storage` 는 `artifact_storage` 하나의 entity 타입이다. vfolder 는 project 가 소유하고 storage volume 의 id 로 위치를 가진다(`migrations/0025_artifact_storages.sql`, `migrations/0028_vfolders.sql`).
- storage volume 의 graph 간선은 migration `0074_storage_graph.sql` 이 기존 행의 storage group 간선(group 이 volume 을 own, govern)을 채운다.
- migration `0077_permission_types.sql` 은 권한 matrix 에서 빠진 쌍의 `permissions`, `role_permission_presets` row 를 삭제하고, 적용한 DB 에는 그 쌍이 남지 않는다.
- migration `0078_scope_admin.sql` 은 main 이 남긴 `scope_admin` row 중 domain, project 의 UPDATE 가 아닌 것을 삭제하고(`permissions`, `role_permission_presets`), preset `domain_admin`, `project_admin`(scope id NULL)과 그 preset 으로 만든 role 에 `scope_admin` UPDATE 를 추가한다.
- migration `0079_admin_role_deprecation.sql` 은 admin 사용자를 `user` 로 변경하고 그 domain 의 preset `domain_admin` role 을 부여하며, ready 상태 admin 사용자의 domain 에 그 role 이 없으면 preset 으로 만들고, preset 이나 domain 의 graph node 가 없거나 role 이 삭제된 경우 중단하며 삭제된 role 은 되살리지 않는다(중단 메시지가 통과 방법을 알려 준다: role 복구, 해당 사용자를 `user` 로 변경, graph node 추가, preset 시드. `migrations/docs/upgrade.md`).
- main 의 container registry row 는 v2 의 namespace row 이고 id 를 유지한다. 서버와 credential 은 새 id 의 새 row 이고 권한 graph node 는 migration(`container_registry_split.sql`)이 만든다. object storage 의 키와 Hugging Face, Reservoir registry 의 token 과 키도 `credentials` row 이다(`artifact_credentials.sql`). credential settings 의 8192 byte 를 넘는 로그인이나 키는 값 없이 registry 나 storage 이름만 적고 migration 을 멈춘다. password 와 AWS 키가 모두 있는 ecr row 는 basic 과 aws_key credential 을 받고, main 에 없는 `type` 은 migration 을 멈춘다. PURGING, PURGE_ERROR 인 image 는 state purging, desired state purged 가 된다.
- `0111_migrate_model_values.sql` 은 이관하지 않은 model deployment(소유자가 없고 모델 칸이 있는 revision 을 가진 deployment)를 model deployment 로 옮긴다. model deployment, model revision, `managed_by`, 그래프 node, entity share 의 대상을 쓰며 share id 는 유지한다. `model_revisions.model_definition_resolved` 는 main 이 완성된 형태로 저장한 model definition 을 표시한다. 먼저 이관한 model revision 중 그 정의를 그대로 가진 것에도 표시하며, graph node 가 없는 이관 대상이 있으면 멈춘다.
- migration `0097_device_information.sql` 의 `agent_devices` row 하나는 노드의 장치 하나다. `(agent_id, device_uuid)` 는 사라진 row 를 포함해 유일하고, UUID 가 없는 장치는 위치(driver, pool, 장치 이름)로 유일하다.
- row 를 변환하는 migration 은 변환할 수 없는 row 를 먼저 찾아 그 개수와 최대 20개의 이름과 함께 멈추고, 명세가 버리라고 한 row 는 개수를 `NOTICE` 로 남기고 버리며, 그 node 와 label, 공유, 그 row 가 scope 인 role 도 함께 삭제한다.

## migration 테스트는 migration 전 schema 에 seed 한다

- role 을 넣는 migration 테스트는 그 scope 의 `virtual_entities` row 를 먼저 넣는다. `fk_roles_scope_virtual_entities` 는 테스트 연결의 commit 마다 검사한다.
- `dbtest.New` 가 만드는 DB 에는 `dbtest/seed/minimum` 의 row 의 node(`global` 엔티티, 기본 `scheduling_profile`, `resource_slot_type` row 등)가 있다. `row` 와 `graph` 테스트는 `virtual_entities` row 를 먼저 모두 삭제하고 자기가 쓴 것만 센다. store 테스트는 type 을 지정해 세거나 제외한다(`store/api/domain/transaction_test.go`). 마이그레이션 테스트는 `graph` 로 edge 를 읽는다.
- `metric_preset_catalog` migration 테스트는 0086 이전 시드(`internal/service/metricpreset/testdata/before_0086`)의 template 이 지금 시드와 같아지는지, PromQL 이 아니거나 뜻이 달라질 수 있는 template 이 `NOTICE` 로 남고 다른 entity 의 권한 row 가 남는지 본다. 이름 없는 selector 는 빈 문자열에 맞지 않는 matcher 가 하나도 없을 때만 알리고, 읽지 못하는 문법은 알리는 쪽이다. `by` 절 밖의 `${{group_by}}`(`without`, `on`, `ignoring`, `group_left`)는 목록이 비게 되므로 알린다. service 테스트는 같은 파일로 저장소에 가는 쿼리의 뜻을 비교한다.
- migration 테스트는 migration 앞 schema 모양으로 row 를 넣고 검사할 migration 까지만 적용해 결과를 읽는다(`upThrough`, `openThrough`). 변환할 수 없는 row 가 있으면 migration 이 그 row 목록과 함께 멈춘다(`internal/store/common/migrate`). 테스트는 시작 지점까지 적용한 template DB 를 복제해 쓴다(`migrationtest.NewFrom`). 검사 영역의 테스트가 같은 seed 로 시작하면 before 의 migration 을 적용하고 seed 를 넣은 뒤 through 까지 적용한 template 을 복제한다(`migrationtest.NewSeeded`. before 의 파일이 through 에 같은 내용으로 있어야 한다). through 는 테스트가 나머지 migration 을 직접 적용하면 영역 앞까지이고, 결과만 읽으면 영역의 마지막 migration 까지다. 여러 migration 을 거친 최종 결과가 검사 대상이면 마지막으로 필요한 migration 까지만 적용하고 그 이유를 주석에 적는다. 새 migration 을 추가해도 지난 테스트의 기대값은 바뀌지 않는다. 영역 테스트는 자기 영역의 마지막 migration 에서 끝나므로, 세션, 저장소, 정책, 사용자, 배포 영역의 대표 row 를 넣고 전체 migration 을 적용하는 테스트(`full_apply_test.go` 의 `TestEveryMigrationAppliesTo...`)가 그 row 가 이후 migration 을 통과함을 검사한다. 영역의 모든 row 모양을 검사하지는 않는다.
- `dbtest.New` 가 만드는 모든 DB 에는 슬롯 타입 `cpu`, `mem`(필수)과 `dbtest/seed/minimum` 의 app config 정의가 있다. 그 이름의 슬롯 타입을 더하는 DB 테스트는 `ON CONFLICT DO NOTHING` 을 쓰거나 id 를 읽고, 자기 슬롯으로 세션을 만드는 테스트는 두 슬롯의 `required` 를 끈다(`sessiontest.New`, `sessionstoretest.New`). `TestMigration0073AppConfigDefaultsSlotTypesEqualTheSeedFile` 이 migration 의 두 행을 `seeds/manager/resource_slot_type` 과 같게 유지한다.
- migration `0093_public_app_config.sql` 은 네 번째 정의 `publicConfig` 와 그 `public` 허용 항목(rank 100)을 graph row 와 함께 넣는다.
