package app

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	auditlogsrest "github.com/lablup/backend.ai/internal/api/rest/auditlogs"
	"github.com/lablup/backend.ai/internal/api/validate"
	auditlogstore "github.com/lablup/backend.ai/internal/store/api/auditlog"
)

// auditLogSlot is the slot of the AuditLog (REST tag auditlogs).
type auditLogSlot struct {
	emptySlot
	store *auditlogstore.Store
}

func (s *auditLogSlot) build(d storeDeps) error {
	store, err := auditlogstore.New(auditlogstore.Deps{Pools: d.pools, Gate: d.gate, Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *auditLogSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	auditlogsrest.Mount(mux, baseURL, s.store, v)
}

func (s *auditLogSlot) connect(r *resolver.Resolver) error {
	r.UseAuditLogs(s.store)
	return nil
}
