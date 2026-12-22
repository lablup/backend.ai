// Package export holds what the CSV export of the rows of a search shares: the encoding, the
// types a store streams the rows with, and the summary the audit entry of an export names. It
// does not open a transaction or run SQL. It imports the standard library and `github.com/google/uuid` only.
package export
