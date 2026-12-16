// Package schedulingprofilestore is the store of the scheduling profile API (REST tag
// scheduling-profiles, GraphQL SchedulingProfile).
//
//   - Create, Update, ReplaceWeights and Purge are pipeline writes decided on the global
//     singleton (rbac.GlobalRequirement): only a superadmin passes them. Create makes the row
//     and its permission graph node with row.Create. An update and a purge lock the row
//     first, so a purge does not run against an update of the same row.
//   - Get and BulkGet are the standard reads (SingleRequirement READ). GlobalSearch and
//     GlobalAggregate are decided by GlobalRequirement READ and read from the standby when
//     the standby replayed the write positions of the request.
//   - The scheduler and the agent selector are entity extensions (BEP-1096): the registries of
//     Deps.Kinds check the name and the settings of a write, and ListSchedulers and
//     ListAgentSelectors describe them.
//   - A weight names a resource slot type by its slot name. A name that is not a resource slot
//     type is invalid input.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package schedulingprofilestore
