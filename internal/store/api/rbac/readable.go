package rbacstore

import "github.com/lablup/backend.ai/internal/store/common/readable"

// ReadableRefs names the SQL expressions of ReadableSQL.
type ReadableRefs = readable.Refs

// ReadableSQL is the condition that the user holds the bit on the entity, for a statement that
// filters rows by it (readable.SQL).
func ReadableSQL(r ReadableRefs) string { return readable.SQL(r) }
