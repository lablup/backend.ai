package search

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/query"
)

const cursorPrefix = "cursor:v2:"

// cursorBody is the content of a cursor: the hash of the order it was made for and the
// text of the key columns of the row, the id last.
type cursorBody struct {
	Order string   `json:"o"`
	Keys  []string `json:"k"`
}

// orderHash identifies the keys of an order, so a cursor of another order is rejected.
func orderHash(keys []OrderBy) string {
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(string(k.Ref.Table) + "." + string(k.Ref.Column) + ":" + strconv.Itoa(int(k.Direction)) + ";")
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:])[:12]
}

func encodeCursor(hash string, texts []string) string {
	raw, err := json.Marshal(cursorBody{Order: hash, Keys: texts})
	if err != nil {
		// A struct of strings always marshals.
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString([]byte(cursorPrefix + string(raw)))
}

func (s *Spec) decodeCursor(cursor, hash string, keys int) ([]string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, s.invalid("%v: %v", query.ErrCursorInvalid, err)
	}
	rest, ok := strings.CutPrefix(string(raw), cursorPrefix)
	if !ok {
		return nil, s.invalid("%v", query.ErrCursorInvalid)
	}
	var body cursorBody
	if err := json.Unmarshal([]byte(rest), &body); err != nil {
		return nil, s.invalid("%v: %v", query.ErrCursorInvalid, err)
	}
	if body.Order != hash || len(body.Keys) != keys {
		return nil, s.invalid("the cursor was made for another order")
	}
	return body.Keys, nil
}
