package session

import (
	"math/big"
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
