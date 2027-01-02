// Package kubernetesenv builds the Environment of an execution environment of the kind
// `kubernetes` from its registered row, on the runtime of `runtime/kubernetes`.
//
//   - Factory reads the address, the CA bundle, the namespace, the data gid and the node label
//     key of the row, and the token of its credential (a credential of the kind `token`). The
//     registry drops the credential material after Build, so the token source keeps the token.
//   - Factory also passes the GPU and Pod settings of the row
//     (the driver, the DeviceClass, the entrypoint image, the ServiceAccount, the PVC prefix, the
//     cluster domain and DisablePodGroups), the network isolation (`network_isolation` becomes
//     DisableNetworkIsolation) and the gateway namespace. A setting the row leaves empty keeps the default of
//     the runtime Options; the tuning values (periods, limits, ports) are never read from the row.
//   - The node label key is the label of the node pool of the runtime, with its default value.
//     The nodes reported are those with the key, with its value.
//   - The runtime finds the agent of a node and the node of an agent through an AgentDirectory of
//     the worker store, bound to the environment: an agent is named `<environment>_<node>`. A
//     registry login comes from the worker store (`store/worker/registrycredential`); the runtime
//     assembles the pull Secret from it.
//   - The Environment implements `environment.Watcher`: every server runs the routine that fills
//     the cache of the runtime. It is an `environment.ChangeSource` through `Runtime.Notify`.
//   - Its Capabilities has PlacesReplicas alone, so the replica groups of the deployments of its
//     resource groups run as Deployments and not as sessions (BEP-1110).
//   - It implements `environment.Maintainer`: the routine of `Runtime.Maintenance` runs on the
//     server that holds the lease of the environment, next to its node report.
//
// It imports no DB driver: the stores are reached through the two interfaces below.
package kubernetesenv
