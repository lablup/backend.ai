// Package retentionsweep holds the result of one delete of the retention sweep that the job of
// the worker and its store exchange. It runs no SQL.
package retentionsweep

// Result is what one batch delete of a category did.
type Result struct {
	// Supported is false for a category the sweep does not delete yet; nothing was deleted.
	Supported bool
	// Deleted is the number of rows deleted in all the tables of the batch.
	Deleted int
	// More is true when rows past the retention period may be left, so another batch is due.
	More bool
	// Complete is true when the category is deleted whole, every table of it. Only then does a
	// sweep that ends without More record last_swept_at.
	Complete bool
}
