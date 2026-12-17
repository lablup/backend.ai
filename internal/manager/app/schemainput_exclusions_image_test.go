package app

// imageExclusions lists the fields of the Image filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the installed images take no filter or order
func imageExclusions() []string {
	return []string{
		"rest ImageFilter",
		"rest ImageOrderBy",
	}
}
