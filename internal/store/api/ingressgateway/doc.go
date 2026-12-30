// Package ingressgatewaystore is the store of the ingress gateway entity that the API server uses. A method
// runs one operation as one transaction through internal/store/api/pipeline. There is no
// service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the global
//     scope. The gate is the global CREATE with the READ of the ingress gateway group and of the
//     execution environment it names. It locks the execution environment FOR SHARE and checks
//     the Gateway against its namespace, so an update or a purge of the environment waits for
//     the create to end.
//   - Update and Purge are one line each that calls internal/store/api/standard. The gate is the
//     UPDATE and the HARD_DELETE of the ingress gateway.
//   - A create, and an update that changes a value, make the ingress frontends of the group that
//     run in the execution environment pending, except the releasing ones. A frontend runs in
//     the environment of the resource group of its target.
//   - A purge is refused while such a frontend exists, in any state.
//   - The lock order is the ingress gateway group, then the execution environment, then the ingress gateway, then
//     the ingress frontends. A purge locks the group FOR NO KEY UPDATE, which a claim of an
//     address (FOR SHARE) waits for.
//   - Get and BulkGet are one line each that calls internal/store/api/standard with
//     ingressGatewayRows. The gate is the READ of the ingress gateway.
//   - GlobalSearch is one line that calls internal/store/api/standard. SearchOfGroup and
//     SearchOfExecutionEnvironment are the same search under one parent. The gate of the three
//     is the global READ of ingress gateways.
//   - ListUnderGroup and ListUnderExecutionEnvironment are the list fields under a parent. The
//     gate is the global READ of ingress gateways, and without it the page is empty.
//   - Every ingress gateway answered holds the settings of its Gateway that the worker saved, read in one
//     statement for all of them.
package ingressgatewaystore
