package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	auditlogsrest "github.com/lablup/backend.ai/internal/api/rest/auditlogs"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	auditlogstore "github.com/lablup/backend.ai/internal/store/api/auditlog"
)

// auditLogSlot is the slot of the AuditLog (REST tag auditlogs).
type auditLogSlot struct {
	emptySlot
	store  *auditlogstore.Store
	export *exportapi.Exporter
}

func (s *auditLogSlot) build(d storeDeps) error {
	store, err := auditlogstore.New(auditlogstore.Deps{Pools: d.pools, Gate: d.gate, Positions: d.positions, Audit: audit.New()})
	if err != nil {
		return err
	}
	s.store, s.export = store, d.export
	return nil
}

func (s *auditLogSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	auditlogsrest.Mount(mux, baseURL, auditlogsrest.Stores{Ops: s.store, Export: s.export}, v)
}

func (s *auditLogSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the audit log store is not built")
	}
	r.UseAuditLogs(s.store)
	return nil
}
