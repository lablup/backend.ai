package postgres

import (
	"fmt"
	"strconv"
	"strings"
)

// LSN is a WAL position, the 64-bit value PostgreSQL prints as `X/Y`.
type LSN uint64

// ParseLSN parses the text form of a pg_lsn, two hexadecimal numbers around a slash.
func ParseLSN(s string) (LSN, error) {
	hi, lo, ok := strings.Cut(s, "/")
	if !ok {
		return 0, fmt.Errorf("parse lsn %q: no slash", s)
	}
	h, err := strconv.ParseUint(hi, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("parse lsn %q: %w", s, err)
	}
	l, err := strconv.ParseUint(lo, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("parse lsn %q: %w", s, err)
	}
	return LSN(h<<32 | l), nil
}

// String returns the text form of a pg_lsn.
func (l LSN) String() string {
	return fmt.Sprintf("%X/%X", uint64(l)>>32, uint64(l)&0xFFFFFFFF)
}

// Positions are the two write positions a read has to see: the LSN of the writes of the
// requesting user and the LSN of the last permission change.
type Positions struct {
	User       LSN
	Permission LSN
}
