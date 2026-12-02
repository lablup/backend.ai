package pageinput

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Domain is the errcode domain of a page argument error.
const Domain errcode.ErrorDomain = "pagination"

// Args are the page arguments of a request: the REST search body fields and the
// GraphQL field arguments.
type Args struct {
	Limit  *int `json:"limit,omitempty"`
	Offset *int `json:"offset,omitempty"`
}

// Page converts the arguments to a query.Page. It rejects a negative limit or offset
// with an errcode.InvalidInput that wraps the query error.
func (a Args) Page() (query.Page, error) {
	p := query.Page{Limit: a.Limit, Offset: a.Offset}
	if err := p.Validate(); err != nil {
		return query.Page{}, invalid(err)
	}
	return p, nil
}

func invalid(cause error) error {
	return errcode.NewSystem(Domain, errcode.Search, errcode.InvalidInput).WithMsg(cause.Error()).Wrap(cause)
}
