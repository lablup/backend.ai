package session

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// ParseSize reads a binary size: a number of bytes, or a decimal number with one of the
// suffixes k, m, g, t, p (1024 based, with an optional trailing b or ib, case insensitive).
func ParseSize(op errcode.Operation, expr string) (int64, error) {
	s := strings.ToLower(strings.TrimSpace(expr))
	s = strings.TrimSuffix(strings.TrimSuffix(s, "b"), "i")
	unit := int64(1)
	if s != "" {
		if i := strings.IndexByte("kmgtp", s[len(s)-1]); i >= 0 {
			unit = int64(1) << (10 * (i + 1))
			s = s[:len(s)-1]
		}
	}
	n, ok := new(big.Rat).SetString(strings.TrimSpace(s))
	if !ok || n.Sign() <= 0 {
		return 0, invalid(op, "the size "+expr+" is not a positive size")
	}
	n.Mul(n, new(big.Rat).SetInt64(unit))
	if !n.IsInt() || !n.Num().IsInt64() {
		return 0, invalid(op, "the size "+expr+" is not a whole number of bytes")
	}
	return n.Num().Int64(), nil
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
