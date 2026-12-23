## container_registry

[배경](/src/ai/backend/manager/api/adapters/container_registry/KNOWLEDGE.md) · [어댑터](/src/ai/backend/manager/api/adapters/container_registry/adapter.py)

시나리오: 완성

- ops 구성 (5)
  - admin_partial_bulk_purge: 대표 성공 ✓ · 대표 거부 ✓
  - admin_search: 대표 성공 ✓ · 대표 거부 ✓
  - batch_load_by_ids: 대표 성공 ✓ · 대표 거부 ✓
  - lookup_by_name_and_registry_project: 대표 성공 ✓ · 대표 거부 ✓
  - scoped_search: 대표 성공 ✓ · 대표 거부 ✓
- 직접 구현 (6)
  - admin_create: 성공 있음 2 · 거부 있음 2 (global_scope, relation)
  - admin_purge: 성공 있음 2 · 거부 있음 2 (global_scope)
  - admin_update: 성공 있음 3 · 거부 있음 3 (global_scope, membership, relation)
  - apply_allowed_groups: 성공 있음 8 · 거부 있음 6 (relation)
  - apply_global: 성공 있음 2 · 거부 있음 3 (membership)
  - link_project_as_default: 성공 있음 1 · 거부 있음 3 (relation)

**admin_partial_bulk_purge**

| 시나리오 | 판정 |
|---|---|
| [superadmin 이 컨테이너 레지스트리 둘과 존재하지 않는 id 하나를 한 번에 영구 삭제하면, 둘은 삭제되기 전 모습으로 오고 존재하지 않는 id 는 대상이 없다는 이유로 실패 목록에 옵니다](#partial_bulk_purging-purging-several-registries-answers-for-the-missing-one) | 성공 |
| [아무 권한도 받지 않은 사용자가 컨테이너 레지스트리 여럿을 한 번에 영구 삭제하려 하면, 삭제된 것 없이 모두 권한이 없다는 이유로 실패 목록에 옵니다](#partial_bulk_purging-a-user-granted-nothing-purges-none-of-several-registries) | 거부 |

**admin_search**

| 시나리오 | 판정 |
|---|---|
| [superadmin 이 전역 여부 필터로 검색하면 전역이 아닌 컨테이너 레지스트리만 남습니다](#searching-filtering-by-global-visibility-leaves-only-non-global-registries) | 성공 |
| [superadmin 이 종류 필터로 검색하면 그 종류의 컨테이너 레지스트리만 남습니다](#searching-filtering-by-type-leaves-only-matching-registries) | 성공 |
| [superadmin 이 조건 없이 검색하면 미리 저장한 컨테이너 레지스트리가 모두 반환됩니다](#searching-searching-without-a-filter-counts-every-registry) | 성공 |
| [superadmin 이 아닌 사용자가 컨테이너 레지스트리를 검색하려 하면 권한 부족으로 거부됩니다. 이 호출은 호출자가 superadmin 인지만 검사하고 부여된 권한은 보지 않습니다](#searching-a-user-who-is-not-the-superadmin-may-not-search-registries) | 거부 |

**batch_load_by_ids**

| 시나리오 | 판정 |
|---|---|
| [빈 id 목록으로 조회하면 하위 계층을 호출하지 않고 빈 응답이 반환됩니다](#reading-an-empty-id-list-answers-empty-without-calling-the-wiring) | 성공 |
| [superadmin 이 미리 저장한 컨테이너 레지스트리 둘과 존재하지 않는 id 하나를 한 번에 조회하면, 미리 저장한 컨테이너 레지스트리는 요청한 순서대로 반환됩니다. 존재하지 않는 id 의 항목에 무엇이 반환되는지는 아직 정해지지 않았습니다](#reading-loading-many-ids-keeps-the-order) | 성공 |
| [권한을 받지 않은 사용자가 id 여럿을 한 번에 조회하면, 요청 전체가 거부되는 대신 항목마다 권한 부족 거부가 담겨 반환됩니다. 존재하지 않는 id 도 같은 거부로 반환되어 있는지 없는지가 드러나지 않습니다](#reading-a-plain-user-loading-many-ids-is-refused-on-every-id) | 거부 |

**lookup_by_name_and_registry_project**

| 시나리오 | 판정 |
|---|---|
| [읽기 권한이 있는 사용자는 컨테이너 레지스트리 내부 프로젝트명이 없는 컨테이너 레지스트리의 이름을 식별자로 변환할 수 있습니다](#looking_up-readable-registry-key-resolves) | 성공 |
| [존재하지 않는 이름은 읽기 권한이 없을 때와 같은 에러로 거부됩니다](#looking_up-missing-registry-key-is-unresolvable) | 거부 |
| [읽기 권한이 없는 사용자의 이름 조회는 대상의 존재 여부를 드러내지 않고 거부됩니다](#looking_up-unreadable-registry-key-is-unresolvable) | 거부 |

**scoped_search**

| 시나리오 | 판정 |
|---|---|
| [프로젝트 범위에서 레지스트리 읽기 역할을 받은 사용자가 그 범위에서 search 하면, 그 프로젝트와 relation 이 있는 레지스트리만 응답으로 옵니다](#scoped_searching_by_project-a-user-granted-read-in-the-project-searches-its-registries) | 성공 |
| [검색할 도메인에서 레지스트리 조회 권한을 받은 사용자가 그 도메인을 스코프로, 이름을 필터로, 이름순 정렬과 페이지 크기를 한 번에 검색하면, 그 도메인과 relation 이 있는 레지스트리 가운데 필터에 맞는 것만 이름순으로 반환됩니다](#scoped_searching-a-user-reading-registries-in-the-domain-scoped-searches-its-registries) | 성공 |
| [relation 이 없는 프로젝트 범위에서 search 하면 빈 목록이 옵니다](#scoped_searching_by_project-a-user-searches-the-registries-of-a-project-with-no-relation) | 성공 |
| [검색할 도메인에서 레지스트리 조회 권한을 받지 않은 사용자가 그 도메인을 스코프로 검색하면 권한 부족으로 거부됩니다](#scoped_searching-a-user-not-reading-registries-in-the-domain-is-refused) | 거부 |
| [프로젝트 범위에서 레지스트리 읽기 역할 없이 프로젝트 읽기 역할만 받은 사용자가 search 하면 권한 부족으로 거부됩니다](#scoped_searching_by_project-a-user-without-registry-read-may-not-search-the-registries-of-a-project) | 거부 |

**admin_create**

| 시나리오 | 판정 |
|---|---|
| [superadmin 이 허용 프로젝트를 함께 지정해 컨테이너 레지스트리를 생성하면 그 관계도 함께 생성됩니다](#creating-a-project-named-while-creating-is-allowed-on-the-new-registry) | 성공 |
| [superadmin 이 주소, 이름, 종류만 지정해 컨테이너 레지스트리를 생성하면 나머지 필드가 모두 비어 있는 노드가 응답으로 옵니다](#creating-creating-a-registry-with-only-the-required-values-leaves-the-rest-empty) | 성공 |
| [존재하지 않는 프로젝트를 허용 목록에 넣고 컨테이너 레지스트리를 생성하려 하면 그 프로젝트를 찾을 수 없어 거부됩니다](#creating-a-project-that-does-not-exist-is-refused-while-creating) | 거부 |
| [superadmin 이 아닌 사용자가 컨테이너 레지스트리를 생성하려 하면 권한 부족으로 거부됩니다. 이 호출은 호출자가 superadmin 인지만 검사하고 부여된 권한은 보지 않습니다](#creating-a-user-who-is-not-the-superadmin-may-not-create-a-registry) | 거부 |

**admin_purge**

| 시나리오 | 판정 |
|---|---|
| [superadmin 이 컨테이너 레지스트리를 삭제하면 삭제한 id 를 담은 응답이 반환됩니다](#retiring-deleting-a-registry-answers-with-the-id-it-removed) | 성공 |
| [허용 프로젝트가 있는 컨테이너 레지스트리를 삭제하면, 외래 키를 통해 그 허용 목록까지 함께 삭제됩니다](#retiring-deleting-a-registry-takes-its-allowed-projects-with-it) | 성공 |
| [superadmin 이 아닌 사용자가 컨테이너 레지스트리를 삭제하려 하면 권한 부족으로 거부됩니다. 이 호출은 호출자가 superadmin 인지만 검사하고 부여된 권한은 보지 않습니다](#retiring-a-user-who-is-not-the-superadmin-may-not-delete-a-registry) | 거부 |
| [존재하지 않는 id 를 삭제하려 하면 대상을 찾을 수 없어 거부됩니다](#retiring-deleting-an-id-that-holds-no-registry-is-refused) | 거부 |

**admin_update**

| 시나리오 | 판정 |
|---|---|
| [superadmin 이 값을 하나도 지정하지 않고 수정하면 아무것도 바뀌지 않은 노드가 반환됩니다](#editing-an-edit-that-names-no-value-changes-nothing) | 성공 |
| [superadmin 이 주소만 수정하면 주소만 새 값이 되고 나머지 필드는 그대로입니다](#editing-changing-only-the-address-leaves-every-other-field-alone) | 성공 |
| [superadmin 이 컨테이너 레지스트리를 수정하며 프로젝트를 허용하면 그 관계가 생성됩니다](#editing-editing-a-registry-can-add-an-allowed-project) | 성공 |
| [superadmin 이 아닌 사용자가 컨테이너 레지스트리를 수정하려 하면 권한 부족으로 거부됩니다. 이 호출은 호출자가 superadmin 인지만 검사하고 부여된 권한은 보지 않습니다](#editing-a-user-who-is-not-the-superadmin-may-not-edit-a-registry) | 거부 |
| [존재하지 않는 id 를 수정하려 하면 대상을 찾을 수 없어 거부됩니다](#editing-editing-an-id-that-holds-no-registry-is-refused) | 거부 |
| [프로젝트가 비어 있는 컨테이너 레지스트리를 harbor 종류로 수정하려 하면, harbor 는 프로젝트를 요구하므로 거부됩니다](#editing-turning-a-registry-into-harbor-without-a-project-is-refused) | 거부 |

**apply_allowed_groups**

| 시나리오 | 판정 |
|---|---|
| [컨테이너 레지스트리와 프로젝트 두 스코프 모두에 권한을 받은 사용자는 그 프로젝트를 허용 목록에 넣을 수 있습니다](#allowing_projects-a-user-granted-on-both-scopes-allows-a-project-on-a-registry) | 성공 |
| [이 컨테이너 레지스트리를 default 로 허용받은 프로젝트를 허용 목록에 다시 넣어도 거부되지 않고 default 컨테이너 레지스트리도 그대로 유지됩니다](#allowing_projects-allowing-a-project-already-linked-as-its-default-keeps-the-default) | 성공 |
| [이미 허용된 프로젝트를 다시 허용 목록에 넣어도 거부되지 않습니다. 그 쌍은 데이터베이스에서 건너뜁니다](#allowing_projects-allowing-a-project-that-is-already-allowed-is-not-an-error) | 성공 |
| [이미 허용된 프로젝트는 허용 목록에서 뺄 수 있습니다](#allowing_projects-an-allowed-project-is-removed-from-the-allowed-list) | 성공 |
| [양쪽 스코프에 생성 권한만 받은 사용자는 프로젝트를 허용 목록에 넣을 수 있습니다](#allowing_projects-create-permission-on-both-scopes-is-enough-to-allow-a-project) | 성공 |
| [이 컨테이너 레지스트리를 default 로 허용받은 프로젝트를 허용 목록에서 빼면 association 과 함께 default 컨테이너 레지스트리 지정도 사라집니다](#allowing_projects-removing-a-project-linked-as-its-default-drops-the-default) | 성공 |
| [양쪽 스코프에 삭제 권한만 받은 사용자는 허용 프로젝트를 제거할 수 있습니다](#allowing_projects-soft-delete-permission-on-both-scopes-is-enough-to-remove-a-project) | 성공 |
| [권한 검사를 끄면 아무 권한도 받지 않은 사용자도 프로젝트를 허용할 수 있습니다](#allowing_projects-turning-enforcement-off-lets-an-ungranted-user-allow-a-project) | 성공 |
| [존재하지 않는 프로젝트를 허용 목록에 넣으려 하면 그 프로젝트가 없다는 이유로 거부됩니다](#allowing_projects-a-superadmin-naming-a-project-that-does-not-exist-is-refused) | 거부 |
| [지정한 프로젝트 중 실제로 허용된 것이 하나도 없으면 제거할 관계가 없다는 이유로 거부됩니다](#allowing_projects-a-superadmin-removing-a-project-that-was-never-allowed-is-refused) | 거부 |
| [프로젝트에만 권한을 받고 컨테이너 레지스트리에는 받지 못한 사용자가 프로젝트를 허용하려 하면, 관계 연산은 지정한 스코프 모두의 권한을 검사하므로 권한 부족으로 거부됩니다](#allowing_projects-a-user-granted-on-the-project-but-not-the-registry-is-refused) | 거부 |
| [컨테이너 레지스트리에만 권한을 받고 프로젝트에는 받지 못한 사용자가 프로젝트를 허용하려 하면, 관계 연산은 지정한 스코프 모두의 권한을 검사하므로 권한 부족으로 거부됩니다](#allowing_projects-a-user-granted-on-the-registry-but-not-the-project-is-refused) | 거부 |
| [양쪽 스코프에 생성 권한만 받은 사용자가 프로젝트를 제거하면 권한 부족으로 거부됩니다](#allowing_projects-create-permission-does-not-allow-removing-a-project) | 거부 |
| [양쪽 스코프에 삭제 권한만 받은 사용자가 프로젝트를 추가하면 권한 부족으로 거부됩니다](#allowing_projects-soft-delete-permission-does-not-allow-adding-a-project) | 거부 |

**apply_global**

| 시나리오 | 판정 |
|---|---|
| [레지스트리와 public 두 범위에 수정 권한을 받은 사용자가 레지스트리의 전역 여부를 거짓으로 바꾸면, 같은 레지스트리가 전역이 아닌 채로 통째로 반환됩니다](#setting_global-a-user-granted-on-both-scopes-takes-a-registry-out-of-public) | 성공 |
| [superadmin 이 레지스트리의 전역 여부를 거짓으로 바꾸면, 같은 레지스트리가 전역이 아닌 채로 통째로 반환됩니다](#setting_global-the-superadmin-takes-a-registry-out-of-public) | 성공 |
| [아무 권한도 받지 않은 사용자가 레지스트리의 전역 여부를 바꾸려 하면 권한 부족으로 거부됩니다. 이 호출은 레지스트리와 public 스코프 양쪽의 권한을 함께 봅니다](#setting_global-a-user-granted-nothing-may-not-change-a-registry-visibility) | 거부 |
| [public 에 수정 권한을 받고 레지스트리에는 받지 않은 사용자가 레지스트리의 전역 여부를 바꾸려 하면 권한 부족으로 거부됩니다. 이 호출은 두 스코프 가운데 하나만 허락해도 통과하지 않습니다](#setting_global-a-user-granted-on-public-but-not-the-registry-may-not-change-a-registry-visibility) | 거부 |
| [레지스트리에 수정 권한을 받고 public 에는 받지 않은 사용자가 레지스트리의 전역 여부를 바꾸려 하면 권한 부족으로 거부됩니다. 이 호출은 두 스코프 가운데 하나만 허락해도 통과하지 않습니다](#setting_global-a-user-granted-on-the-registry-but-not-public-may-not-change-a-registry-visibility) | 거부 |

**link_project_as_default**

| 시나리오 | 판정 |
|---|---|
| [컨테이너 레지스트리와 프로젝트 양쪽에 생성 권한을 받은 사용자는 프로젝트와 컨테이너 레지스트리 사이에 association 을 만들며 default 로 지정할 수 있습니다](#linking_default_project-create-permission-on-both-scopes-links-a-project-as-its-default) | 성공 |
| [컨테이너 레지스트리와 association 이 이미 있는 프로젝트에 association 을 만들며 default 로 지정하려 하면 기존 association 은 그대로 남아 default 로 지정할 수 없으므로 거부됩니다](#linking_default_project-a-project-already-allowed-on-the-registry-cannot-link-it-as-a-default) | 거부 |
| [다른 컨테이너 레지스트리를 이미 default 로 가진 프로젝트에 association 을 만들며 default 로 지정하려 하면 프로젝트당 default 컨테이너 레지스트리는 하나뿐이므로 거부되고, 기존 default 컨테이너 레지스트리는 유지됩니다](#linking_default_project-a-project-that-already-has-a-default-registry-cannot-link-another) | 거부 |
| [컨테이너 레지스트리에만 권한을 받고 프로젝트에는 받지 못한 사용자가 association 을 만들며 default 로 지정하려 하면, 관계 연산은 지정한 스코프 모두의 권한을 검사하므로 권한 부족으로 거부됩니다](#linking_default_project-a-user-granted-on-the-registry-but-not-the-project-cannot-link-a-default) | 거부 |

### admin_partial_bulk_purge

<a id="partial_bulk_purging-purging-several-registries-answers-for-the-missing-one"></a>

#### [purging-several-registries-answers-for-the-missing-one](/tests/scenario/bai_scenario/manager/container_registry/test_partial_bulk_purging.py): pass

superadmin 이 컨테이너 레지스트리 둘과 존재하지 않는 id 하나를 한 번에 영구 삭제하면, 둘은 삭제되기 전 모습으로 오고 존재하지 않는 id 는 대상이 없다는 이유로 실패 목록에 옵니다

Given

- 레지스트리 2개, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_partial_bulk_purge: user-1이 컨테이너 레지스트리 2개와 존재하지 않는 id 하나를 한 번에 영구 삭제합니다

Then

- 미리 저장한 컨테이너 레지스트리가 모두 삭제되기 전 모습으로 오고, 존재하지 않는 id 는 대상이 없다는 이유로 실패 목록에 옵니다
  - successes count = 2
  - successes[0].id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - successes[0].entity_id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - successes[0].url = 'https://wanted-1.scenario.local'
  - successes[0].registry_name = 'wanted-1'
  - successes[0].type = <ContainerRegistryType.DOCKER: 'docker'>
  - successes[0].project = None
  - successes[0].username = None
  - successes[0].ssl_verify = True
  - successes[0].is_global = True
  - successes[0].extra = {'access_key': 'scenario-access-key', 'secret_access_key': 'scenario-secret-access-key', 'webhook_auth_header': 'scenario-webhook-auth-header', 'region': 'us-east-1'}
  - successes[1].id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - successes[1].entity_id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - successes[1].url = 'https://other-1.scenario.local'
  - successes[1].registry_name = 'other-1'
  - successes[1].type = <ContainerRegistryType.HARBOR2: 'harbor2'>
  - successes[1].project = None
  - successes[1].username = None
  - successes[1].ssl_verify = True
  - successes[1].is_global = False
  - successes[1].extra = None
  - failed count = 1
  - failed[0].id: 요청에 넣은, 존재하지 않는 id 와 같다
  - failed[0].message: 'not found'를 담은 이유

<a id="partial_bulk_purging-a-user-granted-nothing-purges-none-of-several-registries"></a>

#### [a-user-granted-nothing-purges-none-of-several-registries](/tests/scenario/bai_scenario/manager/container_registry/test_partial_bulk_purging.py): pass

아무 권한도 받지 않은 사용자가 컨테이너 레지스트리 여럿을 한 번에 영구 삭제하려 하면, 삭제된 것 없이 모두 권한이 없다는 이유로 실패 목록에 옵니다

Given

- 레지스트리 2개, user 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_partial_bulk_purge: user-1이 컨테이너 레지스트리 2개를 한 번에 영구 삭제합니다

Then

- 처리된 컨테이너 레지스트리 없이 대상이 모두 실패 목록에 옵니다
  - successes = []
  - failed count = 2
  - failed[0].id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - 거부: failed[0]: Insufficient permission
  - failed[1].id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - 거부: failed[1]: Insufficient permission

### admin_search

<a id="searching-filtering-by-global-visibility-leaves-only-non-global-registries"></a>

#### [filtering-by-global-visibility-leaves-only-non-global-registries](/tests/scenario/bai_scenario/manager/container_registry/test_searching.py): pass

superadmin 이 전역 여부 필터로 검색하면 전역이 아닌 컨테이너 레지스트리만 남습니다

Given

- 레지스트리 2개, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_search: user-1이 non-global 필터로 검색합니다

Then

- 전역이 아닌 컨테이너 레지스트리만 반환됩니다
  - items: 미리 저장한 컨테이너 레지스트리와 같다
  - total_count = 1
  - has_next_page = False
  - has_previous_page = False

<a id="searching-filtering-by-type-leaves-only-matching-registries"></a>

#### [filtering-by-type-leaves-only-matching-registries](/tests/scenario/bai_scenario/manager/container_registry/test_searching.py): pass

superadmin 이 종류 필터로 검색하면 그 종류의 컨테이너 레지스트리만 남습니다

Given

- 레지스트리 2개, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_search: user-1이 type 필터로 검색합니다

Then

- 필터와 일치하는 컨테이너 레지스트리 하나만 남습니다
  - items: 미리 저장한 컨테이너 레지스트리와 같다
  - total_count = 1
  - has_next_page = False
  - has_previous_page = False

<a id="searching-searching-without-a-filter-counts-every-registry"></a>

#### [searching-without-a-filter-counts-every-registry](/tests/scenario/bai_scenario/manager/container_registry/test_searching.py): pass

superadmin 이 조건 없이 검색하면 미리 저장한 컨테이너 레지스트리가 모두 반환됩니다

Given

- 레지스트리 2개, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_search: user-1이 조건 없이 검색합니다

Then

- 미리 저장한 컨테이너 레지스트리가 모두 집계됩니다
  - items: 미리 저장한 컨테이너 레지스트리와 같다
  - total_count = 2
  - has_next_page = False
  - has_previous_page = False

<a id="searching-a-user-who-is-not-the-superadmin-may-not-search-registries"></a>

#### [a-user-who-is-not-the-superadmin-may-not-search-registries](/tests/scenario/bai_scenario/manager/container_registry/test_searching.py): pass

superadmin 이 아닌 사용자가 컨테이너 레지스트리를 검색하려 하면 권한 부족으로 거부됩니다. 이 호출은 호출자가 superadmin 인지만 검사하고 부여된 권한은 보지 않습니다

Given

- 레지스트리 2개, user 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_search: user-1이 조건 없이 검색합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

### batch_load_by_ids

<a id="reading-an-empty-id-list-answers-empty-without-calling-the-wiring"></a>

#### [an-empty-id-list-answers-empty-without-calling-the-wiring](/tests/scenario/bai_scenario/manager/container_registry/test_reading.py): pass

빈 id 목록으로 조회하면 하위 계층을 호출하지 않고 빈 응답이 반환됩니다

Given

- 레지스트리 2개, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.batch_load_by_ids: user-1이 빈 id 목록으로 조회합니다

Then

- 빈 응답이 반환됩니다
  - items = []

<a id="reading-loading-many-ids-keeps-the-order"></a>

#### [loading-many-ids-keeps-the-order](/tests/scenario/bai_scenario/manager/container_registry/test_reading.py): pass

superadmin 이 미리 저장한 컨테이너 레지스트리 둘과 존재하지 않는 id 하나를 한 번에 조회하면, 미리 저장한 컨테이너 레지스트리는 요청한 순서대로 반환됩니다. 존재하지 않는 id 의 항목에 무엇이 반환되는지는 아직 정해지지 않았습니다

Given

- 레지스트리 2개, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.batch_load_by_ids: user-1이 미리 저장한 컨테이너 레지스트리 둘과 존재하지 않는 id 하나를 한 번에 조회합니다

Then

- 미리 저장한 컨테이너 레지스트리는 요청한 순서대로 반환되고, 존재하지 않는 id 의 항목은 검사하지 않습니다. 레지스트리의 자격증명은 저장된 값 그대로입니다
  - length = 3
  - [0].registry_name = 'wanted-1'
  - [0].extra = {'access_key': 'scenario-access-key', 'secret_access_key': 'scenario-secret-access-key', 'webhook_auth_header': 'scenario-webhook-auth-header', 'region': 'us-east-1'}
  - [1]: 건너뜀: 존재하지 않는 id 에 superadmin 이 받는 응답은 아직 정해지지 않았습니다
  - [2].registry_name = 'other-1'

<a id="reading-a-plain-user-loading-many-ids-is-refused-on-every-id"></a>

#### [a-plain-user-loading-many-ids-is-refused-on-every-id](/tests/scenario/bai_scenario/manager/container_registry/test_reading.py): pass

권한을 받지 않은 사용자가 id 여럿을 한 번에 조회하면, 요청 전체가 거부되는 대신 항목마다 권한 부족 거부가 담겨 반환됩니다. 존재하지 않는 id 도 같은 거부로 반환되어 있는지 없는지가 드러나지 않습니다

Given

- 레지스트리 2개, user 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 wanted-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.batch_load_by_ids: user-1이 미리 저장한 컨테이너 레지스트리 둘과 존재하지 않는 id 하나를 한 번에 조회합니다

Then

- 항목마다 권한 부족 거부가 담겨 반환됩니다
  - length = 3
  - 거부: NotEnoughPermission
  - 거부: NotEnoughPermission
  - 거부: NotEnoughPermission

### lookup_by_name_and_registry_project

<a id="looking_up-readable-registry-key-resolves"></a>

#### [readable-registry-key-resolves](/tests/scenario/bai_scenario/manager/container_registry/test_looking_up.py): pass

읽기 권한이 있는 사용자는 컨테이너 레지스트리 내부 프로젝트명이 없는 컨테이너 레지스트리의 이름을 식별자로 변환할 수 있습니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 READ 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유

When

- ContainerRegistryAdapter.lookup_by_name_and_registry_project: 일반 사용자가 이름과 컨테이너 레지스트리 내부 프로젝트명으로 컨테이너 레지스트리 식별자를 조회합니다

Then

- 준비한 컨테이너 레지스트리의 식별자가 반환됩니다
  - registry: 준비한 컨테이너 레지스트리와 같다

<a id="looking_up-missing-registry-key-is-unresolvable"></a>

#### [missing-registry-key-is-unresolvable](/tests/scenario/bai_scenario/manager/container_registry/test_looking_up.py): pass

존재하지 않는 이름은 읽기 권한이 없을 때와 같은 에러로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 READ 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유

When

- ContainerRegistryAdapter.lookup_by_name_and_registry_project: 일반 사용자가 이름과 컨테이너 레지스트리 내부 프로젝트명으로 컨테이너 레지스트리 식별자를 조회합니다

Then

- 거부됩니다
  - 거부: GenericBadRequest

<a id="looking_up-unreadable-registry-key-is-unresolvable"></a>

#### [unreadable-registry-key-is-unresolvable](/tests/scenario/bai_scenario/manager/container_registry/test_looking_up.py): pass

읽기 권한이 없는 사용자의 이름 조회는 대상의 존재 여부를 드러내지 않고 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 아무 권한도 없음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.lookup_by_name_and_registry_project: 일반 사용자가 이름과 컨테이너 레지스트리 내부 프로젝트명으로 컨테이너 레지스트리 식별자를 조회합니다

Then

- 거부됩니다
  - 거부: GenericBadRequest

### scoped_search

<a id="scoped_searching_by_project-a-user-granted-read-in-the-project-searches-its-registries"></a>

#### [a-user-granted-read-in-the-project-searches-its-registries](/tests/scenario/bai_scenario/manager/container_registry/test_scoped_searching_by_project.py): pass

프로젝트 범위에서 레지스트리 읽기 역할을 받은 사용자가 그 범위에서 search 하면, 그 프로젝트와 relation 이 있는 레지스트리만 응답으로 옵니다

Given

- 프로젝트 하나, 그 프로젝트와 relation 이 있는 레지스트리 2개와 없는 레지스트리 하나, 그리고 그 프로젝트 범위의 레지스트리 읽기 역할을 받은 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 컨테이너 레지스트리 related-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 related-2: 이미지를 가져오는 곳
  - 프로젝트 team-1 가 허용한 컨테이너 레지스트리 related-1
  - 프로젝트 team-1 가 허용한 컨테이너 레지스트리 related-2
  - 프로젝트 other-1
  - 컨테이너 레지스트리 unrelated-1: 이미지를 가져오는 곳
  - 프로젝트 other-1 가 허용한 컨테이너 레지스트리 unrelated-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - read-in-project 권한을 받은 사용자 준비
    - 역할 read-in-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 read-in-project-1: container_registry 전체에 READ 허용
    - 일반 사용자 user-1: 역할 read-in-project-1 보유

When

- ContainerRegistryAdapter.scoped_search: user-1이 프로젝트 team-1 범위에서 search 합니다

Then

- 그 프로젝트와 relation 이 있는 레지스트리만 남고, 레지스트리의 자격증명은 '*****' 로 반환됩니다
  - items = ['related-1', 'related-2']
  - items[0].extra = {'access_key': '*****', 'secret_access_key': '*****', 'webhook_auth_header': '*****', 'region': 'us-east-1'}
  - items[1].extra = {'access_key': '*****', 'secret_access_key': '*****', 'webhook_auth_header': '*****', 'region': 'us-east-1'}
  - total_count = 2
  - has_next_page = False
  - has_previous_page = False

<a id="scoped_searching-a-user-reading-registries-in-the-domain-scoped-searches-its-registries"></a>

#### [a-user-reading-registries-in-the-domain-scoped-searches-its-registries](/tests/scenario/bai_scenario/manager/container_registry/test_scoped_searching.py): pass

검색할 도메인에서 레지스트리 조회 권한을 받은 사용자가 그 도메인을 스코프로, 이름을 필터로, 이름순 정렬과 페이지 크기를 한 번에 검색하면, 그 도메인과 relation 이 있는 레지스트리 가운데 필터에 맞는 것만 이름순으로 반환됩니다

Given

- 도메인 둘과 레지스트리 다섯 사이에 relation 여섯이 있고, 한 도메인에 속해 그 도메인에서 레지스트리 조회 권한을 받은 user 한 명이 있습니다. 레지스트리 하나는 그 도메인과 relation 이 없습니다
  - 도메인 home-1
  - 도메인 other-1
  - 컨테이너 레지스트리 beta-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 alpha-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 gamma-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-2: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 outside-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 beta-1
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 alpha-1
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 gamma-1
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 other-2
  - 도메인 other-1 가 허용한 컨테이너 레지스트리 beta-1
  - 도메인 other-1 가 허용한 컨테이너 레지스트리 outside-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - read-registries-in-domain 권한을 받은 사용자 준비
    - 역할 read-registries-in-domain-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 read-registries-in-domain-1: container_registry 전체에 READ 허용
    - 일반 사용자 user-1: 역할 read-registries-in-domain-1 보유

When

- ContainerRegistryAdapter.scoped_search: user-1이 검색할 도메인을 스코프로, 다른 레지스트리를 빼는 이름 필터와 이름순 정렬, 페이지 크기를 한 번에 조회합니다

Then

- 검색할 도메인과 relation 이 있는 레지스트리 가운데 필터에 맞는 셋이 이름순으로 각각 전체가 반환되고, 필터에 맞지 않는 레지스트리와 검색할 도메인과 relation 이 없는 레지스트리는 반환되지 않습니다
  - total_count = 3
  - items count = 3
  - has_next_page = False
  - has_previous_page = False
  - items[0].id: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[0].entity_id: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[0].url: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[0].registry_name: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[0].type = <ContainerRegistryType.DOCKER: 'docker'>
  - items[0].project = None
  - items[0].username = None
  - items[0].ssl_verify = True
  - items[0].is_global = True
  - items[0].extra = None
  - items[1].id: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[1].entity_id: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[1].url: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[1].registry_name: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[1].type = <ContainerRegistryType.DOCKER: 'docker'>
  - items[1].project = None
  - items[1].username = None
  - items[1].ssl_verify = True
  - items[1].is_global = True
  - items[1].extra = None
  - items[2].id: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[2].entity_id: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[2].url: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[2].registry_name: 이름순으로 읽은 찾는 레지스트리와 같다
  - items[2].type = <ContainerRegistryType.DOCKER: 'docker'>
  - items[2].project = None
  - items[2].username = None
  - items[2].ssl_verify = True
  - items[2].is_global = True
  - items[2].extra = None

<a id="scoped_searching_by_project-a-user-searches-the-registries-of-a-project-with-no-relation"></a>

#### [a-user-searches-the-registries-of-a-project-with-no-relation](/tests/scenario/bai_scenario/manager/container_registry/test_scoped_searching_by_project.py): pass

relation 이 없는 프로젝트 범위에서 search 하면 빈 목록이 옵니다

Given

- 프로젝트 하나, 그 프로젝트와 relation 이 있는 레지스트리 0개와 없는 레지스트리 하나, 그리고 그 프로젝트 범위의 레지스트리 읽기 역할을 받은 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 프로젝트 other-1
  - 컨테이너 레지스트리 unrelated-1: 이미지를 가져오는 곳
  - 프로젝트 other-1 가 허용한 컨테이너 레지스트리 unrelated-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - read-in-project 권한을 받은 사용자 준비
    - 역할 read-in-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 read-in-project-1: container_registry 전체에 READ 허용
    - 일반 사용자 user-1: 역할 read-in-project-1 보유

When

- ContainerRegistryAdapter.scoped_search: user-1이 프로젝트 team-1 범위에서 search 합니다

Then

- 그 프로젝트와 relation 이 있는 레지스트리만 남고, 레지스트리의 자격증명은 '*****' 로 반환됩니다
  - items = []
  - total_count = 0
  - has_next_page = False
  - has_previous_page = False

<a id="scoped_searching-a-user-not-reading-registries-in-the-domain-is-refused"></a>

#### [a-user-not-reading-registries-in-the-domain-is-refused](/tests/scenario/bai_scenario/manager/container_registry/test_scoped_searching.py): pass

검색할 도메인에서 레지스트리 조회 권한을 받지 않은 사용자가 그 도메인을 스코프로 검색하면 권한 부족으로 거부됩니다

Given

- 도메인 둘과 레지스트리 다섯 사이에 relation 여섯이 있고, 한 도메인에 속해 아무 권한도 받지 않은 user 한 명이 있습니다. 레지스트리 하나는 그 도메인과 relation 이 없습니다
  - 도메인 home-1
  - 도메인 other-1
  - 컨테이너 레지스트리 beta-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 alpha-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 gamma-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-2: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 outside-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 beta-1
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 alpha-1
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 gamma-1
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 other-2
  - 도메인 other-1 가 허용한 컨테이너 레지스트리 beta-1
  - 도메인 other-1 가 허용한 컨테이너 레지스트리 outside-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.scoped_search: user-1이 검색할 도메인을 스코프로, 다른 레지스트리를 빼는 이름 필터와 이름순 정렬, 페이지 크기를 한 번에 조회합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="scoped_searching_by_project-a-user-without-registry-read-may-not-search-the-registries-of-a-project"></a>

#### [a-user-without-registry-read-may-not-search-the-registries-of-a-project](/tests/scenario/bai_scenario/manager/container_registry/test_scoped_searching_by_project.py): pass

프로젝트 범위에서 레지스트리 읽기 역할 없이 프로젝트 읽기 역할만 받은 사용자가 search 하면 권한 부족으로 거부됩니다

Given

- 프로젝트 하나, 그 프로젝트와 relation 이 있는 레지스트리 2개와 없는 레지스트리 하나, 그리고 그 프로젝트 범위의 프로젝트 읽기 역할을 받은 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 컨테이너 레지스트리 related-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 related-2: 이미지를 가져오는 곳
  - 프로젝트 team-1 가 허용한 컨테이너 레지스트리 related-1
  - 프로젝트 team-1 가 허용한 컨테이너 레지스트리 related-2
  - 프로젝트 other-1
  - 컨테이너 레지스트리 unrelated-1: 이미지를 가져오는 곳
  - 프로젝트 other-1 가 허용한 컨테이너 레지스트리 unrelated-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - read-in-project 권한을 받은 사용자 준비
    - 역할 read-in-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 read-in-project-1: project 전체에 READ 허용
    - 일반 사용자 user-1: 역할 read-in-project-1 보유

When

- ContainerRegistryAdapter.scoped_search: user-1이 프로젝트 team-1 범위에서 search 합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

### admin_create

<a id="creating-a-project-named-while-creating-is-allowed-on-the-new-registry"></a>

#### [a-project-named-while-creating-is-allowed-on-the-new-registry](/tests/scenario/bai_scenario/manager/container_registry/test_creating.py): pass

superadmin 이 허용 프로젝트를 함께 지정해 컨테이너 레지스트리를 생성하면 그 관계도 함께 생성됩니다

Given

- 레지스트리 없음, 프로젝트 하나, 도메인 하나에 속한 superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_create: user-1이 미리 저장한 프로젝트를 허용 목록에 넣고 https://made.scenario.local 로 생성합니다

Then

- 생성한 레지스트리 전체가 반환됩니다
  - entity_id: 응답의 id 와 같다
  - url = 'https://made.scenario.local'
  - registry_name = 'made-registry'
  - type = <ContainerRegistryType.DOCKER: 'docker'>
  - project = None
  - username = None
  - ssl_verify = True
  - is_global = True
  - extra = None
  - id: 건너뜀: 데이터베이스가 생성합니다

<a id="creating-creating-a-registry-with-only-the-required-values-leaves-the-rest-empty"></a>

#### [creating-a-registry-with-only-the-required-values-leaves-the-rest-empty](/tests/scenario/bai_scenario/manager/container_registry/test_creating.py): pass

superadmin 이 주소, 이름, 종류만 지정해 컨테이너 레지스트리를 생성하면 나머지 필드가 모두 비어 있는 노드가 응답으로 옵니다

Given

- 레지스트리 없음, 프로젝트 하나, 도메인 하나에 속한 superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_create: user-1이 허용 목록 없이 https://made.scenario.local 로 생성합니다

Then

- 생성한 레지스트리 전체가 반환됩니다
  - entity_id: 응답의 id 와 같다
  - url = 'https://made.scenario.local'
  - registry_name = 'made-registry'
  - type = <ContainerRegistryType.DOCKER: 'docker'>
  - project = None
  - username = None
  - ssl_verify = True
  - is_global = True
  - extra = None
  - id: 건너뜀: 데이터베이스가 생성합니다

<a id="creating-a-project-that-does-not-exist-is-refused-while-creating"></a>

#### [a-project-that-does-not-exist-is-refused-while-creating](/tests/scenario/bai_scenario/manager/container_registry/test_creating.py): pass

존재하지 않는 프로젝트를 허용 목록에 넣고 컨테이너 레지스트리를 생성하려 하면 그 프로젝트를 찾을 수 없어 거부됩니다

Given

- 레지스트리 없음, 프로젝트 하나, 도메인 하나에 속한 superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_create: user-1이 존재하지 않는 프로젝트를 허용 목록에 넣고 https://made.scenario.local 로 생성합니다

Then

- 거부됩니다
  - 거부: ProjectNotFound

<a id="creating-a-user-who-is-not-the-superadmin-may-not-create-a-registry"></a>

#### [a-user-who-is-not-the-superadmin-may-not-create-a-registry](/tests/scenario/bai_scenario/manager/container_registry/test_creating.py): pass

superadmin 이 아닌 사용자가 컨테이너 레지스트리를 생성하려 하면 권한 부족으로 거부됩니다. 이 호출은 호출자가 superadmin 인지만 검사하고 부여된 권한은 보지 않습니다

Given

- 레지스트리 없음, 프로젝트 하나, 도메인 하나에 속한 user 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_create: user-1이 허용 목록 없이 https://made.scenario.local 로 생성합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

### admin_purge

<a id="retiring-deleting-a-registry-answers-with-the-id-it-removed"></a>

#### [deleting-a-registry-answers-with-the-id-it-removed](/tests/scenario/bai_scenario/manager/container_registry/test_retiring.py): pass

superadmin 이 컨테이너 레지스트리를 삭제하면 삭제한 id 를 담은 응답이 반환됩니다

Given

- 레지스트리 하나, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_purge: user-1이 미리 저장한 레지스트리를 삭제합니다

Then

- 삭제한 id 가 반환됩니다
  - id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - entity_id: 미리 저장한 컨테이너 레지스트리의 id 와 같다

<a id="retiring-deleting-a-registry-takes-its-allowed-projects-with-it"></a>

#### [deleting-a-registry-takes-its-allowed-projects-with-it](/tests/scenario/bai_scenario/manager/container_registry/test_retiring.py): pass

허용 프로젝트가 있는 컨테이너 레지스트리를 삭제하면, 외래 키를 통해 그 허용 목록까지 함께 삭제됩니다

Given

- 레지스트리 하나, 프로젝트 하나가 이미 허용돼 있음, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 프로젝트 project-1 가 허용한 컨테이너 레지스트리 host-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_purge: user-1이 미리 저장한 레지스트리를 삭제합니다

Then

- 삭제한 id 가 반환됩니다
  - id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - entity_id: 미리 저장한 컨테이너 레지스트리의 id 와 같다

<a id="retiring-a-user-who-is-not-the-superadmin-may-not-delete-a-registry"></a>

#### [a-user-who-is-not-the-superadmin-may-not-delete-a-registry](/tests/scenario/bai_scenario/manager/container_registry/test_retiring.py): pass

superadmin 이 아닌 사용자가 컨테이너 레지스트리를 삭제하려 하면 권한 부족으로 거부됩니다. 이 호출은 호출자가 superadmin 인지만 검사하고 부여된 권한은 보지 않습니다

Given

- 레지스트리 하나, user 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_purge: user-1이 미리 저장한 레지스트리를 삭제합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

<a id="retiring-deleting-an-id-that-holds-no-registry-is-refused"></a>

#### [deleting-an-id-that-holds-no-registry-is-refused](/tests/scenario/bai_scenario/manager/container_registry/test_retiring.py): pass

존재하지 않는 id 를 삭제하려 하면 대상을 찾을 수 없어 거부됩니다

Given

- 레지스트리 하나, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_purge: user-1이 존재하지 않는 id 를 삭제합니다

Then

- 거부됩니다
  - 거부: ContainerRegistryNotFound

### admin_update

<a id="editing-an-edit-that-names-no-value-changes-nothing"></a>

#### [an-edit-that-names-no-value-changes-nothing](/tests/scenario/bai_scenario/manager/container_registry/test_editing.py): pass

superadmin 이 값을 하나도 지정하지 않고 수정하면 아무것도 바뀌지 않은 노드가 반환됩니다

Given

- 레지스트리 하나, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_update: user-1이 아무 값도 지정하지 않고 수정합니다

Then

- 미리 저장한 레지스트리 전체가 반환됩니다
  - entity_id: 미리 저장한 레지스트리의 id 와 같다
  - url = 'https://host-1.scenario.local'
  - registry_name = 'host-1'
  - type = <ContainerRegistryType.DOCKER: 'docker'>
  - project = None
  - username = None
  - ssl_verify = True
  - is_global = True
  - extra = None
  - id: 건너뜀: 데이터베이스가 생성합니다

<a id="editing-changing-only-the-address-leaves-every-other-field-alone"></a>

#### [changing-only-the-address-leaves-every-other-field-alone](/tests/scenario/bai_scenario/manager/container_registry/test_editing.py): pass

superadmin 이 주소만 수정하면 주소만 새 값이 되고 나머지 필드는 그대로입니다

Given

- 레지스트리 하나, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_update: user-1이 주소를 https://moved.scenario.local 로 수정합니다

Then

- 미리 저장한 레지스트리 전체가 반환됩니다
  - entity_id: 미리 저장한 레지스트리의 id 와 같다
  - url = 'https://moved.scenario.local'
  - registry_name = 'host-1'
  - type = <ContainerRegistryType.DOCKER: 'docker'>
  - project = None
  - username = None
  - ssl_verify = True
  - is_global = True
  - extra = None
  - id: 건너뜀: 데이터베이스가 생성합니다

<a id="editing-editing-a-registry-can-add-an-allowed-project"></a>

#### [editing-a-registry-can-add-an-allowed-project](/tests/scenario/bai_scenario/manager/container_registry/test_editing.py): pass

superadmin 이 컨테이너 레지스트리를 수정하며 프로젝트를 허용하면 그 관계가 생성됩니다

Given

- 레지스트리 하나, 프로젝트 하나, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_update: user-1이 미리 저장한 프로젝트를 허용 목록에 넣으며 수정합니다

Then

- 미리 저장한 레지스트리 전체가 반환됩니다
  - entity_id: 미리 저장한 레지스트리의 id 와 같다
  - url = 'https://host-1.scenario.local'
  - registry_name = 'host-1'
  - type = <ContainerRegistryType.DOCKER: 'docker'>
  - project = None
  - username = None
  - ssl_verify = True
  - is_global = True
  - extra = None
  - id: 건너뜀: 데이터베이스가 생성합니다

<a id="editing-a-user-who-is-not-the-superadmin-may-not-edit-a-registry"></a>

#### [a-user-who-is-not-the-superadmin-may-not-edit-a-registry](/tests/scenario/bai_scenario/manager/container_registry/test_editing.py): pass

superadmin 이 아닌 사용자가 컨테이너 레지스트리를 수정하려 하면 권한 부족으로 거부됩니다. 이 호출은 호출자가 superadmin 인지만 검사하고 부여된 권한은 보지 않습니다

Given

- 레지스트리 하나, user 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_update: user-1이 주소를 https://moved.scenario.local 로 수정합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

<a id="editing-editing-an-id-that-holds-no-registry-is-refused"></a>

#### [editing-an-id-that-holds-no-registry-is-refused](/tests/scenario/bai_scenario/manager/container_registry/test_editing.py): pass

존재하지 않는 id 를 수정하려 하면 대상을 찾을 수 없어 거부됩니다

Given

- 레지스트리 하나, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_update: user-1이 존재하지 않는 id 를 수정합니다

Then

- 거부됩니다
  - 거부: ContainerRegistryNotFound

<a id="editing-turning-a-registry-into-harbor-without-a-project-is-refused"></a>

#### [turning-a-registry-into-harbor-without-a-project-is-refused](/tests/scenario/bai_scenario/manager/container_registry/test_editing.py): pass

프로젝트가 비어 있는 컨테이너 레지스트리를 harbor 종류로 수정하려 하면, harbor 는 프로젝트를 요구하므로 거부됩니다

Given

- 레지스트리 하나, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.admin_update: user-1이 종류를 harbor2로 수정합니다

Then

- 거부됩니다
  - 거부: InvalidContainerRegistryProject

### apply_allowed_groups

<a id="allowing_projects-a-user-granted-on-both-scopes-allows-a-project-on-a-registry"></a>

#### [a-user-granted-on-both-scopes-allows-a-project-on-a-registry](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

컨테이너 레지스트리와 프로젝트 두 스코프 모두에 권한을 받은 사용자는 그 프로젝트를 허용 목록에 넣을 수 있습니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에 넣음

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="allowing_projects-allowing-a-project-already-linked-as-its-default-keeps-the-default"></a>

#### [allowing-a-project-already-linked-as-its-default-keeps-the-default](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

이 컨테이너 레지스트리를 default 로 허용받은 프로젝트를 허용 목록에 다시 넣어도 거부되지 않고 default 컨테이너 레지스트리도 그대로 유지됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명, 프로젝트는 이미 이 레지스트리를 default 로 허용돼 있음
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 project-1 가 default 컨테이너 레지스트리로 허용한 컨테이너 레지스트리 host-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에 넣음

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="allowing_projects-allowing-a-project-that-is-already-allowed-is-not-an-error"></a>

#### [allowing-a-project-that-is-already-allowed-is-not-an-error](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

이미 허용된 프로젝트를 다시 허용 목록에 넣어도 거부되지 않습니다. 그 쌍은 데이터베이스에서 건너뜁니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명, 프로젝트는 이미 허용돼 있음
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 project-1 가 허용한 컨테이너 레지스트리 host-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에 넣음

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="allowing_projects-an-allowed-project-is-removed-from-the-allowed-list"></a>

#### [an-allowed-project-is-removed-from-the-allowed-list](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

이미 허용된 프로젝트는 허용 목록에서 뺄 수 있습니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명, 프로젝트는 이미 허용돼 있음
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 project-1 가 허용한 컨테이너 레지스트리 host-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에서 뺌

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="allowing_projects-create-permission-on-both-scopes-is-enough-to-allow-a-project"></a>

#### [create-permission-on-both-scopes-is-enough-to-allow-a-project](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

양쪽 스코프에 생성 권한만 받은 사용자는 프로젝트를 허용 목록에 넣을 수 있습니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에 넣음

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="allowing_projects-removing-a-project-linked-as-its-default-drops-the-default"></a>

#### [removing-a-project-linked-as-its-default-drops-the-default](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

이 컨테이너 레지스트리를 default 로 허용받은 프로젝트를 허용 목록에서 빼면 association 과 함께 default 컨테이너 레지스트리 지정도 사라집니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명, 프로젝트는 이미 이 레지스트리를 default 로 허용돼 있음
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 project-1 가 default 컨테이너 레지스트리로 허용한 컨테이너 레지스트리 host-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에서 뺌

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="allowing_projects-soft-delete-permission-on-both-scopes-is-enough-to-remove-a-project"></a>

#### [soft-delete-permission-on-both-scopes-is-enough-to-remove-a-project](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

양쪽 스코프에 삭제 권한만 받은 사용자는 허용 프로젝트를 제거할 수 있습니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명, 프로젝트는 이미 허용돼 있음
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 project-1 가 허용한 컨테이너 레지스트리 host-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에서 뺌

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="allowing_projects-turning-enforcement-off-lets-an-ungranted-user-allow-a-project"></a>

#### [turning-enforcement-off-lets-an-ungranted-user-allow-a-project](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

권한 검사를 끄면 아무 권한도 받지 않은 사용자도 프로젝트를 허용할 수 있습니다

Given

- 레지스트리 하나, 프로젝트 하나, 아무 권한도 없음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에 넣음

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="allowing_projects-a-superadmin-naming-a-project-that-does-not-exist-is-refused"></a>

#### [a-superadmin-naming-a-project-that-does-not-exist-is-refused](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

존재하지 않는 프로젝트를 허용 목록에 넣으려 하면 그 프로젝트가 없다는 이유로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - superadmin user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - superadmin user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 존재하지 않는 프로젝트를 허용 목록에 넣음

Then

- 거부됩니다
  - 거부: ProjectNotFound

<a id="allowing_projects-a-superadmin-removing-a-project-that-was-never-allowed-is-refused"></a>

#### [a-superadmin-removing-a-project-that-was-never-allowed-is-refused](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

지정한 프로젝트 중 실제로 허용된 것이 하나도 없으면 제거할 관계가 없다는 이유로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - superadmin user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - superadmin user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에서 뺌

Then

- 거부됩니다
  - 거부: ContainerRegistryGroupsAssociationNotFound

<a id="allowing_projects-a-user-granted-on-the-project-but-not-the-registry-is-refused"></a>

#### [a-user-granted-on-the-project-but-not-the-registry-is-refused](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

프로젝트에만 권한을 받고 컨테이너 레지스트리에는 받지 못한 사용자가 프로젝트를 허용하려 하면, 관계 연산은 지정한 스코프 모두의 권한을 검사하므로 권한 부족으로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 프로젝트에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에 넣음

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="allowing_projects-a-user-granted-on-the-registry-but-not-the-project-is-refused"></a>

#### [a-user-granted-on-the-registry-but-not-the-project-is-refused](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

컨테이너 레지스트리에만 권한을 받고 프로젝트에는 받지 못한 사용자가 프로젝트를 허용하려 하면, 관계 연산은 지정한 스코프 모두의 권한을 검사하므로 권한 부족으로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에 넣음

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="allowing_projects-create-permission-does-not-allow-removing-a-project"></a>

#### [create-permission-does-not-allow-removing-a-project](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

양쪽 스코프에 생성 권한만 받은 사용자가 프로젝트를 제거하면 권한 부족으로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명, 프로젝트는 이미 허용돼 있음
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 project-1 가 허용한 컨테이너 레지스트리 host-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에서 뺌

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="allowing_projects-soft-delete-permission-does-not-allow-adding-a-project"></a>

#### [soft-delete-permission-does-not-allow-adding-a-project](/tests/scenario/bai_scenario/manager/container_registry/test_allowing_projects.py): pass

양쪽 스코프에 삭제 권한만 받은 사용자가 프로젝트를 추가하면 권한 부족으로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 SOFT_DELETE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.apply_allowed_groups: user-1이 허용 목록에 넣음

Then

- 거부됩니다
  - 거부: NotEnoughPermission

### apply_global

<a id="setting_global-a-user-granted-on-both-scopes-takes-a-registry-out-of-public"></a>

#### [a-user-granted-on-both-scopes-takes-a-registry-out-of-public](/tests/scenario/bai_scenario/manager/container_registry/test_setting_global.py): pass

레지스트리와 public 두 범위에 수정 권한을 받은 사용자가 레지스트리의 전역 여부를 거짓으로 바꾸면, 같은 레지스트리가 전역이 아닌 채로 통째로 반환됩니다

Given

- 레지스트리 하나, user 한 명, 레지스트리와 public 두 범위에 수정 권한을 받은
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - 레지스트리, public 범위에 수정 권한을 받은 사용자 준비
    - 역할 registry-keeper-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 registry-keeper-1: container_registry 전체에 UPDATE 허용
    - 일반 사용자 user-1: 역할 registry-keeper-1 보유
    - 역할 public-registry-keeper-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-registry-keeper-1: global 전체에 UPDATE 허용
    - 일반 사용자 user-1: 역할 public-registry-keeper-1 보유

When

- ContainerRegistryAdapter.apply_global: user-1이 host-1의 전역 여부를 바꿉니다

Then

- 미리 저장한 레지스트리 전체가 새 전역 여부로 반환됩니다
  - id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - url = 'https://host-1.scenario.local'
  - registry_name = 'host-1'
  - type = <ContainerRegistryType.DOCKER: 'docker'>
  - project = None
  - username = None
  - password = None
  - ssl_verify = True
  - is_global = False
  - extra = None

<a id="setting_global-the-superadmin-takes-a-registry-out-of-public"></a>

#### [the-superadmin-takes-a-registry-out-of-public](/tests/scenario/bai_scenario/manager/container_registry/test_setting_global.py): pass

superadmin 이 레지스트리의 전역 여부를 거짓으로 바꾸면, 같은 레지스트리가 전역이 아닌 채로 통째로 반환됩니다

Given

- 레지스트리 하나, superadmin 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.apply_global: user-1이 host-1의 전역 여부를 바꿉니다

Then

- 미리 저장한 레지스트리 전체가 새 전역 여부로 반환됩니다
  - id: 미리 저장한 컨테이너 레지스트리의 id 와 같다
  - url = 'https://host-1.scenario.local'
  - registry_name = 'host-1'
  - type = <ContainerRegistryType.DOCKER: 'docker'>
  - project = None
  - username = None
  - password = None
  - ssl_verify = True
  - is_global = False
  - extra = None

<a id="setting_global-a-user-granted-nothing-may-not-change-a-registry-visibility"></a>

#### [a-user-granted-nothing-may-not-change-a-registry-visibility](/tests/scenario/bai_scenario/manager/container_registry/test_setting_global.py): pass

아무 권한도 받지 않은 사용자가 레지스트리의 전역 여부를 바꾸려 하면 권한 부족으로 거부됩니다. 이 호출은 레지스트리와 public 스코프 양쪽의 권한을 함께 봅니다

Given

- 레지스트리 하나, user 한 명
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ContainerRegistryAdapter.apply_global: user-1이 host-1의 전역 여부를 바꿉니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="setting_global-a-user-granted-on-public-but-not-the-registry-may-not-change-a-registry-visibility"></a>

#### [a-user-granted-on-public-but-not-the-registry-may-not-change-a-registry-visibility](/tests/scenario/bai_scenario/manager/container_registry/test_setting_global.py): pass

public 에 수정 권한을 받고 레지스트리에는 받지 않은 사용자가 레지스트리의 전역 여부를 바꾸려 하면 권한 부족으로 거부됩니다. 이 호출은 두 스코프 가운데 하나만 허락해도 통과하지 않습니다

Given

- 레지스트리 하나, user 한 명, public 에 수정 권한을 받고 레지스트리에는 받지 않은
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - public 범위에 수정 권한을 받은 사용자 준비
    - 역할 public-registry-keeper-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-registry-keeper-1: global 전체에 UPDATE 허용
    - 일반 사용자 user-1: 역할 public-registry-keeper-1 보유

When

- ContainerRegistryAdapter.apply_global: user-1이 host-1의 전역 여부를 바꿉니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="setting_global-a-user-granted-on-the-registry-but-not-public-may-not-change-a-registry-visibility"></a>

#### [a-user-granted-on-the-registry-but-not-public-may-not-change-a-registry-visibility](/tests/scenario/bai_scenario/manager/container_registry/test_setting_global.py): pass

레지스트리에 수정 권한을 받고 public 에는 받지 않은 사용자가 레지스트리의 전역 여부를 바꾸려 하면 권한 부족으로 거부됩니다. 이 호출은 두 스코프 가운데 하나만 허락해도 통과하지 않습니다

Given

- 레지스트리 하나, user 한 명, 레지스트리에 수정 권한을 받고 public 에는 받지 않은
  - 도메인 home-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - 레지스트리 범위에 수정 권한을 받은 사용자 준비
    - 역할 registry-keeper-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 registry-keeper-1: container_registry 전체에 UPDATE 허용
    - 일반 사용자 user-1: 역할 registry-keeper-1 보유

When

- ContainerRegistryAdapter.apply_global: user-1이 host-1의 전역 여부를 바꿉니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

### link_project_as_default

<a id="linking_default_project-create-permission-on-both-scopes-links-a-project-as-its-default"></a>

#### [create-permission-on-both-scopes-links-a-project-as-its-default](/tests/scenario/bai_scenario/manager/container_registry/test_linking_default_project.py): pass

컨테이너 레지스트리와 프로젝트 양쪽에 생성 권한을 받은 사용자는 프로젝트와 컨테이너 레지스트리 사이에 association 을 만들며 default 로 지정할 수 있습니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.link_project_as_default: user-1이 프로젝트와 컨테이너 레지스트리 사이에 association 을 만들며 default 로 지정합니다

Then

- 반환값이 없고 예외도 발생하지 않습니다
  - response = None

<a id="linking_default_project-a-project-already-allowed-on-the-registry-cannot-link-it-as-a-default"></a>

#### [a-project-already-allowed-on-the-registry-cannot-link-it-as-a-default](/tests/scenario/bai_scenario/manager/container_registry/test_linking_default_project.py): pass

컨테이너 레지스트리와 association 이 이미 있는 프로젝트에 association 을 만들며 default 로 지정하려 하면 기존 association 은 그대로 남아 default 로 지정할 수 없으므로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명, 프로젝트는 이미 허용돼 있음
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 프로젝트 project-1 가 허용한 컨테이너 레지스트리 host-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.link_project_as_default: user-1이 프로젝트와 컨테이너 레지스트리 사이에 association 을 만들며 default 로 지정합니다

Then

- 거부됩니다
  - 거부: ProjectDefaultContainerRegistryConflict

<a id="linking_default_project-a-project-that-already-has-a-default-registry-cannot-link-another"></a>

#### [a-project-that-already-has-a-default-registry-cannot-link-another](/tests/scenario/bai_scenario/manager/container_registry/test_linking_default_project.py): pass

다른 컨테이너 레지스트리를 이미 default 로 가진 프로젝트에 association 을 만들며 default 로 지정하려 하면 프로젝트당 default 컨테이너 레지스트리는 하나뿐이므로 거부되고, 기존 default 컨테이너 레지스트리는 유지됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리, 프로젝트에 권한 있음인 사용자 한 명, 프로젝트에는 다른 default 레지스트리가 있음
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 컨테이너 레지스트리 other-1: 이미지를 가져오는 곳
  - 프로젝트 project-1 가 default 컨테이너 레지스트리로 허용한 컨테이너 레지스트리 other-1
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유
  - allow-on-project 권한을 받은 사용자 준비
    - 역할 allow-on-project-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-project-1: project 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-project-1 보유

When

- ContainerRegistryAdapter.link_project_as_default: user-1이 프로젝트와 컨테이너 레지스트리 사이에 association 을 만들며 default 로 지정합니다

Then

- 거부됩니다
  - 거부: ProjectDefaultContainerRegistryConflict

<a id="linking_default_project-a-user-granted-on-the-registry-but-not-the-project-cannot-link-a-default"></a>

#### [a-user-granted-on-the-registry-but-not-the-project-cannot-link-a-default](/tests/scenario/bai_scenario/manager/container_registry/test_linking_default_project.py): pass

컨테이너 레지스트리에만 권한을 받고 프로젝트에는 받지 못한 사용자가 association 을 만들며 default 로 지정하려 하면, 관계 연산은 지정한 스코프 모두의 권한을 검사하므로 권한 부족으로 거부됩니다

Given

- 레지스트리 하나, 프로젝트 하나, 레지스트리에 권한 있음인 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 project-1
  - 컨테이너 레지스트리 host-1: 이미지를 가져오는 곳
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - allow-on-registry 권한을 받은 사용자 준비
    - 역할 allow-on-registry-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 allow-on-registry-1: container_registry 전체에 CREATE 허용
    - 일반 사용자 user-1: 역할 allow-on-registry-1 보유

When

- ContainerRegistryAdapter.link_project_as_default: user-1이 프로젝트와 컨테이너 레지스트리 사이에 association 을 만들며 default 로 지정합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

