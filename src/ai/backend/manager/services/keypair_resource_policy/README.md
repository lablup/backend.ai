# Keypair Resource Policy

## Overview

A keypair resource policy limits the sessions that run with a keypair.

Every operation runs straight against ops (`repositories/ops/`), so this package has actions and
processors and no `service.py`. `KeypairResourcePolicyProcessors` (`processors.py`) wires each action to an ops operation.

## Limits

| Field | Meaning |
|---|---|
| `total_resource_slots` | Resource slots that all running sessions may use together |
| `default_for_unspecified` | How a slot missing from `total_resource_slots` is treated: `LIMITED` or `UNLIMITED` |
| `max_concurrent_sessions` | Concurrent sessions |
| `max_concurrent_sftp_sessions` | Concurrent SFTP sessions |
| `max_containers_per_session` | Containers in one session |
| `max_session_lifetime` | Session lifetime |
| `idle_timeout` | Idle time before a session is terminated |
| `max_pending_session_count` | Pending sessions. No limit when `NULL` |
| `max_pending_session_resource_slots` | Resource slots that all pending sessions may request together. No limit when `NULL` |
| `max_priority` | Highest scheduling priority a session may declare. No limit when `NULL` |
| `allowed_vfolder_hosts` | Vfolder hosts and the permissions on each |

## Operations

A policy is named by its `uuid` column, typed `KeyPairResourcePolicyUUID`. `lookup` and `bulk_lookup_names` turn a policy
name into that id.

| Processor | Action | Input |
|---|---|---|
| `global_create` | `CreateKeyPairResourcePolicyAction` | `creator: KeyPairResourcePolicyCreator` |
| `get` | `GetKeyPairResourcePolicyAction` | policy id |
| `bulk_get_ids` | `BulkGetKeypairResourcePoliciesAction` | policy ids |
| `lookup` | `LookupKeypairResourcePolicyAction` | policy name |
| `bulk_lookup_names` | `BulkLookupKeypairResourcePoliciesAction` | policy names |
| `search` | `SearchKeypairResourcePoliciesAction` | scopes and a searcher |
| `global_search` | `GlobalSearchKeypairResourcePoliciesAction` | a searcher |
| `update` | `UpdateKeyPairResourcePolicyAction` | `updater: KeyPairResourcePolicyUpdater`, which holds `policy_id` |
| `partial_bulk_update` | `PartialBulkUpdateKeypairResourcePoliciesAction` | updaters |
| `purge` | `PurgeKeyPairResourcePolicyAction` | `policy_id` |
| `partial_bulk_purge` | `PartialBulkPurgeKeypairResourcePoliciesAction` | policy ids |

A `partial_bulk_*` operation handles each policy separately and returns the failures with the results.

```python
result = await processors.keypair_resource_policy.update.run(
    UpdateKeyPairResourcePolicyAction(
        updater=KeyPairResourcePolicyUpdater(
            policy_id=policy_id,
            max_concurrent_sessions=OptionalState.update(10),
        ),
    )
)
```

## Related documents

- Row and specs: `src/ai/backend/manager/models/resource_policy/` (`KeyPairResourcePolicyRow` in `row.py`,
  then `creators.py`, `updaters.py`, `purgers.py`, `queriers.py`, `searchers.py`, `lookups.py`)
- [Services layer](../README.md)
- Tests: `tests/scenario/bai_scenario/manager/resource_policy/`, `tests/component/resource_policy/`
