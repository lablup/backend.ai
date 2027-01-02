// Package projectstore is the store of the project entity that the API server uses. A method
// runs one operation as one transaction through internal/store/api/pipeline, as the store of
// the domain does (internal/store/api/domain).
//
//   - Create is an row.CreateWithRoles spec in a domain: the row, the permission graph node,
//     the preset roles and the domain and global scopes that own and govern the project, and
//     the first state in the transition history. The gate is the CREATE of the project type in
//     the domain. A project created here is general or model-store and may use the default
//     authenticated ingress gateway group (internal/store/common/ingressuse).
//   - A create of a model-store project reads the domain row FOR NO KEY UPDATE and puts the
//     users of the domain that are not deleted on the project (pipeline.Roster.EnrollMembers).
//     A user create reads the row FOR SHARE before it reads the model-store projects, so no
//     user created at the same time is left out.
//   - PartialBulkCreate runs Create for each item in its own transaction and returns the items
//     that failed with their index.
//   - Get, BulkGet, Update, PartialBulkUpdate, SoftDelete, Restore, Purge, their partial bulk
//     forms and GlobalSearch are one line each that calls internal/store/api/standard with
//     projectRows. GlobalSearch returns the ready projects when the filter names no state.
//   - The filter of a search takes the relations of a project as conditions of
//     relations.go: domain (to-one), users (the node of the project, its memberships, the
//     node of the member, the user), containerRegistries and labels. The related users and
//     domains are the ready ones unless the filter of the mode names a state (some, every
//     and none), and exists counts the ready ones only. containerRegistries has no state.
//   - ScopedSearch and MySearch limit the related rows of a relation filter to the ones the
//     acting user may read (readable.go): the users, domains and namespaces of the projects of
//     the search are listed, and the READ gate keeps the readable ones. A superadmin and a
//     monitor have no limit, and the global search has none.
//   - A soft delete of a personal project and a purge request of a personal project that has
//     an owner are conflicts. The statements refuse them and the guards name the conflict.
//   - Join and Leave are pipeline.Join and pipeline.Leave on a MembershipChange. Admit reads
//     the project, applies project.CheckJoin or project.CheckLeave and leaves out the users
//     of another domain.
//   - An update that changes the resource policy or the storage policy replaces the READ share
//     of the old policy with the share of the new one.
//   - ScopedSearch and MySearch read the projects of the domains, the users, the resource
//     groups and the container registry namespaces of the scopes. GlobalCursorSearch and
//     GlobalAggregate read the projects of every domain.
//   - ListUnder reads the projects of one user, the list field under a parent, with pipeline.ReadUnder.
//     SearchDeployments is a ReadUnder as well.
//     The gate is that of ScopedSearch, but a parent scope in which the acting user lacks the READ
//     of the child type has an empty page, not Forbidden.
//   - SearchDeployments and SearchNetworks read the rows of those tables in the project with a
//     spec and a scanner of this store. A network search with no condition on the state
//     returns the ready networks.
//   - ResourceGroupAssignmentLists reads the resource group assignments of the projects
//     (pipeline.ReadNested).
//
// It imports internal/domain and internal/store/common and internal/store/api.
package projectstore
