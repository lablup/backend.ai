package export

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Encoding is the encoding of the CSV output.
type Encoding string

// The encodings.
const (
	// EncodingUTF8 is UTF-8 with no byte order mark.
	EncodingUTF8 Encoding = "utf-8"
	// EncodingUTF8BOM is UTF-8 with the byte order mark that a spreadsheet application reads
	// as the sign of UTF-8.
	EncodingUTF8BOM Encoding = "utf-8-bom"
)

// ParseEncoding returns the encoding of a request value; an empty value is EncodingUTF8.
func ParseEncoding(s string) (Encoding, error) {
	switch Encoding(s) {
	case "", EncodingUTF8:
		return EncodingUTF8, nil
	case EncodingUTF8BOM:
		return EncodingUTF8BOM, nil
	}
	return "", fmt.Errorf("unknown encoding %q", s)
}

// Rows is the rows of an export in the order of the search. Next returns false at the end and
// on an error, which Err returns. Close ends the read; it is called once, whatever Next returned.
type Rows[T any] interface {
	Next() bool
	Item() T
	Err() error
	Close()
}

// Stream is an export read the store prepared in its transaction: the number of rows the filter
// matches and the iteration of them. Rows opens the iteration, limited to limit rows when limit is
// above zero.
type Stream[T any] interface {
	Total() int
	Rows(ctx context.Context, limit int) (Rows[T], error)
}

// Sink receives an export. Begin is called once with the number of rows the filter matches, before
// any row; an error stops the export with nothing sent. Write is called for each row in order. End
// is called once after the last row and sends what is buffered; the audit entry of the export is
// recorded only when End returned nil.
type Sink[T any] interface {
	Begin(total int) error
	Write(item T) error
	End() error
}

// Request is what the audit entry of an export names beyond the actor and the scope.
type Request struct {
	// Fields are the exported columns in the order of the header.
	Fields []string
	// Limit is the number of rows the request limits the output to; zero means none.
	Limit int
	// Filter is the conditions the filter of the search sets, from Conditions.
	Filter string
}

// summaryMax is the number of bytes of the filter in the description of an audit entry.
const summaryMax = 512

// Summary describes the request for the description of an audit entry: the fields, the limit and
// the conditions the filter sets.
func (r Request) Summary() string {
	s := fmt.Sprintf("fields=%v", r.Fields)
	if r.Limit > 0 {
		s += fmt.Sprintf(", limit=%d", r.Limit)
	}
	if r.Filter != "" {
		s += ", filter=" + r.Filter
	}
	return s
}

// Conditions returns the JSON of the conditions a filter sets, with the unset ones left out, or an
// empty string for a filter that sets none. The text is cut at summaryMax bytes.
func Conditions[F any](filter F) string {
	raw, err := json.Marshal(filter)
	if err != nil {
		return ""
	}
	out, ok := prune(raw)
	if !ok {
		return ""
	}
	if len(out) > summaryMax {
		return strings.ToValidUTF8(string(out[:summaryMax]), "") + "..."
	}
	return string(out)
}

// prune removes the null values, the empty objects and the empty lists from a JSON value, and
// reports false for a value that is left empty.
func prune(raw json.RawMessage) (json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	switch {
	case len(raw) == 0 || string(raw) == "null":
		return nil, false
	case raw[0] == '{':
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return raw, true
		}
		for k, v := range fields {
			if p, ok := prune(v); ok {
				fields[k] = p
			} else {
				delete(fields, k)
			}
		}
		if len(fields) == 0 {
			return nil, false
		}
		out, err := json.Marshal(fields)
		return out, err == nil
	case raw[0] == '[':
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return raw, true
		}
		kept := make([]json.RawMessage, 0, len(items))
		for _, v := range items {
			if p, ok := prune(v); ok {
				kept = append(kept, p)
			}
		}
		if len(kept) == 0 {
			return nil, false
		}
		out, err := json.Marshal(kept)
		return out, err == nil
	}
	return raw, true
}

// Empty is a stream of no row, for an export whose scope holds nothing.
func Empty[T any]() Stream[T] { return emptyStream[T]{} }

type emptyStream[T any] struct{}

func (emptyStream[T]) Total() int { return 0 }

func (emptyStream[T]) Rows(context.Context, int) (Rows[T], error) { return emptyRows[T]{}, nil }

type emptyRows[T any] struct{}

func (emptyRows[T]) Next() bool { return false }
func (emptyRows[T]) Item() T    { var zero T; return zero }
func (emptyRows[T]) Err() error { return nil }
func (emptyRows[T]) Close()     {}
