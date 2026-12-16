// Package credentialstore is the store of the credential that the API server uses. A method
// runs one operation as one transaction through internal/store/api/pipeline: the gate
// decides, the body reads, calls the rule functions of internal/domain/credential and writes,
// and the audit record of a write commits with it. There is no service layer.
//
//   - Create is a row.Create spec: the row, the permission graph node and the owner scope (the
//     global scope when the input has none). The secret is encrypted as one JSON object with
//     the secretcol of credentials.secret.
//   - Get, BulkGet, Update, Purge and PartialBulkPurge are calls to internal/store/api/standard
//     with credentialRows. Purge writes desired_state of a ready credential; the worker
//     deletes the row. Update merges a secret that names some of its fields.
//   - A read never returns the secret. It decrypts the stored value to name the fields that
//     have one.
//   - ScopedSearch reads the credentials the scopes own through the graph rows of the scopes,
//     and returns the ready credentials when the filter names no `state`.
//   - ListByRegistry and ListByNamespace read the credentials of servers and the namespaces of
//     credentials; Link and Unlink change the relation to a server.
//   - CheckTarget decides the check of a credential and returns its server with its login, and
//     ReplaceAccess replaces the namespaces the credential reaches with the namespaces of its
//     server the registry named; internal/service/credential calls the registry between them.
//   - Types lists the credential kinds with the shape of their values.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package credentialstore
