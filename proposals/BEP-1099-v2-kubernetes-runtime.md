---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-17
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Kubernetes Runtime

## Goals

The Machines of the Manager worker run sessions on a Kubernetes cluster and attach vfolders to kernel Pods through the same runtime interface, the cluster runs no Backend.AI component and is driven by the kube API alone, and the features and permissions a cluster needs are fixed.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Common kernel spec contract | The kernel request has no volume and path for a mount (`internal/domain/session/runtime.go`) | The bare-metal and Kubernetes implementations create a kernel from the same kernel request | BAI-2195 |
| Kubernetes runtime implementation | The only runtime implementation is `internal/runtime/fake` | A session on a Kubernetes cluster moves through `running` to `terminated` | BAI-2195 |
| vfolder mount on Kubernetes | No implementation attaches a vfolder on Kubernetes (`internal/runtime/`) | A vfolder is attached to the kernel Pod with its mount permission | BAI-2195 |
| Kubernetes cluster requirements and permissions | No list of the permissions the Manager worker needs on a cluster (BEP-1089 assumes a cluster gateway) | After the chart is installed on a 1.37 cluster that meets the requirements, every kube API request and watch of the Manager worker succeeds | BAI-2195 |
| One cluster divided into several resource groups | Before `0094` a resource group had no cluster and label values (`migrations/0094_resource_group_clusters.sql`) | The nodes of one cluster become agents of several resource groups by their label values | BAI-2781 |

## Non-goals

- The bare-metal agent service group (agent gateway, node worker) and its connections: the revision of BEP-1089.
- The structure, folder operations, file requests and file owners of the Storage Proxy: covered by BEP-1100.
- Mounting a vfolder subpath on Kubernetes: a follow-up with a volume source per vfolder.
- Sessions across clusters: covered by the v2 version of BEP-1079.
- The HTTPRoute of app access and the port mode (SFTP session): covered by BEP-1092.
- Import of existing storage, unmanaged vfolders, volumes with several shares: not covered.
- Image commit and fractional GPU on Kubernetes: follow-ups of BEP-1084 and BEP-1091.

## Design

Resource groups and Kubernetes clusters are related as follows.

| Target | Rule |
|---|---|
| Resource group | Has at most one cluster (it may have none). With a cluster, selects one or more of its node label values, in order. One cluster is divided into several resource groups |
| Label key and values | The key is one per cluster, registration data of the execution environment (empty: the runtime default). A pair of a cluster and a value belongs to one resource group only |
| Node | Belongs to only one resource group. A node whose value no resource group selected is not made an agent |
| Node with a changed value | When it is not a value of the current resource group, no new session is assigned and it leaves the remaining resources. A Pod of the group that selects the new value excludes this node. Running sessions are not ended |
| Move of a node with a changed value | Moves to the group that selects the value once no session uses it. Without such a group it stays in the original one and takes no new session |
| Resource group change of an agent | A Kubernetes agent is placed only by label, so the API request is rejected. A request to drain an agent and move it is not covered |
| `fake` execution environment | Has no node labels, so it belongs to only one resource group, without label values |

A resource group with an agent cannot set, change or clear its cluster, and a cluster a resource group selected cannot be deleted and its label key cannot change.

Rejected: several clusters in one resource group. The sum of the remaining resources differs from what one session can use, and a vfolder must be in every cluster.

### Components and call direction

![Components and call direction](BEP-1099/components.svg)

The Manager api takes requests from users, components and Envoy (ext_authz), makes no request to the cluster or the Storage Proxy, and opens connections only to Postgres, the metrics store and the authentication IdP. The Manager worker takes no business request (the health and metrics ports stay inside the Manager network), calls kube-apiserver and the Storage Proxy directly, and the reconciler handles observations through the DB. The cluster runs no Backend.AI component, and the installation prepares the path to a remote cluster.

| Component | Responsibility |
|---|---|
| Machines of the Manager worker | The session, kernel and network Machines decide transitions (Step) and per-state requests (Action) and call `Runtime` |
| Kubernetes implementation (in the Manager worker, `internal/runtime/kubernetes`) | Builds Pod, Job, Service and ResourceClaim from the kernel spec, sends kube API requests, records observations from watch and list |
| Manager api | User requests, ext_authz. Makes no request to the cluster or the Storage Proxy |
| kube-apiserver | The only entry point of the cluster. The Manager worker calls it with a ServiceAccount credential per cluster |
| Storage Proxy api | Folder operations, user directories and usage requests of the vfolder Machine (BEP-1100). The session Machine does not call it |
| storage (prepared by the administrator) | One PVC per volume, mounted ReadWriteMany on the cluster nodes |

| Connection | Rule |
|---|---|
| Manager worker → kube-apiserver | Requests and watch. A remote or NAT cluster uses the path the installation prepared (existing proxy, VPN) |
| Credentials | Per cluster, an expiring ServiceAccount token or an exec plugin (IAM). Encrypted with BEP-1065 in the DB, rotated by the administrator, revoked by deleting the RoleBinding. Warned before expiry; on expiry the reconciler of that environment stops. A permission that can run commands as root in every kernel through `pods/exec` |
| Kubernetes fields of an execution environment | The address, CA, namespace, node label key, data gid and the GPU and Pod settings are registration data of the execution environment. The GPU settings are the DRA driver, the DeviceClass, the name of the memory capacity of a device, the device attributes and the names of the attributes that give the model name, generation and UUID (`productName`, `architecture` and `uuid` when empty); the Pod settings are the entrypoint image, the kernel ServiceAccount, the prefix of the PVC name, the cluster domain and turning PodGroups off. A value left empty takes the default of the runtime Options, and the api rejects first a value the kube API would reject (a name that is not a DNS subdomain, a device name that is not a C identifier, a prefix that does not make the PVC name a DNS subdomain) by the same rules as the runtime. When a setting changes, the worker builds the runtime of that environment again. The lengths follow the limits of the kube API (63 characters for a driver name, 63 for the domain and 32 for the identifier of a device name, 64 for an attribute value). The runtime makes no pull Secret for the entrypoint image, and when the kernel image has a pull Secret, the Secret of the kernel ServiceAccount is not merged. So the entrypoint image has to be public or pullable with the credentials of the node, or in the same registry as the kernel image. Changing the PVC prefix leaves the existing PVC names behind, so rename the PVCs with it. Process tuning values such as the retry interval, the concurrency limit and the periods are Options defaults, not registration data. The api and the stores save and return them as registration data and do not interpret them, and Machines do not read them. The runtime (`internal/runtime/kubernetes`) and its assembly code (`worker/kubernetesenv`, the worker assembly) are the places that build a Kubernetes client. The store returns the registry access values (host, user name, password) with no Kubernetes format, and the runtime assembles the `.dockerconfigjson` of the pull Secret. `k8s.io` and `sigs.k8s.io` are imported only inside `internal/runtime/kubernetes`; test files are an exception |
| Watch owner | Every Manager worker watches every cluster and answers `Observe` from its own cache; the watch only reads. The worker that holds the environment lease (BEP-1087) alone keeps the pull Secrets and the NetworkPolicies and reports the nodes. A cache may be behind after its watch lost the cluster, so an absence that would end a kernel or a replica is confirmed by a read of the kube API. Observation writes are conditioned on the lease `term` of the Machine and the resourceVersion |
| Kernel logs | When the api records a request row, the Manager worker fetches `pods/log` and stores it in the DB within a size limit, and the client reads the result. Deleted after the retention period (BEP-1086) |
| Cluster → Manager | No Backend.AI component opens a connection. Envoy's ext_authz, access logs and metrics remote write go out to the Manager (BEP-1092, BEP-1097) |
| Kernel → storage | The PVC attached by kubelet. Does not pass through the Storage Proxy |

Rejected: a cluster gateway opens a tunnel to the api and the api relays requests (BEP-1089). It adds a component to the cluster, and the api that takes user requests gets a write path to the cluster.
Rejected: a pull model where an agent in the cluster connects to the Manager first (argocd-agent and the like). It adds a component to the cluster. In exchange, the credentials of every cluster gather in the Manager worker and the DB.

### Machine transitions and requests

![Kernel state transitions](BEP-1099/transitions.svg)

![Requests of the session Machine](BEP-1099/requests-session.svg)

![Requests of the kernel Machine](BEP-1099/requests-kernel.svg)

![Requests of the network Machine](BEP-1099/requests-network.svg)

![Handling of request rows](BEP-1099/requests-rows.svg)

The Steps of the session, kernel and network Machines read only DB values (observations, requests, `state_changed_at`) to transition, and the Actions call `Runtime` or read observations per state without changing the state (BEP-1087). The runtime requests are `PrepareKernel`, `CreateKernel`, `TerminateKernel` and, for networks, `Apply` and `Delete` (the network is made in every environment; with no environment and no default runtime a create waits and fails with the create timeout, and a purge completes); delete is used only for the soft delete of the API. `Observe` is not a request but a read that returns the current report of each kernel (state, actual node, exit code, reason); the Action `observe` records it in the observation column and Steps read it, while the runtime requests idempotently under a name derived from the target id and decides neither states nor timeouts.

| Action | Kubernetes implementation |
|---|---|
| `prepare_kernels` (session `preparing`) | `PrepareKernel` (takes the whole kernel spec): creates the pull Secret of the registry, the ResourceClaim of accelerators, the PodGroup of a multi-kernel session (named by the session id, gang `minCount` set to the kernel count) and the Secret of environ and bootstrap script (immutable; the environ key `bootstrap.sh` is the key of the bootstrap script and is `Rejected`) before the Pod, with the management labels (session id, kernel id). Observed `prepared` when every PVC to mount is `Bound` and every object exists. kubelet pulls the image; the node sokovan chose is only a preference, so nothing is pre-pulled. On bare metal, the image pull |
| `create_kernels` (session `creating`) | `CreateKernel`: creates a Pod for interactive and a Job (`backoffLimit: 0`) for batch under the kernel id, referring to the prepared objects; `AlreadyExists` is success. A session that mounts the project `.local` is requested only when its user directory row is `ready` |
| `terminate_kernels` (session `stopping`, `terminating`) | `TerminateKernel`: deletes the kernel's Pod or Job, environ Secret and ResourceClaim by name, success when absent. The PodGroup and the session policy of the session are left to `ReleaseSession`, which `release_kernels` calls for the main kernel of a run (the first kernel of the role main) once the other kernels of the run are released. The same request cleans up a preparation failure or a termination before the Pod exists. A kernel that ended on its own before a termination request reached it (the Job of a batch session, an exited Pod) gets no request that deletes what it left, so the Action `release_kernels` (kernel `terminated`) sends the same request, followed by `ReleaseSession` for the main kernel of a run. The candidates are `terminated` kernels whose `kernels.released_at` is empty and whose session is `stopping`, `stopped`, `terminating`, `terminated` or `cancelled` or that are not current. While a log data source is registered, a kernel that ended on its own becomes a candidate only after the deletion grace of [BEP-1103](BEP-1103-v2-logs.md). `released_at` is recorded only when the deletion requests succeeded: a success of `terminate_kernels` records it for every kernel but the main one of a run, and the transition that ends a kernel does not. Both objects are marked with the main kernel of the run that uses them, so the release of an earlier run leaves what the new run made under the same name. A kernel that already ended when the migration ran counts as released. A kernel that was never placed on an agent, and a kernel with no environment when there is no default runtime, have nothing to delete, so the release is recorded without a request. A failure is retried by the failure backoff, and the request succeeds for an object that is absent. After the grace period, `gracePeriodSeconds=0`. The mount is in use until the node confirms the stop |
| `observe` (kernel) | `Observe` answers from the cache the watch builds (the Secrets are listed and watched as metadata, without their data), and after a Manager worker restart a list by the management label resynchronizes. For a kernel in `preparing`, it answers `prepared` or a preparation wait reason from the prepared objects and the PVC `Bound` status, not from a Pod. Pod Ready is `running`; a finished container is `terminated` whatever its exit code (the code goes to `ExitCode`); no Pod from `creating` on is `absent`. `failed` only when the Kubernetes implementation gave up (spec rejected). The observe Action records `absent` as `terminated` in `running` and `terminating` only after a direct read of the kube API finds no Pod and no Job (a failed read leaves the state for the next observation), and drops it in `creating`. Wait reasons (`ErrImagePull`, `ImagePullBackOff`, `CreateContainerConfigError`, unschedulable) stay in the observation. A start refusal of the entrypoint is `terminated` with its reason (target path and kind) in the observation. A Pod deleted in `creating` ends in `fail` by the start timeout. The `health_check` of a replica is the Pod's Ready condition. [BEP-1110](BEP-1110-v2-runtime-interface.md) replaces running a replica as a session and the choice of the Pods that take requests |
| `create_network`, `purge_network`, `repair_network` | `Apply`, `Delete`: a headless Service named `n-<network id>` (`publishNotReadyAddresses`). Names resolve through the `subdomain` of the kernel Pod. A network is a project entity that exists before any kernel. The create request takes the `network_driver` of the optional input `resource_group_id` (an active resource group of the project and its domain), or else of the first active resource group of the project and its domain that has a driver (the default one first, then by name); with no driver it is a 400. The current runtime does not look at the driver, a session that joins a network with `network_id` does not check that the driver matches, and the driver of a network is fixed at the create. A multi-kernel session that is created with no network because the driver is missing logs a Warn line. The worker makes it in every registered execution environment (and the default runtime, if one is configured): the network is `ready` once every environment that answered has observed it and at least one has; The kernel Pod puts `<service>.<namespace>.svc.<cluster domain>` (the cluster domain is the `ClusterDomain` option, default `cluster.local`) in `dnsConfig.searches`, so kernels find each other by short hostnames such as `main1` and `sub1`. A `volatile` session with more than one kernel that names no network, in a resource group with a default network driver (`resource_groups.network_driver`), makes its own network (named `session-<session name>`, in the project of the session) and its runtime object in the transaction that creates the session, and writes the session in `networks.owner_session_id`. A replica session of a deployment is made by the same rule ([BEP-1110](BEP-1110-v2-runtime-interface.md) replaces the replica session with a Pod of a Deployment). The network is not counted against `max_network_count`, the network API rejects renaming and purging it, and no other session joins it with `network_id`; a network whose purge is requested cannot be joined either. `create_kernels` of the creating session requests only when the network is `ready`, and a `failed` network fails the session with the code `network_failed`. When the session becomes `terminated` or `cancelled`, the worker requests the purge of that network (`desired_state=purged`), and the network Machine deletes it once no unfinished session refers to it. A session of one kernel and a session that names a `network_id` (`persistent`) make no network. an environment that did not answer (not synced, unavailable such as a credential that cannot be decrypted, or failed to build) is left to `repair_network` later. The purge is strict: the network is deleted only once every registered environment answers absent, so an environment that is unavailable or failed to build holds the purge, and the operator fixes or removes the environment. The registry keeps such an environment as a placeholder that answers nothing, so that the router knows it exists. An environment with no runtime is not asked for a create. An environment that was removed from the registry does not block, and what it holds stays there (cleaning that leftover is a follow-up). A rejection of any environment fails the network at create. A network in `creating` fails with the code `create_timeout` once its runtime object was registered (the first create attempt) for longer than the create timeout (10 minutes by default); a network with no runtime object, because the worker was down or had not loaded the environments, never times out. `purging` has no timeout. The Action `repair_network` in `ready` creates the network again in an environment that reports it absent (an environment added later, a deleted Service) and never moves the network out of `ready`. A rejection in the repair is recorded as a failure row with its code and the state stays `ready`; the failure backoff spaces out the repeats. The `Apply` of the create and of the repair makes the Service and the NetworkPolicy `np-<network id>` of the network what the request says (a change made in the cluster is reverted; a Service with neither the managed label nor the hash is rejected), `Delete` deletes the policy, and the repair applies a change of the allowed scope to it. The policy allows the connections of the kernel Pods with the same network label, and, when the allowed scope `allowed_scope` is `project` (default `isolated`), those of the kernel Pods and the replica Pods of the same project. A replica Pod is in no network, so the scope opens no connection to it. A kernel Pod has the network id and the project id as labels, and a session with no network, a single-kernel session included, accepts no connection of another session. When the `network_isolation` of the execution environment (on by default) is on, the namespace has these policies: `bai-kernel-deny` blocks the ingress of the kernel Pods, `bai-kernel-gateway` allows the connections of `gateway_namespace` (default `envoy-gateway-system`), and `bai-collector` allows the connections of the metrics Collector (by default the `app: otel-collector` Pods of the namespace `bai-logs`). `CreateKernel` ensures these policies before it makes the Pod and the maintenance routine of the lease holder ensures them every period. When it is off, no NetworkPolicy is made and the existing ones are deleted. `CreateKernel`, and `PrepareKernel` of the main kernel, make the session policy `ss-<session id>` (it allows the connections of the kernels with the same session label) for a session of more than one kernel, and `ReleaseSession` deletes it with the PodGroup. The policy of a network is compared with the cache of the NetworkPolicy informer (filtered by the managed label) by its hash and spec, and any other policy by its hash; one that is the same costs no kube API call. While the deny policy is absent, the isolated policy of each network that exists is made before the deny policy, so the connections inside a network do not break, and the repair sets the exact scope. There is one namespace for each environment, and the allowed scope is changed with the update permission of the network. In an upgrade, apply `deploy/k8s/rbac.yaml` (get, list, watch, create, update and delete of networkpolicies) first, then the binary and the migration. Without the RBAC, a kernel create is rejected with `forbidden` and the message names the cause. A Pod made before the upgrade has no project label, so a policy of the scope `project` does not cover it, and a request for a Pod of the same name with the new spec may be a spec conflict. The Service path between deployments is out of scope |
| Request rows | Recorded by the Manager api. App start and stop run an entrypoint command through `pods/exec`; kernel logs store `pods/log` within a size limit. The result is written to the request row and the client reads it |
| Errors | Connection failure, 5xx, 429, ResourceQuota exceeded and resourceVersion conflict are errors to retry (Go `error`). Spec rejection and permission denial are rejections to give up on (`Reply.Rejected`) |

| Step | Condition |
|---|---|
| kernel `prepared`, `run` | Observed `prepared`, `running` |
| kernel `self_terminate` | Observed `terminated` in `creating`, `running` |
| kernel `terminate` | Observed `terminated` in `terminating` |
| session `fail` | In `preparing`, `creating`: observed `failed`, preparation and start wait timeout (by `state_changed_at`; not when the current kernels are all `prepared` in `preparing` or `running` in `creating`), user directory row `failed`. The wait reason is read from the observation and kept in the history |
| session `kernel_terminated` | One kernel ended by itself. When the start refusal reason is a target mismatch of the user directory, the same transaction sets that row back to `creating` (BEP-1100) |
| network `ready`, `fail`, `timeout` | Observation of the headless Service, rejection, create timeout (by the registration time of the runtime object) |

### Pod spec and vfolder mount

![Session creation flow](BEP-1099/session-flow.svg)

When the api records the session and kernel rows, `create_kernels` of the session Machine fills the kernel request with the relative path of the vfolder row, without calling the Storage Proxy. The Kubernetes implementation builds the Pod spec by the mapping below, referring to the objects `PrepareKernel` created, and the Pods of a multi-kernel session join its PodGroup through `schedulingGroup` and are gang-scheduled. When kubelet attaches the PVC and the kernel entrypoint starts and passes readiness, the kernel's `run` Step transitions on the observation the watch recorded.

| Kernel spec | Pod spec |
|---|---|
| Name, session | The Pod name is the kernel id; a Job's Pod has the kernel id as `hostname`. The management labels carry the session id, kernel id and kernel group role. The metric scope labels carry the domain, project, user (session owner) and resource group ids, and the deployment id of a replica session; they are not in the spec hash. `restartPolicy: Never`. [BEP-1110](BEP-1110-v2-runtime-interface.md) replaces the replica session with a Pod of a Deployment |
| Image, architecture | Container image, `kubernetes.io/arch` nodeSelector. The kernel spec gains a reference to the registry credential; one pull Secret per registry, created by `PrepareKernel` under a separate label. The maintenance routine of the Manager worker that holds the environment lease, every period (`PullSecretSyncPeriod`), deletes the pull Secret of a registry that has no credential any more and replaces the one whose credential changed. When a credential is removed, a Pod that is pulling or is rescheduled gets `ErrImagePull`, and a prepared kernel waits with the reason `missing` |
| Node | The label values the resource group of the session selected are a required condition, and a taint of the same value is tolerated. Among the nodes of those values, the ones whose agent is of another resource group are excluded by name in the required condition (`metadata.name NotIn`; a label change the node report has not recorded yet, or one after the Pod is created, is not covered). The values and the excluded nodes are read when the Pod is created; a change does not fail a repeated request of a session being created. The `AgentID` of the kernel spec (the node sokovan chose) is a preferred nodeAffinity. The actual node is the agent id of the observed Pod, `<cluster ref>_<node name>` |
| Resource slots | CPU and memory with requests = limits (shmem included). Accelerator slots are a ResourceClaim of a device class (BEP-1091) |
| vfolder mount | The kernel spec gains the volume id, the relative path in the volume and the data gid. The volume's PVC is a volume and `subPath` is the relative path. Read-only is `volumeMounts[].readOnly` |
| User, group | The Pod starts as root and the kernel entrypoint drops to the user uid with main gid = data gid (BEP-1090, BEP-1100). No `fsGroup` |
| Start | The initContainer, emptyDir and readinessProbe of the kernel entrypoint (BEP-1090). No service account token, no service links |

| vfolder mount | Rule |
|---|---|
| PVC name | `bai-volume-<volume id>`. The administrator prepares it ReadWriteMany in the kernel namespace, and the PVC root is the volume root |
| PVC status | Checked by `PrepareKernel`. When not `Bound`, the kernel is not observed `prepared` and the reason stays. A timeout is the session's `fail` (`volume_unavailable`) |
| Target check | kubelet creates a missing `subPath` as root. The kernel entrypoint checks the owner and mode of the target (data gid 2775 for the vfolder root, user uid 0700 for the user directory) and refuses to start when they differ; the refusal reason stays in the observation |
| Subpath | `subPath` only for the vfolder root and the user directory. The user directory is under a directory owned by the Storage Proxy worker, outside the vfolder (BEP-1100). A subpath set by the user is `Rejected` |
| In-use check | Decided by the mount rows of unfinished kernels (BEP-1087 deletion lifecycle). Kubernetes objects are not consulted |

Rejected: the Manager worker creates PV and PVC from the volume information. The Manager needs the storage access information and cluster-scoped create permission.
Rejected: a Backend.AI CSI driver. A driver must be installed and run on every node.
Rejected: hostPath (the Python Kubernetes agent approach). Every node needs a storage mount, and it violates the Pod Security baseline.

### Kubernetes cluster requirements

![Components and permissions a cluster needs](BEP-1099/cluster.svg)

The chart installs the namespace, the ServiceAccount, the permissions below and, when enabled, the Collector (BEP-1097); the other components must be in the cluster before installation. The permissions cover the requests and watches the Manager worker sends with that ServiceAccount, and cluster-scoped permissions are read-only except the Node label patch. The kernel namespace is Pod Security baseline, and a cluster without the PodGroup API accepts only single-kernel sessions as a capability.

| Requirement | Content |
|---|---|
| Kubernetes | 1.37 or later. Multi-kernel sessions enable the PodGroup API (`scheduling.k8s.io/v1beta1`, feature gate `GenericWorkload`) and gang scheduling in kube-scheduler |
| DRA | `resource.k8s.io/v1` and the vendor DRA driver, otherwise a device plugin (BEP-1091) |
| App access | Gateway API CRDs, Envoy Gateway and a Gateway object (BEP-1092). The Manager worker issues the component token of ext_authz, writes it in clear text to a ClientTrafficPolicy, and rotates it |
| Storage | A ReadWriteMany PVC per volume. NFS with numeric ids |
| Nodes | On the nodes that run kernels, the label value the resource group selects and a taint of the same value |
| Network | Reachable from the Manager worker to kube-apiserver, and from Envoy to the Manager api (ext_authz). The isolation of the kernel Pods needs a CNI that enforces NetworkPolicy |
| Metrics | `nodes/metrics` read and watch on pods and nodes when the Collector is enabled (BEP-1097) |

| Permission | Resources |
|---|---|
| Namespace-scoped, read and write | pods, pods/exec, pods/status (readinessGates), jobs, deployments, deployments/scale (update, for the replica count of a replica group), services, resourceclaims, resourceclaimtemplates, podgroups, httproutes, securitypolicies, clienttrafficpolicies, networkpolicies, secrets. `deletecollection` except secrets and clienttrafficpolicies. clienttrafficpolicies get, create, update, delete. [BEP-1110](BEP-1110-v2-runtime-interface.md) replaces the readinessGates of a replica with preStop |
| Namespace-scoped, read | pods/log, replicasets, persistentvolumeclaims, events, gateways |
| Cluster-scoped, read | nodes, resourceslices, deviceclasses |
| Cluster-scoped, write | patch on nodes (label, BEP-1097) |

## Impact

- BEP-1084: changes the api tunnel and the connection table, adds the headless Service and the ResourceClaim.
- BEP-1087: changes the runtime request names, watch, the lease `term` write condition, the session `fail` conditions.
- BEP-1089: removes the cluster gateway, the api tunnel relay and the cluster join token.
- BEP-1090: app start and stop through `pods/exec`, no Pod port or token, the mount target check.
- BEP-1086, BEP-1092: adds kernel log requests; the Manager worker records the Envoy token and HTTPRoute.
- BEP-1093: adds the cluster credential kinds (expiring token, exec plugin).
- BEP-1097: includes the Collector in the chart of this BEP.

## Implementation Order

1. Runtime interface: renamed requests, kernel spec mount, data gid, registry credential
2. Cluster registration: kube API address, credential (BEP-1093), permission chart, label values of resource groups
3. Kubernetes implementation: `PrepareKernel`, building Pod, Job and headless Service, error classification
4. Observation: watch by every Manager worker, common observation values, resync by list
5. App access check: ext_authz from Envoy Gateway to the Manager and the token header (`Backend` resource and the like)
6. Session run on Kubernetes: a session with a vfolder from creation to termination
7. Upgrade: apply `rbac.yaml`, then binary, migration. First split a group with several clusters (else it stops)

## References

- BEP-1084 v2 architecture, BEP-1087 v2 worker, BEP-1089 gateway and node agent contract
- BEP-1090 kernel entrypoint, BEP-1091 accelerator plugins, BEP-1092 app access
- BEP-1100 v2 Storage Proxy, BEP-1079 VXLAN overlay cluster network
- Kubernetes docs: PodGroup API, Dynamic Resource Allocation, Gateway API
- Kubernetes docs: Pod Security Standards, subPath, CSIDriver `fsGroupPolicy`
