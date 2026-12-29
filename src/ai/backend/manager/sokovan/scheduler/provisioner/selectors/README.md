# Selectors

← [Back to Provisioner](../README.md) | [Scheduler](../../README.md)

## Overview

`AgentSelector` (`selector.py`) picks an agent for each kernel of a session. `create_agent_selector()` in
`pool.py` builds the one instance that every resource group uses.

## Selection steps

| Step | Classes | Effect |
|---|---|---|
| Exclusion filters (`filters/exclusion/`) | `ArchitectureTrackerFilter`, `DesignatedStrictTrackerFilter`, `SessionGroupStrictTrackerFilter` | Drop the agents that cannot run the kernel even if resources are released |
| Stateful filters (`filters/stateful/`) | `ResourceTrackerFilter`, `ContainerLimitTrackerFilter` | Drop the agents without enough free resources or free container count |
| Orders (`orders/`) | `DesignatedPreferredOrder`, `SessionGroupOrder`, `FailedSessionOrder` | Keep the most preferred of the remaining agents, in this order |
| Strategy | One of the strategies below | Pick one agent |

When the stateful filters drop every agent, `VictimSelector` (`victims/`) looks for lower-priority sessions to
preempt.

`AgentStateTracker` (`tracker.py`) holds the state of an agent during a scheduling cycle. The selector adds a
session to the trackers only when every kernel of the session has an agent.

## Strategies

| `agent_selection_strategy` | Class | Preferred agent |
|---|---|---|
| `concentrated` | `ConcentratedAgentSelector` | The one with the least remaining resources |
| `dispersed` | `DispersedAgentSelector` | The one with the most remaining resources |
| `roundrobin` | `RoundRobinAgentSelector` | The next one in the order of agent ids |
| `legacy` | `LegacyAgentSelector` | The one with the most remaining resources |

- `dispersed` is the default of a resource group.
- `concentrated`, `dispersed` and `legacy` first prefer the agent with fewer resource types that the session does
  not request, so a CPU session does not take a GPU agent when another agent is available. They compare the
  remaining resources in the order of `agent_selection_resource_priority`.

## Exceptions

Every exception inherits `AgentSelectionError` (`exceptions.py`).

| Exception | Raised when |
|---|---|
| `NoAgentsInResourceGroupError` | The resource group has no agent |
| `NoCompatibleAgentError` | The exclusion filters dropped every agent |
| `NoAvailableAgentError` | The stateful filters dropped every agent |
| `BatchAgentSelectionFailedError` | Some kernels of the session have no agent |

## Interface

```python
class AbstractAgentSelector(ABC):
    @abstractmethod
    def name(self) -> str: ...

    @abstractmethod
    def success_message(self) -> str: ...

    @abstractmethod
    def select_tracker_by_strategy(
        self,
        trackers: Sequence[AgentStateTracker],
        resource_req: ResourceRequirements,
    ) -> AgentStateTracker: ...
```

`trackers` holds only the agents that passed the filters and the orders, and is never empty.

## Adding a strategy

1. Inherit `AbstractAgentSelector`.
2. Add a value to `AgentSelectionStrategy` (`src/ai/backend/common/types.py`).
3. Register the class in `create_agent_selector()`.

## Related documents

- [Provisioner](../README.md)
- [Scheduler](../../README.md)
