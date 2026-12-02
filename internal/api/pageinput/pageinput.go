package pageinput

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Domain is the errcode domain of a page argument error.
const Domain errcode.ErrorDomain = "pagination"

// Args are the page arguments of a request: the REST search body fields and the
// GraphQL field arguments. Limit and Offset are the offset form; First, After, Last
// and Before are the cursor form.
type Args struct {
	Limit  *int    `json:"limit,omitempty"`
	Offset *int    `json:"offset,omitempty"`
	First  *int    `json:"first,omitempty"`
	After  *string `json:"after,omitempty"`
	Last   *int    `json:"last,omitempty"`
	Before *string `json:"before,omitempty"`
}

// Page converts the arguments to a query.Page. It rejects a mix of the two forms, a
// negative count, first with last and a cursor that is not "cursor:v1:<uuid>". The
// error is an errcode.InvalidInput that wraps the query error.
func (a Args) Page() (query.Page, error) {
	p := query.Page{
		Limit:  a.Limit,
		Offset: a.Offset,
		First:  a.First,
		After:  a.After,
		Last:   a.Last,
		Before: a.Before,
	}
	if err := p.Validate(); err != nil {
		return query.Page{}, invalid(err)
	}
	for _, c := range []*string{a.After, a.Before} {
		if c == nil {
			continue
		}
		if _, err := query.DecodeCursor(*c); err != nil {
			return query.Page{}, invalid(err)
		}
	}
	return p, nil
}

func invalid(cause error) error {
	return errcode.NewSystem(Domain, errcode.Search, errcode.InvalidInput).WithMsg(cause.Error()).Wrap(cause)
}
