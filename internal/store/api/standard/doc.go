// Package standard runs the standard operations of BEP-1086 for every entity of the API
// server: Get, BulkGet, Update, PartialBulkUpdate, SoftDelete, Restore, Purge, their partial
// bulk forms, GlobalSearch, and PurgeNow (the immediate purge of an entity with no state). An entity store implements the row interfaces (Rows,
// Lifetime, Edit, Searchable) once, and each of its public methods of a standard operation
// is one line that calls a function of this package. SignedInGet, SignedInBulkGet and
// SignedInSearch are the reads of a catalog open to every signed-in user, with no gate.
//
// Every function runs through internal/store/api/pipeline. A lifetime request that changed
// the row writes its transition record in the transaction, and a purge request that changed
// desired_state tells the Waker after the commit. A row that does not exist is NotFound.
package standard
