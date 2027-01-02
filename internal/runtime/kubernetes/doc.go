// Package kubernetes is the runtime of kernels and networks on a Kubernetes cluster, driven by
// the kube API alone (BEP-1099). New builds a Runtime; its Kernels implement the Runtime of
// the session Machine, and its Networks the Runtime of the network Machine.
//
// Runtime.ReplicaGroups runs a replica group as the Deployment `rg-<replica group id>`: Apply
// writes its Pod template, Scale its number of replicas through the `scale` subresource and Delete
// deletes it. Observe reports the group from the cached Deployment, ReplicaSets, replica Pods and
// their ResourceClaims. ConfirmAbsentGroup and ConfirmAbsentReplicas read the kube API instead,
// before an absence ends a group or a replica. A cluster of several containers and auto scaling are rejected, and, with
// Options.EntrypointImage, a Target not applied yet with no startup script and no image command.
//
// A revision has a Secret when it has secret environ or a bootstrap script, and a
// ResourceClaimTemplate when it has a GPU; the Deployment owns both. The namespace has one
// NetworkPolicy `bai-replica-gateway` for the replica Pods and `bai-collector` for the connections of
// the Collector, unless the network isolation is off.
// The pull Secret of a registry is the one the kernels use and is not deleted with a group.
//
// Requests are idempotent by name: a kernel is named by its id, a network by its id, and a
// request that finds its object with the same spec succeeds. An object that exists with another
// spec is a rejection. A request fails with an error to retry on a connection failure, a 5xx, a
// 429, a conflict or an exceeded ResourceQuota, and is Rejected on Invalid, Forbidden and
// BadRequest.
//
// A kernel Pod is placed by the node label key and values of its request (KernelRequest
// .NodeLabelKey, .NodeLabelValues): a required node affinity `key In values` in their order and one
// toleration for each value. The same term excludes the nodes of KernelRequest.ExcludedNodes, one
// `metadata.name NotIn` field condition each: the nodes whose label changed to a value of the group
// while their agent is of another one. A request without a key selects the NodePoolLabel=NodePoolValue of the
// cluster. A request with a key and no value (the resource group left the cluster) makes no Pod:
// CreateKernel fails with an error to retry, and succeeds on a Pod that already exists.
//
// With a key, the key, the values, the excluded nodes and the node pool are not in the hash of the
// object, so that a change of the label of the cluster or of a node is no spec conflict and an
// object that exists is left as it is.
//
// A mount of the kind user directory (session.MountUserDirectory) takes the subPath of the
// directory of the session owner in the vfolder (storageproxy.UserDirectoryPath), and any other
// mount the root of the vfolder. A Pod or Job that differs from the request in the kind of its
// mounts alone is kept by a repeated CreateKernel: an earlier version mounted the root, and a
// vfolder can be renamed from or to `.local` after the object is made.
//
// An object of an earlier version, whose hash has the node pool, is compared with the pool of its
// node selector, or with the key of its node condition and the current pool value: for the latter,
// a change of the pool value is a spec conflict.
//
// An object made without the health check of the request is no spec conflict either, and is left
// with its probes. So is an object of an earlier version, whose readiness probe waits the
// initial delay of the health check before the first check.
//
// The Pod of the main kernel of a replica declares the revision ports of the request
// (KernelRequest.RevisionPorts), the first one with the name ServicePortName, and each number
// once when it is also a preopen port. They are not in the hash of the object.
//
// That Pod also has the annotations AnnotationMetricsPort and AnnotationMetricsPath when its request
// has a metrics endpoint (KernelRequest.Metrics), which are not in the hash either. A Pod made
// before does not get them.
//
// The Pod template of a replica group has the same annotations when its revision has a metrics
// endpoint (RevisionSpec.Metrics), and none otherwise. As the template is written only for a new
// Target, the Deployment of an applied revision does not get or lose them.
//
// The Pod of a kernel (the Pod template of a Job) also has the labels that scope its metrics: the
// project, domain, user (owner) and resource group ids, and the deployment id of a replica session.
// They are put on after the hash of the object is made, so that they are not in it.
// A scrape maps them to the metric labels `backendai_<kind>_id` with an explicit allow list,
// `__meta_kubernetes_pod_label_backend_ai_(domain|project|user|resource_group|deployment|session|kernel)_id`.
// Do not use a wide `(.+)_id` rule: it also matches `network-id`.
//
// Objects of a kernel, all with the management labels (session id, kernel id, object kind):
//
//   - PrepareKernel: the pull Secret of the registry (shared by the kernels of the registry, not
//     deleted when a kernel terminates; the maintenance routine deletes it every
//     Options.PullSecretSyncPeriod when the registry has no login any more and updates it when the
//     login changed; the
//     runtime assembles its `.dockerconfigjson` from the login: one entry keyed by the host, or
//     by `https://index.docker.io/v1/` for Docker Hub; the store gives the whole URL for a URL with
//     no host, and a bare `docker.io` is Docker Hub too), a ResourceClaim for the GPU
//     (`cuda.mem`: an ExactCount request of the devices of KernelRequest.CudaDevices, each of the
//     memory of the device of the agent (a selector) and with that whole capacity requested, or one
//     device that can be shared (`allowMultipleAllocations`) with a capacity request of the memory of
//     the slot, which Options.GPUMemoryCapacity names; whole devices without
//     KernelRequest.CudaDeviceMemory are rejected. With KernelRequest.Device, both kinds of request
//     select only a device of its memory whose model name (Options.GPUModelAttribute) is one the
//     GPUDriver reports for its model, or a device with no model name; its memory replaces
//     CudaDeviceMemory, and a model with no name of the driver is rejected), a PodGroup named by the session id for a session of several kernels (gang minCount =
//     the kernel count), and last the environ Secret `env-<kernel id>`, which holds the environ
//     and the bootstrap script, is immutable, and records the objects the kernel needs. An environ
//     key resourceopts.EnvironNameRefusal refuses is Rejected, `bootstrap.sh` of the bootstrap
//     script among them. PrepareKernel can be
//     repeated: the agent (an annotation) and the pull Secret of the record are no part of the
//     hash of the environ Secret, a ResourceClaim with another spec is replaced while no device
//     is allocated to it, and an environ Secret with another hash is deleted and created again
//     until CreateKernel.
//   - CreateKernel: a Job (backoffLimit 0) for a batch kernel (a kernel of a batch session with a
//     startup command), a Pod for another one, both named by the kernel id. A Job an earlier
//     version made for another kernel with a startup command is kept, and no Pod is made beside it.
//     With Options.EntrypointImage, a kernel that runs the command of its image and has no startup
//     command gets `--` and that command as the arguments of its container; PrepareKernel rejects
//     such a replica whose command is not saved or is empty. It first marks the environ
//     Secret as created, so a kernel whose Pod or Job is gone is observed absent, not prepared.
//     The Secret owns the Pod or Job (ownerReference by UID): one made after a TerminateKernel
//     that ran during the request, which did not see it, is deleted by the garbage
//     collector of the cluster, also when the process that asked for it stopped.
//   - TerminateKernel: deletes the Job, the Pod, the ResourceClaim and the environ Secret last. An
//     absent object is success.
//   - ReleaseSession: deletes the PodGroup and `ss-<session id>` of the session. Their names are the
//     session id, which a restart keeps, so PrepareKernel of a main kernel marks both with its id
//     (`backend.ai/main-kernel-id`), before any Pod of its run is made, and one marked by another
//     run is left. One with no mark is deleted only while no kernel of the session has an environ
//     Secret. The delete has the UID and the resourceVersion as preconditions.
//
// App commands (BEP-1090, BEP-1099): StartApp and StopApp run `app start <name>` and `app stop
// <name>` of the kernel entrypoint in the kernel container through `pods/exec` over a WebSocket
// (GET; an API server also checks `create` from 1.35). A start writes the arguments and the
// environment variables to the standard input as a StartAppRequest, never on the command line.
// The Pod has the labels of the kernel and its session, runs and was started with the entrypoint.
// The API takes an exec by name, so a Pod replaced between the list and the exec is not detected.
// They take a slot of Options.ExecConcurrency, apart from Options.ConcurrencyLimit, and end at
// Options.ExecTimeout. The user of a kernel can make any answer: each output is read up to
// Options.ExecOutputLimit, the Result and the exit code have to agree, and a reason loses its
// control characters, is cut to Options.AppReasonLimit and is left out when it holds a value of
// the request, also one split by those characters, or by white space when it is 8 bytes or more. An AppReply is Rejected for a kernel that ended
// (also no Pod), a kernel without the entrypoint (also exit code 126 or 127), a bad answer and a
// request the API server refuses (the list or the upgrade of the exec). A connection that fails, a
// time limit and a kernel that is not running yet are errors to retry. So is exit code 0 with no
// output or a JSON value that does not end: an API server that loses the node answers success.
//
// Isolation: unless Options.DisableNetworkIsolation is set, the namespace has the NetworkPolicies
// `bai-kernel-deny` (no ingress to the kernel Pods), `bai-kernel-gateway` (ingress to the kernel
// Pods from Options.GatewayNamespace), `bai-replica-gateway` (ingress to the replica Pods from
// it alone) and `bai-collector` (ingress to both from the Pods of Options.CollectorPodLabels in
// Options.CollectorNamespace, on every port), and each network has `np-<network id>`, which allows the kernel Pods
// with the same network label, and for the allowed scope `project` the kernel and replica Pods of
// the same project. A replica Pod is in no network, so no network lets another Pod connect to it.
// CreateKernel and the Apply of a replica group ensure the four namespace policies
// before they make the Pods, the maintenance routine ensures them again. Networks.Apply creates the Service and the policy of a network and
// restores the ones changed in the cluster, and Networks.Delete deletes both. A session of more
// than one kernel has `ss-<session id>`, which lets its kernel Pods connect; ReleaseSession deletes it with the PodGroup. A policy is compared with the
// cache of the NetworkPolicy informer, so one that is as wanted costs no request. While the deny
// policy is absent, the isolated policy of each existing network is made before it. A Forbidden
// request for a policy names the networkpolicies RBAC and the isolation switch. The sessions that
// run are seeded the same way, and every sync period the maintenance routine deletes the policy of a
// session with no kernel and makes the policy of a session of several kernels that has none, from
// the cache. With the isolation off nothing is made, the policies are deleted and the cache has
// no NetworkPolicy informer, so the cluster needs no networkpolicies list and watch permission.
//
// Runtime.Notify makes the routine tell the target of a change: a kernel for its Pod, its Job
// (added, deleted, or an update that changes the state, exit code, wait reason or node) and its
// environ Secret (added or deleted), a network for its Service (added or deleted). The first list
// of a run is told as one resync.
//
// The runtime has two routines. Runtime.Routine watches the cluster and fills the cache; it only
// reads, so every worker runs it, and each holds its own watch connections and cache.
// Runtime.Maintenance keeps the pull Secrets and the NetworkPolicies; one worker runs it.
//
// Observe answers from a cache that the routine of Runtime.Routine fills with informers on the
// management labels (and on every PVC of the namespace, which the administrator prepares), which
// keep only the fields the runtime reads (the transform is in the package informer); the Secrets
// are listed and watched as metadata through Options.MetadataClient, so their data never reaches the runtime. It fails with an error to
// retry until the cache is synchronized. Every run of the routine builds new informers and lists
// again, so the routine of Runtime.Routine can run again after it stopped, as after a lease loss.
// It fails at once when the cluster says it does not serve the PodGroup API and DisablePodGroups
// is not set; another discovery error is tried again. The runtime writes no DB: Runtime.Observations returns every observation for the caller
// that records them.
//
// A kernel whose request has a health check has an HTTP readiness probe of it, and the readiness
// probe of the kernel entrypoint is its startup probe. It is running once its container started,
// and ObserveHealth answers Pod Ready as the health of the application. The probe starts at
// once: the initial delay of the health check does not delay the first check.
// An HTTP probe takes every status from 200 to 399 as success, so the expected status code of the
// health check is not compared: a kernel that expects a code outside that range is never healthy.
//
// A kernel report carries the devices of GPUDriver in the allocation of the claim of the kernel,
// with the consumed memory of a share. It carries no allocation, which is unknown, without a claim
// or before the allocation.
//
// Gateway authentication (BEP-1092): ApplyGatewayAuth writes the SecurityPolicy and the
// ClientTrafficPolicy `bai-auth-<gateway>` of a Gateway of the kernel namespace (package
// domain/gatewayauth). The spec of each is compared with the wanted one, which holds every default
// the API fills, so a change made in the cluster is reverted by the next apply. With a policy of
// the name that Backend.AI did not make, apply writes nothing and rejects; delete leaves it,
// deletes the other one and names it.
// ObserveGatewayAuth answers applied once both have the wanted spec, are accepted at their
// generation and neither is overridden, with the hash of the token the cluster sets. The api of
// the SecurityPolicy has to be ready: with no ready endpoint the policy is not accepted and the
// Gateway answers 500. The ClientTrafficPolicy holds the component token in clear text, and a
// Gateway takes one policy of each kind, so the Gateway is one that Backend.AI alone configures.
// DeleteGatewayAuth deletes both, and nothing while an HTTPRoute of the Gateway remains other than
// those of the public frontends the caller confirmed with the public host name alone. An HTTPRoute with a ListenerSet parent
// counts as one of the Gateway, since the Role does not read the ListenerSets. It lists the
// HTTPRoutes of the kernel namespace alone: the Role does not read the other namespaces, so a route there or of another
// route kind on the Gateway is not seen and takes requests without the check after the deletion.
//
// App addresses (BEP-1092, BEP-1110, package domain/appaddress) are written through Addresses.
// ApplyEndpoint writes one Service: `rg-<replica group id>` for a replica group, or
// `sn-<session id>` for a session, which selects the Pod of its main kernel by the kernel id.
// ApplyRoute writes one HTTPRoute `app-<frontend id>` for the ingress frontend, which sends to
// the Services in their ratio and writes none of them; every backend of a session names its port.
// The previous address of a frontend is the HTTPRoute `app-<frontend id>-previous`, so that both
// addresses take requests until it is deleted.
// Each Service has one port for each ingress backend of the deployment or the session. The number
// comes from the id of the backend, stays when the port of the backend changes, and is recorded in
// the annotation `backend.ai/app-ports`: a backend whose number is taken gets the next free one,
// and a number given stays when other backends are added or left out. A Service with no record is
// numbered as one made anew. A route finds the port of its backend in the record, and is an error
// to retry until each Service has it. The Service of a replica group selects the ready Pods of the
// group that have the receiving label: LabelReplica puts it on the Pod of a session replica and the
// Pod template of the Deployment has it. Every rule of the HTTPRoute has no request timeout and removes the header
// of the component token, and the CORS of the origins of the WebUI is a rule of its own with an
// `Origin` header match. An object with the name that Backend.AI did not make is a rejection and is
// not deleted. The spec of an object is compared with the wanted one, so a change made in the
// cluster is reverted. A GatewayRef is `<namespace>/<name>`, an empty namespace the kernel
// namespace. Only HTTP routes are taken. ObserveRoutes answers applied once Envoy Gateway accepted
// the HTTPRoute and resolved its backends at its generation; a backend it has not found is
// pending, as it may read the route before the new Service. It fails until the cache is
// synchronized and answers absent for a route that is not there. DeleteRoute and DeleteEndpoint
// delete the objects.
//
// The container receives the plain variables BACKENDAI_KERNEL_ID, BACKENDAI_SESSION_ID and
// BACKENDAI_CLUSTER_*, the variables of the kernel entrypoint (domain/kernelentrypoint), and the
// user environ by reference to the environ Secret. A name of the entrypoint in the user environ
// is left out, also one the runtime sets no value of. BACKENDAI_USER_ENVIRON_NAMES lists the names
// that are kept and is set also when there is none.
//
// The entrypoint is mounted read-only. The Pod has a termination grace period longer than the time
// the entrypoint gives its children (BACKENDAI_STOP_TIMEOUT, left at its default). An object made
// before these, without the variables of the entrypoint beyond the earlier ones, is no spec
// conflict and is left as it is.
//
// Nodes reports the `cuda.mem` capacity of a node as the sum of the memory capacity of the
// devices its ResourceSlices publish (those with the memory capacity and the attributes of
// Options.GPUDeviceAttributes); a node without such devices reports no GPU
// slot. The selectors of the claims
// hold the driver and the attributes of Options.GPUDeviceAttributes too, so Options.GPUDriver must
// be the driver of the devices of the DeviceClass.
//
// The report also lists each of those devices of any memory, with the UUID, model name and
// generation of the attributes of the Options and every attribute as published. Only the newest
// generation of a pool is listed, and a pool with fewer or more slices of that generation than its
// resourceSliceCount is reported as unknown instead.
//
// ApplyCollectorFile writes one key of a Secret of a Collector, and its hash with the
// resourceVersion of the Secret on the Pod template of its DaemonSet, each only when it differs. It needs get and patch on those two names.
//
// LabelNode writes LabelAgent, LabelResourceGroup and LabelUnschedulable on the Node of an agent
// with one merge patch of those three labels, and only when the cached Node differs.
// LabelUnschedulable is "true" on the node of an agent that takes no new work and removed from the
// others, so a value set in the cluster is replaced by that of the DB. The Pod template of a replica
// excludes the nodes with the label while it is scheduled; a running replica and the Pods of the
// sessions are not affected. It needs the patch verb on nodes.
package kubernetes
