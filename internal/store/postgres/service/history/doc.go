// Package historystore is the store of the transition history search that the API server
// uses. A row of transition_history is a field row that outlives its target (BEP-1095),
// so the search is one set of operations that takes the entity type of the target as an
// argument, not one read per entity. Each runs through internal/store/postgres/service/operate
// and records no audit entry.
//
//   - AdminSearch reads the records of every target. The gate is the global READ of the
//     records (operate.ReadGlobal).
//   - ScopedSearch reads the records of one target. The gate is the READ of the target, or
//     the global READ of the records when the target has no node left, as after its purge
//     (operate.ReadField).
//   - Both read after a cursor in the order created_at DESC, id DESC, leave out a record
//     within the settle window of Options, and declare ReadStandbyPermissionOnly
//     (BEP-1094), so they may be late for the data and check the permission position
//     only. The primary key (created_at, id) and ix_transition_history_target serve the
//     order in every partition (TestSearchUsesTheIndexesOfThePartitions); no migration is
//     needed.
//
// The write side of the table is internal/store/postgres/history. It imports
// internal/domain and internal/store/postgres and its subpackages.
package historystore
