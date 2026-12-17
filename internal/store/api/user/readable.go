package userstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/domain/user"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// candidatePage is the number of ids one statement reads when the ids of the related rows of a
// scoped search are listed.
const candidatePage = 1000

// idScanner reads one uuid column.
type idScanner struct{}

func (idScanner) Scan(r search.Row) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.Scan(&id)
	return id, err
}

// idSearcher lists the ids of a table.
type idSearcher struct {
	searcher *search.Searcher[uuid.UUID]
	id       schema.AnyCol
}

func newIDSearcher(table schema.Table, typ entity.Type, id, createdAt schema.AnyCol) (idSearcher, error) {
	spec, err := search.NewSpec(search.SpecOptions{Table: table, Entity: typ, ID: id, CreatedAt: createdAt, MaxLimit: candidatePage})
	if err != nil {
		return idSearcher{}, err
	}
	return idSearcher{searcher: search.New[uuid.UUID](spec, idScanner{}), id: id}, nil
}

// list returns the ids of the rows that match where, page by page; a page shorter than the
// limit is the last one, so no page counts the rows.
func (s idSearcher) list(ctx context.Context, tx pgx.Tx, where search.Cond) ([]uuid.UUID, error) {
	var out []uuid.UUID
	limit := candidatePage
	for {
		offset := len(out)
		res, err := s.searcher.Global(ctx, tx, search.Query{
			Where: where, Page: query.Page{Limit: &limit, Offset: &offset}, Columns: []schema.AnyCol{s.id}, Skip: query.Skip{Total: true},
		})
		if err != nil {
			return nil, err
		}
		out = append(out, res.Items...)
		if len(res.Items) < limit {
			return out, nil
		}
	}
}

// candidates are the searchers of the rows a user relation may reach.
type candidates struct {
	projects, domains, roles idSearcher
}

func newCandidates() (candidates, error) {
	var c candidates
	var err error
	if c.projects, err = newIDSearcher(schema.Projects, project.Type(), schema.ProjectsID, schema.ProjectsCreatedAt); err != nil {
		return c, err
	}
	if c.domains, err = newIDSearcher(schema.Domains, domain.Type(), schema.DomainsID, schema.DomainsCreatedAt); err != nil {
		return c, err
	}
	c.roles, err = newIDSearcher(schema.Roles, role.Type(), schema.RolesID, schema.RolesCreatedAt)
	return c, err
}

// readRule says which rows of a relation the acting user may read: the rows of col under op,
// chosen among the ids list returns.
type readRule[K entity.Kind] struct {
	gate *rbacstore.Gate
	op   rbac.BulkOp
	col  schema.Col[entity.ID[K]]
	list func() ([]uuid.UUID, error)
}

// cond returns the condition that keeps the rows of col the acting user may read. An acting
// user that passes every decision (a superadmin, a monitor) has no limit.
func (r readRule[K]) cond(ctx context.Context, tx pgx.Tx) (search.Cond, error) {
	all, err := r.gate.Unrestricted(ctx, r.op.Operation)
	if err != nil || all {
		return search.Cond{}, err
	}
	ids, err := r.list()
	if err != nil {
		return search.Cond{}, err
	}
	targets := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		targets[i] = entity.NewID[K](id).Runtime()
	}
	decision, err := r.gate.Bulk(ctx, tx, r.op, targets)
	if err != nil {
		return search.Cond{}, err
	}
	allowed := make([]entity.ID[K], len(decision.Allowed))
	for i, id := range decision.Allowed {
		allowed[i] = entity.NewID[K](id.UUID)
	}
	return search.In(r.col, allowed), nil
}

// usesRelation reports whether the filter or a filter nested in it sets the relation that has
// reads.
func usesRelation(f user.Filter, has func(user.Filter) bool) bool {
	if has(f) {
		return true
	}
	for _, list := range [][]user.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if usesRelation(n, has) {
				return true
			}
		}
	}
	return false
}

// limitsOf returns the conditions that keep the related rows the acting user may read, for the
// relations the filter sets. scope is the condition on the users of the search: the related
// rows listed are those of the users in it. A relation the filter does not set has no limit.
func (s *Store) limitsOf(ctx context.Context, tx pgx.Tx, f user.Filter, scope search.Cond) (relationLimits, error) {
	gate := s.gate
	var lim relationLimits
	var err error
	if usesRelation(f, func(f user.Filter) bool { return f.Projects != nil }) {
		links := append(reverseProjectLinks(), search.Link{Child: schema.UsersID, Parent: schema.VirtualEntitiesEntityID, Where: scope, ID: schema.UsersID})
		lim.projects, err = readRule[entity.ProjectKind]{gate: gate, op: project.BulkGetOperation(), col: schema.ProjectsID, list: func() ([]uuid.UUID, error) {
			return s.candidates.projects.list(ctx, tx, search.Reach(links, search.Cond{}))
		}}.cond(ctx, tx)
		if err != nil {
			return lim, err
		}
	}
	if usesRelation(f, func(f user.Filter) bool { return f.Domain != nil }) {
		links := []search.Link{{Child: schema.UsersDomainID, Parent: schema.DomainsID, Where: scope, ID: schema.UsersID}}
		lim.domain, err = readRule[entity.DomainKind]{gate: gate, op: domain.BulkGetOperation(), col: schema.DomainsID, list: func() ([]uuid.UUID, error) {
			return s.candidates.domains.list(ctx, tx, search.Reach(links, search.Cond{}))
		}}.cond(ctx, tx)
		if err != nil {
			return lim, err
		}
	}
	if usesRelation(f, func(f user.Filter) bool { return f.Roles != nil }) {
		links := []search.Link{
			{Child: schema.RoleUserRelationsRoleID, Parent: schema.RolesID},
			{Child: schema.UsersID, Parent: schema.RoleUserRelationsUserID, Where: scope, ID: schema.UsersID},
		}
		lim.roles, err = readRule[entity.RoleKind]{gate: gate, op: role.BulkGetOperation(), col: schema.RoleUserRelationsRoleID, list: func() ([]uuid.UUID, error) {
			return s.candidates.roles.list(ctx, tx, search.Reach(links, search.Cond{}))
		}}.cond(ctx, tx)
		if err != nil {
			return lim, err
		}
	}
	return lim, nil
}

// reverseProjectLinks are the links from a project to the node of a user it holds, up to the
// node of the user. The link of the user follows.
func reverseProjectLinks() []search.Link {
	return []search.Link{
		{Child: schema.VirtualEntitiesEntityID, Parent: schema.ProjectsID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(project.Type()))},
		{Child: schema.EntityMembershipsVirtualEntityID, Parent: schema.VirtualEntitiesID},
		{Child: schema.VirtualEntitiesID, Parent: schema.EntityMembershipsMemberEntityID, Where: search.Eq(schema.VirtualEntitiesEntityType, string(user.Type()))},
	}
}
