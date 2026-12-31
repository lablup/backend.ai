# entity extension store

entity extension 활성 상태의 쓰기를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## entity extension 은 superadmin 이 켜고 끈다

- entity extension 의 enable, disable 은 `rbac.SuperadminRequirement` 를 쓰는 `pipeline.Write` 이다: `entity_extension` 은 권한 type 이 아니라 어떤 role 도 비트를 갖지 못한다. 꺼진 것까지 보는 목록은 monitor 도 통과하는 global 동작이다(`internal/domain/entityext/operations.go`).
