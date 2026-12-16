package rolestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListByRole reads one page of the relations under each role of in.Roles in one statement: the
// filter and the page apply to each role on its own. The permission is READ of each role, and a
// role the acting user may not read is in Failed with Forbidden.
func (u *UserStore) ListByRole(ctx context.Context, in role.UserListInput) (role.UserLists, error) {
	return pipeline.ReadNested(ctx, u.s.std.Pipeline, userListRead{s: u.s, in: in})
}

// userListRead is the read of UserStore.ListByRole.
type userListRead struct {
	s  *Store
	in role.UserListInput
}

func (userListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: role.ListUsersOperation()}
}

func (userListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r userListRead) Parents() []entity.RoleID { return r.in.Roles }

// Targets is empty: the read of the relations of a role needs the READ of the role alone.
func (userListRead) Targets(context.Context, pgx.Tx, []entity.RoleID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r userListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.RoleID, _ pipeline.Readable) ([]role.UserList, error) {
	q, err := r.s.userQuery(role.UserSearchInput{Filter: r.in.Filter, Order: r.in.Order, Page: r.in.Page, Skip: r.in.Skip})
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, r.s.userSearcher, tx, search.Partition[role.RoleUser, entity.RoleID]{
		Parents:   parents,
		Column:    schema.RoleUserRelationsRoleID,
		Query:     q,
		ParentKey: roleUserRole{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]role.UserList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[role.RoleUser]{Items: []role.RoleUser{}}
		}
		out[i] = role.UserList{RoleID: p, Page: page}
	}
	return out, nil
}

// roleUserRole names the role of a relation row of a partitioned search.
type roleUserRole struct{}

func (roleUserRole) ParentOf(v role.RoleUser) entity.RoleID { return v.RoleID }
