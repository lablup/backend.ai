// Package resourcepolicystore is the store of the resource policy entity that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline.
// There is no service layer.
//
//   - Create is a row.Create spec: the row, the rows of its slot limits and the permission
//     graph node created in the global scope. The gate is the global CREATE. A slot name that
//     is not a resource slot type is invalid input, and a name that exists is a conflict.
//   - Get, BulkGet, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with policyRows. policyRows reads the slot limits with the
//     row and is a standard.Filler that reads them for a page in one statement. Update is a
//     pipeline.Write of updateWrite: the standard update plus the superadmin requirement of
//     SetDefaultOperation in References when the input sets is_user_default or
//     is_project_default, and the clearing of the former holder in the same transaction. Update
//     leaves the name alone and replaces the list of slots it is given. PartialBulkUpdate
//     refuses an item that sets a mark. Purge refuses a policy that has a mark (the conflict `PurgeDefault`);
//     false and null are invalid input, so the default changes only by setting another policy.
//   - ScopedSearch reads the resource policies of the users, projects and domains of the scopes
//     (the rows whose resource_policy_id is the policy) after the READ decision on each scope.
//   - Purge and PartialBulkPurge delete the row in the request, and its slot rows go with it. A
//     user, a project or a domain that names the policy refuses it through its RESTRICT
//     foreign key, and db.TranslateError turns that into a conflict.
//   - GlobalAggregate counts the rows that match the filter.
//   - The users, projects and domains filters are relations of the policy (search.NewRelation over
//     the resource_policy_id column of the table). The related rows are not owned by the policy:
//     each is read with its own READ. A scoped search whose filter uses a relation (nested
//     filters included) limits the related rows to the ones the acting user may read (Gate.
//     Unrestricted, Gate.Bulk over the users, projects or domains of the policies of the scopes),
//     and a row it may not read is no row. GlobalSearch and GlobalAggregate are gated by the
//     global READ of the policy (GlobalRequirement: a superadmin, a monitor, or a role with that
//     READ) and do not limit the related rows. Each of some, every and none relates only the ready
//     rows unless its own filter names a state, and exists counts the ready rows.
package resourcepolicystore
