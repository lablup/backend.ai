# container registry store

container registry server 와 namespace 의 store 를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## server 와 namespace 는 각자의 검사가 있다

- namespace 를 `purging` 으로 두는 테스트는 `desired_state = 'purged'` 도 함께 둡니다. `ck_container_registry_namespaces_purge_request` 가 그것 없는 `purging` 행을 거부합니다.
- scoped search 는 권한을 먼저 확인한 뒤 요청의 namespace 가 모두 있는지 확인합니다(없으면 not found). 거부된 요청은 namespace 가 있는지 드러내지 않습니다.
- soft delete 가 없는 entity(container registry 서버)는 `Lifetime` 없이 `Rows`, `Edit`, `Searchable` 만 구현합니다. 이 entity 의 purge 요청은 `standard` 에 함수가 없어 store 가 아직 제공하지 않습니다.
- `searchtest.CheckOrderIndexes` 는 entity store 의 정렬 field 를 검사한다. container registry 서버의 `url` 정렬은 `container_registries(url, id)` index 가 처리한다.

