package session

import (
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// ParseSize reads a binary size: a number of bytes, or a decimal number with one of the
// suffixes k, m, g, t, p (1024 based, with an optional trailing b or ib, case insensitive).
func ParseSize(op errcode.Operation, expr string) (int64, error) {
	n, err := resourceopts.ParseSize(expr)
	if err != nil {
		return 0, invalid(op, err.Error())
	}
	return n, nil
}

// FormatSize writes a size of bytes with the largest unit that divides it: 1073741824 is
// 1g, 1000 is 1000.
func FormatSize(n int64) string {
	units := "kmgtp"
	out := strconv.FormatInt(n, 10)
	for i := len(units) - 1; i >= 0; i-- {
		if u := int64(1) << (10 * (i + 1)); n >= u && n%u == 0 {
			return strconv.FormatInt(n/u, 10) + string(units[i])
		}
	}
	return out
}

// SizeBytes writes a size as a decimal string of bytes.
func SizeBytes(n int64) string { return strconv.FormatInt(n, 10) }
