// Package resourcepolicystore is the store of the resource policy entity that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline.
// There is no service layer.
//
//   - Create is a row.Create spec: the row, the rows of its slot limits and the permission
//     graph node created in the global scope. The gate is the global CREATE. A slot name that
//     is not a resource slot type is invalid input, and a name that exists is a conflict.
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with policyRows. policyRows reads the slot limits with the
//     row and is a standard.Filler that reads them for a page in one statement. Update leaves
//     the name alone and replaces the list of slots it is given.
//   - ScopedSearch reads the resource policies of the users, projects and domains of the scopes
//     (the rows whose resource_policy_id is the policy) after the READ decision on each scope.
//   - Purge and PartialBulkPurge delete the row in the request, and its slot rows go with it. A
//     user, a project or a domain that names the policy refuses it through its RESTRICT
//     foreign key, and db.TranslateError turns that into a conflict.
//   - GlobalAggregate counts the rows that match the filter.
//   - The users, projects and domains filters are relations of the policy (search.NewRelation
//     over the resource_policy_id column of the table). The condition of one related row is
//     FilterCond of the store of that entity, which adds no default state: a row of any state
//     counts.
package resourcepolicystore
