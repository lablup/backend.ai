// Package entitylabelstore is the store of the labels of every entity that the API server
// uses. A label (entity_labels) is a field of the entity it is attached to, so the operations
// take the entity type as an argument and are not one per entity. Set, PartialBulkSet, Purge
// and PartialBulkPurge write and record an audit entry; Get, BulkGet, the searches and List
// read and record none. Each runs through internal/store/api/pipeline.
//
//   - List reads one page of the labels under each of several owners of one entity type, in
//     one statement. The gate is the READ of each owner (pipeline.ReadNested): an owner the
//     acting user may not read is in Failed with Forbidden, and a label of a readable owner
//     is read with it.
//
// Set and PartialBulkSet refuse a target whose state is `purging` with a Conflict
// (lifecycle.Conflicts.Update). The state is read by IsEntityPurging, which lists the entity
// types that have the delete lifetime; a type with no state column is never purging.
// An entity type that gets the delete lifetime adds its branch to the query in the same change.
//
// The filter of the search of an entity on its labels is search.Labels, which an entity
// store adds to its own condition.
package entitylabelstore
