---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-15
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Resource Policies and Profiles

## Goals

Users, projects and domains take the same kinds of policies and profiles, with different values for each resource group and storage group.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Common resource policy | Keypair, user and project policies are separate and a domain has none (`migrations/0001_initial_schema.sql`) | One policy is set on all three subjects | (issue pending) |
| Policy per group | A limit cannot differ per resource group (`keypair_resource_policies` of the same file) | The limit of one user differs per group | (issue pending) |
| Session defaults | Only the resource group has defaults (`scaling_groups` of the same file) | The defaults of the project, user and domain apply in order | (issue pending) |
| Shared scheduling settings | The settings are values of the resource group (`scheduler_opts` of the same file) | Several groups use one profile | (issue pending) |
| vfolder policy | The permitted operations are JSON keyed by host name (`allowed_vfolder_hosts` of the same file) | The limits and permitted operations are set per storage group | (issue pending) |

## Non-goals

- The list of fields and columns of each entity: the API definitions and migrations have it.
- Permission to use a resource group: a relation decides it, as it does now.
- The fair share formula: BEP-1026 applies.
- How the v2 Storage Proxy enforces a quota
- User login and API keys: BEP-1093 covers them.

## Design

### Policies and profiles

![Policies and profiles](BEP-1098/kinds.svg)

A policy is a limit or a permitted range that cannot be exceeded, and a profile is the values applied at creation. All five kinds are entities without an owner, and only a superadmin changes them or sets them on a subject or group. Null is the only way to write that a limit does not exist.

| Entity | Content | Set on |
|---|---|---|
| `ResourcePolicy` | Resource limits, concurrent sessions, tier, sudo permission, uid range | user, project, domain |
| `StoragePolicy` | vfolder count, capacity, permitted operations | user, project, domain |
| `SessionProfile` | Run-as account, and defaults of the image, resources, environment variables and mounts | user, project, domain, resource group |
| `StorageProfile` | Default volume, default mount permission | user, project, domain |
| `SchedulingProfile` | Scheduler, agent selection, preemption, fair share and deployment defaults | resource group |

Rejected: three entities for the scheduler, preemption and fair share. Preemption follows the order of the scheduler and fair share is an input of the scheduler, so combinations that do not match would have to be rejected separately.

Rejected: also keeping the idle time and session lifetime in the resource policy. BEP-1054 reads both values from the idle checker only.

Rejected: keeping the resource policy on the keypair. Limits are counted per user, so a different policy per key has no use.

### Assignments per group

![Direct and per-group assignments](BEP-1098/assignments.svg)

A subject refers directly to one of each policy and profile, and gets a per-group assignment only where a group needs different values. There is one assignment per pair of subject and group. An assignment does not give permission to use the group.

| Assignment | Values |
|---|---|
| Subject and resource group | resource policy, session profile |
| Subject and storage group | storage policy, storage profile |
| resource group | session profile, scheduling profile |
| storage group and volume | A volume belongs to exactly one storage group |

Rejected: a policy column on the relation that permits the use. A row of that relation is itself the permission, so a row added to restrict a subject would widen its permission.

### Applying the limits

![Range of the limit check](BEP-1098/limits.svg)

A directly assigned policy applies to the usage summed over all groups, and a per-group policy to the usage in that group. A session must pass the policies of the user, project and domain. The vfolder count and capacity are checked against the policies of the owning project and domain, and a personal project uses the policy of its user.

| Value | When several policies apply |
|---|---|
| Resource limits, concurrent sessions | All must pass. A session over a limit waits in `pending` |
| vfolder count, capacity | All must pass. Rejected over a limit |
| Value of one session (tier, container count) | The smallest value. Creation is rejected over it |
| sudo permission | Rejected when any of them forbids it |
| uid range | Must be in every range |
| Permitted operations of a vfolder | The union of the direct and per-group assignments of the requesting user, project and domain. Rejected when none has it |
| Subject without a policy, slot not in a policy | A subject without a policy is not checked. A slot not in a policy is 0 or has no limit, by a setting of that policy |

### Order in which a value is decided

![Order in which a session value is decided](BEP-1098/resolve.svg)

The values are decided and stored when a session is created, and a later change of a profile does not change a running session. For each subject the per-group profile is read first, then the directly assigned profile. Creation is rejected when a decided value breaks the policy on the tier, container count, sudo or uid.

| Value | Order |
|---|---|
| Session defaults such as the image, resources and mounts | request, project, user, domain, resource group |
| uid, primary gid | project, the user's own value, user, domain, resource group, default of the agent |
| Supplementary gids | The values of the project, user, domain and resource group together |
| sudo | The first one set among the project, user, domain and resource group |
| Default volume | project (the user for a personal project), domain, server settings. Directly assigned profiles only |
| Default mount permission | project (the user for a personal project) then domain, each by its per-storage-group profile, then its directly assigned profile |

Rejected: merging the resource and mount lists of several profiles. Removing one value would need a change in every profile, so the first list that is not empty is used.

## Impact

- API: the three existing policies become `ResourcePolicy` and `StoragePolicy`.
- Keypair: the resource policy of the default keypair moves to the user.
- Resource group: the scheduling settings and session defaults move to profiles.
- Migration: each combination of policies in use becomes a new policy that keeps the current limits.
- Migration: 0, negative and infinite values that mean no limit become null.
- Migration: the idle time and session lifetime move to idle checkers set on the user.
- Migration: each volume gets one storage group that keeps the current permitted operations.

## Implementation Order

1. Policies and profiles: the API of the five entities and the storage group, and the migration of the values
2. Assignments: direct and per-group assignments of the user, project and domain
3. Sessions: the limit check and the order in which a value is decided
4. vfolders: vfolder limits, permitted operations and the default volume

## References

- [BEP-1026](BEP-1026-fair-share-scheduler.md): fair share calculation
- [BEP-1015](BEP-1015-keypair-user-project-resource-policy-reorg.md): superseded
- [BEP-1054](BEP-1054-reconciler-based-idle-checker.md): idle time and session lifetime
- [BEP-1055](BEP-1055-preemption-scheduler-mechanics.md): session priority and preemption
- [BEP-1077](BEP-1077-project-scoped-ownership.md): project ownership of vfolders
- [BEP-1093](BEP-1093-v2-credentials.md): user credentials
- [BEP-1096](BEP-1096-v2-pluggable-implementations.md): registration of scheduler implementations
