---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2027-01-03
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Deployment Groups with a Message Queue and Workers

## Goals

Deploy a service of a message queue, an api and workers from one definition file, and apply the edited file again. The message queue data and running jobs are protected during replacement and termination.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Applying a definition file again | Components are only added and deleted (`api/openapi/deployment-groups.yaml`) | Applying a file with only the worker image changed replaces only the workers | (issue TBD) |
| Replacement without overlap | Only rolling, blue-green and canary (`internal/domain/deployment/strategy.go`) | Replacing the message queue or draining a node overlaps no replicas and keeps the jobs | (issue TBD) |
| Termination after jobs finish | Fixed at 10 seconds after the signal (`internal/domain/kernelentrypoint/contract.go`) | A worker running a 60-second job finishes it and terminates | (issue TBD) |
| Scaling by another component's metrics | A rule queries only its own deployment (`internal/store/worker/deployment`) | Workers increase as queued jobs grow and decrease as they are processed | (issue TBD) |
| Secret references | Values are written in `environ` (`api/openapi/deployments.yaml`) | The message queue password is in neither the definition file nor any read | (issue TBD) |

## Non-goals

- Variables and catalog of the definition file: covered in the follow-up BEP of group templates (BEP-1104).
- A message queue cluster of several replicas: each replica needs its own folder, so it is covered in a follow-up.
- Preventing other deployments or sessions from writing to the same vfolder: not covered.
- Backup and restore of a vfolder: not covered.
- TCP addresses: covered by BEP-1092.
- Storage format and versions of secrets: BEP-1065 and BEP-1074 apply.
- Replica execution on bare-metal: covered in a follow-up of BEP-1110.

## Design

### Definition file and reapply

![Order of applying a definition file](BEP-1112/apply.svg)

The definition file is the input of the whole group written in YAML. The server compares it with the current values and makes an apply plan, and the worker applies only a plan the user confirmed, in dependency order.

```yaml
name: jobs
components:
  - name: queue
    deployment:
      resource_group: default
      replica_count: 1
      strategy: recreate
      revision:
        image: nats:2.11-alpine
        startup_command: exec nats-server -c /home/work/config/nats.conf
        secret_environ:
          - {name: API_PASSWORD, secret: queue-api}
          - {name: WORKER_PASSWORD, secret: queue-worker}
        ports: [{port: 8080, protocol: http}, {port: 8222, protocol: http}]
        health_check: {port: 8222, path: /healthz}
        mounts:
          - {vfolder: queue-config, mount_destination: /home/work/config, mount_permission: read_only}
          - {vfolder: queue-data, mount_destination: /home/work/data, mount_permission: read_write}
    ingress_frontends: [{ingress_gateway_group: internal-auth, target_port: 8080}]
  - name: api
    depends_on: [queue]
    deployment:
      resource_group: default
      replica_count: 1
      revision:
        image: jobs-api:1.4
        secret_environ: [{name: QUEUE_PASSWORD, secret: queue-api}]
        ports: [{port: 8000, protocol: http}]
        metrics_endpoint: {port: 8000, path: /metrics}
  - name: worker
    depends_on: [queue]
    deployment:
      resource_group: default
      auto_scaling:
        min_replicas: 1
        max_replicas: 8
        rules:
          - {source_component: api, query: max(jobs_pending), target_per_replica: 20}
      revision:
        image: jobs-worker:1.4
        secret_environ: [{name: QUEUE_PASSWORD, secret: queue-worker}]
        stop_timeout: 60
```

| Definition | Rule |
|---|---|
| Fields | Same as the group create input, with `initial_revision` written as `revision`. An omitted deployment name is `<group>-<component>`. The project comes from the request, not the file |
| References | Images, vfolders, secrets and resource groups are written by name or id, and the server turns them into ids when it makes the plan. A missing or ambiguous name is 400, and an ambiguous one is written by id |
| Comparison | The file is the whole definition and is compared with the target revision. An omitted field is the default. A value changed through the component API that differs from the file is shown in the plan and changed to the file value |
| Changes that replace | Revision fields, dependencies, a change between `recreate` and another strategy, and adding or deleting an address that changes the default termination wait. A difference only in counts, rules or other strategy settings replaces no replica |
| Dependencies | An added dependency gets its access token issued before the replacement. The token of a removed dependency is purged after all earlier replicas finish |
| `auto_scaling` | When present, `replica_count` is not compared. Writing both is 400 |
| Name, kind | A different name is a deletion and an addition. An addition or change that mounts for writing the same vfolder as a component being deleted or terminating is 400. Changing the kind under the same name is 400 |

| Apply | Rule |
|---|---|
| Plan and confirmation | The plan returns the components to add, replace, change and delete with the changing fields, and changes nothing. An apply request holds the plan identifier, and is 409 if another request changed the definition or target values since. Changes the worker made to reflect the running apply are excluded |
| First apply | Creates the group when the project has none of that name |
| Reapply | Allowed in `creating`, `ready` and `failed`. A terminating or terminated group is 409, and applying after a purge creates it anew. `failed` returns to `creating`. The remaining changes of a running apply are cancelled and replaced by the new apply |
| Deletion and order | The apply request lists every component to delete, and a difference from the plan is 409. Dependencies are applied first and the next proceeds after they are ready, and deletion comes last in reverse order |
| Failure | Stops at the failed component and shows the reason. Components already applied are kept, and applying again handles only the remaining difference |
| Permission | The first apply needs the permission of group create (BEP-1104), later ones UPDATE of the group and what the component API requires for each change. If any is missing, nothing is applied |
| bare-metal | The definition and apply rules are the same. An unsupported field is rejected in the plan |

Rejected: deleting components absent from the file without confirmation. A mistyped name terminates the message queue.

Rejected: a CLI calling the component APIs in turn. An interruption stops the apply, and the WebUI and other clients reimplement the same rules.

### Data and replacement

![Replacement and node failure of the recreate strategy](BEP-1112/recreate.svg)

Data lives in a vfolder the user created, and the deployment strategy `recreate` is added. `recreate` starts a new replica only after confirming that the earlier replica finished. In a check with the default rolling, the earlier and new message queues overlapped for about 39 seconds, and 27 to 28 jobs acknowledged as stored were lost in each run.

| `recreate` | Rule |
|---|---|
| Scope | The same for revision replacement, rollback, replica deletion, node drain and node failure |
| Count | 0 or 1 replica. A larger count or an autoscaling rule is 400 |
| Termination wait | No other replica takes requests, so there is no wait before the signal. `termination_grace_period` is 0, and writing another value is 400 |
| Start failure | The timeout counts from when the earlier replica finished. On rollback or applying the next revision, the not ready replica is terminated normally, and the start follows after it is confirmed finished. No force deletion |
| Kubernetes | Runs as a StatefulSet of one replica. Other strategies stay a Deployment |
| Strategy change | A new object is created after the replica of the earlier object is confirmed finished. If it cannot start, the earlier object and strategy value are restored in the same order |
| bare-metal | The node of the new replica is set after the node agent reports the earlier container terminated |

| Data and failure | Rule |
|---|---|
| Component deletion, group termination | vfolders are not deleted. The plan and the termination result show the remaining vfolders |
| Adding again | Mounting the same vfolder starts with the remaining data |
| Write mount with another strategy | Allowed, and the plan shows that the earlier and new replicas can write together |
| Node disconnected | No new replica starts and the reason is shown. Proceeds when the node returns |
| Node powered off | Starts on another node once a superadmin confirms and records that the power is off. Not decided automatically |
| Applying and clearing the confirmation | Kubernetes adds the `node.kubernetes.io/out-of-service` taint to the node, which deletes all its Pods. bare-metal records the node's replicas as finished. Before the node is used again, a superadmin clears the confirmation and the worker removes the taint |
| Deleting the Node object | Deleting it starts a new replica without confirmation. The cluster administrator deletes only a node that is powered off |

Rejected: `max_surge` 0 and `max_unavailable` 1. It does not wait for a terminating replica, so about 28 seconds overlapped and 22 to 23 jobs were lost in each run. A termination wait of 0 did not overlap, but that is not guaranteed for a program that terminates slowly.

Rejected: `Recreate` of a Kubernetes Deployment. It waits only on revision replacement, and a deleted or drained Pod gets a new Pod before it finishes.

Rejected: a lock file in the folder. Locks behave differently per storage, and when a node is lost there is no way to decide when to release the lock.

### Worker termination and autoscaling

![Count adjustment and termination of workers](BEP-1112/worker.svg)

The termination signal (SIGTERM) tells the process to take no new jobs, and running jobs are awaited for `stop_timeout` after the signal. Today there is a 30-second wait before the signal, during which a worker took 15 more jobs, so a component without an address is signalled at once. Autoscaling follows the autoscaling design of deployments and adds only the choice of the component to read values from.

| Termination | Rule |
|---|---|
| `termination_grace_period` | Wait for requests to drain before the signal. When omitted, set at revision create to 30 seconds with an address (ingress frontend) and 0 without one, and stored in the revision. Changing only the address outside the definition keeps the stored value until the next revision or reapply, so write the value directly if needed |
| `stop_timeout` | Wait for the process to end after the signal. Default 10 seconds, from 1 second to 24 hours |
| Timeout | The process is killed. Redelivery of unfinished jobs follows the message queue settings |
| When applied | The values in the revision of the terminating replica are used |
| Scaling down | The execution environment picks the worker to terminate. It does not check whether it is working |
| Usage limit | A terminating replica counts against usage until it finishes (BEP-1110) |
| bare-metal | The node agent applies the same two values |

| Autoscaling | Rule |
|---|---|
| `source_component` | A component of the same group. Itself when omitted. Without a metrics address it is 400 |
| Query range | Limited to the deployment of the named component. The metrics may come from a component that is not the message queue |
| Permission | Writing a rule needs UPDATE of the adjusted deployment and READ of the source. Each decision checks the creator's READ of the source |
| Value not read | The count is kept and the reason is shown. While it cannot connect to the message queue, the app omits the metric instead of giving the previous value or 0 |
| Minimum count | 1. Not scaled down to 0 |
| Source deletion | Deleting a component a rule refers to is 409 |
| bare-metal | Only threshold rules are supported. A target value rule (`target_per_replica`) is 400 |

Rejected: calling an HTTP address of the app before termination. It requires an address of a worker with no port, and the meaning of the call differs per app.

Rejected: a dedicated feature that reads the length of a message queue. Each product connects differently, so the API depends on a specific message queue.

### Connections and secrets

![Component connections and secret delivery](BEP-1112/connect.svg)

A component connects to the message queue through the gateway with the address and access token of BEP-1104. The access token checks only the right to pass the gateway, and the message queue tells the connecting side apart with its own authentication. Secrets are referred to by name, and the revision stores the secret version instead of the value.

| Connection | Rule |
|---|---|
| Address | WebSocket uses `_URL` with its scheme changed to `wss`. A message queue without WebSocket needs a TCP address (BEP-1092) |
| Reconnection | The client connects again. The connection drops on replacement of the message queue and restart of the gateway |
| Publishing while disconnected | A publish that looked failed may be stored. The app removes duplicates with a unique id per job |
| Telling the connecting side apart | A different user and secret per component are set in the message queue. An HTTP address of an authenticated group does not pass the access token to the app after checking it. A TCP address does not check the token, so it is limited by the message queue authentication and an IP allow list |
| bare-metal | Works the same with the address of the site Envoy |

| Secret | Rule |
|---|---|
| `secret_environ` | A list of environment variable name (`name`) and secret name (`secret`). A name repeated in the list or shared with `environ` is 400 |
| Version | Fixed at the latest version when the plan is made. Applying again after a secret changed shows the referring components as replaced in the plan |
| Permission | The user who creates a revision needs READ of the secret |
| Reads | Revisions, kernels, plans and history return only the secret name and version |
| `environ` | Values are returned as they are. Secrets are written in `secret_environ` |
| Inside the container | Seen as environment variables. A user who can run commands in a replica can read the values |
| Reserved names | `secret_environ` starting with `BACKENDAI_` (BEP-1074) and `environ` starting with `BACKENDAI_COMPONENT_` are 400. The same on adding a revision |

Rejected: a name used only inside the group. Gateway connections held for 11 minutes and reconnected without job loss after a gateway restart (0.04 seconds normally, about 13 seconds after a kill), so nothing justifies changing the BEP-1104 decision.

Rejected: hiding all values of `environ` in reads. Settings that are not secret cannot be checked either, and the DB still holds plain text.

Rejected: the gateway passing the name of the connecting component in a header. The message queue authenticates with its own protocol and does not read this header.

## Impact

- BEP-1104: reapply is added, and changing a `failed` group and dependencies is allowed.
- BEP-1110: `recreate` runs as a StatefulSet, and rollback and node failure are handled differently.
- BEP-1097: components of the same group are added to what an autoscaling rule can query.
- Termination: the wait before the signal of a deployment without an address changes from 30 seconds to 0.
- Availability: with `recreate`, the message queue cannot be reached during replacement.
- Permission: changing StatefulSets and node taints is added to the worker.

## Implementation Order

1. Termination time: `stop_timeout` and the default wait before the signal resolve the finish-and-terminate goal
2. `recreate`: StatefulSet execution and powered-off node confirmation resolve the no-overlap goal
3. Secrets: storage, versions and `secret_environ` resolve the secret reference goal
4. Reapply API: plan and apply resolve the definition file goal. Requires 1, 2 and 3
5. CLI: reads the definition file, shows the plan and applies. Requires 4
6. Metrics of another component: `source_component` resolves the scaling goal. Requires autoscaling and 4

## References

- [BEP-1074](BEP-1074-container-secret-references.md): secret versions and references
- [BEP-1092](BEP-1092-v2-app-access.md): addresses and access tokens
- [BEP-1097](BEP-1097-v2-metrics.md): metrics and rule permissions
- [BEP-1104](BEP-1104-v2-deployment-layers.md): deployment group
- [BEP-1110](BEP-1110-v2-runtime-interface.md): deployment execution
- Autoscaling design: "Autoscaling and idle decision of v2 deployments" (BEP number TBD)
- BAI-4233: result of deploying and connecting with the current groups
- BAI-4234: measurement of replacement, termination and reconnection (NATS 2.11, 1.5 publishes per second, 3 runs)
- Kubernetes: [Recreate][k8s-recreate], [Pod deletion of a StatefulSet][k8s-delete]

[k8s-recreate]: https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#recreate-deployment
[k8s-delete]: https://kubernetes.io/docs/tasks/run-application/force-delete-stateful-set-pod/
