package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/permissionapi"
	permissionsrest "github.com/lablup/backend.ai/internal/api/rest/permissions"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	permissionstore "github.com/lablup/backend.ai/internal/store/api/permission"
	rolestore "github.com/lablup/backend.ai/internal/store/api/role"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// permissionSlot is the slot of the Permission (REST tag permissions). It holds the store of the
// permissions of a role and a role store that reads the role a replace answers with.
type permissionSlot struct {
	emptySlot
	store *permissionstore.Store
	roles *rolestore.Store
}

func (s *permissionSlot) build(d storeDeps) error {
	st, err := permissionstore.New(permissionstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	roles, err := rolestore.New(rolestore.Deps{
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
	s.store, s.roles = st, roles
	return nil
}

func (s *permissionSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	permissionsrest.Mount(mux, baseURL, permissionapi.Stores{Permissions: s.store, Roles: s.roles}, v)
}

func (s *permissionSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the permission store is not built")
	}
	r.UsePermissions(s.store)
	return nil
}
