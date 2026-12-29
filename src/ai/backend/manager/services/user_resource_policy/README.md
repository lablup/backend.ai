# User Resource Policy

## Overview

A user resource policy limits the storage, custom images and logins of a user.

Every operation runs straight against ops (`repositories/ops/`), so this package has actions and
processors and no `service.py`. `UserResourcePolicyProcessors` (`processors.py`) wires each action to an ops operation.

## Limits

| Field | Meaning |
|---|---|
| `max_vfolder_count` | Vfolders the user may own |
| `max_quota_scope_size` | Size limit of the quota scope of the user |
| `max_session_count_per_model_session` | Sessions in one model service |
| `max_customized_image_count` | Custom images the user may create |
| `max_concurrent_logins` | Concurrent login sessions. No limit when `NULL` |

## Operations

A policy is named by its `uuid` column, typed `UserResourcePolicyUUID`. `lookup` and `bulk_lookup_names` turn a policy
name into that id.

| Processor | Action | Input |
|---|---|---|
| `global_create` | `CreateUserResourcePolicyAction` | `creator: UserResourcePolicyCreator` |
| `get` | `GetUserResourcePolicyAction` | policy id |
| `bulk_get_ids` | `BulkGetUserResourcePoliciesAction` | policy ids |
| `lookup` | `LookupUserResourcePolicyAction` | policy name |
| `bulk_lookup_names` | `BulkLookupUserResourcePoliciesAction` | policy names |
| `search` | `SearchUserResourcePoliciesAction` | scopes and a searcher |
| `global_search` | `GlobalSearchUserResourcePoliciesAction` | a searcher |
| `update` | `UpdateUserResourcePolicyAction` | `updater: UserResourcePolicyUpdater`, which holds `policy_id` |
| `partial_bulk_update` | `PartialBulkUpdateUserResourcePoliciesAction` | updaters |
| `purge` | `PurgeUserResourcePolicyAction` | `policy_id` |
| `partial_bulk_purge` | `PartialBulkPurgeUserResourcePoliciesAction` | policy ids |

A `partial_bulk_*` operation handles each policy separately and returns the failures with the results.

```python
result = await processors.user_resource_policy.update.run(
    UpdateUserResourcePolicyAction(
        updater=UserResourcePolicyUpdater(
            policy_id=policy_id,
            max_vfolder_count=OptionalState.update(10),
        ),
    )
)
```

## Related documents

- Row and specs: `src/ai/backend/manager/models/resource_policy/` (`UserResourcePolicyRow` in `row.py`,
  then `creators.py`, `updaters.py`, `purgers.py`, `queriers.py`, `searchers.py`, `lookups.py`)
- [Services layer](../README.md)
- Tests: `tests/scenario/bai_scenario/manager/resource_policy/`, `tests/component/resource_policy/`
