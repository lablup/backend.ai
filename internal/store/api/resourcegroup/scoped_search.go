package resourcegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/resourcegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// ScopedSearch searches the resource groups related to at least one of the scopes: the
// domains, projects and users named. A resource group of a relation of a scope is in the
// answer; an assignment alone does not put it there. The permission is asked of each scope
// (the bit for the resource group type in the scope), and one refused scope refuses the whole
// request. It reads from the standby when the standby replayed the write positions of the
// request and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scopes []resourcegroup.Scope, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, scopes: scopes, in: in})
}

// ListUnder reads the resource groups of one domain, project or user, the list field under a
// parent. The gate is the one of ScopedSearch, but a parent in which the acting user lacks the
// bit has an empty page, not an error. It reads from the standby when the standby replayed the
// write positions of the request and records no audit entry.
func (s *Store) ListUnder(ctx context.Context, scope resourcegroup.Scope, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error) {
	return pipeline.ReadUnder(ctx, s.std.Pipeline, pipeline.Under{Op: resourcegroup.ScopedSearchOperation(), Parents: []entity.RuntimeID{scope.Runtime()}}, scopedSearchRead{s: s, scopes: []resourcegroup.Scope{scope}, in: in})
}

// scopedSearchRead is the read of Store.ScopedSearch.
type scopedSearchRead struct {
	s      *Store
	scopes []resourcegroup.Scope
	in     resourcegroup.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: resourcegroup.ScopedSearchOperation(), Scopes: ids}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[resourcegroup.ResourceGroup], error) {
	related, err := r.s.readableRelated(ctx, tx, g.Scopes, r.in.Filter)
	if err != nil {
		return query.Result[resourcegroup.ResourceGroup]{}, err
	}
	q, err := r.s.rows.searchQuery(r.in, related)
	if err != nil {
		return query.Result[resourcegroup.ResourceGroup]{}, err
	}
	res, err := r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
	if err != nil {
		return query.Result[resourcegroup.ResourceGroup]{}, err
	}
	return res, r.s.rows.Fill(ctx, tx, res.Items)
}

// readableRelated reads the domains, projects, users, sessions and deployments of the resource
// groups of the scopes that the acting user may read, when the filter reads them. The acting user who passes every
// decision reads all of them, and the filter is not limited.
func (s *Store) readableRelated(ctx context.Context, tx pgx.Tx, scopes []entity.RuntimeID, f resourcegroup.Filter) (readableRelated, error) {
	if !readsDomains(f) && !readsProjects(f) && !readsUsers(f) && !readsSessions(f) && !readsDeployments(f) {
		return readableRelated{}, nil
	}
	op := resourcegroup.FilterRelatedOperation()
	all, err := s.std.Pipeline.Gate.Unrestricted(ctx, op.Operation)
	if err != nil || all {
		return readableRelated{}, err
	}
	arg := sqlgen.ListSessionIDsOfScopedGroupsParams{DomainIds: []uuid.UUID{}, ProjectIds: []uuid.UUID{}, UserIds: []uuid.UUID{}}
	for _, sc := range scopes {
		switch sc.Type {
		case entity.DomainKind{}.Type():
			arg.DomainIds = append(arg.DomainIds, sc.UUID)
		case entity.ProjectKind{}.Type():
			arg.ProjectIds = append(arg.ProjectIds, sc.UUID)
		case entity.UserKind{}.Type():
			arg.UserIds = append(arg.UserIds, sc.UUID)
		}
	}
	gate := relatedGate{s: s, op: op}
	out := readableRelated{limited: true}
	if readsDomains(f) {
		ids, err := s.q.ListDomainIDsOfScopedGroups(ctx, tx, sqlgen.ListDomainIDsOfScopedGroupsParams(arg))
		if err != nil {
			return readableRelated{}, db.TranslateError(err, resourcegroup.Type(), errcode.Search)
		}
		if out.domains, err = readable[entity.DomainKind](ctx, tx, gate, ids); err != nil {
			return readableRelated{}, err
		}
	}
	if readsProjects(f) {
		ids, err := s.q.ListProjectIDsOfScopedGroups(ctx, tx, sqlgen.ListProjectIDsOfScopedGroupsParams(arg))
		if err != nil {
			return readableRelated{}, db.TranslateError(err, resourcegroup.Type(), errcode.Search)
		}
		if out.projects, err = readable[entity.ProjectKind](ctx, tx, gate, ids); err != nil {
			return readableRelated{}, err
		}
	}
	if readsUsers(f) {
		ids, err := s.q.ListUserIDsOfScopedGroups(ctx, tx, sqlgen.ListUserIDsOfScopedGroupsParams(arg))
		if err != nil {
			return readableRelated{}, db.TranslateError(err, resourcegroup.Type(), errcode.Search)
		}
		if out.users, err = readable[entity.UserKind](ctx, tx, gate, ids); err != nil {
			return readableRelated{}, err
		}
	}
	if readsSessions(f) {
		ids, err := s.q.ListSessionIDsOfScopedGroups(ctx, tx, arg)
		if err != nil {
			return readableRelated{}, db.TranslateError(err, resourcegroup.Type(), errcode.Search)
		}
		if out.sessions, err = readable[entity.SessionKind](ctx, tx, gate, ids); err != nil {
			return readableRelated{}, err
		}
	}
	if readsDeployments(f) {
		ids, err := s.q.ListDeploymentIDsOfScopedGroups(ctx, tx, sqlgen.ListDeploymentIDsOfScopedGroupsParams(arg))
		if err != nil {
			return readableRelated{}, db.TranslateError(err, resourcegroup.Type(), errcode.Search)
		}
		if out.deployments, err = readable[entity.DeploymentKind](ctx, tx, gate, ids); err != nil {
			return readableRelated{}, err
		}
	}
	return out, nil
}

// relatedGate is the decision of the READ of the related rows.
type relatedGate struct {
	s  *Store
	op rbac.BulkOp
}

// readable returns the ids the acting user may read. The gate decides each of them.
func readable[K entity.Kind](ctx context.Context, tx pgx.Tx, g relatedGate, ids []entity.ID[K]) ([]entity.ID[K], error) {
	if len(ids) == 0 {
		return ids, nil
	}
	targets := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		targets[i] = id.Runtime()
	}
	decision, err := g.s.std.Pipeline.Gate.Bulk(ctx, tx, g.op, targets)
	if err != nil {
		return nil, err
	}
	out := make([]entity.ID[K], 0, len(decision.Allowed))
	for _, rt := range decision.Allowed {
		id, err := entity.As[K](rt)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// readsDomains tells whether the filter, nested filters included, has a filter on the domains.
func readsDomains(f resourcegroup.Filter) bool {
	return f.Domains != nil || anyFilter(f, readsDomains)
}

// readsProjects tells whether the filter, nested filters included, has a filter on the projects.
func readsProjects(f resourcegroup.Filter) bool {
	return f.Projects != nil || anyFilter(f, readsProjects)
}

// readsUsers tells whether the filter, nested filters included, has a filter on the users.
func readsUsers(f resourcegroup.Filter) bool {
	return f.Users != nil || anyFilter(f, readsUsers)
}

// readsSessions tells whether the filter, nested filters included, has a filter on the sessions.
func readsSessions(f resourcegroup.Filter) bool {
	return f.Sessions != nil || anyFilter(f, readsSessions)
}

// readsDeployments tells whether the filter, nested filters included, has a filter on the
// deployments.
func readsDeployments(f resourcegroup.Filter) bool {
	return f.Deployments != nil || anyFilter(f, readsDeployments)
}

func anyFilter(f resourcegroup.Filter, is func(resourcegroup.Filter) bool) bool {
	for _, list := range [][]resourcegroup.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if is(n) {
				return true
			}
		}
	}
	return false
}
