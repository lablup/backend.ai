// Package historystore is the store of the transition history search that the API server
// uses. A row of transition_history is a field row that outlives its target (BEP-1095),
// so the search is one set of operations that takes the entity type of the target as an
// argument, not one read per entity. Each runs through internal/store/api/pipeline
// and records no audit entry.
//
//   - GlobalCursorSearch reads the records of every target. The gate is the global READ of the
//     records (rbac.GlobalRequirement).
//
//   - ScopedCursorSearch reads the records of the targets. The gate is the READ of every target,
//     or the global READ of the records when a target has no node left, as after its purge
//     (rbac.FieldRequirement).
//
//   - GlobalSearch and ScopedSearch are the offset forms of the two, with the total: the same
//     gates and filter, a page by limit and offset in the same order, and no settle window
//     (an offset page is not a position in a stream). query.Skip leaves out the total or the
//     records the caller does not read.
//
//   - Both cursor searches read after a cursor in the order created_at DESC, id DESC, leave out a record
//     within the settle window of Options, and declare ReadStandbyPermissionOnly
//     (BEP-1094), so they may be late for the data and check the permission position
//     only. The primary key (created_at, id) and ix_transition_history_target serve the
//     order in every partition (TestSearchUsesTheIndexesOfThePartitions); no migration is
//     needed.
//
//   - Every search reads runtime_observations as well and merges the two newest first. An
//     observation is a record of the category observed_state: to_state is the state it
//     observed, from_state the state of the previous observation of the same external object, and
//     it has no actor. The category picks the table; a condition on the actor or from_state
//     excludes the observations (observation.go). An offset page reads both tables down to the
//     end of the page, so Options.MaxOffset bounds the offset.
//
// The write side of the table is internal/store/common/history. It imports
// internal/domain and internal/store/common and internal/store/api.
package historystore
