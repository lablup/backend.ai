package sessionlog

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/logquery"
)

// Positions is how far each data source of a query was read.
type Positions map[datasourceentity.DataSourceID]logquery.Position

// CursorState is what a cursor carries to the next page of its query. A client can change it.
type CursorState struct {
	// Positions is how far each data source was read.
	Positions Positions `json:"p"`
	// UpperBound is the last time of the lines of the query, chosen at its first page, nil for
	// none. Every page of a newest first query reads up to it, so that a data source with no line
	// on an earlier page, and so no Position, gives no line newer than those already returned. An
	// oldest first query takes none, as it reads on the lines a running session writes. The
	// query service takes the earlier of it, the Until of the input and the limit of the ingest
	// delay.
	UpperBound *time.Time `json:"u,omitempty"`
	// Stored is the last line read of the stored output, nil for a cursor of the log stores. A
	// cursor of one is not valid for the other.
	Stored *StoredPosition `json:"k,omitempty"`
}

// StoredPosition is one line of the stored output of a kernel.
type StoredPosition struct {
	Kernel entity.KernelID `json:"k"`
	// Line is the number of the line in the output of the kernel, from 0.
	Line int `json:"n"`
}

// cursor is what the text of a cursor holds.
type cursor struct {
	// Conditions is the hash of the conditions of the query the cursor is of.
	Conditions []byte      `json:"c"`
	State      CursorState `json:"s"`
}

// EncodeCursor returns the cursor of a query of scope and in that carries state.
func EncodeCursor(scope Scope, in Input, state CursorState) (string, error) {
	hash, err := conditionsHash(scope, in)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(cursor{Conditions: hash, State: state})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// DecodeCursor returns the state of the cursor of in, the zero value when it has none. A text that is
// no cursor, and a cursor of a query with another scope, time range, kernels, replicas, stream,
// contained text or order, and a cursor whose upper bound is outside the years a query reads, is
// InvalidInput. The number of lines may change between the pages.
func DecodeCursor(scope Scope, in Input) (CursorState, error) {
	var none CursorState
	if in.Cursor == "" {
		return none, nil
	}
	invalid := Invalid("the cursor is not valid")
	b, err := base64.RawURLEncoding.DecodeString(in.Cursor)
	if err != nil {
		return none, invalid
	}
	var c cursor
	if err := json.Unmarshal(b, &c); err != nil {
		return none, invalid
	}
	hash, err := conditionsHash(scope, in)
	if err != nil {
		return none, err
	}
	if !bytes.Equal(c.Conditions, hash) {
		return none, Invalid("the cursor is of a query with other conditions")
	}
	if !storable(c.State.UpperBound) {
		return none, invalid
	}
	return c.State, nil
}

// conditionsHash is equal for two queries that read the same lines in the same order.
func conditionsHash(scope Scope, in Input) ([]byte, error) {
	f := in.Filter
	kernels := make([]string, len(f.Kernels))
	for i, id := range f.Kernels {
		kernels[i] = id.String()
	}
	slices.Sort(kernels)
	var replicas []string
	for _, id := range in.Replicas {
		replicas = append(replicas, id.String())
	}
	slices.Sort(replicas)
	b, err := json.Marshal(struct {
		Scope        Scope
		Since, Until *time.Time
		Kernels      []string
		Stream       logquery.Stream
		Contains     []byte
		Order        logquery.Order
		// Left out when empty, so that a cursor made before it stays valid.
		Replicas []string `json:",omitempty"`
	}{
		Scope: scope, Since: utc(f.Since), Until: utc(f.Until), Kernels: slices.Compact(kernels),
		// Bytes, as JSON replaces the bytes of a string that are not UTF-8.
		Stream: f.Stream, Contains: []byte(f.Contains), Order: in.order(), Replicas: slices.Compact(replicas),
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
