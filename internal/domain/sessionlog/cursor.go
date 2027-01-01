package sessionlog

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"time"

	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/logquery"
)

// Positions is how far each data source of a query was read.
type Positions map[datasourceentity.DataSourceID]logquery.Position

// cursor is what the text of a cursor holds.
type cursor struct {
	// Conditions is the hash of the conditions of the query the cursor is of.
	Conditions []byte    `json:"c"`
	Positions  Positions `json:"p"`
}

// EncodeCursor returns the cursor of a query of scope and in that was read as far as p.
func EncodeCursor(scope Scope, in Input, p Positions) (string, error) {
	hash, err := conditionsHash(scope, in)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(cursor{Conditions: hash, Positions: p})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// DecodeCursor returns the positions of the cursor of in, nil when it has none. A text that is
// no cursor, and a cursor of a query with another scope, time range, kernels, stream, contained
// text or order, is InvalidInput. The number of lines may change between the pages.
func DecodeCursor(scope Scope, in Input) (Positions, error) {
	if in.Cursor == "" {
		return nil, nil
	}
	invalid := Invalid("the cursor is not valid")
	b, err := base64.RawURLEncoding.DecodeString(in.Cursor)
	if err != nil {
		return nil, invalid
	}
	var c cursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, invalid
	}
	hash, err := conditionsHash(scope, in)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(c.Conditions, hash) {
		return nil, Invalid("the cursor is of a query with other conditions")
	}
	return c.Positions, nil
}

// conditionsHash is equal for two queries that read the same lines in the same order.
func conditionsHash(scope Scope, in Input) ([]byte, error) {
	f := in.Filter
	kernels := make([]string, len(f.Kernels))
	for i, id := range f.Kernels {
		kernels[i] = id.String()
	}
	slices.Sort(kernels)
	b, err := json.Marshal(struct {
		Scope        Scope
		Since, Until *time.Time
		Kernels      []string
		Stream       logquery.Stream
		Contains     []byte
		Order        logquery.Order
	}{
		Scope: scope, Since: utc(f.Since), Until: utc(f.Until), Kernels: slices.Compact(kernels),
		// Bytes, as JSON replaces the bytes of a string that are not UTF-8.
		Stream: f.Stream, Contains: []byte(f.Contains), Order: in.order(),
	})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}

// utc returns t in UTC, so that one instant sent in two zones is one condition.
func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	out := t.UTC()
	return &out
}
