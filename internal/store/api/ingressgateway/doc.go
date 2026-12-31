// Package ingressgatewaystore is the store of the ingress gateway entity that the API server uses. A method
// runs one operation as one transaction through internal/store/api/pipeline. There is no
// service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the ingress
//     gateway group. The gate is the global CREATE with the READ of the ingress gateway group and of the
//     execution environment it names. It locks the execution environment FOR SHARE and checks
//     the Gateway against its namespace, so an update or a purge of the environment waits for
//     the create to end. The ingresses that use the group in the execution environment join the
//     scope of the new ingress gateway (BEP-1092), the rule ingressclaim keeps them by; a purge
//     takes the scope with the node.
//   - Update and Purge are one line each that calls internal/store/api/standard. The gate is the
//     UPDATE and the HARD_DELETE of the ingress gateway.
//   - A create, and an update that changes a value, make the ingress frontends of the group that
//     run in the execution environment pending, except the releasing ones. A frontend runs in
//     the environment of the resource group of its target.
//   - A purge is refused while such a frontend exists, in any state.
//   - A create locks the execution environment, then the ingress gateway group, then the ingress
//     frontends; an update locks the group (shared), the environment, the ingress gateway, then the
//     frontends. A create and a purge lock the group FOR NO KEY UPDATE, which a claim of an
//     address (FOR SHARE) waits for.
//   - Get and BulkGet are one line each that calls internal/store/api/standard with
//     ingressGatewayRows. The gate is the READ of the ingress gateway.
//   - GlobalSearch is one line that calls internal/store/api/standard. SearchOfExecutionEnvironment
//     is the same search under one environment. The gate of both is the global READ of ingress
//     gateways.
//   - ListUnderGroup, ListUnderDomain, ListUnderProject and ListUnderExecutionEnvironment are the
//     lists under a parent. The gate is the READ of ingress gateways in the parent, the global
//     scope for an execution environment, and without it the page is empty.
//   - ListUnderDomain lists those of the groups linked to the domain, and ListUnderProject those of
//     the groups linked to both the project and its domain. A resource group narrows the latter to
//     its cluster.
//   - Every ingress gateway answered holds the settings of its Gateway that the worker saved, read in one
//     statement for all of them.
package ingressgatewaystore
