---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2027-01-02
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Runtime Interface and Deployment Execution

## Goals

The state machine handles Kubernetes and bare-metal through one interface, and a replica group of a deployment runs as a Kubernetes Deployment.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Execution environment interface | No interface for the execution of deployments (`internal/worker/environment`) | The Kubernetes implementation and one imitating bare-metal pass the same contract test | BAI-4026 |
| Deployments run as a Deployment | A session is created per replica (`internal/store/worker/deployment`) | With the worker stopped, a deleted replica Pod is created again and takes requests | (issue TBD) |
| Resource accounting of deployments | Only the kernels of sessions are counted (`internal/store/worker/session`) | The GPU of a replica counts against the free resources of the node and the usage limits | (issue TBD) |

## Non-goals

- Automatic adjustment of the replica count and idle decision: covered in a separate BEP.
- The bare-metal implementation: only the interface and the contract test are covered (follow-up of BEP-1089).
- Collection paths of metrics and logs: covered by BEP-1097 and BEP-1103.
- Setting values of the deployment strategies: BEP-1006 and BEP-1049 apply.
- Running apps and commands inside a replica: not covered.

## Design

### Execution environment interface

![Interface between the state machine and the execution environment](BEP-1110/runtime.svg)

The state machine calls only the interfaces below and does not branch on the kind of the execution environment. The types of the interfaces hold no Kubernetes concept such as Pod, Service or PodGroup.

| Interface | Request of the state machine | Kubernetes | bare-metal |
|---|---|---|---|
| `KernelRuntime` | Prepare, create, terminate and observe the kernels of a session, and run apps. No replicas | Pod, Job | Containers of the node agent |
| `ReplicaGroupRuntime` | `Apply` (content), `Scale` (count), `Delete`, `Observe` | Deployment, LeaderWorkerSet | Created through the node agent from the slot list |
| `NetworkRuntime` | Create, repair, delete and observe a network | headless Service | Network between nodes |
| `AddressRuntime` | Apply, delete and observe a connection point (session, replica group) and its address | HTTPRoute, Service | Site Envoy |
| `GatewayAuthRuntime` | Authentication settings of app addresses | Envoy Gateway policy | Site Envoy |
| `ImageRuntime` | Cleanup of the images pulled on a node | Not supported | node agent |
| Common part of an environment | `Capabilities`, node reports and marks, sync state, change notification | informer | Reports of the node agent |

| Contract | Rule. One contract test checks every implementation |
|---|---|
| Apply | `Apply` passes the revision and the allowed surplus and shortage, and does not change the replica count. Repeating gives the same result, and deleting a missing target succeeds |
| Count | `Scale` passes only one of a fixed count, or a range and rules left to the environment |
| Observation | An absent target and a not yet known one are distinct. No transition while unknown |
| Failure | An error to retry and a rejection to give up on are distinct. A rejection has a reason |
| Recovery | Restarting a replica on the same node is the implementation's work. A kernel is not recovered and is reported as terminated |
| Node choice | On Kubernetes the implementation chooses and recovers on other nodes too. On bare-metal the worker sets a slot per replica, passes it with `Scale`, and sets a new slot on another node when a node is lost |
| Unsupported feature | Rejected, not ignored. The worker records `Capabilities` in the DB and the api rejects first with that value |

The kernel of a session and the revision of a deployment share only the type of the container content (`ContainerSpec`), and a library of an environment is imported only in the package of that implementation.

Rejected: handling the execution of deployments with `KernelRuntime`. The recovery, rolling and autoscaling of Kubernetes cannot be used.

### Deployment execution

![Kubernetes objects that run a deployment](BEP-1110/group.svg)

On Kubernetes, one replica group is one Deployment and one Service, and a replica is a Pod the Deployment created, not a session. This section replaces the parts of BEP-1087 and BEP-1099 that treat a replica as a session. In the Workloads figure of the [architecture guide](../docs/architecture/KNOWLEDGE.md), the session reference of a replica goes away.

| Item | Rule |
|---|---|
| replica row | The worker records it when it first observes the Pod and identifies it by the Pod UID. No session row or kernel row is made |
| Revision | The revision id is recorded in the Pod template. Earlier revisions of the same group are told apart by ReplicaSet |
| rolling | RollingUpdate of one Deployment. The ratios are passed as counts rounded up and down, as now. On bare-metal the worker changes the slot list step by step |
| blue-green, canary | Two replica groups. Switched by the ratio of the HTTPRoute (BEP-1092) |
| Deployment failure | The worker decides the timeout. rolling applies the template of the earlier revision again, and the others revert the ratio |
| Multi-node replica | Runs as a LeaderWorkerSet. A cluster without it installed is rejected |
| Deployment moved from an earlier version | The revision content is completed, then it runs as a Deployment from the start. Existing mounts stay, and mounts merged from a profile are decided as the deployment owner |

| Content, request, termination | Rule |
|---|---|
| Revision content | The api completes it with the session profile values at revision create, and decides the permission and limit of every mount as the user who created the revision. The worker adds only secrets and values that change apart from the revision |
| vfolder whose share was revoked | Running replicas are kept. Decided again when the next revision is created |
| Pod that takes requests | The Service selects by the label of the replica group and the Ready of the Pod. The label the worker attached to each Pod is not used |
| Termination | After leaving the requests, it waits in preStop and terminates. Replaces the readinessGates of BEP-1084 |
| Termination grace | `terminationGracePeriodSeconds` includes the wait time of preStop |
| Container exit | Starts again in the same Pod. Repeated failure is shown as the reason of the replica |
| Writer of the replica count | Either the worker or the HPA at one time. The worker leaves the count out of the apply of the Deployment and writes it only through the `scale` subresource |

Rejected: the current way of creating a session per replica. A replica is not recovered while the worker is stopped.
Rejected: a Backend.AI CRD and operator. The reference state splits into two, the Manager DB and the cluster (BEP-1084).

### Resource accounting and reads

![Resource accounting of a deployment](BEP-1110/account.svg)

Replicas are added to the subjects of resource allocation and usage records and counted together with sessions. The kube-scheduler picks the node and GPU, so the worker records the allocation after observing the Pod.

| Item | Rule |
|---|---|
| Free resources of a node | The allocations of placed Pods are subtracted. A Pod not yet placed counts as pending demand of the resource group |
| Usage limit | Counted as the larger of the approved replica count and the observed Pod count (terminating included) |
| Extra replicas during a deployment | rolling approves the allowed surplus, blue-green and canary approve the counts of both groups |
| Limit shortage | The deployment does not start and the reason is recorded |
| Usage record, fair share | Recorded from the start and end times of a Pod in the same unit as sessions. A Pod that disappears without the worker observing it is not recorded |
| GPU condition | The kind and memory conditions are passed to every replica alike. A different device per replica cannot be named |
| vfolder in-use decision | Includes the mounts of unfinished replicas |

| Read | Rule |
|---|---|
| Pod label | ids of domain, project, user, resource group, deployment, replica group, revision, and `backendai_workload_id` |
| `backendai_workload_id` | The session id for a session, the deployment id for a replica |
| Permission of logs and metrics | READ of the deployment. A user who can read only part is limited by the id list of sessions and deployments |
| Query condition | A series that has `backendai_workload_id`. A period without the label is queried by session id only |
| Store choice | The data source of the node the replica ran on |

## Impact

- BEP-1084: the termination with readinessGates changes to preStop.
- BEP-1087, BEP-1099: the rules that treat a replica as a session are replaced.
- BEP-1097, BEP-1103: the query conditions of deployment metrics and logs change.
- API: Pod-based state and reason are given instead of reading the session of a replica.
- Permission: change of LeaderWorkerSet and `deployments/scale` is added to the worker.
- Existing types: PodGroup deletion, node label and Gateway namespace become common values.
- Failure: on Kubernetes, replicas recover and take requests while the worker is stopped.

## Implementation Order

1. Interface: types, contract test, in-memory implementation and completed revisions resolve the interface goal
2. Resource accounting: replicas become subjects of allocation and usage, resolving the accounting goal
3. Deployment execution: create, observe and terminate resolve the execution goal
4. Deployment strategies: rolling, blue-green, canary and rollback
5. Reads: query conditions of logs and metrics
6. Multi-node replicas: run as a LeaderWorkerSet

## References

- [BEP-1084](BEP-1084-v2-architecture.md): execution environment and replica group
- [BEP-1089](BEP-1089-v2-agent-contract.md): node agent
- [BEP-1092](BEP-1092-v2-app-access.md): addresses and ratios during a deployment
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.md): Kubernetes execution
- [LeaderWorkerSet](https://github.com/kubernetes-sigs/lws)
