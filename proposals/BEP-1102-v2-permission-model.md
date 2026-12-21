---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-21
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Permission Model

## Goals

The v2 permission types represent a scope administrator as `scope_admin`, separate entities from fields, and drop ADMIN from the system roles.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| `scope_admin` permission type | Does not exist yet (`internal/domain/permission/matrix.go`) | A role from the `domain_admin` or `project_admin` preset holds it | BAI-2511 |
| Administrator decision rule | Does not exist yet (`internal/KNOWLEDGE.md`) | Decided by `scope_admin` of a role granted directly in the scope | BAI-2511 |
| Entity-only list | Does not exist yet (`entityTypes()`) | The `entityTypes` response holds entity types only | BAI-2511 |
| Permission types of fields | Does not exist yet (`PermissionTypes()`) | A field with an owner has no type, a dangling field has READ only | BAI-2511 |
| System roles without ADMIN | Does not exist yet (`internal/store/api/login/authenticate.go`) | `users.role` has no `admin` and the API marks it deprecated | BAI-2511 |

## Non-goals

- Decision code of the WebUI: handled in the WebUI work.
- Automatic `scope_admin` grant to existing hand-made roles: not done.
- The `app_config`, `global` and `service_catalog` permission types: still not provided.
- `UserRole.ADMIN` of main (Python): main takes bug fixes only.
- The monitor role: unchanged.

## Design

### The scope_admin permission type

![Deciding an administrator by scope_admin](BEP-1102/scope-admin.svg)

`scope_admin` is the permission type that marks a role as the administrator of a scope, and a project admin or a domain admin is decided only by `scope_admin` of a role granted directly in that scope. No gate decides a pass by `scope_admin`. The role name and the preset name are not used in the decision.

| Item | Rule |
|---|---|
| Bit | UPDATE only |
| Scope type | Roles of domain and project only. Adding it to a role of a user or global scope is invalid input |
| Combinations | `scopeEntityCombinations` and `permissionMatrix` list domain and project only |
| Grant | The `domain_admin` and `project_admin` presets. Existing seed presets get it in one migration that finds them by name, in the preset rows and in the `permissions` rows of the existing roles made from them (a role holds a copy of the permission rows). A hand-made role gets it from a user with UPDATE on that role |
| Decision | Holding it on a domain scope role is a domain admin, on a project scope role a project admin |
| `myHeldPermissions` | For `scope_admin`, returns only the bits of roles granted directly in that scope. The full pass of superadmin and monitor and roles of a higher scope are excluded |
| Role search | The `permissions` filter (`entityType`) and the scope type of the role find the administrator roles |

### Field kinds and permission types

![Entity, field and permission type](BEP-1102/fields.svg)

The entity list (`entityTypes`) holds only the entity types declared in the entity package. A field with an owner has no permission type and is decided by the owner's bit, and a dangling field has READ only. The entity package declares a dangling field apart from an entity type, and the permission type list is the entity types (without `storage_backend_type`), the dangling fields and the permission-only types of the table, which a test matches to these declarations.

| Kind | Class | Permission type | Decision |
|---|---|---|---|
| `error_log` | Field with an owner (the reporting user) | None | Owner's bit |
| `entity_label` | Field with an owner (the labeled entity) | None | Owner's bit |
| `kernel_group` | Field with an owner (the session) | None | Owner's bit |
| `audit_log` | Dangling field | READ | Bit of a candidate owner, or global READ |
| `transition_history` | Dangling field | READ | Bit of a candidate owner, or global READ |
| `entity_extension` | Neither field nor entity (global operation) | None | superadmin (monitor too for the list READ) |
| `session_metric`, `agent_metric`, `scope_admin` | Permission-only types (neither entity nor field) | READ (`scope_admin`: UPDATE) | Metric reads, the administrator mark |

### The permission API output

![Permission type list and responses](BEP-1102/outputs.svg)

The permission type list changes the responses below and keeps the response schemas. A removed (type, bit) is invalid input in a permission add and replace request, and a migration deletes the `permissions` and permission preset rows of that pair. The whole-table read of a field with an owner passes only for superadmin and monitor (READ), since no role can hold a bit on it.

| Response (GraphQL, REST) | Change |
|---|---|
| `entityTypes`, `GET /v2/entity-types` | Remove `audit_log`, `entity_label`, `error_log` and `kernel_group` |
| `rbacEntityOperationCombinations`, `GET /v2/permissions/entity-operation-combinations` | Add `scope_admin` UPDATE. Remove the pairs of `error_log`, `entity_label` and `entity_extension`. `audit_log` and `transition_history` keep READ only |
| `rbacScopeEntityCombinations`, `permissionMatrix` | Add `scope_admin` to domain and project. Remove the same pairs |

### Deprecating the ADMIN role

![Conversion of an admin user and the API mark](BEP-1102/admin-role.svg)

The system roles that remain are superadmin, monitor and user. An admin user becomes a user and is granted the `domain_admin` role of its domain. The API keeps the value and marks it deprecated, and the output never holds admin.

| Target | Change |
|---|---|
| `users.role` | A migration changes `admin` to `user` and removes `admin` from the constraint. The `domain_admin` grant runs after the `scope_admin` addition. The role granted is the `domain_admin` role made from the preset of the domain |
| System role decision | `admin` is an unknown value and an error |
| API enum | GraphQL `UserRole.ADMIN` is `@deprecated`, and the REST `UserRole` marks `admin` in its description. Create and update with it are invalid input, and a filter accepts it and returns an empty result |
| Login method instance | Remove `role_cap` and `create_role`. A user it creates or links is a `user`. The feature is unreleased (`changes/unreleased`), so this is not breaking |

## Impact

- `internal/KNOWLEDGE.md`: revise the "no `scope_admin` permission type" statement in en and ko together
- API users: items are removed from the permission responses, `scope_admin` is added, and `UserRole.ADMIN` is deprecated
- Existing data: an admin user gets user and the `domain_admin` role, and the permission rows of removed pairs are deleted
- BEP-1101: revise its "role cap" item in the same implementation PR

## Implementation Order

1. Permission type cleanup: entity list, field classes, response changes and removed permission rows resolve goals 3 and 4
2. `scope_admin`: the permission type, the seed preset yaml and the added rows of existing presets resolve goals 1 and 2
3. ADMIN deprecation: migration, system role decision, API mark and login method cleanup resolve goal 5

## References

- BEP-1012 RBAC
- BEP-1048 RBAC entity relationship model
- BEP-1085 v2 Go code (row classes: entity, field, dangling field)
- BEP-1095 v2 Transition History
- BEP-1101 v2 Login Methods
