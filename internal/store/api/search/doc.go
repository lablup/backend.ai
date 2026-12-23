// Package search is the frame of the dynamic reads of the API: global search, scoped
// search and the aggregates a store builds from a Spec, a Cond tree and a Query. It
// imports internal/store/common/db, the generated schema constants and internal/domain/query.
//
// The frame takes a column only as a schema.Col[T], whose table it checks, and a value of type
// T only as a bind argument.
// It rejects a scoped search without a scope, a page over the maximum, a negative limit or
// offset and an empty or duplicated order. A nullable order column sorts NULL last. It
// reads the total in the same query. search.New[T] binds a Spec and a Scanner.
//
// A relation filter (some, every, none and exists on a to-many, a two-step or a to-one relation)
// is a Relation registered with its Links and turned into a Cond with Relation.Cond.
//
// A FilterSpec declares the column of each field of the filter type of an entity and turns a
// filter, with its And, Or and Not, into a Cond. searchtest.CheckFilterColumns checks it.
//
// A Spec with Key describes a row that is not an entity: a key of one or more columns
// replaces the id and created_at, and orders every search by it. GlobalCursor and ScopedCursor
// read a keyset page of (created_at DESC, id DESC) after a Cursor and leave out the rows
// inside the settle window of Settle.
//
// Spec.Aggregate computes the total and the groups of an entity in one statement (GROUPING SETS;
// with a ToManyGroup, DISTINCT ON, GROUP BY and UNION ALL):
// the group fields (a text or uuid column, a time column cut into buckets, or a column of the
// child rows with ToManyGroup), the measures (a time column's count, min and max, a boolean
// column's count, true and false, an integer or numeric column's count, sum, min and max) and
// the order of the groups are columns named by the store.
//
// internal/AGENTS.md ("Search frame") holds the rules a store follows.
package search
