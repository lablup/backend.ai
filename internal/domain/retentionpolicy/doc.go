// Package retentionpolicy holds the types and the pure rules of the retention policy entity:
// the row, the inputs of the operations and their checks, the search input and the operations
// the gate decides. The sweep that deletes the records is the worker's and is not here. It does
// not open a transaction or run SQL.
package retentionpolicy
