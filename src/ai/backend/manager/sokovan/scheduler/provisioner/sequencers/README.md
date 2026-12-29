# Sequencers

← [Back to Provisioner](../README.md) | [Scheduler](../../README.md)

## Overview

A sequencer decides the order in which the pending sessions of a resource group are attempted.
`SchedulingSequencer` puts the sessions with the higher `priority` first. The sequencer that the resource
group sets in `scheduler` orders the sessions of the same priority.

## Implementations

| `scheduler` | Class | Order |
|---|---|---|
| `fifo` | `FIFOSequencer` | The session created first comes first |
| `lifo` | `LIFOSequencer` | The session created last comes first |
| `drf` | `DRFSequencer` | The sessions of the user with the smaller dominant share first |
| `fair-share` | `FairShareSequencer` | The higher fair share factor first, comparing the domain, then the project, then the user |

- `DRFSequencer` is used for a `scheduler` value that is not in the table.
- The dominant share of a user is the largest ratio, over the resource slots, of what the user occupies to the
  total capacity of the resource group.
- A user without a fair share factor comes last.

## Interface

```python
class WorkloadSequencer(ABC):
    @property
    @abstractmethod
    def name(self) -> str: ...

    @abstractmethod
    def success_message(self) -> str: ...

    @abstractmethod
    async def sequence(
        self,
        resource_group_id: ResourceGroupID,
        system_snapshot: SystemSnapshot,
        workloads: Sequence[SessionWorkload],
    ) -> Sequence[SessionWorkload]: ...
```

`name` and `success_message()` are recorded in the scheduling history.

## Adding a sequencer

1. Inherit `WorkloadSequencer`.
2. Register it in `SessionProvisioner._make_sequencer_pool()` ([`provisioner.py`](../provisioner.py)).
3. Add its name to `SchedulerTypeDTO`, so that a resource group can select it.

## Related documents

- [Provisioner](../README.md)
- [Scheduler](../../README.md)
