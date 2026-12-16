package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	rolesrest "github.com/lablup/backend.ai/internal/api/rest/roles"
	"github.com/lablup/backend.ai/internal/api/roleapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rolestore "github.com/lablup/backend.ai/internal/store/api/role"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// roleSlot is the slot of the Role (REST tag roles). It holds the role store and the store of
// the relation of roles and users.
type roleSlot struct {
	emptySlot
	store *rolestore.Store
}

func (s *roleSlot) build(d storeDeps) error {
	st, err := rolestore.New(rolestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *roleSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	rolesrest.Mount(mux, baseURL, roleapi.Stores{Roles: s.store, Users: s.store.Users()}, v)
}

func (s *roleSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the role store is not built")
	}
	r.UseRoles(s.store, s.store.Users())
	return nil
}
