---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-03
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Database Reads

## Goals

v2 api runs the reads that tolerate a delay on a standby, and users see their own writes in the next read.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Standby connection | Only one pool (`internal/store/postgres/postgres.go`) | Every operation answers with or without a standby configured | BAI-2110 |
| Read location per operation | No read location declaration (`internal/store/postgres`) | An operation without a declaration runs on the primary | BAI-2110 |
| Read after write | No record of the write position (`migrations/0001_initial_schema.sql`) | A list right after a write shows the change | BAI-2110 |
| Permission decision on a standby | No standby read (`internal/store/postgres/rbac`) | A standby that has not replayed the permission LSN is not used | BAI-2110 |
| Standby failure | No standby connection (`internal/store/postgres/postgres.go`) | Ordinary reads answer when the standby stops | BAI-2110 |

## Non-goals

- Wakeup and periodic check of the worker: BEP-1087 covers them.
- State change reads (polling): BEP-1086 covers them.
- Format and expiry of credentials: BEP-1093 covers them.
- Failover setup of the primary, replication settings, backup: the install documents cover them.
- Read after write for the states the worker changes: not covered.
- Load balancing over several standbys: not covered.

## Design

### Read location per operation

![Read location per operation](BEP-1094/targets.svg)

An operation of the store declares its read location, and the default is the primary. The parent and child reads of one request run on the same server.

| Operation | Read location |
|---|---|
| Writes, reads inside a write, authentication, file token issue, app access | Primary |
| Single get, `node`, `nodes` | Primary |
| Every query of the worker, LISTEN | Primary |
| State polling reads | Standby, compares the user LSN and the permission LSN |
| History, audit logs, login history, usage and period statistics, export, dashboard counts | Standby, compares only the permission LSN |
| Public app config, image list of the session creation screen, model store list | Standby |
| Other admin and scope lists | Primary at first, standby after read after write is implemented |

Rejected: sending every read to a standby. The session creation screen drops a folder from the selection when it does not find the folder just created.

### Read after write

![Recording and comparing the write position](BEP-1094/lsn.svg)

The WAL position (LSN) is recorded after a write commits and before the response, and the authentication query reads both LSNs and compares them with the replay position of the standby. When the LSN cannot be recorded, the write request still succeeds and leaves a log.

| LSN | Writes that record it | Row |
|---|---|---|
| User LSN | Every write and login of the requesting user | One per user, in a table apart from `users` |
| Permission LSN | Changes of roles, memberships, shares and ownership transfers. Entity creation is excluded | One in total |

| Item | Rule |
|---|---|
| Recorded value | Changed only when it is larger than the stored value |
| Replay position of the standby | api reads it periodically on each server. An old value leads to a primary read |
| Comparison | Standby only when both LSNs are replayed. A read that compares only the permission LSN uses the standby only when that LSN is replayed. Otherwise the delay and failure handling below applies |
| Reads that compare only the permission LSN | They do not look at the user LSN. A user gets the result of an own write from the response, and the data of these reads may be late for a short time. State polling compares both LSNs. The permission decision runs in the standby transaction, so the permission LSN is always compared |
| Excluded | The use time of a token and a session extension do not record the user LSN |

Rejected: primary reads for 10 seconds after a write. An old value is read when the delay exceeds 10 seconds, and the primary is used even when the delay is short.

### Snapshot of the permission decision

![Authentication and permission decision of one request](BEP-1094/read-routing.svg)

Authentication always runs on the primary, and the permission decision runs on the same server and in the same transaction as the data. A standby read uses a `REPEATABLE READ READ ONLY` transaction, so the decision and the data come from one snapshot.

| Request | Permission decision |
|---|---|
| Write | The same primary transaction as the write |
| Primary read | The same primary transaction as the read |
| Standby read | The same standby transaction as the read |

Rejected: the decision on the primary and the data on a standby. The decision and the data are from different points in time.

### Standby delay and failure

![Handling of standby delay and failure](BEP-1094/failure.svg)

The standby URL is an optional setting, and an install without one runs every operation on the primary. The delay is decided by `pg_stat_replication.replay_lag` on the primary, and the account that reads it needs the `pg_monitor` role. Without the role the standby is not used and a warning is logged.

| Situation | Ordinary read | Period statistics, export |
|---|---|---|
| The compared LSNs are not replayed | Primary | Waits up to the limit (5 seconds), then answers an error |
| The delay exceeds the limit (5 seconds) | Primary | Answers an error |
| The standby cannot be reached | Primary | Answers an error |
| The standby cancels the query | One retry on the primary | Answers an error |
| After a failover of the primary | Drops the replay position and uses the primary until it is read again | Answers an error |

## Impact

- Permission: between the commit of a permission change and its LSN record, reads can use the old permission.
- Permission: when the permission LSN cannot be recorded, reads can use the old permission up to the delay limit.
- Performance: every write request adds one LSN record.
- BEP-1085: store operations gain a read location declaration, and a standby pool is added.

## Implementation Order

1. Standby connection: the optional setting and the delay and failure handling work
2. Read after write: both LSNs are recorded; history, statistics and public lists read from the standby
3. Lists: admin and scope lists read from the standby

## References

- [BEP-1085 DB access](BEP-1085/db-api.md): query methods, transactions
- [BEP-1086 auth frame](BEP-1086/auth.md): permission decision per operation shape
- [BEP-1087 execution](BEP-1087/execution.md): LISTEN of the worker
- [BEP-1093](BEP-1093-v2-credentials.md): login session, token, act-as
