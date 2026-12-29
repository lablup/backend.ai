# Validators

← [Back to Provisioner](../README.md) | [Scheduler](../../README.md)

## Overview

A validator checks whether a pending session may start. `SchedulingValidator` runs every rule on the session.
When a rule fails, the session stays pending and the failure is reported as the reason.

## Rules

`create_default_scheduler_components()` in [`factory.py`](../../factory.py) registers the rules.

| Rule | Checks | Exception |
|---|---|---|
| `DependenciesValidator` | Every session this session depends on is `TERMINATED` with the result `SUCCESS` | `DependenciesNotSatisfied` |
| `ReservedBatchSessionValidator` | A batch session has reached its requested start time | `ReservedBatchSessionNotReady` |
| `ResourcePolicyValidator` | The resource slots of the user, the project and the domain, and the concurrent session count of the user | `UserResourceQuotaExceeded`, `ProjectResourceQuotaExceeded`, `DomainResourceQuotaExceeded`, `ConcurrencyLimitExceeded` |

- A scope without a limit is not checked.
- `ConcurrencyLimitExceeded` covers SFTP sessions and the other sessions separately.
- When several checks fail, `MultipleValidationErrors` holds all of them.
- Every exception inherits `SchedulingValidationError` ([`exceptions.py`](./exceptions.py)).

## Interface

```python
class ValidatorRule(ABC):
    @abstractmethod
    def name(self) -> str: ...

    @abstractmethod
    def success_message(self) -> str: ...

    @abstractmethod
    def validate(self, snapshot: SystemSnapshot, workload: SessionWorkload) -> None:
        """Raises SchedulingValidationError when the workload may not start."""
```

`name()` and `success_message()` are recorded in the scheduling history.

## Adding a rule

1. Inherit `ValidatorRule` and raise a subclass of `SchedulingValidationError` that implements `summary()`.
2. Add the rule to the list in `create_default_scheduler_components()`.

## Related documents

- [Provisioner](../README.md)
- [Scheduler](../../README.md)
