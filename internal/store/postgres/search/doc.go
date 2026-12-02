// Package search is the frame of the dynamic reads of the API: admin search, scoped
// search and the aggregates a store builds from a Spec, a Cond tree and a Query. It
// imports internal/store/postgres, the generated schema constants and internal/domain/query.
//
// The frame takes a column only as a schema.Column and a value only as a bind argument.
// It rejects a scoped search without a scope, a page over the maximum, a cursor of another
// order and an empty or duplicated order. It reads the total in the same query.
// internal/AGENTS.md ("Search frame") holds the rules a store follows.
package search
