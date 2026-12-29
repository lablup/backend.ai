# Project Resource Policy

## Overview

A project resource policy limits the storage and networks of a project.

Every operation runs straight against ops (`repositories/ops/`), so this package has actions and
processors and no `service.py`. `ProjectResourcePolicyProcessors` (`processors.py`) wires each action to an ops operation.

## Limits

| Field | Meaning |
|---|---|
| `max_vfolder_count` | Vfolders the project may own |
| `max_quota_scope_size` | Size limit of the quota scope of the project |
| `max_network_count` | Networks the project may create |

## Operations

A policy is named by its `uuid` column, typed `ProjectResourcePolicyUUID`. `lookup` and `bulk_lookup_names` turn a policy
name into that id.

| Processor | Action | Input |
|---|---|---|
| `global_create` | `CreateProjectResourcePolicyAction` | `creator: ProjectResourcePolicyCreator` |
| `get` | `GetProjectResourcePolicyAction` | policy id |
| `bulk_get_ids` | `BulkGetProjectResourcePoliciesAction` | policy ids |
| `lookup` | `LookupProjectResourcePolicyAction` | policy name |
| `bulk_lookup_names` | `BulkLookupProjectResourcePoliciesAction` | policy names |
| `search` | `SearchProjectResourcePoliciesAction` | scopes and a searcher |
| `global_search` | `GlobalSearchProjectResourcePoliciesAction` | a searcher |
| `update` | `UpdateProjectResourcePolicyAction` | `updater: ProjectResourcePolicyUpdater`, which holds `policy_id` |
| `partial_bulk_update` | `PartialBulkUpdateProjectResourcePoliciesAction` | updaters |
| `purge` | `PurgeProjectResourcePolicyAction` | `policy_id` |
| `partial_bulk_purge` | `PartialBulkPurgeProjectResourcePoliciesAction` | policy ids |

A `partial_bulk_*` operation handles each policy separately and returns the failures with the results.

```python
result = await processors.project_resource_policy.update.run(
    UpdateProjectResourcePolicyAction(
        updater=ProjectResourcePolicyUpdater(
            policy_id=policy_id,
            max_vfolder_count=OptionalState.update(10),
        ),
    )
)
```

## Related documents

- Row and specs: `src/ai/backend/manager/models/resource_policy/` (`ProjectResourcePolicyRow` in `row.py`,
  then `creators.py`, `updaters.py`, `purgers.py`, `queriers.py`, `searchers.py`, `lookups.py`)
- [Services layer](../README.md)
- Tests: `tests/scenario/bai_scenario/manager/resource_policy/`, `tests/component/resource_policy/`
