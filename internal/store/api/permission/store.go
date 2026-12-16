package permissionstore

import (
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/permission/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store runs the operations of the permissions of a role. Build it with New.
type Store struct {
	env      pipeline.Env
	reader   *rbacstore.Reader
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[permission.Permission]
	orders   search.OrderMap[permission.OrderField]
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("permission store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("permission store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("permission store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("permission store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.Permissions,
		Entity: role.Type(),
		Key:    []schema.AnyCol{schema.PermissionsID},
		Scopes: map[entity.Type]schema.AnyCol{role.Type(): schema.PermissionsRoleID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		reader:   rbacstore.NewReader(),
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[permission.OrderField]{
			permission.OrderCreatedAt: search.Col(schema.PermissionsID),
		},
	}, nil
}

func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.PermissionsID, schema.PermissionsRoleID, schema.PermissionsEntityType,
		schema.PermissionsPermission, schema.PermissionsAllFields, schema.PermissionsCreatedAt,
	}
}

// scanner reads a row of permissions. The field paths are read after the page.
type scanner struct{}

func (scanner) Scan(r search.Row) (permission.Permission, error) {
	var out permission.Permission
	var bit int16
	if err := r.Scan(&out.ID, &out.RoleID, &out.EntityType, &bit, &out.AllFields, &out.CreatedAt); err != nil {
		return permission.Permission{}, err
	}
	out.Bit = permission.Bit(bit)
	return out, nil
}

func toPermission(r sqlgen.Permission) permission.Permission {
	return permission.Permission{
		ID: r.ID, RoleID: r.RoleID, EntityType: r.EntityType, Bit: permission.Bit(r.Permission),
		AllFields: r.AllFields, CreatedAt: r.CreatedAt.Time,
	}
}

func ids(in []permission.Permission) []uuid.UUID {
	out := make([]uuid.UUID, len(in))
	for i, p := range in {
		out[i] = p.ID
	}
	return out
}
