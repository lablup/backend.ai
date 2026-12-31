---
name: store-runtime-object
type: reference
description: "Registration, report and purge of runtime objects and the tables of observations"
scope: internal/store/common/runtimeobject
keywords: [runtimeobject, runtime_objects, runtime_observations]
sources:
  - internal/store/common/runtimeobject
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# store runtimeobject

The records of the external objects of a target. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## An external object is observed per target

| Package | Does | api | worker |
|---|---|---|---|
| `runtimeobject` | Registers an external object of a target, records a report (latest values only when `observed_at` is newer, a history row only when the state changes), reads by target, deletes on purge, deletes by key the object of an operation with no report to keep (the usage computation) once it ends | Records a report, registers the first report of an object | Registers, records a report (the comparison of missed reports), reads, purges, deletes by key |

- `runtime_objects` and `runtime_observations` hold the observations of the external execution environments (BEP-1087). `runtime_observations` refers by the composite foreign key `(runtime_object_id, target_type, target_id)`, so a row points only at a `runtime_objects` row of the same target.
