// Package systemsessionenvironstore is the store of the system session environ entity that
// the API server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/systemsessionenviron and writes, and the audit record of the operation
// commits with it (a read has none). There is no service layer.
//
//   - Create and PublicCreate are row.Create specs: the row and its permission graph node,
//     created in the domain, the project or the public scope. The scope of a create must be ready.
//   - Get, BulkGet, GlobalSearch, Update, SoftDelete, Restore, Purge and the partial bulk
//     operations call internal/store/api/standard with systemSessionEnvironRows. A restore
//     needs a ready scope, an update of a deleted row is a conflict.
//   - ScopedSearch reads the environs of domains and projects. PublicSearch reads the public ones.
//   - A search with no state condition reads the ready rows.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package systemsessionenvironstore
