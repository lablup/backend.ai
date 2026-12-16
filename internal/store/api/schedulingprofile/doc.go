// Package schedulingprofilestore is the store of the scheduling profile API (REST tag
// scheduling-profiles, GraphQL SchedulingProfile).
//
//   - Create is a pipeline write decided on the global singleton (rbac.GlobalRequirement): only
//     a superadmin passes it. It makes the row and its permission graph node with row.Create.
//   - ReplaceWeights is a pipeline write decided on the id (rbac.SingleRequirement UPDATE). It
//     locks the row first.
//   - Update, PartialBulkUpdate, Purge and PartialBulkPurge are one line each that calls
//     internal/store/api/standard with profileRows (SingleRequirement on the id). An update
//     locks the row, and checks the input against the registered kinds and the profile it
//     changes, in the transaction. A purge deletes the row and its graph node in the request;
//     a resource group that names it, or the default profile, is a conflict.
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
