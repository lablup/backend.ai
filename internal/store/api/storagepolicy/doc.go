// Package storagepolicystore is the store of the storage policy entity that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, calls the rule functions of
// internal/domain/storagepolicy and writes, and the audit record of the operation commits
// with it (a read has none). There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node, created in the
//     global scope. The gate is the global CREATE.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with storagePolicyRows. An Update that sets is_user_default or
//     is_project_default also needs the superadmin (SetDefaultOperation) and clears the mark of
//     the former holder in the same transaction. PartialBulkUpdate refuses an item that sets one.
//     Purge refuses a policy that has a mark (the conflict `PurgeDefault`); false and null are invalid input, so the default changes only by setting another policy.
//   - ScopedSearch reads the policies that the named users, projects and domains use, after the
//     READ decision on each scope. A scope uses a policy through its own storage policy or
//     through an assignment of one of its storage groups.
//   - Purge and PartialBulkPurge delete the row at once (row.Purge, which tears the graph node
//     down). A user, a project, a domain or an assignment that names the policy is a conflict.
//   - GlobalAggregate counts the policies (search.Spec.Aggregate).
//
// It imports internal/domain and internal/store/common and internal/store/api.
package storagepolicystore
