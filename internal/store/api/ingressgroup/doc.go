// Package ingressgroupstore is the store of the ingress group entity that the API server uses.
// A method runs one operation as one transaction through internal/store/api/pipeline. There is
// no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the global
//     scope. The gate is the global CREATE.
//   - Get and BulkGet are one line each that calls internal/store/api/standard with groupRows.
//     The gate is the READ of the group, which a domain or a project holds through its relation
//     to the group.
//   - At most one group of each purpose is the default. A create of a default takes the
//     advisory lock of the purpose, clears the mark of the previous default and inserts in one
//     transaction, so of two concurrent creates the later one stays the default.
package ingressgroupstore
