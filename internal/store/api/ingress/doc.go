// Package ingressstore is the store of the ingress entity that the API server uses. A method
// runs one operation as one transaction through internal/store/api/pipeline. There is no
// service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the global
//     scope. The gate is the global CREATE with the READ of the ingress group and of the
//     execution environment it names. It locks the execution environment FOR SHARE and checks
//     the Gateway against its namespace, so an update or a purge of the environment waits for
//     the create to end.
//   - Get and BulkGet are one line each that calls internal/store/api/standard with
//     ingressRows. The gate is the READ of the ingress.
package ingressstore
