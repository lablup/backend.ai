// Package query holds the page, order, result and filter types of a search.
package query

import "errors"

// DefaultLimit is the page size of a page that gives no limit.
const DefaultLimit = 10

// ErrPageNegative is returned for a negative limit or offset.
var ErrPageNegative = errors.New("page arguments must not be negative")

// Page holds the paging arguments of a request.
type Page struct {
	Limit  *int
	Offset *int
}

// Validate rejects a negative limit or offset.
func (p Page) Validate() error {
	for _, n := range []*int{p.Limit, p.Offset} {
		if n != nil && *n < 0 {
			return ErrPageNegative
		}
	}
	return nil
}

// EffectiveLimit returns Limit, or DefaultLimit when absent.
func (p Page) EffectiveLimit() int {
	if p.Limit != nil {
		return *p.Limit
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
