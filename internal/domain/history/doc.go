// Package history holds the types and the pure rules of the transition history search:
// the record of transition_history as the layers see it, the filter and the inputs
// of the offset and cursor searches of all records and of the targets named, and the operations the gate decides.
//
// A record is a field row that outlives its target (BEP-1095): it stays after the target
// is purged. It has no read of its own per entity; the searches (the offset searches
// GlobalSearch and ScopedSearch, and the cursor searches GlobalCursorSearch and
// ScopedCursorSearch) take the entity type of the target as an argument. It does not open a
// transaction or run SQL. It imports internal/domain/{entity,query,errcode,rbac} only.
package history
