# Provisioner

← [Back to Scheduler](../README.md)

## Overview

The provisioner decides which pending sessions of a resource group start, and on which agents.
`SessionProvisioner.schedule_resource_group()` (`provisioner.py`) runs the steps below on the scheduling data
that the handler read from the database.

## Architecture

```
Pending sessions of a resource group
                │
                ▼
┌──────────────────────────────────────────────┐
│ Sequencing (sequencers/)                     │
│ Orders the sessions                          │
└──────────────────────────────────────────────┘
                │ for each session, in that order
                ▼
┌──────────────────────────────────────────────┐
│ Validation (validators/)                     │
│ Checks dependencies, start time and quotas   │
└──────────────────────────────────────────────┘
                │
                ▼
┌──────────────────────────────────────────────┐
│ Agent selection (selectors/)                 │
│ Picks an agent for each kernel               │
└──────────────────────────────────────────────┘
                │ after the last session
                ▼
┌──────────────────────────────────────────────┐
│ Allocation (SchedulerRepository)             │
│ allocate_sessions(), reserve_sessions()      │
└──────────────────────────────────────────────┘
```

- After each session the provisioner adds its resources to the in-memory snapshot, so the next session is
  checked against the updated usage.
- `allocate_sessions()` writes the sessions that can start now. `reserve_sessions()` writes the sessions that
  wait for lower-priority sessions to be preempted.

| Failure | Effect on the sessions behind it |
|---|---|
| No agent has room for the session now (`NoAvailableAgentError`, `BatchAgentSelectionFailedError`) | They are not attempted in this cycle, so they cannot take the resources the failed session waits for |
| Any other failure, such as an exceeded quota | None. The next session is attempted |

## Directory Structure

```
provisioner/
├── provisioner.py   # SessionProvisioner
├── validators/      # Validation rules
├── sequencers/      # Scheduling order
└── selectors/       # Agent selection
```

## Configuration

A resource group sets the sequencer in `scheduler` and the agent selection strategy in
`scheduler_opts.agent_selection_strategy`. The validation rules are the same for every resource group.

| Setting | Values | Classes |
|---|---|---|
| `scheduler` | `fifo`, `lifo`, `drf`, `fair-share` | [sequencers](./sequencers/README.md) |
| `scheduler_opts.agent_selection_strategy` | `concentrated`, `dispersed`, `roundrobin`, `legacy` | [selectors](./selectors/README.md) |

## Related documents

- [Scheduler](../README.md)
- [Validators](./validators/README.md)
- [Sequencers](./sequencers/README.md)
- [Selectors](./selectors/README.md)
