// Package search is the frame of the dynamic reads of the API: admin search, scoped
// search and the aggregates a store builds from a Spec, a Cond tree and a Query. It
// imports internal/store/postgres, the generated schema constants and internal/domain/query.
//
// The frame takes a column only as a schema.Col[T], whose table it checks, and a value of type
// T only as a bind argument.
// It rejects a scoped search without a scope, a page over the maximum, a negative limit or
// offset and an empty or duplicated order. A nullable order column sorts NULL last. It
// reads the total in the same query. search.New[T] binds a Spec and a scan function.
// internal/AGENTS.md ("Search frame") holds the rules a store follows.
package search
