// Package namespacestore is the store of the container registry namespace that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, calls the rule functions of
// internal/domain/registrynamespace and writes, and the audit record of a write commits with
// it. There is no service layer.
//
//   - Create is a row.Create spec: the row, the permission graph node and the global scope that
//     owns and governs the namespace. A precondition reads the server under a share lock: a
//     server that does not exist is not found, and one whose purge is requested or under way
//     is a conflict; a namespace or settings the type of the server does not accept is invalid
//     input. It records the first state in the transition history.
//   - A public namespace (`is_global`) is also governed by the public scope under READ (BEP-1077):
//     Create and UpdateIsGlobal write that link, and UpdateIsGlobal to false removes what the
//     public scope governs and owns of the namespace.
//   - Get, BulkGet, Update, PartialBulkUpdate, UpdateIsGlobal and GlobalSearch are one line each that calls internal/store/api/standard with namespaceRows
//     or isGlobalRows. An update names a namespace whose purge is requested or under way a
//     conflict; Update checks the namespace and the settings against the type of the server.
//   - GlobalSearch returns the ready namespaces when the filter, or a filter nested in it,
//     names no `state`.
//   - GlobalAggregate computes the namespaces in total and by group with the gate and the
//     filter of GlobalSearch.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package namespacestore
