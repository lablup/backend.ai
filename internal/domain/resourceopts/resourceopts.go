package resourceopts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// ParseSize reads a binary size: a number of bytes, or a decimal number with one of the
// suffixes k, m, g, t, p (1024 based, with an optional trailing b or ib, case insensitive). The
// size is positive and a whole number of bytes that fits an int64.
func ParseSize(expr string) (int64, error) {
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
		return 0, errors.New("the size " + expr + " is not a positive size")
	}
	n.Mul(n, new(big.Rat).SetInt64(unit))
	if !n.IsInt() || !n.Num().IsInt64() {
		return 0, errors.New("the size " + expr + " is not a whole number of bytes")
	}
	return n.Num().Int64(), nil
}

// Shmem reads the resource options of a revision: empty or `null` is none, else an object whose
// only key is shmem, a size as text or as a number of bytes. It returns the shared memory in
// bytes, or nil when the options give none.
func Shmem(raw []byte) (*int64, error) {
	n, err := StoredShmem(raw)
	if err == nil && n != nil && *n == 0 {
		return nil, errors.New("the resource option shmem: the size 0 is not a positive size")
	}
	return n, err
}

// StoredShmem is Shmem of the options a complete revision stores: it also takes the text "0",
// the shared memory of 0 a session profile may set.
func StoredShmem(raw []byte) (*int64, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" {
		return nil, nil
	}
	var opts map[string]json.RawMessage
	if err := json.Unmarshal(t, &opts); err != nil || opts == nil {
		return nil, errors.New("the resource options are not an object")
	}
	for k := range opts {
		if k != "shmem" {
			return nil, fmt.Errorf("the resource option %s is not known", k)
		}
	}
	v, ok := opts["shmem"]
	if !ok {
		return nil, nil
	}
	var expr json.Number
	if err := json.Unmarshal(v, &expr); err != nil {
		var text string
		if err := json.Unmarshal(v, &text); err != nil {
			return nil, errors.New("the resource option shmem is not a size")
		}
		expr = json.Number(text)
	}
	if string(v) == `"0"` {
		return new(int64), nil
	}
	n, err := ParseSize(expr.String())
	if err != nil {
		return nil, fmt.Errorf("the resource option shmem: %w", err)
	}
	return &n, nil
}
