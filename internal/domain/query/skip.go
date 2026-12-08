package query

// Skip names the parts of a search answer the caller does not read, so the search does
// not read them. The zero value reads every part. A GraphQL search sets it from the
// selection of the request; a REST search leaves it zero.
type Skip struct {
	// Total skips the count of an offset search.
	Total bool
	// Items skips the rows. A cursor search still reads the cursors and the row past the
	// page unless Cursors is skipped too.
	Items bool
	// Cursors is the part of the answer the caller does not read besides the rows: the
	// cursors and whether a row follows the page. Skipped alone it saves no read; with Items
	// it runs no statement.
	Cursors bool
}
