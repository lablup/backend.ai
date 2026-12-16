package permissionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListByRole reads one page of the permissions under each role of in.Roles in one statement: the
// filter, the order, the page and the skip apply to each role on its own. The permission is READ
// of each role, and a role the acting user may not read is in Failed with Forbidden.
func (s *Store) ListByRole(ctx context.Context, in permission.RoleListInput) (permission.RoleLists, error) {
	return pipeline.ReadNested(ctx, s.env, roleListRead{s: s, in: in})
}

// roleListRead is the read of ListByRole.
type roleListRead struct {
	s  *Store
	in permission.RoleListInput
}

func (roleListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: permission.ListByRoleOperation()}
}

func (roleListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r roleListRead) Parents() []entity.RoleID { return r.in.Roles }

// Targets is empty: a permission has no end besides its role.
func (roleListRead) Targets(context.Context, pgx.Tx, []entity.RoleID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r roleListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.RoleID, _ pipeline.Readable) ([]permission.RoleList, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, r.in.Order)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, r.s.searcher, tx, search.Partition[permission.Permission, entity.RoleID]{
		Parents:   parents,
		Column:    schema.PermissionsRoleID,
		Query:     search.Query{Where: filterCond(r.in.Filter), Order: order, Page: r.in.Page, Columns: columns(), Skip: r.in.Skip},
		ParentKey: permissionRole{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]permission.RoleList, len(parents))
	var all []permission.Permission
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[permission.Permission]{Items: []permission.Permission{}}
		}
		out[i] = permission.RoleList{RoleID: p, Page: page}
		all = append(all, page.Items...)
	}
	if err := r.s.attachFields(ctx, tx, all); err != nil {
		return nil, err
	}
	for i := range out {
		copy(out[i].Page.Items, all[:len(out[i].Page.Items)])
		all = all[len(out[i].Page.Items):]
	}
	return out, nil
}

// permissionRole names the role of a permission row of a partitioned search.
type permissionRole struct{}

func (permissionRole) ParentOf(p permission.Permission) entity.RoleID { return p.RoleID }
