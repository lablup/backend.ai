// Package query holds the page, order, result and filter types of a search.
package query

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// DefaultLimit is the page size of an offset page that gives no limit.
const DefaultLimit = 10

// Errors of a page.
var (
	ErrPageMixed     = errors.New("offset arguments and cursor arguments cannot be mixed")
	ErrPageNegative  = errors.New("page arguments must not be negative")
	ErrPageDirection = errors.New("first and last cannot be given together")
	ErrCursorInvalid = errors.New("invalid cursor")
)

// PageMode is the paging mode a Page selects.
type PageMode int

// The paging modes.
const (
	ModeOffset PageMode = iota
	ModeCursor
)

// Page holds the paging arguments of a request. Limit and Offset select the
// offset mode. First, After, Last and Before select the cursor mode. A request
// gives arguments of one mode.
type Page struct {
	Limit  *int
	Offset *int

	First  *int
	After  *string
	Last   *int
	Before *string
}

// Mode returns the cursor mode when a cursor argument is given and the offset mode otherwise.
func (p Page) Mode() PageMode {
	if p.First != nil || p.After != nil || p.Last != nil || p.Before != nil {
		return ModeCursor
	}
	return ModeOffset
}

// Validate rejects a mix of offset and cursor arguments, a negative count and
// first with last.
func (p Page) Validate() error {
	offset := p.Limit != nil || p.Offset != nil
	cursor := p.Mode() == ModeCursor
	if offset && cursor {
		return ErrPageMixed
	}
	for _, n := range []*int{p.Limit, p.Offset, p.First, p.Last} {
		if n != nil && *n < 0 {
			return ErrPageNegative
		}
	}
	if p.First != nil && p.Last != nil {
		return ErrPageDirection
	}
	return nil
}

// EffectiveLimit returns the number of rows to read: Limit (DefaultLimit when
// absent) in the offset mode, First or Last in the cursor mode (DefaultLimit
// when neither is given).
func (p Page) EffectiveLimit() int {
	switch {
	case p.Limit != nil:
		return *p.Limit
	case p.First != nil:
		return *p.First
	case p.Last != nil:
		return *p.Last
	}
	return DefaultLimit
}

// EffectiveOffset returns Offset, or 0 when absent.
func (p Page) EffectiveOffset() int {
	if p.Offset != nil {
		return *p.Offset
	}
	return 0
}

const cursorPrefix = "cursor:v1:"

// EncodeCursor returns the cursor of the row with the given id: base64 of "cursor:v1:<uuid>".
func EncodeCursor(id uuid.UUID) string {
	return base64.StdEncoding.EncodeToString([]byte(cursorPrefix + id.String()))
}

// DecodeCursor returns the id in a cursor made by EncodeCursor.
func DecodeCursor(cursor string) (uuid.UUID, error) {
	raw, err := base64.StdEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %w", ErrCursorInvalid, err)
	}
	rest, ok := strings.CutPrefix(string(raw), cursorPrefix)
	if !ok {
		return uuid.Nil, ErrCursorInvalid
	}
	id, err := uuid.Parse(rest)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %w", ErrCursorInvalid, err)
	}
	return id, nil
}
