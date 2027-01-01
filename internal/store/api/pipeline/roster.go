package pipeline

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/pipeline/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// Roster writes the graph rows and the roles a user gets from a scope, in the transaction of
// the caller. It writes role_user_relations here, as Join and Leave do.
type Roster struct {
	q *sqlgen.Queries
	g *graph.Writer
}

// NewRoster returns a Roster that writes the graph rows with g.
func NewRoster(g *graph.Writer) *Roster { return &Roster{q: sqlgen.New(), g: g} }

// Enroll puts the user of l.Entity on the scope of l.Scope: a share capped to READ
// (graph.ResetShare) and the active auto_assign roles of the scope; with owner the roles of
// the presets that auto_assign_to_owner too. A user that is a member already is left as it is.
// A project takes a user it holds itself (graph.DirectMembers) as a member, so a user that only
// shares a resource group with it is enrolled. Another scope takes a user it reaches
// (graph.Reached), so a user that a project of a domain holds is a member of the domain.
// l.Entity must be a user (InvalidInput otherwise). Both nodes must exist.
func (r *Roster) Enroll(ctx context.Context, tx pgx.Tx, l graph.Link, owner bool) error {
	if l.Entity.Type != (entity.UserID{}).Runtime().Type {
		return errcode.NewEntity(l.Entity.Type, errcode.Create, errcode.InvalidInput).WithMsg("only a user is enrolled")
	}
	members := r.g.Reached
	if l.Scope.Type == (entity.ProjectKind{}).Type() {
		members = r.g.DirectMembers
	}
	found, err := members(ctx, tx, l.Scope, []entity.RuntimeID{l.Entity})
	if err != nil {
		return err
	}
	if len(found) > 0 {
		return nil
	}
	if err := r.g.ResetShare(ctx, tx, l, rbac.PermissionRead); err != nil {
		return err
	}
	return r.grant(ctx, tx, l, owner)
}

// EnrollMembers is Enroll without owner of every user of users on one scope, in a fixed number
// of statements. It is for a scope the transaction just created, so it does not read who the
// scope reaches already: a share a user holds on it is replaced. The scope and the users need a
// node. With no user it does nothing.
func (r *Roster) EnrollMembers(ctx context.Context, tx pgx.Tx, scope entity.RuntimeID, users []entity.UserID) error {
	if len(users) == 0 {
		return nil
	}
	members := make([]entity.RuntimeID, len(users))
	ids := make([]uuid.UUID, len(users))
	for i, u := range users {
		members[i], ids[i] = u.Runtime(), u.UUID()
	}
	if err := r.g.ResetShares(ctx, tx, graph.Shares{Scope: scope, Entities: members, Cap: rbac.PermissionRead}); err != nil {
		return err
	}
	err := r.q.GrantAutoAssignRoles(ctx, tx, sqlgen.GrantAutoAssignRolesParams{
		UserIds: ids, ScopeType: string(scope.Type), ScopeID: scope.UUID, Owner: false,
	})
	return translateRoster(err, members[0], errcode.Update)
}

// Withdraw takes the user of l.Entity off the scope of l.Scope as Leave does: the scope stops
// holding the user, as own or as a share, and every role scoped to it the user holds is taken
// back. It does nothing where the scope never held the user.
func (r *Roster) Withdraw(ctx context.Context, tx pgx.Tx, l graph.Link) error {
	if l.Entity.Type != (entity.UserID{}).Runtime().Type {
		return errcode.NewEntity(l.Entity.Type, errcode.Update, errcode.InvalidInput).WithMsg("only a user is withdrawn")
	}
	if err := r.g.Disown(ctx, tx, l); err != nil {
		return err
	}
	err := r.q.RevokeScopeRoles(ctx, tx, sqlgen.RevokeScopeRolesParams{UserIds: []uuid.UUID{l.Entity.UUID}, ScopeType: string(l.Scope.Type), ScopeID: l.Scope.UUID})
	return translateRoster(err, l.Entity, errcode.Update)
}

// GrantScopeRoles gives the user the active auto_assign roles of a scope that owns it
// (a user, a domain or a public scope), with no share: the roles of main's create_user. A role
// the user holds stays.
func (r *Roster) GrantScopeRoles(ctx context.Context, tx pgx.Tx, scope entity.RuntimeID, user entity.UserID) error {
	return r.grant(ctx, tx, graph.Link{Scope: scope, Entity: user.Runtime()}, false)
}

// MoveUser moves the user between scopes, as a user changes its domain: the scopes in m.From
// stop owning and governing the user and the scopes in m.To own and govern it
// (graph.Transfer), the roles scoped to each scope of m.From go, and the active auto_assign
// roles of each scope of m.To are granted. A scope in both lists is left as it is. The nodes
// of m.To must exist.
//
// It moves what the scopes hold of the user. What the user holds in the old domain stays and
// is the caller's: its personal project and the owner role there, and its shares of and roles
// in the projects of that domain. The main branch changes only users.domain_name and moves no
// graph row or role.
func (r *Roster) MoveUser(ctx context.Context, tx pgx.Tx, user entity.RuntimeID, m graph.Move) error {
	from, to := without(m.From, m.To), without(m.To, m.From)
	if err := r.g.Transfer(ctx, tx, user, graph.Move{From: from, To: to}); err != nil {
		return err
	}
	for _, s := range from {
		err := r.q.RevokeScopeRoles(ctx, tx, sqlgen.RevokeScopeRolesParams{UserIds: []uuid.UUID{user.UUID}, ScopeType: string(s.Type), ScopeID: s.UUID})
		if err != nil {
			return translateRoster(err, user, errcode.Update)
		}
	}
	for _, s := range to {
		if err := r.grant(ctx, tx, graph.Link{Scope: s, Entity: user}, false); err != nil {
			return err
		}
	}
	return nil
}

func (r *Roster) grant(ctx context.Context, tx pgx.Tx, l graph.Link, owner bool) error {
	err := r.q.GrantAutoAssignRoles(ctx, tx, sqlgen.GrantAutoAssignRolesParams{
		UserIds: []uuid.UUID{l.Entity.UUID}, ScopeType: string(l.Scope.Type), ScopeID: l.Scope.UUID, Owner: owner,
	})
	return translateRoster(err, l.Entity, errcode.Update)
}

func translateRoster(err error, id entity.RuntimeID, op errcode.Operation) error {
	if err == nil {
		return nil
	}
	return db.TranslateError(err, id.Type, op)
}

// without returns the scopes of list that are not in other, once each.
func without(list, other []entity.RuntimeID) []entity.RuntimeID {
	var out []entity.RuntimeID
	for _, s := range list {
		if !slices.Contains(other, s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
