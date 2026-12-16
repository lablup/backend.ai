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

The reconcilers run sessions on a Kubernetes cluster through the same runtime interfaces and attach vfolders to kernel Pods. This BEP also sets the features the cluster needs and the permissions of the cluster gateway.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Common kernel spec contract | The kernel request has no volume or path for a mount (`internal/domain/session/runtime.go`) | The bare-metal and Kubernetes implementations create a kernel from the same kernel request | BAI-2195 |
| Kubernetes runtime implementation | The only runtime implementation is `internal/runtime/fake` | A session on a Kubernetes cluster moves through `running` to `terminated` | BAI-2195 |
| vfolder mount on Kubernetes | No implementation attaches a vfolder on Kubernetes (`internal/runtime/`) | vfolders are attached to the kernel Pod with their mount permission | BAI-2195 |
| Kubernetes cluster requirements and permissions | No permission list for the cluster gateway (BEP-1089 registration and authentication document) | After the chart is installed on a 1.37 cluster that meets the requirements, every kube API request of the worker succeeds | BAI-2195 |

## Non-goals

- The bare-metal implementation, the gateway tunnel and reports, registration and authentication: BEP-1089.
- The Storage Proxy structure, folder operations, file requests and file ownership: BEP-1100.
- Mounting a vfolder subpath on Kubernetes: a follow-up that gives each vfolder its own volume source.
- Isolation between kernels (NetworkPolicy) and sessions across clusters: the v2 version of BEP-1079.
- HTTPRoutes for app access and the port mode (SFTP sessions): BEP-1092.
- Unmanaged vfolders and volumes with a different share per quota scope, such as Hammerspace: not supported.
- Image commit and fractional GPUs on Kubernetes: follow-ups of BEP-1084 and BEP-1091.

## Design

### Components and call direction

![Components and call direction](BEP-1099/components.svg)

The Kubernetes implementation builds kube objects inside the worker and sends its requests to kube-apiserver through the api tunnel and the cluster gateway. The Storage Proxy sits next to the storage, apart from the kernel environment (BEP-1100), and a kernel Pod reaches the same storage through a PVC that kubelet attaches. Kernel state is written to the observation tables from the watch reports of the cluster gateway through the api, and the worker's `Observe` list fills reports that were missed (BEP-1087).

| Component | Responsibility |
|---|---|
| reconciler (worker) | Decides transitions and when to request. Calls the `Runtime` of the session, kernel and network machines |
| Kubernetes implementation (worker, `internal/runtime/kubernetes`) | Builds Pods, Jobs, Services and ResourceClaims from the kernel spec. Sends kube API requests through the api tunnel |
| Manager api | Ends and relays the tunnel, writes the cluster gateway's reports to the observation tables (BEP-1089) |
| cluster gateway | Relays the kube API, reports watches of objects with the managed label, calls the kernel entrypoint port. Stateless (BEP-1089) |
| Storage Proxy worker | Replies with mount paths and the data gid before kernel creation (`PrepareMounts` of BEP-1100) |
| storage (prepared by the administrator) | One PVC per volume, mounted ReadWriteMany on the cluster nodes |

### Runtime actions

![Runtime interfaces and values](BEP-1099/interfaces.svg)

Requests are idempotent through names derived from the target id, and errors split into retryable errors (Go `error`) and rejections that give up (`Reply.Rejected`). Results move state through observation, not through replies, and a Kubernetes session skips the image preparation step (`preparing`) (BEP-1087 execution structure).

| Runtime action | Kubernetes implementation |
|---|---|
| `PrepareImage` | Not called. A runtime capability makes the session machine skip `preparing`. kubelet pulls the image |
| `CreateKernel` | Creates a Pod for interactive and a Job (`backoffLimit: 0`) for batch, named by the kernel id. `AlreadyExists` is success |
| `DeleteKernel` | Deletes by name; success when absent. `gracePeriodSeconds=0` after the grace period. Mounts stay in use until the node confirms the stop |
| `Observe` | Lists by the managed label. `prepared` before readiness, `running` when Ready, `terminated` or `failed` by the exit code of a finished container |
| Waits that never end | `ErrImagePull`, `ImagePullBackOff`, `CreateContainerConfigError` and unschedulable become `failed` after a configured time |
| network | A headless Service named `n-<network id>` (`publishNotReadyAddresses`). Kernel Pods resolve names through `subdomain` |
| Errors | No tunnel, 5xx, 429, ResourceQuota exceeded and resourceVersion conflicts are retried. Spec and permission rejections are `Rejected` |

| Kernel spec change | Content |
|---|---|
| Node | `AgentID` is the node sokovan chose. Kubernetes uses it only as a preference; the actual node is the agent id of the report |
| Mount | Adds the volume id, the relative path in the volume and the data gid. The session reconciler gets them from the Storage Proxy worker |
| Image | Adds a reference to the registry credential |

### Session creation and Pod spec

![Session creation flow](BEP-1099/session-flow.svg)

After the api writes the session and kernel rows, the session reconciler in `creating` gets the mount paths from `PrepareMounts` of the Storage Proxy worker, fills the kernel request and calls `CreateKernel`. The Kubernetes implementation builds the Pod spec with the mapping below, and multi-kernel sessions are gang-scheduled with the Workload API. When kubelet attaches the PVC and the kernel entrypoint starts and passes readiness, the watch report moves the kernel to `running`.

| Kernel spec | Pod spec |
|---|---|
| Name, session | The Pod name is the kernel id. The managed labels hold the session id, kernel id and kernel group role. `restartPolicy: Never` |
| Image, architecture | Container image and `kubernetes.io/arch` nodeSelector. Registry credentials are one pull Secret per registry |
| Node | The node sokovan chose is a preferred nodeAffinity. The actual node is the agent id `<cluster ref>_<node name>` of the report |
| Resource slots | CPU and memory with requests = limits (shmem included). Accelerator slots are ResourceClaims of a device class (BEP-1091) |
| vfolder mount | The volume's PVC is a Pod volume and `subPath` is the relative path. Read-only uses `volumeMounts[].readOnly` |
| User, group | The Pod starts as root and the kernel entrypoint drops to the user uid with main gid = data gid (BEP-1090, BEP-1100). No `fsGroup` |
| Start | Kernel entrypoint initContainer, emptyDir, port and token, readinessProbe (BEP-1090). No service account token or service links |

| vfolder mount | Rule |
|---|---|
| PVC name | `bai-volume-<volume id>`. The administrator prepares it ReadWriteMany in the kernel namespace, and the PVC root is the volume root |
| PVC check | Not `Bound` → `Rejected` (`volume_unavailable`) before creation. The kernel entrypoint refuses to start when a target path is missing |
| Subpath | `subPath` is only the vfolder root or the `.local` user directory the Storage Proxy created. A user-chosen subpath is `Rejected` |
| In use | Decided by the mount rows of kernels that have not ended (BEP-1087 deletion lifetime). Kubernetes objects are not read |

Rejected: the worker creates PVs and PVCs from the volume information. The Manager would need storage connection details and cluster-scoped create permission.
Rejected: a Backend.AI CSI driver. A driver has to be installed and run on every node.
Rejected: hostPath (the Python Kubernetes agent). Every node needs a storage mount, and it violates Pod Security baseline.

### Kubernetes cluster requirements

![Components and permissions the cluster needs](BEP-1099/cluster.svg)

The chart installs the namespace, the ServiceAccount, the cluster gateway and the permissions below; the other components must be in the cluster before installation. The cluster gateway's permissions cover the requests and watches the worker sends through the tunnel, and cluster-scoped permissions are read only. The kernel namespace is Pod Security baseline, and a cluster without the Workload API reports a capability that accepts single-kernel sessions only.

| Requirement | Content |
|---|---|
| Kubernetes | 1.37 or later. Multi-kernel sessions need the Workload API and kube-scheduler gang scheduling enabled |
| DRA | `resource.k8s.io/v1` and the vendor DRA driver, else a device plugin (BEP-1091) |
| App access | Gateway API CRDs, Envoy Gateway and a Gateway object (BEP-1092) |
| Storage | A ReadWriteMany PVC per volume. CSI driver `fsGroupPolicy: None`, numeric ids for NFS |
| Nodes | A dedicated node pool taint; kernel Pods are placed with a toleration. Pod ports are reachable from the cluster gateway |
| Metrics | `nodes/stats` read when the Collector is enabled (BEP-1097) |

| Permission | Target |
|---|---|
| Namespace, read and write | pods, jobs, deployments, services, resourceclaims, resourceclaimtemplates, workloads, httproutes, securitypolicies, secrets. `deletecollection` included |
| Namespace, read | pods/log, replicasets, persistentvolumeclaims, events, gateways |
| Cluster, read | nodes, resourceslices, deviceclasses |

## Impact

- BEP-1084 object mapping: adds the headless Service and the ResourceClaim.
- BEP-1087: moves the interface location to the machine packages and adds skipping `preparing` as a capability.
- BEP-1089: replaces the chart permissions with the table of this BEP.
- BEP-1090: on Kubernetes too, the entrypoint starts as root, drops privileges and checks the target mount paths.
- session machine: the node becomes a preference and mounts gain the volume, path and data gid.
- Installation: each cluster needs volume PVCs, a dedicated node pool and a Pod Security baseline namespace.

## Implementation Order

1. Kernel spec: node, mount path and data gid, registry credential, skipping `preparing`
2. Tunnel and report intake: the api accepts the cluster gateway tunnel, relays requests and writes reports (BEP-1089)
3. Registration and authentication: the cluster gateway connects with a join token and a component token (BEP-1089)
4. Cluster gateway and chart: kube API relay, watch reports, the permissions of this BEP
5. Kubernetes implementation: building Pods, Jobs and headless Services, observation mapping, worker wiring
6. Session check on Kubernetes: a session with vfolders from creation to termination (`PrepareMounts` of BEP-1100)

## References

- BEP-1084 v2 architecture, BEP-1087 v2 worker, BEP-1089 gateway and node agent contract
- BEP-1090 kernel entrypoint, BEP-1091 accelerator plugins, BEP-1092 app access
- BEP-1100 v2 Storage Proxy, BEP-1079 VXLAN overlay cluster network
- Kubernetes documentation: Workload API, Dynamic Resource Allocation, Gateway API
- Kubernetes documentation: Pod Security Standards, subPath, CSIDriver `fsGroupPolicy`
