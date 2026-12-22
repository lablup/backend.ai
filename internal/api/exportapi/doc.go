// Package exportapi is what the REST tags with a CSV export share: the limits of the export
// (the row cap and the number of exports that run at once), the sink that writes a table as CSV
// to the response in chunks, and the response a strict handler returns. It imports internal/domain
// and the standard library only; a store implements the Source the handler gives it.
package exportapi
