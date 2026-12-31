package entitysharestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func (s *Store) searchQuery(in entityshare.SearchInput, scope search.Cond) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	where := search.And(filterCond(in.Filter), scope)
	return search.Query{Where: where, Order: order, Page: in.Page, Columns: columns(), Skip: in.Skip}, nil
}

// Get reads one share. The gate is the READ of the share, which its target owns.
func (s *Store) Get(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

type getRead struct {
	s  *Store
	id entity.EntityShareID
}

func (r getRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: entityshare.GetOperation(), ID: r.id.Runtime()}
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (entityshare.EntityShare, error) {
	row, err := r.s.q.GetEntityShare(ctx, tx, r.id)
	if err != nil {
		return entityshare.EntityShare{}, db.TranslateError(err, entityshare.Type(), errcode.Read)
	}
	return r.s.named(ctx, tx, shareOf(row))
}

// ScopedSearch reads one page of the shares of the scope by offset. The gate is the READ of
// the shares in every scope the input names.
func (s *Store) ScopedSearch(ctx context.Context, in entityshare.ScopedSearchInput) (query.Result[entityshare.EntityShare], error) {
	if err := in.Scope.Validate(); err != nil {
		return query.Result[entityshare.EntityShare]{}, err
	}
	return pipeline.Read(ctx, s.env, scopedRead{s: s, in: in})
}

type scopedRead struct {
	s  *Store
	in entityshare.ScopedSearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: entityshare.ScopedSearchOperation(), Scopes: r.in.Scope.Runtimes()}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[entityshare.EntityShare], error) {
	q, err := r.s.searchQuery(r.in.SearchInput, scopeCond(r.in.Scope))
	if err != nil {
		return query.Result[entityshare.EntityShare]{}, err
	}
	return r.s.namedPage(ctx, tx, q)
}

// scopeCond is the OR of the conditions the scope names.
func scopeCond(sc entityshare.Scope) search.Cond {
	var cs []search.Cond
	if len(sc.RecipientUsers) > 0 {
		cs = append(cs, recipientCond(entity.UserKind{}.Type(), ids(sc.RecipientUsers)))
	}
	if len(sc.RecipientProjects) > 0 {
		cs = append(cs, recipientCond(entity.ProjectKind{}.Type(), ids(sc.RecipientProjects)))
	}
	if len(sc.Sharers) > 0 {
		cs = append(cs, search.Or(eqs(schema.EntitySharesSharerUserID, sc.Sharers)...))
	}
	for _, t := range sc.Targets {
		cs = append(cs, search.And(
			search.Eq(schema.EntitySharesTargetEntityType, string(t.Type)),
			search.Eq(schema.EntitySharesTargetEntityID, t.UUID),
		))
	}
	return search.Or(cs...)
}

func ids[K entity.Kind](list []entity.ID[K]) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, id := range list {
		out[i] = id.UUID()
	}
	return out
}

func recipientCond(typ entity.Type, list []uuid.UUID) search.Cond {
	return search.And(
		search.Eq(schema.EntitySharesRecipientEntityType, string(typ)),
		search.Or(eqs(schema.EntitySharesRecipientEntityID, list)...),
	)
}

// MySearch reads one page of the shares the acting user offered, received, or both. A share to
// the email address of the user, in any letter case, that names no recipient counts as
// received. The gate is the READ of the user.
func (s *Store) MySearch(ctx context.Context, in entityshare.MySearchInput) (query.Result[entityshare.EntityShare], error) {
	u, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[entityshare.EntityShare]{}, errcode.NewEntity(entityshare.Type(), errcode.Search, errcode.Unauthorized).WithMsg("no acting user")
	}
	return pipeline.Read(ctx, s.env, myRead{s: s, in: in, user: u.ID})
}

type myRead struct {
	s    *Store
	in   entityshare.MySearchInput
	user entity.UserID
}

func (r myRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: entityshare.MySearchOperation(), ID: r.user.Runtime()}
}

func (myRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r myRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[entityshare.EntityShare], error) {
	sides := r.in.Sides
	if len(sides) == 0 {
		sides = []entityshare.Side{entityshare.SideRecipient, entityshare.SideSharer}
	}
	var cs []search.Cond
	for _, side := range sides {
		switch side {
		case entityshare.SideSharer:
			cs = append(cs, search.Eq(schema.EntitySharesSharerUserID, r.user))
		case entityshare.SideRecipient:
			cs = append(cs, recipientCond(entity.UserKind{}.Type(), []uuid.UUID{r.user.UUID()}))
			email, err := r.s.q.SelectUserEmail(ctx, tx, r.user)
			if err != nil {
				return query.Result[entityshare.EntityShare]{}, db.TranslateError(err, entityshare.Type(), errcode.Search)
			}
			cs = append(cs, search.And(
				search.IsNull(schema.EntitySharesRecipientEntityType),
				search.Match(schema.EntitySharesRecipientEmail, query.StringFilter{IIn: []string{email}}),
			))
		default:
			return query.Result[entityshare.EntityShare]{}, errcode.NewEntity(entityshare.Type(), errcode.Search, errcode.InvalidInput).WithMsg("unknown side " + string(side))
		}
	}
	q, err := r.s.searchQuery(r.in.SearchInput, search.Or(cs...))
	if err != nil {
		return query.Result[entityshare.EntityShare]{}, err
	}
	return r.s.namedPage(ctx, tx, q)
}
