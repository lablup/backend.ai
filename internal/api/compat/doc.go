// Package compat holds the conversions that keep the Relay clients working: the
// Relay global id. The cursor format (base64 of "cursor:v1:<uuid>") is
// query.EncodeCursor and query.DecodeCursor; pageinput checks a cursor with it.
// It imports internal/domain/entity and internal/domain/query.
package compat
