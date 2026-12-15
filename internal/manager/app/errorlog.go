package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	errorlogsrest "github.com/lablup/backend.ai/internal/api/rest/errorlogs"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	errorlogstore "github.com/lablup/backend.ai/internal/store/api/errorlog"
)

// errorLogSlot is the slot of the error log (REST tag errorlogs).
type errorLogSlot struct {
	emptySlot
	store *errorlogstore.Store
}

func (s *errorLogSlot) build(d storeDeps) error {
	store, err := errorlogstore.New(errorlogstore.Deps{Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *errorLogSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	errorlogsrest.Mount(mux, baseURL, s.store, v)
}

func (s *errorLogSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the error log store is not built")
	}
	r.UseErrorLogs(s.store)
	return nil
}
