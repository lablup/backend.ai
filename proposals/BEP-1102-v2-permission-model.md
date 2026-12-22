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

The v2 permission types represent a scope administrator as `scope_admin`, fields have no permission type and are decided by the permission of their parent entity, and ADMIN is removed from the system roles.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| `scope_admin` permission type | Does not exist yet (`internal/domain/permission/matrix.go`) | A role from the `domain_admin` or `project_admin` preset holds it | BAI-2521 |
| Administrator decision rule | Does not exist yet (`internal/KNOWLEDGE.md`) | Decided by `scope_admin` of a role granted directly in the scope | BAI-2521 |
| Entity-only list and fields with an owner | Does not exist yet (`entityTypes()`, `PermissionTypes()`) | The `entityTypes` response holds entity types only, and a field with an owner has no type | BAI-2521 |
| Decision of dangling fields | Does not exist yet (`internal/domain/permission/matrix.go`) | Absent from the permission type list and read with READ on the parent entity (node logs: superadmin, monitor) | (no issue yet) |
| System roles without ADMIN | Does not exist yet (`internal/store/api/login/authenticate.go`) | `users.role` has no `admin` and the API marks it deprecated | BAI-2521 |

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

The entity list (`entityTypes`) holds only the entity types declared in the entity package, and fields have no permission type. A field with an owner is decided by the owner's bit, and a dangling field by READ on the parent entity, except node logs, which mix other projects' content and are decided by superadmin and monitor. The permission type list is the entity types (without `storage_backend_type`) and `scope_admin`, and a dangling field follows the same rule even when it lives outside the DB (metric store, log store).

| Kind | Class | Permission type | Decision |
|---|---|---|---|
| `error_log`, `entity_label`, `kernel_group`, `metric_chart` | Field with an owner (reporting user, labeled entity, session, creating user) | None | Owner's bit |
| `audit_log`, `transition_history` | Dangling field (the recorded entity) | None | READ on the entity type of a candidate owner |
| `session_metric`, `session_log` | Dangling field (session, BEP-1097, BEP-1103) | None | session READ. superadmin, monitor in agent, resource group and global scopes |
| `agent_metric` | Dangling field (agent, BEP-1097) | None | agent READ |
| `agent_log` | Dangling field (agent, BEP-1103) | None | superadmin, monitor (as a global operation) |
| `entity_extension`, `metric_preset`, `metric_preset_category`, `data_source` | Neither field nor entity (global operation, BEP-1097) | None | Managed by superadmin. List READ: monitor too for `entity_extension`, authenticated users for the others |
| `scope_admin` | Permission-only type (neither entity nor field) | UPDATE | The administrator mark |

### The permission API output

![Permission type list and responses](BEP-1102/outputs.svg)

The permission type list changes the responses below and keeps the response schemas. A removed (type, bit) is invalid input in a permission add and replace request, and a migration deletes the `permissions` and permission preset rows of that pair. The whole-table read of a field passes only for superadmin and monitor (READ), since no role can hold a bit on it.

| Response (GraphQL, REST) | Change |
|---|---|
| `entityTypes`, `GET /v2/entity-types` | Remove `audit_log`, `entity_label`, `error_log`, `kernel_group`, `metric_preset` and `metric_preset_category` |
| `rbacEntityOperationCombinations`, `GET /v2/permissions/entity-operation-combinations` | Add `scope_admin` UPDATE. Remove the pairs of `error_log`, `entity_label`, `entity_extension`, `audit_log`, `transition_history`, `session_metric`, `agent_metric`, `metric_preset` and `metric_preset_category` |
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

- `internal/KNOWLEDGE.md`: revise the statements on permission types and READ of dangling fields in en and ko together
- API users: items are removed from the permission responses, `scope_admin` is added, and `UserRole.ADMIN` is deprecated
- Existing data: an admin user gets user and the `domain_admin` role, and the permission rows of removed pairs are deleted
- Permission: default roles are unchanged. A role with only metric, audit log or history READ loses those reads
- WebUI: dangling fields leave the permission type list of the role views
- BEP-1101: revise its "role cap" item in the same implementation PR

## Implementation Order

1. Permission type cleanup: entity list, field classes, response changes and removed permission rows resolve goal 3
2. `scope_admin`: the permission type, the seed preset yaml and the added rows of existing presets resolve goals 1 and 2
3. ADMIN deprecation: migration, system role decision, API mark and login method cleanup resolve goal 5
4. Dangling fields: type and seed cleanup, preset permission row deletion and parent READ resolve goal 4

## References

- BEP-1012 RBAC
- BEP-1048 RBAC entity relationship model
- BEP-1085 v2 Go code (row classes: entity, field, dangling field)
- BEP-1095 v2 Transition History
- BEP-1097 v2 Metrics
- BEP-1101 v2 Login Methods
- BEP-1103 v2 Logs
