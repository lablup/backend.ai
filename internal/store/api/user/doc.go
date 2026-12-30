// Package userstore is the store of the user entity that the API server uses. A method runs
// one operation as one transaction through internal/store/api/pipeline, as the store of the
// domain does (internal/store/api/domain).
//
//   - Create is an row.CreateWithRoles spec in a domain: the row, the permission graph node,
//     the preset roles and the domain and global scopes that own and govern the user, and the
//     first state in the transition history. The gate is the CREATE of the user type in the
//     domain. A password is hashed with Deps.Hasher; a user with no password stores NULL. The
//     personal project may use the default authenticated ingress gateway group.
//   - CreateLoginUser is Create in the transaction of the caller with no gate and no audit entry,
//     for the first login of an external identity (internal/store/api/useridentity). It gives a
//     user or an admin only and no password.
//   - PartialBulkCreate runs Create for each item in its own transaction and returns the items
//     that failed with their index.
//   - UnblockLogin deletes the login_failures rows of the email and the username of a user and
//     the second factor rows of the user under the global UPDATE of the user type, as the global action of main
//     does, and returns the user.
//   - Get, BulkGet, Update, PartialBulkUpdate, SoftDelete, Restore, Purge, their partial bulk
//     forms and GlobalSearch are one line each that calls internal/store/api/standard with
//     userRows. GlobalSearch returns the ready users when the filter names no state.
//   - The filter of a search takes the relations of a user as conditions of relations.go:
//     domain (to-one), projects (the node of the user, its memberships, the node of the
//     project, the project), roles and labels. The related projects and domains are the ready
//     ones unless the filter of the mode names a state (some, every and none), and exists
//     counts the ready ones only. roles has no state. The container account and the TOTP
//     state are plain column conditions; a not operator on a column that may be NULL matches
//     the NULL rows too.
//   - ScopedSearch limits the related rows of a relation filter to the ones the acting user
//     may read (readable.go): the projects, domains and roles of the users of the search are
//     listed, and the READ gate keeps the readable ones. A superadmin and a monitor have no
//     limit, and the global search has none.
//   - An update by a user who is not a superadmin is refused when it sets a policy, a profile
//     or the container account, changes a superadmin or a monitor, or gives one of those two
//     roles (user.CheckRoleChange, user.CheckPolicyAccess).
//   - UpdateMy changes the full name and the allowed client IPs of the acting user under the
//     UPDATE of the user itself. A list without the request address is refused unless Force.
//   - ScopedSearch reads the users of the domains, the projects and the roles of the scopes:
//     the gate is the READ of the scope, and the scope becomes a condition of GlobalSearch's
//     searcher. GlobalCursorSearch and GlobalAggregate read the users of every domain.
//   - ListUnder reads the users of one parent, the list field under a parent, with pipeline.ReadUnder.
//     The gate is that of ScopedSearch, but a parent scope in which the acting user lacks the READ
//     of the child type has an empty page, not Forbidden.
//   - ResourceGroupAssignmentLists reads the resource group assignments of the users
//     (pipeline.ReadNested).
//
// It imports internal/domain and internal/store/common and internal/store/api.
package userstore
