# v2 엔티티 이관에서 확정한 선례

domain 파일럿에서 정한 결정이다. 다음 엔티티를 옮길 때 이 표의 결정을 다시 정하지 않고 따른다. 한 행은 결정 하나와 그것이 고정된 위치다.

## 소유와 권한은 main 의 구조를 그대로 둔다

| 결정 | 고정된 위치 |
|---|---|
| 다형 소유자(polymorphic owner)는 `virtual_entities` 의 복합 FK `(entity_type, entity_id)` 로 둔다 | `migrations/0001_initial_schema.sql`(`fk_*_entity_type_virtual_entities`) |
| main 의 RBAC 와 ops 패턴을 v2 에서 변경하지 않고 그대로 둔다 | `internal/domain/rbac`, `internal/store/api/pipeline`, `proposals/BEP-1085/db-api.ko.md` |
| monitor 는 READ 연산에서만 superadmin 과 같이 통과한다. `Gate.Single`, `Gate.Bulk`, `Gate.Unrestricted`, `Gate.Scope`, `Gate.Membership`, `Gate.Relation`, `Gate.Global` 이 같은 판정을 쓴다 | `internal/store/api/rbac/gate.go`(`passesAll`), `internal/store/api/rbac/AGENTS.md` |
| 요청자가 있는 public 동작은 public singleton 을 scope 로 둔 `Scope` 판정이다. 로그인 전 읽기는 요청자도 판정도 없는 `pipeline.ReadPublic` 이고, row 는 public singleton 을 scope 로 고정한 `PublicSearch` 로 읽는다 | `internal/store/api/rbac/global.go` (`Singletons`), `internal/store/api/rbac/AGENTS.md` |
| 생성은 쓰기 → 권한 graph → history 순서다. 첫 상태 기록은 spec 의 `Record` 가 graph 를 쓴 뒤에 한다 | `internal/store/common/row/write.go`(`Recorder`), `internal/store/api/AGENTS.md` |
| 이미 요청한 값인 entity 에 대한 반복 요청은 쓰지도 기록하지도 않는다. update 는 `Unchanged` 를 돌려주고, history 는 `Changed` 일 때만 기록한다 | `internal/store/common/row/write.go`(`Updated`), `internal/store/api/standard/write.go`(`applyMove`) |
| client IP masking policy 는 기록 종류 하나에 적용된다. 기록은 그 종류의 정책, 없으면 `default` 정책을 쓰고, 둘 다 없으면 주소를 그대로 둔다. `truncate` 는 prefix 길이의 network 를 남기고, `drop` 은 주소를 저장하지 않으며, 해석되지 않는 주소는 저장하지 않는다. IPv4-mapped IPv6 주소는 IPv4 prefix 로 마스킹하고 IPv4 주소로 저장한다. audit log 는 기록할 때 masking 하는 것이 기준이다(main 과 같음). audit writer 와 로그인 기록은 아직 `Resolve` 와 `Mask` 를 호출하지 않는다(후속). 읽을 때 audit_logs 정책, 없으면 default 정책을 적용하는 것은 audit writer 가 masking 을 적용하기 전까지의 보완이다. 그 사이 v2 가 쓴 기록은 원래 주소가 저장되고, 정책을 느슨하게 변경하면 다시 보인다 | `internal/domain/clientipmasking/policy.go` |
| retention policy 는 기록 category 하나가 보존하는 기간이고 category 마다 하나이다. category 는 생성 뒤 바뀌지 않는다. 바꾸려면 정책을 purge 하고 다시 만든다. 기록을 삭제하는 sweep 은 worker 의 역할이고 API 서버에 없다 | `internal/domain/retentionpolicy/policy.go` |
| label 은 key 로 쓴다(`INSERT ... ON CONFLICT (entity_type, entity_id, key) DO UPDATE`). `updated_at` 은 값이 바뀔 때만 바뀐다. 모두 없는 label id 의 bulk get 은 id 마다 Forbidden 실패이다. table 에 `virtual_entities` 로 가는 FK 가 없으므로 쓰는 중에 대상의 `virtual_entities` node 를 `FOR KEY SHARE` 로 읽고, 그래서 대상의 purge 와 경쟁하지 않는다. 없는 label id 와 읽을 수 없는 label id 는 모두 Forbidden 이다. `purging` 상태 대상에 쓰는 일은 아직 거부하지 않는다(후속). scoped search 는 `rbac.FieldRequirement` 로 여러 대상의 label 을 사용자와 권한의 write position 을 반영한 standby 에서 읽고, 모든 대상을 읽을 수 있어야 한다 | `internal/store/api/entitylabel/write.go`, `internal/store/api/entitylabel/search.go` |
| audit log 기록은 transition history 와 같은 경로로 읽는다. offset 과 cursor search 는 `created_at DESC, id DESC` 순서이고, cursor search 는 최근 `Options.Settle`(5초)을 뺀다. 한 쪽의 scope 는 statement 하나로 읽는다. scoped 읽기의 gate 는 `rbac.FieldRequirement` 이다(대상의 READ, purge 된 대상은 전역 READ). 집계는 `before`, `after`, `equals` 중 하나가 있는 `createdAt` 조건이 필요하다 | `internal/store/api/auditlog/search.go`, `internal/store/api/auditlog/aggregate.go` |
| metric preset 과 metric preset category 는 public scope 가 소유하므로, public scope 의 `auto_assign` preset 이 `metric_preset` 과 `metric_preset_category` 의 READ 를 주는 경우 로그인한 사용자가 읽는다(public search 는 scope READ, 단건 조회는 그 row 의 READ). preset 은 생성과 수정 때 template 규칙(`${{labels}}`, `${{window}}`, `${{group_by}}` 만, `{% %}` 와 `{# #}` 는 거부)을 검사하고, agent preset 은 `backendai_session_id`, `backendai_kernel_id`, `backendai_user_id`, `backendai_project_id`, `backendai_deployment_id` label 을 받지 않고(수정은 바뀐 값과 `FOR UPDATE` 로 읽은 row 를 합쳐 검사한다), auto scaling rule 이나 idle checker 가 쓰는 동안 target type 을 변경할 수 없으며, 쓰는 중인 preset 의 purge 는 conflict 이다(RESTRICT 외래 키). preset 의 실행은 target type 으로 판정한다(아래 행) | `internal/store/api/metricpreset/specs.go`, `internal/domain/metricpreset/metricpreset.go` |
| preset 의 scoped 실행과 admin 실행은 preset 을 public scope 로 읽은 후 target type 으로 판정한다: session preset 은 session 이나 deployment 의 READ, 또는 user, project, domain scope 의 `session_metric` READ(agent, resource group scope 는 전역 READ), agent preset 은 agent, resource group scope 의 `agent_metric` READ 이고, target type 이 없는 preset 은 admin 실행만 되며 node 의 series 만 읽는다. preview 는 `metric_preset` 의 전역 CREATE 로 판정한다. 서버가 template 을 채우고 PromQL 을 파싱해 모든 series selector 에 scope label 을 붙이므로(node 의 series 는 `backendai_session_id=""`) `${{labels}}` 를 빼먹은 template 도 다른 scope 를 읽지 못한다. 범위 조회가 series 당 11000 step 을 넘으면 400 이다. 지표 저장소 주소는 flag `-metric-store-url`(env `BACKEND_AI_METRIC_STORE_URL`)이고, 비면 내부 오류로 답한다. worker 도 같은 flag 로 같은 주소를 읽고(deployment auto scaling rule 의 지표), 비면 rule 이 있는 deployment 에 "the metric store is not configured" 실패 row 가 backoff 간격으로 남는다. series 에 `backendai_deployment_id` label 이 없으면 값이 없어 scale 하지 않는다 | `internal/service/metricpreset/service.go`, `internal/domain/metricpreset/run.go`, `internal/store/api/metricpreset/run.go`, `internal/manager/app/main.go`, `internal/worker/app/main.go` |
| role preset 의 이름, template, `autoAssign`(`propagateFields`)과 권한(`propagatePermissions`)의 변경은 그 preset 으로 만든 role 에 같은 트랜잭션에서 전파한다. `rolepreset.PropagationBatch`(200)개씩 id 순서로 처리한다 | `internal/store/api/rolepreset/propagate.go` |
| scope type `public` 으로 만든 role preset 은 main 과 같은 모양, 곧 scope type `global` 과 public singleton 의 id(`scope_id`)로 저장한다. migration 이 main 에서 옮긴 preset 과 같은 row 이므로 시드는 이름으로 찾아 두 번째 preset 을 만들지 않는다. 생성 트랜잭션에서 public singleton 에 role 을 만들고(`graph.Writer.ProvisionPresetRole`, role 이 있으면 아무것도 하지 않는다), 생성은 이미 있는 scope 에 role 을 만들지 않는다. 조회는 저장한 type 과 id 를 보인다. 그 role 은 나중에 생성되는 user 에게 public scope 로 자동 배정되고(`afterCreate`), 이미 있는 user 에게는 다른 scope type 과 같이 주지 않는다. 생성의 `scopeType` 은 `domain`, `project`, `user`, `public` 이다 | `internal/store/api/rolepreset/specs.go`, `internal/store/common/graph/preset.go`, `internal/domain/rolepreset/rules.go` |
| domain 이나 project 를 관리하는 권한은 scope 의 role(preset `domain_admin`, `project_admin` 으로 만든 role 과 user 에게 배정한 role)로만 준다. v2 에는 `scope_admin`, `app_config`, `global`, `service_catalog`, `storage_backend_type` 권한 type 이 없어 시드는 이 이름을 쓰지 않는다. `app_config` 는 `app_config_fragment` 로 대신한다 | `internal/domain/permission/matrix.go`, `seeds/manager/role_preset` |
| `manager seed apply [dir]`(기본 `seeds/manager`)은 `<dir>/role_preset/*.yaml` 을 `rolepresetstore.Store.Seed` 로 적재한다. scope id 가 없는 같은 이름의 preset 이 없으면 만들고, 있으면(soft delete 된 preset 은 복원) 파일의 필드와 permission preset 으로 맞추며, 그 preset 으로 만든 role 은 update 와 같이 따라간다. 생성과 같은 검사를 받고, 권한은 `permission.MaxItems` 개씩 나눠 넣고(첫 묶음은 생성과 함께, 나머지는 추가로), 다시 실행해도 row 와 시각이 바뀌지 않는다. 실행 주체는 worker(`pipeline.WriteAsWorker`)라 acting user, gate 판정, audit 기록이 없고 DB 접근이 곧 증명이다. `id`, `scope` 처럼 파일 형식에 없는 키는 오류다 | `internal/manager/app/seedcmd.go`, `internal/store/api/rolepreset/seed.go` |
| vfolder 의 file token 은 api 가 HMAC-SHA256 JWT 로 서명한다. 서명 키와 client 주소는 JSON 파일 하나(`-storage-proxies-file`, env `BACKEND_AI_STORAGE_PROXIES_FILE`, 키는 standard base64)에 proxy 별로 있고, vfolder 의 volume 이름으로 proxy 를 고른다(`storage_volumes` 에 proxy 이름이 없다). 삭제된 volume 은 거르지만 같은 이름의 volume 이 여러 proxy 에 있으면 구분하지 못하므로, volume id 로 대응하는 일은 후속이다. 키 목록은 kid 별이고 `active_kid` 가 서명한다. 반환하는 `url` 은 `client_api` 그대로다. claim 은 `aud`(proxy 이름), `sub`(user id), `iat`, `exp`, `vfolder_id`, `quota_scope_id`, `volume`, `operations`, `path_prefix`, `read_only` 이고 kid 는 header 에 둔다. `path_prefix` 는 디코딩하지 않고, 제어 문자(NUL 포함)와 4096 바이트 초과는 400 이다. 쓰기 동작(`mkdir`, `rename`, `upload`, `delete`)은 vfolder UPDATE, 읽기 동작(`list`, `download`)은 READ 이고 둘이 섞이면 둘 다 한 트랜잭션에서 판정한다. 같은 트랜잭션에서 storage policy 도 확인한다: `upload` 는 `upload-file`, `download` 는 `download-file`, `mkdir`, `rename`, `delete` 는 `modify-vfolder` 이고 `list` 는 없다. storage policy 는 main 과 같은 범위다: 요청 사용자의 policy, vfolder 의 domain policy, 요청 사용자가 속한 그 domain 의 모든 project policy 와 이들의 volume storage group 에 대한 policy 이고, vfolder 소유자의 policy 는 보지 않고, ready 가 아닌 project 와 domain 은 세지 않는다. main 의 v1 경로(vfolder 의 domain 으로 하는 `ensure_host_permission_allowed`)를 따르고 `allowed_vfolder_types` 분기는 없으며, 사용자, project, domain 각자의 storage policy 를 보는 것은 v2 확장이다. 유효 시간은 읽기 5분, 쓰기 2분, `delete` 1분 중 가장 짧은 값이고 초 단위로 맞춘다. proxy 설정이 없으면 501 이다. main 은 manager 가 서명하지 않고 Storage Proxy 의 manager 용 API 가 서명하므로 claim 이 다르다 | `internal/service/vfolder/service.go`, `internal/domain/vfolder/filetoken.go`, `internal/store/api/vfolder/filetoken.go`, `internal/manager/app/main.go` |
| source 가 system 인 role 의 권한 변경은 409 이다 | `internal/store/api/permission/write.go`, `internal/domain/role/rules.go` |
| `role_user_relations` 는 role store 가 `granted_by` 와 함께 쓰고 graph row 를 만들지 않는다. project role 은 그 project 의 member 에게만 부여하고, 마지막 role 을 unlink 해도 membership 은 남는다 | `internal/store/api/role/users.go` |
| entity 의 READ 는 그 entity 가 속한 scope 에 걸린 role 의 권한으로만 판정하고 상위 scope 로 올라가지 않는다. global scope 의 role 은 domain 에 만든 role 을 읽지 못하고, 파생 role 은 그 domain scope 의 role 이 읽는다 | `internal/store/api/rbac/queries.sql` (`SelectGrantedBits`) |

## label 과 부모 아래 목록

| 결정 | 정해진 곳 |
|---|---|
| label 은 붙은 entity 의 field 다. entity 를 읽을 수 있으면 label 도 읽고, label 검색은 권한 판정을 더하지 않는다 | `internal/store/api/search/labels.go`, `internal/store/api/entitylabel` |
| 여러 부모 아래의 목록에서 하위 종류의 권한을 부모마다 그 scope 에서 판정하는 경우는 `ScopeEachRequirement` 다. 허용되지 않은 부모의 목록은 비고 다른 부모는 실패하지 않는다. `ScopeRequirement` 는 하나라도 거부되면 전체가 거부된다 | `internal/domain/rbac/requirement.go`, `internal/store/api/pipeline/operation.go` (`ReadScopeEach`) |
| 부모 아래 목록과 관계 필터의 하위 조건이 받은 부모 id 필드(`RolePresetId`, `RoleId`, `VfolderId`)는 버리지 않고 join 조건과 AND 로 적용한다 | `internal/store/api/rolepreset/search.go`, `internal/store/api/role/search.go`, `internal/store/api/vfolder/search.go` |
| 부모 아래 session 목록의 부모 scope 판정과 session 별 판정이 다르면(session 은 project 나 user 에 속한다) 부모 READ 와 session 별 READ 를 `ReadNested` 로 판정하고 읽을 수 있는 session 으로 page 를 자른다. total 은 읽을 수 있는 session 만 센다 | `internal/store/api/resourcegroup/sessions.go` |
| to-one relation filter(`channel`, `domain`, `category`, `rolePreset`, `registry`, `definition`)는 검색 틀에 부모 조건 primitive 가 없어 잘못된 입력으로 거부한다 | `internal/api/rest/notificationrules/filter.go`, `internal/api/rest/artifacts/filter.go`, `internal/api/rest/roles/filter.go` |

## relation 동작은 이름과 권한을 정해 두었다

| 결정 | 고정된 위치 |
|---|---|
| 동작 이름은 link, unlink, enable, disable 이고 bulk 는 `partialBulk` 접두사를 붙인다. assign, revoke 같은 업무 동사는 쓰지 않는다 | `proposals/BEP-1086/scoped-writes.ko.md` |
| 권한은 양 끝 모두에 요구한다. link 는 CREATE, unlink 는 SOFT_DELETE, enable 과 disable 은 SOFT_DELETE(relation 의 restore 와 soft delete)다 | `internal/domain/domain/registry.go`, `proposals/BEP-1086/scoped-writes.ko.md` |
| relation 하나의 link, unlink 는 `rbac.RelationRequirement` 로, partialBulk 는 `rbac.BulkRequirement`(`BulkRelations`)로 pipeline 에 전달한다. bulk 항목의 `Targets` 는 양 끝 두 개다 | `internal/domain/rbac/requirement.go`, `internal/store/api/pipeline`, `internal/store/api/domain/relations.go` |
| project ↔ user 는 relation 이 아니라 membership 이고 main 의 roster 쓰기와 같이 동작한다. join 은 권한 graph 에서 프로젝트가 사용자를 READ 로 제한한 share 로 갖게 하고, 프로젝트의 `ready` 상태 auto_assign 역할과 지정한 역할을 준다. leave 는 사용자를 disown 하고 그 프로젝트의 역할을 모두 회수한다. `association_groups_users` 는 쓰지 않는다. 판정은 프로젝트의 `user` 타입 비트다. 같은 role 쓰기를 `pipeline.Roster`(`roster.go`)가 사용자 생성에서 scope 에 가입하는 `Enroll`, 소유 scope 의 auto_assign 역할만 주는 `GrantScopeRoles`, 사용자 domain 변경의 `MoveUser` 에도 제공한다. | `internal/store/api/pipeline/membership.go`, `internal/store/api/pipeline/roster.go`, `internal/store/common/graph/membership.go` |
| relation 의 값 변경은 `update<관계>` 이고 양 끝 UPDATE 를 요구한다. 규칙만 있고 구현은 없다 | `proposals/BEP-1086/scoped-writes.ko.md` |
| 이미 이어진 쌍의 link 는 단건과 partialBulk 모두 충돌(409)이다 | `internal/store/api/domain/relations.go` |
| relation 의 동작은 relation 마다 따로 둔 store 가 맡는다. entity store 가 relation store 를 돌려주고(`Store.Registries`), API 는 entity 와 relation 의 interface 를 따로 받는다(`domainapi.Stores`) | `internal/store/api/domain/relations.go`, `internal/api/domainapi/domainapi.go` |
| relation 의 Node id 는 양 끝 id 의 복합키(`compat.EncodePairID`)다. `node` 는 양 끝 READ 가 있고 이어진 경우만 돌려주고 아니면 null 이다 | `internal/api/compat/relay.go`, `internal/api/graphql/resolver/node.go` |
| 대상이 entity id 가 아니라 이름인 쓰기(entity extension 의 enable, disable)는 `pipeline.AuditDetailer` 로 이름을 audit 기록의 설명에 붙인다 | `internal/store/api/pipeline/env.go`, `internal/store/api/entityext/store.go` |
| entity extension 을 쓰는 entity 는 `manager/app` 의 `registries` 에 registry 필드를 두고, `newRegistries` 에서 내장 extension 을 등록하고, `switchables` 에 올린다. slot 은 `storeDeps.registries` 에서 자기 registry 를 type assertion 으로 찾는다. 한 entity 가 registry 를 둘 가지면(scheduling profile 의 `scheduler`, `agent_selector`) `Kind()` 로 가른다. 내장 extension 만 있는 entity 는 registry 를 slot 에 두고(`artifactStorageSlot.registry`) 다른 slot 에 `slotOf` 로 전달하며, `registries` 에 올리기 전까지 늘 켜져 있다 | `internal/manager/app/registries.go`, `internal/manager/app/schedulingprofile.go`, `internal/manager/app/artifactstorage.go` |
| id 만 받는 field row 의 gate 는 소유 entity 의 비트다. `FieldOwnerRequirement` 는 요구를 DB 읽기 전에 정하고, 소유 entity 는 `FieldOwnerResolver` 가 gate 전에 읽는다. 없는 row 와 거부된 소유 entity 는 같은 `InvalidInput` 이다 | `internal/domain/rbac/requirement.go`, `internal/store/api/pipeline/gate.go` (`decideFieldOwner`), `internal/store/api/pipeline/AGENTS.md` |
| 소유 entity 가 여럿인 field row(audit log 의 scope 검색)는 `FieldOwnerCandidatesRequirement` 가 후보 중 하나의 비트 또는 전역 READ 로 통과시킨다. 후보는 `FieldOwnerResolver` 가 gate 전에 읽는다. 후보가 없는 row 는 전역 READ 로만 통과한다 | `internal/domain/rbac/requirement.go`, `internal/store/api/pipeline/gate.go` (`decideFieldOwnerCandidates`), `internal/store/api/auditlog/scopes.go` |
| 여러 요구 중 하나면 통과(`AnyOfRequirement`), 참조하는 entity 의 READ 와 입력 field 별 superadmin 은 `Referencer.References()` 로 선언한다. 저장소가 `Gate` 를 직접 호출하지 않는다. 로그인 전에 읽는 경로는 slot 의 `openPaths()`(`"<METHOD> /api/..."`)에 적고 `newHandler` 가 인증 없이 연다. method 가 있고 path 변수가 없는 route 만 열 수 있다 | `internal/store/api/pipeline/env.go`, `internal/store/api/pipeline/AGENTS.md` |
| 로그인 전 읽기는 `pipeline.ReadPublic`(actor, gate, audit 없이 public scope 만)이고, 그 경로는 `middleware.Open(...).Except(Authenticate)` 로 인증 밖에 둔다 | `internal/store/api/pipeline/operation.go`, `internal/api/middleware/middleware.go` |
| manager 버전은 DB 를 읽지 않아 `ReadPublic` 을 쓰지 않는다. `GET /api/v2/manager/version` 은 manager slot 의 open path 이고, GraphQL `managerVersion` 은 GraphQL endpoint 를 열지 않으므로 로그인이 필요하다. release build 는 package 변수 대신 상수로 값을 넣는다(`go build -overlay`) | `internal/domain/buildinfo`, `internal/manager/app/manager.go`, `.github/scripts/build-release.sh` |
| 기본 registry 는 project 와 container registry namespace relation(`project_container_registry_relations`)의 `is_default` 다. 변경은 `update<관계>` 이고 project 를 v2 로 이관할 때 구현한다 | `migrations`(`uq_project_default_registry`) |
| domain 과 container registry namespace relation 은 id column 둘(`domain_id`, `namespace_id`)뿐이다. enable, disable, update 를 두지 않는다 | `migrations`(`domain_container_registry_relations`) |
| entity table 의 PK 는 UUID `id` 이고 이름 column 은 NOT NULL UNIQUE 다. 이름 FK 는 그 UNIQUE 제약에 걸고 이후 영역별 작업이 id FK 로 변경한다. policy table 3개(`user_resource_policies`, `project_resource_policies`, `keypair_resource_policies`)는 이름이 PK 로 남고, `resource_policies`(UUID `id`)가 3개를 대신한다. 사용자, project, domain 은 `resource_policy_id` 로 참조하고 이전 table 은 마지막 migration 이 삭제할 때까지 남는다 | `migrations/0013_uuid_primary_keys.sql`, `migrations/AGENTS.md` |
| 여러 영역이 함께 참조하는 table 은 v2 이름이다: `projects`, `resource_groups`, `deployments`, `replicas`, `metric_presets`. 다른 table 의 column 이름은 그 entity 를 이관할 때 변경한다 | `migrations/0013_uuid_primary_keys.sql` |
| entity table 의 id 와 그 id 를 참조하는 FK column 은 생성된 schema 상수와 sqlc 코드에서 Go 타입 `entity.<Name>ID` 를 가진다 | `sqlc.yaml` |

## history 는 세 계층이고 actor 는 interface 다

| 결정 | 고정된 위치 |
|---|---|
| history 의 `category` 는 `desired_state`, `state`, `observed_state` 세 계층이다. health 는 관측값이다 | `proposals/BEP-1095-v2-transition-history.ko.md` |
| purge 완료는 `state` 의 `purging` → `purged` 로 기록한다 | `proposals/BEP-1095-v2-transition-history.ko.md` |
| actor 는 GraphQL interface(user, worker)이고 REST 는 oneOf 다 | `proposals/BEP-1095-v2-transition-history.ko.md` |
| 요청 context 의 actor 는 요청한 user 와 실행할 user 를 함께 가지고, 각각 id, 시스템 역할, domain 이다. gate 는 실행할 user 로 판정하고, 감사 기록은 `triggered_by` 에 요청한 user, `acted_as` 에 실행할 user 를 남긴다 | `internal/domain/requestctx/actor.go`, `internal/store/api/rbac/gate.go`, `internal/store/api/audit/store.go` |

## DataLoader 와 GraphQL 선택 읽기

| 결정 | 고정된 위치 |
|---|---|
| Node 타입마다 id 로더 하나를 둔다. 단건 참조 필드는 대상 타입의 로더를 재사용하고, 부모 아래 목록 필드는 부모 id 와 인자를 key 로 하는 로더를 쓴다. 최상위 검색에는 로더를 두지 않는다. `node`, `nodes` 는 요청 단위 로더를 쓰고, `nodes` 는 id 를 1개 이상 100개 이하로 받는다. domain 이후 entity 의 로더는 그 entity 의 파일(`<entity>.go`)의 `addNodeLoaders` 가 추가한다. session 의 kernel group 과 kernel 필드는 부모 session id 하나를 key 로 하는 요청 단위 로더(`requestLoaders.sessions`)를 쓰고 인자는 읽은 목록에 메모리에서 적용한다 | `proposals/BEP-1086/operations.ko.md`, `internal/api/graphql/resolver/node.go`, `internal/api/graphql/resolver/entities.go` |
| auto generated file 과 bootstrap script 의 `latestRevision` 은 `requestLoaders.latest` 가 읽는다. 요청의 모든 부모를 BulkGet 하나로, 그 revision 을 `BulkGetRevisions` 하나로 읽는다. 호출자가 읽을 수 없는 부모나 revision 은 그 key 의 에러이고 다른 부모는 답한다. revision 타입의 node loader 는 revision 의 `node(id)` 를 풀고 읽을 수 없는 것은 null 로 답한다 | `internal/api/graphql/resolver/latestrevision.go` |
| user, project 의 partial bulk create 는 하나씩 만드는 `Create` 를 항목마다 자기 transaction 으로 실행하고, 실패한 항목은 index 와 함께 `Failed` 에 담는다. `unblockUserLogin` 은 user store 의 `UnblockLogin`(user type 의 global UPDATE)이 그 사용자의 email 과 username 으로 `login_failures` 의 row 를 삭제한다. 검색은 entity 의 relation 에 거는 filter 를 무시하지 않고 거부한다 | `internal/store/api/user/ops.go`, `internal/store/api/user/unblock.go`, `internal/store/api/project/ops.go` |
| `Kernel.agent` 는 `requestLoaders.kernelAgents` 로 읽는다: 한 요청의 kernel 을 한 번의 `BulkGetKernels` 로 묶고, 읽을 수 없는 kernel 의 agent 는 null 이다 | `internal/api/graphql/resolver/kernelsearch.go` |
| `totalCount` 를 고른 경우만 세고, 행 필드를 고른 경우만 행을 읽는다. `pageInfo` 만 고르면 정렬 column 만 limit+1 행 읽는다 | `proposals/BEP-1086/operations.ko.md` |

## domain 이관에서 정한 범위와 field 대응

| 결정 | 고정된 위치 |
|---|---|
| domain 은 cursor search 를 제공하지 않고 offset search 만 쓴다. row 가 적기 때문이다 | `proposals/BEP-1086/operations.ko.md` |
| name 으로 한 건 읽는 lookup 동작은 두지 않는다. 읽기는 search 로 하고 UI 는 id 로 읽도록 변경한다 | `proposals/BEP-1086/operations.ko.md` |
| domain 은 scope 가 소유하지 않으므로 scoped bulk 쓰기를 두지 않는다 | `proposals/BEP-1086/scoped-writes.ko.md` |
| main 의 `allowed_docker_registries` 는 domain 과 registry relation 테이블로 옮긴다 | `migrations/0001_initial_schema.sql` |
| main 의 `dotfiles` 는 `auto_generated_files` 로 옮긴다 | `migrations/0001_initial_schema.sql` |
| main 의 `is_active` 와 `status` 는 `state` 와 `deleted_at` 으로 옮긴다 | `proposals/BEP-1086-v2-api.ko.md` |
| container registry 서버의 종류가 settings 키와 namespace 를 정한다. gitlab 은 `api_endpoint` 가 필수이고 ecr 은 `region` 을 허용하며 그 밖의 종류는 키가 없다. local 은 빈 namespace 만 있고 나머지 종류는 비어 있지 않은 namespace 가 필요하며, github 은 namespace settings `owner_kind`(users 또는 orgs)가 필수다. 검사는 `domain/containerregistry` 에 있고 서버와 namespace 의 생성, 수정에서 실행하며, `entityext.Registry`, `containerRegistryTypes`, `credentialTypes` 는 만들지 않았다 | `internal/domain/containerregistry/kinds.go`, `proposals/BEP-1096` |
| seed 의 ecr credential 은 명세대로 `aws_key` 하나이고 seed 의 local namespace 는 빈 문자열이다. migration 0029 는 password 가 있는 ecr row 에 basic credential 도 만들고 local row 의 `project` 를 그대로 작성한다 | `seeds/templates/credential/aws-ecr.yaml`, `migrations/0029_container_registry_split.sql` |
| `total_resource_slots` 와 `allowed_vfolder_hosts` 는 나중에 resource policy 로 옮긴다. DB 에는 두고 API 로 노출하지 않는다 | `migrations/0001_initial_schema.sql`(`domains`) |
| `0003` migration 의 주석이 적은 `allowed_docker_registries`, `dotfiles` 제거 이유는 틀렸다. migration 은 수정하지 않고 이 행이 기록이다 | `migrations/0003_domain_drop_legacy_columns.sql` |

## secret 암호화 설정

| 결정 | 정해진 곳 |
|---|---|
| manager 와 worker 는 같은 형식의 `secret-encryption` 설정(`write-provider-type`, `config-provider`)을 JSON 파일 하나(`-secret-encryption-file`)로 받는다. BEP-1065 의 unified TOML 설정과 달라, 같은 키 목록을 TOML 과 JSON 에 따로 둔다 | `internal/store/common/secretcol/config.go`, `proposals/BEP-1065-encrypted-secret-key-storage.ko.md` |
| Python 서버와 Go 서버가 같은 DB 를 읽는 동안 두 설정의 key id 와 key 값, write provider 를 같이 맞춘다. 한쪽에 없는 key id 로 쓴 값은 다른 쪽이 복호화하지 못한다 | `internal/domain/secret/provider.go` |
| 시작할 때 write provider 와 key id 목록을 info 로 남기고 key 값은 남기지 않는다 | `internal/manager/app/main.go`, `internal/worker/app/main.go` |
| worker 는 시작할 때 이전 scheduling history table 5개의 최근 180일을 최신 순으로 10,000 row 씩 `transition_history` 로 복사한다. batch 와 그 위치(`transition_history_imports`)는 함께 커밋하므로 다시 시작하면 마지막 batch 뒤에서 이어가고 row 는 두 번 복사되지 않는다. `-history-import-off` 와 `-history-import-period` 로 끄거나 줄인다. 실패는 로그에 남기고 worker 를 멈추지 않는다 | `internal/worker/historyimport`, `internal/store/worker/historyimport` |
| 관리 명령(`manager secrets`)은 gate 와 audit 기록 없이 secret 재암호화 pass(`store/api/secretreencrypt` 의 `Runner`)를 실행한다 | `internal/manager/app/secretscmd.go` |
| to-one 참조 field(allow list item 의 `definition`)는 참조 대상의 node loader 로 읽고, 읽을 수 없으면 null 이다 | `internal/api/graphql/resolver/app-config-allow-list-item.resolvers.go` |
| error log 는 user 의 field 라서 생성은 요청자 user 의 UPDATE, 검색은 owner user 의 READ 또는 전역 READ 로 gate 를 묻는다. id 로 받는 get, update, bulk update 는 owner user 를 트랜잭션 안에서 읽어 `FieldOwnerRequirement`, `BulkFieldOwners` 로 gate 를 묻는다. owner 없는 log 는 자기 자신을 owner 로 삼아 superadmin(읽기, 쓰기)과 monitor(읽기)만 통과한다 | `internal/store/api/errorlog/store.go` |
| fragment 의 settings 는 JSON object 이고, 갱신은 한 문장 `(settings || set) - unset` 으로 계산해 동시에 바뀐 다른 key 를 유지한다 | `internal/store/api/appconfig/queries.sql` |
| fragment 검색과 병합 읽기는 NULL 을 허용하는 column 의 부정 조건(`notEquals`, `notIn`)에 NULL row 를 포함한다 | `internal/store/api/appconfig/search.go` |
| 정수 입력(allow list item 의 `rank`, error log 의 `requestStatus`)은 API 변환 계층이 32비트 범위를 검사하고 범위 밖이면 400 이다. REST 응답의 scope type 은 선언한 enum 값(소문자)이고 GraphQL 은 대문자 enum 이다 | `internal/api/appconfigapi/appconfigapi.go` |

## 자원 그룹은 빈 곳을 두고 옮겼다

| 결정 | 근거 |
|---|---|
| `resourceInfo` 는 요청마다 살아 있는 agent 의 `agent_resources` 에서 읽는다: capacity, used, free, `maxPerNode` 모두 살아 있고 schedulable 인 agent 만 센다(main 의 `get_resource_group_usage` 와 같다): free 는 capacity 에서 used 를 뺀 값이고 `maxPerNode` 는 agent 하나의 capacity 에서 used 를 뺀 값 중 가장 큰 값이다. 예약 slot 은 빼지 않는다. 없는 id 는 첫 item 이 요청 id 를 한 번에 확인해 NotFound 로 `Failed` 에 담는다. superadmin 과 monitor 는 gate 를 통과하기 때문이다 | `internal/store/api/resourcegroup/info.go` |
| 쓰기 응답은 요청한 사용자가 resource 를 읽을 권한이 없는 resource group(Forbidden)에만 빈 `resourceInfo` 로 응답한다. 읽기에는 READ 가 필요하고 쓰기는 이미 commit 됐기 때문이다. 다른 오류와 호출 전체의 오류는 그대로 반환하고, bulk 는 읽을 수 있는 group 의 값을 유지한다. GraphQL 은 Forbidden 을 errors 에 싣는다 | `internal/api/rest/resourcegroups/handler.go`, `internal/api/graphql/resolver/resource_group.go` |
| 자원 그룹 검색과 그 아래 session 목록의 정렬 field(`created_at`, `name` 등)는 index 가 처리하고 `searchtest.CheckOrderIndexes` 가 검사한다 | `internal/store/api/resourcegroup/store_test.go` |
| purge 충돌 검사의 deployment revision 시험은 선행 행 없이 revision 행만 넣는다 | `internal/store/api/resourcegroup/store_test.go` |
| aggregate 는 `scheduling_profile_id`, `is_active`, `is_public` 로 묶는다(boolean 은 `search.BoolGroup`) | `internal/store/api/resourcegroup/search.go` |
| purge 의 session template 참조 검사는 `session_templates.resource_group_id` 에 index 가 없어 `sqlc-vet-disable` 표시를 단 별도 query 이다. `state='deleted'` 인 template 도 purge 를 거부한다 | `internal/store/api/resourcegroup/queries.sql` |
| `domains`, `projects`, `users`, `sessions`, `deployments` 로 거는 검색, aggregate 필터는 버리지 않고 invalid input 으로 거부한다 | `internal/api/resourcegroupapi/resourcegroupapi.go` |
| 자원 그룹과 도메인, 프로젝트, 사용자의 relation 은 제네릭 `RelationStore[K]`(`Store.Domains`, `Projects`, `Users`)로 `row.CreateRelation`, `row.PurgeRelation` 으로 기록한다. 범위가 자원 그룹을 govern 한다. scoped search(`Store.ScopedSearch`)는 세 relation 테이블에 `search.Spec.ScopeLinks` 를 사용한다. 자원 그룹을 보이게 하는 것은 relation 이고 할당이 아니다 | `internal/store/api/resourcegroup/relations.go`, `internal/store/api/resourcegroup/scoped_search.go` |
| 자원 그룹과 스토리지 볼륨의 relation 은 permission graph 간선을 기록하지 않는다. 스토리지 볼륨의 graph row 가 아직 없다. 그룹당 default 볼륨 하나는 부분 유니크 index 가 보장하고(두 번째는 Conflict), insert 는 기본 키 충돌만 건너뛴다 | `internal/store/api/resourcegroup/storagevolumes.go` |
| relation 시험의 fixture 는 도메인, project, 사용자 행을 넣고 그 node 를 `graph.New().ProvisionGlobal` 로 만든다. node 가 없으면 link 는 `no node for` 로 거부하고, 도메인이나 사용자를 범위로 하는 역할은 `virtual_entities` 행이 없어 외래 키 위반이 된다 | `internal/store/api/resourcegroup/relations_test.go` |
| `Replace…ResourceGroupAssignments` 는 `resource_policy` 타입의 UPDATE 를 요구하는 `GlobalRequirement` 이다. global singleton 에 그 비트가 있는 역할이 통과하고, session profile 을 정한 item 은 superadmin 도 필요하다. replace 는 범위 row 를 `FOR NO KEY UPDATE` 로 잠가(link 는 `FOR SHARE` 로 읽는다) 한 범위의 replace 가 차례로 실행되고, 그 범위의 할당을 한 트랜잭션에서 삭제하고 넣는다 | `internal/store/api/resourcegroup/assignments.go` |
| `resourcepolicies` REST handler 의 Replace 경로 세 개는 `Deps.Assignments`(자원 그룹 store 의 AssignmentStore)를 호출하고, 그 store 가 없으면 501 로 답한다. resource policy slot 이 `slotOf[*resourceGroupSlot]` 으로 그 store 를 받아 tag 를 한 번 mount 한다 | `internal/api/rest/resourcepolicies/handler.go` |
| `ResourceGroup.domains`, `projects`, `users`, `storageVolumes` 는 요청의 `listLoader` 로 읽고(한 batch 의 자원 그룹은 `List` 한 번), 할당 타입의 `resourceGroup` 은 자원 그룹의 node loader 로 읽는다. `Project.resourceGroups`, `User.resourceGroups` 는 filter, order, page 를 받는 scoped search 여서 묶지 않는다 | `internal/api/graphql/resolver/resource_group_lists.go` |
| `scheduling_profile_id`, `session_profile_id` 를 변경하는 update 는 UPDATE 에 더해 superadmin 이 필요하다. 거부는 감사에 거부로 남는다. bulk 는 그 field 를 정한 item 만 update 하나로 따로 실행하고, item 의 오류가 entity 오류가 아니면 호출 오류로 반환한다 | `internal/store/api/resourcegroup/ops.go` |
| 자원 그룹의 store, REST mount, resolver 연결은 등록 slot(`resourceGroupSlot`)과 resolver 부품(`resourceGroupResolvers`)에 둔다. REST 필터 변환은 `restfilter` 를 쓴다. 문자열 필터의 목록 연산자(`in`, `notIn`, `iIn`, `iNotIn`)도 변환한다 | `internal/api/rest/resourcegroups/handler.go` |
| `config` 파일(BEP-1088)이 생기기 전까지 network 의 기본 driver 는 `-network-driver`(env `BACKEND_AI_NETWORK_DRIVER`)로 받고, 비면 생성만 400 이다 | `internal/manager/app/main.go`, `internal/store/api/network/ops.go` |

## image 이관에서 정한 것

| 결정 | 정해 둔 곳 |
|---|---|
| image 는 자식 table(`image_resource_limits`)이 있다. 전역 검색은 `standard.GlobalSearch` 에 한 page 의 limit 을 문장 하나로 더 읽는 `standard.Filler` 를 쓰고, scope, public, namespace 아래 검색은 같은 방식으로 limit 을 읽는 `pipeline` read 타입이다 | `internal/store/api/image/search.go`, `internal/store/api/image/rows.go`, `internal/store/api/image/store.go` (`fillLimits`) |
| namespace 아래 image 는 namespace 를 부모 scope 로 하는 `ReadScopeEach` 이고, image 아래 alias 는 image 의 READ 로 정하는 `ReadNested` 이다. 부모 아래 GraphQL field 는 부모와 인자를 key 로 하는 loader(`listLoader`)로 읽는다. `Image.aliases` 와 `ContainerRegistryNamespace.images` 의 loader 는 `requestLoaders` 의 `imageAliases`, `namespaceImages` 이고, `ArtifactStorage.namespaces` 와 `StorageBackend.storageVolumes` 의 loader 는 `storageNamespaces`, `storageVolumes` 이다 | `internal/store/api/image/search.go`, `internal/api/graphql/resolver/image.go` |
| `ImageAlias` 의 Relay id 는 image uuid 와 alias uuid 의 쌍(`EncodePairID`)이고, `ImageAlias` loader 는 쌍들을 alias 목록 하나로 읽는다 | `internal/api/graphql/resolver/image.go` |
| update 는 `type`, `label_overrides`, 자원 제한을 변경한다. 스캔이 정한 값(주소, digest, `is_local`, `labels`)은 입력이 없다. `accelerators` 는 update 마다 스캔한 label `ai.backend.accelerators` 와 같은 key 의 override 로 다시 계산하고 override 가 먼저이며, `null` override 는 없음이다 | `internal/domain/image/labels.go`, `internal/store/api/image/specs.go` |
| `labelOverrides` 의 label `ai.backend.service-ports` 는 형식, protocol, 1025 이상 65534 이하, 예약 port 2000~2003, 2200, 7681, 두 서비스가 같은 port 를 쓰는 경우를 검사한다. `pty` 는 건너뛴다 | `internal/domain/image/labels.go` |
| purge 요청이 있거나 진행 중인 image 는 update 와 alias 추가를 받지 않고, restore 는 namespace 가 ready 여야 한다. deployment revision preset 이 참조하는 image 의 purge 요청도 conflict 이다. 제한 FK 때문에 purging 에 머물기 때문이다. 모두 conflict 이다 | `internal/domain/image/rules.go`, `internal/store/api/image/rows.go` |
| alias 추가와 삭제는 image entity type 전체에 대한 쓰기(UPDATE, superadmin)이고 감사 기록은 image 를 참조한다 | `internal/store/api/image/alias.go` |
| worker purge 는 row 를 alias, 제한, graph node 와 함께 삭제한다. registry 의 tag 는 삭제하지 않고(UntagImage 는 후속), namespace 의 purge(`owner_purge`)는 이 Machine 이 다루지 않는다 | `internal/store/worker/image/image.go`, `internal/worker/machines/image` |
| `Image.namespace`, `Image.installedAgents`, `Image.sessions`, `Image.entityLabels` 는 스캔, agent, session, label 이슈를 기다리며 구현 안 됨 응답을 유지한다 | `internal/api/rest/images/handler.go`, `internal/api/graphql/resolver/image.resolvers.go` |
| notification channel 과 rule 은 admin 전용 global entity 이다. `secret` 은 읽기 응답에 없고 이름 목록(`secretFields`)만 나간다. rule 은 생성할 때와 꺼진 것을 켤 때 `delivered_until` 을 now() 로 변경해 worker 가 그 이후 변화만 읽게 한다. rule 의 `channel` relation filter 는 부모 조건을 표현할 수 없어 invalid input 이다. 시험 발송(`testNotificationChannel`, `testNotificationRule`)은 store 가 UPDATE 권한과 감사 기록을 정한 뒤 service 가 transaction 밖에서 보내고 발송 기록은 남기지 않는다. 받지 않은 channel 은 400 이다. 외부 서버가 받지 않은 것은 사용자의 channel 설정 문제여서 500 이 아니다. TLS 가 없는 원격 SMTP 서버에는 CRAM-MD5 로만 로그인해 비밀번호를 평문으로 보내지 않는다(main 은 평문 로그인도 한다). test 는 꺼진 channel type 의 channel 에도 보낸다. API 서버의 webhook test 는 응답 본문을 반환하지 않고 상태 코드만 반환한다. `artifact.download.completed` 의 `status` 는 main 의 대문자 상태가 아니라 v2 의 소문자 state 이고 `artifact_type` 도 소문자이다 | `internal/store/api/notificationrule/queries.sql`, `internal/api/rest/notificationrules/filter.go`, `internal/manager/app/registries.go`, `internal/service/notification/service.go` |


## fair share 와 usage bucket

| 결정 | 정해 둔 곳 |
|---|---|
| fair share 의 scoped search 는 대상 전체(`ready` 인 domain, 삭제되지 않은 project, user 와 project 의 member 쌍)를 자원 그룹의 저장된 row 와 합쳐 읽는다. 검색 틀은 대상 table 에서 join 하지 못해 filter, 정렬, page 를 Go(`fairshare.Select*`)에서 한다. cross join 이 대상 전체를 읽은 뒤 page 를 자르므로 대상이 늘수록 읽는 양이 늘어난다. member 쌍은 `entity_memberships`, `virtual_entities`, `scope_bindings` 에서 구한다 | `internal/domain/fairshare/select.go` |
| usage bucket 의 field row 는 자원 그룹으로 가는 FK 가 없다. purge 된 자원 그룹의 row 는 전역 READ 로만 읽고, bulk 와 node 읽기의 gate 는 소유 자원 그룹이다 | `internal/store/api/usagebucket` |
| usage bucket 의 `period_start` 정렬은 세 table 의 `(period_start, id)` index 가 처리하고, usage bucket 테스트는 `searchtest.CheckOrderIndexes` 로 order map 전체를 검사한다 | `internal/store/api/usagebucket/store_test.go` |
| role, role preset, role user, idle checker store 는 스키마의 모든 정렬 field 를 처리하고, 테스트는 index 뿐 아니라 결과 순서도 검사한다 | `internal/store/api/role/store_test.go` |
| 검색 틀의 aggregate 는 Spec table 의 column 만 잰다. 자식 table(slot table 의 사용량)을 재는 usage bucket aggregate 는 `GROUPING SETS` 문장을 직접 만든다 | `internal/store/api/usagebucket/aggregate.go`, `internal/store/api/search/aggregate.go` |

## user 와 project 검색

| 결정 | 정해 둔 곳 |
|---|---|
| user 와 project 의 scoped search 는 `search.Searcher.Scoped` 를 사용하지 않는다. 범위(domain, project, role, user, 자원 그룹, namespace)가 하나의 link table 이 아니라 권한 graph 의 node 라서, 범위의 READ 를 확인하고 범위를 조건(`In`, `Exists`)으로 변환해 `Searcher.Global` 에 전달한다. project 의 user 와 user 의 project 는 `entity_memberships` 에서 id 를 먼저 구한다 | `internal/store/api/user/scoped.go`, `internal/store/api/project/scoped.go` |
| 자원 그룹 assignment 는 user 와 project store 가 `pipeline.ReadNested` 로 읽고, REST 응답과 GraphQL 필드가 같은 읽기를 사용한다. 저장 그룹 assignment 는 storagegroup store 에서 읽는다. REST 의 조회와 검색은 한 부모의 assignment 읽기가 실패하면 오류로 답하고, 쓰기(create, update, delete, restore, purge, bulk, `UpdateMy`) 응답은 그 부모의 assignment 를 빈 목록으로 두고 쓰기 결과를 돌려준다 | `internal/store/api/user/assignments.go`, `internal/store/api/project/assignments.go` |

## container registry 의 credential 과 purge

| 결정 | 정해 둔 곳 |
|---|---|
| credential 은 owner column 이 없고 소유는 권한 graph 의 own edge 뿐이다. scoped search 는 scope 의 own edge 로 id 를 구한 뒤 `id IN` 으로 거른다 | `internal/store/api/credential/search.go`, `internal/store/api/credential/queries.sql` |
| secret 은 JSON 하나로 `credentials.secret` 에 암호화해 저장한다. 읽을 때 복호화해 값이 있는 field 이름(`secretFields`)만 계산하고 값은 돌려주지 않는다. 읽는 행마다 복호화 비용이 든다 | `internal/store/api/credential/store.go`, `internal/domain/credential/kinds.go` |
| credential 과 server 의 link 는 credential 이 scope 이고 server 가 target 인 relation 이다. credential 하나는 server 하나만 섬기고, server 의 type 이 받는 kind 만 link 한다. 같은 쌍을 다시 link 하면 이미 연결됨, 다른 server 이면 다른 server 를 섬김, 없는 쌍의 unlink 는 연결되지 않음으로 답한다 | `internal/store/api/credential/link.go`, `internal/domain/containerregistry/types.go` |
| `Credential.registry` 는 credential node 를 읽을 때 얻은 `RegistryID` 로 server 의 node loader 를 호출한다. 따로 읽지 않아 복호화가 한 번 더 일어나지 않는다. server 에 쓰이지 않는 credential 은 null 이다 | `internal/api/graphql/resolver/credential.go`, `internal/api/graphql/resolver/credential.resolvers.go` |
| server, namespace, credential 의 purge 요청은 `desired_state` 만 기록하고 worker Machine(`lifecycle.ReadyPurgeTransitions`)이 row 를 삭제한다. 자식(server 의 namespace, namespace 의 image)은 `request_children` Action 이 요청하고, purge 는 자식이 남은 동안 Wait 이다. credential 은 `artifact_registries`, `artifact_storages` 가 참조하는 동안 Wait 이다. 외부 registry 를 호출하지 않는다. 이 세 Machine 으로 `state` 와 `desired_state` 가 있는 모든 table 의 slot 이 built 이다 | `internal/store/worker/containerregistry`, `internal/store/worker/containerregistrynamespace`, `internal/store/worker/credential` |
| namespace 의 scoped search 는 scope 의 종류마다 그 scope 의 relation 을 읽는다. domain scope 는 `domain_container_registry_relations`, project scope 는 `project_container_registry_relations` 다. domain scope 는 project relation 을 포함하지 않는다. domain 의 role 은 그 domain 이 own 하는 project scope 도 통과하므로 project scope 로 요청하면 그 project 의 relation 을 읽는다. scope 가 비면 store 입구에서 400 이다 | `internal/store/api/containerregistrynamespace/store.go`, `internal/store/api/containerregistrynamespace/search.go` |
| 관계 filter(server 의 `namespaces`, namespace 의 `images`, `projects`, credential 의 `namespaces`, 모든 `labels`)는 `some`, `every`, `none`, `exists` 로 판정한다. `every` 는 자식이 없으면 참이다. 자식 filter 에 state 조건이 없으면 ready 인 자식만 센다. credential 은 namespace column 이 없어 `namespaces` 조건의 namespace id 를 먼저 읽고 link table 의 `Exists` 로 거른다. 이 읽기는 link table 에 있는 namespace 로 좁힌 statement 하나이고, 조건마다(some, every, none) 한 번씩 든다. 1000개를 넘는 namespace 를 참조하는 조건은 400 이다. `every` 는 조건에 맞지 않는 namespace 수로 센다. namespace 의 `images` 조건은 image 검색과 같이 superadmin, monitor 가 아닌 사용자에게 다른 사용자의 커스텀 이미지를 세지 않는다 | `internal/store/api/containerregistry/relations.go`, `internal/store/api/containerregistrynamespace/relations.go`, `internal/store/api/credential/relations.go` |
| server 의 `settings` filter 는 종류가 선언한 query key(gitlab 의 `api_endpoint`, ecr 의 `region`)의 동등 조건이고, `type` 조건이 있으면 그 종류의 key 만 받는다. `ContainerRegistryType.queryKeys` 는 같은 선언에서 나온다 | `internal/domain/containerregistry/types.go`, `internal/store/api/containerregistry/search.go` |
| DB 테스트가 이름에 붙이는 UUIDv7 은 앞 8자가 시각이라 같은 시각의 두 row 가 같은 이름이 된다. 끝 8자를 사용한다. 감사 entry 를 세는 테스트는 fixture 가 기록한 entry 를 `auditLog.reset` 으로 비운 뒤 센다. 거부된 시도도 감사 entry 를 기록한다 | `internal/store/api/credential/store_test.go`, `internal/store/api/containerregistrynamespace/store_test.go` |
| namespace quota 는 service 가 store 의 결정(`QuotaTarget`, `ChangeQuota`) 뒤에 registry 를 호출한다. 변경의 audit entry 는 registry 호출 전에 커밋하고(설명에 설정 또는 삭제와 "registry 호출이 뒤따른다" 를 적는다) store 는 외부 호출을 하지 않는다 | `internal/service/containerregistrynamespace/service.go`, `internal/store/api/containerregistrynamespace/quota.go` |
| registry client 는 `internal/service/containerregistry` 의 HTTP 구현 하나이고, worker 의 scan Machine 과 manager 의 service 가 같은 구현을 사용한다. 로그인은 namespace 에 접근하는 credential, 없으면 server 를 섬기는 가장 오래된 ready credential, 없으면 익명이고, store 가 복호화해 `Target.Credential` 로 전달한다. scan 한 호출은 `Options.PageLimit`(기본 5분) 안에서 읽고, 시간이 다하면 cursor(`<list cursor>#<index>`)로 읽은 데까지를 알려 다음 호출이 남은 repository 부터 이어 읽는다. `Failed` 는 읽기에 실패한 tag 와, 호출의 시작 repository 가 시간 안에 끝나지 못한 경우이다(그 repository 는 넘어간다). 한 호출의 상한은 약 `PageLimit` 이다. Reach, quota, tag 삭제는 `Options.CallLimit`(기본 60초)이 전체 deadline 이다. Reach 의 목록이 읽는 페이지 수(20)를 넘거나 catalog 가 없으면(404) 일부로 relation 전체를 변경하지 않도록 오류로 답한다 | `internal/service/containerregistry/client.go`, `internal/store/api/containerregistrynamespace/quota.go`, `internal/store/worker/containerregistrynamespacescan/scan.go` |
| checkCredential 은 service 가 store 의 결정(`CheckTarget`) 뒤에 registry 에 로그인이 접근하는 namespace 이름을 묻고, store 의 `ReplaceAccess` 가 그 server 의 namespace 중 이름이 있는 것으로 접근 relation 을 변경한다. registry 가 거부하거나 접근할 수 없으면 접근 relation 은 그대로이다. 거부는 409(msg 가 보인다), 접근할 수 없음은 `errcode.BadGateway`(502, msg 는 숨기고 로그에 남는다)이다. `ReplaceAccess` 는 `CheckTarget` 이 읽은 server id 와 credential 의 `updated_at` 을 받고, 그 사이 credential 이 다른 server 를 섬기거나 변경되면 409 이다 | `internal/service/credential/service.go`, `internal/store/api/credential/check.go` |
| Harbor webhook 은 path 변수가 없는 open path 이다. 이벤트의 project 이름으로 harbor2 server 의 namespace 후보를 찾고 Authorization header 가 저장된 hash 와 맞는 namespace 가 대상이다. 맞는 것이 없으면 401 이다. 증명은 `pipeline.ReadPublic` 으로 먼저 읽고, 맞은 때만 `WriteAsWorker` 가 push 의 tag 마다 scan 을 쓴다. namespace 나 server 가 ready 가 아니면 409 이다 | `internal/store/api/containerregistrynamespacescan/webhook.go`, `internal/manager/app/containerregistrynamespace.go` |
